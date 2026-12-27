// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	// answer replaces the answer to a command it returns true for. "" closes the connection.
	answer func(cmd string) (string, bool)
}

func (in *datedInbox) serve(t *testing.T) *Backend {
	t.Helper()
	return pipeServer(func(tag, cmd string) string {
		if in.answer != nil {
			if out, ok := in.answer(cmd); ok {
				return strings.ReplaceAll(out, "TAG", tag)
			}
		}
		in.mu.Lock()
		defer in.mu.Unlock()
		words := strings.Fields(cmd)
		var out strings.Builder
		switch {
		case strings.HasPrefix(cmd, "SELECT "):
			out.WriteString(opened)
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

// pipeServer is loginServer over net.Pipe. Each delete is a connection of its own, and a TCP
// connection keeps its port for a while after it is closed, so the tests here could use up
// all ports of the machine.
func pipeServer(reply func(tag, cmd string) string) *Backend {
	return &Backend{
		imap:     "imap.example.com:143",
		accounts: map[string]Login{"alice": {User: "alice@example.com", Password: "secret"}},
		dial: func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()
			go serveReplies(server, reply)
			return client, nil
		},
	}
}

// messageUIDs returns the UIDs in the ids of messages.
func messageUIDs(messages []mailbackend.Message) string {
	uids := make([]string, 0, len(messages))
	for _, message := range messages {
		uids = append(uids, strconv.Itoa(uidOf(message.ID)))
	}
	return strings.Join(uids, ",")
}

// uidOf returns the UID in an id, or 0 when the id is in another form.
func uidOf(id string) int {
	_, uid, _ := parseID(id)
	return uid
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
		found := map[int]bool{}
		for after := ""; ; {
			messages, next, err := backend.ListBefore(context.Background(), "alice", limit, mailbackend.Page{After: after, Limit: mailbackend.MaxLimit})
			if err != nil {
				t.Fatal(err)
			}
			for _, message := range messages {
				uid := uidOf(message.ID)
				if !message.ReceivedAt.Equal(inbox.mail[uid]) {
					t.Fatalf("message %d received %s, want %s", uid, message.ReceivedAt, inbox.mail[uid])
				}
				if message.ReceivedAt.Before(limit) != (uid <= old) || uid > 2000 {
					t.Fatalf("limit %s: message %d received %s", limit, uid, message.ReceivedAt)
				}
				found[uid] = true
			}
			if after = next; next == "" {
				break
			}
		}
		for uid := 1; uid <= old; uid++ {
			if !found[uid] {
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
	if ids, next := list(""); ids != "1,2" || next != "4:0:2:0" {
		t.Fatalf("first page %s next %q", ids, next)
	}
	// The message the cursor names is deleted, and an old message is moved into the inbox.
	if err := backend.Delete(context.Background(), "alice", "4.2"); err != nil {
		t.Fatal(err)
	}
	inbox.mu.Lock()
	inbox.mail[13] = old
	inbox.mu.Unlock()
	if ids, next := list("4:0:2:0"); ids != "9,10" || next != "4:0:10:0" {
		t.Fatalf("second page %s next %q", ids, next)
	}
	if ids, next := list("4:0:10:0"); ids != "11,13" || next != "" {
		t.Fatalf("last page %s next %q", ids, next)
	}
	searches := len(inbox.searches)
	for _, after := range []string{"junk", "2", "4.2", "0:2:0", "4:0:2", "4:0:2:", "4:0:2:0:", "4:0:2:0 ", " 4:0:2:0", "4:0:02:0", "+4:0:2:0", "0:0:2:0", "-4:0:2:0", "4294967296:0:2:0", "4:0:0:0", "4:0:0:2", "4:0:-2:0", "4:-1:2:0", "4:0:2:-1", "4:0:99999999999999999999:0"} {
		if _, _, err := backend.ListBefore(context.Background(), "alice", limit, mailbackend.Page{After: after}); !errors.Is(err, mailbackend.ErrPage) {
			t.Errorf("cursor %q: err %v", after, err)
		}
	}
	if len(inbox.searches) != searches {
		t.Errorf("searched for a cursor that is not one")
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

// oldInbox holds messages 1 to n, all older than 30 days.
func oldInbox(n int) *datedInbox {
	inbox := &datedInbox{mail: map[int]time.Time{}}
	for uid := 1; uid <= n; uid++ {
		inbox.mail[uid] = time.Now().AddDate(0, 0, -40)
	}
	return inbox
}

func (in *datedInbox) left() []int {
	in.mu.Lock()
	defer in.mu.Unlock()
	return slices.Sorted(maps.Keys(in.mail))
}

func sweep30(svc *service.Service) error {
	_, err := svc.Sweep(context.Background(), service.Caller{Operator: true}, 30)
	return err
}

func TestSweepGoesOnAfterADeleteWithoutAnAnswer(t *testing.T) {
	setIdleLimit(t, 2*time.Second)
	done := make(chan struct{})
	defer close(done)
	for _, tt := range []struct {
		name, cmd, err string
		wait           bool
	}{
		{"store closed", "UID STORE 1 ", "closed the connection", false},
		{"expunge closed", "UID EXPUNGE 1", "closed the connection", false},
		{"store silent", "UID STORE 1 ", "sent nothing for", true},
		{"expunge silent", "UID EXPUNGE 1", "sent nothing for", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			inbox := oldInbox(350)
			inbox.answer = func(cmd string) (string, bool) {
				if cmd != tt.cmd && (!strings.HasSuffix(tt.cmd, " ") || !strings.HasPrefix(cmd, tt.cmd)) {
					return "", false
				}
				if tt.wait {
					<-done
				}
				return "", true
			}
			svc := service.New(inbox.serve(t))
			for range 2 {
				if err := sweep30(svc); err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err %v, want %q", err, tt.err)
				}
			}
			if left := inbox.left(); !slices.Equal(left, []int{1}) {
				t.Fatalf("%d messages left after two sweeps, want only message 1", len(left))
			}
		})
	}
}

// Only a message the server failed on moves the start of the next list.
func TestListBeforeBeginsWithTheOldestAfterOtherErrors(t *testing.T) {
	limit := time.Now().AddDate(0, 0, -30)
	first := func(t *testing.T, backend *Backend) string {
		t.Helper()
		messages, _, err := backend.ListBefore(context.Background(), "alice", limit, mailbackend.Page{})
		if err != nil {
			t.Fatal(err)
		}
		return messageUIDs(messages)
	}
	for _, step := range []string{"LOGIN", "SELECT"} {
		t.Run(step, func(t *testing.T) {
			inbox := oldInbox(3)
			var fail atomic.Bool
			inbox.answer = func(cmd string) (string, bool) { return "", fail.Load() && strings.HasPrefix(cmd, step) }
			backend := inbox.serve(t)
			first(t, backend)
			fail.Store(true)
			if err := backend.Delete(context.Background(), "alice", "4.2"); err == nil {
				t.Fatal("no error")
			}
			fail.Store(false)
			if ids := first(t, backend); ids != "1,2,3" {
				t.Fatalf("list %s", ids)
			}
		})
	}
	for _, step := range []string{"UID STORE", "UID EXPUNGE", "UID FETCH"} {
		t.Run("ended during "+step, func(t *testing.T) {
			inbox := oldInbox(3)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var once sync.Once
			inbox.answer = func(cmd string) (string, bool) {
				ended := false
				if strings.HasPrefix(cmd, step) {
					once.Do(func() { cancel(); ended = true })
				}
				return "", ended
			}
			backend := inbox.serve(t)
			var err error
			if step == "UID FETCH" {
				_, _, err = backend.ListBefore(ctx, "alice", limit, mailbackend.Page{Limit: 2})
			} else {
				first(t, backend)
				err = backend.Delete(ctx, "alice", "4.2")
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err %v", err)
			}
			if ids := first(t, backend); ids != "1,2,3" {
				t.Fatalf("list %s", ids)
			}
		})
	}
}

// failFetch lets every read of a page with one of the messages fail, until ok is set.
func (in *datedInbox) failFetch(answer string, ok *atomic.Bool, uids ...string) {
	in.answer = func(cmd string) (string, bool) {
		words := strings.Fields(cmd)
		if ok.Load() || len(words) < 3 || words[1] != "FETCH" {
			return "", false
		}
		return answer, slices.ContainsFunc(strings.Split(words[2], ","), func(uid string) bool { return slices.Contains(uids, uid) })
	}
}

func TestSweepGoesOnAfterAPageTheServerDoesNotRead(t *testing.T) {
	for _, tt := range []struct {
		name, answer, err string
	}{
		{"refused", "TAG NO not this page\r\n", "not this page"},
		{"closed", "", "closed the connection"},
	} {
		for _, bad := range [][]string{{"50"}, {"150"}, {"450"}, {"50", "150"}, {"50", "250"}, {"50", "150", "250", "350"}, {"50", "150", "350"}} {
			t.Run(tt.name+" "+strings.Join(bad, " "), func(t *testing.T) {
				inbox := oldInbox(450)
				var ok atomic.Bool
				inbox.failFetch(tt.answer, &ok, bad...)
				svc := service.New(inbox.serve(t))
				// One sweep is enough unless two pages in a row fail.
				sweeps := 3
				if len(bad) == 1 || len(bad) == 2 && bad[1] == "250" {
					sweeps = 1
				}
				for range sweeps {
					if err := sweep30(svc); err == nil || !strings.Contains(err.Error(), tt.err) {
						t.Fatalf("err %v, want %q", err, tt.err)
					}
				}
				failing := func(uid int) bool {
					return slices.ContainsFunc(bad, func(id string) bool {
						n, _ := strconv.Atoi(id)
						return (n-1)/mailbackend.MaxLimit == (uid-1)/mailbackend.MaxLimit
					})
				}
				for _, uid := range inbox.left() {
					if !failing(uid) {
						t.Fatalf("message %d is left, and its page did not fail", uid)
					}
				}
				// Mail that gets old later does not wait for the pages that fail.
				inbox.mu.Lock()
				for uid := 1001; uid <= 1050; uid++ {
					inbox.mail[uid] = time.Now().AddDate(0, 0, -40)
				}
				inbox.mu.Unlock()
				for range 3 {
					if err := sweep30(svc); err == nil || !strings.Contains(err.Error(), tt.err) {
						t.Fatalf("err %v, want %q", err, tt.err)
					}
				}
				left := inbox.left()
				if len(left) == 0 || slices.Max(left) > 1000 {
					t.Fatalf("messages left %v", left)
				}
				// The pages are tried again, so their mail goes when the server reads it.
				ok.Store(true)
				if err := sweep30(svc); err != nil || len(inbox.left()) != 0 {
					t.Fatalf("%d messages left, err %v", len(inbox.left()), err)
				}
			})
		}
	}
}

// A server that reads no page at all is not asked for all of them in one run.
func TestSweepStopsAfterTwoPagesInARowTheServerDoesNotRead(t *testing.T) {
	inbox := oldInbox(500)
	var firsts []string
	inbox.answer = func(cmd string) (string, bool) {
		list, ok := strings.CutPrefix(cmd, "UID FETCH ")
		if ok {
			first, _, _ := strings.Cut(list, ",")
			firsts = append(firsts, first)
		}
		return "TAG NO not now\r\n", ok
	}
	svc := service.New(inbox.serve(t))
	for _, want := range [][]string{{"1", "101"}, {"201", "301"}, {"401", "1"}} {
		firsts = nil
		if err := sweep30(svc); err == nil || !strings.Contains(err.Error(), "not now") {
			t.Fatalf("err %v", err)
		}
		if !slices.Equal(firsts, want) {
			t.Fatalf("asked for the pages that begin with %v, want %v", firsts, want)
		}
	}
}

func TestListBeforeKeepsItsOrderToTheEnd(t *testing.T) {
	inbox := oldInbox(9)
	inbox.refuse = []int{4, 8}
	backend := inbox.serve(t)
	list := func(after string) (string, string) {
		t.Helper()
		messages, next, err := backend.ListBefore(context.Background(), "alice", time.Now().AddDate(0, 0, -30), mailbackend.Page{After: after, Limit: 3})
		if err != nil {
			t.Fatal(err)
		}
		return messageUIDs(messages), next
	}
	all := func(between func()) (pages []string) {
		for after := ""; ; {
			ids, next := list(after)
			pages = append(pages, ids)
			if next == "" {
				return pages
			}
			after = next
			between()
		}
	}
	refused := func(uid string) func() {
		return func() {
			if err := backend.Delete(context.Background(), "alice", uid); err == nil {
				t.Fatal("no error")
			}
		}
	}
	if pages := all(func() {}); !slices.Equal(pages, []string{"1,2,3", "4,5,6", "7,8,9"}) {
		t.Fatalf("pages %q", pages)
	}
	refused("4.8")()
	if pages := all(refused("4.4")); !slices.Equal(pages, []string{"9", "1,2,3", "4,5,6", "7,8"}) {
		t.Fatalf("pages after message 8 %q", pages)
	}
}

func TestSweepBeginsWithTheOldestAfterAFailedDeleteOfAnotherCaller(t *testing.T) {
	inbox := oldInbox(250)
	inbox.mail[400] = time.Now()
	inbox.refuse = []int{130, 400}
	backend := inbox.serve(t)
	svc := service.New(backend)
	other := func(ids ...string) {
		t.Helper()
		for _, id := range ids {
			if err := backend.Delete(context.Background(), "alice", id); err == nil {
				t.Fatalf("id %s: no error", id)
			}
		}
	}
	sweep := func(want int) {
		t.Helper()
		if _, err := svc.Sweep(context.Background(), service.Caller{Operator: true}, 30); err == nil || !strings.Contains(err.Error(), "not this one") {
			t.Fatalf("err %v", err)
		}
		if left := len(inbox.left()); left != want {
			t.Fatalf("%d messages left, want %d", left, want)
		}
	}
	// Before the first clean-up, message 400 is not one that the list of old mail gave.
	other("4.400", "4.4294967296")
	sweep(122)
	// The clean-up ended with message 130, so the next one begins after it. Another delete of
	// that message or of message 400 does not change this.
	other("4.130", "4.400", "4.4294967296")
	sweep(2)
}

func TestGetAndDeleteTakeOnlyAnIDWrittenAsListWritesIt(t *testing.T) {
	offline := &Backend{accounts: ada, dial: func(context.Context, string, string) (net.Conn, error) {
		t.Error("asked the server")
		return nil, errors.New("offline")
	}}
	for _, id := range []string{"105", "4.+105", "4.0105", "04.105", "4.0", "0.105", "0.0", "4.-105", "-4.105", "+4.105", "", ".", "4.", ".105", " 4.105", "4.105 ", "4. 105", "4.105.1", "4:105", "4.105,106", "4.1:*", "*", "4.*", "abc", "4.1e3", "4.4294967296", "4294967296.105", "4.99999999999999999999"} {
		if err := offline.Delete(context.Background(), "ada", id); !errors.Is(err, mailbackend.ErrNotFound) || err.Error() != "message was not found: "+id {
			t.Errorf("delete of id %q: err %v", id, err)
		}
		if _, err := offline.Get(context.Background(), "ada", id); !errors.Is(err, mailbackend.ErrNotFound) || err.Error() != "message was not found: "+id {
			t.Errorf("read of id %q: err %v", id, err)
		}
	}
	inbox := &datedInbox{mail: map[int]time.Time{1: time.Now(), 105: time.Now(), 4294967295: time.Now()}}
	backend := inbox.serve(t)
	messages, _, err := backend.List(context.Background(), "alice", mailbackend.Page{})
	if err != nil || len(messages) != 3 {
		t.Fatalf("messages %+v err %v", messages, err)
	}
	for _, message := range messages {
		if err := backend.Delete(context.Background(), "alice", message.ID); err != nil {
			t.Errorf("id %q: err %v", message.ID, err)
		}
	}
	if left := inbox.left(); len(left) != 0 {
		t.Errorf("messages left %v", left)
	}
}
