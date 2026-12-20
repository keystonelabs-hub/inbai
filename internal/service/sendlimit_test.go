// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// usedCounters returns every send counter above zero, from memory or from PostgreSQL.
func usedCounters(t *testing.T, svc *Service) map[string]int {
	t.Helper()
	got := map[string]int{}
	if svc.db == nil {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		for key, used := range svc.sent {
			if used > 0 {
				got[key] = used
			}
		}
		return got
	}
	snap, err := svc.db.Export(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range snap.Quotas {
		if row.Used > 0 {
			got[row.Bucket] = row.Used
		}
	}
	return got
}

func TestRefusedSendNamesTheLimitAndWhenItResets(t *testing.T) {
	// 30 seconds into a minute, 11h59m30s before the next UTC midnight.
	base := time.Date(2026, 11, 23, 12, 0, 30, 0, time.UTC)
	cases := []struct {
		name                                 string
		inbox, domain, workspace, rcptPerMin int
		sends                                int
		want                                 string
		wait                                 time.Duration
	}{
		{"inbox", 2, 100, 100, 100, 2, "send limit reached: 2 sends a day for this inbox; resets at 00:00 UTC", 11*time.Hour + 59*time.Minute + 30*time.Second},
		{"sender domain", 100, 1, 100, 100, 1, "send limit reached: 1 send a day for this sender domain; resets at 00:00 UTC", 11*time.Hour + 59*time.Minute + 30*time.Second},
		{"server", 100, 100, 1, 100, 1, "send limit reached: 1 send a day for this server; resets at 00:00 UTC", 11*time.Hour + 59*time.Minute + 30*time.Second},
		{"recipient domain", 100, 100, 100, 1, 1, "send limit reached: 1 send a minute to two.test; try again in a minute", 30 * time.Second},
		{"zero", 100, 100, 100, 0, 0, "sending is turned off on this server", 0},
	}
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		for i, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				svc := open(&fakeMail{})
				// Each case runs on its own day, so the PostgreSQL counters of one case do not reach the next.
				now := base.AddDate(0, 0, i)
				svc.now = func() time.Time { return now }
				svc.SetSendLimits(tc.inbox, tc.domain, tc.workspace, tc.rcptPerMin)
				msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@two.test", Subject: "hi"}
				for n := range tc.sends {
					if err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
						t.Fatalf("send %d: %v", n+1, err)
					}
				}
				before := usedCounters(t, svc)
				err := svc.Deliver(context.Background(), operator, msg, "")
				if !errors.Is(err, ErrQuota) || err.Error() != tc.want {
					t.Fatalf("err %v, want %q", err, tc.want)
				}
				wait, ok := RetryAfter(err)
				if ok != (tc.wait > 0) || wait != tc.wait {
					t.Fatalf("retry after %v ok %v, want %v", wait, ok, tc.wait)
				}
				if after := usedCounters(t, svc); !reflect.DeepEqual(after, before) {
					t.Fatalf("a refused send changed the counters from %v to %v", before, after)
				}
			})
		}
	})
}

func TestZeroLimitIsNamedBeforeAFullCounter(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		svc := open(&fakeMail{})
		now := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(1, 100, 100, 100)
		msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@two.test", Subject: "hi"}
		if err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
			t.Fatal(err)
		}
		// The inbox counter is full, and the per-minute limit is now 0. Both stores name the 0.
		svc.SetSendLimits(1, 100, 100, 0)
		err := svc.Deliver(context.Background(), operator, msg, "")
		if !errors.Is(err, ErrQuota) || err.Error() != "sending is turned off on this server" {
			t.Fatalf("err %v", err)
		}
		if _, ok := RetryAfter(err); ok {
			t.Fatal("a limit of 0 has a retry time")
		}
	})
}

func TestFailedSendGivesEveryCounterBack(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		mail := &fakeMail{sendErr: errors.New("down")}
		svc := open(mail)
		now := time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(1, 1, 1, 1)
		msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@two.test", Subject: "hi"}
		if err := svc.Deliver(context.Background(), operator, msg, ""); err == nil || errors.Is(err, ErrQuota) {
			t.Fatalf("err %v, want the backend error", err)
		}
		if got := usedCounters(t, svc); len(got) != 0 {
			t.Fatalf("counters after a failed send %v", got)
		}
		mail.sendErr = nil
		if err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
			t.Fatal(err)
		}
	})
}

func TestRetryAfterIsOnlyForSendLimits(t *testing.T) {
	for _, err := range []error{ErrQuota, errInboxLimit{limit: 1}, ErrForbidden, nil} {
		if _, ok := RetryAfter(err); ok {
			t.Fatalf("%v has a retry time", err)
		}
	}
}
