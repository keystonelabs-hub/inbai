// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestInternalDateReadsTheFetchResponse(t *testing.T) {
	got := internalDate(`* 1 FETCH (UID 5 INTERNALDATE "23-Nov-2026 12:00:00 +0000" BODY[HEADER.FIELDS (SUBJECT)] {12}`)
	want := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("got %s", got)
	}
	if !internalDate("* 1 FETCH (UID 5)").IsZero() {
		t.Fatal("missing date was parsed")
	}
}

func TestInternalDateForms(t *testing.T) {
	utc := func(d, h int) time.Time { return time.Date(2026, 1, d, h, 0, 0, 0, time.UTC) }
	tests := []struct {
		name string
		text string
		want time.Time
	}{
		{"two digit day", `* 1 FETCH (UID 5 INTERNALDATE "17-Jan-2026 12:00:00 +0000" FLAGS ())`, utc(17, 12)},
		{"space padded day", `* 1 FETCH (UID 5 INTERNALDATE " 1-Jan-2026 12:00:00 +0000" FLAGS ())`, utc(1, 12)},
		{"unpadded day", `* 1 FETCH (UID 5 INTERNALDATE "1-Jan-2026 12:00:00 +0000")`, utc(1, 12)},
		{"last item", `* 1 FETCH (UID 5 INTERNALDATE "17-Jan-2026 12:00:00 +0000")`, utc(17, 12)},
		{"last item padded", `* 1 FETCH (UID 5 INTERNALDATE " 2-Jan-2026 12:00:00 +0000")`, utc(2, 12)},
		{"zone offset", `* 1 FETCH (INTERNALDATE "17-Jan-2026 14:00:00 +0200")`, utc(17, 12)},
		{"negative zone", `* 1 FETCH (INTERNALDATE " 3-Jan-2026 07:00:00 -0500")`, utc(3, 12)},
		{"lower case key", `* 1 FETCH (internaldate "17-Jan-2026 12:00:00 +0000")`, utc(17, 12)},
		{"nil", `* 1 FETCH (INTERNALDATE NIL)`, time.Time{}},
		{"garbage", `* 1 FETCH (INTERNALDATE "yesterday")`, time.Time{}},
		{"absent", `* 1 FETCH (UID 5)`, time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := internalDate(tt.text); !got.Equal(tt.want) {
				t.Fatalf("got %s want %s", got, tt.want)
			}
		})
	}
}

func TestDateAndFlagsAfterAKeywordWithOtherLetters(t *testing.T) {
	// The capital form of a letter in this keyword is a byte longer.
	text := `* 1 FETCH (UID 5 FLAGS (\Seen fɐvɐritɐ) INTERNALDATE "17-Jan-2026 12:00:00 +0000")`
	if got, want := internalDate(text), time.Date(2026, 1, 17, 12, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("date %s want %s", got, want)
	}
	if got := flagsOf(text); !slices.Equal(got, []string{`\Seen`, "fɐvɐritɐ"}) {
		t.Errorf("flags %q", got)
	}
}

func TestAnswersAreReadByTheirName(t *testing.T) {
	note := item{text: "* OK SEARCH and FETCH (UID 3) and STATUS (UIDVALIDITY 1 UIDNEXT 2) are ready"}
	for _, tc := range []struct {
		line string
		want []int
	}{
		{"* SEARCH 4 7", []int{4, 7}},
		{"* search 4", []int{4}},
		{"* SEARCH", nil},
		{"* SEARCH 0 -1 four 5", []int{5}},
		{"* ESEARCH 4", nil},
	} {
		if got := searchUIDs([]item{note, {text: tc.line}}); !slices.Equal(got, tc.want) {
			t.Errorf("%q: got %v want %v", tc.line, got, tc.want)
		}
	}
	validity, next, err := statusOf([]item{note, {text: "* STATUS INBOX (UIDVALIDITY 4 UIDNEXT 9)"}})
	if err != nil || validity != 4 || next != 9 {
		t.Errorf("status %d %d %v", validity, next, err)
	}
	if _, _, err := statusOf([]item{{text: "* STATUS INBOX (UIDVALIDITY 4 UIDNEXT -9)"}}); err == nil {
		t.Error("a UIDNEXT below 0 was accepted")
	}
	got := fetched([]item{note, {text: "* 1 FETCH (UID 8)"}, {text: "* 2 FETCH (UID)"}, {text: "*"}, {text: ""}})
	if len(got) != 1 || got[8].text == "" {
		t.Errorf("fetched %v", got)
	}
}

// TestAnswerLimits checks that one answer has a limit, and that a search in a large
// mailbox and the largest allowed literal are below it.
func TestAnswerLimits(t *testing.T) {
	run := func(parts ...io.Reader) ([]item, *session, error) {
		s := &session{r: bufio.NewReader(io.MultiReader(parts...)), w: io.Discard}
		items, err := s.command("NOOP")
		return items, s, err
	}
	text := func(s string) io.Reader { return strings.NewReader(s) }
	done := "a001 OK done\r\n"

	uids := strings.Repeat(" 1234567", 1_000_000)
	items, _, err := run(text("* SEARCH"+uids+"\r\n"), text(done))
	if err != nil || len(searchUIDs(items)) != 1_000_000 {
		t.Fatalf("search in a large mailbox: %d items, %v", len(items), err)
	}

	literal := func() io.Reader {
		return io.MultiReader(text("* 1 FETCH (UID 1 BODY[]<0> {"+strconv.Itoa(maxLiteral)+"}\r\n"),
			bytes.NewReader(make([]byte, maxLiteral)), text(")\r\n"))
	}
	items, _, err = run(literal(), text(done))
	if err != nil || len(items) != 1 || len(items[0].literals[0]) != maxLiteral {
		t.Fatalf("largest literal: %d items, %v", len(items), err)
	}

	for name, parts := range map[string][]io.Reader{
		"line":     {text("* OK " + strings.Repeat("a", maxLine) + "\r\n"), text(done)},
		"literals": {literal(), literal(), text(done)},
	} {
		_, s, err := run(parts...)
		if err == nil || !strings.Contains(err.Error(), "limit") {
			t.Fatalf("%s: err %v", name, err)
		}
		if _, err := s.command("LOGOUT"); err == nil {
			t.Fatalf("%s: the connection is still used", name)
		}
	}
}

func TestEachCommandHasItsOwnLimit(t *testing.T) {
	line := "* OK " + strings.Repeat("a", maxLine/2) + "\r\n"
	const commands = 11 // together more than maxAnswer
	var parts []io.Reader
	for i := range commands {
		parts = append(parts, strings.NewReader(line), strings.NewReader(fmt.Sprintf("a%03d OK done\r\n", i+1)))
	}
	s := &session{r: bufio.NewReader(io.MultiReader(parts...)), w: io.Discard}
	for i := range commands {
		if _, err := s.command("NOOP"); err != nil {
			t.Fatalf("command %d: %v", i+1, err)
		}
	}
}

func TestAFaultInsideACallIsAnError(t *testing.T) {
	backend := loginServer(t, func(tag, _ string) string { return tag + " OK\r\n" })
	err := backend.with(context.Background(), "alice", func(*session) error {
		var none []int
		_ = none[len(none)]
		return nil
	})
	checkLoginError(t, err, "internal error", `"alice"`)
}
