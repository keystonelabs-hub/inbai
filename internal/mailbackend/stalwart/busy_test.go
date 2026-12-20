// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

const (
	requestsLimitBody = `{"type":"urn:ietf:params:jmap:error:limit","status":400,"limit":"maxConcurrentRequests","detail":"The request exceeds the maximum number of concurrent requests."}`
	uploadsLimitBody  = `{"type":"urn:ietf:params:jmap:error:limit","status":400,"limit":"maxConcurrentUpload","detail":"The request exceeds the maximum number of concurrent uploads."}`
	otherLimitBody    = `{"type":"urn:ietf:params:jmap:error:limit","status":400,"limit":"maxSizeRequest","detail":"The request is too large."}`
)

// busyCall is one way a client call reaches Stalwart: a JMAP request, an
// upload or a download. minBody is the least a try must send.
type busyCall struct {
	name      string
	limitBody string
	minBody   int
	success   func(w http.ResponseWriter)
	call      func(ctx context.Context, client *Client) error
	plainErr  string
}

var busyCalls = []busyCall{
	{
		name:      "jmap",
		limitBody: requestsLimitBody,
		minBody:   4096,
		success: func(w http.ResponseWriter) {
			writeMethods(w, []any{[]any{"Core/echo", map[string]any{"ok": true}, "e"}})
		},
		call: func(ctx context.Context, client *Client) error {
			_, err := client.invoke(ctx, "e", "Core/echo", map[string]any{"text": strings.Repeat("x", 4096)})
			return err
		},
		plainErr: "stalwart Core/echo returned HTTP 400",
	},
	{
		name:      "upload",
		limitBody: uploadsLimitBody,
		minBody:   4096,
		success: func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"blobId":"blob-1"}`))
		},
		call: func(ctx context.Context, client *Client) error {
			_, err := client.upload(ctx, "alice-id", "text/plain", []byte(strings.Repeat("y", 4096)))
			return err
		},
		plainErr: "stalwart upload returned HTTP 400",
	},
	{
		name:      "download",
		limitBody: requestsLimitBody,
		success: func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("attachment"))
		},
		call: func(ctx context.Context, client *Client) error {
			raw, err := client.download(ctx, "alice-id", "blob-1")
			if err == nil && string(raw) != "attachment" {
				return errors.New("download returned " + string(raw))
			}
			return err
		},
		plainErr: "download returned 400",
	},
}

// fastBusyWait makes the waits between tries short for one test.
func fastBusyWait(t *testing.T) {
	t.Helper()
	old := busyWait
	busyWait = time.Millisecond
	t.Cleanup(func() { busyWait = old })
}

// busyServer answers each request with the next entry of answers, and the
// last one again when they run out. It records every body it got.
type busyServer struct {
	mu      sync.Mutex
	bodies  []string
	answers []func(w http.ResponseWriter)
}

func (s *busyServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.bodies = append(s.bodies, r.Method+" "+r.URL.Path+"\n"+string(raw))
	n := len(s.bodies)
	s.mu.Unlock()
	answer := s.answers[len(s.answers)-1]
	if n <= len(s.answers) {
		answer = s.answers[n-1]
	}
	answer(w)
}

func (s *busyServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.bodies)
}

func status(code int, body string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}
}

func TestABusyAnswerIsSentAgainInFull(t *testing.T) {
	fastBusyWait(t)
	for _, tc := range busyCalls {
		t.Run(tc.name, func(t *testing.T) {
			busy := status(http.StatusBadRequest, tc.limitBody)
			fake := &busyServer{answers: []func(http.ResponseWriter){busy, busy, tc.success}}
			srv := httptest.NewServer(fake)
			defer srv.Close()
			if err := tc.call(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key"}); err != nil {
				t.Fatal(err)
			}
			if len(fake.bodies) != 3 {
				t.Fatalf("%d requests, want 3", len(fake.bodies))
			}
			for i, body := range fake.bodies {
				if len(body) < tc.minBody || body != fake.bodies[0] {
					t.Errorf("try %d sent %d bytes, want the whole first body of %d", i+1, len(body), len(fake.bodies[0]))
				}
			}
		})
	}
}

func TestStillBusyAfterEveryTryIsErrBusy(t *testing.T) {
	fastBusyWait(t)
	for _, tc := range busyCalls {
		t.Run(tc.name, func(t *testing.T) {
			fake := &busyServer{answers: []func(http.ResponseWriter){status(http.StatusBadRequest, tc.limitBody)}}
			srv := httptest.NewServer(fake)
			defer srv.Close()
			err := tc.call(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key"})
			if !errors.Is(err, mailbackend.ErrBusy) {
				t.Fatalf("err = %v, want ErrBusy", err)
			}
			// The log line names the server's limit and reason.
			if !strings.Contains(err.Error(), "maxConcurrentUpload") && !strings.Contains(err.Error(), "maxConcurrentRequests") ||
				!strings.Contains(err.Error(), "exceeds the maximum") {
				t.Errorf("err = %v, want the limit and the detail", err)
			}
			if fake.count() != busyTries {
				t.Errorf("%d requests, want %d", fake.count(), busyTries)
			}
		})
	}
}

func TestARateLimitAnswerIsSentAgain(t *testing.T) {
	fastBusyWait(t)
	for _, tc := range busyCalls {
		t.Run(tc.name, func(t *testing.T) {
			fake := &busyServer{answers: []func(http.ResponseWriter){status(http.StatusTooManyRequests, `{"detail":"slow down"}`), tc.success}}
			srv := httptest.NewServer(fake)
			defer srv.Close()
			if err := tc.call(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key"}); err != nil {
				t.Fatal(err)
			}
			if fake.count() != 2 {
				t.Fatalf("%d requests, want 2", fake.count())
			}
		})
	}
}

func TestAnotherBadRequestIsNotSentAgain(t *testing.T) {
	fastBusyWait(t)
	for _, tc := range busyCalls {
		for name, body := range map[string]string{"no limit": `{"type":"urn:ietf:params:jmap:error:notRequest"}`, "other limit": otherLimitBody, "not json": "bad"} {
			t.Run(tc.name+" "+name, func(t *testing.T) {
				fake := &busyServer{answers: []func(http.ResponseWriter){status(http.StatusBadRequest, body)}}
				srv := httptest.NewServer(fake)
				defer srv.Close()
				err := tc.call(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key"})
				if err == nil || err.Error() != tc.plainErr || errors.Is(err, mailbackend.ErrBusy) {
					t.Fatalf("err = %v, want %q", err, tc.plainErr)
				}
				if fake.count() != 1 {
					t.Errorf("%d requests, want 1", fake.count())
				}
			})
		}
	}
}

func TestAWaitEndsWithTheContext(t *testing.T) {
	old := busyWait
	busyWait = time.Minute
	t.Cleanup(func() { busyWait = old })
	for _, tc := range busyCalls {
		t.Run(tc.name, func(t *testing.T) {
			fake := &busyServer{answers: []func(http.ResponseWriter){status(http.StatusBadRequest, tc.limitBody)}}
			srv := httptest.NewServer(fake)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			start := time.Now()
			err := tc.call(ctx, &Client{BaseURL: srv.URL, APIKey: "key"})
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("err = %v, want the context's error", err)
			}
			if took := time.Since(start); took > 2*time.Second {
				t.Errorf("returned after %v", took)
			}
			if fake.count() != 1 {
				t.Errorf("%d requests, want 1", fake.count())
			}
		})
	}
}

// All waits of one request together stay well under a client's timeout.
func TestTheBusyWaitsStayShort(t *testing.T) {
	var worst time.Duration
	wait := busyFirstWait
	for try := 1; try < busyTries; try++ {
		worst += wait/2 + wait
		wait *= 2
	}
	if worst > time.Second {
		t.Fatalf("worst case %v of waiting", worst)
	}
}
