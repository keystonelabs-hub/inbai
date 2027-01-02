// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/auth"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// partlyMail takes every message and refuses the recipients in refused. With err set it takes none.
type partlyMail struct {
	*fakeMail
	refused []mailbackend.Refusal
	err     error
}

func (m *partlyMail) Deliver(ctx context.Context, msg mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	if m.err != nil {
		return nil, m.err
	}
	_, err := m.fakeMail.Deliver(ctx, msg)
	return m.refused, err
}

func ccServer(t *testing.T) (*httptest.Server, *partlyMail) {
	t.Helper()
	mail := &partlyMail{fakeMail: &fakeMail{messages: []mailbackend.Message{{ID: "m", Subject: "hello", From: "ada@example.org"}}}}
	srv := httptest.NewServer((&Server{
		Service: service.New(mail), Directory: auth.NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787"),
		Token: "operator-token", Issuer: "http://127.0.0.1:8787", Domain: "example.com",
	}).Handler())
	t.Cleanup(srv.Close)
	return srv, mail
}

const (
	sendPath  = "/v1/inboxes/inbox-a/messages"
	replyPath = "/v1/inboxes/inbox-a/messages/m/reply"
)

func TestSendAndReplyTakeCcAndBcc(t *testing.T) {
	srv, mail := ccServer(t)
	for path, body := range map[string]string{
		sendPath:  `{"to":"ada@example.org","cc":["bob@example.org"],"bcc":["cat@example.org","dan@example.org"],"subject":"hi","text":"x"}`,
		replyPath: `{"cc":["bob@example.org"],"bcc":["cat@example.org","dan@example.org"],"text":"x"}`,
	} {
		mail.last = mailbackend.Outbound{}
		expectStatus(t, operatorJSON(t, srv.URL, http.MethodPost, path, body), http.StatusAccepted, path)
		if mail.last.To != "ada@example.org" || !reflect.DeepEqual(mail.last.Cc, []string{"bob@example.org"}) || !reflect.DeepEqual(mail.last.Bcc, []string{"cat@example.org", "dan@example.org"}) {
			t.Errorf("%s delivered %+v", path, mail.last)
		}
		sent := mail.sent
		for _, field := range []string{"cc", "bcc"} {
			for _, value := range []string{`"bob@example.org"`, `[1]`, `{"a":"b"}`, `[["bob@example.org"]]`, `["not an address"]`} {
				expectStatus(t, operatorJSON(t, srv.URL, http.MethodPost, path, `{"to":"ada@example.org","text":"x","`+field+`":`+value+`}`), http.StatusBadRequest, path+" "+field+" "+value)
			}
		}
		expectStatus(t, operatorJSON(t, srv.URL, http.MethodPost, path, `{"to":"ada@example.org","text":"x","ccc":[]}`), http.StatusBadRequest, "unknown field")
		if mail.sent != sent {
			t.Errorf("%s sent %d bad requests", path, mail.sent-sent)
		}
	}
}

func TestCcAndBccOnAReplyNeedSendOverREST(t *testing.T) {
	srv, mail := ccServer(t)
	token := grantedToken(t, srv.URL, "ada", "reply")
	for _, body := range []string{`{"cc":["bob@example.org"],"text":"x"}`, `{"bcc":["bob@example.org"],"text":"x"}`, `{"bcc":["not an address"],"text":"x"}`} {
		expectStatus(t, agentJSON(t, srv.URL, token, http.MethodPost, replyPath, body), http.StatusForbidden, body)
	}
	if mail.sent != 0 {
		t.Fatalf("sent %d", mail.sent)
	}
	expectStatus(t, agentJSON(t, srv.URL, token, http.MethodPost, replyPath, `{"cc":[],"bcc":[],"text":"x"}`), http.StatusAccepted, "empty lists")
	var me service.Me
	mustJSON(t, agentGet(t, srv.URL, token, "/v1/me"), &me)
	if me.MaxRecipients != service.MaxRecipients {
		t.Errorf("maxRecipients %d", me.MaxRecipients)
	}
}

