// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/auth"
	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/service"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// jsonRoutes is every route that reads a JSON body with readJSON, with a body
// that has each field the route requires.
var jsonRoutes = []struct{ method, path, body string }{
	{http.MethodPost, "/v1/agents", `"name":"ada"`},
	{http.MethodPost, "/v1/agents/ada/keys", `"label":"ci"`},
	{http.MethodPost, "/v1/grants", `"agent":"ada","inbox":"alice-id","permission":"read"`},
	{http.MethodPut, "/v1/retention", `"days":7`},
	{http.MethodPut, "/v1/domains/example.com", `"open":true`},
	{http.MethodPost, "/v1/inboxes", `"localPart":"alice"`},
	{http.MethodPost, "/v1/inboxes/alice-id/shares", `"agent":"ada","permission":"read"`},
	{http.MethodPut, "/v1/inboxes/alice-id/allowlist", `"senders":[]`},
	{http.MethodPut, "/v1/inboxes/alice-id/quota", `"limitBytes":1024`},
	{http.MethodPost, "/v1/inboxes/generate", `"prefix":"qa","count":1`},
	{http.MethodPost, "/v1/inboxes/alice-id/messages", `"to":"bob@example.com","subject":"hi","text":"x"`},
	{http.MethodPost, "/v1/inboxes/alice-id/messages/m/reply", `"text":"x"`},
	{http.MethodPost, "/v1/webhooks", `"inbox":"alice-id","url":"https://example.com/hook"`},
	{http.MethodPut, "/v1/connect-code/limit", `"limit":5`},
	{http.MethodPost, "/v1/register", `"code":"c","label":"l"`},
}

func bodyServer(t *testing.T) http.Handler {
	t.Helper()
	return (&Server{Service: service.New(&fakeMail{id: "alice-id"}), Token: "operator-token", Domain: "example.com"}).Handler()
}

func problemDetail(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var problem struct {
		Status int    `json:"status"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
		t.Fatalf("not a problem: %d %s", rec.Code, rec.Body.String())
	}
	return problem.Detail
}

// A field a route does not have is refused and named, on every JSON route,
// before anything is done.
func TestUnknownFieldIsRefusedAndNamed(t *testing.T) {
	handler := bodyServer(t)
	for _, route := range jsonRoutes {
		rec := serveOnce(t, handler, route.method, route.path, `{`+route.body+`,"nope":1}`, "unknown-field")
		if rec.Code != http.StatusBadRequest || problemDetail(t, rec) != `unknown field "nope"` {
			t.Errorf("%s %s: %d %s", route.method, route.path, rec.Code, rec.Body.String())
		}
	}
}

// A body that is not JSON is still "request body is not JSON"; /v1/register
// keeps its own text that names its fields.
func TestBrokenBodyIsNotJSON(t *testing.T) {
	handler := bodyServer(t)
	for _, route := range jsonRoutes {
		want := "request body is not JSON"
		if route.path == "/v1/register" {
			want = `request body is not JSON with "code" and "label"`
		}
		rec := serveOnce(t, handler, route.method, route.path, `{"nope":`, "broken")
		if rec.Code != http.StatusBadRequest || problemDetail(t, rec) != want {
			t.Errorf("%s %s: %d %s", route.method, route.path, rec.Code, rec.Body.String())
		}
	}
}

// "X is required" is for a JSON body that lacks X, not for a broken one.
func TestMissingRequiredField(t *testing.T) {
	handler := bodyServer(t)
	for _, route := range []struct{ method, path, want string }{
		{http.MethodPut, "/v1/retention", "days is required"},
		{http.MethodPut, "/v1/inboxes/alice-id/allowlist", "senders is required"},
		{http.MethodPut, "/v1/inboxes/alice-id/quota", "limitBytes is required"},
		{http.MethodPut, "/v1/connect-code/limit", "limit is required"},
	} {
		rec := serveOnce(t, handler, route.method, route.path, `{}`, "required")
		if rec.Code != http.StatusBadRequest || problemDetail(t, rec) != route.want {
			t.Errorf("%s %s: %d %s", route.method, route.path, rec.Code, rec.Body.String())
		}
	}
}

// A period above the longest one is refused, and the one in force stays.
func TestRetentionAboveTheLongestPeriod(t *testing.T) {
	handler := bodyServer(t)
	if rec := serveOnce(t, handler, http.MethodPut, "/v1/retention", `{"days":36500}`, "longest"); rec.Code != http.StatusOK {
		t.Fatalf("36500 days: %d %s", rec.Code, rec.Body.String())
	}
	for _, days := range []string{"36501", "2147483648", "9223372036854775807"} {
		rec := serveOnce(t, handler, http.MethodPut, "/v1/retention", `{"days":`+days+`}`, "above-"+days)
		if rec.Code != http.StatusBadRequest || !strings.Contains(problemDetail(t, rec), "retention days must be from 0 to 36500") {
			t.Errorf("%s days: %d %s", days, rec.Code, rec.Body.String())
		}
	}
	if rec := serveOnce(t, handler, http.MethodGet, "/v1/retention", "", ""); !strings.Contains(rec.Body.String(), `"days":36500`) {
		t.Errorf("after the refusals: %s", rec.Body.String())
	}
}

// Stalwart's ingest body may gain fields, so ingest ignores ones it does not know.
func TestIngestIgnoresUnknownFields(t *testing.T) {
	svc := service.New(&fakeMail{id: "alice-id"})
	svc.SetFeed(events.New(&store.Memory{}))
	handler := (&Server{Service: svc, Token: "operator-token", Domain: "example.com", IngestSecret: "hint"}).Handler()
	req := httptest.NewRequest(http.MethodPost, "/v1/hooks/ingest", strings.NewReader(`{"events":[],"nope":1}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Inbai-Ingest", "hint")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("ingest %d %s", rec.Code, rec.Body.String())
	}
}

// memoryClients is a client store in memory.
type memoryClients struct {
	mu      sync.Mutex
	clients map[string]store.OAuthClient
}

func (m *memoryClients) SaveOAuthClient(_ context.Context, client store.OAuthClient, _ int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clients[client.ID] = client
	return nil
}

func (m *memoryClients) OAuthClientByID(_ context.Context, id string) (store.OAuthClient, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	client, ok := m.clients[id]
	return client, ok, nil
}

// RFC 7591 tells /oauth/register to ignore client metadata it does not know.
func TestOAuthRegisterIgnoresUnknownFields(t *testing.T) {
	handler := (&Server{
		Service: service.New(&fakeMail{}),
		Issuer:  "http://127.0.0.1:8787",
		Clients: auth.NewClients(&memoryClients{clients: map[string]store.OAuthClient{}}, nil, nil),
	}).Handler()
	req := httptest.NewRequest(http.MethodPost, "/oauth/register", strings.NewReader(`{"redirect_uris":["https://claude.ai/cb"],"nope":1,"scope":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"client_id"`) {
		t.Fatalf("register %d %s", rec.Code, rec.Body.String())
	}
}
