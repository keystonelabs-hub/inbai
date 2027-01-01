// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// copyMail is sendMail that keeps the last message and refuses the recipients in refused.
type copyMail struct {
	sendMail
	last    mailbackend.Outbound
	refused []mailbackend.Refusal
}

func (m *copyMail) Deliver(_ context.Context, msg mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	m.last = msg
	m.sent++
	return m.refused, nil
}

func TestMCPStdioPassesCcAndBccAndTheRefusedList(t *testing.T) {
	mail := &copyMail{}
	stdio, direct, svc := boxesOver(t, mail)
	operator := service.Caller{Operator: true}
	grant := func(perm service.Permission) {
		t.Helper()
		if err := svc.Grant(context.Background(), operator, anyAgent{}, "ada", "ada-id", perm); err != nil {
			t.Fatal(err)
		}
	}
	grant(service.PermReply)
	lists := `,"cc":["cat@example.org"],"bcc":["dan@example.org","eve@example.org"]}`
	if got := sameResult(t, stdio, direct, "reply_message", `{`+keyedCalls["reply_message"]+lists); !strings.Contains(got, "cc and bcc on a reply need send on this inbox") || mail.sent != 0 {
		t.Fatalf("reply without send: %s, sent %d", got, mail.sent)
	}
	grant(service.PermSend)
	grant(service.PermRead)
	for tool, args := range keyedCalls {
		mail.refused = nil
		if got := sameResult(t, stdio, direct, tool, `{`+args+lists); !strings.Contains(got, `"text":"submitted"`) {
			t.Errorf("%s: %s", tool, got)
		}
		mail.refused = []mailbackend.Refusal{{Address: "dan@example.org", Reason: "550 no <such> user"}}
		sameResult(t, stdio, direct, tool, `{`+args+lists)
		mail.last = mailbackend.Outbound{}
		got := toolCall(t, stdio, tool, `{`+args+lists)
		if !strings.Contains(got, `\"status\":\"submitted\"`) || !strings.Contains(got, `\"address\":\"dan@example.org\"`) || !strings.Contains(got, "550 no ") {
			t.Errorf("%s: %s", tool, got)
		}
		if mail.last.To != "bob@example.com" || !reflect.DeepEqual(mail.last.Cc, []string{"cat@example.org"}) || !reflect.DeepEqual(mail.last.Bcc, []string{"dan@example.org", "eve@example.org"}) {
			t.Errorf("%s delivered %+v", tool, mail.last)
		}
		if got := sameResult(t, stdio, direct, tool, `{`+args+`,"cc":"cat@example.org"}`); !strings.Contains(got, "cc must be an array of strings") {
			t.Errorf("%s with a string: %s", tool, got)
		}
	}
	if got := sameResult(t, stdio, direct, "whoami", `{}`); !strings.Contains(got, `\"maxRecipients\":50`) {
		t.Errorf("whoami %s", got)
	}
}

// A server from before cc and bcc refuses a field it does not know. The client must keep the
// fields out of a request that has none, and must show the refusal of one that has.
func TestMCPStdioCcAndBccAgainstAnOlderServer(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		if strings.Contains(string(raw), `cc"`) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"detail":"unknown field \"cc\""}`))
			return
		}
		// A reply had no body either.
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	box := apiBox{client: apiClient{base: srv.URL, token: "t"}}
	for tool, args := range keyedCalls {
		bodies = nil
		if got := toolCall(t, box, tool, `{`+args+`,"cc":[],"bcc":null}`); !strings.Contains(got, `"text":"submitted"`) || len(bodies) != 1 {
			t.Errorf("%s without lists: %s, bodies %q", tool, got, bodies)
		}
		if got := toolCall(t, box, tool, `{`+args+`,"bcc":["dan@example.org"]}`); !strings.Contains(got, `"isError":true`) || !strings.Contains(got, "unknown field") {
			t.Errorf("%s with bcc: %s", tool, got)
		}
	}
}

func TestMessageSendAndReplyPrintTheRefusedRecipients(t *testing.T) {
	answer := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	path := writeSnapshotConfig(t, `{"domain":"example.com","apiUrl":"`+srv.URL+`","inboxes":{"alice@example.com":"a"}}`)
	for first, args := range map[string][]string{
		"Sent hi to bob@example.com\n": {"message", "send", "--config", path, "--from", "alice@example.com", "--to", "bob@example.com", "--subject", "hi"},
		"Replied to m\n":               {"message", "reply", "--config", path, "--to", "bob@example.com", "alice@example.com", "m"},
	} {
		asJSON := append([]string{args[0], args[1], "--json"}, args[2:]...)
		for _, tc := range []struct{ answer, text, json string }{
			{`{"status":"submitted"}`, first, `{"status":"submitted"}` + "\n"},
			{
				`{"status":"submitted","refused":[{"address":"cat@example.org","reason":"550 no <user>\u001b[1m"}]}`,
				first + "The mail server refused these recipients. The others get the message:\n  cat@example.org: " + `"550 no <user>\x1b[1m"` + "\n",
				`{"refused":[{"address":"cat@example.org","reason":"550 no <user>\u001b[1m"}],"status":"submitted"}` + "\n",
			},
		} {
			answer = tc.answer
			for want, args := range map[string][]string{tc.text: args, tc.json: asJSON} {
				var stdout, stderr bytes.Buffer
				if code := run(args, &stdout, &stderr, func(string) string { return "t" }); code != 0 || stdout.String() != want {
					t.Errorf("%v: code %d, printed %q %q, want %q", args, code, stdout.String(), stderr.String(), want)
				}
			}
		}
	}
}
