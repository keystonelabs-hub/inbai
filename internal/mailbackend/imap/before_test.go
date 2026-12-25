// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// datedInbox is an IMAP inbox that holds only the received time of each message. A search
// for BEFORE compares the day as it is written in that time, as RFC 3501 says. A message
// with a zero time is in every search, and has no time in the answer.
type datedInbox struct {
	mu       sync.Mutex
	mail     map[int]time.Time
	searches []string
	fetched  []int
	removed  []int
	refuse   []int // the messages it does not delete
	onRemove func()
}

func (in *datedInbox) serve(t *testing.T) *Backend {
	t.Helper()
	return loginServer(t, func(tag, cmd string) string {
		in.mu.Lock()
		defer in.mu.Unlock()
		words := strings.Fields(cmd)
		var out strings.Builder
		switch {
		case strings.HasPrefix(cmd, "UID SEARCH "):
			in.searches = append(in.searches, strings.Join(words[2:], " "))
			before := "9999-12-31"
			if words[2] == "BEFORE" {
				day, err := time.Parse("2-Jan-2006", words[3])
				if err != nil {
					return tag + " BAD date\r\n"
				}
				before = day.Format(time.DateOnly)
			}
			out.WriteString("* SEARCH")
			for uid, at := range in.mail { // in no order
				if at.IsZero() || at.Format(time.DateOnly) < before {
					fmt.Fprintf(&out, " %d", uid)
				}
			}
			out.WriteString("\r\n")
		case strings.HasPrefix(cmd, "UID FETCH "):
			for _, word := range strings.Split(words[2], ",") {
				uid, _ := strconv.Atoi(word)
				at, ok := in.mail[uid]
				if !ok {
					continue
				}
				in.fetched = append(in.fetched, uid)
				date := ""
				if !at.IsZero() {
					date = at.Format(` INTERNALDATE "_2-Jan-2006 15:04:05 -0700"`)
				}
				fmt.Fprintf(&out, "* 1 FETCH (UID %d%s BODY[HEADER.FIELDS (SUBJECT)]<0> {2}\r\n\r\n)\r\n", uid, date)
			}
		case strings.HasPrefix(cmd, "UID EXPUNGE "):
			uid, _ := strconv.Atoi(words[2])
			if slices.Contains(in.refuse, uid) {
				return tag + " NO not this one\r\n"
			}
			delete(in.mail, uid)
			in.removed = append(in.removed, uid)
			if in.onRemove != nil {
				in.onRemove()
			}
		}
		return out.String() + tag + " OK\r\n"
	})
}

func messageUIDs(messages []mailbackend.Message) string {
	ids := make([]string, 0, len(messages))
	for _, message := range messages {
		ids = append(ids, message.ID)
	}
	return strings.Join(ids, ",")
}

func TestListBeforeAsksForTheDayTwoDaysLater(t *testing.T) {
	for _, tt := range []struct{ limit, day string }{
		{"2026-12-24T00:00:00Z", "26-Dec-2026"},
		{"2026-12-24T23:59:59Z", "26-Dec-2026"},
		{"2026-12-24T13:59:59+14:00", "25-Dec-2026"},
		{"2026-12-24T12:00:00-12:00", "27-Dec-2026"},
		{"2026-12-30T12:00:00Z", "1-Jan-2027"},
		{"2028-02-27T12:00:00Z", "29-Feb-2028"},
		{"1926-12-24T12:00:00Z", "1-Jan-1970"},
	} {
		limit, err := time.Parse(time.RFC3339, tt.limit)
		if err != nil {
			t.Fatal(err)
		}
		inbox := &datedInbox{}
		messages, next, err := inbox.serve(t).ListBefore(context.Background(), "alice", limit, mailbackend.Page{})
		if err != nil || len(messages) != 0 || next != "" {
			t.Fatalf("%s: messages %+v next %q err %v", tt.limit, messages, next, err)
		}
		if want := []string{"BEFORE " + tt.day}; !slices.Equal(inbox.searches, want) {
			t.Errorf("%s: searches %q, want %q", tt.limit, inbox.searches, want)
		}
	}
	// A period of 5000 years gives a year before year 1.
	if got := dayAfter(time.Date(-2974, 1, 1, 0, 0, 0, 0, time.UTC)); got != "1-Jan-1970" {
		t.Errorf("day %s", got)
	}
}

