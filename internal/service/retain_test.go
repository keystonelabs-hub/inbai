// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

func TestSweepDeletesMailOlderThanRetention(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	mail := &fakeMail{messages: []mailbackend.Message{
		{ID: "old", ReceivedAt: now.AddDate(0, 0, -31)},
		{ID: "new", ReceivedAt: now.AddDate(0, 0, -1)},
		{ID: "undated"},
	}}
	svc := New(mail)
	svc.now = func() time.Time { return now }
	if _, err := svc.Sweep(context.Background(), Caller{Agent: "ada"}, 30); !errors.Is(err, ErrForbidden) || mail.dir {
		t.Fatalf("agent sweep err %v listed %v", err, mail.dir)
	}
	if err := svc.SetRetention(context.Background(), Caller{Agent: "ada"}, "", 7); !errors.Is(err, ErrForbidden) {
		t.Fatalf("agent set %v", err)
	}
	n, err := svc.Sweep(context.Background(), Caller{Operator: true}, 30)
	if err != nil || n != 1 || len(mail.removed) != 1 || mail.removed[0] != "old" {
		t.Fatalf("deleted %d removed %v err %v", n, mail.removed, err)
	}
	if err := svc.SetRetention(context.Background(), Caller{Operator: true}, "alice-id", 0); err != nil {
		t.Fatal(err)
	}
	mail.removed = nil
	n, err = svc.Sweep(context.Background(), Caller{Operator: true}, 30)
	if err != nil || n != 0 || len(mail.removed) != 0 {
		t.Fatalf("override deleted %d removed %v err %v", n, mail.removed, err)
	}
	days, set, err := svc.RetentionDays(Caller{Operator: true}, "")
	if err != nil || set || days != 0 {
		t.Fatalf("server days %d set %v err %v", days, set, err)
	}
}

// goneMail answers ErrNoInbox, or another error, for the inboxes in gone.
type goneMail struct {
	*fakeMail
	gone map[string]error
}

func (g *goneMail) List(ctx context.Context, account string, page mailbackend.Page) ([]mailbackend.Message, string, error) {
	if err := g.gone[account]; err != nil {
		return nil, "", err
	}
	return g.fakeMail.List(ctx, account, page)
}

func TestSweepSkipsAnInboxThatIsGone(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	mail := &goneMail{
		fakeMail: &fakeMail{
			accounts: []mailbackend.Account{{ID: "gone-id", Local: "gone"}, {ID: "alice-id", Local: "alice"}},
			messages: []mailbackend.Message{{ID: "old", ReceivedAt: now.AddDate(0, 0, -31)}},
		},
		gone: map[string]error{"gone-id": fmt.Errorf("list: %w", mailbackend.ErrNoInbox)},
	}
	svc := New(mail)
	svc.now = func() time.Time { return now }
	n, err := svc.Sweep(context.Background(), Caller{Operator: true}, 30)
	if err != nil || n != 1 || len(mail.removed) != 1 || mail.removed[0] != "old" {
		t.Fatalf("deleted %d removed %v err %v", n, mail.removed, err)
	}
	rows, _, err := svc.Audit(context.Background(), Caller{Operator: true}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var kept int
	for _, row := range rows {
		if row.Action == "retention" && strings.HasPrefix(row.Target, "gone-id") {
			t.Fatalf("audit row for the skipped inbox: %+v", row)
		}
		if row.Action == "retention" {
			kept++
		}
	}
	if kept != 1 {
		t.Fatalf("retention audit rows %d, want 1", kept)
	}
}

func TestSweepStopsOnAnotherInboxError(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	mail := &goneMail{
		fakeMail: &fakeMail{
			accounts: []mailbackend.Account{{ID: "busy-id", Local: "busy"}, {ID: "alice-id", Local: "alice"}},
			messages: []mailbackend.Message{{ID: "old", ReceivedAt: now.AddDate(0, 0, -31)}},
		},
		gone: map[string]error{"busy-id": mailbackend.ErrBusy},
	}
	svc := New(mail)
	svc.now = func() time.Time { return now }
	n, err := svc.Sweep(context.Background(), Caller{Operator: true}, 30)
	if !errors.Is(err, mailbackend.ErrBusy) || n != 0 || len(mail.removed) != 0 {
		t.Fatalf("deleted %d removed %v err %v", n, mail.removed, err)
	}
}
