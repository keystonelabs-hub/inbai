// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

type quotaMail struct {
	fakeMail
	quotas map[string]mailbackend.StorageQuota
}

func (q *quotaMail) GetStorageQuota(_ context.Context, id string) (mailbackend.StorageQuota, error) {
	if id == "no-such-inbox" {
		return mailbackend.StorageQuota{}, mailbackend.ErrNoInbox
	}
	return q.quotas[id], nil
}

func (q *quotaMail) SetStorageQuota(_ context.Context, id string, limitBytes int64) error {
	if id == "no-such-inbox" {
		return mailbackend.ErrNoInbox
	}
	if q.quotas == nil {
		q.quotas = map[string]mailbackend.StorageQuota{}
	}
	cur := q.quotas[id]
	cur.LimitBytes = limitBytes
	q.quotas[id] = cur
	return nil
}

func TestStorageQuotaRoutes(t *testing.T) {
	mail := &quotaMail{quotas: map[string]mailbackend.StorageQuota{
		"inbox-1": {LimitBytes: 104857600, UsedBytes: 512},
	}}
	srv := &Server{
		Service: service.New(mail),
		Token:   "secret",
		Domain:  "mail.example",
	}
	h := srv.Handler()

	// GET returns current quota.
	req := httptest.NewRequest(http.MethodGet, "/v1/inboxes/inbox-1/quota", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status %d: %s", rec.Code, rec.Body.String())
	}
	var got mailbackend.StorageQuota
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.LimitBytes != 104857600 || got.UsedBytes != 512 {
		t.Fatalf("get body %s err %v", rec.Body.String(), err)
	}

	// PUT updates quota.
	req = httptest.NewRequest(http.MethodPut, "/v1/inboxes/inbox-1/quota", strings.NewReader(`{"limitBytes":2048}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("put status %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.LimitBytes != 2048 {
		t.Fatalf("put body %s err %v", rec.Body.String(), err)
	}

	// An inbox the mail server does not have is 404, not 502.
	req = httptest.NewRequest(http.MethodGet, "/v1/inboxes/no-such-inbox/quota", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "inbox was not found") {
		t.Fatalf("get unknown inbox: %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPut, "/v1/inboxes/no-such-inbox/quota", strings.NewReader(`{"limitBytes":2048}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "inbox was not found") {
		t.Fatalf("put unknown inbox: %d %s", rec.Code, rec.Body.String())
	}

	// unlimited clears the cap, and GET says unlimited. 0 and any other word are 400 and keep the cap.
	put := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/v1/inboxes/inbox-1/quota", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := put(`{"limitBytes":"unlimited"}`); rec.Code != http.StatusOK || rec.Body.String() != `{"limitBytes":"unlimited","usedBytes":512}`+"\n" {
		t.Fatalf("put unlimited %d %q", rec.Code, rec.Body.String())
	}
	if mail.quotas["inbox-1"].LimitBytes != 0 {
		t.Fatalf("unlimited sent %d to the mail server", mail.quotas["inbox-1"].LimitBytes)
	}
	if rec := put(`{"limitBytes":2048}`); rec.Code != http.StatusOK {
		t.Fatalf("put 2048 %d", rec.Code)
	}
	for _, body := range []string{`{"limitBytes":0}`, `{"limitBytes":"lots"}`, `{"limitBytes":""}`, `{"limitBytes":-5}`, `{"limitBytes":1.5}`} {
		if rec := put(body); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "unlimited") {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body.String())
		}
	}
	if mail.quotas["inbox-1"].LimitBytes != 2048 {
		t.Fatalf("a refused PUT changed the cap to %d", mail.quotas["inbox-1"].LimitBytes)
	}

	// Missing limitBytes returns 400.
	req = httptest.NewRequest(http.MethodPut, "/v1/inboxes/inbox-1/quota", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing field status %d", rec.Code)
	}

	// Unsupported backend returns 501.
	plain := (&Server{Service: service.New(&fakeMail{}), Token: "secret"}).Handler()
	req = httptest.NewRequest(http.MethodGet, "/v1/inboxes/inbox-1/quota", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec = httptest.NewRecorder()
	plain.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("unsupported status %d: %s", rec.Code, rec.Body.String())
	}
}
