// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// replyBackend stores one message, UID 8, and sends what is submitted to sent.
func replyBackend(t *testing.T, header, body string) (backend *Backend, sent chan string) {
	t.Helper()
	sent = make(chan string, 1)
	imapAddr := listen(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		read := bufio.NewReader(conn)
		say(conn, "* OK ready\r\n")
		var state connState
		for {
			line, err := read.ReadString('\n')
			if err != nil {
				return
			}
			tag, cmd, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
			if refusal := state.step(cmd); refusal != "" {
				say(conn, "%s BAD %s\r\n", tag, refusal)
				continue
			}
			date := ""
			if strings.Contains(cmd, "INTERNALDATE") {
				date = ` INTERNALDATE " 4-Dec-2026 13:05:00 +0100"`
			}
			switch {
			case strings.HasPrefix(cmd, "SELECT"):
				say(conn, "%s", opened)
			case strings.Contains(cmd, "BODY.PEEK[HEADER]<0."):
				say(conn, "* 1 FETCH (UID 8 FLAGS ()%s BODY[HEADER]<0> {%d}\r\n%s)\r\n", date, len(header), header)
			case strings.HasPrefix(cmd, "UID SEARCH"):
				say(conn, "* SEARCH 8\r\n")
			case strings.HasPrefix(cmd, "UID FETCH"):
				raw := header + body
				say(conn, "* 1 FETCH (UID 8%s BODY[]<0> {%d}\r\n%s)\r\n", date, len(raw), raw)
			}
			say(conn, "%s OK\r\n", tag)
		}
	})
	smtpAddr := listen(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		read := bufio.NewReader(conn)
		say(conn, "220 ready\r\n")
		for {
			line, err := read.ReadString('\n')
			if err != nil {
				return
			}
			switch verb, _, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " "); verb {
			case "EHLO":
				say(conn, "250-localhost\r\n250 AUTH PLAIN\r\n")
			case "AUTH":
				say(conn, "235 ok\r\n")
			case "DATA":
				say(conn, "354 go\r\n")
				var data strings.Builder
				for {
					part, err := read.ReadString('\n')
					if err != nil {
						return
					}
					if part == ".\r\n" {
						break
					}
					data.WriteString(part)
				}
				sent <- data.String()
				say(conn, "250 ok\r\n")
			default:
				say(conn, "250 ok\r\n")
			}
		}
	})
	return &Backend{imap: imapAddr, smtp: smtpAddr, accounts: ada}, sent
}

func getStored(t *testing.T, header, body string) mailbackend.Message {
	t.Helper()
	backend, _ := replyBackend(t, header, body)
	message, err := backend.Get(context.Background(), "ada", "4.8")
	if err != nil {
		t.Fatal(err)
	}
	return message
}

// replyTo replies through the service to a message with this header, and
// returns the bytes the SMTP server got.
func replyTo(t *testing.T, header string) string {
	t.Helper()
	backend, sent := replyBackend(t, header, "body\r\n")
	_, err := service.New(backend).Reply(context.Background(), service.Caller{Operator: true}, "ada", "4.8", mailbackend.Outbound{Body: "text"}, "")
	if err != nil {
		t.Fatal(err)
	}
	return <-sent
}

