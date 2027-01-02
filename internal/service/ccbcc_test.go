// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// many returns n different addresses.
func many(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s%d@many.test", prefix, i)
	}
	return out
}

func TestRecipientsAreKeptOnceAcrossTheFields(t *testing.T) {
	cases := []struct {
		name            string
		to              string
		cc, bcc         []string
		wantCc, wantBcc []string
	}{
		{"none", "bob@a.test", nil, nil, nil, nil},
		{"empty lists", "bob@a.test", []string{}, []string{}, nil, nil},
		{"to wins", "bob@a.test", []string{"BOB@A.test", "cat@a.test"}, []string{"bob@a.test"}, []string{"cat@a.test"}, nil},
		{"cc wins over bcc", "bob@a.test", []string{"Cat@a.test"}, []string{"cat@A.TEST", "dan@a.test"}, []string{"Cat@a.test"}, []string{"dan@a.test"}},
		{"repeats in one field", "bob@a.test", []string{"cat@a.test", "cat@a.test "}, []string{"dan@a.test", "DAN@a.test"}, []string{"cat@a.test"}, []string{"dan@a.test"}},
		{"two forms of one domain", "bob@bücher.example", []string{"bob@xn--bcher-kva.example"}, []string{"cat@BÜCHER.example."}, nil, []string{"cat@xn--bcher-kva.example"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := plainRecipients(mailbackend.Outbound{To: tc.to, Cc: tc.cc, Bcc: tc.bcc})
			if err != nil || !reflect.DeepEqual(got.Cc, tc.wantCc) || !reflect.DeepEqual(got.Bcc, tc.wantBcc) {
				t.Fatalf("cc %q bcc %q err %v, want %q and %q", got.Cc, got.Bcc, err, tc.wantCc, tc.wantBcc)
			}
		})
	}
}

func TestAnEmailHasAtMostFiftyRecipients(t *testing.T) {
	svc := New(&fakeMail{})
	send := func(cc, bcc []string) error {
		_, err := svc.Deliver(context.Background(), operator, mailbackend.Outbound{AccountID: "inbox-a", To: "bob@many.test", Cc: cc, Bcc: bcc}, "")
		return err
	}
	// 50 with to, and the repeats do not count.
	if err := send(append(many("c", 20), "BOB@many.test", "c0@many.test"), append(many("b", 29), "c1@many.test")); err != nil {
		t.Fatalf("50 recipients: %v", err)
	}
	before := usedCounters(t, svc)
	for name, lists := range map[string][2][]string{
		"51":              {many("c", 20), many("b", 30)},
		"51 in cc":        {many("c", 50), nil},
		"51 in bcc":       {nil, many("b", 50)},
		"too many listed": {nil, make([]string, 100_000)},
	} {
		if err := send(lists[0], lists[1]); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "at most 50") {
			t.Errorf("%s: %v, want ErrInvalid that names the limit", name, err)
		}
	}
	// A list far too long is refused without reading an entry: its first one is not an address.
	if _, err := plainRecipients(mailbackend.Outbound{To: "bob@many.test", Cc: make([]string, maxListed+1)}); err == nil || strings.Contains(err.Error(), "one plain address") {
		t.Errorf("the long list was read: %v", err)
	}
	if after := usedCounters(t, svc); !reflect.DeepEqual(after, before) {
		t.Fatalf("refused emails changed the counters from %v to %v", before, after)
	}
}

