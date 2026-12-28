// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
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

func TestTheLongestRetentionPeriod(t *testing.T) {
	ctx, operator := context.Background(), Caller{Operator: true}
	svc := New(&fakeMail{})
	if err := svc.SetRetention(ctx, operator, "", MaxRetentionDays); err != nil {
		t.Fatal(err)
	}
	for _, days := range []int{-1, MaxRetentionDays + 1, math.MaxInt} {
		err := svc.SetRetention(ctx, operator, "", days)
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "from 0 to 36500") {
			t.Fatalf("%d days: %v", days, err)
		}
		if got, set, err := svc.RetentionDays(operator, ""); err != nil || !set || got != MaxRetentionDays {
			t.Fatalf("after %d: %d days, set %v, err %v", days, got, set, err)
		}
	}
}

// A config file or a database from an earlier version can hold a longer period.
func TestSweepKeepsMailWithAPeriodAboveTheLongest(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	for _, days := range []int{MaxRetentionDays + 1, math.MaxInt32, math.MaxInt - 1, math.MaxInt} {
		for _, stored := range []bool{false, true} {
			mail := &fakeMail{messages: []mailbackend.Message{
				{ID: "ancient", ReceivedAt: now.AddDate(0, 0, -MaxRetentionDays-1)},
				{ID: "old", ReceivedAt: now.AddDate(-50, 0, 0)},
				{ID: "new", ReceivedAt: now},
			}}
			svc := New(mail)
			svc.now = func() time.Time { return now }
			fallback := days
			if stored {
				svc.keep, fallback = map[string]int{retentionServer: days}, 0
			}
			n, err := svc.Sweep(context.Background(), Caller{Operator: true}, fallback)
			if err != nil || n != 1 || !slices.Equal(mail.removed, []string{"ancient"}) {
				t.Errorf("%d days, stored %v: deleted %d %v, err %v", days, stored, n, mail.removed, err)
			}
		}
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

// restoredMail answers each delete in restored-id with err, after the first one.
type restoredMail struct {
	*goneMail
	err     error
	deletes int
}

func (m *restoredMail) Delete(ctx context.Context, account, id string) error {
	if account == "restored-id" {
		if m.deletes++; m.deletes > 1 {
			return m.err
		}
	}
	return m.goneMail.Delete(ctx, account, id)
}

// The caller of a sweep names no message, so a message that is gone is a failure of the
// sweep and not an answer to the caller.
func TestSweepFailsWhenAMessageIsNotFound(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	broken := errors.New("broken")
	mail := &restoredMail{
		goneMail: &goneMail{fakeMail: threeOld(now), gone: map[string]error{"bad-id": broken}},
		err:      fmt.Errorf("%w: 7.12: recreated", mailbackend.ErrNotFound),
	}
	mail.accounts = []mailbackend.Account{{ID: "bad-id", Local: "bad"}, {ID: "restored-id", Local: "restored"}}
	svc := New(mail)
	svc.now = func() time.Time { return now }
	if n, err := svc.Sweep(context.Background(), Caller{Agent: "ada"}, 30); !errors.Is(err, ErrForbidden) || n != 0 || len(mail.removed) != 0 {
		t.Fatalf("agent sweep deleted %d removed %v err %v", n, mail.removed, err)
	}
	n, err := svc.Sweep(context.Background(), Caller{Operator: true}, 30)
	if n != 1 || !slices.Equal(mail.removed, []string{"a"}) {
		t.Fatalf("deleted %d removed %v err %v", n, mail.removed, err)
	}
	if errors.Is(err, mailbackend.ErrNotFound) || !errors.Is(err, broken) {
		t.Fatalf("sweep err %v, want the other failure and not ErrNotFound", err)
	}
	for _, want := range []string{"inbox bad-id: broken", "inbox restored-id: " + mail.err.Error()} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("sweep err %v lacks %q", err, want)
		}
	}
	if rows := sweepRows(t, svc); !slices.Equal(rows, []string{"restored-id 1"}) {
		t.Fatalf("audit rows %v", rows)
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

// boxMail has an inbox with its own messages per account id, newest first, and Delete
// removes from them. It answers with pages of at most size messages, or of the limit
// asked for when size is 0. slow, when set, runs before each page is read.
type boxMail struct {
	*fakeMail
	boxes map[string][]mailbackend.Message
	size  int
	slow  func(account string)
}

func newBoxMail(boxes map[string][]mailbackend.Message) *boxMail {
	mail := &boxMail{fakeMail: &fakeMail{accounts: []mailbackend.Account{}}, boxes: boxes}
	for id := range boxes {
		// The order of a map: the sweep must not depend on the order of the list.
		mail.accounts = append(mail.accounts, mailbackend.Account{ID: id, Local: id})
	}
	return mail
}

func (m *boxMail) List(ctx context.Context, account string, page mailbackend.Page) ([]mailbackend.Message, string, error) {
	if m.slow != nil {
		m.slow(account)
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if m.size > 0 {
		page.Limit = m.size
	}
	return mailbackend.Slice(m.boxes[account], func(msg mailbackend.Message) string { return msg.ID }, page)
}

func (m *boxMail) Delete(ctx context.Context, account, id string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m.boxes[account] = slices.DeleteFunc(slices.Clone(m.boxes[account]), func(msg mailbackend.Message) bool { return msg.ID == id })
	return m.fakeMail.Delete(ctx, account, id)
}

// sweepUntilSlow runs one sweep that ends when it reads an inbox in slow. It returns the
// inboxes it read, in order.
func sweepUntilSlow(t *testing.T, svc *Service, mail *boxMail, slow ...string) []string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var read []string
	mail.slow = func(account string) {
		read = append(read, account)
		if slices.Contains(slow, account) {
			cancel()
		}
	}
	_, err := svc.Sweep(ctx, Caller{Operator: true}, 30)
	if stopped := ctx.Err() != nil; stopped != errors.Is(err, context.Canceled) || !stopped && err != nil {
		t.Fatalf("sweep stopped %v err %v", stopped, err)
	}
	return read
}

func TestSweepGoesOnWhereItStopped(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	for _, stored := range []bool{false, true} {
		t.Run(fmt.Sprintf("database %v", stored), func(t *testing.T) {
			suffix, err := newID()
			if err != nil {
				t.Fatal(err)
			}
			a, b, c, d := "a-"+suffix, "b-"+suffix, "c-"+suffix, "d-"+suffix
			mail := newBoxMail(map[string][]mailbackend.Message{
				a: {{ID: "new-a", ReceivedAt: now}},
				b: {{ID: "new-b", ReceivedAt: now}},
				c: {{ID: "old-c", ReceivedAt: now.AddDate(0, 0, -31)}},
			})
			memory := New(mail)
			service := func() *Service { return memory }
			if stored {
				db := openOwnDB(t)
				if err := db.SaveRetentionPosition(context.Background(), ""); err != nil {
					t.Fatal(err)
				}
				// Each run is in a new process, as after a restart or on another server.
				service = func() *Service {
					svc := New(mail)
					svc.SetDB(db)
					return svc
				}
			}
			run := func(slow ...string) []string {
				t.Helper()
				svc := service()
				svc.now = func() time.Time { return now }
				return sweepUntilSlow(t, svc, mail, slow...)
			}
			check := func(got []string, want ...string) {
				t.Helper()
				if !slices.Equal(got, want) {
					t.Fatalf("read %v, want %v", got, want)
				}
			}
			check(run(a, b), a)
			// An agent may not run it, and its attempt does not move the place.
			if n, err := service().Sweep(context.Background(), Caller{Agent: "ada"}, 30); !errors.Is(err, ErrForbidden) || n != 0 {
				t.Fatalf("agent sweep deleted %d err %v", n, err)
			}
			check(run(a, b), b)
			check(run(a, b), c, a)
			if len(mail.boxes[c]) != 0 || len(mail.boxes[a]) != 1 || len(mail.boxes[b]) != 1 {
				t.Fatalf("left %v, want only the new mail", mail.boxes)
			}
			// It stopped in a after it finished c, so a has the whole next run.
			check(run(a, b), a)
			// The inbox it stopped in is deleted, and one is added.
			mail.accounts = []mailbackend.Account{{ID: d}, {ID: c}, {ID: b}}
			check(run(d), b, c, d)
			// A run that reaches the end reads every inbox.
			check(run(), d, b, c)
		})
	}
}

// Each inbox fits in one run, but not all of them do. Each must be reached all the same.
func TestSweepReachesEachInboxThatFitsInOneRun(t *testing.T) {
	const pages = 10 // that one run has time for
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	random := rand.New(rand.NewPCG(1, 2))
	sizes := [][]int{{8, 5}, {5, 8}, {10, 10, 10}}
	for range 200 {
		row := make([]int, 2+random.IntN(5))
		for i := range row {
			row[i] = 1 + random.IntN(pages)
		}
		sizes = append(sizes, row)
	}
	for _, row := range sizes {
		// The oldest message of each inbox is on its last page.
		boxes := map[string][]mailbackend.Message{}
		for i, size := range row {
			id := string(rune('a' + i))
			for n := range size - 1 {
				boxes[id] = append(boxes[id], mailbackend.Message{ID: fmt.Sprintf("new-%d", n), ReceivedAt: now})
			}
			boxes[id] = append(boxes[id], mailbackend.Message{ID: "old", ReceivedAt: now.AddDate(0, 0, -31)})
		}
		mail := newBoxMail(boxes)
		mail.size = 1
		svc := New(mail)
		svc.now = func() time.Time { return now }
		// A run finishes at least the inbox it begins with.
		for range row {
			ctx, cancel := context.WithCancel(context.Background())
			read := 0
			mail.slow = func(string) {
				if read++; read > pages {
					cancel()
				}
			}
			_, err := svc.Sweep(ctx, Caller{Operator: true}, 30)
			cancel()
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		}
		if len(mail.removed) != len(row) {
			t.Fatalf("inboxes of %v pages: %d of %d old messages deleted after %d runs", row, len(mail.removed), len(row), len(row))
		}
	}
}

func TestSweepDeletesPageByPage(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	mail := newBoxMail(map[string][]mailbackend.Message{"a": {{ID: "new", ReceivedAt: now}}})
	mail.size = 2
	for i := range 7 {
		mail.boxes["a"] = append(mail.boxes["a"], mailbackend.Message{ID: fmt.Sprintf("old-%d", i), ReceivedAt: now.AddDate(0, 0, -31-i)})
	}
	svc := New(mail)
	svc.now = func() time.Time { return now }
	// Each run has time for three pages.
	for i := 0; len(mail.boxes["a"]) > 1; i++ {
		if i == 5 {
			t.Fatalf("%d messages left after %d runs", len(mail.boxes["a"]), i)
		}
		ctx, cancel := context.WithCancel(context.Background())
		pages := 0
		mail.slow = func(string) {
			if pages++; pages > 3 {
				cancel()
			}
		}
		before := len(mail.boxes["a"])
		n, err := svc.Sweep(ctx, Caller{Operator: true}, 30)
		cancel()
		if err != nil && !errors.Is(err, context.Canceled) || n == 0 || before-len(mail.boxes["a"]) != n {
			t.Fatalf("run %d deleted %d of %d, left %d, err %v", i, n, before, len(mail.boxes["a"]), err)
		}
	}
	if mail.boxes["a"][0].ID != "new" {
		t.Fatalf("left %v, want the new message", mail.boxes["a"])
	}
}

// oldMail is a boxMail that can list only the old mail. It adds late to each list.
type oldMail struct {
	*boxMail
	asked []time.Time
	late  mailbackend.Message
}

func (m *oldMail) ListBefore(_ context.Context, account string, before time.Time, page mailbackend.Page) ([]mailbackend.Message, string, error) {
	m.asked = append(m.asked, before)
	old := []mailbackend.Message{m.late}
	for _, msg := range m.boxes[account] {
		if msg.ReceivedAt.Before(before) {
			old = append(old, msg)
		}
	}
	return mailbackend.Slice(old, func(msg mailbackend.Message) string { return msg.ID }, page)
}

func TestSweepAsksOnlyForOldMailWhenItCan(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	mail := &oldMail{
		boxMail: newBoxMail(map[string][]mailbackend.Message{"a": {{ID: "new", ReceivedAt: now}, {ID: "old", ReceivedAt: now.AddDate(0, 0, -31)}}}),
		late:    mailbackend.Message{ID: "late", ReceivedAt: now},
	}
	mail.slow = func(account string) { t.Errorf("read all mail of %s", account) }
	svc := New(mail)
	svc.now = func() time.Time { return now }
	if n, err := svc.Sweep(context.Background(), Caller{Agent: "ada"}, 30); !errors.Is(err, ErrForbidden) || n != 0 || len(mail.asked) != 0 {
		t.Fatalf("agent sweep deleted %d asked %v err %v", n, mail.asked, err)
	}
	n, err := svc.Sweep(context.Background(), Caller{Operator: true}, 30)
	if err != nil || n != 1 || !slices.Equal(mail.removed, []string{"old"}) {
		t.Fatalf("deleted %d removed %v err %v, want only the old message", n, mail.removed, err)
	}
	if want := []time.Time{now.AddDate(0, 0, -30)}; !slices.EqualFunc(mail.asked, want, time.Time.Equal) {
		t.Fatalf("asked %v, want %v", mail.asked, want)
	}
}

// brokenList reads the first page of the inbox list and fails on the next one.
type brokenList struct {
	*boxMail
	err error
}

func (m *brokenList) ListInboxes(_ context.Context, page mailbackend.Page) ([]mailbackend.Account, string, error) {
	if page.After != "" {
		return nil, "", m.err
	}
	return m.accounts, "a", nil
}

func TestSweepUsesTheInboxesItCouldRead(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	broken := errors.New("broken")
	mail := &brokenList{newBoxMail(map[string][]mailbackend.Message{"a": {{ID: "old", ReceivedAt: now.AddDate(0, 0, -31)}}}), broken}
	svc := New(mail)
	svc.now = func() time.Time { return now }
	if n, err := svc.Sweep(context.Background(), Caller{Operator: true}, 30); !errors.Is(err, broken) || n != 1 {
		t.Fatalf("deleted %d err %v", n, err)
	}
}
