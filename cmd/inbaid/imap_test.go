// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/jobs"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/imap"
	"github.com/keystonelabs-hub/inbai/internal/mcp"
	"github.com/keystonelabs-hub/inbai/internal/service"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

func TestIMAPRetentionIsOffUnlessTheOperatorOptsIn(t *testing.T) {
	cases := []struct {
		name    string
		env     string
		stored  string
		days    int
		deleted int
	}{
		{name: "default keeps mail", days: 0, deleted: 0},
		{name: "env opts in", env: "30", days: 30, deleted: 1},
		{name: "stored period opts in", stored: `{"days":14}`, days: 14, deleted: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stores atomic.Int32
			imapAddr := fakeIMAP(t, &stores)
			base := startIMAPServe(t, imapAddr, tc.env)
			if tc.stored != "" {
				call(t, http.MethodPut, base+"/v1/retention", tc.stored, nil)
			}
			var run struct {
				Deleted int `json:"deleted"`
			}
			call(t, http.MethodPost, base+"/v1/retention/run", "", &run)
			if run.Deleted != tc.deleted {
				t.Fatalf("deleted %d, want %d", run.Deleted, tc.deleted)
			}
			if tc.deleted == 0 && stores.Load() != 0 {
				t.Fatalf("flagged %d messages deleted", stores.Load())
			}
			var got struct {
				Days int `json:"days"`
			}
			call(t, http.MethodGet, base+"/v1/retention", "", &got)
			if got.Days != tc.days {
				t.Fatalf("reported %d days, want %d", got.Days, tc.days)
			}
		})
	}
}

func TestIMAPRetentionRejectsABadValue(t *testing.T) {
	for _, value := range []string{"-1", "thirty", "36501", "9223372036854775807", "9223372036854775808"} {
		var stdout, stderr bytes.Buffer
		code := run([]string{"serve"}, &stdout, &stderr, func(key string) string {
			switch key {
			case "INBAI_OPERATOR_TOKEN":
				return "0123456789abcdef0123456789abcdef0123"
			case "INBAI_MAIL":
				return "imap"
			case "INBAI_DOMAIN":
				return "example.com"
			case "INBAI_RETENTION_DAYS":
				return value
			default:
				return ""
			}
		})
		if code != 2 || !strings.Contains(stderr.String(), "INBAI_RETENTION_DAYS") {
			t.Fatalf("%q exit %d stderr %s", value, code, stderr.String())
		}
	}
}

func TestIMAPTLSAliasStillMeansImplicitTLSOnBoth(t *testing.T) {
	env := map[string]string{
		"INBAI_IMAP_ADDRESS": "mail.example.com:993",
		"INBAI_SMTP_ADDRESS": "mail.example.com:465",
		"INBAI_IMAP_TLS":     "1",
	}
	var stderr bytes.Buffer
	cfg := imapConfig(func(key string) string { return env[key] }, &stderr)
	if cfg.IMAPSecurity != "tls" || cfg.SMTPSecurity != "tls" {
		t.Fatalf("imap %q smtp %q", cfg.IMAPSecurity, cfg.SMTPSecurity)
	}
	if !strings.Contains(stderr.String(), "INBAI_IMAP_TLS=1 is deprecated") {
		t.Fatalf("stderr %s", stderr.String())
	}
	env["INBAI_SMTP_SECURITY"] = "starttls"
	if cfg := imapConfig(func(key string) string { return env[key] }, io.Discard); cfg.IMAPSecurity != "tls" || cfg.SMTPSecurity != "starttls" {
		t.Fatalf("explicit setting lost to the alias: imap %q smtp %q", cfg.IMAPSecurity, cfg.SMTPSecurity)
	}
	stderr.Reset()
	if cfg := imapConfig(func(string) string { return "" }, &stderr); cfg.IMAPSecurity != "" || cfg.SMTPSecurity != "" || stderr.Len() != 0 {
		t.Fatalf("no alias: %+v stderr %s", cfg, stderr.String())
	}
}

