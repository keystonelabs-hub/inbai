// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/stalwart"
)

func TestOneInboxOnStalwart(t *testing.T) {
	if os.Getenv("INBAI_INTEGRATION") != "1" {
		t.Skip("INBAI_INTEGRATION=1 starts the Compose stack and proves one inbox")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatal("docker is required")
	}
	root := repoRoot(t)
	bin := t.TempDir()
	build(t, root, bin)
	cfgDir := t.TempDir()
	cfg := filepath.Join(cfgDir, "config.json")
	password := secret()
	operatorToken := "inb_" + secret()
	compose := filepath.Join(root, "deploy", "compose")
	env := []string{
		"PG_PASSWORD=" + secret(),
		"STALWART_RECOVERY_MODE=1",
		"STALWART_RECOVERY_ADMIN_PASSWORD=" + password,
		"INBAI_OPERATOR_TOKEN=" + operatorToken,
		"INBAI_CONFIG_DIR=" + cfgDir,
	}
	t.Cleanup(func() {
		_, _ = command(t, compose, env, "docker", "compose", "-p", "inbai-live", "down", "-v", "--remove-orphans")
	})
	_, _ = command(t, compose, env, "docker", "compose", "-p", "inbai-live", "down", "-v", "--remove-orphans")
	must(t, compose, env, "docker", "compose", "-p", "inbai-live", "up", "-d", "--build")
	waitURL(t, "http://127.0.0.1:8080/jmap/", false)

	initEnv := []string{"INBAI_RECOVERY_PASSWORD=" + password}
	initArgs := []string{"init",
		"--url", "http://127.0.0.1:8080",
		"--stalwart-url", "https://127.0.0.1:8443",
		"--api-url", "http://127.0.0.1:8787",
		"--domain", "inbai.test",
		"--config", cfg,
	}
	must(t, root, initEnv, filepath.Join(bin, "inbai"), initArgs...)
	recoveryAdmin := stalwartCall{base: "http://127.0.0.1:8080", user: "admin", password: password}
	oneStdoutLog(t, recoveryAdmin)

	// A file log target like Stalwart's default, stored before a rerun.
	defaultFileLogIsTurnedOff(t, recoveryAdmin, func() { must(t, root, initEnv, filepath.Join(bin, "inbai"), initArgs...) })

	// An install from before the limit permission: Stalwart refuses calls at
	// the same moment until init runs again, and it needs no restart for that.
	initAgainLiftsTheLimit(t, cfg, password, func() { must(t, root, initEnv, filepath.Join(bin, "inbai"), initArgs...) })
	oneStdoutLog(t, recoveryAdmin)

	// The limit on mail from the internet: 100 an hour on a new install,
	// raised from the old 25 by a rerun, and an operator's own value stays.
	initAgain := func() { must(t, root, initEnv, filepath.Join(bin, "inbai"), initArgs...) }
	senderRateIsRaisedByInit(t, stalwartCall{base: "http://127.0.0.1:8080", user: "admin", password: password}, initAgain)

	// A new service key replaces the earlier one on the server too.
	initRemovesTheEarlierKey(t, cfg, "http://127.0.0.1:8080", initAgain)
	// inbaid reads the key when it starts, so it restarts to use the new one.
	must(t, compose, env, "docker", "compose", "-p", "inbai-live", "restart", "inbaid")

	env[1] = "STALWART_RECOVERY_MODE=0"
	must(t, compose, env, "docker", "compose", "-p", "inbai-live", "up", "-d", "--force-recreate", "stalwart")
	waitURL(t, "https://127.0.0.1:8443/jmap/", true)
	waitURL(t, "http://127.0.0.1:8787/healthz", false)

	// Stalwart reads its stored log targets when it starts outside recovery
	// mode, so the new container writes the stdout log init created.
	logDeadline := time.Now().Add(30 * time.Second)
	for strings.TrimSpace(stalwartLog(t, compose, env)) == "" {
		if time.Now().After(logDeadline) {
			t.Fatal("the stalwart container wrote no log lines after it started in normal mode")
		}
		time.Sleep(time.Second)
	}
	// The default file log is off, so its failure is not in the log.
	if startLog := stalwartLog(t, compose, env); strings.Contains(startLog, "telemetry.log-error") {
		t.Fatalf("the stalwart log has a telemetry.log-error line:\n%s", lastLines(startLog, 40))
	}
	if testing.Verbose() {
		defer func() { t.Logf("stalwart log, last 200 lines:\n%s", lastLines(stalwartLog(t, compose, env), 200)) }()
	}

	// The service key the running inbaid uses gets no limit refusal.
	noLimitForTheServiceKey(t, stalwartCall{base: "https://127.0.0.1:8443", apiKey: serviceKey(t, cfg)})

	cli := []string{"INBAI_OPERATOR_TOKEN=" + operatorToken}
	createdOut := must(t, root, cli, filepath.Join(bin, "inbai"), "inbox", "create", "--config", cfg, "--json", "alice")
	var alice struct {
		ID      string `json:"id"`
		Address string `json:"address"`
	}
	if err := json.Unmarshal([]byte(createdOut), &alice); err != nil || alice.ID == "" {
		t.Fatalf("create %s: %v", createdOut, err)
	}
	// Uploads at the same moment to an inbox, as inbaid makes them for attachments.
	uploadsAtTheSameMoment(t,
		stalwartCall{base: "https://127.0.0.1:8443", apiKey: serviceKey(t, cfg)},
		stalwartCall{base: "https://127.0.0.1:8443", user: "admin", password: password},
		alice.ID)
	must(t, root, cli, filepath.Join(bin, "inbai"), "message", "send", "--config", cfg,
		"--from", "alice@inbai.test", "--to", "alice@inbai.test", "--subject", "hello", "--body", "hello from inbai")

	var listed struct {
		Messages []struct {
			ID      string `json:"id"`
			Subject string `json:"subject"`
		} `json:"messages"`
	}
	deadline := time.Now().Add(45 * time.Second)
	for {
		out := must(t, root, cli, filepath.Join(bin, "inbai"), "message", "list", "--config", cfg, "--json", "alice@inbai.test")
		if err := json.Unmarshal([]byte(out), &listed); err != nil {
			t.Fatalf("list %s: %v", out, err)
		}
		if len(listed.Messages) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("inbox stayed empty")
		}
		time.Sleep(time.Second)
	}
	id := ""
	for _, message := range listed.Messages {
		if message.Subject == "hello" {
			id = message.ID
		}
	}
	if id == "" {
		t.Fatalf("subject hello was not listed: %+v", listed.Messages)
	}
	got := must(t, root, cli, filepath.Join(bin, "inbai"), "message", "get", "--config", cfg, "--json", "alice@inbai.test", id)
	if !strings.Contains(got, "hello from inbai") {
		t.Fatalf("message %s", got)
	}
	// The log notes the message Stalwart queued. Event names stand in
	// parentheses, such as (queue.authenticated-message-queued).
	if mailLog := stalwartLog(t, compose, env); !strings.Contains(mailLog, "(queue.") {
		t.Fatalf("the stalwart log has no line about a queued message:\n%s", lastLines(mailLog, 40))
	}

	// Bulk generate 10 addresses against live Stalwart.
	genOut := must(t, root, cli, filepath.Join(bin, "inbai"), "inbox", "generate", "--config", cfg, "--prefix", "gen", "--count", "10", "--json")
	var generated struct {
		Inboxes []struct {
			ID      string `json:"id"`
			Address string `json:"address"`
		} `json:"inboxes"`
	}
	if err := json.Unmarshal([]byte(genOut), &generated); err != nil || len(generated.Inboxes) != 10 {
		t.Fatalf("generate 10 %s: %v", genOut, err)
	}

	// OAuth credentials, grants, isolation, and MCP reply against live Stalwart.
	const baseURL = "http://127.0.0.1:8787"
	var adaCred, beaCred struct {
		ID     string `json:"id"`
		Secret string `json:"secret"`
	}
	adaOut := must(t, root, cli, filepath.Join(bin, "inbai"), "agent", "create", "--config", cfg, "--json", "ada")
	if err := json.Unmarshal([]byte(adaOut), &adaCred); err != nil || adaCred.ID == "" {
		t.Fatalf("agent ada %s: %v", adaOut, err)
	}
	beaOut := must(t, root, cli, filepath.Join(bin, "inbai"), "agent", "create", "--config", cfg, "--json", "bea")
	if err := json.Unmarshal([]byte(beaOut), &beaCred); err != nil || beaCred.ID == "" {
		t.Fatalf("agent bea %s: %v", beaOut, err)
	}
	for _, perm := range []string{"read", "send", "reply"} {
		must(t, root, cli, filepath.Join(bin, "inbai"), "agent", "grant", "--config", cfg, "ada", alice.ID, perm)
	}
	adaTok := exchangeToken(t, baseURL, adaCred.ID, adaCred.Secret)
	beaTok := exchangeToken(t, baseURL, beaCred.ID, beaCred.Secret)

	// bea has no grant on alice and is blocked on REST and MCP.
	doJSON(t, baseURL, beaTok, http.MethodGet, "/v1/inboxes/"+alice.ID+"/messages", "", http.StatusForbidden, nil)
	beaMCP := doRaw(t, baseURL, beaTok, http.MethodPost, "/mcp",
		fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_messages","arguments":{"inbox":%q}}}`, alice.ID),
		http.StatusOK)
	if !strings.Contains(beaMCP, `"isError":true`) {
		t.Fatalf("bea MCP read alice: %s", beaMCP)
	}

	// ada lists and replies over MCP.
	adaMCPList := doRaw(t, baseURL, adaTok, http.MethodPost, "/mcp",
		fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_messages","arguments":{"inbox":%q}}}`, alice.ID),
		http.StatusOK)
	if !strings.Contains(adaMCPList, "hello") || !strings.Contains(adaMCPList, "untrusted external content") {
		t.Fatalf("ada MCP list: %s", adaMCPList)
	}
	adaMCPReply := doRaw(t, baseURL, adaTok, http.MethodPost, "/mcp",
		fmt.Sprintf(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"reply_message","arguments":{"inbox":%q,"messageId":%q,"from":"alice@inbai.test","to":"alice@inbai.test","text":"reply from mcp"}}}`, alice.ID, id),
		http.StatusOK)
	if strings.Contains(adaMCPReply, `"isError":true`) {
		t.Fatalf("ada MCP reply: %s", adaMCPReply)
	}

	replyDeadline := time.Now().Add(45 * time.Second)
	sawReply := false
	for time.Now().Before(replyDeadline) {
		body := doRaw(t, baseURL, adaTok, http.MethodPost, "/mcp",
			fmt.Sprintf(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_messages","arguments":{"inbox":%q}}}`, alice.ID),
			http.StatusOK)
		if strings.Contains(body, "Re: hello") {
			sawReply = true
			break
		}
		time.Sleep(time.Second)
	}
	if !sawReply {
		t.Fatal("MCP reply did not arrive")
	}

	// Event feed survives inbaid stopping while a message is delivered to Stalwart.
	var before struct {
		Events []struct {
			ID int64 `json:"id"`
		} `json:"events"`
	}
	doJSON(t, baseURL, adaTok, http.MethodGet, "/v1/events?inbox="+url.QueryEscape(alice.ID)+"&after=0&timeout=1", "", http.StatusOK, &before)
	var lastEvent int64
	for _, ev := range before.Events {
		if ev.ID > lastEvent {
			lastEvent = ev.ID
		}
	}

	must(t, compose, env, "docker", "compose", "-p", "inbai-live", "stop", "inbaid")
	deliverDirect(t, cfg, alice.ID, "alice@inbai.test", "while stopped", "delivered while inbaid was down")
	must(t, compose, env, "docker", "compose", "-p", "inbai-live", "start", "inbaid")
	waitURL(t, baseURL+"/healthz", false)

	eventDeadline := time.Now().Add(60 * time.Second)
	sawEvent := false
	for time.Now().Before(eventDeadline) {
		var after struct {
			Events []struct {
				ID   int64  `json:"id"`
				Kind string `json:"kind"`
			} `json:"events"`
		}
		doJSON(t, baseURL, adaTok, http.MethodGet,
			fmt.Sprintf("/v1/events?inbox=%s&after=%d&timeout=2", url.QueryEscape(alice.ID), lastEvent),
			"", http.StatusOK, &after)
		for _, ev := range after.Events {
			if ev.Kind == "created" {
				sawEvent = true
				break
			}
		}
		if sawEvent {
			break
		}
		time.Sleep(time.Second)
	}
	if !sawEvent {
		t.Fatal("event delivered while inbaid was stopped did not appear on the feed")
	}

	// Storage quota get/set against live Stalwart 1.1.1.
	qOut := must(t, root, cli, filepath.Join(bin, "inbai"), "inbox", "quota", "get", "--config", cfg, "--json", alice.ID)
	var quota struct {
		LimitBytes int64 `json:"limitBytes"`
		UsedBytes  int64 `json:"usedBytes"`
	}
	if err := json.Unmarshal([]byte(qOut), &quota); err != nil || quota.LimitBytes != 104857600 {
		t.Fatalf("initial storage quota %s: %v", qOut, err)
	}
	qSetOut := must(t, root, cli, filepath.Join(bin, "inbai"), "inbox", "quota", "set", "--config", cfg, "--json", alice.ID, "209715200")
	if err := json.Unmarshal([]byte(qSetOut), &quota); err != nil || quota.LimitBytes != 209715200 {
		t.Fatalf("updated storage quota %s: %v", qSetOut, err)
	}

	// Operator login saves credentials in config.json so later commands need no env var.
	loginCfg := filepath.Join(t.TempDir(), "operator.json")
	must(t, root, cli, filepath.Join(bin, "inbai"), "login", "--url", baseURL, "--config", loginCfg, "--json")
	listOut := must(t, root, nil, filepath.Join(bin, "inbai"), "inbox", "list", "--config", loginCfg, "--json")
	if !strings.Contains(listOut, "alice@inbai.test") {
		t.Fatalf("inbox list after login: %s", listOut)
	}

	unknownInbox(t, root, cli, filepath.Join(bin, "inbai"), cfg, baseURL, operatorToken)
	burstToOneRecipient(t, root, cli, filepath.Join(bin, "inbai"), cfg)
	plusInPlace(t, root, cli, filepath.Join(bin, "inbai"), cfg)
	gen := make([]string, len(generated.Inboxes))
	for i, inbox := range generated.Inboxes {
		gen[i] = inbox.ID
	}
	ccAndBcc(t, stalwartCall{base: "https://127.0.0.1:8443", apiKey: serviceKey(t, cfg)}, baseURL, adaTok, alice.ID, gen)
	callsAtTheSameMoment(t, root, cli, filepath.Join(bin, "inbai"), cfg, baseURL, operatorToken, gen)
}

