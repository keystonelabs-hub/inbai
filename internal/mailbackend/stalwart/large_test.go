// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

func TestGetMessageReadsResponseOverOneMiB(t *testing.T) {
	body := strings.Repeat("a", 2<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, args := allCalls(t, r.Body)
		if _, ok := args[0]["fetchAllBodyValues"]; ok {
			t.Error("get fetched every body value")
		}
		if args[0]["fetchHTMLBodyValues"] != true {
			t.Error("get did not ask for the body")
		}
		if got, _ := args[0]["maxBodyValueBytes"].(float64); got != maxBodyValueBytes {
			t.Errorf("maxBodyValueBytes = %v", args[0]["maxBodyValueBytes"])
		}
		writeMethods(w, []any{[]any{"Email/get", map[string]any{"list": []any{map[string]any{
			"id": "msg", "subject": "big",
			"htmlBody":   []any{map[string]any{"partId": "p", "type": "text/plain"}},
			"bodyValues": map[string]any{"p": map[string]any{"value": body, "isTruncated": true}},
		}}}, "g"}})
	}))
	defer srv.Close()
	got, err := GetMessage(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key"}, "alice-id", "msg", "")
	if err != nil {
		t.Fatal(err)
	}
	// The fake ignores maxBodyValueBytes. The text is cut all the same.
	if got.Text != body[:mailbackend.MaxTextBytes] || !got.TextTruncated {
		t.Fatalf("text length %d truncated %v, want %d and true", len(got.Text), got.TextTruncated, mailbackend.MaxTextBytes)
	}
}

func TestInvokeReportsResponseTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := []byte(strings.Repeat(" ", 1<<20))
		for i := 0; i <= maxJMAPResponse>>20; i++ {
			_, _ = w.Write(chunk)
		}
	}))
	defer srv.Close()
	_, err := GetMessage(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key"}, "alice-id", "msg", "")
	if err == nil || !strings.Contains(err.Error(), "response too large") {
		t.Fatalf("err = %v", err)
	}
}
