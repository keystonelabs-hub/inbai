// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/stalwart"
	"github.com/keystonelabs-hub/inbai/internal/store"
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
					if _, err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
						t.Fatalf("send %d: %v", n+1, err)
					}
				}
				before := usedCounters(t, svc)
				_, err := svc.Deliver(context.Background(), operator, msg, "")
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
		if _, err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
			t.Fatal(err)
		}
		// The inbox counter is full, and the per-minute limit is now 0. Both stores name the 0.
		svc.SetSendLimits(1, 100, 100, 0)
		_, err := svc.Deliver(context.Background(), operator, msg, "")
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
		if _, err := svc.Deliver(context.Background(), operator, msg, ""); err == nil || errors.Is(err, ErrQuota) {
			t.Fatalf("err %v, want the backend error", err)
		}
		if got := usedCounters(t, svc); len(got) != 0 {
			t.Fatalf("counters after a failed send %v", got)
		}
		mail.sendErr = nil
		if _, err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
			t.Fatal(err)
		}
	})
}

// hookMail is a fakeMail whose Deliver is the hook.
type hookMail struct {
	fakeMail
	deliver func(ctx context.Context) error
}

func (m *hookMail) Deliver(ctx context.Context, _ mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	return nil, m.deliver(ctx)
}

func TestCancelledSendGivesEveryCounterBack(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		mail := &hookMail{}
		svc := open(mail)
		now := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(1, 1, 1, 1)
		msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@two.test", Subject: "hi"}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		// The caller goes away while the message is submitted.
		mail.deliver = func(ctx context.Context) error {
			cancel()
			return ctx.Err()
		}
		if _, err := svc.Deliver(ctx, operator, msg, ""); !errors.Is(err, context.Canceled) {
			t.Fatalf("err %v, want context.Canceled", err)
		}
		if got := usedCounters(t, svc); len(got) != 0 {
			t.Errorf("counters after a cancelled send %v", got)
		}
		mail.deliver = func(context.Context) error { return nil }
		if _, err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
			t.Fatalf("send after a cancelled send: %v", err)
		}
	})
}

func TestSendWithoutAClearAnswerStaysCounted(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		svc := open(&hookMail{deliver: func(context.Context) error {
			return fmt.Errorf("%w: connection reset", mailbackend.ErrUnsure)
		}})
		svc.SetSendLimits(1, 1, 1, 1)
		msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@two.test", Subject: "hi"}
		if _, err := svc.Deliver(context.Background(), operator, msg, ""); !errors.Is(err, mailbackend.ErrUnsure) {
			t.Fatalf("err %v, want ErrUnsure", err)
		}
		if _, err := svc.Deliver(context.Background(), operator, msg, ""); !errors.Is(err, ErrQuota) {
			t.Fatalf("second send: %v, want the send limit", err)
		}
	})
}

// submitServer fakes a Stalwart that takes every message and counts them.
// onSubmit runs before it answers a submission.
func submitServer(t *testing.T, onSubmit func()) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	taken := &atomic.Int64{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		answer := `["Identity/get",{"list":[{"id":"i","email":"a@example.com"}]},"i"]`
		switch {
		case bytes.Contains(body, []byte("EmailSubmission/set")):
			taken.Add(1)
			onSubmit()
			answer = `["Email/set",{"created":{"m":{"id":"m"}}},"e"],["EmailSubmission/set",{"created":{"s":{"id":"s"}}},"s"]`
		case bytes.Contains(body, []byte("Mailbox/get")):
			answer = `["Mailbox/get",{"list":[{"id":"sent","role":"sent"}]},"m"]`
		}
		_, _ = io.WriteString(w, `{"methodResponses":[`+answer+`]}`)
	})), taken
}

func TestSendTakenAfterTheCallerLeftStaysCounted(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		var leave context.CancelFunc
		srv, taken := submitServer(t, func() {
			leave()
			time.Sleep(20 * time.Millisecond)
		})
		defer srv.Close()
		svc := open(stalwart.Mail{Client: &stalwart.Client{BaseURL: srv.URL, APIKey: "key"}})
		now := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(3, 10, 10, 10)
		msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@two.test", Subject: "hi"}
		var refused int
		for range 10 {
			ctx, cancel := context.WithCancel(context.Background())
			leave = cancel
			if _, err := svc.Deliver(ctx, operator, msg, ""); errors.Is(err, ErrQuota) {
				refused++
			} else if err != nil {
				t.Errorf("a send the mail server took: %v", err)
			}
			cancel()
		}
		if taken.Load() != 3 || refused != 7 {
			t.Fatalf("the mail server took %d and %d were refused, want 3 and 7", taken.Load(), refused)
		}
	})
}