func TestAReplyWithCcOrBccNeedsSendOnTheInbox(t *testing.T) {
	ctx := context.Background()
	svc, mail := recipientService(t, func(b mailbackend.Backend) *Service { return New(b) }, "Ada <ada@sender.test>")
	if _, _, err := svc.Observe(ctx, []Notice{{Type: "delivery.dsn-perm-fail", To: []string{"gone@example.org"}}}); err != nil {
		t.Fatal(err)
	}
	for _, g := range []struct {
		agent, inbox string
		perm         Permission
	}{
		{"replies", "inbox-a", PermReply},
		{"elsewhere", "inbox-a", PermReply}, {"elsewhere", "inbox-b", PermSend}, {"elsewhere", "inbox-b", PermReply},
		{"sends", "inbox-a", PermReply}, {"sends", "inbox-a", PermSend}, {"sends", "inbox-a", PermRead},
		{"only-sends", "inbox-a", PermSend},
	} {
		if err := svc.Grant(ctx, operator, anyAgent{}, g.agent, g.inbox, g.perm); err != nil {
			t.Fatal(err)
		}
	}
	reply := func(caller Caller, message string, cc, bcc []string) error {
		_, err := svc.Reply(ctx, caller, "inbox-a", message, mailbackend.Outbound{Cc: cc, Bcc: bcc, Body: "x"}, "")
		return err
	}

	// Every address gets the same answer, so the refusal tells nothing about it. The message does
	// not matter either.
	for _, agent := range []string{"replies", "elsewhere"} {
		answers := map[string]bool{}
		for _, address := range []string{"eve@example.org", "gone@example.org", "not an address", "", "ada@sender.test"} {
			for _, lists := range [][2][]string{{{address}, nil}, {nil, {address}}, {{address}, {address}}} {
				err := reply(Caller{Agent: agent}, "m", lists[0], lists[1])
				if !errors.Is(err, ErrForbidden) {
					t.Errorf("%s cc %q bcc %q: %v, want ErrForbidden", agent, lists[0], lists[1], err)
					continue
				}
				answers[err.Error()] = true
			}
		}
		if err := reply(Caller{Agent: agent}, "m", many("c", 600), nil); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s with a long list: %v, want ErrForbidden", agent, err)
		}
		if len(answers) != 1 {
			t.Errorf("%s got different refusals: %v", agent, answers)
		}
	}
	if mail.got || mail.count() != 0 {
		t.Fatalf("message read %v, deliveries %d, want none", mail.got, mail.count())
	}
	if err := reply(Caller{Agent: "only-sends"}, "m", []string{"eve@example.org"}, nil); !errors.Is(err, ErrForbidden) {
		t.Errorf("without reply: %v, want ErrForbidden", err)
	}
	if got := usedCounters(t, svc); len(got) != 0 {
		t.Fatalf("counters %v, want none", got)
	}

	// Without cc and bcc, and with empty lists, reply is enough.
	for _, lists := range [][2][]string{{nil, nil}, {{}, {}}} {
		if err := reply(Caller{Agent: "replies"}, "m", lists[0], lists[1]); err != nil {
			t.Fatalf("reply with cc %#v bcc %#v: %v", lists[0], lists[1], err)
		}
	}
	for _, caller := range []Caller{{Agent: "sends"}, operator} {
		if err := reply(caller, "m", []string{"eve@example.org"}, []string{"dan@example.org"}); err != nil {
			t.Fatalf("%+v: %v", caller, err)
		}
		last := mail.delivered[len(mail.delivered)-1]
		if want := []string{"ada@sender.test", "eve@example.org", "dan@example.org"}; !reflect.DeepEqual(last.Recipients(), want) {
			t.Fatalf("%+v: delivered to %q, want %q", caller, last.Recipients(), want)
		}
	}
	if mail.count() != 4 {
		t.Fatalf("deliveries %d, want 4", mail.count())
	}
}

func TestOneBadRecipientRefusesTheWholeEmail(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		svc, mail := recipientService(t, open, "Ada <ada@sender.test>")
		if _, _, err := svc.Observe(ctx, []Notice{{Type: "delivery.dsn-perm-fail", To: []string{"gone@example.org"}, Details: "550 unknown"}}); err != nil {
			t.Fatal(err)
		}
		long := strings.Repeat("é", 5000)
		for _, field := range []string{"to", "cc", "bcc"} {
			for _, bad := range []struct {
				address string
				want    error
				names   string
			}{
				{"Eve <eve@example.org>", ErrInvalid, `the address in ` + field + ` is "Eve <eve@example.org>"`},
				{"", ErrInvalid, `the address in ` + field + ` is ""`},
				{"eve@example.org\r\nBcc: x@example.org", ErrInvalid, `is "eve@example.org\r\nBcc: x@example.org"`},
				{long, ErrInvalid, `"...`},
				{"GONE@example.org", ErrSuppressed, `"GONE@example.org": delivery.dsn-perm-fail: 550 unknown`},
			} {
				msg := mailbackend.Outbound{AccountID: "inbox-a", To: "ann@example.org", Cc: []string{"cat@example.org"}, Bcc: []string{"dan@example.org"}}
				switch field {
				case "to":
					msg.To = bad.address
				case "cc":
					msg.Cc = append(msg.Cc, bad.address)
				case "bcc":
					msg.Bcc = append(msg.Bcc, bad.address)
				}
				errs := map[string]error{"send": errorOf(svc.Deliver(ctx, operator, msg, "k"))}
				if msg.To != "" { // a reply without to goes to the sender
					errs["reply"] = errorOf(svc.Reply(ctx, operator, "inbox-a", "m", msg, "k"))
				}
				for op, err := range errs {
					if !errors.Is(err, bad.want) || !strings.Contains(err.Error(), bad.names) {
						t.Errorf("%s with %.40q in %s: %v, want %v that holds %s", op, bad.address, field, err, bad.want, bad.names)
					}
					if err != nil && len(err.Error()) > 1000 {
						t.Errorf("%s with a long address in %s: an error of %d bytes", op, field, len(err.Error()))
					}
				}
			}
		}
		if got := usedCounters(t, svc); len(got) != 0 || mail.count() != 0 {
			t.Fatalf("counters %v, deliveries %d, want none", got, mail.count())
		}
	})
}