func TestIMAPModeIgnoresTheStalwartInsecureFlag(t *testing.T) {
	env := map[string]string{"INBAI_TLS_INSECURE": "1"}
	var stderr bytes.Buffer
	if cfg := imapConfig(func(key string) string { return env[key] }, &stderr); cfg.InsecureTLS {
		t.Fatal("INBAI_TLS_INSECURE turned off IMAP certificate checks")
	}
	if !strings.Contains(stderr.String(), "INBAI_TLS_INSECURE applies to Stalwart mode only") {
		t.Fatalf("stderr %s", stderr.String())
	}
	env = map[string]string{"INBAI_IMAP_TLS_INSECURE": "1"}
	stderr.Reset()
	if cfg := imapConfig(func(key string) string { return env[key] }, &stderr); !cfg.InsecureTLS {
		t.Fatal("INBAI_IMAP_TLS_INSECURE=1 kept certificate checks")
	}
	if !strings.Contains(stderr.String(), "certificates are not verified") {
		t.Fatalf("stderr %s", stderr.String())
	}
}

func TestIMAPPlaintextLoginToARemoteHostStopsStartup(t *testing.T) {
	accounts := filepath.Join(t.TempDir(), "accounts.json")
	if err := os.WriteFile(accounts, []byte(`{"ada":{"user":"ada@example.com","password":"secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"INBAI_OPERATOR_TOKEN": "0123456789abcdef0123456789abcdef0123",
		"INBAI_MAIL":           "imap",
		"INBAI_DOMAIN":         "example.com",
		"INBAI_IMAP_ADDRESS":   "mail.example.com:143",
		"INBAI_SMTP_ADDRESS":   "mail.example.com:587",
		"INBAI_IMAP_SECURITY":  "none",
		"INBAI_IMAP_ACCOUNTS":  accounts,
	}
	// The address cannot be bound, so a build that accepts the setting exits
	// instead of serving.
	var stdout, stderr bytes.Buffer
	code := run([]string{"serve", "--addr", "127.0.0.1:-1"}, &stdout, &stderr, func(key string) string { return env[key] })
	if code != 2 || !strings.Contains(stderr.String(), "INBAI_ALLOW_PLAINTEXT_AUTH") {
		t.Fatalf("exit %d stderr %s", code, stderr.String())
	}
}

// The IMAP backend creates no inboxes, so a registered agent could do nothing: registration
// is unavailable in IMAP mode, with or without a database.
func TestIMAPModeRefusesRegistration(t *testing.T) {
	envs := map[string]map[string]string{"no database": {}}
	if os.Getenv("INBAI_TEST_DATABASE") != "" {
		openTestDatabase(t) // takes the lock
		dsn, _ := serveSchema(t, "inbaid_imap_register_test")
		envs["database"] = map[string]string{"INBAI_DATABASE_URL": dsn}
	}
	for name, extra := range envs {
		t.Run(name, func(t *testing.T) {
			base := startIMAPServeEnv(t, fakeIMAP(t, new(atomic.Int32)), extra)
			resp, err := http.Post(base+"/v1/register", "application/json", strings.NewReader(`{"code":"ABCD-EFGH-JKMN-PQRS"}`))
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), "Stalwart") {
				t.Fatalf("register %d %s", resp.StatusCode, body)
			}
		})
	}
}

// eachLog runs a test on the memory log, and on PostgreSQL when INBAI_TEST_DATABASE is set.
func eachLog(t *testing.T, test func(t *testing.T, log store.Log)) {
	t.Run("memory", func(t *testing.T) { test(t, &store.Memory{}) })
	t.Run("postgres", func(t *testing.T) { test(t, openTestDatabase(t)) })
}

// openTestDatabase opens INBAI_TEST_DATABASE without cursor rows. The lock is the one
// the other packages take.
func openTestDatabase(t *testing.T) *store.Postgres {
	t.Helper()
	dsn := os.Getenv("INBAI_TEST_DATABASE")
	if dsn == "" {
		t.Skip("INBAI_TEST_DATABASE is not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(424242)`); err != nil {
		t.Fatal(err)
	}
	log, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(log.Close)
	if _, err := conn.Exec(ctx, `TRUNCATE inbox_cursor, mail_event, webhook_delivery`); err != nil {
		t.Fatal(err)
	}
	return log
}

// openAccounts opens the backend on an account file with these logins by account id.
func openAccounts(t *testing.T, addr string, users map[string]string) *imap.Backend {
	t.Helper()
	return openAccountsOn(t, addr, addr, users)
}

func openAccountsOn(t *testing.T, imapAddr, smtpAddr string, users map[string]string) *imap.Backend {
	t.Helper()
	logins := map[string]imap.Login{}
	for id, user := range users {
		logins[id] = imap.Login{User: user, Password: "secret"}
	}
	raw, err := json.Marshal(logins)
	if err != nil {
		t.Fatal(err)
	}
	accounts := filepath.Join(t.TempDir(), "accounts.json")
	if err := os.WriteFile(accounts, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	backend, err := imap.Open(imap.Config{
		IMAP: imapAddr, SMTP: smtpAddr, IMAPSecurity: "none", SMTPSecurity: "none", Accounts: accounts,
	})
	if err != nil {
		t.Fatal(err)
	}
	return backend
}

// noMailServer refuses connections, so a call that logs in fails.
const noMailServer = "127.0.0.1:1"

func watch(t *testing.T, log store.Log, users map[string]string) {
	t.Helper()
	if err := watchAccounts(context.Background(), log, events.New(log), openAccounts(t, noMailServer, users), io.Discard); err != nil {
		t.Fatal(err)
	}
}

func wantInboxes(t *testing.T, log store.Log, want ...string) {
	t.Helper()
	got, err := log.Inboxes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("cursor rows %q, want %q", got, want)
	}
}

func TestIMAPAccountsGetACursorRowAtStartup(t *testing.T) {
	eachLog(t, func(t *testing.T, log store.Log) {
		ctx := context.Background()
		// More accounts than one page. Two share a login, and two have a login that is
		// not an address: the file may say so, and startup must go on.
		users := map[string]string{"ada": " Ada@Example.com ", "ada-again": "ada@example.com", "bob": "bob", "eve": "eve"}
		var want []string
		for i := range 2 * mailbackend.MaxLimit {
			id := fmt.Sprintf("user%03d", i)
			users[id] = id + "@example.com"
		}
		for id := range users {
			want = append(want, id)
		}
		slices.Sort(want)
		watch(t, log, users)
		wantInboxes(t, log, want...)
		watch(t, log, users)
		wantInboxes(t, log, want...)

		if got, ok, err := log.InboxByAddress(ctx, "user150@example.com"); err != nil || !ok || got != "user150" {
			t.Fatalf("user150 address: %q %v %v", got, ok, err)
		}
		if got, ok, err := log.InboxByAddress(ctx, "ada@example.com"); err != nil || !ok || !strings.HasPrefix(got, "ada") {
			t.Fatalf("shared address: %q %v %v", got, ok, err)
		}
		if got, ok, err := log.InboxByAddress(ctx, "bob"); err != nil || ok {
			t.Fatalf("a login that is not an address was bound to %q, err %v", got, err)
		}
	})
}

func TestIMAPNewMailReachesTheEventFeed(t *testing.T) {
	eachLog(t, func(t *testing.T, log store.Log) {
		ctx := context.Background()
		uidNext := new(atomic.Int32)
		uidNext.Store(9)
		backend := openAccounts(t, fakeIMAPAt(t, new(atomic.Int32), uidNext), map[string]string{"ada": "ada@example.com"})
		feed := events.New(log)
		svc := service.New(backend)
		svc.SetFeed(feed)
		if err := watchAccounts(ctx, log, feed, backend, io.Discard); err != nil {
			t.Fatal(err)
		}
		operator := service.Caller{Operator: true}
		if err := feed.Sweep(ctx, backend); err != nil {
			t.Fatal(err)
		}
		if state, _, err := log.State(ctx, "ada"); err != nil || state != "3:9" {
			t.Fatalf("cursor after the first sweep %q, err %v", state, err)
		}
		if got, err := svc.Events(ctx, operator, "ada", 0, 0); err != nil || len(got) != 0 {
			t.Fatalf("the first sweep reported old mail: %+v err %v", got, err)
		}

		uidNext.Store(10)
		// A restart keeps the cursor, so mail that came while inbaid was down is reported.
		if err := watchAccounts(ctx, log, feed, backend, io.Discard); err != nil {
			t.Fatal(err)
		}
		if err := feed.Sweep(ctx, backend); err != nil {
			t.Fatal(err)
		}
		got, err := svc.Events(ctx, operator, "ada", 0, 0)
		if err != nil || len(got) != 1 || got[0].Kind != "created" || got[0].MessageID != "3.9" {
			t.Fatalf("events %+v err %v", got, err)
		}
		after := int64(0)
		changes, _, err := mcp.ServiceBox{Service: svc, Caller: operator}.Wait(ctx, "ada", &after, 0)
		if err != nil || len(changes) != 1 || changes[0].Kind != "created" || changes[0].ID != "3.9" {
			t.Fatalf("wait_for_message %+v err %v", changes, err)
		}
	})
}

func TestIMAPAccountRemovedFromTheFileLosesItsCursor(t *testing.T) {
	eachLog(t, func(t *testing.T, log store.Log) {
		ctx := context.Background()
		watch(t, log, map[string]string{"ada": "ada@example.com", "bob": "bob@example.com"})
		for _, id := range []string{"ada", "bob"} {
			if err := log.Put(ctx, id, "", "3:9", []store.Record{{MessageID: "8", Kind: "created"}}); err != nil {
				t.Fatal(err)
			}
		}
		// Rows of Stalwart mode in the same database: one with a JMAP state, and one
		// whose first read of the mailbox failed.
		if err := log.Put(ctx, "stalwart-a", "a@example.com", "sabc", nil); err != nil {
			t.Fatal(err)
		}
		if err := log.Remember(ctx, "stalwart-b", "b@example.com"); err != nil {
			t.Fatal(err)
		}

		watch(t, log, map[string]string{"ada": "ada@example.com"})
		wantInboxes(t, log, "ada", "stalwart-a", "stalwart-b")
		if state, _, err := log.State(ctx, "ada"); err != nil || state != "3:9" {
			t.Fatalf("ada cursor %q err %v", state, err)
		}
		if state, _, err := log.State(ctx, "stalwart-a"); err != nil || state != "sabc" {
			t.Fatalf("Stalwart cursor %q err %v", state, err)
		}
		if got, ok, err := log.InboxByAddress(ctx, "a@example.com"); err != nil || !ok || got != "stalwart-a" {
			t.Fatalf("Stalwart address: %q %v %v", got, ok, err)
		}
		if got, err := log.Since(ctx, "bob", 0, 0); err != nil || len(got) != 1 {
			t.Fatalf("logged events of the removed account: %+v err %v", got, err)
		}
	})
}

// An account id may be the id of an inbox Stalwart mode made in the same database.
func TestIMAPAccountWithTheIDOfAStalwartInboxLeavesItAlone(t *testing.T) {
	eachLog(t, func(t *testing.T, log store.Log) {
		ctx := context.Background()
		if err := log.Put(ctx, "c", "stalwart@example.com", "sabc", nil); err != nil {
			t.Fatal(err)
		}
		if err := log.Put(ctx, "ada", "old@example.com", "3:9", nil); err != nil {
			t.Fatal(err)
		}
		backend := openAccounts(t, noMailServer, map[string]string{"ada": "ada@example.com", "bob": "bob@example.com", "c": "imap@example.com"})
		var stderr bytes.Buffer
		if err := watchAccounts(ctx, log, events.New(log), backend, &stderr); err != nil {
			t.Fatal(err)
		}
		if got, ok, err := log.InboxByAddress(ctx, "stalwart@example.com"); err != nil || !ok || got != "c" {
			t.Fatalf("Stalwart address: %q %v %v", got, ok, err)
		}
		if got, ok, err := log.InboxByAddress(ctx, "imap@example.com"); err != nil || ok {
			t.Fatalf("the account's address was bound to %q, err %v", got, err)
		}
		if state, _, err := log.State(ctx, "c"); err != nil || state != "sabc" {
			t.Fatalf("Stalwart cursor %q err %v", state, err)
		}
		for _, id := range []string{"ada", "bob"} {
			if got, ok, err := log.InboxByAddress(ctx, id+"@example.com"); err != nil || !ok || got != id {
				t.Fatalf("%s address: %q %v %v", id, got, ok, err)
			}
		}
		if got := stderr.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, `account "c" gets no events`) {
			t.Fatalf("stderr %q", got)
		}
	})
}