func TestReplyToAListedMessage(t *testing.T) {
	backend, sent := replyBackend(t, "From: bob@example.com\r\nSubject: hello\r\n\r\n", "body\r\n")
	messages, _, err := backend.List(context.Background(), "ada", mailbackend.Page{})
	if err != nil || len(messages) != 1 || messages[0].ID != "4.8" {
		t.Fatalf("messages %+v, err %v", messages, err)
	}
	_, err = service.New(backend).Reply(context.Background(), service.Caller{Operator: true}, "ada", messages[0].ID, mailbackend.Outbound{Body: "text"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if raw := <-sent; !strings.Contains(raw, "To: bob@example.com\r\n") {
		t.Errorf("sent %q", raw)
	}
}

func checkLines(t *testing.T, raw string) {
	t.Helper()
	for line := range strings.SplitSeq(raw, "\r\n") {
		if len(line) > 998 {
			t.Fatalf("a line of %d characters: %.80q", len(line), line)
		}
		if strings.ContainsAny(line, "\r\n") {
			t.Fatalf("a bare line break in %q", line)
		}
	}
}

// parseSent reads raw as a mail app does, after checking its line lengths.
func parseSent(t *testing.T, raw string) (header mail.Header, subject string) {
	t.Helper()
	checkLines(t, raw)
	message, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if encoding := message.Header.Get("Content-Transfer-Encoding"); encoding != "quoted-printable" {
		t.Fatalf("encoding %q", encoding)
	}
	if body, err := io.ReadAll(quotedprintable.NewReader(message.Body)); err != nil || strings.TrimSpace(string(body)) != "text" {
		t.Fatalf("body %q err %v", body, err)
	}
	subject, err = new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if err != nil {
		t.Fatal(err)
	}
	return message.Header, subject
}

func equal(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s %q, want %q", what, got, want)
	}
}

func TestGetReturnsTheThreadingHeaders(t *testing.T) {
	got := getStored(t, "From: Bob <bob@example.com>\r\nSubject: =?utf-8?Q?bl=C3=A5?=\r\n there\r\n"+
		"Message-ID:\r\n <m@example.com>\r\nIn-Reply-To: <c@example.com>\r\n"+
		"References: <a@example.com>\r\n <b@example.com>\r\n\t<c@example.com>\r\n\r\n", "body")
	if got.Subject != "blå there" || got.HiddenTextRemoved {
		t.Errorf("subject %q removed %v", got.Subject, got.HiddenTextRemoved)
	}
	equal(t, "messageId", got.MessageID, []string{"m@example.com"})
	equal(t, "inReplyTo", got.InReplyTo, []string{"c@example.com"})
	equal(t, "references", got.References, []string{"a@example.com", "b@example.com", "c@example.com"})
	if want := time.Date(2026, 12, 4, 12, 5, 0, 0, time.UTC); !got.ReceivedAt.Equal(want) {
		t.Errorf("receivedAt %v, want %v", got.ReceivedAt, want)
	}
}

func TestGetReadsFromAndReplyTo(t *testing.T) {
	const ada, long = "Ada <ada@example.com>", "The Customer Service Team of Example Limited"
	for _, tc := range []struct {
		name, header, from, replyTo string
		unclear                     bool
	}{
		{name: "one line", header: "From: " + ada + "\r\n", from: ada},
		{name: "folded with a space", header: "From: " + long + "\r\n <ada@example.com>\r\n", from: long + " <ada@example.com>"},
		{name: "folded with a tab", header: "From:\r\n\t" + ada + "\r\n", from: ada},
		{name: "lower case", header: "from: " + ada + "\r\n", from: ada},
		{name: "folded Reply-To", header: "From: " + ada + "\r\nReply-To: help@example.com,\r\n team@example.com\r\n", from: ada, replyTo: "help@example.com, team@example.com"},
		{name: "mbox line first", header: "From ada@example.com Fri Dec  4 13:05:00 2026\r\nFrom: " + ada + "\r\n", from: ada},
		{name: "two From fields", header: "From: " + ada + "\r\nFrom: Bob <bob@example.com>\r\n", from: ada, unclear: true},
		{name: "second name with spaces", header: "From: " + ada + "\r\nFrom : Bob <bob@example.com>\r\n", from: ada, unclear: true},
		{name: "colon on the next line", header: "From: " + ada + "\r\nFrom\r\n: Bob <bob@example.com>\r\n", from: ada, unclear: true},
		{name: "after a bare CR", header: "From: " + ada + "\r\nTo: team@example.com\rFrom: Bob <bob@example.com>\r\n", from: ada, unclear: true},
		{name: "no From field", header: "To: " + ada + "\r\n", unclear: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := getStored(t, tc.header+"\r\n", "From: Eve <eve@example.com>\r\n")
			if got.From != tc.from || got.ReplyTo != tc.replyTo || got.FromUnclear != tc.unclear {
				t.Errorf("from %q replyTo %q unclear %v", got.From, got.ReplyTo, got.FromUnclear)
			}
		})
	}
}

