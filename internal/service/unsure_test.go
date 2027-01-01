// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// unsureMail is a gateMail whose first Deliver takes the message and then ends without an answer.
type unsureMail struct {
	*gateMail
	unsure int
}

func (m *unsureMail) Deliver(ctx context.Context, msg mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	if _, err := m.gateMail.Deliver(ctx, msg); err != nil {
		return nil, err
	}
	if m.unsure > 0 {
		m.unsure--
		return nil, fmt.Errorf("%w: connection reset", mailbackend.ErrUnsure)
	}
	return nil, nil
}

func TestSendWithoutAClearAnswerKeepsItsKey(t *testing.T) {
	calls := map[string]func(svc *Service, caller Caller, text, key string) error{
		"send": func(svc *Service, caller Caller, text, key string) error {
			msg := outbound("hi")
			msg.Body = text
			_, err := svc.Deliver(context.Background(), caller, msg, key)
			return err
		},
		"reply": func(svc *Service, caller Caller, text, key string) error {
			_, err := svc.Reply(context.Background(), caller, "inbox-a", "m", mailbackend.Outbound{Body: text}, key)
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
				mail := &unsureMail{gateMail: newGateMail(), unsure: 1}
				svc := open(mail)
				now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
				svc.now = func() time.Time { return now }
				if err := call(svc, operator, "body", "k"); !errors.Is(err, mailbackend.ErrUnsure) {
					t.Fatalf("first request err = %v, want ErrUnsure", err)
				}
				used := usedCounters(t, svc)
				repeat := func(when string) {
					t.Helper()
					if err := call(svc, operator, "body", "k"); !errors.Is(err, ErrMaybeSent) || errors.Is(err, ErrInProgress) {
						t.Fatalf("repeat %s err = %v, want ErrMaybeSent", when, err)
					}
					if err := call(svc, operator, "other", "k"); !errors.Is(err, ErrKeyReused) {
						t.Fatalf("different request %s err = %v, want ErrKeyReused", when, err)
					}
				}
				repeat("at once")
				now = now.Add(idempotencyTakeover + time.Minute)
				repeat("after the takeover time")
				if svc.db != nil {
					// A server that restarted reads the same key.
					restarted := open(mail)
					restarted.now = svc.now
					svc = restarted
					repeat("after a restart")
				}
				if got := usedCounters(t, svc); len(got) != len(used) {
					t.Fatalf("counters %v, want %v", got, used)
				}
				if got := mail.count(); got != 1 {
					t.Fatalf("deliveries = %d, want 1", got)
				}
				// Another caller has its own keys, and one with no grant learns nothing about this one.
				if err := call(svc, Caller{Agent: "eve"}, "body", "k"); !errors.Is(err, ErrForbidden) {
					t.Fatalf("caller without a grant err = %v, want ErrForbidden", err)
				}
				// The caller decided to send again.
				if err := call(svc, operator, "body", "k2"); err != nil {
					t.Fatalf("new key err = %v", err)
				}
				if got := mail.count(); got != 2 {
					t.Fatalf("deliveries = %d, want 2", got)
				}
			})
		})
	}
}

// A repeat of a send that takes long is told that the first one still runs, and after the takeover
// time that its message may have gone out. It is never sent, and the first request ends as usual.
func TestSlowSendIsNotRepeated(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		mail := &slowMail{gateMail: newGateMail()}
		svc := open(mail)
		start := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
		now := start
		svc.now = func() time.Time { return now }
		send := func() error { return errorOf(svc.Deliver(context.Background(), operator, outbound("hi"), "k")) }
		mail.hook = func() error {
			mail.hook = nil // a repeat that reached the mail server would be sent at once
			now = start.Add(idempotencyTakeover - time.Second)
			if err := send(); !errors.Is(err, ErrInProgress) {
				t.Errorf("repeat before the takeover time err = %v, want ErrInProgress", err)
			}
			now = start.Add(idempotencyTakeover + time.Second)
			if err := send(); !errors.Is(err, ErrMaybeSent) {
				t.Errorf("repeat after the takeover time err = %v, want ErrMaybeSent", err)
			}
			return nil
		}
		if err := send(); err != nil {
			t.Fatalf("first send err = %v", err)
		}
		if err := send(); err != nil {
			t.Fatalf("repeat after the end err = %v", err)
		}
		if got := mail.count(); got != 1 {
			t.Fatalf("deliveries = %d, want 1", got)
		}
	})
}

// A request that lost its key before the message was handed to the mail server sends nothing.
func TestSendWithoutItsKeyIsNotSubmitted(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		mail := newGateMail()
		svc := open(mail)
		now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		msg := outbound("hi")
		msg.From = "inbox-a@example.com"
		hold, _, _, err := svc.reserve(ctx, kindSend, storedKey(t, operator, "inbox-a", "k"), sendHash("send", "", msg))
		if err != nil {
			t.Fatal(err)
		}
		now = now.Add(idempotencyTakeover + time.Second)
		if _, err := svc.Deliver(ctx, operator, outbound("hi"), "k"); err != nil {
			t.Fatalf("request that took the key over err = %v", err)
		}
		used := usedCounters(t, svc)
		if _, err := svc.submit(ctx, hold, msg); !errors.Is(err, ErrInProgress) {
			t.Fatalf("request without its key err = %v, want ErrInProgress", err)
		}
		if got := usedCounters(t, svc); mail.count() != 1 || !reflect.DeepEqual(got, used) {
			t.Fatalf("deliveries %d, counters %v, want 1 and %v", mail.count(), got, used)
		}
	})
}