func TestEveryRecipientCountsAsOneSend(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		mail := &fakeMail{}
		svc := open(mail)
		addListedDomain(t, svc, "second.example")
		now := time.Date(2026, 8, 1, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(20, 10, 10, 3)

		own := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@example.com", Cc: []string{"cat@second.example"}, Bcc: []string{"dan@example.com"}}
		mixed := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@example.com", Cc: []string{"a@two.test", "b@TWO.test", "c@one.test"}, Bcc: []string{"cat@second.example", "A@two.test"}}
		for _, tc := range []struct {
			name string
			msg  mailbackend.Outbound
			want map[string]int
		}{
			{"own domains", own, map[string]int{"inbox\ninbox-a\n2026-08-01": 3}},
			{"own and outside", mixed, map[string]int{
				"inbox\ninbox-a\n2026-08-01":                       5,
				"domain\nexample.com\n2026-08-01":                  3,
				"workspace\n" + store.WorkspaceID + "\n2026-08-01": 3,
				"rcpt\none.test\n2026-08-01T09:00":                 1,
				"rcpt\ntwo.test\n2026-08-01T09:00":                 2,
			}},
		} {
			got := grown(t, svc, func() {
				if _, err := svc.Deliver(ctx, operator, tc.msg, ""); err != nil {
					t.Fatalf("%s: %v", tc.name, err)
				}
			})
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%s counted %v, want %v", tc.name, got, tc.want)
			}
		}

		// two.test has room for one more this minute, and this email needs two. Nothing is counted.
		before := usedCounters(t, svc)
		_, err := svc.Deliver(ctx, operator, mixed, "")
		if want := "send limit reached: 3 sends a minute to two.test, and the email has 2 recipients that count as sends; try again in a minute"; !errors.Is(err, ErrQuota) || err.Error() != want {
			t.Fatalf("err %v, want %q", err, want)
		}
		if wait, ok := RetryAfter(err); !ok || wait != time.Minute {
			t.Fatalf("retry after %v %v, want a minute", wait, ok)
		}
		if after := usedCounters(t, svc); !reflect.DeepEqual(after, before) {
			t.Fatalf("a refused email changed the counters from %v to %v", before, after)
		}

		// A failed send gives back what it counted, and an unsure one does not.
		now = now.Add(time.Minute)
		mail.sendErr = errors.New("down")
		if _, err := svc.Deliver(ctx, operator, mixed, ""); !errors.Is(err, mail.sendErr) {
			t.Fatal(err)
		}
		if after := usedCounters(t, svc); !reflect.DeepEqual(after, before) {
			t.Fatalf("a failed email changed the counters from %v to %v", before, after)
		}
		mail.sendErr = mailbackend.ErrUnsure
		if got := grown(t, svc, func() { _ = errorOf(svc.Deliver(ctx, operator, mixed, "")) }); got["inbox\ninbox-a\n2026-08-01"] != 5 || got["rcpt\ntwo.test\n2026-08-01T09:01"] != 2 {
			t.Fatalf("an unsure email counted %v", got)
		}
	})
}

// The counters have no row yet, and the email alone is over the limit. Waiting does not help.
func TestAnEmailWithMoreRecipientsThanALimitSaysSo(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		msg := mailbackend.Outbound{AccountID: "inbox-a", To: "a@two.test", Cc: []string{"b@two.test"}, Bcc: []string{"c@two.test"}}
		for i, tc := range []struct {
			inbox, domain, workspace, perMinute int
			want                                string
		}{
			{2, 100, 100, 100, "the email has 3 recipients that count as sends, and the limit is 2 sends a day for this inbox; send it to fewer recipients"},
			{100, 1, 100, 100, "the email has 3 recipients that count as sends, and the limit is 1 send a day for this sender domain; send it to fewer recipients"},
			{100, 100, 2, 100, "the email has 3 recipients that count as sends, and the limit is 2 sends a day for this server; send it to fewer recipients"},
			{100, 100, 100, 2, "the email has 3 recipients that count as sends, and the limit is 2 sends a minute to two.test; send it to fewer recipients"},
			{100, 100, 100, 0, "sending is turned off on this server"},
		} {
			svc := open(&fakeMail{})
			now := time.Date(2026, 8, 2+i, 9, 0, 0, 0, time.UTC)
			svc.now = func() time.Time { return now }
			svc.SetSendLimits(tc.inbox, tc.domain, tc.workspace, tc.perMinute)
			before := usedCounters(t, svc)
			_, err := svc.Deliver(context.Background(), operator, msg, "")
			if !errors.Is(err, ErrQuota) || err.Error() != tc.want {
				t.Errorf("err %v, want %q", err, tc.want)
			}
			if wait, ok := RetryAfter(err); ok {
				t.Errorf("%s: a wait of %v that cannot help", tc.want, wait)
			}
			if after := usedCounters(t, svc); !reflect.DeepEqual(after, before) {
				t.Errorf("%s: the counters changed from %v to %v", tc.want, before, after)
			}
			// The limit itself is usable.
			svc.SetSendLimits(3, 3, 3, 3)
			if _, err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
				t.Errorf("an email that fits the limit exactly: %v", err)
			}
		}
	})
}