// refuseBob is a fake mail server that refuses bob's login, and the count of those logins.
func refuseBob(t *testing.T) (addr string, refused *atomic.Int32) {
	t.Helper()
	uidNext := new(atomic.Int32)
	uidNext.Store(9)
	refused = new(atomic.Int32)
	return fakeIMAPLogin(t, new(atomic.Int32), uidNext, func(cmd string) bool {
		if strings.Contains(cmd, "bob@example.com") {
			refused.Add(1)
			return false
		}
		return true
	}), refused
}

func TestIMAPSweepDoesNotRepeatARefusedLogin(t *testing.T) {
	ctx := context.Background()
	log := &store.Memory{}
	addr, refused := refuseBob(t)
	backend := openAccounts(t, addr, map[string]string{"ada": "ada@example.com", "bob": "bob@example.com", "cleo": "cleo@example.com"})
	feed := events.New(log)
	if err := watchAccounts(ctx, log, feed, backend, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := feed.Sweep(ctx, backend); !errors.Is(err, mailbackend.ErrLoginRefused) || !strings.Contains(err.Error(), "inbox bob") {
		t.Fatalf("first sweep err %v", err)
	}
	for range 3 {
		if err := feed.Sweep(ctx, backend); err != nil {
			t.Fatal(err)
		}
	}
	if got := refused.Load(); got != 1 {
		t.Fatalf("four sweeps in a row made %d refused logins, want 1", got)
	}
	for _, id := range []string{"ada", "cleo"} {
		if state, _, err := log.State(ctx, id); err != nil || state != "3:9" {
			t.Fatalf("%s cursor %q err %v", id, state, err)
		}
	}
	// A request soon after gets the same answer, without a new login.
	if _, _, err := backend.List(ctx, "bob", mailbackend.Page{}); !errors.Is(err, mailbackend.ErrLoginRefused) || refused.Load() != 1 {
		t.Fatalf("list err %v after %d refused logins", err, refused.Load())
	}
}

// A send that is held back uses up neither the send limit nor its Idempotency-Key.
func TestIMAPSendHeldBackAfterARefusedLoginCountsAsNotSent(t *testing.T) {
	ctx := context.Background()
	addr, refused := refuseBob(t)
	svc := service.New(openAccounts(t, addr, map[string]string{"bob": "bob@example.com"}))
	svc.SetSendLimits(1, 1, 1, 1)
	operator := service.Caller{Operator: true}
	if _, _, err := svc.List(ctx, operator, "bob", mailbackend.Page{}); !errors.Is(err, mailbackend.ErrLoginRefused) {
		t.Fatalf("list err %v", err)
	}
	msg := mailbackend.Outbound{AccountID: "bob", From: "bob@example.com", To: "carl@example.net", Subject: "Hello", Body: "text"}
	for i, key := range []string{"first", "first", "second", "second"} {
		if _, err := svc.Deliver(ctx, operator, msg, key); !errors.Is(err, mailbackend.ErrLoginRefused) || errors.Is(err, mailbackend.ErrUnsure) {
			t.Fatalf("send %d err %v", i+1, err)
		}
	}
	if refused.Load() != 1 {
		t.Fatalf("%d refused logins, want 1", refused.Load())
	}
}

// refuseSends is a fake SMTP server that refuses every login, and the count of those logins.
func refuseSends(t *testing.T) (addr string, refused *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	refused = new(atomic.Int32)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				_, _ = io.WriteString(conn, "220 ready\r\n")
				for lines := bufio.NewScanner(conn); lines.Scan(); {
					reply := "250-localhost\r\n250 AUTH PLAIN\r\n"
					if strings.HasPrefix(lines.Text(), "AUTH") {
						refused.Add(1)
						reply = "535 5.7.8 no\r\n"
					}
					_, _ = io.WriteString(conn, reply)
				}
			}()
		}
	}()
	return ln.Addr().String(), refused
}

