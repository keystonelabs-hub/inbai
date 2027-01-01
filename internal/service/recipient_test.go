// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

func TestPlainAddress(t *testing.T) {
	for in, want := range map[string]string{
		"bob@example.com":           "bob@example.com",
		"Bob@Example.COM":           "Bob@Example.COM",
		"bob+news@example.com":      "bob+news@example.com",
		"o'brien_1%x@example.com":   "o'brien_1%x@example.com",
		"  bob@example.com\n":       "bob@example.com",
		"bob@example.com.":          "bob@example.com",
		"bob@localhost":             "bob@localhost",
		"bob@my_host.example.com":   "bob@my_host.example.com",
		"bob@[192.0.2.1]":           "bob@[192.0.2.1]",
		"bob@[IPv6:2001:db8::1]":    "bob@[IPv6:2001:db8::1]",
		"bob@[ipv6:2001:DB8:0::1]":  "bob@[IPv6:2001:db8::1]",
		"jörg@example.com":          "jörg@example.com",
		"bob@bücher.example":        "bob@xn--bcher-kva.example",
		"bob@BÜCHER.example":        "bob@xn--bcher-kva.example",
		"bob@XN--BCHER-KVA.example": "bob@xn--bcher-kva.example",
	} {
		if got, err := plainAddress(in); err != nil || got != want {
			t.Errorf("%q = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", " ", "bob", "@", "@example.com", "bob@", "bob@.", "bob@.example.com", "bob@example..com",
		"bob smith@example.com", "bob@example .com", "bob\t@example.com", "bob\u00a0b@example.com",
		"bob\x00@example.com", "bob\x7f@example.com", "bob\n@example.com", "bob\xff@example.com",
		"<bob@example.com>", "Bob <bob@example.com>", "bob@example.com>",
		"bob@example.com@example.org", "bob@example.com,ann@example.com", "bob@example.com,", "bob@example.com;",
		`"bob"@example.com`, `b\ob@example.com`, "bob(work)@example.com", "bob@example.com(work)",
		"mailto:bob@example.com", "bob@example.com:25", "bob@[192.0.2.1", "bob@[]", "bob@xn--zz--invalid-.example",
		"bob\u200b@example.com", "b\u00adob@example.com", "bob\ufe0f@example.com", "b\u034fob@example.com", "\ufeffbob@example.com",
		"bob@192.0.2.1", "bob@192.0.2.1.", "bob@example.1st", "bob@[example.com]", "bob@[192.0.2]", "bob@[192.0.2.01]", "bob@[2001:db8::1]",
		"bob@[IPv6:]", "bob@[IPv6:192.0.2.1]", "bob@[IPv6:::ffff:192.0.2.1]", "bob@[IPv6:fe80::1%eth0]", "bob@[192.0.2.1]x",
	} {
		if got, err := plainAddress(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q = %q, %v, want ErrInvalid", in, got, err)
		}
	}
}

// recipientService is a service with an event feed and one message from Ada in inbox-a.
func recipientService(t *testing.T, open func(mailbackend.Backend) *Service, from string) (*Service, *gateMail) {
	t.Helper()
	mail := newGateMail()
	mail.messages = []mailbackend.Message{{ID: "m", Subject: "hello", From: from}}
	svc := open(mail)
	svc.SetFeed(events.New(&store.Memory{}))
	return svc, mail
}

func TestSendNeedsOnePlainRecipient(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		svc, mail := recipientService(t, open, "Ada <ada@sender.test>")
		for _, to := range []string{"", "bob b@example.org", "Bob <bob@example.org>", "bob@example.org, ann@example.org"} {
			msg := outbound("hi")
			msg.To = to
			if _, err := svc.Deliver(context.Background(), operator, msg, "k"); !errors.Is(err, ErrInvalid) {
				t.Errorf("send to %q: %v, want ErrInvalid", to, err)
			}
			if to == "" {
				continue // a reply without to goes to the sender
			}
			if _, err := svc.Reply(context.Background(), operator, "inbox-a", "m", mailbackend.Outbound{To: to, Body: "x"}, "k"); !errors.Is(err, ErrInvalid) {
				t.Errorf("reply to %q: %v, want ErrInvalid", to, err)
			}
		}
		if got := usedCounters(t, svc); len(got) != 0 || mail.count() != 0 {
			t.Fatalf("counters %v, deliveries %d, want none", got, mail.count())
		}
		// Nothing was kept under the key either.
		if _, err := svc.Deliver(context.Background(), operator, outbound("hi"), "k"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestEverySpellingOfARecipientIsOneRecipient(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		svc, mail := recipientService(t, open, "Ada <ada@sender.test>")
		now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(100, 100, 100, 1)
		send := func(to, key string) error {
			msg := outbound("hi")
			msg.To = to
			_, err := svc.Deliver(context.Background(), operator, msg, key)
			return err
		}
		if _, _, err := svc.Observe(context.Background(), []Notice{{Type: "delivery.dsn-perm-fail", To: []string{"Gone@Bücher.example"}}}); err != nil {
			t.Fatal(err)
		}
		for _, to := range []string{"gone@bücher.example", "GONE@xn--bcher-kva.example", "gone@BÜCHER.example.", " gone@bücher.example "} {
			if err := send(to, ""); !errors.Is(err, ErrSuppressed) {
				t.Errorf("send to %q: %v, want ErrSuppressed", to, err)
			}
			if _, err := svc.Reply(context.Background(), operator, "inbox-a", "m", mailbackend.Outbound{To: to, Body: "x"}, ""); !errors.Is(err, ErrSuppressed) {
				t.Errorf("reply to %q: %v, want ErrSuppressed", to, err)
			}
		}
		// One send a minute to the domain, however it is written.
		if err := send("bob@bücher.example", "k"); err != nil {
			t.Fatal(err)
		}
		if got := mail.delivered[0].To; got != "bob@xn--bcher-kva.example" {
			t.Fatalf("the mail server got %q", got)
		}
		for _, to := range []string{"ann@BÜCHER.example", "ann@Xn--Bcher-Kva.Example", "ann@bücher.example."} {
			if err := send(to, ""); !errors.Is(err, ErrQuota) {
				t.Errorf("send to %q: %v, want the limit of the domain", to, err)
			}
		}
		// A retry that writes the same address another way is the same request.
		if err := send(" bob@xn--bcher-kva.example. ", "k"); err != nil {
			t.Errorf("repeat: %v", err)
		}
		if mail.count() != 1 {
			t.Fatalf("deliveries = %d, want 1", mail.count())
		}
	})
}

// The list, the counters, the retry, and the mail server get one form of an IP address, and an
// address that an older server put on the suppression list is still found.
func TestAddressLiteralAndOlderSuppressions(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		svc, mail := recipientService(t, open, "Ada <ada@[ipv6:2001:DB8::1]>")
		now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(100, 100, 100, 1)
		for _, address := range []string{"old@bücher.example", "old@[ipv6:2001:db8::2]", "old+x@example.org"} {
			if err := svc.feed.Suppress(ctx, address, "bounced"); err != nil {
				t.Fatal(err)
			}
		}
		send := func(to, key string) error {
			msg := outbound("hi")
			msg.To = to
			_, err := svc.Deliver(ctx, operator, msg, key)
			return err
		}
		for _, to := range []string{"old@BÜCHER.example", "old@xn--bcher-kva.example", "Old@[IPv6:2001:db8:0::2]", "Old+x@Example.org."} {
			if err := send(to, ""); !errors.Is(err, ErrSuppressed) {
				t.Errorf("send to %q: %v, want ErrSuppressed", to, err)
			}
		}
		// A reply reads the header the same way, and then the limit of that domain is used up.
		if _, err := svc.Reply(ctx, operator, "inbox-a", "m", mailbackend.Outbound{Body: "x"}, "k"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Reply(ctx, operator, "inbox-a", "m", mailbackend.Outbound{To: "ada@[IPv6:2001:db8:0::1]", Body: "x"}, "k"); err != nil {
			t.Errorf("repeat: %v", err)
		}
		if err := send("ann@[IPv6:2001:0db8::1]", ""); !errors.Is(err, ErrQuota) {
			t.Errorf("another send to that server: %v, want the limit of the domain", err)
		}
		if mail.count() != 1 || mail.delivered[0].To != "ada@[IPv6:2001:db8::1]" {
			t.Fatalf("deliveries %+v", mail.delivered)
		}
	})
}

func TestReplyReadsTheAddressFromTheHeader(t *testing.T) {
	reader := Caller{Agent: "ada"}
	for name, tc := range map[string]struct{ from, to, want string }{
		"name and address":          {"Ada Lovelace <Ada+x@Sender.test>", "", "Ada+x@Sender.test"},
		"same address given":        {"Ada <ada@sender.test>", "ada@SENDER.test", "ada@sender.test"},
		"same header given":         {"Ada <ada@sender.test>", "Ada <ada@sender.test>", "ada@sender.test"},
		"international domain":      {"Ada <ada@bücher.example>", "", "ada@xn--bcher-kva.example"},
		"header with two addresses": {"Ada <ada@sender.test>, bob@example.com", "", "ada@sender.test"},
	} {
		t.Run(name, func(t *testing.T) {
			svc, mail := recipientService(t, func(m mailbackend.Backend) *Service { return New(m) }, tc.from)
			svc.Allow("ada", "inbox-a", PermReply)
			if _, err := svc.Reply(context.Background(), reader, "inbox-a", "m", mailbackend.Outbound{To: tc.to, Body: "x"}, ""); err != nil {
				t.Fatal(err)
			}
			if got := mail.delivered[0].To; got != tc.want {
				t.Fatalf("reply went to %q, want %q", got, tc.want)
			}
		})
	}
	// A header with a quoted name before the @ that no plain address can hold.
	svc, mail := recipientService(t, func(m mailbackend.Backend) *Service { return New(m) }, `"ada b"@sender.test`)
	if _, err := svc.Reply(context.Background(), operator, "inbox-a", "m", mailbackend.Outbound{Body: "x"}, ""); !errors.Is(err, ErrInvalid) || mail.count() != 0 {
		t.Fatalf("err %v, deliveries %d, want ErrInvalid and none", err, mail.count())
	}
}

// The grant is checked before the address, so a caller without one learns nothing, and a reply
// to another address still needs send in every spelling.
func TestTheRecipientCheckDoesNotReplaceTheGrant(t *testing.T) {
	svc, mail := recipientService(t, func(m mailbackend.Backend) *Service { return New(m) }, "Ada <ada@sender.test>")
	svc.Allow("eve", "inbox-b", PermSend)
	svc.Allow("eve", "inbox-a", PermReply)
	eve := Caller{Agent: "eve"}
	for _, to := range []string{"bob@example.com", "bob b@example.com", ""} {
		msg := outbound("hi")
		msg.To = to
		if _, err := svc.Deliver(context.Background(), eve, msg, ""); !errors.Is(err, ErrForbidden) {
			t.Errorf("send to %q without send: %v, want ErrForbidden", to, err)
		}
	}
	for _, to := range []string{"bob@example.com", "bob@sender.test", "bob b@example.com", "Bob <bob@example.com>"} {
		if _, err := svc.Reply(context.Background(), eve, "inbox-a", "m", mailbackend.Outbound{To: to, Body: "x"}, ""); !errors.Is(err, ErrForbidden) {
			t.Errorf("reply to %q without send: %v, want ErrForbidden", to, err)
		}
	}
	if mail.count() != 0 {
		t.Fatalf("deliveries = %d, want 0", mail.count())
	}
}
