// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// methodErrorServer answers the first call of every request with a JMAP
// method error of the given type, as Stalwart does.
func methodErrorServer(t *testing.T, kind string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			MethodCalls [][]json.RawMessage `json:"methodCalls"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.MethodCalls) == 0 {
			t.Errorf("bad request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var id string
		if err := json.Unmarshal(req.MethodCalls[0][2], &id); err != nil {
			t.Error(err)
		}
		writeMethods(w, []any{[]any{"error", map[string]any{"type": kind}, id}})
	}))
}

// Stalwart answers accountNotFound when a message call names an inbox id it
// does not have. Every message call of the backend reports that as
// mailbackend.ErrNoInbox, which the API shows as 404.
func TestMessageCallsReportAnUnknownInbox(t *testing.T) {
	srv := methodErrorServer(t, "accountNotFound")
	defer srv.Close()
	mail := Mail{Client: &Client{BaseURL: srv.URL, APIKey: "key"}}
	ctx := context.Background()

	_, _, listErr := mail.List(ctx, "zz404", mailbackend.Page{})
	_, _, searchErr := mail.Search(ctx, "zz404", "invoice", mailbackend.Page{})
	_, getErr := mail.Get(ctx, "zz404", "m1")
	_, sendersErr := mail.SenderAddresses(ctx, "zz404")
	for name, err := range map[string]error{
		"list":    listErr,
		"search":  searchErr,
		"get":     getErr,
		"delete":  mail.Delete(ctx, "zz404", "m1"),
		"senders": sendersErr,
		"deliver": errorOf(mail.Deliver(ctx, mailbackend.Outbound{AccountID: "zz404", From: "a@example.com", To: "b@example.com", Subject: "s", Body: "b"})),
	} {
		if !errors.Is(err, mailbackend.ErrNoInbox) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Another method error stays a plain backend error.
func TestMessageCallsKeepOtherMethodErrors(t *testing.T) {
	srv := methodErrorServer(t, "serverFail")
	defer srv.Close()
	mail := Mail{Client: &Client{BaseURL: srv.URL, APIKey: "key"}}

	_, _, err := mail.List(context.Background(), "d", mailbackend.Page{})
	if err == nil || errors.Is(err, mailbackend.ErrNoInbox) {
		t.Fatalf("list: %v", err)
	}
}

// accountServer fakes Stalwart for one account id "d". account is what
// x:Account/get says about it: "exists", "missing", or "fail" for a method
// error. Identity/get and Email/set answer serverUnavailable. Email/query
// answers the ids in found. calls counts each method by name.
type accountServer struct {
	account string
	found   []string
	destroy map[string]any
	mu      sync.Mutex
	calls   map[string]int
}

func (a *accountServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	a.calls = map[string]int{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		names, _ := allCalls(t, r.Body)
		a.mu.Lock()
		a.calls[names[0]]++
		a.mu.Unlock()
		switch names[0] {
		case "x:Account/get":
			switch a.account {
			case "exists":
				writeMethods(w, []any{[]any{"x:Account/get", map[string]any{"list": []any{map[string]any{"id": "d", "name": "ada"}}, "notFound": []any{}}, "a"}})
			case "missing":
				writeMethods(w, []any{[]any{"x:Account/get", map[string]any{"list": []any{}, "notFound": []any{"d"}}, "a"}})
			default:
				writeMethods(w, []any{[]any{"error", map[string]any{"type": "serverFail"}, "a"}})
			}
		case "x:Account/set":
			writeMethods(w, []any{[]any{"x:Account/set", a.destroy, "d"}})
		case "Identity/get":
			writeMethods(w, []any{[]any{"error", map[string]any{"type": "serverUnavailable"}, "i"}})
		case "Email/set":
			writeMethods(w, []any{[]any{"error", map[string]any{"type": "serverUnavailable"}, "e"}})
		case "Mailbox/query":
			writeMethods(w, []any{[]any{"Mailbox/query", map[string]any{"ids": []string{"inbox-box"}}, "q"}})
		case "Email/query":
			ids := a.found
			if ids == nil {
				ids = []string{}
			}
			writeMethods(w, []any{[]any{"Email/query", map[string]any{"ids": ids}, "q"}})
		case "Email/get":
			list := make([]any, len(a.found))
			for i, id := range a.found {
				list[i] = map[string]any{"id": id, "subject": "s"}
			}
			writeMethods(w, []any{[]any{"Email/get", map[string]any{"list": list}, "g"}})
		default:
			t.Errorf("method %s", names[0])
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
}

func (a *accountServer) count(name string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls[name]
}

// Stalwart answers notFound for an id of the right form with no account, and
// names an id it cannot read in neither list. Both are mailbackend.ErrNoInbox.
// Any other refusal stays a plain error.
func TestDeleteInboxReportsAnUnknownInbox(t *testing.T) {
	for name, tc := range map[string]struct {
		answer  map[string]any
		noInbox bool
		fails   bool
	}{
		"destroyed":     {answer: map[string]any{"destroyed": []string{"d"}}},
		"not found":     {answer: map[string]any{"notDestroyed": map[string]any{"d": map[string]any{"type": "notFound"}}}, noInbox: true, fails: true},
		"in neither":    {answer: map[string]any{}, noInbox: true, fails: true},
		"other refusal": {answer: map[string]any{"notDestroyed": map[string]any{"d": map[string]any{"type": "forbidden"}}}, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &accountServer{account: "exists", destroy: tc.answer}
			srv := fake.start(t)
			defer srv.Close()
			err := Mail{Client: &Client{BaseURL: srv.URL, APIKey: "key"}}.DeleteInbox(context.Background(), "d")
			if (err != nil) != tc.fails || errors.Is(err, mailbackend.ErrNoInbox) != tc.noInbox {
				t.Fatalf("err %v", err)
			}
			if got := fake.count("x:Account/get"); got != 0 {
				t.Errorf("x:Account/get calls %d", got)
			}
		})
	}
}

// Stalwart answers serverUnavailable to a send or a message delete for an
// account it does not have. A server in trouble says the same, so only a
// clear no from x:Account/get makes it mailbackend.ErrNoInbox.
func TestServerUnavailableIsAnUnknownInboxOnlyWhenTheAccountIsGone(t *testing.T) {
	for account, noInbox := range map[string]bool{"missing": true, "exists": false, "fail": false} {
		t.Run(account, func(t *testing.T) {
			fake := &accountServer{account: account}
			srv := fake.start(t)
			defer srv.Close()
			mail := Mail{Client: &Client{BaseURL: srv.URL, APIKey: "key"}}
			ctx := context.Background()

			_, sendersErr := mail.SenderAddresses(ctx, "d")
			for name, err := range map[string]error{
				"senders": sendersErr,
				"deliver": errorOf(mail.Deliver(ctx, mailbackend.Outbound{AccountID: "d", From: "a@example.com", To: "b@example.com", Subject: "s", Body: "b"})),
				"delete":  mail.Delete(ctx, "d", "m1"),
			} {
				if errors.Is(err, mailbackend.ErrNoInbox) != noInbox {
					t.Errorf("%s: %v", name, err)
				}
				var problem *methodError
				if !noInbox && (!errors.As(err, &problem) || problem.Type != "serverUnavailable") {
					t.Errorf("%s: want the first error, got %v", name, err)
				}
			}
			if got := fake.count("x:Account/get"); got != 3 {
				t.Errorf("x:Account/get calls %d", got)
			}
		})
	}
}

// Stalwart answers a list or search for an account it does not have with an
// empty page. Only an empty first page asks whether the account exists, and
// only a clear no is mailbackend.ErrNoInbox.
func TestEmptyFirstPageChecksTheAccount(t *testing.T) {
	for name, tc := range map[string]struct {
		account string
		found   []string
		after   string
		noInbox bool
		checks  int
	}{
		"gone":        {account: "missing", noInbox: true, checks: 1},
		"empty":       {account: "exists", checks: 1},
		"check fails": {account: "fail", checks: 1},
		"messages":    {account: "missing", found: []string{"m1"}},
		"later page":  {account: "missing", after: "m0"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &accountServer{account: tc.account, found: tc.found}
			srv := fake.start(t)
			defer srv.Close()
			mail := Mail{Client: &Client{BaseURL: srv.URL, APIKey: "key"}}
			ctx := context.Background()
			page := mailbackend.Page{After: tc.after}

			listed, _, listErr := mail.List(ctx, "d", page)
			searched, _, searchErr := mail.Search(ctx, "d", "invoice", page)
			for what, got := range map[string]struct {
				messages []mailbackend.Message
				err      error
			}{"list": {listed, listErr}, "search": {searched, searchErr}} {
				if tc.noInbox {
					if !errors.Is(got.err, mailbackend.ErrNoInbox) {
						t.Errorf("%s: %v", what, got.err)
					}
					continue
				}
				if got.err != nil || len(got.messages) != len(tc.found) {
					t.Errorf("%s: %d messages, err %v", what, len(got.messages), got.err)
				}
			}
			if got := fake.count("x:Account/get"); got != 2*tc.checks {
				t.Errorf("x:Account/get calls %d, want %d", got, 2*tc.checks)
			}
		})
	}
}

// errorOf is the error of a send, for a test that does not look at the refused recipients.
func errorOf(_ []mailbackend.Refusal, err error) error { return err }