// An account that may read and not send keeps its events, also when an agent goes on sending.
func TestIMAPSweepGoesOnWhenOnlySendsAreRefused(t *testing.T) {
	ctx := context.Background()
	log := &store.Memory{}
	uidNext := new(atomic.Int32)
	uidNext.Store(9)
	smtpAddr, refused := refuseSends(t)
	backend := openAccountsOn(t, fakeIMAPAt(t, new(atomic.Int32), uidNext), smtpAddr, map[string]string{"ada": "ada@example.com"})
	feed := events.New(log)
	if err := watchAccounts(ctx, log, feed, backend, io.Discard); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if err := feed.Sweep(ctx, backend); err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("3:%d", uidNext.Load())
		if state, _, err := log.State(ctx, "ada"); err != nil || state != want {
			t.Fatalf("cursor %q err %v, want %s", state, err, want)
		}
		msg := mailbackend.Outbound{AccountID: "ada", From: "ada@example.com", To: "carl@example.net", Subject: "Hello", Body: "text"}
		if _, err := backend.Deliver(ctx, msg); !errors.Is(err, mailbackend.ErrLoginRefused) {
			t.Fatalf("send err %v", err)
		}
		uidNext.Add(1)
	}
	if refused.Load() != 1 {
		t.Fatalf("%d refused logins, want 1", refused.Load())
	}
}