// slowMail is a gateMail that takes the message and then answers with hook.
type slowMail struct {
	*gateMail
	hook func() error
}

func (m *slowMail) Deliver(ctx context.Context, msg mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	if _, err := m.gateMail.Deliver(ctx, msg); err != nil || m.hook == nil {
		return nil, err
	}
	return nil, m.hook()
}

// hookList is a log that runs hook when the suppression list is read, before a message is submitted.
type hookList struct {
	store.Log
	hook func()
}

func (l *hookList) Suppressed(ctx context.Context, address string) (string, bool, error) {
	if l.hook != nil {
		l.hook()
	}
	return l.Log.Suppressed(ctx, address)
}

// With a database that fails during a send, a message is still submitted at most once per key.
func TestSendWhenItsKeyCannotBeSaved(t *testing.T) {
	refused := errors.New("mailbox unavailable")
	// Each pair makes a part of the table unusable and then usable again.
	table := [2]string{`ALTER TABLE idempotency RENAME TO idempotency_away`, `ALTER TABLE idempotency_away RENAME TO idempotency`}
	column := [2]string{`ALTER TABLE idempotency RENAME COLUMN payload TO payload_away`, `ALTER TABLE idempotency RENAME COLUMN payload_away TO payload`}
	for name, tc := range map[string]struct {
		breaks    [2]string
		before    bool  // the database fails before the message is submitted, not after
		answer    error // of the mail server
		key       string
		first     error // nil: success
		atOnce    error
		later     error
		delivered int
	}{
		"result of a sent message":           {breaks: table, key: "k", atOnce: ErrInProgress, later: ErrMaybeSent, delivered: 1},
		"result of a send without an answer": {breaks: table, key: "k", answer: mailbackend.ErrUnsure, first: mailbackend.ErrUnsure, atOnce: ErrInProgress, later: ErrMaybeSent, delivered: 1},
		"release after a refusal":            {breaks: table, key: "k", answer: refused, first: refused, atOnce: ErrInProgress, later: ErrMaybeSent, delivered: 1},
		"key before the message goes out":    {breaks: column, before: true, key: "k", first: errAny, delivered: 1},
		"no key":                             {breaks: table, before: true, delivered: 3},
	} {
		t.Run(name, func(t *testing.T) {
			idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
				mail := &slowMail{gateMail: newGateMail()}
				svc := open(mail)
				if svc.db == nil {
					t.Skip("keys held in memory are always saved")
				}
				list := &hookList{Log: &store.Memory{}}
				svc.SetFeed(events.New(list))
				now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
				svc.now = func() time.Time { return now }
				pool, err := pgxpool.New(context.Background(), os.Getenv("INBAI_TEST_DATABASE"))
				if err != nil {
					t.Fatal(err)
				}
				defer pool.Close()
				broken := false
				alter := func(on bool) {
					if broken == on {
						return
					}
					statement := tc.breaks[1]
					if on {
						statement = tc.breaks[0]
					}
					if _, err := pool.Exec(context.Background(), statement); err != nil {
						t.Error(err)
					}
					broken = on
				}
				defer alter(false)
				if tc.before {
					list.hook = func() { alter(true) }
				} else {
					mail.hook = func() error { alter(true); return tc.answer }
				}
				send := func() error { return errorOf(svc.Deliver(context.Background(), operator, outbound("hi"), tc.key)) }
				first := send()
				if tc.first == nil && first != nil || tc.first == errAny && first == nil ||
					tc.first != nil && tc.first != errAny && !errors.Is(first, tc.first) {
					t.Fatalf("first request err = %v, want %v", first, tc.first)
				}
				alter(false)
				list.hook, mail.hook = nil, nil
				if tc.first != nil && !errors.Is(tc.first, mailbackend.ErrUnsure) {
					if got := usedCounters(t, svc); len(got) != 0 {
						t.Fatalf("counters after a message that was not sent = %v, want none", got)
					}
				}
				if err := send(); !errors.Is(err, tc.atOnce) {
					t.Fatalf("repeat at once err = %v, want %v", err, tc.atOnce)
				}
				now = now.Add(idempotencyTakeover + time.Second)
				if err := send(); !errors.Is(err, tc.later) {
					t.Fatalf("repeat after the takeover time err = %v, want %v", err, tc.later)
				}
				if got := mail.count(); got != tc.delivered {
					t.Fatalf("deliveries = %d, want %d", got, tc.delivered)
				}
			})
		})
	}
}

// errAny stands for an error whose text is up to the database.
var errAny = errors.New("any error")
