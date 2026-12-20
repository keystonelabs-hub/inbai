// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/keystonelabs-hub/inbai/internal/store"
)

func TestRevokeCredentialAnswers(t *testing.T) {
	srv, _ := keyServer(t, newCredentialStore(), nil)
	cred := suspendTestAgentCredential(t, srv.URL, "ada")
	token := exchangeTestToken(t, srv.URL, cred)
	key := issueKey(t, srv.URL, "ada", "")

	// The agent may not revoke a credential, its own included, with a token or a key.
	for name, bearer := range map[string]string{"token": token, "key": key.Key} {
		for _, id := range []string{cred.ID, "unknown"} {
			if res := agentJSON(t, srv.URL, bearer, http.MethodDelete, "/v1/credentials/"+id, ""); res.StatusCode != http.StatusForbidden {
				t.Fatalf("agent %s revoking %s: %d %s", name, id, res.StatusCode, readBody(t, res))
			}
		}
	}
	if res := agentGet(t, srv.URL, token, "/v1/inboxes/inbox-a/messages"); res.StatusCode != http.StatusOK {
		t.Fatalf("a refused revoke stopped the token: %d", res.StatusCode)
	}
	if res := operatorJSON(t, srv.URL, http.MethodDelete, "/v1/credentials/unknown", ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown id %d %s", res.StatusCode, readBody(t, res))
	}
	if res := operatorJSON(t, srv.URL, http.MethodDelete, "/v1/credentials/"+cred.ID, ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke %d %s", res.StatusCode, readBody(t, res))
	}
	if res := agentGet(t, srv.URL, token, "/v1/inboxes/inbox-a/messages"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("token after the revoke %d", res.StatusCode)
	}
	// The agent key is not a client credential and keeps working.
	if res := agentGet(t, srv.URL, key.Key, "/v1/inboxes/inbox-a/messages"); res.StatusCode != http.StatusOK {
		t.Fatalf("key after the revoke %d", res.StatusCode)
	}
	if res := operatorJSON(t, srv.URL, http.MethodDelete, "/v1/credentials/"+cred.ID, ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("second revoke %d", res.StatusCode)
	}
	if actions := auditActions(t, srv.URL); !strings.Contains(actions, "agent.credential.revoke") {
		t.Fatalf("audit %s", actions)
	}
}

// TestRevokeCredentialAgainstPostgres gives one agent two credentials, revokes the first, and
// checks that only the first stops, on its next request.
func TestRevokeCredentialAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("INBAI_TEST_DATABASE")
	if dsn == "" {
		t.Skip("INBAI_TEST_DATABASE is not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(424242)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(424242)`)
		_ = conn.Close(context.Background())
	})
	db, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := conn.Exec(ctx, `TRUNCATE agent_key, agent_credential, agent_suspension, access_grant, audit_event`); err != nil {
		t.Fatal(err)
	}

	srv, _ := keyServer(t, db, nil)
	first := suspendTestAgentCredential(t, srv.URL, "kai")
	second := suspendTestAgentCredential(t, srv.URL, "kai")
	firstToken := exchangeTestToken(t, srv.URL, first)
	secondToken := exchangeTestToken(t, srv.URL, second)
	for _, token := range []string{firstToken, secondToken} {
		if res := agentGet(t, srv.URL, token, "/v1/inboxes/inbox-a/messages"); res.StatusCode != http.StatusOK {
			t.Fatalf("before the revoke %d", res.StatusCode)
		}
	}
	if res := agentJSON(t, srv.URL, secondToken, http.MethodDelete, "/v1/credentials/"+first.ID, ""); res.StatusCode != http.StatusForbidden {
		t.Fatalf("agent revoke %d", res.StatusCode)
	}
	if res := operatorJSON(t, srv.URL, http.MethodDelete, "/v1/credentials/"+first.ID, ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke %d %s", res.StatusCode, readBody(t, res))
	}
	if res := agentGet(t, srv.URL, firstToken, "/v1/inboxes/inbox-a/messages"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("first token after the revoke %d", res.StatusCode)
	}
	if res := agentJSON(t, srv.URL, firstToken, http.MethodPost, "/mcp", mcpListOf("inbox-a")); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("first token on mcp after the revoke %d", res.StatusCode)
	}
	if status := tokenStatus(t, srv.URL, first); status != http.StatusUnauthorized {
		t.Fatalf("first secret after the revoke %d", status)
	}
	if res := agentGet(t, srv.URL, secondToken, "/v1/inboxes/inbox-a/messages"); res.StatusCode != http.StatusOK {
		t.Fatalf("second token after the revoke %d", res.StatusCode)
	}
	if res := agentGet(t, srv.URL, exchangeTestToken(t, srv.URL, second), "/v1/inboxes/inbox-a/messages"); res.StatusCode != http.StatusOK {
		t.Fatalf("new token from the second secret %d", res.StatusCode)
	}
	if actions := auditActions(t, srv.URL); strings.Count(actions, "agent.credential.revoke") != 1 {
		t.Fatalf("audit %s", actions)
	}
	if res := operatorJSON(t, srv.URL, http.MethodDelete, "/v1/credentials/"+first.ID, ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("second revoke %d", res.StatusCode)
	}
}

// tokenStatus is the status POST /oauth/token answers for a credential.
func tokenStatus(t *testing.T, base string, cred testCredential) int {
	t.Helper()
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {cred.ID}, "client_secret": {cred.Secret}}
	res, err := http.Post(base+"/oauth/token", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}