func TestFailedSendGivesBackTheWindowItWasCountedIn(t *testing.T) {
	cases := []struct {
		name          string
		before, after time.Time
	}{
		{"day", time.Date(2026, 10, 4, 23, 59, 59, 0, time.UTC), time.Date(2026, 10, 5, 0, 0, 1, 0, time.UTC)},
		{"minute", time.Date(2026, 10, 6, 9, 0, 59, 0, time.UTC), time.Date(2026, 10, 6, 9, 1, 1, 0, time.UTC)},
	}
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				mail := &hookMail{deliver: func(context.Context) error { return nil }}
				svc := open(mail)
				now := tc.after
				svc.now = func() time.Time { return now }
				svc.SetSendLimits(10, 10, 10, 10)
				msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@two.test", Subject: "hi"}
				// The new window has a use of its own, which the refund must not take.
				if _, err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
					t.Fatal(err)
				}
				want := usedCounters(t, svc)

				now = tc.before
				down := errors.New("down")
				mail.deliver = func(context.Context) error {
					if got := usedCounters(t, svc); reflect.DeepEqual(got, want) {
						t.Error("the send was not counted before it was submitted")
					}
					now = tc.after
					return down
				}
				if _, err := svc.Deliver(context.Background(), operator, msg, ""); !errors.Is(err, down) {
					t.Fatalf("err %v, want the backend error", err)
				}
				if got := usedCounters(t, svc); !reflect.DeepEqual(got, want) {
					t.Fatalf("counters after the failed send %v, want %v", got, want)
				}
			})
		}
	})
}

func TestFailedRefundIsLogged(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		mail := &hookMail{}
		svc := open(mail)
		if svc.db == nil {
			t.Skip("a refund in memory cannot fail")
		}
		warnings := &bytes.Buffer{}
		svc.notices = slog.New(slog.NewTextHandler(warnings, nil))
		down := errors.New("down")
		// The database goes away after the send was counted.
		mail.deliver = func(context.Context) error {
			svc.db.Close()
			return down
		}
		msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@two.test", Subject: "private subject", Body: "private body"}
		if _, err := svc.Deliver(context.Background(), operator, msg, ""); !errors.Is(err, down) {
			t.Fatalf("err %v, want the backend error", err)
		}
		got := warnings.String()
		if !strings.Contains(got, "level=WARN") || !strings.Contains(got, "send limits") || !strings.Contains(got, "inbox=inbox-a") {
			t.Fatalf("log %q, want a warning that names the inbox", got)
		}
		if strings.Contains(got, "two.test") || strings.Contains(got, "private") {
			t.Fatalf("the warning shows the recipient or the message: %q", got)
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

// grown returns the send counters that send raised, with how much each grew.
func grown(t *testing.T, svc *Service, send func()) map[string]int {
	t.Helper()
	before := usedCounters(t, svc)
	send()
	got := map[string]int{}
	for key, used := range usedCounters(t, svc) {
		if used > before[key] {
			got[key] = used - before[key]
		}
	}
	return got
}

// addListedDomain puts name on the domain list of svc: in memory, or in PostgreSQL until the test ends.
func addListedDomain(t *testing.T, svc *Service, name string) {
	t.Helper()
	ctx := context.Background()
	if svc.db == nil {
		svc.domainList = &memDomains{}
	} else {
		pool, err := pgxpool.New(ctx, os.Getenv("INBAI_TEST_DATABASE"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `DELETE FROM mail_domain WHERE name = $1`, name)
			pool.Close()
		})
	}
	if err := svc.domainList.AddDomain(ctx, name); err != nil {
		t.Fatal(err)
	}
}

// inboxOnly is the one counter a send from inbox-a to this server's own domains uses on day.
func inboxOnly(day string) map[string]int {
	return map[string]int{"inbox\ninbox-a\n" + day: 1}
}

func TestMailToOwnDomainCountsOnlyForTheInbox(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		svc := open(&fakeMail{})
		now := time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(100, 1, 1, 1)
		msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@example.com", Subject: "hi"}
		for n := range 2 {
			got := grown(t, svc, func() {
				if _, err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
					t.Fatalf("send %d to the own domain: %v", n+1, err)
				}
			})
			if want := inboxOnly("2026-09-01"); !reflect.DeepEqual(got, want) {
				t.Fatalf("send %d counted %v, want %v", n+1, got, want)
			}
		}
	})
}

func TestMailToOwnDomainStopsAtTheInboxLimit(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		svc := open(&fakeMail{})
		now := time.Date(2026, 9, 2, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(1, 100, 100, 100)
		msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@example.com", Subject: "hi"}
		if _, err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
			t.Fatal(err)
		}
		_, err := svc.Deliver(context.Background(), operator, msg, "")
		if want := "send limit reached: 1 send a day for this inbox; resets at 00:00 UTC"; !errors.Is(err, ErrQuota) || err.Error() != want {
			t.Fatalf("err %v, want %q", err, want)
		}
	})
}

