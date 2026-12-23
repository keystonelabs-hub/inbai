// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mcp"
)

// hiddenAPI answers a message read and a message list. The message has
// hiddenTextRemoved when removed is true.
func hiddenAPI(t *testing.T, removed bool) *httptest.Server {
	t.Helper()
	message := `{"id":"m","subject":"offer","preview":"MARKER-1","text":"MARKER-1"}`
	if removed {
		message = `{"id":"m","subject":"offer","preview":"MARKER-1","text":"MARKER-1","hiddenTextRemoved":true}`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/messages") {
			_, _ = w.Write([]byte(`{"messages":[` + message + `]}`))
			return
		}
		_, _ = w.Write([]byte(message))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestMCPStdioMessagesCarryHiddenTextRemoved(t *testing.T) {
	for name, removed := range map[string]bool{"removed": true, "nothing": false} {
		t.Run(name, func(t *testing.T) {
			box := apiBox{client: apiClient{base: hiddenAPI(t, removed).URL, token: "t"}}
			for tool, args := range map[string]string{
				"get_message":     `"inbox":"inbox-a","messageId":"m"`,
				"list_messages":   `"inbox":"inbox-a"`,
				"search_messages": `"inbox":"inbox-a","query":"MARKER-1"`,
			} {
				got, _ := mcp.Dispatch(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":{`+args+`}}}`), box)
				if !strings.Contains(string(got), "MARKER-1") {
					t.Fatalf("%s: %s", tool, got)
				}
				if has := strings.Contains(string(got), `hiddenTextRemoved\":true`); has != removed {
					t.Errorf("%s: hiddenTextRemoved present %v, want %v: %s", tool, has, removed, got)
				}
			}
		})
	}
}

func TestMessageGetNotesRemovedHiddenText(t *testing.T) {
	const note = "note: text or characters a person would not see were left out"
	for name, removed := range map[string]bool{"removed": true, "nothing": false} {
		t.Run(name, func(t *testing.T) {
			srv := hiddenAPI(t, removed)
			path := writeOperatorConfig(t, srv.URL)
			raw, err := json.Marshal(map[string]any{"apiUrl": srv.URL, "domain": "example.com", "inboxes": map[string]string{"alice@example.com": "alice-id"}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			env := func(string) string { return "operator-token" }
			var stdout, stderr bytes.Buffer
			if code := run([]string{"message", "get", "--config", path, "alice@example.com", "m"}, &stdout, &stderr, env); code != 0 {
				t.Fatalf("get %d %s", code, stderr.String())
			}
			if !strings.Contains(stdout.String(), "MARKER-1") || strings.Contains(stdout.String(), note) != removed {
				t.Fatalf("stdout %s", stdout.String())
			}
			stdout.Reset()
			if code := run([]string{"message", "get", "--json", "--config", path, "alice@example.com", "m"}, &stdout, &stderr, env); code != 0 {
				t.Fatalf("get json %d %s", code, stderr.String())
			}
			if strings.Contains(stdout.String(), `"hiddenTextRemoved":true`) != removed || strings.Contains(stdout.String(), "note:") {
				t.Fatalf("json stdout %s", stdout.String())
			}
			stdout.Reset()
			if code := run([]string{"message", "list", "--json", "--config", path, "alice@example.com"}, &stdout, &stderr, env); code != 0 {
				t.Fatalf("list json %d %s", code, stderr.String())
			}
			if strings.Contains(stdout.String(), `"hiddenTextRemoved":true`) != removed {
				t.Fatalf("list json stdout %s", stdout.String())
			}
		})
	}
}