func TestIMAPRetentionJobIsNotRetriedAfterARefusedLogin(t *testing.T) {
	ctx := context.Background()
	addr, refused := refuseBob(t)
	backend := openAccounts(t, addr, map[string]string{"bob": "bob@example.com"})
	q := &store.MemoryQueue{}
	worker := newWorker(q, service.New(backend), nil, backend, 30, nil, store.Retention{}, nil)
	if _, ok, err := q.Enqueue(ctx, jobs.KindRetentionSweep, "singleton", []byte("{}"), time.Now().UTC().Add(-time.Second)); err != nil || !ok {
		t.Fatalf("enqueue ok %v err %v", ok, err)
	}
	if ok, err := worker.RunOnce(ctx); err != nil || !ok {
		t.Fatalf("run ok %v err %v", ok, err)
	}
	if got := q.Jobs(); len(got) != 1 || !got[0].Failed || refused.Load() != 1 {
		t.Fatalf("jobs %+v after %d refused logins", got, refused.Load())
	}
}

// brokenLog is an event log whose database refuses writes.
type brokenLog struct {
	*store.Memory
}

func (brokenLog) Remember(context.Context, string, string) error { return errors.New("no connection") }

func TestIMAPCursorRowsReportADatabaseError(t *testing.T) {
	log := brokenLog{&store.Memory{}}
	backend := openAccounts(t, noMailServer, map[string]string{"ada": "ada@example.com"})
	if err := watchAccounts(context.Background(), log, events.New(log), backend, io.Discard); err == nil || !strings.Contains(err.Error(), "no connection") {
		t.Fatalf("err %v", err)
	}
}

