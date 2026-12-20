// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/auth"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// deleteServer is a server whose service and directory keep their state in memory.
func deleteServer(t *testing.T) (*httptest.Server, *service.Service) {
	t.Helper()
	mail := &fakeMail{messages: []mailbackend.Message{{ID: "m", Subject: "hello"}}}
	svc := service.New(mail)
	srv := httptest.NewServer((&Server{
		Service:   svc,
		Directory: auth.NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787"),
		Token:     "operator-token",
		Issuer:    "http://127.0.0.1:8787",
	}).Handler())
	t.Cleanup(srv.Close)
	return srv, svc
}

func TestDeleteAgentAnswers204AndItsTokenStopsWorking(t *testing.T) {
	srv, _ := deleteServer(t)
	cred := suspendTestAgentCredential(t, srv.URL, "ada")
	token := exchangeTestToken(t, srv.URL, cred)

	if res := operatorJSON(t, srv.URL, http.MethodDelete, "/v1/agents/ada", ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete %d %s", res.StatusCode, readBody(t, res))
	}
	if res := agentGet(t, srv.URL, token, "/v1/inboxes/inbox-a/messages"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("token after delete %d", res.StatusCode)
	}
	if res := agentJSON(t, srv.URL, token, http.MethodPost, "/mcp", mcpList); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("mcp after delete %d", res.StatusCode)
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {cred.ID}, "client_secret": {cred.Secret}}
	res, err := http.Post(srv.URL+"/oauth/token", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode == http.StatusOK {
		t.Fatalf("secret after delete %d", res.StatusCode)
	}
	_ = res.Body.Close()
	if res := operatorJSON(t, srv.URL, http.MethodDelete, "/v1/agents/ada", ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("second delete %d %s", res.StatusCode, readBody(t, res))
	}
	if got := auditActions(t, srv.URL); got != "agent.create grant agent.delete" {
		t.Fatalf("audit %q", got)
	}
}

func TestDeleteAgentAnswers404ForAnUnknownName(t *testing.T) {
	srv, _ := deleteServer(t)
	if res := operatorJSON(t, srv.URL, http.MethodDelete, "/v1/agents/bob", ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown agent %d %s", res.StatusCode, readBody(t, res))
	}
}

func TestDeleteAgentAnswers409WhileItOwnsAnInbox(t *testing.T) {
	srv, svc := deleteServer(t)
	token := suspendTestAgentToken(t, srv.URL, "ada")
	svc.Allow("ada", "inbox-a", service.PermOwner)

	res := operatorJSON(t, srv.URL, http.MethodDelete, "/v1/agents/ada", "")
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("delete owner %d", res.StatusCode)
	}
	if body := readBody(t, res); !strings.Contains(body, "inbox-a") {
		t.Fatalf("refusal does not name the inbox: %s", body)
	}
	if res := agentGet(t, srv.URL, token, "/v1/inboxes/inbox-a/messages"); res.StatusCode != http.StatusOK {
		t.Fatalf("agent after refused delete %d", res.StatusCode)
	}
}

func TestAgentCannotDeleteAnAgentNorItself(t *testing.T) {
	srv, _ := deleteServer(t)
	token := suspendTestAgentToken(t, srv.URL, "ada")
	suspendTestAgentCredential(t, srv.URL, "bob")

	for _, name := range []string{"ada", "bob"} {
		if res := agentJSON(t, srv.URL, token, http.MethodDelete, "/v1/agents/"+name, ""); res.StatusCode != http.StatusForbidden {
			t.Fatalf("agent deletes %s: %d %s", name, res.StatusCode, readBody(t, res))
		}
	}
	if res := agentGet(t, srv.URL, token, "/v1/inboxes/inbox-a/messages"); res.StatusCode != http.StatusOK {
		t.Fatalf("agent after refused delete %d", res.StatusCode)
	}
}
