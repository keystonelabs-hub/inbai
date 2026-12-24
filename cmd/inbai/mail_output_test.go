// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// mailOutput runs a message command against an API that has one message, and
// returns what it prints.
func mailOutput(t *testing.T, message map[string]any, args ...string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body any = message
		if strings.HasSuffix(r.URL.Path, "/messages") {
			body = map[string]any{"messages": []any{message}}
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	defer srv.Close()
	cfg := writeSnapshotConfig(t, fmt.Sprintf(`{"domain":"example.com","apiUrl":%q,"inboxes":{"alice@example.com":"a"}}`, srv.URL))
	args = append([]string{"message", args[0], "--config", cfg}, args[1:]...)
	var stdout, stderr bytes.Buffer
	if code := run(args, &stdout, &stderr, func(string) string { return "t" }); code != 0 {
		t.Fatalf("code %d %s", code, stderr.String())
	}
	return stdout.String()
}

func TestMessageOutputKeepsOneFieldOnOneLine(t *testing.T) {
	message := map[string]any{
		"id": "m", "subject": "Lunch\r\non Friday", "preview": "Hi\tBob", "text": "one\r\ntwo\rthree\n",
		"attachments": []any{
			map[string]any{"name": "menu\n.txt", "blobId": "b1"},
			map[string]any{"name": "map\r.png"},
		},
	}
	if got, want := mailOutput(t, message, "list", "alice"), `"Lunch\r\non Friday"`+"\t"+`"Hi\tBob"`+"\n"; got != want {
		t.Errorf("list printed %q, want %q", got, want)
	}
	want := `"Lunch\r\non Friday"` + "\none\ntwo\nthree\n\n" + `attachment b1 "menu\n.txt"` + "\n" + `attachment - "map\r.png"` + "\n"
	if got := mailOutput(t, message, "get", "alice", "m"); got != want {
		t.Errorf("get printed %q, want %q", got, want)
	}
	// JSON has the fields as they are.
	for _, args := range [][]string{{"list", "--json", "alice"}, {"get", "--json", "alice", "m"}} {
		got := mailOutput(t, message, args...)
		if !strings.Contains(got, `"subject":"Lunch\r\non Friday"`) {
			t.Errorf("%v printed %s", args, got)
		}
	}
	if got := mailOutput(t, message, "get", "--json", "alice", "m"); !strings.Contains(got, `"text":"one\r\ntwo\rthree\n"`) {
		t.Errorf("get --json printed %s", got)
	}
}

// Only the characters that do not print are escaped, so the rest can be read.
func TestMessageOutputEscapesOnlyWhatDoesNotPrint(t *testing.T) {
	for field, want := range map[string]string{
		"M\u00f8de\tp\u00e5 mandag":            "\"M\u00f8de\\tp\u00e5 mandag\"",
		"\u0645\u0631\u062d\u0628\u0627\n":     "\"\u0645\u0631\u062d\u0628\u0627\\n\"",
		"\u00e5\ufffd\t":                       "\"\u00e5\ufffd\\t\"",
		"\u00e5 \u202e \u2066 \u200f":          "\"\u00e5 " + `\u202e \u2066 \u200f"`,
		"\u00e5 \u200b \u2060 \ufeff":          "\"\u00e5 " + `\u200b \u2060 \ufeff"`,
		"\u00e5 \u2028 \u2029 \u0085":          "\"\u00e5 " + `\u2028 \u2029 \u0085"`,
		"\u00e5 \x1b[1m \u009b1m \x7f \x00 \b": "\"\u00e5 " + `\x1b[1m \u009b1m \x7f \x00 \b"`,
	} {
		message := map[string]any{"id": "m", "subject": field, "preview": field}
		if got := mailOutput(t, message, "list", "alice"); got != want+"\t"+want+"\n" {
			t.Errorf("printed %q, want %q twice", got, want)
		}
	}
}

// The line with the cursor and an attachment without a blob id can be told from
// a subject and from an attachment that has one.
func TestMessageOutputHasOneMeaningForALine(t *testing.T) {
	for subject, want := range map[string]string{
		"next Tuesday p\u00e5 kontoret": "\"next Tuesday p\u00e5 kontoret\"",
		"next\tTuesday":                 `"next\tTuesday"`,
		"next\u00a0Tuesday":             `"next\u00a0Tuesday"`,
		"next":                          `"next"`,
	} {
		message := map[string]any{"id": "m", "subject": subject, "preview": "next one"}
		if got := mailOutput(t, message, "list", "alice"); got != want+"\tnext one\n" {
			t.Errorf("printed %q, want %q", got, want)
		}
	}
	message := map[string]any{"id": "m", "subject": "next Tuesday", "text": "hi", "attachments": []any{
		map[string]any{"name": "b1 invoice.pdf"},
		map[string]any{"name": "invoice.pdf", "blobId": "b1"},
	}}
	want := "next Tuesday\nhi\nattachment - b1 invoice.pdf\nattachment b1 invoice.pdf\n"
	if got := mailOutput(t, message, "get", "alice", "m"); got != want {
		t.Errorf("get printed %q, want %q", got, want)
	}
}

// Ordinary text in any language is printed as it is.
func TestMessageOutputKeepsOrdinaryText(t *testing.T) {
	for _, field := range []string{
		"Faktura p\u00e5 1\u00a0200 kr.",
		"Ferie \U0001f468\u200d\U0001f469\u200d\U0001f467",
		"\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645",
		`He said "yes"`,
		"M\ufffdde i morgen",
		"Next week",
		"nextcloud is down",
		"",
	} {
		message := map[string]any{"id": "m", "subject": field, "preview": field}
		if got := mailOutput(t, message, "list", "alice"); got != field+"\t"+field+"\n" {
			t.Errorf("printed %q for %q", got, field)
		}
	}
}