// serveSchema makes a new schema in INBAI_TEST_DATABASE and opens it, so the tables are
// there before serve starts. serve has no shutdown, so its worker goes on sweeping after
// the test. In its own schema it cannot touch the rows of the tests that follow.
func serveSchema(t *testing.T, schema string) (string, *store.Postgres) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("INBAI_TEST_DATABASE"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE; CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	dsn, err := url.Parse(os.Getenv("INBAI_TEST_DATABASE"))
	if err != nil {
		t.Fatal(err)
	}
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	log, err := store.Open(ctx, dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(log.Close)
	return dsn.String(), log
}

func TestIMAPServeWatchesTheAccountFile(t *testing.T) {
	openTestDatabase(t) // skips without a database, and takes the lock
	dsn, log := serveSchema(t, "inbaid_imap_serve_test")
	startIMAPServeEnv(t, noMailServer, map[string]string{"INBAI_DATABASE_URL": dsn})
	wantInboxes(t, log, "ada")
}

// Without a database there is no feed, and both ways to read it say so.
func TestIMAPServeWithoutADatabaseHasNoEvents(t *testing.T) {
	base := startIMAPServe(t, noMailServer, "")
	for _, tc := range []struct {
		method, path, body, want string
		status                   int
	}{
		{http.MethodGet, "/v1/events?inbox=ada&after=0&timeout=0", "", "event store is not configured", http.StatusServiceUnavailable},
		{http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait_for_message","arguments":{"inbox":"ada","timeoutSeconds":0.01}}}`, `"isError":true`, http.StatusOK},
	} {
		req, err := http.NewRequest(tc.method, base+tc.path, strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer 0123456789abcdef0123456789abcdef0123")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Logf("%s: %d %s", tc.path, resp.StatusCode, body)
		if resp.StatusCode != tc.status || !strings.Contains(string(body), tc.want) {
			t.Fatalf("%s: %d %s, want %d with %s", tc.path, resp.StatusCode, body, tc.status, tc.want)
		}
	}
}

// The list shows the address each account logs in with, over REST and over MCP.
func TestIMAPServeListsTheAddressOfEachLogin(t *testing.T) {
	accounts := filepath.Join(t.TempDir(), "accounts.json")
	raw := `{"ada":{"user":"ada@example.com","password":"secret"},` +
		`"bea":{"user":"ada@home.example","password":"secret"},` +
		`"carl":{"user":"Carl@EXAMPLE.com","password":"secret"}}`
	if err := os.WriteFile(accounts, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	base := startIMAPServeEnv(t, noMailServer, map[string]string{"INBAI_IMAP_ACCOUNTS": accounts})
	want := []service.Inbox{
		{ID: "ada", Address: "ada@example.com"},
		{ID: "bea", Address: "ada@home.example"},
		{ID: "carl", Address: "Carl@example.com"},
	}
	same := func(a, b service.Inbox) bool { return a.ID == b.ID && a.Address == b.Address }
	var rest struct {
		Inboxes []service.Inbox `json:"inboxes"`
	}
	call(t, http.MethodGet, base+"/v1/inboxes", "", &rest)
	if !slices.EqualFunc(rest.Inboxes, want, same) {
		t.Fatalf("REST %+v, want %+v", rest.Inboxes, want)
	}
	var tool struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	call(t, http.MethodPost, base+"/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_inboxes","arguments":{}}}`, &tool)
	if len(tool.Result.Content) != 1 {
		t.Fatalf("MCP %+v", tool)
	}
	for _, inbox := range want {
		if !strings.Contains(tool.Result.Content[0].Text, `"`+inbox.Address+`"`) {
			t.Fatalf("MCP list lacks %s: %s", inbox.Address, tool.Result.Content[0].Text)
		}
	}
}

// startIMAPServe runs inbaid serve in IMAP mode without a database. The server
// keeps running until the test binary exits, because serve has no shutdown.
func startIMAPServe(t *testing.T, imapAddr, retention string) string {
	t.Helper()
	return startIMAPServeEnv(t, imapAddr, map[string]string{"INBAI_RETENTION_DAYS": retention})
}

func startIMAPServeEnv(t *testing.T, imapAddr string, extra map[string]string) string {
	t.Helper()
	accounts := filepath.Join(t.TempDir(), "accounts.json")
	if err := os.WriteFile(accounts, []byte(`{"ada":{"user":"ada@example.com","password":"secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	env := map[string]string{
		"INBAI_OPERATOR_TOKEN": "0123456789abcdef0123456789abcdef0123",
		"INBAI_MAIL":           "imap",
		"INBAI_DOMAIN":         "example.com",
		"INBAI_IMAP_ADDRESS":   imapAddr,
		"INBAI_SMTP_ADDRESS":   imapAddr,
		"INBAI_IMAP_ACCOUNTS":  accounts,
		"INBAI_IMAP_SECURITY":  "none",
		"INBAI_SMTP_SECURITY":  "none",
	}
	for k, v := range extra {
		env[k] = v
	}
	go run([]string{"serve", "--addr", addr}, io.Discard, io.Discard, func(key string) string { return env[key] })
	base := "http://" + addr
	deadline := time.Now().Add(30 * time.Second)
	for {
		resp, err := http.Get(base + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			return base
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func call(t *testing.T, method, url, body string, out any) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer 0123456789abcdef0123456789abcdef0123")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, url, resp.StatusCode, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s %s: %v %s", method, url, err, raw)
		}
	}
}

// fakeIMAP serves one INBOX message received in 2020 and counts UID STORE commands.
func fakeIMAP(t *testing.T, stores *atomic.Int32) string {
	t.Helper()
	uidNext := new(atomic.Int32)
	uidNext.Store(9)
	return fakeIMAPAt(t, stores, uidNext)
}

// fakeIMAPAt is fakeIMAP with a UIDNEXT the test raises to deliver a message. A
// search finds the message with the last UID.
func fakeIMAPAt(t *testing.T, stores, uidNext *atomic.Int32) string {
	t.Helper()
	return fakeIMAPLogin(t, stores, uidNext, func(string) bool { return true })
}

// fakeIMAPLogin is fakeIMAPAt with a login check. It answers NO to a LOGIN command
// that login turns down.
func fakeIMAPLogin(t *testing.T, stores, uidNext *atomic.Int32, login func(cmd string) bool) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				read := bufio.NewReader(conn)
				write := bufio.NewWriter(conn)
				say := func(format string, args ...any) { _, _ = fmt.Fprintf(write, format, args...) }
				say("* OK ready\r\n")
				_ = write.Flush()
				for {
					line, err := read.ReadString('\n')
					if err != nil {
						return
					}
					tag, cmd, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
					switch {
					case strings.HasPrefix(cmd, "LOGIN") && !login(cmd):
						say("%s NO [AUTHENTICATIONFAILED] wrong password\r\n", tag)
					case strings.HasPrefix(cmd, "SELECT"), strings.HasPrefix(cmd, "EXAMINE"):
						say("* OK [UIDVALIDITY 3] UIDs valid\r\n%s OK\r\n", tag)
					case strings.HasPrefix(cmd, "UID STORE"):
						stores.Add(1)
						say("%s OK\r\n", tag)
					case strings.HasPrefix(cmd, "UID SEARCH"):
						say("* SEARCH %d\r\n%s OK\r\n", uidNext.Load()-1, tag)
					case strings.HasPrefix(cmd, "STATUS"):
						say("* STATUS INBOX (UIDVALIDITY 3 UIDNEXT %d)\r\n%s OK\r\n", uidNext.Load(), tag)
					case strings.HasPrefix(cmd, "UID FETCH"):
						header := "Subject: Old\r\n\r\n"
						say("* 1 FETCH (UID 8 INTERNALDATE \"01-Jan-2020 00:00:00 +0000\" BODY[HEADER.FIELDS (SUBJECT)] {%d}\r\n%s)\r\n%s OK\r\n", len(header), header, tag)
					case strings.HasPrefix(cmd, "UID EXPUNGE"):
						say("* 1 EXPUNGE\r\n%s OK\r\n", tag)
					case strings.HasPrefix(cmd, "LOGOUT"):
						say("* BYE\r\n%s OK\r\n", tag)
						_ = write.Flush()
						return
					default:
						say("%s OK\r\n", tag)
					}
					_ = write.Flush()
				}
			}()
		}
	}()
	return ln.Addr().String()
}
