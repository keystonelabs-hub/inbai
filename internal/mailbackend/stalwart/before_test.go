// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

func TestListBeforeAsksOnlyForOldMail(t *testing.T) {
	received := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	gone := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		names, args := allCalls(t, r.Body)
		switch names[0] {
		case "Mailbox/query":
			writeMethods(w, []any{[]any{"Mailbox/query", map[string]any{"ids": []string{"inbox-box"}}, "q"}})
		case "Email/query":
			if gone {
				writeMethods(w, []any{[]any{"error", map[string]any{"type": "anchorNotFound"}, "q"}})
				return
			}
			filter, _ := json.Marshal(args[0]["filter"])
			if want := `{"before":"2026-10-24T10:00:00Z","inMailbox":"inbox-box"}`; string(filter) != want {
				t.Errorf("filter %s, want %s", filter, want)
			}
			if args[0]["anchor"] != "m1" {
				t.Errorf("anchor %v", args[0]["anchor"])
			}
			writeMethods(w, []any{[]any{"Email/query", map[string]any{"ids": []string{"m2", "m3"}}, "q"}})
		case "Email/get":
			writeMethods(w, []any{[]any{"Email/get", map[string]any{"list": []any{map[string]any{"id": "m2", "receivedAt": received}}}, "g"}})
		default:
			t.Errorf("method %s", names[0])
		}
	}))
	defer srv.Close()
	mail := Mail{Client: &Client{BaseURL: srv.URL, APIKey: "key"}}
	before := time.Date(2026, 10, 24, 12, 0, 0, 0, time.FixedZone("", 2*60*60))
	got, next, err := mail.ListBefore(context.Background(), "alice-id", before, mailbackend.Page{After: "m1", Limit: 1})
	if err != nil || len(got) != 1 || got[0].ID != "m2" || !got[0].ReceivedAt.Equal(received) || next != "m2" {
		t.Fatalf("list %+v next %q err %v", got, next, err)
	}
	gone = true
	if _, _, err := mail.ListBefore(context.Background(), "alice-id", before, mailbackend.Page{After: "m1", Limit: 1}); !errors.Is(err, mailbackend.ErrPage) {
		t.Fatalf("err %v, want ErrPage", err)
	}
}