// ccAndBcc sends one email from alice to gen00000, with gen00001 and an address that no inbox has
// in cc and gen00002 in bcc. The three inboxes get it, the answer names the address Stalwart
// refused, and neither a received copy nor the sent one names gen00002.
func ccAndBcc(t *testing.T, svc stalwartCall, baseURL, token, alice string, gen []string) {
	t.Helper()
	const subject = "to several inboxes"
	var sent struct {
		Status  string `json:"status"`
		Refused []struct {
			Address string `json:"address"`
			Reason  string `json:"reason"`
		} `json:"refused"`
	}
	doJSON(t, baseURL, token, http.MethodPost, "/v1/inboxes/"+url.PathEscape(alice)+"/messages",
		`{"to":"gen00000@inbai.test","cc":["gen00001@inbai.test","nobody@inbai.test"],"bcc":["gen00002@inbai.test"],"subject":"`+subject+`","text":"hello all"}`,
		http.StatusAccepted, &sent)
	if sent.Status != "submitted" || len(sent.Refused) != 1 || sent.Refused[0].Address != "nobody@inbai.test" || !strings.Contains(sent.Refused[0].Reason, "550") {
		t.Fatalf("send with cc and bcc: %+v", sent)
	}
	for _, account := range append([]string{alice}, gen[:3]...) {
		var raw json.RawMessage
		for deadline := time.Now().Add(45 * time.Second); ; time.Sleep(time.Second) {
			raw = svc.methods(t,
				[]any{"Email/query", map[string]any{"accountId": account, "filter": map[string]any{"subject": subject}}, "q"},
				[]any{"Email/get", map[string]any{"accountId": account, "#ids": map[string]any{"resultOf": "q", "name": "Email/query", "path": "/ids"},
					"properties": []string{"to", "cc", "bcc", "headers"}}, "g"})[1]
			if strings.Contains(string(raw), "gen00001@inbai.test") {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("account %s did not get the email: %s", account, raw)
			}
		}
		// Stalwart may name the inbox a copy was delivered to, in that copy alone.
		if account != gen[2] && strings.Contains(string(raw), "gen00002") {
			t.Fatalf("the copy in account %s names the bcc address: %s", account, raw)
		}
	}
	// A reader of alice's copy gets To and Cc as she wrote them.
	var copies struct {
		List []struct {
			ID string `json:"id"`
		} `json:"list"`
	}
	raw := svc.methods(t,
		[]any{"Email/query", map[string]any{"accountId": alice, "filter": map[string]any{"subject": subject}}, "q"},
		[]any{"Email/get", map[string]any{"accountId": alice, "#ids": map[string]any{"resultOf": "q", "name": "Email/query", "path": "/ids"},
			"properties": []string{"id"}}, "g"})[1]
	if err := json.Unmarshal(raw, &copies); err != nil || len(copies.List) == 0 {
		t.Fatalf("the sent copy: %v: %s", err, raw)
	}
	var read map[string]any
	doJSON(t, baseURL, token, http.MethodGet, "/v1/inboxes/"+url.PathEscape(alice)+"/messages/"+url.PathEscape(copies.List[0].ID), "", http.StatusOK, &read)
	if fmt.Sprint(read["to"], read["cc"]) != "[gen00000@inbai.test] [gen00001@inbai.test nobody@inbai.test]" || read["recipientsIncomplete"] != nil {
		t.Fatalf("to and cc on a read: %v", read)
	}
}