// Only the start of a very long header is read, and only its whole lines.
func TestGetReadsTheStartOfALongHeader(t *testing.T) {
	const from = "From: Ada <ada@example.com>\r\n"
	fill := func(n int) string { return "X-A: " + strings.Repeat("a", n-len("X-A: \r\n")) + "\r\n" }
	got := getStored(t, from+"Subject: Lunch\r\n"+fill(1<<16)+"Reply-To: help@example.com\r\n\r\n", "body")
	if got.From == "" || got.ReplyTo == "" || got.FromUnclear || got.HiddenTextRemoved {
		t.Errorf("below the limit: from %q replyTo %q unclear %v removed %v", got.From, got.ReplyTo, got.FromUnclear, got.HiddenTextRemoved)
	}
	// The limit is in the address.
	start := from + "Subject: Lunch\r\n"
	start += fill(maxHeaderBytes - len(start) - len("Reply-To: help@exa"))
	got = getStored(t, start+"Reply-To: help@example.com\r\n\r\n", "body")
	if got.From == "" || got.Subject != "Lunch" || got.ReplyTo != "" || !got.FromUnclear || !got.HiddenTextRemoved {
		t.Errorf("over the limit: from %q subject %q replyTo %q unclear %v removed %v", got.From, got.Subject, got.ReplyTo, got.FromUnclear, got.HiddenTextRemoved)
	}
}

func TestReplyToALongSubject(t *testing.T) {
	for _, letter := range []string{"a", "å", "日"} {
		_, subject := parseSent(t, replyTo(t, "From: bob@example.com\r\nSubject: "+strings.Repeat(letter, 5000)+"\r\n\r\n"))
		if want := "Re: " + strings.Repeat(letter, maxSubject); subject != want {
			t.Errorf("%s: subject of %d bytes, want %d", letter, len(subject), len(want))
		}
	}
}

func TestReplyGoesToAFromFieldOnTwoLines(t *testing.T) {
	raw := replyTo(t, "From: The Customer Service Team of Example Limited\r\n <ada@example.com>\r\nSubject: Lunch\r\n\r\n")
	if !strings.Contains(raw, "\r\nTo: ada@example.com\r\n") {
		t.Errorf("sent %q", raw)
	}
}

func TestReplyKeepsTheSubjectAndTheThread(t *testing.T) {
	const from = "From: Bob <bob@example.com>\r\nSubject: Lunch\r\nMessage-ID: <m@example.com>\r\n"
	for _, tc := range []struct{ name, header, references string }{
		{"first message", from + "\r\n", "<m@example.com>"},
		{"later message", from + "References: <a@example.com>\r\n <b@example.com>\r\n\r\n", "<a@example.com> <b@example.com> <m@example.com>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := replyTo(t, tc.header)
			for _, line := range []string{"Subject: Re: Lunch", "In-Reply-To: <m@example.com>", "References: " + tc.references} {
				if !strings.Contains(raw, "\r\n"+line+"\r\n") {
					t.Errorf("no line %q in %q", line, raw)
				}
			}
			parseSent(t, raw)
		})
	}
}

func TestGetFlagsWhatTheSubjectHides(t *testing.T) {
	const page = "MIME-Version: 1.0\r\nContent-Type: text/html\r\n"
	for _, tc := range []struct {
		name, header, body, subject string
		removed                     bool
	}{
		{"nothing hidden", "Subject: one\r\n\r\n", "body", "one", false},
		{"two subjects", "Subject: one\r\nSubject: two\r\n\r\n", "body", "one", true},
		{"hidden character", "Subject: o" + zw + "ne\r\n\r\n", "body", "one", true},
		{"hidden text in the body only", "Subject: one\r\n" + page + "\r\n", `<p>body</p><p style="display:none">x</p>`, "one", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := getStored(t, tc.header, tc.body)
			if got.Subject != tc.subject || got.HiddenTextRemoved != tc.removed || strings.TrimSpace(got.Text) != "body" {
				t.Errorf("subject %q removed %v text %q", got.Subject, got.HiddenTextRemoved, got.Text)
			}
		})
	}
}

