// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"bufio"
	"context"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// partial is the <offset.count> range of a partial BODY[] fetch.
var partial = regexp.MustCompile(`BODY\.PEEK\[\]<0\.(\d+)>`)

// getRaw reads message 8 from a fake server that stores raw. When honour is
// true the server sends only the range a partial fetch asks for, as RFC 3501
// requires; when false it sends the whole message. It returns the message and
// the fetch command the server saw.
func getRaw(t *testing.T, raw string, honour bool) (mailbackend.Message, string) {
	t.Helper()
	var mu sync.Mutex
	var fetch string
	addr := listen(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		write := bufio.NewWriter(conn)
		read := bufio.NewReader(conn)
		say(write, "* OK ready\r\n")
		_ = write.Flush()
		var state connState
		for {
			line, err := read.ReadString('\n')
			if err != nil {
				return
			}
			tag, cmd, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
			if refusal := state.step(cmd); refusal != "" {
				say(write, "%s BAD %s\r\n", tag, refusal)
				_ = write.Flush()
				continue
			}
			switch {
			case strings.HasPrefix(cmd, "SELECT"):
				sayOpened(write, tag)
			case strings.HasPrefix(cmd, "LOGIN"):
				say(write, "%s OK\r\n", tag)
			case strings.Contains(cmd, "BODY.PEEK[HEADER]<0."):
				header := "From: Ada <ada@example.com>\r\n\r\n"
				say(write, "* 1 FETCH (UID 8 FLAGS () BODY[HEADER]<0> {%d}\r\n%s)\r\n%s OK\r\n", len(header), header, tag)
			case strings.HasPrefix(cmd, "UID FETCH"):
				mu.Lock()
				fetch = cmd
				mu.Unlock()
				sent, origin := raw, ""
				if m := partial.FindStringSubmatch(cmd); m != nil {
					origin = "<0>"
					if n, _ := strconv.Atoi(m[1]); honour && n < len(sent) {
						sent = sent[:n]
					}
				}
				say(write, "* 1 FETCH (UID 8 BODY[]%s {%d}\r\n%s)\r\n%s OK\r\n", origin, len(sent), sent, tag)
			case strings.HasPrefix(cmd, "LOGOUT"):
				say(write, "* BYE\r\n%s OK\r\n", tag)
				_ = write.Flush()
				return
			default:
				say(write, "%s BAD %s\r\n", tag, cmd)
			}
			_ = write.Flush()
		}
	})
	backend := &Backend{imap: addr, accounts: map[string]Login{"ada": {User: "ada@example.com", Password: "secret"}}}
	message, err := backend.Get(context.Background(), "ada", "4.8")
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	return message, fetch
}

func TestGetCapsTheTextBody(t *testing.T) {
	const limit = mailbackend.MaxTextBytes
	a := func(n int) string { return strings.Repeat("a", n) }
	for _, tc := range []struct {
		name      string
		body      string
		want      string
		truncated bool
	}{
		{name: "under", body: a(limit - 1), want: a(limit - 1)},
		{name: "at", body: a(limit), want: a(limit)},
		{name: "one over", body: a(limit + 1), want: a(limit), truncated: true},
		{name: "far over", body: a(2 * limit), want: a(limit), truncated: true},
		// é is two bytes; the second would be past the limit.
		{name: "two-byte rune at the limit", body: a(limit-1) + "é" + "tail", want: a(limit - 1), truncated: true},
		// 😀 is four bytes; it starts three bytes before the limit.
		{name: "four-byte rune at the limit", body: a(limit-3) + "😀" + "tail", want: a(limit - 3), truncated: true},
		// A rune that ends exactly at the limit is kept.
		{name: "rune ends at the limit", body: a(limit-2) + "é" + "tail", want: a(limit-2) + "é", truncated: true},
	} {
		for _, honour := range []bool{true, false} {
			name := tc.name + "/server honours partial"
			if !honour {
				name = tc.name + "/server sends everything"
			}
			t.Run(name, func(t *testing.T) {
				got, fetch := getRaw(t, "\r\n"+tc.body, honour)
				if want := "BODY.PEEK[]<0." + strconv.Itoa(maxMessageBytes+1) + ">"; !strings.Contains(fetch, want) {
					t.Fatalf("fetch %q does not ask for %s", fetch, want)
				}
				if got.TextTruncated != tc.truncated {
					t.Fatalf("TextTruncated = %v, want %v", got.TextTruncated, tc.truncated)
				}
				if got.Text != tc.want {
					t.Fatalf("text is %d bytes ending %q, want %d bytes ending %q", len(got.Text), tail(got.Text), len(tc.want), tail(tc.want))
				}
				if !utf8.ValidString(got.Text) {
					t.Fatalf("text ends %q, not valid UTF-8", tail(got.Text))
				}
			})
		}
	}
}