// atOnceRounds is how many times a check sends its requests at the same moment.
const atOnceRounds = 3

// atOnceCount is how many requests one round sends. Stalwart's limit is 4.
const atOnceCount = 24

// initAgainLiftsTheLimit takes the limit permission away from the service
// role, shows that Stalwart then refuses some of the service key's requests at
// the same moment, runs init again, and shows that none is refused afterwards.
// Stalwart is in recovery mode here and is not restarted
// in between, which is how a rerun of init reaches an existing install.
func initAgainLiftsTheLimit(t *testing.T, cfg, password string, initAgain func()) {
	t.Helper()
	svc := stalwartCall{base: "http://127.0.0.1:8080", apiKey: serviceKey(t, cfg)}
	admin := stalwartCall{base: "http://127.0.0.1:8080", user: "admin", password: password}
	setServiceLimit(t, admin, false)
	// Stalwart may take a moment to apply a role change, so a few rounds are allowed.
	refused := false
	for round := 1; round <= 5 && !refused; round++ {
		got := svc.sendAtOnce(atOnceCount)
		t.Logf("without the limit permission, round %d: %d ok, %d refused, other %v", round, got.ok, got.refused, got.other)
		refused = got.refused > 0
	}
	if !refused {
		t.Fatal("without the limit permission Stalwart refused none of the requests at the same moment, so this check measures nothing")
	}
	initAgain()
	noLimitForTheServiceKey(t, svc)
	serviceRoleHolds(t, admin)
}