func TestMessageIDsThatAreNotWellFormed(t *testing.T) {
	long := strings.Repeat("a", 2000) + "@example.com"
	for _, tc := range []struct {
		name, field string
		want        []string
	}{
		{"no brackets", "Message-ID: m@example.com\r\n", nil},
		{"empty", "Message-ID: <>\r\n", nil},
		{"not closed", "Message-ID: <m@example.com\r\n", nil},
		{"space", "Message-ID: <m @example.com>\r\n", nil},
		{"line break", "Message-ID: <m@exa\r\n mple.com>\r\n", nil},
		{"bare CR", "Message-ID: <m@example.com\rBcc: eve@example.com>\r\n", nil},
		{"control character", "Message-ID: <m\x00@example.com>\r\n", nil},
		{"bracket inside", "Message-ID: <a<m@example.com>>\r\n", nil},
		{"not ASCII", "Message-ID: <må@example.com>\r\n", nil},
		{"too long", "Message-ID: <" + long + ">\r\n", nil},
		{"two ids", "Message-ID: <m@example.com> <n@example.com>\r\n", []string{"m@example.com"}},
		{"two fields", "Message-ID: <m@example.com>\r\nMessage-ID: <n@example.com>\r\n", []string{"m@example.com"}},
		{"broken field, then a good one", "Message-ID: m\r\nMessage-ID: <n@example.com>\r\n", []string{"n@example.com"}},
		{"comment", "Message-ID: (not (nested) \\) <a@example.com> this) <m@example.com> (or <b@example.com>)\r\n", []string{"m@example.com"}},
		{"parentheses in the id", "Message-ID: <m(1@example.com>\r\n", []string{"m(1@example.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := "From: bob@example.com\r\nSubject: Lunch\r\n" + tc.field + "\r\n"
			equal(t, "messageId", getStored(t, header, "body").MessageID, tc.want)
			sent, _ := parseSent(t, replyTo(t, header))
			want := ""
			if tc.want != nil {
				want = "<" + tc.want[0] + ">"
			}
			if sent.Get("In-Reply-To") != want || sent.Get("References") != want || sent.Get("Bcc") != "" {
				t.Errorf("sent header %q", sent)
			}
			if _, there := sent["References"]; there != (want != "") {
				t.Errorf("sent an empty field: %q", sent)
			}
		})
	}
}

func TestLongReferencesAreCappedAndFolded(t *testing.T) {
	var ids []string
	for i := range 60 {
		ids = append(ids, fmt.Sprintf("id-%02d.%s@example.com", i, strings.Repeat("x", 30)))
	}
	header := "From: bob@example.com\r\nSubject: Lunch\r\nMessage-ID: <m@example.com>\r\nReferences: <" + strings.Join(ids, ">\r\n <") + ">\r\n\r\n"
	equal(t, "references", getStored(t, header, "body").References, append(ids[:1:1], ids[11:]...))

	raw := replyTo(t, header)
	for line := range strings.SplitSeq(raw, "\r\n") {
		if len(line) > 78 {
			t.Errorf("a line of %d characters: %q", len(line), line)
		}
	}
	sent, _ := parseSent(t, raw)
	want := "<" + strings.Join(append(append(ids[:1:1], ids[12:]...), "m@example.com"), "> <") + ">"
	if got := sent.Get("References"); got != want {
		t.Errorf("references %q, want %q", got, want)
	}
}

func TestSentIDsHoldNothingElse(t *testing.T) {
	ids := []string{
		"a@example.com", "<b@example.com>", "", "<>", "c@example.com\r\nBcc: eve@example.com", "d@example.com> <e@example.com",
		"<f@example.com", "g @example.com", strings.Repeat("h", 1000),
	}
	raw := string(messageBytes(mailbackend.Outbound{To: "bob@example.com", Body: "text", InReplyTo: ids, References: ids}, "ada@example.com"))
	sent, _ := parseSent(t, raw)
	for _, name := range []string{"In-Reply-To", "References"} {
		if got := sent.Get(name); got != "<a@example.com> <b@example.com>" {
			t.Errorf("%s %q", name, got)
		}
	}
	if sent.Get("Bcc") != "" {
		t.Errorf("sent header %q", sent)
	}
}

func TestSentSubjectReadsBack(t *testing.T) {
	for _, tc := range []struct {
		name, subject string
		plain         bool // written as it is
	}{
		{"ASCII", "Lunch  at = 12?", true},
		{"longest ASCII line", strings.Repeat("a", 998-len("Subject: ")), true},
		{"one character longer", strings.Repeat("a", 999-len("Subject: ")), false},
		{"long, with spaces", strings.Repeat("a  b ", 500) + "c", false},
		{"not ASCII", "blåbær og 日本 😀", false},
		{"long, not ASCII", strings.Repeat("blåbær 日本 ", 300) + "c", false},
		{"looks like an encoded word", "=?utf-8?Q?bl=C3=A5?=", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := string(messageBytes(mailbackend.Outbound{To: "bob@example.com", Subject: tc.subject, Body: "text"}, "ada@example.com"))
			if _, got := parseSent(t, raw); got != tc.subject {
				t.Errorf("subject %q, want %q", got, tc.subject)
			}
			if got := strings.Contains(raw, "\r\nSubject: "+tc.subject+"\r\n"); got != tc.plain {
				t.Errorf("written as it is: %v, want %v", got, tc.plain)
			}
		})
	}
	raw := string(messageBytes(mailbackend.Outbound{To: "bob@example.com", Subject: "blå\r\nBcc: eve@example.com", Body: "text"}, "ada@example.com"))
	if sent, subject := parseSent(t, raw); subject != "blåBcc: eve@example.com" || sent.Get("Bcc") != "" {
		t.Errorf("subject %q header %q", subject, sent)
	}
}