// Emails that name the same domains in another order share counters. They must not wait for each
// other without end, which PostgreSQL ends with an error, and none may be lost or counted twice.
func TestEmailsAtTheSameTimeShareCounters(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		svc := open(&failingHalf{})
		now := time.Date(2026, 8, 10, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(10_000, 10_000, 10_000, 10_000)
		const senders, each = 8, 15
		var wg sync.WaitGroup
		for n := range senders {
			wg.Go(func() {
				msg := mailbackend.Outbound{AccountID: fmt.Sprintf("inbox-%d", n), To: "x@a.test", Cc: []string{"x@b.test", "x@c.test"}, Bcc: []string{"x@d.test"}}
				if n%2 == 1 {
					msg.To, msg.Cc, msg.Bcc = "x@d.test", []string{"x@c.test", "x@b.test"}, []string{"x@a.test"}
				}
				for i := range each {
					msg.Subject = "ok"
					if i%3 == 0 {
						msg.Subject = "fail"
					}
					if _, err := svc.Deliver(context.Background(), operator, msg, ""); err != nil && !errors.Is(err, errHalf) {
						t.Errorf("sender %d: %v", n, err)
					}
				}
			})
		}
		wg.Wait()
		const sent = senders * each * 2 / 3
		got := usedCounters(t, svc)
		for _, domain := range []string{"a.test", "b.test", "c.test", "d.test"} {
			if used := got["rcpt\n"+domain+"\n2026-08-10T09:00"]; used != sent {
				t.Errorf("%s counted %d, want %d", domain, used, sent)
			}
		}
		if used := got["workspace\n"+store.WorkspaceID+"\n2026-08-10"]; used != 4*sent {
			t.Errorf("workspace counted %d, want %d", used, 4*sent)
		}
	})
}

var errHalf = errors.New("refused")

// failingHalf refuses the messages with the subject fail.
type failingHalf struct{ fakeMail }

func (*failingHalf) Deliver(_ context.Context, msg mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	if msg.Subject == "fail" {
		return nil, errHalf
	}
	return nil, nil
}

func (*failingHalf) SenderAddresses(_ context.Context, account string) ([]string, error) {
	return []string{account + "@example.com"}, nil
}

// The hashes a server stored before a send could have cc and bcc. They were made with the code from
// before, so a request without them must keep them.
func TestSendHashesWithoutCcAndBccAreUnchanged(t *testing.T) {
	msg := mailbackend.Outbound{
		AccountID: "inbox-a", From: "ada@example.com", To: "bob@example.org", Subject: "hi", Body: "text",
		Attachments: []mailbackend.File{{Name: "a.txt", Type: "text/plain", Data: []byte("file")}},
	}
	plain := msg
	plain.Attachments = nil
	empty := plain
	empty.Cc, empty.Bcc = []string{}, []string{}
	for name, pair := range map[string][2]string{
		"send":             {sendHash("send", "", msg), "20cc8757b605a9b213c76bdc260cc7f3d06cb5b2a1359667407c0266e867117b"},
		"reply":            {sendHash("reply", "m", msg), "d5c715633283b7c1db0d439a29e284371823b399c8d446129846b3161aeae906"},
		"no file":          {sendHash("send", "", plain), "20b1ce0997772012d1e2299e07ff58e189e7bb2d8531253c7f8b18194f728703"},
		"empty cc and bcc": {sendHash("send", "", empty), "20b1ce0997772012d1e2299e07ff58e189e7bb2d8531253c7f8b18194f728703"},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s hash %s, want the stored %s", name, pair[0], pair[1])
		}
	}
}

func TestAKeyIsBoundToCcAndBcc(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		svc, mail := recipientService(t, open, "Ada <ada@sender.test>")
		send := func(cc, bcc []string) error {
			_, err := svc.Deliver(ctx, operator, mailbackend.Outbound{AccountID: "inbox-a", To: "bob@example.org", Cc: cc, Bcc: bcc}, "k")
			return err
		}
		reply := func(cc, bcc []string) error {
			_, err := svc.Reply(ctx, operator, "inbox-a", "m", mailbackend.Outbound{Cc: cc, Bcc: bcc}, "k")
			return err
		}
		for name, op := range map[string]func(cc, bcc []string) error{"send": send, "reply": reply} {
			sent := mail.count()
			if err := op([]string{"cat@example.org"}, []string{"dan@example.org"}); err != nil {
				t.Fatal(err)
			}
			// The same recipients in another spelling are the same request.
			if err := op([]string{" cat@example.org ", "cat@example.org"}, []string{"dan@example.org", "CAT@example.org"}); err != nil {
				t.Errorf("%s repeat: %v", name, err)
			}
			for _, lists := range [][2][]string{
				{nil, nil}, {nil, {"dan@example.org"}}, {{"cat@example.org"}, nil}, {{"cat@example.org"}, {"eve@example.org"}},
				{{"dan@example.org"}, {"cat@example.org"}}, {{"cat@example.org", "dan@example.org"}, nil},
			} {
				if err := op(lists[0], lists[1]); !errors.Is(err, ErrKeyReused) {
					t.Errorf("%s with cc %q bcc %q: %v, want ErrKeyReused", name, lists[0], lists[1], err)
				}
			}
			if got := mail.count() - sent; got != 1 {
				t.Errorf("%s delivered %d times, want once", name, got)
			}
		}
	})
}

