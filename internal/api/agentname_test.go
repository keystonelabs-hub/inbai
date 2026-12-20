// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/service"
)

const agentRule = "an agent name is 1 to 64 of a-z, 0-9, '.', '-', and '_', and starts and ends with a letter or digit"

func TestBadAgentNameIsBadRequest(t *testing.T) {
	srv, _ := keyServer(t, newCredentialStore(), nil)
	for _, name := range []string{"Ada", "ada bob", "ada\nbob", "-ada", strings.Repeat("a", 65)} {
		body, err := json.Marshal(map[string]string{"name": name})
		if err != nil {
			t.Fatal(err)
		}
		for path, req := range map[string]string{
			"/v1/agents": string(body),
			"/v1/agents/" + url.PathEscape(name) + "/keys": `{}`,
		} {
			res := operatorJSON(t, srv.URL, http.MethodPost, path, req)
			var problem problemBody
			status := res.StatusCode
			mustJSON(t, res, &problem)
			if status != http.StatusBadRequest || !strings.Contains(problem.Detail, agentRule) {
				t.Fatalf("%s for %q: %d %+v", path, name, status, problem)
			}
		}
	}
	if got := auditActions(t, srv.URL); got != "" {
		t.Fatalf("a refused name was audited: %q", got)
	}
	issueKey(t, srv.URL, "ada", "")
	if res := operatorJSON(t, srv.URL, http.MethodPost, "/v1/agents", `{"name":"my-agent-1"}`); res.StatusCode != http.StatusCreated {
		t.Fatalf("a good name: %d %s", res.StatusCode, readBody(t, res))
	}
}

// An HTTP header cannot carry a line break, so the line break goes straight to the handler.
// A tab inside a header value reaches the server as it is.
func TestIdempotencyKeyWithAControlCharacterIsBadRequest(t *testing.T) {
	handler := (&Server{Service: service.New(&fakeMail{id: "id"}), Token: "operator-token", Domain: "example.com"}).Handler()
	for _, key := range []string{"k\n1", "k\t1"} {
		req := httptest.NewRequest(http.MethodPost, "/v1/inboxes", strings.NewReader(`{"localPart":"alice"}`))
		req.Header.Set("Authorization", "Bearer operator-token")
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "control character") {
			t.Fatalf("%q: %d %s", key, rec.Code, rec.Body.String())
		}
	}

	srv := badNameServer(&badNameMail{fakeMail: &fakeMail{id: "id"}})
	defer srv.Close()
	for _, key := range []string{`k\n1`, `k\u00001`, `k\t1`} {
		text, isErr := callTool(t, srv.URL, "operator-token", "create_inbox", `{"name":"alice","idempotencyKey":"`+key+`"}`)
		if !isErr || !strings.Contains(text, "control character") {
			t.Fatalf("create_inbox %s: error %v text %q", key, isErr, text)
		}
	}
	if text, isErr := callTool(t, srv.URL, "operator-token", "create_inbox", `{"name":"alice","idempotencyKey":"k1"}`); isErr {
		t.Fatalf("a good key: %q", text)
	}
}
