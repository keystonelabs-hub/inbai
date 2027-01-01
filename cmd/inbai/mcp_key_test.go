// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// sendMail is inboxMail that also has one message to answer and counts what is sent.
type sendMail struct {
	inboxMail
	sent int
}

func (m *sendMail) Get(context.Context, string, string) (mailbackend.Message, error) {
	return mailbackend.Message{ID: "m", From: "bob@example.com", Subject: "hello"}, nil
}

func (m *sendMail) Deliver(context.Context, mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	m.sent++
	return nil, nil
}

func (m *sendMail) SenderAddresses(context.Context, string) ([]string, error) {
	return []string{"ada@example.com"}, nil
}

// keyedCalls are the two tools that send, each with the arguments of a call the test adds a key to.
var keyedCalls = map[string]string{
	"send_message":  `"inbox":"ada-id","to":"bob@example.com","subject":"hi","text":"x"`,
	"reply_message": `"inbox":"ada-id","messageId":"m","text":"x"`,
}

// Over stdio the key travels in a header. The server must see the same key as over HTTP, so a
// message sent in one form is not sent again in the other, and a refusal has the same words.
func TestMCPStdioSendAndReplyKeyMatchesTheHTTPForm(t *testing.T) {
	for tool, args := range keyedCalls {
		t.Run(tool, func(t *testing.T) {
			mail := &sendMail{}
			stdio, direct, svc := boxesOver(t, mail)
			for _, perm := range []service.Permission{service.PermSend, service.PermReply} {
				if err := svc.Grant(context.Background(), service.Caller{Operator: true}, anyAgent{}, "ada", "ada-id", perm); err != nil {
					t.Fatal(err)
				}
			}
			with := func(key string) string { return `{` + args + `,"idempotencyKey":"` + key + `"}` }

			// White space at the ends, also a line break, is not a part of the key.
			for _, key := range []string{"k1", "k1", ` k1\n`} {
				if got := sameResult(t, stdio, direct, tool, with(key)); !strings.Contains(got, "submitted") || mail.sent != 1 {
					t.Fatalf("key %q: %s, %d messages sent, want 1", key, got, mail.sent)
				}
			}
			reused := sameResult(t, stdio, direct, tool, strings.Replace(with("k1"), `"text":"x"`, `"text":"y"`, 1))
			if !strings.Contains(reused, service.ErrKeyReused.Error()) || mail.sent != 1 {
				t.Fatalf("the key with another text: %s, %d messages sent", reused, mail.sent)
			}
			for key, want := range map[string]string{
				strings.Repeat("k", 256): "idempotencyKey must be at most 255 characters",
				`order\n7`:               "an idempotency key may not hold a control character",
			} {
				got := sameResult(t, stdio, direct, tool, with(key))
				if !strings.Contains(got, `"isError":true`) || !strings.Contains(got, want) || mail.sent != 1 {
					t.Errorf("key %q: %s, %d messages sent, want %q", key, got, mail.sent, want)
				}
			}
			// An empty key is no key, so each call sends.
			if got := sameResult(t, stdio, direct, tool, with("")); !strings.Contains(got, "submitted") || mail.sent != 3 {
				t.Fatalf("an empty key: %s, %d messages sent, want 3", got, mail.sent)
			}
		})
	}
}

func TestMCPStdioCreateNamesAKeyWithALineBreak(t *testing.T) {
	stdio, direct, svc := inboxBoxes(t)
	if err := svc.Grant(context.Background(), service.Caller{Operator: true}, anyAgent{}, "ada", "*", service.PermCreate); err != nil {
		t.Fatal(err)
	}
	if got := sameResult(t, stdio, direct, "create_inbox", `{"name":"ada-box","idempotencyKey":"order\n7"}`); !strings.Contains(got, "an idempotency key may not hold a control character") {
		t.Fatalf("create %s", got)
	}
}

func TestMCPStdioSendAndReplySetTheKeyHeader(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = r.Header.Values("Idempotency-Key")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	box := apiBox{client: apiClient{base: srv.URL, token: "t"}}
	for tool, args := range keyedCalls {
		if toolCall(t, box, tool, `{`+args+`,"idempotencyKey":"k1"}`); !slices.Equal(keys, []string{"k1"}) {
			t.Errorf("%s with a key sent the header %q", tool, keys)
		}
		if toolCall(t, box, tool, `{`+args+`}`); len(keys) != 0 {
			t.Errorf("%s without a key sent the header %q", tool, keys)
		}
	}
}