// The fake server sends "From: Ada" as the header, whatever the message has, as a server
// does that leaves out a line it cannot read.
func TestGetReadsTheStoredHeaderToo(t *testing.T) {
	for _, tc := range []struct {
		name, header string
		removed      bool
	}{
		{name: "same", header: "From: Ada <ada@example.com>\r\n"},
		{name: "more fields", header: "Received: x\r\nFrom: Ada <ada@example.com>\r\n"},
		{name: "a subject", header: "Subject: other\r\nFrom: Ada <ada@example.com>\r\n", removed: true},
		{name: "colon on the next line", header: "Subject\r\n: other\r\nFrom: Ada <ada@example.com>\r\n", removed: true},
		{name: "vertical tab before the name", header: "\vSubject: other\r\nFrom: Ada <ada@example.com>\r\n", removed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := getRaw(t, tc.header+"\r\nHello\r\nSubject: not a field", true)
			if got.Subject != "" || got.HiddenTextRemoved != tc.removed || !strings.HasPrefix(got.Text, "Hello") {
				t.Fatalf("subject %q text %q removed %v, want removed %v", got.Subject, got.Text, got.HiddenTextRemoved, tc.removed)
			}
		})
	}
}

// The fake server sends "From: Ada" as the header.
func TestGetComparesFromWithTheStoredHeader(t *testing.T) {
	for header, unclear := range map[string]bool{
		"From: Ada <ada@example.com>\r\n":                                       false,
		"From: Bob <bob@example.com>\r\n":                                       true,
		"\vFrom: Bob <bob@example.com>\r\nFrom: Ada <ada@example.com>\r\n":      true,
		" From: Bob <bob@example.com>\r\nFrom: Ada <ada@example.com>\r\n":       true,
		"To: Bob <bob@example.com>\r\nX: y\r\n From: Ada <ada@example.com>\r\n": true,
	} {
		if got, _ := getRaw(t, header+"\r\nHello", true); got.FromUnclear != unclear {
			t.Errorf("%q: unclear %v, want %v", header, got.FromUnclear, unclear)
		}
	}
}

func TestHeaderOf(t *testing.T) {
	long := strings.Repeat("a", maxHeaderBytes)
	for _, tc := range []struct{ raw, want string }{
		{"", ""},
		{"A: b", "A: b"},
		{"A: b\r\n", "A: b\r\n"},
		{"A: b\r\n\r\nc\r\n\r\n", "A: b\r\n\r\n"},
		{"A: b\n\nc", "A: b\n\n"},
		{"A: b\r\n\r\r\nc", "A: b\r\n\r\r\n"},
		{"\r\nc", "\r\n"},
		{long + "bc\r\n\r\n", long + "b"},
	} {
		if got := string(headerOf([]byte(tc.raw))); got != tc.want {
			t.Errorf("%.20q: got %.20q (%d bytes), want %.20q (%d bytes)", tc.raw, got, len(got), tc.want, len(tc.want))
		}
	}
}

func TestCapTextBacksOffAtMostThreeBytes(t *testing.T) {
	// Continuation bytes with no start byte are not UTF-8. The cut still
	// lands within three bytes of the limit.
	body := make([]byte, mailbackend.MaxTextBytes+4)
	for i := range body {
		body[i] = 0x80
	}
	text, cut := capText(body)
	if !cut || len(text) != mailbackend.MaxTextBytes-3 {
		t.Fatalf("cut %v, %d bytes", cut, len(text))
	}
}

func tail(s string) string {
	if len(s) > 8 {
		return s[len(s)-8:]
	}
	return s
}