func TestWhoAmIGivesTheMostRecipients(t *testing.T) {
	svc := New(&fakeMail{})
	svc.SetFeed(events.New(&store.Memory{}))
	for _, caller := range []Caller{operator, {Agent: "ada"}} {
		if me, err := svc.WhoAmI(context.Background(), caller); err != nil || me.MaxRecipients != 50 {
			t.Fatalf("%+v: %+v err %v, want 50", caller, me, err)
		}
	}
}

// refusingMail takes every message and refuses the recipients in refused. With sendErr set it
// takes none.
type refusingMail struct {
	*gateMail
	refused []mailbackend.Refusal
}

func (m *refusingMail) Deliver(ctx context.Context, msg mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	if _, err := m.gateMail.Deliver(ctx, msg); err != nil {
		return nil, err
	}
	if m.sendErr != nil {
		return nil, m.sendErr
	}
	return m.refused, nil
}

func TestTheSenderGetsTheRefusedRecipientsAgainWithTheSameKey(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		refused := []mailbackend.Refusal{
			{Address: "cat@two.test", Reason: `550 5.1.1 <no "such" user> & more`},
			{Address: "dan@two.test", Reason: "550 5.7.1 Blåt nej"},
		}
		mail := &refusingMail{gateMail: newGateMail(), refused: refused}
		svc := open(mail)
		msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@one.test", Cc: []string{"cat@two.test"}, Bcc: []string{"dan@two.test"}, Body: "x"}
		for name, op := range map[string]func(key string) ([]mailbackend.Refusal, error){
			"send": func(key string) ([]mailbackend.Refusal, error) { return svc.Deliver(ctx, operator, msg, key) },
			"reply": func(key string) ([]mailbackend.Refusal, error) {
				return svc.Reply(ctx, operator, "inbox-a", "m", msg, key)
			},
		} {
			sent := mail.count()
			// The refused ones stay counted: 3 for the inbox, 2 for their domain.
			got := grown(t, svc, func() {
				if list, err := op("k"); err != nil || !reflect.DeepEqual(list, refused) {
					t.Errorf("%s: refused %+v err %v", name, list, err)
				}
			})
			total := 0
			for _, n := range got {
				total += n
			}
			if total != 3+3+3+1+2 {
				t.Errorf("%s counted %v", name, got)
			}
			if again := grown(t, svc, func() {
				if list, err := op("k"); err != nil || !reflect.DeepEqual(list, refused) {
					t.Errorf("%s repeat: refused %+v err %v, want the first answer", name, list, err)
				}
			}); len(again) != 0 || mail.count() != sent+1 {
				t.Errorf("%s repeat counted %v and delivered %d times", name, again, mail.count()-sent)
			}
			if list, err := op(""); err != nil || !reflect.DeepEqual(list, refused) {
				t.Errorf("%s without a key: refused %+v err %v", name, list, err)
			}
		}
	})
}

// A key that a server finished before a send could be refused in part has an empty payload.
func TestAFinishedKeyWithoutRefusedRecipientsIsASuccess(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		mail := newGateMail()
		svc := open(mail)
		var logged strings.Builder
		svc.notices = slog.New(slog.NewTextHandler(&logged, nil))
		msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@one.test", Cc: []string{"cat@two.test"}}
		if list, err := svc.Deliver(ctx, operator, msg, ""); err != nil || list != nil {
			t.Fatalf("refused %+v err %v", list, err)
		}
		hash := sendHash("send", "", mail.delivered[0])
		for idem, payload := range map[string]string{"old": "", "broken": `[{"address":"cat@two.test"`} {
			key, err := idempotencyKey(operator, "inbox-a", idem)
			if err != nil {
				t.Fatal(err)
			}
			hold, _, done, err := svc.reserve(ctx, kindSend, key, hash)
			if err != nil || done {
				t.Fatalf("reserve done %v err %v", done, err)
			}
			if err := svc.complete(ctx, hold, payload); err != nil {
				t.Fatal(err)
			}
			logged.Reset()
			if list, err := svc.Deliver(ctx, operator, msg, idem); err != nil || list != nil || mail.count() != 1 {
				t.Errorf("%s: refused %+v err %v, delivered %d times", idem, list, err, mail.count())
			}
			if warned := logged.Len() > 0; warned != (payload != "") || strings.Contains(logged.String(), "two.test") {
				t.Errorf("%s: logged %q", idem, logged.String())
			}
		}
	})
}

// The inbox is full for today, which a wait helps, but the email can never pass the limit of its
// recipient domain. The caller must hear of the second, or it waits for nothing.
func TestTooManyRecipientsForALimitIsSaidBeforeAFullOne(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		svc := open(newGateMail())
		svc.SetSendLimits(3, 100, 100, 2)
		for _, to := range []string{"a@one.test", "a@two.test"} {
			if _, err := svc.Deliver(ctx, operator, mailbackend.Outbound{AccountID: "inbox-a", To: to}, ""); err != nil {
				t.Fatal(err)
			}
		}
		_, err := svc.Deliver(ctx, operator, mailbackend.Outbound{AccountID: "inbox-a", To: "a@three.test", Bcc: []string{"b@three.test", "c@three.test"}}, "")
		if !errors.Is(err, ErrQuota) || !strings.Contains(err.Error(), "3 recipients") || !strings.Contains(err.Error(), "fewer recipients") {
			t.Fatalf("err %v", err)
		}
		if wait, ok := RetryAfter(err); ok {
			t.Errorf("RetryAfter %v for an email that can never pass", wait)
		}
	})
}

