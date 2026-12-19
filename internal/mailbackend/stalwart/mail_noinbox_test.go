// Copyright 2026 Impakta-io
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
		"deliver": mail.Deliver(ctx, mailbackend.Outbound{AccountID: "zz404", From: "a@example.com", To: "b@example.com", Subject: "s", Body: "b"}),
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
