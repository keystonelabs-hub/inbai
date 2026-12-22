// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/auth"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

const attachmentMarker = "attachment-marker-7f3a"

// attachmentMail has two messages in inbox-a and one in inbox-b, each with one attachment, and
// records the reads and downloads that reach it.
type attachmentMail struct {
	*fakeMail
	calls []string
}

func (m *attachmentMail) Get(_ context.Context, account, messageID string) (mailbackend.Message, error) {
	m.calls = append(m.calls, "get "+account+" "+messageID)
	blob, ok := map[string]string{"inbox-a/m1": "blob-1", "inbox-a/m2": "blob-2", "inbox-b/m3": "blob-3"}[account+"/"+messageID]
	if !ok {
		return mailbackend.Message{}, fmt.Errorf("%w: %s", mailbackend.ErrNotFound, messageID)
	}
	return mailbackend.Message{ID: messageID, Attachments: []mailbackend.Attachment{{Name: "sender-name", Type: "text/x-sender", Size: 1, BlobID: blob}}}, nil
}

func (m *attachmentMail) Download(_ context.Context, account, blobID string) ([]byte, error) {
	m.calls = append(m.calls, "download "+account+" "+blobID)
	return []byte(attachmentMarker), nil
}

func mcpAttachmentOf(inbox, message, blob string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_attachment","arguments":{"inbox":"` + inbox + `","messageId":"` + message + `","blobId":"` + blob + `"}}}`
}

func TestAgentReadsAnAttachmentOverMCPOnlyWithAGrant(t *testing.T) {
	mail := &attachmentMail{fakeMail: &fakeMail{}}
	srv := httptest.NewServer((&Server{
		Service:   service.New(mail),
		Directory: auth.NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787"),
		Token:     "operator-token",
		Issuer:    "http://127.0.0.1:8787",
		Domain:    "example.com",
	}).Handler())
	defer srv.Close()
	token := agentToken(t, srv.URL, "ada")
	grantRead(t, srv.URL, "ada", "inbox-a")
	call := func(inbox, message, blob string) string {
		t.Helper()
		mail.calls = nil
		res := agentJSON(t, srv.URL, token, http.MethodPost, "/mcp", mcpAttachmentOf(inbox, message, blob))
		body := readBody(t, res)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("mcp %d %s", res.StatusCode, body)
		}
		return body
	}

	if body := call("inbox-a", "m1", "blob-1"); strings.Contains(body, `"isError"`) || !strings.Contains(body, attachmentMarker) {
		t.Fatalf("allowed %s", body)
	}
	if got := strings.Join(mail.calls, ", "); got != "get inbox-a m1, download inbox-a blob-1" {
		t.Fatalf("backend calls %s", got)
	}

	for _, tc := range []struct{ what, inbox, message, blob, want, calls string }{
		{"an inbox without a grant", "inbox-b", "m3", "blob-3", "forbidden", ""},
		{"a blob of another message", "inbox-a", "m1", "blob-2", "not found", "get inbox-a m1"},
		{"a blob of another inbox", "inbox-a", "m1", "blob-3", "not found", "get inbox-a m1"},
		{"a message of another inbox", "inbox-a", "m3", "blob-3", "message was not found: m3", "get inbox-a m3"},
	} {
		body := call(tc.inbox, tc.message, tc.blob)
		if !strings.Contains(body, `"isError":true`) || !strings.Contains(body, `"text":"`+tc.want+`"`) || strings.Contains(body, attachmentMarker) {
			t.Errorf("%s: %s", tc.what, body)
		}
		if got := strings.Join(mail.calls, ", "); got != tc.calls {
			t.Errorf("%s: backend calls %q, want %q", tc.what, got, tc.calls)
		}
	}
}

func TestRequestLogHasNoAttachmentContent(t *testing.T) {
	var logs bytes.Buffer
	handler := (&Server{Service: service.New(&attachmentMail{fakeMail: &fakeMail{}}), Token: "operator-token", Domain: "example.com", Log: &logs}).Handler()
	rec := serveOnce(t, handler, http.MethodPost, "/mcp", mcpAttachmentOf("inbox-a", "m1", "blob-1"), "attachment-1")
	if !strings.Contains(rec.Body.String(), attachmentMarker) {
		t.Fatalf("mcp %d %s", rec.Code, rec.Body.String())
	}
	if line := logFor(t, &logs, "attachment-1"); line.Status != http.StatusOK || line.Error != "" {
		t.Fatalf("log line %+v", line)
	}
	for _, secret := range []string{attachmentMarker, base64.StdEncoding.EncodeToString([]byte(attachmentMarker)), "sender-name", "text/x-sender"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("the log has %q: %s", secret, logs.String())
		}
	}
}
