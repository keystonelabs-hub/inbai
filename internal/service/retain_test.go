// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

func TestSweepGoesOnAfterAnInboxThatFails(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	refused := errors.New("login refused")
	broken := errors.New("broken")
	mail := &goneMail{
		fakeMail: &fakeMail{
			accounts: []mailbackend.Account{{ID: "bad-id", Local: "bad"}, {ID: "alice-id", Local: "alice"}, {ID: "worse-id", Local: "worse"}},
			messages: []mailbackend.Message{{ID: "old", ReceivedAt: now.AddDate(0, 0, -31)}},
		},
		gone: map[string]error{"bad-id": fmt.Errorf("list: %w", refused), "worse-id": broken},
	}
	svc := New(mail)
	svc.now = func() time.Time { return now }
	if n, err := svc.Sweep(context.Background(), Caller{Agent: "ada"}, 30); !errors.Is(err, ErrForbidden) || n != 0 || len(mail.removed) != 0 {
		t.Fatalf("agent sweep deleted %d removed %v err %v", n, mail.removed, err)
	}
	n, err := svc.Sweep(context.Background(), Caller{Operator: true}, 30)
	if n != 1 || len(mail.removed) != 1 || mail.removed[0] != "old" {
		t.Fatalf("deleted %d removed %v err %v", n, mail.removed, err)
	}
	if !errors.Is(err, refused) || !errors.Is(err, broken) || !strings.Contains(err.Error(), "inbox bad-id: ") || !strings.Contains(err.Error(), "inbox worse-id: ") {
		t.Fatalf("sweep err %v, want both failures with their inbox", err)
	}
}

func TestSweepStopsWhenTheContextEnds(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	mail := &goneMail{
		fakeMail: &fakeMail{
			accounts: []mailbackend.Account{{ID: "slow-id", Local: "slow"}, {ID: "alice-id", Local: "alice"}},
			messages: []mailbackend.Message{{ID: "old", ReceivedAt: now.AddDate(0, 0, -31)}},
		},
		gone: map[string]error{"slow-id": context.Canceled},
	}
	svc := New(mail)
	svc.now = func() time.Time { return now }
	if n, err := svc.Sweep(ctx, Caller{Operator: true}, 30); !errors.Is(err, context.Canceled) || n != 0 || len(mail.removed) != 0 {
		t.Fatalf("deleted %d removed %v err %v", n, mail.removed, err)
	}
}

func TestSweepGoesOnAfterABusyInbox(t *testing.T) {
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
	if !errors.Is(err, mailbackend.ErrBusy) || !strings.Contains(err.Error(), "inbox busy-id: ") || n != 1 || len(mail.removed) != 1 {
		t.Fatalf("deleted %d removed %v err %v", n, mail.removed, err)
	}
}

// stopMail deletes a number of messages and then answers each delete with err.
// It ends the run's context first when stop is set.
type stopMail struct {
	*fakeMail
	deletes int
	err     error
	stop    context.CancelFunc
}

func (m *stopMail) Delete(ctx context.Context, account, id string) error {
	if len(m.removed) == m.deletes {
		if m.stop != nil {
			m.stop()
		}
		return m.err
	}
	return m.fakeMail.Delete(ctx, account, id)
}

// threeOld is an inbox with three messages that are older than 30 days.
func threeOld(now time.Time) *fakeMail {
	old := now.AddDate(0, 0, -31)
	return &fakeMail{messages: []mailbackend.Message{{ID: "a", ReceivedAt: old}, {ID: "b", ReceivedAt: old}, {ID: "c", ReceivedAt: old}}}
}

// sweepRows returns the targets of the audit rows about deleted old mail.
func sweepRows(t *testing.T, svc *Service) []string {
	t.Helper()
	var targets []string
	for after := int64(0); ; {
		rows, next, err := svc.Audit(context.Background(), Caller{Operator: true}, after, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.Action == "retention" {
				targets = append(targets, row.Target)
			}
		}
		if next == 0 {
			return targets
		}
		after = next
	}
}

func TestSweepCountsWhatItDeletedBeforeAnInboxFailed(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	broken := errors.New("broken")
	for _, c := range []struct {
		name    string
		deletes int
		err     error
		want    error
		rows    []string
	}{
		{"third delete fails", 2, broken, broken, []string{"alice-id 2"}},
		{"first delete fails", 0, broken, broken, nil},
		{"inbox deleted halfway", 2, mailbackend.ErrNoInbox, nil, []string{"alice-id 2"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			mail := &stopMail{fakeMail: threeOld(now), deletes: c.deletes, err: c.err}
			svc := New(mail)
			svc.now = func() time.Time { return now }
			if n, err := svc.Sweep(context.Background(), Caller{Agent: "ada"}, 30); !errors.Is(err, ErrForbidden) || n != 0 || len(mail.removed) != 0 {
				t.Fatalf("agent sweep deleted %d removed %v err %v", n, mail.removed, err)
			}
			n, err := svc.Sweep(context.Background(), Caller{Operator: true}, 30)
			if !errors.Is(err, c.want) || n != c.deletes || len(mail.removed) != c.deletes {
				t.Fatalf("deleted %d removed %v err %v", n, mail.removed, err)
			}
			if rows := sweepRows(t, svc); !slices.Equal(rows, c.rows) {
				t.Fatalf("audit rows %v, want %v", rows, c.rows)
			}
		})
	}
}

func TestSweepRecordsWhatItDeletedBeforeItWasStopped(t *testing.T) {
	db := openOwnDB(t)
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mail := &stopMail{fakeMail: threeOld(now), deletes: 2, err: context.Canceled, stop: cancel}
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	mail.accounts = []mailbackend.Account{{ID: id, Local: "alice"}}
	svc := New(mail)
	svc.SetDB(db)
	svc.now = func() time.Time { return now }
	n, err := svc.Sweep(ctx, Caller{Operator: true}, 30)
	if !errors.Is(err, context.Canceled) || n != 2 {
		t.Fatalf("deleted %d err %v", n, err)
	}
	if want := id + " 2"; !slices.Contains(sweepRows(t, svc), want) {
		t.Fatalf("no audit row %q", want)
	}
}