// noLimitForTheServiceKey sends rounds of requests at the same moment with
// the service key and expects every one to pass.
func noLimitForTheServiceKey(t *testing.T, svc stalwartCall) {
	t.Helper()
	for round := 1; round <= atOnceRounds; round++ {
		got := svc.sendAtOnce(atOnceCount)
		if got.ok != atOnceCount {
			t.Fatalf("round %d of %d requests at the same moment: %d ok, %d refused for the limit, other %v",
				round, atOnceCount, got.ok, got.refused, got.other)
		}
	}
}

// uploadsAtTheSameMoment sends rounds of uploads at the same moment to one
// inbox with the service key, which holds unlimitedRequests and not
// unlimitedUploads, and expects every one to pass. Then it takes the limit
// permission away for a few rounds to show what it lifts, and gives it back.
func uploadsAtTheSameMoment(t *testing.T, svc, admin stalwartCall, account string) {
	t.Helper()
	serviceRoleHolds(t, admin)
	for round := 1; round <= atOnceRounds; round++ {
		got := svc.uploadAtOnce(account, atOnceCount)
		t.Logf("uploads at the same moment, round %d: %d ok, %d refused, other %v", round, got.ok, got.refused, got.other)
		if got.ok != atOnceCount {
			t.Fatalf("round %d of %d uploads at the same moment: %d ok, %d refused for the limit, other %v",
				round, atOnceCount, got.ok, got.refused, got.other)
		}
	}
	// Without the permission the refusals are only reported: small uploads
	// may finish before the next one starts.
	setServiceLimit(t, admin, false)
	for round := 1; round <= 5; round++ {
		got := svc.uploadAtOnce(account, atOnceCount)
		t.Logf("uploads without the limit permission, round %d: %d ok, %d refused, other %v", round, got.ok, got.refused, got.other)
	}
	setServiceLimit(t, admin, true)
	// Stalwart may take a moment to apply the role change.
	for round := 1; ; round++ {
		got := svc.uploadAtOnce(account, atOnceCount)
		if got.ok == atOnceCount {
			break
		}
		if round == 5 {
			t.Fatalf("uploads after the limit permission came back: %d ok, %d refused, other %v", got.ok, got.refused, got.other)
		}
		time.Sleep(time.Second)
	}
}

// callsAtTheSameMoment sends 20 messages at once from one new inbox, 5 of
// them with an attachment, lists 8 inboxes at once through inbaid, and
// expects every call to pass. With the
// earlier sends of this test, inbai.test gets fewer than 60 messages a minute,
// inbAI's default limit per recipient domain.
func callsAtTheSameMoment(t *testing.T, root string, cli []string, inbai, cfg, baseURL, token string, inboxes []string) {
	t.Helper()
	const sends = 20
	out := must(t, root, cli, inbai, "inbox", "create", "--config", cfg, "--json", "same-moment-from")
	var from struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &from); err != nil || from.ID == "" {
		t.Fatalf("create same-moment-from %s: %v", out, err)
	}
	must(t, root, cli, inbai, "inbox", "create", "--config", cfg, "--json", "same-moment-to")
	var calls []apiCall
	for i := 1; i <= sends; i++ {
		// Every fourth send has a small attachment, which inbaid uploads first.
		attachments := ""
		if i%4 == 0 {
			data := base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "attachment of send %d", i))
			attachments = fmt.Sprintf(`,"attachments":[{"name":"note-%d.txt","type":"text/plain","data":%q}]`, i, data)
		}
		calls = append(calls, apiCall{http.MethodPost, "/v1/inboxes/" + url.PathEscape(from.ID) + "/messages",
			fmt.Sprintf(`{"from":"same-moment-from@inbai.test","to":"same-moment-to@inbai.test","subject":"same moment %d","text":"x"%s}`, i, attachments),
			http.StatusAccepted})
	}
	for _, id := range inboxes[:8] {
		calls = append(calls, apiCall{http.MethodGet, "/v1/inboxes/" + url.PathEscape(id) + "/messages", "", http.StatusOK})
	}
	if failed := atOnceThroughInbaid(baseURL, token, calls); len(failed) > 0 {
		t.Fatalf("%d of %d calls at the same moment failed: %v", len(failed), len(calls), failed)
	}

	var listed struct {
		Messages []struct {
			Subject string `json:"subject"`
		} `json:"messages"`
	}
	arrived := 0
	deadline := time.Now().Add(90 * time.Second)
	for arrived < sends {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d messages sent at the same moment arrived", arrived, sends)
		}
		time.Sleep(2 * time.Second)
		out := must(t, root, cli, inbai, "message", "list", "--config", cfg, "--json", "same-moment-to@inbai.test")
		if err := json.Unmarshal([]byte(out), &listed); err != nil {
			t.Fatalf("list %s: %v", out, err)
		}
		arrived = 0
		for _, message := range listed.Messages {
			if strings.HasPrefix(message.Subject, "same moment ") {
				arrived++
			}
		}
	}
}

type apiCall struct {
	method, path, body string
	want               int
}

