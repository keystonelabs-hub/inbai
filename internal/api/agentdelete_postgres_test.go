// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

// TestDeleteRegisteredAgentAgainstPostgres covers an agent that registered with the connect
// code: refused while it owns an inbox, then deleted with its key and its reconnect code, and
// its place under the agent limit free again.
func TestDeleteRegisteredAgentAgainstPostgres(t *testing.T) {
	var logs bytes.Buffer
	srv := registerServer(t, openRegisterDB(t), &logs)
	code := rotateCode(t, srv.URL)
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodPut, "/v1/connect-code/limit", `{"limit":1}`), http.StatusOK, "limit")
	ada := registerAgent(t, srv.URL, `{"code":"`+code+`"}`)
	if res := postRegister(t, srv.URL, `{"code":"`+code+`"}`); res.StatusCode == http.StatusCreated {
		t.Fatal("a second agent registered at the limit")
	}
	expectStatus(t, agentJSON(t, srv.URL, ada.Key, http.MethodPost, "/v1/inboxes", `{"localPart":"ada-box"}`), http.StatusCreated, "ada creates")

	res := operatorJSON(t, srv.URL, http.MethodDelete, "/v1/agents/"+ada.Agent, "")
	if body := readBody(t, res); res.StatusCode != http.StatusConflict || !strings.Contains(body, "box-ada-box") {
		t.Fatalf("delete an owner %d %s", res.StatusCode, body)
	}
	expectStatus(t, agentGet(t, srv.URL, ada.Key, "/v1/me"), http.StatusOK, "key after the refused delete")
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodDelete, "/v1/inboxes/box-ada-box", ""), http.StatusNoContent, "delete the inbox")

	pending := reconnectCode(t, srv.URL, ada.Agent)
	expectStatus(t, agentJSON(t, srv.URL, ada.Key, http.MethodDelete, "/v1/agents/"+ada.Agent, ""), http.StatusForbidden, "the agent deletes itself")
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodDelete, "/v1/agents/"+ada.Agent, ""), http.StatusNoContent, "delete")
	expectStatus(t, agentGet(t, srv.URL, ada.Key, "/v1/me"), http.StatusUnauthorized, "key after the delete")
	expectStatus(t, postRegister(t, srv.URL, `{"code":"`+pending+`"}`), http.StatusUnauthorized, "reconnect code after the delete")
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodDelete, "/v1/agents/"+ada.Agent, ""), http.StatusNotFound, "delete again")
	if body := readBody(t, agentGet(t, srv.URL, "operator-token", "/v1/agents")); strings.Contains(body, ada.Agent) {
		t.Fatalf("the deleted agent is listed: %s", body)
	}
	// The deleted agent's place under the limit is free.
	registerAgent(t, srv.URL, `{"code":"`+code+`"}`)

	audit := readBody(t, agentGet(t, srv.URL, "operator-token", "/v1/audit"))
	if !strings.Contains(audit, `"actor":"operator","action":"agent.delete","target":"`+ada.Agent+`"`) {
		t.Fatalf("audit %s", audit)
	}
}