func TestTheAnswerListsTheRefusedRecipients(t *testing.T) {
	srv, mail := ccServer(t)
	for _, path := range []string{sendPath, replyPath} {
		const body = `{"to":"ada@example.org","cc":["bob@example.org"],"text":"x"}`
		answer := func(key string) (int, map[string]any) {
			res := call(t, srv.URL, http.MethodPost, path, "operator-token", body, key)
			raw := readBody(t, res)
			for name := range res.Header {
				if strings.Contains(res.Header.Get(name), "bob") {
					t.Errorf("header %s names the refused recipient", name)
				}
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatalf("%s: %v", raw, err)
			}
			return res.StatusCode, got
		}
		mail.refused = nil
		if status, got := answer("none"); status != http.StatusAccepted || !reflect.DeepEqual(got, map[string]any{"status": "submitted"}) {
			t.Errorf("%s with none refused: %d %v", path, status, got)
		}
		mail.refused = []mailbackend.Refusal{{Address: "bob@example.org", Reason: "550 no such user"}}
		want := map[string]any{"status": "submitted", "refused": []any{map[string]any{"address": "bob@example.org", "reason": "550 no such user"}}}
		sent := mail.sent
		for _, when := range []string{"first", "repeat"} {
			if status, got := answer("k"); status != http.StatusAccepted || !reflect.DeepEqual(got, want) {
				t.Errorf("%s %s: %d %v, want %v", path, when, status, got, want)
			}
		}
		if mail.sent != sent+1 {
			t.Errorf("%s sent %d times", path, mail.sent-sent)
		}
	}
}

func TestMCPSendAndReplyTakeCcAndBcc(t *testing.T) {
	srv, mail := ccServer(t)
	for tool, args := range map[string]string{
		"send_message":  `"inbox":"inbox-a","to":"ada@example.org","subject":"hi","text":"x"`,
		"reply_message": `"inbox":"inbox-a","messageId":"m","text":"x"`,
	} {
		mail.last, mail.refused = mailbackend.Outbound{}, nil
		with := `{` + args + `,"cc":["bob@example.org"],"bcc":["cat@example.org","dan@example.org"]}`
		if got := mustSucceed(t, srv.URL, "operator-token", tool, with); got != "submitted" {
			t.Errorf("%s answered %s", tool, got)
		}
		if mail.last.To != "ada@example.org" || !reflect.DeepEqual(mail.last.Cc, []string{"bob@example.org"}) || !reflect.DeepEqual(mail.last.Bcc, []string{"cat@example.org", "dan@example.org"}) {
			t.Errorf("%s delivered %+v", tool, mail.last)
		}

		mail.refused = []mailbackend.Refusal{{Address: "cat@example.org", Reason: "550 no <such> user"}}
		var got map[string]any
		if err := json.Unmarshal([]byte(mustSucceed(t, srv.URL, "operator-token", tool, with)), &got); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"status": "submitted", "refused": []any{map[string]any{"address": "cat@example.org", "reason": "550 no <such> user"}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s answered %v, want %v", tool, got, want)
		}

		sent := mail.sent
		for _, field := range []string{"cc", "bcc"} {
			for value, want := range map[string]string{
				`"bob@example.org"`:   field + " must be an array of strings",
				`["a@example.org",1]`: field + " must be an array of strings",
				`["not an address"]`:  "the address in " + field + ` is "not an address"`,
			} {
				if text, isErr := callTool(t, srv.URL, "operator-token", tool, `{`+args+`,"`+field+`":`+value+`}`); !isErr || !strings.Contains(text, want) {
					t.Errorf("%s %s %s: %q, want %q", tool, field, value, text, want)
				}
			}
		}
		if mail.sent != sent {
			t.Errorf("%s sent %d bad calls", tool, mail.sent-sent)
		}
	}
}