func TestReplyRepeatsASubjectThatIsNotASCII(t *testing.T) {
	raw := replyTo(t, "From: bob@example.com\r\nSubject: =?iso-8859-1?Q?bl=E5b=E6r?=\r\n\r\n")
	if _, subject := parseSent(t, raw); subject != "Re: blåbær" {
		t.Errorf("subject %q", subject)
	}
}

// TestSentTextReadsBack checks that the text of a sent message arrives as it was given,
// with lines a mail server accepts, alone and next to an attachment.
func TestSentTextReadsBack(t *testing.T) {
	for name, text := range map[string]string{
		"one line":        "Hello",
		"empty":           "",
		"lines":           "Hi Bob\n\n.\nFrom here = there  \n-- \nAda\n",
		"not ASCII":       "Rødgrød med fløde, 日本 😀",
		"long line":       strings.Repeat("blåbær ", 1000),
		"lines of dashes": "--\n--next--\n-----\n",
	} {
		t.Run(name, func(t *testing.T) {
			msg := mailbackend.Outbound{To: "bob@example.com", Body: text}
			read := func(what string, from io.Reader) {
				t.Helper()
				raw, err := io.ReadAll(quotedprintable.NewReader(from))
				got := strings.ReplaceAll(string(raw), "\r\n", "\n")
				if err != nil || strings.TrimRight(got, "\n") != strings.TrimRight(text, "\n") {
					t.Errorf("%s: text %.200q err %v", what, got, err)
				}
			}
			raw := string(messageBytes(msg, "ada@example.com"))
			checkLines(t, raw)
			alone, err := mail.ReadMessage(strings.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			read("alone", alone.Body)

			msg.Attachments = []mailbackend.File{{Name: "note.txt", Type: "text/plain", Data: []byte("file")}}
			raw = string(messageBytes(msg, "ada@example.com"))
			checkLines(t, raw)
			parts := sentParts(t, raw)
			if len(parts) != 2 || parts[1].name != "note.txt" || parts[1].data != "ZmlsZQ==" {
				t.Fatalf("parts %+v", parts)
			}
			read("with a file", strings.NewReader(parts[0].data))
		})
	}
}

func TestEachMessageHasItsOwnBoundary(t *testing.T) {
	msg := mailbackend.Outbound{To: "bob@example.com", Body: "text", Attachments: []mailbackend.File{{Name: "a.txt"}}}
	seen := map[string]bool{}
	for range 3 {
		message, err := mail.ReadMessage(strings.NewReader(string(messageBytes(msg, "ada@example.com"))))
		if err != nil {
			t.Fatal(err)
		}
		_, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
		if err != nil || len(params["boundary"]) < 20 || seen[params["boundary"]] {
			t.Fatalf("boundary %q err %v", params["boundary"], err)
		}
		seen[params["boundary"]] = true
	}
}

func TestAttachmentNameAndTypeReadBack(t *testing.T) {
	for _, tc := range []struct{ name, kind, wantName, wantKind string }{
		{"note.txt", "text/plain", "note.txt", "text/plain"},
		{"note.txt", "", "note.txt", "application/octet-stream"},
		{"note.txt", "text/plain; charset=utf-8", "note.txt", "text/plain; charset=utf-8"},
		{"blåbær; 2026.pdf", "application/pdf", "blåbær; 2026.pdf", "application/pdf"},
		{`the "last" one.txt`, "Text/Plain", `the "last" one.txt`, "text/plain"},
		{"a\r\nb.txt", "text/plain", "ab.txt", "text/plain"},
		{"note.txt", "a text file", "note.txt", "application/octet-stream"},
		{"note.txt", "pdf", "note.txt", "application/octet-stream"},
		{"note.txt", "text/plain; charset", "note.txt", "text/plain"},
		{"my file.pdf", "Application/PDF; name=my file.pdf", "my file.pdf", "application/pdf"},
		{"a.png", "image/png; name=blåbær.png", "a.png", "image/png"},
		{"note.txt", "text/plain; charset=utf-8; charset=us-ascii", "note.txt", "text/plain"},
		{"note.txt", "a text file; charset", "note.txt", "application/octet-stream"},
		{"note.txt", "pdf; name=my file.pdf", "note.txt", "application/octet-stream"},
		{"note.txt", "; charset=utf-8", "note.txt", "application/octet-stream"},
	} {
		raw := string(messageBytes(mailbackend.Outbound{
			To: "bob@example.com", Body: "text", Attachments: []mailbackend.File{{Name: tc.name, Type: tc.kind, Data: []byte("file")}},
		}, "ada@example.com"))
		checkLines(t, raw)
		parts := sentParts(t, raw)
		if len(parts) != 2 || parts[1].name != tc.wantName || parts[1].kind != tc.wantKind {
			t.Errorf("%q %q: parts %+v", tc.name, tc.kind, parts)
		}
	}
}

func TestDeliverTakesOneAddress(t *testing.T) {
	for to, want := range map[string]bool{
		"bob@example.com":                  true,
		"bob":                              true,
		"blåbær@example.com":               true,
		`"bob jones"@example.com`:          true,
		"bob@example.com, eve@example.com": false,
		"Bob <bob@example.com>":            false,
		"bob@example.com (work)":           false,
	} {
		backend, sent := replyBackend(t, "", "")
		_, err := backend.Deliver(context.Background(), mailbackend.Outbound{AccountID: "ada", To: to, Body: "text"})
		if want != (err == nil) || !want && !errors.Is(err, mailbackend.ErrInvalid) {
			t.Errorf("%q: err %v", to, err)
		}
		if len(sent) == 1 != want {
			t.Errorf("%q: %d messages sent", to, len(sent))
		}
	}
}

type sentPart struct{ kind, name, data string }

// sentParts returns the parts of a message with an attachment, not decoded.
func sentParts(t *testing.T, raw string) []sentPart {
	t.Helper()
	message, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	var out []sentPart
	reader := multipart.NewReader(message.Body, params["boundary"])
	for {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		_, params, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		out = append(out, sentPart{kind: part.Header.Get("Content-Type"), name: params["filename"], data: string(data)})
	}
}

func TestGetReturnsToAndCcAndNeverBcc(t *testing.T) {
	header := "From: eve@example.com\r\nTo: \"Bo, B\" <bob@example.com>,\r\n ada@example.com\r\nCc: carol@example.com\r\nBcc: secret@example.com\r\nSubject: hi\r\n"
	got := getStored(t, header+"\r\n", "hello")
	if !slices.Equal(got.To, []string{"bob@example.com", "ada@example.com"}) || !slices.Equal(got.Cc, []string{"carol@example.com"}) || got.RecipientsIncomplete {
		t.Errorf("to %q, cc %q, incomplete %v", got.To, got.Cc, got.RecipientsIncomplete)
	}
	if text, _ := json.Marshal(got); strings.Contains(string(text), "secret") {
		t.Errorf("the bcc address is in the answer: %s", text)
	}
	// What comes after the part of a long header that is read can be a Cc field.
	got = getStored(t, header+"X-A: "+strings.Repeat("a", maxHeaderBytes)+"\r\nCc: dan@example.com\r\n\r\n", "hello")
	if len(got.To) != 2 || !got.RecipientsIncomplete {
		t.Errorf("to %q, incomplete %v, want two and true", got.To, got.RecipientsIncomplete)
	}
	// So can what comes after a line that is no field.
	for _, line := range []string{"no field\r\n", "\r\r\n"} {
		got = getStored(t, header+line+"Cc: dan@example.com\r\n\r\n", "hello")
		if len(got.To) != 2 || len(got.Cc) != 1 || !got.RecipientsIncomplete {
			t.Errorf("%q: to %q, cc %q, incomplete %v, want two, one and true", line, got.To, got.Cc, got.RecipientsIncomplete)
		}
	}
}