// TestDeleteSignedInAgentAgainstPostgres covers an agent with sign-in connections: its access
// token, its refresh token, and an authorization code not yet exchanged all stop working.
func TestDeleteSignedInAgentAgainstPostgres(t *testing.T) {
	db, conn := openSignInDB(t)
	srv := signInServer(t, db, nil, nil)
	mcpURL := srv.URL + "/mcp"
	connectCode := rotateCode(t, srv.URL)
	authorize, tokenURL, register := discover(t, mcpURL)
	client := registerClient(t, strings.TrimSuffix(register, "/oauth/register"), `{"redirect_uris":["`+claudeRedirect+`"],"client_name":"Claude","token_endpoint_auth_method":"none"}`)

	code, verifier := signInFlow(t, authorize, mcpURL, client, connectCode, "a")
	_, agent := connectionOf(t, conn, client)
	first := postToken(t, tokenURL, codeForm(client, code, verifier, mcpURL))
	if first.Status != http.StatusOK || first.Refresh == "" {
		t.Fatalf("code exchange %+v", first)
	}
	// A second connection for the same agent, whose code is not exchanged yet.
	later, laterVerifier := signInFlow(t, authorize, mcpURL, client, reconnectCode(t, srv.URL, agent), "b")

	expectStatus(t, operatorJSON(t, srv.URL, http.MethodDelete, "/v1/agents/"+agent, ""), http.StatusNoContent, "delete")
	if status, _ := mcpStatus(t, srv.URL, first.Access); status != http.StatusUnauthorized {
		t.Fatalf("access token after the delete %d", status)
	}
	expectGrantError(t, postToken(t, tokenURL, refreshForm(client, first.Refresh, mcpURL)), http.StatusBadRequest, "invalid_grant", "refresh after the delete")
	expectGrantError(t, postToken(t, tokenURL, codeForm(client, later, laterVerifier, mcpURL)), http.StatusBadRequest, "invalid_grant", "code after the delete")
	var left int
	if err := conn.QueryRow(t.Context(), `
SELECT (SELECT count(*) FROM oauth_connection WHERE agent = $1) + (SELECT count(*) FROM oauth_code WHERE agent = $1)
     + (SELECT count(*) FROM oauth_refresh)`, agent).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("%d sign-in rows are left", left)
	}
}

// TestDeleteAgentWithACredentialAgainstPostgres covers an agent the operator created: its
// token stops, and a new agent with the same name has no grant, key, or webhook.
func TestDeleteAgentWithACredentialAgainstPostgres(t *testing.T) {
	db, _ := openSignInDB(t)
	srv := signInServer(t, db, nil, nil)
	create := operatorJSON(t, srv.URL, http.MethodPost, "/v1/agents", `{"name":"cy"}`)
	if create.StatusCode != http.StatusCreated {
		t.Fatalf("agent %d %s", create.StatusCode, readBody(t, create))
	}
	var cred testCredential
	mustJSON(t, create, &cred)
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodPost, "/v1/grants", `{"agent":"cy","inbox":"*","permission":"inbox:create"}`), http.StatusCreated, "grant")
	expectStatus(t, operatorJSON(t, srv.URL, http.MethodPost, "/v1/agents/cy/keys", `{}`), http.StatusCreated, "key")
	token := exchangeTestToken(t, srv.URL, cred)
	expectStatus(t, agentGet(t, srv.URL, token, "/v1/me"), http.StatusOK, "token before the delete")

	expectStatus(t, operatorJSON(t, srv.URL, http.MethodDelete, "/v1/agents/cy", ""), http.StatusNoContent, "delete")
	expectStatus(t, agentGet(t, srv.URL, token, "/v1/me"), http.StatusUnauthorized, "token after the delete")

	again := operatorJSON(t, srv.URL, http.MethodPost, "/v1/agents", `{"name":"cy"}`)
	if again.StatusCode != http.StatusCreated {
		t.Fatalf("agent again %d %s", again.StatusCode, readBody(t, again))
	}
	var fresh testCredential
	mustJSON(t, again, &fresh)
	next := exchangeTestToken(t, srv.URL, fresh)
	if body := readBody(t, agentGet(t, srv.URL, next, "/v1/me")); !strings.Contains(body, `"createInboxes":false`) {
		t.Fatalf("the new agent inherited a grant: %s", body)
	}
	if body := readBody(t, agentGet(t, srv.URL, "operator-token", "/v1/agents/cy/keys")); strings.Contains(body, `"id"`) {
		t.Fatalf("the new agent inherited a key: %s", body)
	}
	if body := readBody(t, agentGet(t, srv.URL, next, "/v1/webhooks")); strings.Contains(body, `"id"`) {
		t.Fatalf("the new agent inherited a webhook: %s", body)
	}
}