// A reply grant alone does not let an agent read the message, so the answer must not say where
// the reply went when the agent left to out.
func TestAReplyDoesNotNameTheSenderToOneWhoMayNotRead(t *testing.T) {
	const ada = "ada.secret@sender.test"
	replies, reads := Caller{Agent: "replies"}, Caller{Agent: "reads"}
	bounced := "550 5.1.1 <" + ada + "> unknown"
	grant := func(t *testing.T, svc *Service, agent string, perms ...Permission) {
		t.Helper()
		for _, perm := range perms {
			if err := svc.Grant(context.Background(), operator, anyAgent{}, agent, "inbox-a", perm); err != nil {
				t.Fatal(err)
			}
		}
	}
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		mail := &refusingMail{gateMail: newGateMail()}
		svc := open(mail)
		svc.SetFeed(events.New(&store.Memory{}))
		storeAgents(t, svc, "replies", "reads")
		grant(t, svc, "replies", PermReply, PermSend)
		grant(t, svc, "reads", PermReply, PermSend, PermRead)
		from := func(header string) { mail.messages = []mailbackend.Message{{ID: "m", Subject: "hello", From: header}} }
		reply := func(caller Caller, to, key string) ([]mailbackend.Refusal, error) {
			return svc.Reply(ctx, caller, "inbox-a", "m", mailbackend.Outbound{To: to, Cc: []string{"cat@two.test"}, Subject: "hi", Body: "x"}, key)
		}
		// Without read, a reply that leaves out to goes to the sender alone.
		alone := func(key string) ([]mailbackend.Refusal, error) {
			return svc.Reply(ctx, replies, "inbox-a", "m", mailbackend.Outbound{Body: "x"}, key)
		}

		// A recipient that is refused while the others get the email. The list is stored whole, so
		// each repeat follows what the caller may do then.
		from("Ada <" + ada + ">")
		full := []mailbackend.Refusal{{Address: ada, Reason: bounced}, {Address: "cat@two.test", Reason: "550 no cat"}}
		hidden := []mailbackend.Refusal{{Address: "the original sender", Reason: "the mail server refused this recipient"}, full[1]}
		mail.refused = full
		expect := func(when string, caller Caller, to, key string, want []mailbackend.Refusal) {
			t.Helper()
			if got, err := reply(caller, to, key); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s: refused %+v err %v, want %+v", when, got, err, want)
			}
		}
		expect("without read, to given", replies, "ADA.secret@sender.test", "k", full)
		expect("with read", reads, "", "k", full)
		expect("operator", operator, "", "k", full)
		grant(t, svc, "replies", PermRead)
		expect("repeat with read", replies, "", "k", full)
		if err := svc.Revoke(operator, "replies", "inbox-a", PermRead); err != nil {
			t.Fatal(err)
		}
		if _, err := reply(replies, "", "k"); !errors.Is(err, ErrForbidden) {
			t.Errorf("repeat after read was taken away: %v, want %v", err, ErrForbidden)
		}
		for _, when := range []string{"without read, no cc", "repeat without read, no cc"} {
			if got, err := alone("one"); err != nil || !reflect.DeepEqual(got, hidden) {
				t.Errorf("%s: refused %+v err %v, want %+v", when, got, err, hidden)
			}
		}
		if mail.count() != 4 {
			t.Errorf("delivered %d times, want once for each caller and key", mail.count())
		}

		// Errors name the sender the same way, and only to those who may know it.
		check := func(name string, want error, hiddenText, secret string) {
			t.Helper()
			_, err := alone("")
			if !errors.Is(err, want) || !strings.Contains(shownText(err), hiddenText) || strings.Contains(shownText(err), secret) {
				t.Errorf("%s without read: %q, want %v that holds %q", name, shownText(err), want, hiddenText)
			}
			for who, caller := range map[string]Caller{"with read": reads, "operator": operator} {
				if _, err := reply(caller, "", ""); !errors.Is(err, want) || !strings.Contains(shownText(err), secret) {
					t.Errorf("%s %s: %q, want %v that holds %q", name, who, shownText(err), want, secret)
				}
			}
			if _, err := reply(replies, mail.messages[0].From, ""); err == nil || !strings.Contains(shownText(err), "secret") {
				t.Errorf("%s with the address in to: %q", name, shownText(err))
			}
		}
		for name, refusal := range map[string]*mailbackend.RefusedError{
			"one":      {Type: "notQueued", Description: bounced},
			"several":  {Type: "notQueued", Recipients: 2, Refused: full},
			"not said": {Type: "550", Description: bounced, Recipients: 2},
		} {
			mail.sendErr = fmt.Errorf("the step: %w", refusal)
			check(name, mail.sendErr, refusal.Type+": the", ada)
			_, err := alone("")
			if err == nil || err.Error() != mail.sendErr.Error() {
				t.Errorf("%s: the text for the log is %q, want %q", name, err, mail.sendErr)
			}
			if name == "several" && shownText(err) != "notQueued: the original sender: the mail server refused this recipient; cat@two.test: 550 no cat" {
				t.Errorf("several: %q", shownText(err))
			}
		}
		mail.sendErr = nil

		if _, _, err := svc.Observe(ctx, []Notice{{Type: "delivery.dsn-perm-fail", To: []string{ada, "gone@two.test"}, Details: bounced}}); err != nil {
			t.Fatal(err)
		}
		check("suppressed", ErrSuppressed, ErrSuppressed.Error()+": the original sender", ada)
		// An address the caller wrote itself is named.
		from("Ada <bob@sender.test>")
		for _, one := range []struct {
			address string
			want    error
		}{{"gone@two.test", ErrSuppressed}, {"Eve <eve@two.test>", ErrInvalid}} {
			_, err := svc.Reply(ctx, replies, "inbox-a", "m", mailbackend.Outbound{To: "bob@sender.test", Cc: []string{one.address}, Subject: "hi"}, "")
			if !errors.Is(err, one.want) || !strings.Contains(err.Error(), one.address) {
				t.Errorf("cc %s: %v, want %v that names it", one.address, err, one.want)
			}
		}
		from(`"ada.secret hidden"@sender.test`)
		_, err := alone("")
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "the address in to is the original sender") || strings.Contains(err.Error(), "secret") {
			t.Errorf("not plain without read: %v", err)
		}
		if _, err := reply(reads, "", ""); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "secret") {
			t.Errorf("not plain with read: %v", err)
		}

		// The limit for one recipient domain would name the domain of the sender. Without read it
		// is left out, also when the limit of another recipient was hit.
		from("Ada <ada@secret.test>")
		now := time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(1000, 1000, 1000, 1)
		if _, err := reply(operator, "", ""); err != nil {
			t.Fatal(err)
		}
		const unnamed = "send limit reached: 1 send a minute to the domain of a recipient; try again in a minute"
		check("limit", ErrQuota, unnamed, "secret.test")
		_, err = alone("")
		if wait, ok := RetryAfter(err); !ok || wait != time.Minute {
			t.Errorf("limit without read: retry after %v %v, want a minute", wait, ok)
		}
	})
}

