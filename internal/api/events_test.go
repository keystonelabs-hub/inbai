// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/auth"
	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

func TestIngestHintFeedsTheCursor(t *testing.T) {
	mail := &fakeMail{id: "alice-id", messages: []mailbackend.Message{{ID: "m", Subject: "hello"}}}
	svc := service.New(mail)
	svc.SetFeed(events.New(&store.Memory{}))
	srv := httptest.NewServer((&Server{
		Service: svc, Token: "operator-token", Domain: "example.com", IngestSecret: "hint",
	}).Handler())
	defer srv.Close()

	res := call(t, srv.URL, http.MethodPost, "/v1/inboxes", "operator-token", `{"localPart":"alice"}`, "")
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create %d %s", res.StatusCode, readBody(t, res))
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/hooks/ingest", strings.NewReader(`{"events":[{"type":"message-ingest.ham","data":{"accountId":4,"to":["alice@example.com"]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Inbai-Ingest", "hint")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusAccepted || !strings.Contains(readBody(t, res), `"synced":1`) {
		t.Fatalf("ingest %d", res.StatusCode)
	}
	res = call(t, srv.URL, http.MethodGet, "/v1/events?inbox=alice-id&timeout=0", "operator-token", "", "")
	body := readBody(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"messageId":"m-new"`) || !strings.Contains(body, `"kind":"created"`) {
		t.Fatalf("events %d %s", res.StatusCode, body)
	}

	hook := call(t, srv.URL, http.MethodPost, "/v1/webhooks", "operator-token", `{"inbox":"alice-id","url":"https://198.51.100.7/hook"}`, "")
	if hook.StatusCode != http.StatusCreated || !strings.Contains(readBody(t, hook), `"secret"`) {
		t.Fatalf("webhook %d", hook.StatusCode)
	}

	for _, internal := range []string{"http://127.0.0.1:5432/", "https://169.254.169.254/latest", "https://10.0.0.2/hook"} {
		refused := call(t, srv.URL, http.MethodPost, "/v1/webhooks", "operator-token", `{"inbox":"alice-id","url":"`+internal+`"}`, "")
		if refused.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: webhook %d, want 400", internal, refused.StatusCode)
		}
	}

	bounce, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/hooks/ingest", strings.NewReader(`{"events":[{"type":"delivery.dsn-temp-fail","data":{"to":"soft@example.com","details":"451 later"}},{"type":"delivery.dsn-perm-fail","data":{"to":"bad@example.com","details":"550 user unknown"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	bounce.Header.Set("Content-Type", "application/json")
	bounce.Header.Set("X-Inbai-Ingest", "hint")
	res, err = http.DefaultClient.Do(bounce)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusAccepted || !strings.Contains(readBody(t, res), `"suppressed":1`) {
		t.Fatalf("bounce %d", res.StatusCode)
	}
	denied := call(t, srv.URL, http.MethodPost, "/v1/inboxes/alice-id/messages", "operator-token", `{"from":"alice@example.com","to":"bad@example.com","subject":"hi","text":"hi"}`, "")
	if denied.StatusCode != http.StatusConflict || mail.sent != 0 {
		t.Fatalf("suppressed send %d sent %d", denied.StatusCode, mail.sent)
	}
	allowed := call(t, srv.URL, http.MethodPost, "/v1/inboxes/alice-id/messages", "operator-token", `{"from":"alice@example.com","to":"soft@example.com","subject":"hi","text":"hi"}`, "")
	if allowed.StatusCode != http.StatusAccepted || mail.sent != 1 {
		t.Fatalf("soft send %d sent %d", allowed.StatusCode, mail.sent)
	}
	list := call(t, srv.URL, http.MethodGet, "/v1/suppressions", "operator-token", "", "")
	if list.StatusCode != http.StatusOK || !strings.Contains(readBody(t, list), "bad@example.com") {
		t.Fatalf("list %d", list.StatusCode)
	}
}

func TestEventsLatestWaitsFromTheHeadAndReturnsTheCursor(t *testing.T) {
	log := &store.Memory{}
	svc := service.New(&fakeMail{})
	svc.SetFeed(events.New(log))
	srv := httptest.NewServer((&Server{Service: svc, Token: "operator-token"}).Handler())
	defer srv.Close()
	if err := log.Put(context.Background(), "alice-id", "", "s1", []store.Record{{MessageID: "m-1", Kind: "created"}, {MessageID: "m-2", Kind: "created"}}); err != nil {
		t.Fatal(err)
	}
	res := call(t, srv.URL, http.MethodGet, "/v1/events?inbox=alice-id&latest=true&timeout=0", "operator-token", "", "")
	if body := readBody(t, res); res.StatusCode != http.StatusOK || body != `{"after":2,"events":[]}`+"\n" {
		t.Fatalf("latest %d %q", res.StatusCode, body)
	}
	res = call(t, srv.URL, http.MethodGet, "/v1/events?inbox=alice-id&after=1&timeout=0", "operator-token", "", "")
	if body := readBody(t, res); res.StatusCode != http.StatusOK || strings.Contains(body, "m-1") || !strings.Contains(body, "m-2") || !strings.Contains(body, `"after":2`) {
		t.Fatalf("after %d %s", res.StatusCode, body)
	}
	res = call(t, srv.URL, http.MethodGet, "/v1/events?inbox=alice-id&after=5&timeout=0", "operator-token", "", "")
	if body := readBody(t, res); res.StatusCode != http.StatusOK || !strings.Contains(body, `"after":5`) {
		t.Fatalf("unchanged %d %s", res.StatusCode, body)
	}
	for _, query := range []string{"latest=true&after=1", "latest=maybe"} {
		res = call(t, srv.URL, http.MethodGet, "/v1/events?inbox=alice-id&timeout=0&"+query, "operator-token", "", "")
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", query, res.StatusCode, readBody(t, res))
		}
	}
}

func TestHealthAndAMissingEventStore(t *testing.T) {
	srv := httptest.NewServer((&Server{Service: service.New(&fakeMail{}), Token: "operator-token"}).Handler())
	defer srv.Close()
	res, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK || !strings.Contains(readBody(t, res), "ok") {
		t.Fatalf("health %d", res.StatusCode)
	}
	res, err = http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK || !strings.Contains(readBody(t, res), "inbai_events_appended_total") {
		t.Fatalf("metrics %d", res.StatusCode)
	}
	res = call(t, srv.URL, http.MethodGet, "/v1/events?inbox=alice-id&timeout=0", "operator-token", "", "")
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("events %d %s", res.StatusCode, readBody(t, res))
	}
}

func TestTheEleventhWaitingCallOfAnAgentIsTooMany(t *testing.T) {
	svc := service.New(&fakeMail{})
	svc.SetFeed(events.New(&store.Memory{}))
	dir := auth.NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787")
	srv := httptest.NewServer((&Server{Service: svc, Directory: dir, Token: "operator-token", Issuer: "http://127.0.0.1:8787"}).Handler())
	defer srv.Close()
	token := grantedToken(t, srv.URL, "reader", "read")
	ctx, hangUp := context.WithCancel(context.Background())
	defer hangUp()
	wait := func(ctx context.Context, timeout string) (int, string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/v1/events?inbox=inbox-a&latest=true&timeout="+timeout, nil)
		if err != nil {
			return 0, "", err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, "", err
		}
		return res.StatusCode, readBody(t, res), nil
	}
	var open sync.WaitGroup
	for range service.MaxWaitingCalls {
		open.Go(func() {
			for ctx.Err() == nil {
				_, _, _ = wait(ctx, "25")
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
	// The ten calls start in their own time, so one more may take a place first. The one that
	// finds none then tries again.
	until := func(want int) string {
		t.Helper()
		var code int
		var body string
		for range 20 {
			var err error
			if code, body, err = wait(context.Background(), "1"); err != nil {
				t.Fatal(err)
			}
			if code == want {
				return body
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("one more call = %d %s, want %d", code, body, want)
		return ""
	}
	if body := until(http.StatusTooManyRequests); !strings.Contains(body, "already has 10 open waiting calls") {
		t.Fatalf("429 body %s", body)
	}
	res := call(t, srv.URL, http.MethodPost, "/mcp", token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait_for_message","arguments":{"inbox":"inbox-a","timeoutSeconds":1}}}`, "")
	if body := readBody(t, res); !strings.Contains(body, `"isError":true`) || !strings.Contains(body, "already has 10 open waiting calls") {
		t.Fatalf("wait_for_message %s", body)
	}
	hangUp()
	open.Wait()
	until(http.StatusOK)
}