// atOnceThroughInbaid sends every call at the same moment and returns the ones
// that did not get their status.
func atOnceThroughInbaid(baseURL, token string, calls []apiCall) []string {
	var (
		mu     sync.Mutex
		failed []string
		wg     sync.WaitGroup
	)
	client := &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: len(calls)}}
	start := make(chan struct{})
	for _, call := range calls {
		wg.Go(func() {
			var body io.Reader
			if call.body != "" {
				body = strings.NewReader(call.body)
			}
			req, err := http.NewRequest(call.method, baseURL+call.path, body)
			if err != nil {
				mu.Lock()
				failed = append(failed, err.Error())
				mu.Unlock()
				return
			}
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			<-start
			res, err := client.Do(req)
			result := ""
			if err != nil {
				result = err.Error()
			} else {
				raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
				_ = res.Body.Close()
				if res.StatusCode != call.want {
					result = fmt.Sprintf("%d %s", res.StatusCode, raw)
				}
			}
			if result != "" {
				mu.Lock()
				failed = append(failed, call.method+" "+call.path+": "+result)
				mu.Unlock()
			}
		})
	}
	close(start)
	wg.Wait()
	return failed
}

// unknownInbox deletes a new inbox and expects 404 with inbox was not found
// from the message routes and a second delete for its id. A string that is
// not an inbox id is 404 on delete too. An empty inbox that exists stays 200.
func unknownInbox(t *testing.T, root string, cli []string, inbai, cfg, baseURL, token string) {
	t.Helper()
	out := must(t, root, cli, inbai, "inbox", "create", "--config", cfg, "--json", "gone")
	var gone struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &gone); err != nil || gone.ID == "" {
		t.Fatalf("create gone %s: %v", out, err)
	}
	inbox := "/v1/inboxes/" + url.PathEscape(gone.ID)
	var listed struct {
		Messages []json.RawMessage `json:"messages"`
	}
	doJSON(t, baseURL, token, http.MethodGet, inbox+"/messages", "", http.StatusOK, &listed)
	if len(listed.Messages) != 0 {
		t.Fatalf("GET %s/messages on a new inbox: %d messages", inbox, len(listed.Messages))
	}
	doJSON(t, baseURL, token, http.MethodDelete, inbox, "", http.StatusNoContent, nil)

	for _, call := range []struct{ method, path, body string }{
		{http.MethodGet, inbox + "/messages", ""},
		{http.MethodGet, inbox + "/messages?q=x", ""},
		{http.MethodPost, inbox + "/messages", `{"to":"gone@inbai.test","subject":"gone","text":"gone"}`},
		{http.MethodDelete, inbox + "/messages/m1", ""},
		{http.MethodDelete, inbox, ""},
		{http.MethodDelete, "/v1/inboxes/zz404", ""},
	} {
		var problem struct {
			Detail string `json:"detail"`
		}
		doJSON(t, baseURL, token, call.method, call.path, call.body, http.StatusNotFound, &problem)
		if problem.Detail != "inbox was not found" {
			t.Fatalf("%s %s: detail %q, want inbox was not found", call.method, call.path, problem.Detail)
		}
	}
	unknownInboxWrites(t, baseURL, token, gone.ID)
}

// unknownInboxWrites expects 404 from the routes that store a grant or a
// setting, for the id of a deleted inbox and for two strings that are not
// inbox ids. The agent ada exists. A list read afterwards shows no allowlist.
func unknownInboxWrites(t *testing.T, baseURL, token, goneID string) {
	t.Helper()
	for _, id := range []string{goneID, "zz404", "gone@inbai.test"} {
		inbox := "/v1/inboxes/" + url.PathEscape(id)
		for _, call := range []struct{ method, path, body string }{
			{http.MethodPost, "/v1/grants", fmt.Sprintf(`{"agent":"ada","inbox":%q,"permission":"read"}`, id)},
			{http.MethodPost, inbox + "/shares", `{"agent":"ada","permission":"read"}`},
			{http.MethodPut, inbox + "/allowlist", `{"senders":["a@inbai.test"]}`},
			{http.MethodPut, "/v1/retention", fmt.Sprintf(`{"inbox":%q,"days":30}`, id)},
		} {
			req, err := http.NewRequest(call.method, baseURL+call.path, strings.NewReader(call.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if res.StatusCode != http.StatusNotFound {
				t.Errorf("%s %s %s: status %d %s, want 404", call.method, call.path, call.body, res.StatusCode, raw)
			}
		}
		var list struct {
			Set bool `json:"set"`
		}
		doJSON(t, baseURL, token, http.MethodGet, inbox+"/allowlist", "", http.StatusOK, &list)
		if list.Set {
			t.Fatalf("GET %s/allowlist: a list is stored for an inbox that does not exist", inbox)
		}
	}
}

// burstToOneRecipient sends 26 messages from one new inbox to another and
// expects all 26 to arrive. Stalwart's default inbound throttle allows 25 per
// clock hour per sender domain and recipient, and it refused number 26 while
// still answering that the submission was created. The run stays under
// inbAI's own limits: 60 a minute per recipient domain and 500 a day per inbox.
func burstToOneRecipient(t *testing.T, root string, cli []string, inbai, cfg string) {
	t.Helper()
	const count = 26
	must(t, root, cli, inbai, "inbox", "create", "--config", cfg, "--json", "burst-from")
	must(t, root, cli, inbai, "inbox", "create", "--config", cfg, "--json", "burst-to")
	for i := 1; i <= count; i++ {
		must(t, root, cli, inbai, "message", "send", "--config", cfg,
			"--from", "burst-from@inbai.test", "--to", "burst-to@inbai.test",
			"--subject", fmt.Sprintf("burst %d", i), "--body", "burst")
	}
	var listed struct {
		Messages []struct {
			Subject string `json:"subject"`
		} `json:"messages"`
	}
	arrived := 0
	deadline := time.Now().Add(90 * time.Second)
	for arrived < count {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d burst messages arrived", arrived, count)
		}
		time.Sleep(2 * time.Second)
		out := must(t, root, cli, inbai, "message", "list", "--config", cfg, "--json", "burst-to@inbai.test")
		if err := json.Unmarshal([]byte(out), &listed); err != nil {
			t.Fatalf("list %s: %v", out, err)
		}
		arrived = 0
		for _, message := range listed.Messages {
			if strings.HasPrefix(message.Subject, "burst ") {
				arrived++
			}
		}
	}

	// A recipient Stalwart refuses is an error, not a send that is lost.
	out, err := command(t, root, cli, inbai, "message", "send", "--config", cfg,
		"--from", "burst-from@inbai.test", "--to", "nobody@inbai.test", "--subject", "nobody", "--body", "nobody")
	if err == nil || !strings.Contains(out, "mail server refused the request: notQueued: 550") {
		t.Fatalf("send to an address that does not exist: err %v\n%s", err, out)
	}
}

// plusInPlace expects a name with a + to be refused, and expects mail for
// name+tag to land in name, which is why the name is refused.
func plusInPlace(t *testing.T, root string, cli []string, inbai, cfg string) {
	t.Helper()
	must(t, root, cli, inbai, "inbox", "create", "--config", cfg, "--json", "plus-from")
	must(t, root, cli, inbai, "inbox", "create", "--config", cfg, "--json", "plus-base")
	out, err := command(t, root, cli, inbai, "inbox", "create", "--config", cfg, "--json", "plus-base+tag")
	if err == nil || !strings.Contains(out, "not U+002B") {
		t.Fatalf("create a name with +: err %v\n%s", err, out)
	}
	t.Logf("plus name refused: %s", strings.TrimSpace(out))
	must(t, root, cli, inbai, "message", "send", "--config", cfg,
		"--from", "plus-from@inbai.test", "--to", "plus-base+tag@inbai.test", "--subject", "plus tag", "--body", "plus")
	var listed struct {
		Messages []struct {
			Subject string `json:"subject"`
		} `json:"messages"`
	}
	deadline := time.Now().Add(90 * time.Second)
	for {
		if time.Now().After(deadline) {
			t.Fatal("mail to plus-base+tag did not reach plus-base")
		}
		time.Sleep(2 * time.Second)
		out := must(t, root, cli, inbai, "message", "list", "--config", cfg, "--json", "plus-base@inbai.test")
		if err := json.Unmarshal([]byte(out), &listed); err != nil {
			t.Fatalf("list %s: %v", out, err)
		}
		if len(listed.Messages) > 0 && listed.Messages[0].Subject == "plus tag" {
			t.Logf("mail to plus-base+tag@inbai.test landed in plus-base@inbai.test")
			return
		}
	}
}

func deliverDirect(t *testing.T, cfgPath, accountID, address, subject, body string) {
	t.Helper()
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg config.File
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	client := &stalwart.Client{
		BaseURL: "https://127.0.0.1:8443",
		APIKey:  cfg.APIKey,
		HTTP: &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // local Stalwart certificate is self-signed
			},
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := stalwart.Deliver(ctx, client, stalwart.Delivery{
		AccountID: accountID,
		From:      address,
		To:        address,
		Subject:   subject,
		Body:      body,
	}); err != nil {
		t.Fatalf("direct deliver: %v", err)
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
}

func build(t *testing.T, root, bin string) {
	t.Helper()
	must(t, root, nil, "go", "build", "-o", filepath.Join(bin, "inbai"), "./cmd/inbai")
	must(t, root, nil, "go", "build", "-o", filepath.Join(bin, "inbaid"), "./cmd/inbaid")
}

func must(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	out, err := command(t, dir, env, name, args...)
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, tail(out))
	}
	return out
}