// Every recipient sees the address in to. An agent that may not read the inbox must write it
// itself before it can add another recipient, such as a mailbox it can read.
func TestAReplyToOthersNeedsReadToLeaveOutTo(t *testing.T) {
	const ada = "ada.secret@sender.test"
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		mail := newGateMail()
		svc := open(mail)
		storeAgents(t, svc, "replies")
		for _, perm := range []Permission{PermReply, PermSend} {
			if err := svc.Grant(ctx, operator, anyAgent{}, "replies", "inbox-a", perm); err != nil {
				t.Fatal(err)
			}
		}
		mail.messages = []mailbackend.Message{{ID: "m", Subject: "hello", From: ada}}
		caller := Caller{Agent: "replies"}
		// One of these holds the sender, so the answer must not depend on the addresses or on the
		// message.
		many := make([]string, MaxRecipients)
		for i := range many {
			many[i] = fmt.Sprintf("a%d@two.test", i)
		}
		var texts []string
		for _, one := range []struct {
			id  string
			msg mailbackend.Outbound
		}{
			{"m", mailbackend.Outbound{Cc: []string{"own@two.test"}}},
			{"m", mailbackend.Outbound{Bcc: []string{"own@two.test"}}},
			{"m", mailbackend.Outbound{To: " \t", Cc: []string{"own@two.test"}}},
			{"m", mailbackend.Outbound{Cc: many, Bcc: []string{ada}}},
			{"m", mailbackend.Outbound{Cc: many, Bcc: []string{"eve@sender.test"}}},
			{"m", mailbackend.Outbound{Cc: []string{"not plain"}}},
			{"other", mailbackend.Outbound{Cc: []string{"own@two.test"}}},
		} {
			refused, err := svc.Reply(ctx, caller, "inbox-a", one.id, one.msg, "")
			if !errors.Is(err, ErrForbidden) || refused != nil {
				t.Errorf("%+v: refused %v err %v, want %v", one.msg, refused, err, ErrForbidden)
			}
			texts = append(texts, fmt.Sprint(err))
		}
		for _, text := range texts {
			if text != texts[0] || !strings.Contains(text, "needs read on this inbox") {
				t.Errorf("answers differ: %q", texts)
				break
			}
		}
		if mail.count() != 0 {
			t.Fatalf("delivered %d times", mail.count())
		}
		if _, err := svc.Reply(ctx, caller, "inbox-a", "m", mailbackend.Outbound{To: ada, Cc: []string{"own@two.test"}, Subject: "hi"}, ""); err != nil {
			t.Errorf("with to and subject: %v", err)
		}
		if _, err := svc.Reply(ctx, caller, "inbox-a", "m", mailbackend.Outbound{}, ""); err != nil {
			t.Errorf("to the sender alone: %v", err)
		}
	})
}

