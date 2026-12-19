// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInboxQuotaCommands(t *testing.T) {
	var method, path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		path = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		if r.Method == http.MethodPut {
			_, _ = w.Write([]byte(`{"limitBytes":2048,"usedBytes":128}`))
			return
		}
		_, _ = w.Write([]byte(`{"limitBytes":104857600,"usedBytes":128}`))
	}))
	defer srv.Close()

	pathConfig := writeOperatorConfig(t, srv.URL)
	env := func(string) string { return "operator-token" }
	var stdout, stderr bytes.Buffer

	if code := run([]string{"inbox", "quota", "get", "--config", pathConfig, "inbox-a"}, &stdout, &stderr, env); code != 0 {
		t.Fatalf("get %d %s", code, stderr.String())
	}
	if method != http.MethodGet || path != "/v1/inboxes/inbox-a/quota" {
		t.Fatalf("get request %s %s", method, path)
	}
	if !strings.Contains(stdout.String(), "128 / 104857600 bytes") {
		t.Fatalf("get stdout %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"inbox", "quota", "set", "--config", pathConfig, "inbox-a", "2048"}, &stdout, &stderr, env); code != 0 {
		t.Fatalf("set %d %s", code, stderr.String())
	}
	if method != http.MethodPut || path != "/v1/inboxes/inbox-a/quota" || !strings.Contains(body, `"limitBytes":2048`) {
		t.Fatalf("set request %s %s %s", method, path, body)
	}
	if !strings.Contains(stdout.String(), "128 / 2048 bytes") {
		t.Fatalf("set stdout %s", stdout.String())
	}
}

func TestInboxQuotaAddress(t *testing.T) {
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte(`{"limitBytes":2048,"usedBytes":128}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	raw, err := json.Marshal(map[string]any{
		"apiUrl":  srv.URL,
		"domain":  "example.com",
		"inboxes": map[string]string{"alice@example.com": "alice-id"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(string) string { return "operator-token" }

	for _, args := range [][]string{
		{"inbox", "quota", "get", "--config", cfgPath, "agentbox@example.com"},
		{"inbox", "quota", "set", "--config", cfgPath, "agentbox@example.com", "2048"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr, env); code != 1 {
			t.Fatalf("%v: exit %d", args, code)
		}
		want := "inbox quota: agentbox@example.com is not in the config. Use its inbox id from inbai inbox list.\n"
		if stderr.String() != want || stdout.Len() != 0 {
			t.Fatalf("%v: stderr %q stdout %q", args, stderr.String(), stdout.String())
		}
	}
	if len(requests) != 0 {
		t.Fatalf("requests reached the server: %v", requests)
	}

	for _, args := range [][]string{
		{"inbox", "quota", "get", "--config", cfgPath, "alice@example.com"},
		{"inbox", "quota", "set", "--config", cfgPath, "alice@example.com", "2048"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr, env); code != 0 {
			t.Fatalf("%v: exit %d %s", args, code, stderr.String())
		}
	}
	if got := strings.Join(requests, ","); got != "GET /v1/inboxes/alice-id/quota,PUT /v1/inboxes/alice-id/quota" {
		t.Fatalf("requests %s", got)
	}
}