func TestListBeforeHoldsAllOldMailInEveryTimeZone(t *testing.T) {
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	for _, limit := range []time.Time{day, day.Add(time.Second), day.Add(10 * time.Hour), day.Add(12 * time.Hour), day.Add(24*time.Hour - time.Second)} {
		inbox := &datedInbox{mail: map[int]time.Time{}}
		old := 0
		for minutes := -12 * 60; minutes <= 14*60; minutes += 15 {
			zone := time.FixedZone("", minutes*60)
			old++
			inbox.mail[old] = limit.Add(-time.Second).In(zone)
			inbox.mail[1000+old] = limit.In(zone)
			inbox.mail[2000+old] = limit.AddDate(0, 0, 4).In(zone)
		}
		backend := inbox.serve(t)
		found := map[string]bool{}
		for after := ""; ; {
			messages, next, err := backend.ListBefore(context.Background(), "alice", limit, mailbackend.Page{After: after, Limit: mailbackend.MaxLimit})
			if err != nil {
				t.Fatal(err)
			}
			for _, message := range messages {
				uid, _ := strconv.Atoi(message.ID)
				if !message.ReceivedAt.Equal(inbox.mail[uid]) {
					t.Fatalf("message %d received %s, want %s", uid, message.ReceivedAt, inbox.mail[uid])
				}
				if message.ReceivedAt.Before(limit) != (uid <= old) || uid > 2000 {
					t.Fatalf("limit %s: message %d received %s", limit, uid, message.ReceivedAt)
				}
				found[message.ID] = true
			}
			if after = next; next == "" {
				break
			}
		}
		for uid := 1; uid <= old; uid++ {
			if !found[strconv.Itoa(uid)] {
				t.Errorf("limit %s: message received %s is not in the list", limit, inbox.mail[uid])
			}
		}
	}
}

