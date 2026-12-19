// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/auth"
	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// noInboxMail is a mail backend with no account: every message call answers
// mailbackend.ErrNoInbox, as the Stalwart backend does when the mail server
// says the id is no account.
type noInboxMail struct{ *fakeMail }

func (noInboxMail) List(context.Context, string, mailbackend.Page) ([]mailbackend.Message, string, error) {
	return nil, "", mailbackend.ErrNoInbox
}

func (noInboxMail) Get(context.Context, string, string) (mailbackend.Message, error) {
	return mailbackend.Message{}, mailbackend.ErrNoInbox
}

func (noInboxMail) Delete(context.Context, string, string) error { return mailbackend.ErrNoInbox }

func (noInboxMail) Search(context.Context, string, string, mailbackend.Page) ([]mailbackend.Message, string, error) {
	return nil, "", mailbackend.ErrNoInbox
}

func (noInboxMail) SenderAddresses(context.Context, string) ([]string, error) {
	return nil, mailbackend.ErrNoInbox
}

// InboxExists answers that the mail server has no such account.
func (noInboxMail) InboxExists(context.Context, string) (bool, error) { return false, nil }

// The operator reaches the message routes for an id the mail server does not
// have, and each answers 404. A share answers 404 too and stores nothing.
// Removing a share does not ask the mail server and answers success.
func TestUnknownInboxForOperator(t *testing.T) {
	srv := httptest.NewServer((&Server{
		Service:   service.New(noInboxMail{&fakeMail{id: "alice-id"}}),
		Directory: auth.NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787"),
		Token:     "operator-token",
		Issuer:    "http://127.0.0.1:8787",
		Domain:    "example.com",
	}).Handler())
	defer srv.Close()
	_ = agentToken(t, srv.URL, "ada")

	const base = "/v1/inboxes/zz404"
	for _, route := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodGet, base + "/messages", "", http.StatusNotFound},
		{http.MethodGet, base + "/messages?q=invoice", "", http.StatusNotFound},
		{http.MethodPost, base + "/messages", `{"to":"bob@example.com","subject":"s","text":"t"}`, http.StatusNotFound},
		{http.MethodGet, base + "/messages/m1", "", http.StatusNotFound},
		{http.MethodDelete, base + "/messages/m1", "", http.StatusNotFound},
		{http.MethodPost, base + "/messages/m1/reply", `{"text":"t"}`, http.StatusNotFound},
		{http.MethodGet, base + "/messages/m1/attachments/b1", "", http.StatusNotFound},
		{http.MethodPost, base + "/shares", `{"agent":"ada","permission":"read"}`, http.StatusNotFound},
		{http.MethodDelete, base + "/shares/ada/read", "", http.StatusNoContent},
	} {
		res := operatorJSON(t, srv.URL, route.method, route.path, route.body)
		expectStatus(t, res, route.want, fmt.Sprintf("%s %s", route.method, route.path))
	}
}

func (noInboxMail) DeleteInbox(context.Context, string) error { return mailbackend.ErrNoInbox }

// Deleting an inbox the mail server does not have answers 404, not 204. An
// agent without a grant on the id still gets 403 and learns nothing.
func TestDeleteUnknownInbox(t *testing.T) {
	srv := httptest.NewServer((&Server{
		Service:   service.New(noInboxMail{&fakeMail{id: "alice-id"}}),
		Directory: auth.NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787"),
		Token:     "operator-token",
		Issuer:    "http://127.0.0.1:8787",
		Domain:    "example.com",
	}).Handler())
	defer srv.Close()
	ada := agentToken(t, srv.URL, "ada")

	expectStatus(t, agentJSON(t, srv.URL, ada, http.MethodDelete, "/v1/inboxes/zz404", ""), http.StatusForbidden, "agent DELETE /v1/inboxes/zz404")
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodDelete, "/v1/inboxes/zz404", ""), http.StatusNotFound, "DELETE /v1/inboxes/zz404")
}

// A grant or a setting for an id the mail server does not have answers 404 for
// the operator. An agent token without the permission still gets 403 and learns
// nothing. A grant for an agent no credential names answers 404 as well.
func TestGrantAndSettingsRefuseAnUnknownInbox(t *testing.T) {
	svc := service.New(noInboxMail{&fakeMail{id: "alice-id"}})
	svc.SetFeed(events.New(&store.Memory{}))
	srv := httptest.NewServer((&Server{
		Service:   svc,
		Directory: auth.NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787"),
		Token:     "operator-token",
		Issuer:    "http://127.0.0.1:8787",
		Domain:    "example.com",
	}).Handler())
	defer srv.Close()
	ada := agentToken(t, srv.URL, "ada")

	for _, route := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/v1/grants", `{"agent":"ada","inbox":"zz404","permission":"read"}`},
		{http.MethodPut, "/v1/inboxes/zz404/allowlist", `{"senders":["example.org"]}`},
		{http.MethodPut, "/v1/retention", `{"inbox":"zz404","days":7}`},
	} {
		what := fmt.Sprintf("%s %s", route.method, route.path)
		expectStatus(t, agentJSON(t, srv.URL, ada, route.method, route.path, route.body), http.StatusForbidden, "agent "+what)
		expectStatus(t, operatorJSON(t, srv.URL, route.method, route.path, route.body), http.StatusNotFound, what)
	}
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodPost, "/v1/webhooks", `{"inbox":"","url":"https://198.51.100.7/hook"}`), http.StatusBadRequest, "webhook without an inbox")
	got := operatorJSON(t, srv.URL, http.MethodGet, "/v1/inboxes/zz404/allowlist", "")
	if body := readBody(t, got); got.StatusCode != http.StatusOK || !strings.Contains(body, `"set":false`) {
		t.Fatalf("GET allowlist %d %s", got.StatusCode, body)
	}
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodPost, "/v1/grants", `{"agent":"nobody","inbox":"*","permission":"inbox:create"}`), http.StatusNotFound, "grant for an unknown agent")
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodPost, "/v1/grants", `{"agent":"ada","inbox":"*","permission":"inbox:create"}`), http.StatusCreated, "grant on *")
}