func command(t *testing.T, dir string, env []string, name string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	raw, err := cmd.CombinedOutput()
	return string(raw), err
}

func waitURL(t *testing.T, raw string, insecure bool) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	if insecure {
		client.Transport = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // the local Stalwart certificate is self-signed
		}
	}
	deadline := time.Now().Add(2 * time.Minute)
	var last error
	for time.Now().Before(deadline) {
		res, err := client.Get(raw)
		if err == nil {
			_ = res.Body.Close()
			return
		}
		last = err
		time.Sleep(time.Second)
	}
	t.Fatalf("timed out waiting for %s: %v", raw, last)
}

func secret() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func tail(text string) string {
	if len(text) > 2000 {
		return text[len(text)-2000:]
	}
	return text
}

// stalwartCall is one JMAP request straight to the test stack's Stalwart,
// signed in with the test's own service key or recovery password.
type stalwartCall struct {
	base     string
	apiKey   string
	user     string
	password string
}

func (c stalwartCall) post(client *http.Client, body []byte) (int, []byte, error) {
	return c.do(client, http.MethodPost, "/jmap/", "application/json", body)
}

func (c stalwartCall) do(client *http.Client, method, path, contentType string, body []byte) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		return 0, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	} else {
		req.SetBasicAuth(c.user, c.password)
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return res.StatusCode, raw, err
}

func stalwartHTTP() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxIdleConnsPerHost: 64,
			TLSClientConfig:     &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // the local Stalwart certificate is self-signed
		},
	}
}