// A reply to anyone other than the original sender must not carry the original subject,
// Message-ID, or References when the caller has no read grant on the inbox.
func TestAReplyToAnotherRecipientWithoutReadNeedsASubject(t *testing.T) {
	const ada = "ada@sender.test"
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		mail := newGateMail()
		svc := open(mail)
		storeAgents(t, svc, "replies", "reads")
		for _, perm := range []Permission{PermReply, PermSend} {
			if err := svc.Grant(ctx, operator, anyAgent{}, "replies", "inbox-a", perm); err != nil {
				t.Fatal(err)
			}
		}
		// A read grant on another inbox must not satisfy inbox-a.
		if err := svc.Grant(ctx, operator, anyAgent{}, "replies", "inbox-b", PermRead); err != nil {
			t.Fatal(err)
		}
		for _, perm := range []Permission{PermReply, PermSend, PermRead} {
			if err := svc.Grant(ctx, operator, anyAgent{}, "reads", "inbox-a", perm); err != nil {
				t.Fatal(err)
			}
		}
		mail.messages = []mailbackend.Message{{
			ID:         "m",
			Subject:    "Private topic",
			From:       ada,
			MessageID:  []string{"<m@sender.test>"},
			References: []string{"<root@sender.test>"},
		}}
		replies, reads := Caller{Agent: "replies"}, Caller{Agent: "reads"}

		for _, tc := range []struct {
			name string
			msg  mailbackend.Outbound
		}{
			{"different to", mailbackend.Outbound{To: "own@two.test", Body: "x"}},
			{"different to whitespace subject", mailbackend.Outbound{To: "own@two.test", Subject: " \t", Body: "x"}},
			{"cc with to", mailbackend.Outbound{To: ada, Cc: []string{"own@two.test"}, Body: "x"}},
			{"bcc with to", mailbackend.Outbound{To: ada, Bcc: []string{"own@two.test"}, Body: "x"}},
			{"cc whitespace subject", mailbackend.Outbound{To: ada, Cc: []string{"own@two.test"}, Subject: "   ", Body: "x"}},
		} {
			refused, err := svc.Reply(ctx, replies, "inbox-a", "m", tc.msg, "")
			if !errors.Is(err, ErrForbidden) || refused != nil || !strings.Contains(err.Error(), "needs read on this inbox") {
				t.Errorf("%s without read: refused %v err %v", tc.name, refused, err)
			}
		}
		if mail.count() != 0 {
			t.Fatalf("refused replies delivered %d times", mail.count())
		}

		// With an explicit subject, the reply goes out without In-Reply-To or References.
		for _, tc := range []struct {
			name string
			msg  mailbackend.Outbound
		}{
			{"different to with subject", mailbackend.Outbound{To: "own@two.test", Subject: "Update", Body: "x"}},
			{"cc with subject", mailbackend.Outbound{To: ada, Cc: []string{"own@two.test"}, Subject: "Update", Body: "x"}},
			{"bcc with subject", mailbackend.Outbound{To: ada, Bcc: []string{"own@two.test"}, Subject: "Update", Body: "x"}},
		} {
			if _, err := svc.Reply(ctx, replies, "inbox-a", "m", tc.msg, ""); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			got := mail.delivered[len(mail.delivered)-1]
			if got.Subject != "Update" || len(got.InReplyTo) != 0 || len(got.References) != 0 {
				t.Errorf("%s: got subject %q inReplyTo %v refs %v", tc.name, got.Subject, got.InReplyTo, got.References)
			}
		}

		// A reply to the original sender alone still fills subject and threading headers without read.
		for _, to := range []string{"", ada} {
			if _, err := svc.Reply(ctx, replies, "inbox-a", "m", mailbackend.Outbound{To: to, Body: "x"}, ""); err != nil {
				t.Fatalf("to sender (%q) without read: %v", to, err)
			}
			got := mail.delivered[len(mail.delivered)-1]
			if got.Subject != "Re: Private topic" || len(got.InReplyTo) != 1 || len(got.References) != 2 {
				t.Errorf("to sender (%q): got subject %q inReplyTo %v refs %v", to, got.Subject, got.InReplyTo, got.References)
			}
		}

		// With read (or operator), omitting subject works for other recipients and keeps threading headers.
		for _, caller := range []Caller{reads, operator} {
			for _, msg := range []mailbackend.Outbound{
				{To: "own@two.test", Body: "x"},
				{To: ada, Cc: []string{"own@two.test"}, Body: "x"},
			} {
				if _, err := svc.Reply(ctx, caller, "inbox-a", "m", msg, ""); err != nil {
					t.Fatalf("%+v %+v: %v", caller, msg, err)
				}
				got := mail.delivered[len(mail.delivered)-1]
				if got.Subject != "Re: Private topic" || len(got.InReplyTo) != 1 || len(got.References) != 2 {
					t.Errorf("%+v %+v: got subject %q inReplyTo %v refs %v", caller, msg, got.Subject, got.InReplyTo, got.References)
				}
			}
		}
	})
}

// shownText is what a transport shows the caller of err.
func shownText(err error) string {
	var refusal *mailbackend.RefusedError
	if errors.As(err, &refusal) {
		return refusal.Reason()
	}
	return fmt.Sprint(err)
}