func TestMailToOutsideDomainCountsInEveryLimit(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		svc := open(&fakeMail{})
		now := time.Date(2026, 9, 3, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(100, 100, 100, 100)
		addListedDomain(t, svc, "second.test")
		// A subdomain and a name that only ends with an own domain are outside.
		for i, to := range []string{
			"bob@two.test",
			"bob@mail.example.com",
			"bob@notexample.com",
			"bob@example.com.two.test",
			"bob@mail.second.test",
			"bob@xsecond.test",
		} {
			now = now.Add(time.Duration(i) * time.Minute)
			msg := mailbackend.Outbound{AccountID: "inbox-a", From: "inbox-a@example.com", To: to, Subject: "hi"}
			got := grown(t, svc, func() {
				if _, err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
					t.Fatalf("send to %s: %v", to, err)
				}
			})
			want := map[string]int{
				"inbox\ninbox-a\n2026-09-03":                                    1,
				"domain\nexample.com\n2026-09-03":                               1,
				"workspace\n" + store.WorkspaceID + "\n2026-09-03":              1,
				"rcpt\n" + domainOf(to) + "\n" + now.Format("2006-01-02T15:04"): 1,
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("send to %s counted %v, want %v", to, got, want)
			}
		}
	})
}

func TestListedDomainAndCaseCountAsOwn(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		svc := open(&fakeMail{})
		now := time.Date(2026, 9, 4, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(100, 1, 1, 1)
		addListedDomain(t, svc, "second.test")
		for _, to := range []string{"bob@second.test", "bob@SECOND.Test", "bob@Example.COM", "bob@example.com.", "bob@second.test"} {
			msg := mailbackend.Outbound{AccountID: "inbox-a", To: to, Subject: "hi"}
			got := grown(t, svc, func() {
				if _, err := svc.Deliver(context.Background(), operator, msg, ""); err != nil {
					t.Fatalf("send to %s: %v", to, err)
				}
			})
			if want := inboxOnly("2026-09-04"); !reflect.DeepEqual(got, want) {
				t.Fatalf("send to %s counted %v, want %v", to, got, want)
			}
		}
	})
}

func TestFailedSendToOwnDomainGivesBackTheInboxCounter(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		mail := &fakeMail{}
		svc := open(mail)
		now := time.Date(2026, 9, 5, 9, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }
		svc.SetSendLimits(3, 1, 1, 1)
		local := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@example.com", Subject: "hi"}
		outside := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@two.test", Subject: "hi"}
		// The outside send fills the sender domain, server, and recipient limits.
		if _, err := svc.Deliver(context.Background(), operator, outside, ""); err != nil {
			t.Fatal(err)
		}
		before := usedCounters(t, svc)
		mail.sendErr = errors.New("down")
		if _, err := svc.Deliver(context.Background(), operator, local, ""); err == nil || errors.Is(err, ErrQuota) {
			t.Fatalf("err %v, want the backend error", err)
		}
		if after := usedCounters(t, svc); !reflect.DeepEqual(after, before) {
			t.Fatalf("a failed send to the own domain changed the counters from %v to %v", before, after)
		}
		mail.sendErr = nil
		// The refund gave back no outside counter: they are still full.
		if _, err := svc.Deliver(context.Background(), operator, outside, ""); !errors.Is(err, ErrQuota) {
			t.Fatalf("outside send after the refund: %v, want a send limit", err)
		}
		for n := range 2 {
			if _, err := svc.Deliver(context.Background(), operator, local, ""); err != nil {
				t.Fatalf("own domain send %d: %v", n+1, err)
			}
		}
		if _, err := svc.Deliver(context.Background(), operator, local, ""); !errors.Is(err, ErrQuota) {
			t.Fatalf("fourth send: %v, want the inbox limit", err)
		}
	})
}

// failingDomains is a domain list whose lookup fails.
type failingDomains struct{ memDomains }

var errDomainLookup = errors.New("domain list unreachable")

func (*failingDomains) Domain(context.Context, string) (bool, bool, error) {
	return false, false, errDomainLookup
}

func TestDomainLookupErrorSkipsNoLimit(t *testing.T) {
	mail := &fakeMail{}
	svc := New(mail)
	svc.SetPrimaryDomain("example.com")
	svc.domainList = &failingDomains{}
	svc.SetSendLimits(100, 100, 100, 100)
	msg := mailbackend.Outbound{AccountID: "inbox-a", To: "bob@second.test", Subject: "hi"}
	if _, err := svc.Deliver(context.Background(), operator, msg, ""); !errors.Is(err, errDomainLookup) {
		t.Fatalf("err %v, want the lookup error", err)
	}
	if mail.sent != 0 {
		t.Fatal("a send went out without being counted")
	}
	if got := usedCounters(t, svc); len(got) != 0 {
		t.Fatalf("counters %v", got)
	}
}