// methods sends one JMAP request with calls and returns the method responses.
func (c stalwartCall) methods(t *testing.T, calls ...[]any) []json.RawMessage {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"using":       []string{"urn:ietf:params:jmap:core", "urn:ietf:params:jmap:mail", "urn:stalwart:jmap"},
		"methodCalls": calls,
	})
	code, raw, err := c.post(stalwartHTTP(), body)
	if err != nil || code != http.StatusOK {
		t.Fatalf("stalwart %v: %d %v %s", calls, code, err, raw)
	}
	var got struct {
		MethodResponses [][]json.RawMessage `json:"methodResponses"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("stalwart %s: %v", raw, err)
	}
	out := make([]json.RawMessage, len(got.MethodResponses))
	for i, response := range got.MethodResponses {
		var name string
		_ = json.Unmarshal(response[0], &name)
		if name == "error" || len(response) < 2 {
			t.Fatalf("stalwart %v: %s", calls, raw)
		}
		out[i] = response[1]
	}
	return out
}

// atOnce is what Stalwart answered to requests sent at the same moment.
type atOnce struct {
	ok, refused int
	other       []string
}

// sendAtOnce sends n JMAP requests at the same moment, each with 16 calls and
// a 1 MiB body so that Stalwart's work on them overlaps. Only the HTTP status
// counts: refused is Stalwart's limit on requests at the same moment.
func (c stalwartCall) sendAtOnce(n int) atOnce {
	calls := make([][]any, 16)
	for i := range calls {
		calls[i] = []any{"Core/echo", map[string]any{"text": strings.Repeat("x", 64<<10)}, fmt.Sprintf("e%d", i)}
	}
	body, _ := json.Marshal(map[string]any{"using": []string{"urn:ietf:params:jmap:core"}, "methodCalls": calls})
	client := stalwartHTTP()
	var (
		mu     sync.Mutex
		result atOnce
		wg     sync.WaitGroup
	)
	start := make(chan struct{})
	for range n {
		wg.Go(func() {
			<-start
			code, raw, err := c.post(client, body)
			var problem struct {
				Type  string `json:"type"`
				Limit string `json:"limit"`
			}
			_ = json.Unmarshal(raw, &problem)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil && code == http.StatusOK:
				result.ok++
			case err == nil && code == http.StatusBadRequest && problem.Type == "urn:ietf:params:jmap:error:limit" && problem.Limit == "maxConcurrentRequests":
				result.refused++
			default:
				result.other = append(result.other, fmt.Sprintf("%d %v %.200s", code, err, raw))
			}
		})
	}
	close(start)
	wg.Wait()
	return result
}

// oneStdoutLog expects exactly one stored stdout log target, at level info,
// and no enabled file log target at Stalwart's default path.
func oneStdoutLog(t *testing.T, admin stalwartCall) {
	t.Helper()
	query := admin.methods(t, []any{"x:Tracer/query", map[string]any{}, "q"})
	var ids struct {
		IDs []string `json:"ids"`
	}
	_ = json.Unmarshal(query[0], &ids)
	got := admin.methods(t, []any{"x:Tracer/get", map[string]any{"ids": ids.IDs}, "g"})
	var list struct {
		List []struct {
			Type   string `json:"@type"`
			Level  string `json:"level"`
			Enable bool   `json:"enable"`
			Path   string `json:"path"`
			Prefix string `json:"prefix"`
		} `json:"list"`
	}
	if err := json.Unmarshal(got[0], &list); err != nil {
		t.Fatalf("tracers %s: %v", got[0], err)
	}
	t.Logf("stored log targets: %+v", list.List)
	stdout := 0
	for _, tracer := range list.List {
		if tracer.Type == "Log" && tracer.Enable && tracer.Prefix == "stalwart.log" &&
			strings.TrimSuffix(tracer.Path, "/") == "/var/log/stalwart" {
			t.Fatalf("default file log target %+v is still on, want enable false", tracer)
		}
		if tracer.Type != "Stdout" {
			continue
		}
		stdout++
		if tracer.Level != "info" || !tracer.Enable {
			t.Fatalf("stdout log target %+v, want enabled at level info", tracer)
		}
	}
	if stdout != 1 {
		t.Fatalf("%d stdout log targets, want 1: %s", stdout, got[0])
	}
}

// stalwartLog is the stalwart container's log in the test's own project.
func stalwartLog(t *testing.T, compose string, env []string) string {
	t.Helper()
	return must(t, compose, env, "docker", "compose", "-p", "inbai-live", "logs", "--no-color", "--no-log-prefix", "stalwart")
}

func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// uploadAtOnce sends n small uploads to one account at the same moment.
// refused is Stalwart's limit on requests or uploads at the same moment.
func (c stalwartCall) uploadAtOnce(account string, n int) atOnce {
	body := []byte(strings.Repeat("u", 16<<10))
	client := stalwartHTTP()
	var (
		mu     sync.Mutex
		result atOnce
		wg     sync.WaitGroup
	)
	start := make(chan struct{})
	for range n {
		wg.Go(func() {
			<-start
			code, raw, err := c.do(client, http.MethodPost, "/jmap/upload/"+url.PathEscape(account), "text/plain", body)
			var problem struct {
				Type   string `json:"type"`
				Limit  string `json:"limit"`
				BlobID string `json:"blobId"`
			}
			_ = json.Unmarshal(raw, &problem)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil && (code == http.StatusOK || code == http.StatusCreated) && problem.BlobID != "":
				result.ok++
			case err == nil && code == http.StatusBadRequest && problem.Type == "urn:ietf:params:jmap:error:limit" && strings.HasPrefix(problem.Limit, "maxConcurrent"):
				result.refused++
				result.other = append(result.other, "limit "+problem.Limit)
			default:
				result.other = append(result.other, fmt.Sprintf("%d %v %.200s", code, err, raw))
			}
		})
	}
	close(start)
	wg.Wait()
	return result
}

// serviceKey is the Stalwart API key the test's own init wrote to its config file.
func serviceKey(t *testing.T, cfgPath string) string {
	t.Helper()
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg config.File
	if err := json.Unmarshal(raw, &cfg); err != nil || cfg.APIKey == "" {
		t.Fatalf("config file has no API key: %v", err)
	}
	return cfg.APIKey
}

// serviceRole is the inbAI service role as Stalwart has it.
type serviceRole struct {
	id    string
	perms map[string]bool
}

func findServiceRole(t *testing.T, admin stalwartCall) serviceRole {
	t.Helper()
	query := admin.methods(t, []any{"x:Role/query", map[string]any{}, "q"})
	var ids struct {
		IDs []string `json:"ids"`
	}
	_ = json.Unmarshal(query[0], &ids)
	got := admin.methods(t, []any{"x:Role/get", map[string]any{"ids": ids.IDs}, "g"})
	var list struct {
		List []struct {
			ID                 string          `json:"id"`
			Description        string          `json:"description"`
			EnabledPermissions map[string]bool `json:"enabledPermissions"`
		} `json:"list"`
	}
	_ = json.Unmarshal(got[0], &list)
	for _, role := range list.List {
		if role.Description != "inbAI service" {
			continue
		}
		perms := map[string]bool{}
		for name, enabled := range role.EnabledPermissions {
			if enabled {
				perms[name] = true
			}
		}
		return serviceRole{id: role.ID, perms: perms}
	}
	t.Fatalf("no inbAI service role in %s", got[0])
	return serviceRole{}
}

// setServiceLimit gives the inbAI service role the permission that lifts
// Stalwart's limit on calls at the same moment, or takes it away, as an
// install from before it had it.
func setServiceLimit(t *testing.T, admin stalwartCall, on bool) {
	t.Helper()
	role := findServiceRole(t, admin)
	if on {
		role.perms["unlimitedRequests"] = true
	} else {
		delete(role.perms, "unlimitedRequests")
	}
	set := admin.methods(t, []any{"x:Role/set", map[string]any{"update": map[string]any{role.id: map[string]any{"enabledPermissions": role.perms}}}, "s"})
	if !strings.Contains(string(set[0]), `"updated"`) || strings.Contains(string(set[0]), "notUpdated\":{\"") {
		t.Fatalf("role update %s", set[0])
	}
}

// serviceRoleHolds checks that init gave the service role the limit
// permission and not the one that lifts the upload size cap, so the uploads
// that passed did so without it.
func serviceRoleHolds(t *testing.T, admin stalwartCall) {
	t.Helper()
	role := findServiceRole(t, admin)
	if !role.perms["unlimitedRequests"] || role.perms["unlimitedUploads"] {
		t.Fatalf("service role after init: unlimitedRequests %v, unlimitedUploads %v", role.perms["unlimitedRequests"], role.perms["unlimitedUploads"])
	}
}

// senderThrottle reads the stored throttle for one sender domain and one
// recipient, as Stalwart returns it.
func senderThrottle(t *testing.T, admin stalwartCall) (id string, rate struct{ Count, Period float64 }, match string) {
	t.Helper()
	query := admin.methods(t, []any{"x:MtaInboundThrottle/query", map[string]any{}, "q"})
	var ids struct {
		IDs []string `json:"ids"`
	}
	_ = json.Unmarshal(query[0], &ids)
	got := admin.methods(t, []any{"x:MtaInboundThrottle/get", map[string]any{"ids": ids.IDs}, "g"})
	t.Logf("stored inbound throttles: %s", got[0])
	var list struct {
		List []struct {
			ID    string          `json:"id"`
			Key   map[string]bool `json:"key"`
			Match struct {
				Match map[string]any `json:"match"`
				Else  string         `json:"else"`
			} `json:"match"`
			Rate struct{ Count, Period float64 } `json:"rate"`
		} `json:"list"`
	}
	if err := json.Unmarshal(got[0], &list); err != nil {
		t.Fatal(err)
	}
	for _, one := range list.List {
		if len(one.Key) == 2 && one.Key["senderDomain"] && one.Key["rcpt"] {
			if len(one.Match.Match) != 0 {
				return one.ID, one.Rate, "other"
			}
			return one.ID, one.Rate, one.Match.Else
		}
	}
	t.Fatalf("no sender to recipient throttle in %s", got[0])
	return "", rate, ""
}

// senderRateIsRaisedByInit checks the stored rate after init, after the rate
// is set back to 25 and init runs again, and after an operator sets 50.
func senderRateIsRaisedByInit(t *testing.T, admin stalwartCall, initAgain func()) {
	t.Helper()
	expect := func(step string, count float64) {
		t.Helper()
		_, rate, match := senderThrottle(t, admin)
		if rate.Count != count || rate.Period != 3600000 || match != "is_empty(authenticated_as)" {
			t.Fatalf("%s: stored rate %v per %v ms, match %q, want %v per 3600000 ms and the signed-out match", step, rate.Count, rate.Period, match, count)
		}
	}
	setRate := func(count int) {
		t.Helper()
		id, _, _ := senderThrottle(t, admin)
		set := admin.methods(t, []any{"x:MtaInboundThrottle/set", map[string]any{"update": map[string]any{
			id: map[string]any{"rate": map[string]any{"count": count, "period": 3600000}},
		}}, "s"})
		if !strings.Contains(string(set[0]), `"updated"`) || strings.Contains(string(set[0]), "notUpdated\":{\"") {
			t.Fatalf("throttle update %s", set[0])
		}
	}
	expect("after init", 100)
	setRate(25)
	initAgain()
	expect("25 set back, init again", 100)
	setRate(50)
	initAgain()
	expect("50 set by the operator, init again", 50)
	setRate(100)
}

// initRemovesTheEarlierKey removes the API key from the test's own config
// file, runs init again, and expects a different key in the file, the real
// server to refuse a call with the earlier key, and the same call with the
// new key to work. Stalwart is in recovery mode here, as for a rerun of init.
func initRemovesTheEarlierKey(t *testing.T, cfgPath, base string, initAgain func()) {
	t.Helper()
	earlier := serviceKey(t, cfgPath)
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	delete(file, "apiKey")
	raw, err = json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	initAgain()
	current := serviceKey(t, cfgPath)
	if current == earlier {
		t.Fatal("init kept the earlier key, so it issued no new one")
	}
	echo := []byte(`{"using":["urn:ietf:params:jmap:core"],"methodCalls":[["Core/echo",{},"e"]]}`)
	code, _, err := stalwartCall{base: base, apiKey: earlier}.post(stalwartHTTP(), echo)
	if err != nil {
		t.Fatal(err)
	}
	if code != http.StatusUnauthorized && code != http.StatusForbidden {
		t.Fatalf("a call with the earlier key got HTTP %d, want 401 or 403", code)
	}
	code, _, err = stalwartCall{base: base, apiKey: current}.post(stalwartHTTP(), echo)
	if err != nil || code != http.StatusOK {
		t.Fatalf("a call with the new key got HTTP %d, %v", code, err)
	}
	t.Logf("earlier key refused, new key accepted")
}

// defaultFileLogIsTurnedOff stores a file log target shaped like Stalwart's
// default, runs init again, and expects that target to be kept with enable
// false and its path and prefix unchanged, next to the one stdout target.
// A fresh install stores no file target before init, so the test makes one.
func defaultFileLogIsTurnedOff(t *testing.T, admin stalwartCall, initAgain func()) {
	t.Helper()
	set := admin.methods(t, []any{"x:Tracer/set", map[string]any{"create": map[string]any{
		"f": map[string]any{"@type": "Log", "enable": true, "path": "/var/log/stalwart", "prefix": "stalwart.log"},
	}}, "c"})
	var created struct {
		Created map[string]struct {
			ID string `json:"id"`
		} `json:"created"`
	}
	if err := json.Unmarshal(set[0], &created); err != nil || created.Created["f"].ID == "" {
		t.Fatalf("file log target create %s: %v", set[0], err)
	}
	id := created.Created["f"].ID
	initAgain()
	got := admin.methods(t, []any{"x:Tracer/get", map[string]any{"ids": []string{id}}, "g"})
	var list struct {
		List []struct {
			Type   string `json:"@type"`
			Enable bool   `json:"enable"`
			Path   string `json:"path"`
			Prefix string `json:"prefix"`
		} `json:"list"`
	}
	if err := json.Unmarshal(got[0], &list); err != nil || len(list.List) != 1 {
		t.Fatalf("file log target %s is gone after init: %v", id, err)
	}
	file := list.List[0]
	t.Logf("file log target after init: %+v", file)
	if file.Type != "Log" || file.Enable || file.Path != "/var/log/stalwart" || file.Prefix != "stalwart.log" {
		t.Fatalf("file log target %+v after init, want a Log target with enable false and the same path and prefix", file)
	}
	oneStdoutLog(t, admin)
}