func TestListBeforeIsOldestFirstAndPagesPastChanges(t *testing.T) {
	limit := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	old := limit.AddDate(0, 0, -5)
	inbox := &datedInbox{mail: map[int]time.Time{1: old, 2: old, 9: old, 10: old, 11: old, 12: limit.AddDate(0, 0, 5)}}
	backend := inbox.serve(t)
	list := func(after string) (string, string) {
		t.Helper()
		messages, next, err := backend.ListBefore(context.Background(), "alice", limit, mailbackend.Page{After: after, Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		return messageUIDs(messages), next
	}
	if ids, next := list(""); ids != "1,2" || next != "2" {
		t.Fatalf("first page %s next %q", ids, next)
	}
	// The message the cursor names is deleted, and an old message is moved into the inbox.
	if err := backend.Delete(context.Background(), "alice", "2"); err != nil {
		t.Fatal(err)
	}
	inbox.mu.Lock()
	inbox.mail[13] = old
	inbox.mu.Unlock()
	if ids, next := list("2"); ids != "9,10" || next != "10" {
		t.Fatalf("second page %s next %q", ids, next)
	}
	if ids, next := list("10"); ids != "11,13" || next != "" {
		t.Fatalf("last page %s next %q", ids, next)
	}
	if _, _, err := backend.ListBefore(context.Background(), "alice", limit, mailbackend.Page{After: "junk"}); !errors.Is(err, mailbackend.ErrPage) {
		t.Fatalf("junk cursor %v", err)
	}
}

// The list begins with more than a page of mail that stays: mail without a received time,
// and mail that is a little too new.
func TestSweepOfALargeInboxDeletesAllOldMailAndNoOther(t *testing.T) {
	cutoff := time.Now().UTC().AddDate(0, 0, -30)
	zones := []*time.Location{time.UTC, time.FixedZone("", 14*60*60), time.FixedZone("", -12*60*60)}
	inbox := &datedInbox{mail: map[int]time.Time{}}
	keep := map[int]bool{}
	var old []int
	add := func(at time.Time) int {
		uid := len(inbox.mail) + 1
		if !at.IsZero() {
			at = at.In(zones[uid%len(zones)])
		}
		inbox.mail[uid] = at
		return uid
	}
	for i := range 200 {
		at := time.Time{}
		if i%2 == 0 {
			// The service reads the clock a little later than this test.
			at = cutoff.Add(time.Hour + time.Duration(i)*7*time.Minute)
		}
		keep[add(at)] = true
	}
	for i := range 150 {
		old = append(old, add(cutoff.Add(-time.Second-time.Duration(i)*20*time.Minute)))
	}
	firstNew := len(inbox.mail) + 1
	for range 5000 {
		keep[add(time.Now())] = true
	}
	svc := service.New(inbox.serve(t))
	if n, err := svc.Sweep(context.Background(), service.Caller{Agent: "ada"}, 30); !errors.Is(err, service.ErrForbidden) || n != 0 || len(inbox.searches) != 0 {
		t.Fatalf("agent sweep deleted %d after %d searches, err %v", n, len(inbox.searches), err)
	}
	n, err := svc.Sweep(context.Background(), service.Caller{Operator: true}, 30)
	if len(inbox.searches) > 4 || slices.Max(inbox.fetched) >= firstNew {
		t.Errorf("%d searches, read message %d, want only mail below %d", len(inbox.searches), slices.Max(inbox.fetched), firstNew)
	}
	if err != nil || n != len(old) || !slices.Equal(inbox.removed, old) {
		t.Fatalf("deleted %d, want %d, err %v, removed %v", n, len(old), err, inbox.removed)
	}
	if len(inbox.mail) != len(keep) {
		t.Fatalf("%d messages left, want %d", len(inbox.mail), len(keep))
	}
}

func TestStoppedSweepHasDeletedTheOldestMail(t *testing.T) {
	inbox := &datedInbox{mail: map[int]time.Time{}}
	for uid := 1; uid <= 250; uid++ {
		inbox.mail[uid] = time.Now().AddDate(0, 0, -40)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	inbox.onRemove = func() {
		if len(inbox.removed) == 120 {
			cancel()
		}
	}
	svc := service.New(inbox.serve(t))
	if _, err := svc.Sweep(ctx, service.Caller{Operator: true}, 30); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	inbox.mu.Lock()
	if len(inbox.removed) != 120 || slices.Max(inbox.removed) != 120 {
		t.Fatalf("removed %v, want 1 to 120", inbox.removed)
	}
	inbox.mu.Unlock()
	if _, err := svc.Sweep(context.Background(), service.Caller{Operator: true}, 30); err != nil || len(inbox.mail) != 0 {
		t.Fatalf("%d messages left, err %v", len(inbox.mail), err)
	}
}

func TestSweepGoesOnAfterMailTheServerDoesNotDelete(t *testing.T) {
	inbox := &datedInbox{mail: map[int]time.Time{}, refuse: []int{1, 2, 130}}
	for uid := 1; uid <= 250; uid++ {
		inbox.mail[uid] = time.Now().AddDate(0, 0, -40)
	}
	svc := service.New(inbox.serve(t))
	for _, left := range []int{250, 250, 250 - 127, 3, 3} {
		if _, err := svc.Sweep(context.Background(), service.Caller{Operator: true}, 30); err == nil || !strings.Contains(err.Error(), "not this one") {
			t.Fatalf("err %v", err)
		}
		if len(inbox.mail) != left {
			t.Fatalf("%d messages left, want %d", len(inbox.mail), left)
		}
	}
	// Mail that gets old later is still deleted, and so are the three when the server allows it.
	inbox.mu.Lock()
	inbox.mail[300] = time.Now().AddDate(0, 0, -40)
	inbox.mu.Unlock()
	for range 3 {
		_, _ = svc.Sweep(context.Background(), service.Caller{Operator: true}, 30)
	}
	if len(inbox.mail) != 3 {
		t.Fatalf("%d messages left, want 3", len(inbox.mail))
	}
	inbox.mu.Lock()
	inbox.refuse = nil
	inbox.mu.Unlock()
	if n, err := svc.Sweep(context.Background(), service.Caller{Operator: true}, 30); err != nil || n != 3 || len(inbox.mail) != 0 {
		t.Fatalf("deleted %d, %d messages left, err %v", n, len(inbox.mail), err)
	}
}
