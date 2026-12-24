// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testToken = "token-example"

func withToken(key string) string {
	if key == "INBAI_OPERATOR_TOKEN" {
		return testToken
	}
	return ""
}

func TestHelpHasNoToken(t *testing.T) {
	for args, want := range map[string]int{"-h": 0, "-no-such-flag": 2, "-token=other-example": 2} {
		var stdout, stderr bytes.Buffer
		if code := run([]string{args}, &stdout, &stderr, withToken); code != want {
			t.Errorf("%s: code %d, want %d", args, code, want)
		}
		out := stdout.String() + stderr.String()
		if !strings.Contains(out, "-concurrency") || strings.Contains(out, testToken) {
			t.Errorf("%s printed %s", args, out)
		}
	}
}

func TestTokenComesFromTheEnvironment(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		http.Error(w, "no", http.StatusUnauthorized)
	}))
	defer srv.Close()
	args := []string{"-url", srv.URL, "-inboxes", "1", "-concurrency", "1"}
	var stdout, stderr bytes.Buffer
	if code := run(args, &stdout, &stderr, withToken); code != 1 || got != "Bearer "+testToken {
		t.Fatalf("code %d, Authorization %q, %s", code, got, stderr.String())
	}
	got = ""
	stderr.Reset()
	if code := run(args, &stdout, &stderr, func(string) string { return "" }); code != 2 || got != "" || stderr.String() != "INBAI_OPERATOR_TOKEN is required\n" {
		t.Fatalf("without a token: code %d, Authorization %q, %s", code, got, stderr.String())
	}
}
