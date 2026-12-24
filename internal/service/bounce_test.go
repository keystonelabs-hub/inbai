// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

func TestBounceReasonIsStoredInEveryLanguage(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		svc := open(&eventMail{})
		if svc.db != nil {
			svc.SetFeed(events.New(svc.db))
		} else {
			svc.SetFeed(events.New(&store.Memory{}))
		}
		// The prefix is 24 bytes, so 216 are left for the text.
		run := strconv.FormatInt(time.Now().UnixNano(), 36)
		var notices []Notice
		want := map[string]string{}
		for name, tc := range map[string]struct{ details, reason string }{
			"even":      {strings.Repeat("é", 200), ": " + strings.Repeat("é", 108)},
			"odd":       {"x" + strings.Repeat("é", 200), ": x" + strings.Repeat("é", 107)},
			"three":     {strings.Repeat("届", 200), ": " + strings.Repeat("届", 72)},
			"four":      {"ab" + strings.Repeat("📮", 200), ": ab" + strings.Repeat("📮", 53)},
			"nul":       {"550 no\x00 user", ": 550 no user"},
			"broken":    {"550 caf\xe9 closed", ": 550 caf closed"},
			"only nul":  {"\x00 ", ""},
			"plain":     {"550 user unknown", ": 550 user unknown"},
			"long":      {strings.Repeat("a", 300), ": " + strings.Repeat("a", 216)},
			"no reason": {"", ""},
		} {
			address := strings.ReplaceAll(name, " ", "-") + "-" + run + "@bounce.example"
			notices = append(notices, Notice{Type: "delivery.dsn-perm-fail", To: []string{address}, Details: tc.details})
			want[address] = "delivery.dsn-perm-fail" + tc.reason
		}
		_, suppressed, err := svc.Observe(context.Background(), notices)
		if err != nil || suppressed != len(notices) {
			t.Errorf("suppressed %d of %d, err %v", suppressed, len(notices), err)
		}
		list, err := svc.Suppressions(context.Background(), operator)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, row := range list {
			got[row.Address] = row.Reason
		}
		for address, reason := range want {
			if got[address] != reason || len(reason) > 240 || !utf8.ValidString(got[address]) {
				t.Errorf("%s: reason %q, want %q", address, got[address], reason)
			}
		}
	})
}

// brokenLog fails for one address and works for the others.
type brokenLog struct {
	store.Log
	address string
	err     error
}

func (l brokenLog) Suppress(ctx context.Context, address, reason string) error {
	if address == l.address {
		return l.err
	}
	return l.Log.Suppress(ctx, address, reason)
}

func (l brokenLog) InboxByAddress(ctx context.Context, address string) (string, bool, error) {
	if address == l.address {
		return "", false, l.err
	}
	return l.Log.InboxByAddress(ctx, address)
}

func TestOneFailedNoticeDoesNotStopTheOthers(t *testing.T) {
	ctx := context.Background()
	log := &store.Memory{}
	down := errors.New("database down")
	svc := New(&eventMail{state: "s0", next: mailbackend.Delta{State: "s1", Created: []string{"m"}}})
	svc.SetFeed(events.New(brokenLog{Log: log, address: "one@example.com", err: down}))
	if err := svc.BindInbox(ctx, "inbox-a", "ada@example.com"); err != nil {
		t.Fatal(err)
	}
	synced, suppressed, err := svc.Observe(ctx, []Notice{
		{Type: "delivery.dsn-perm-fail", To: []string{"one@example.com", "two@example.com"}, Details: "550 user unknown"},
		{Type: "message-ingest.ham", To: []string{"one@example.com", "ada@example.com"}},
		{Type: "delivery.dsn-perm-fail", To: []string{"not an address", "three@example.com"}},
	})
	if !errors.Is(err, down) || synced != 1 || suppressed != 2 {
		t.Fatalf("synced %d, suppressed %d, err %v, want 1, 2 and the failure", synced, suppressed, err)
	}
	list, err := svc.Suppressions(ctx, operator)
	if err != nil || len(list) != 2 {
		t.Fatalf("suppressions %+v, err %v, want two and three", list, err)
	}
	if records, err := svc.Events(ctx, operator, "inbox-a", 0, 0); err != nil || len(records) != 1 {
		t.Fatalf("records %+v, err %v, want the new message", records, err)
	}
}
