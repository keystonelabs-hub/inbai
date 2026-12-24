// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// keyedCalls are the two tools that send, each with a call the test adds a key to, and the same
// call with another text.
var keyedCalls = []struct{ tool, args, other string }{
	{"send_message", `"inbox":"alice-id","to":"bob@example.com","subject":"hi","text":"x"`, `"inbox":"alice-id","to":"bob@example.com","subject":"hi","text":"y"`},
	{"reply_message", `"inbox":"alice-id","messageId":"m","text":"x"`, `"inbox":"alice-id","messageId":"m","text":"y"`},
}

func mcpKeyServer(t *testing.T) (string, *fakeMail) {
	t.Helper()
	mail := &fakeMail{messages: []mailbackend.Message{{ID: "m", From: "bob@example.com", Subject: "hello"}}}
	srv := httptest.NewServer((&Server{Service: service.New(mail), Token: "operator-token", Domain: "example.com"}).Handler())
	t.Cleanup(srv.Close)
	return srv.URL, mail
}

func TestMCPSendAndReplyWithOneKeySendOnce(t *testing.T) {
	for _, tc := range keyedCalls {
		t.Run(tc.tool, func(t *testing.T) {
			base, mail := mcpKeyServer(t)
			send := func(args string) string { return mustSucceed(t, base, "operator-token", tc.tool, args) }
			for range 2 {
				if got := send(`{` + tc.args + `,"idempotencyKey":"k1"}`); got != "submitted" {
					t.Fatalf("answer %q", got)
				}
			}
			if mail.sent != 1 {
				t.Fatalf("one key sent %d messages, want 1", mail.sent)
			}
			text, isErr := callTool(t, base, "operator-token", tc.tool, `{`+tc.other+`,"idempotencyKey":"k1"}`)
			if !isErr || text != service.ErrKeyReused.Error() || mail.sent != 1 {
				t.Fatalf("the key with another text: %q, %d messages sent", text, mail.sent)
			}
			send(`{` + tc.args + `,"idempotencyKey":"k2"}`)
			if mail.sent != 2 {
				t.Fatalf("a second key: %d messages sent, want 2", mail.sent)
			}
			send(`{` + tc.args + `}`)
			send(`{` + tc.args + `}`)
			if mail.sent != 4 {
				t.Fatalf("two calls without a key: %d messages sent, want 4", mail.sent)
			}
		})
	}
}

// A key that cannot be used is refused before anything is sent, and the answer names the reason.
// An empty key is no key.
func TestMCPSendAndReplySayWhatIsWrongWithAKey(t *testing.T) {
	for _, tc := range keyedCalls {
		t.Run(tc.tool, func(t *testing.T) {
			base, mail := mcpKeyServer(t)
			for key, want := range map[string]string{
				strings.Repeat("k", 256): "idempotencyKey must be at most 255 characters",
				`order\n7`:               "an idempotency key may not hold a control character",
			} {
				text, isErr := callTool(t, base, "operator-token", tc.tool, `{`+tc.args+`,"idempotencyKey":"`+key+`"}`)
				if !isErr || !strings.Contains(text, want) || mail.sent != 0 {
					t.Errorf("key %q: answer %q, %d messages sent, want %q and none", key, text, mail.sent, want)
				}
			}
			for want := 1; want <= 2; want++ {
				mustSucceed(t, base, "operator-token", tc.tool, `{`+tc.args+`,"idempotencyKey":""}`)
				if mail.sent != want {
					t.Fatalf("an empty key: %d messages sent, want %d", mail.sent, want)
				}
			}
		})
	}
}