func TestCcAndBccOnAReplyWithoutToNeedRead(t *testing.T) {
	srv, mail := ccServer(t)
	token := grantedToken(t, srv.URL, "ada", "reply")
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodPost, "/v1/grants", `{"agent":"ada","inbox":"inbox-a","permission":"send"}`), http.StatusCreated, "grant")
	const want = "a reply with cc or bcc and no to needs read on this inbox"
	for _, lists := range []string{`"cc":["bob@example.org"]`, `"bcc":["bob@example.org"]`} {
		resp := agentJSON(t, srv.URL, token, http.MethodPost, replyPath, `{"text":"x",`+lists+`}`)
		status, body := resp.StatusCode, readBody(t, resp)
		if status != http.StatusForbidden || !strings.Contains(body, want) {
			t.Errorf("%s over REST: %d %s", lists, status, body)
		}
		if text, isErr := callTool(t, srv.URL, token, "reply_message", `{"inbox":"inbox-a","messageId":"m","text":"x",`+lists+`}`); !isErr || !strings.Contains(text, want) {
			t.Errorf("%s over MCP: %q", lists, text)
		}
	}
	if mail.sent != 0 {
		t.Fatalf("sent %d", mail.sent)
	}
	const wantSubject = "a reply to another recipient with no subject needs read on this inbox"
	for _, payload := range []string{
		`{"text":"x","to":"bob@example.org"}`,
		`{"text":"x","to":"ada@example.org","cc":["bob@example.org"]}`,
	} {
		resp := agentJSON(t, srv.URL, token, http.MethodPost, replyPath, payload)
		if status, body := resp.StatusCode, readBody(t, resp); status != http.StatusForbidden || !strings.Contains(body, wantSubject) {
			t.Errorf("%s over REST: %d %s", payload, status, body)
		}
	}
	if text, isErr := callTool(t, srv.URL, token, "reply_message", `{"inbox":"inbox-a","messageId":"m","text":"x","to":"bob@example.org"}`); !isErr || !strings.Contains(text, wantSubject) {
		t.Errorf("different to without subject over MCP: %q", text)
	}
	if mail.sent != 0 {
		t.Fatalf("sent %d", mail.sent)
	}
	mustSucceed(t, srv.URL, token, "reply_message", `{"inbox":"inbox-a","messageId":"m","text":"x","to":"ada@example.org","cc":["bob@example.org"],"subject":"hi"}`)
}

func TestCcAndBccOnAReplyNeedSendOverMCP(t *testing.T) {
	srv, mail := ccServer(t)
	token := grantedToken(t, srv.URL, "ada", "reply")
	for _, lists := range []string{`"cc":["bob@example.org"]`, `"bcc":["bob@example.org"]`, `"bcc":["not an address"]`} {
		args := `{"inbox":"inbox-a","messageId":"m","text":"x",` + lists + `}`
		if text, isErr := callTool(t, srv.URL, token, "reply_message", args); !isErr || !strings.Contains(text, "cc and bcc on a reply need send on this inbox") {
			t.Errorf("%s: %q", lists, text)
		}
	}
	if mail.sent != 0 {
		t.Fatalf("sent %d", mail.sent)
	}
	mustSucceed(t, srv.URL, token, "reply_message", `{"inbox":"inbox-a","messageId":"m","text":"x","cc":[],"bcc":[]}`)
	if got := mustSucceed(t, srv.URL, token, "whoami", `{}`); !strings.Contains(got, `"maxRecipients":50`) {
		t.Errorf("whoami %s", got)
	}
}

// The agent may reply but not read, and did not write where the reply goes. Neither transport
// tells it, in the refused list or in an error.
func TestAReplyOverRESTAndMCPDoesNotNameTheSender(t *testing.T) {
	srv, mail := ccServer(t)
	replies, reads := grantedToken(t, srv.URL, "replies", "reply"), grantedToken(t, srv.URL, "reads", "reply")
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodPost, "/v1/grants", `{"agent":"reads","inbox":"inbox-a","permission":"read"}`), http.StatusCreated, "grant")
	both := func(token string) map[string]string {
		text, _ := callTool(t, srv.URL, token, "reply_message", `{"inbox":"inbox-a","messageId":"m","text":"x"}`)
		return map[string]string{"rest": readBody(t, agentJSON(t, srv.URL, token, http.MethodPost, replyPath, `{"text":"x"}`)), "mcp": text}
	}
	for name, set := range map[string]func(){
		"refused": func() {
			mail.refused = []mailbackend.Refusal{{Address: "ada@example.org", Reason: "550 <ada@example.org> unknown"}}
		},
		"all refused": func() {
			mail.err = &mailbackend.RefusedError{Type: "550", Description: "<ada@example.org> unknown"}
		},
	} {
		mail.refused, mail.err = nil, nil
		set()
		for over, text := range both(replies) {
			if strings.Contains(text, "ada@") || !strings.Contains(text, "the original sender") {
				t.Errorf("%s over %s without read: %s", name, over, text)
			}
		}
		for over, text := range both(reads) {
			if !strings.Contains(text, "ada@example.org") {
				t.Errorf("%s over %s with read: %s", name, over, text)
			}
		}
	}
}
