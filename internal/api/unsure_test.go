// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// unsureMail takes every message and never answers clearly.
type unsureMail struct{ *fakeMail }

func (m unsureMail) Deliver(ctx context.Context, msg mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	if _, err := m.fakeMail.Deliver(ctx, msg); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%w: %w", mailbackend.ErrUnsure, errors.New("read mail.internal: connection reset"))
}

func TestSendWithoutAClearAnswerSaysTheMessageMayHaveGoneOut(t *testing.T) {
	mail := &fakeMail{}
	srv := httptest.NewServer((&Server{Service: service.New(unsureMail{mail}), Token: "operator-token", Domain: "example.com"}).Handler())
	defer srv.Close()
	send := func(body, key string) (int, string) {
		res := call(t, srv.URL, http.MethodPost, "/v1/inboxes/alice-id/messages", "operator-token", body, key)
		return res.StatusCode, readBody(t, res)
	}
	if code, body := send(sendJSON, "k"); code != http.StatusBadGateway || !strings.Contains(body, "the message may have gone out") || strings.Contains(body, "mail.internal") {
		t.Fatalf("first send %d %s", code, body)
	}
	if code, body := send(sendJSON, "k"); code != http.StatusConflict || !strings.Contains(body, `"Message may have been sent"`) || !strings.Contains(body, "send again with a new key") {
		t.Fatalf("repeat %d %s", code, body)
	}
	if code, body := send(strings.Replace(sendJSON, `"hi"`, `"other"`, 1), "k"); code != http.StatusUnprocessableEntity {
		t.Fatalf("different body %d %s", code, body)
	}
	if mail.sent != 1 {
		t.Fatalf("sent %d messages, want 1", mail.sent)
	}
	tool := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"send_message","arguments":{"inbox":"alice-id","to":"bob@example.com","subject":"hi"}}}`
	res := call(t, srv.URL, http.MethodPost, "/mcp", "operator-token", tool, "")
	if body := readBody(t, res); !strings.Contains(body, `"isError":true`) || !strings.Contains(body, "the message may have gone out") || strings.Contains(body, "mail.internal") {
		t.Fatalf("send_message %s", body)
	}
}
