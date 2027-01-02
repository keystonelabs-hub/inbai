// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// zw is a zero-width space: a character that draws nothing.
const zw = "\u200b"

// styled shows "Hello" and hides "aside".
const styled = `<style>.x{display:none}</style><p>Hello</p><p class="x">aside</p>`

// crlf turns the line breaks of a message written in a test into those of mail.
func crlf(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }

// leaf is one part: its Content-Type, further header lines, and a body.
func leaf(contentType, body string, fields ...string) string {
	header := ""
	if contentType != "" {
		header = "Content-Type: " + contentType + "\n"
	}
	for _, field := range fields {
		header += field + "\n"
	}
	return header + "\n" + body
}

// multi is a multipart with its parts. Each boundary is used once in a message.
func multi(kind, boundary string, parts ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Content-Type: multipart/%s; boundary=\"%s\"\n\n", kind, boundary)
	for _, part := range parts {
		fmt.Fprintf(&b, "--%s\n%s\n", boundary, part)
	}
	fmt.Fprintf(&b, "--%s--\n", boundary)
	return b.String()
}

type textCase struct {
	name      string
	raw       string
	want      string
	removed   bool
	truncated bool
}

func checkTexts(t *testing.T, limit int, cases []textCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text, truncated, removed := messageText([]byte(crlf(tc.raw)), limit)
			if text != tc.want {
				t.Errorf("text %s, want %s", short(text), short(tc.want))
			}
			if removed != tc.removed || truncated != tc.truncated {
				t.Errorf("removed %v truncated %v, want %v %v", removed, truncated, tc.removed, tc.truncated)
			}
		})
	}
}

func short(s string) string {
	if len(s) > 200 {
		return fmt.Sprintf("%d bytes %q...%q", len(s), s[:50], s[len(s)-50:])
	}
	return fmt.Sprintf("%q", s)
}

func TestOrdinaryMailKeepsItsText(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	html := func(body string) string { return leaf("text/html; charset=utf-8", body) }
	plain := func(body string) string { return leaf("text/plain; charset=utf-8", body) }
	checkTexts(t, maxMessageBytes, []textCase{
		{name: "no content type", raw: "Subject: hi\n\nHello\nthere\n", want: "Hello\nthere\n"},
		{name: "plain", raw: plain("Hello 1 < 2 <b>x</b>\n"), want: "Hello 1 < 2 <b>x</b>\n"},
		{name: "empty body", raw: plain("")},
		{name: "header only", raw: "Subject: hi\n"},
		{name: "empty message", raw: ""},
		{name: "plain that names a boundary", raw: plain("--b\nHello\n--b--\n"), want: "--b\nHello\n--b--\n"},
		{name: "reply with quote", raw: plain("Yes.\n\nOn Monday Ada wrote:\n> Lunch?\n> -- \n> Ada\n"), want: "Yes.\n\nOn Monday Ada wrote:\n> Lunch?\n> -- \n> Ada\n"},
		{name: "signature", raw: multi("mixed", "b", plain("Hello\n-- \nAda\n--\nExample Ltd")), want: "Hello\n-- \nAda\n--\nExample Ltd"},
		{name: "html", raw: html("<p>Hello</p>"), want: "Hello"},
		{name: "html in alternative", raw: multi("alternative", "b", plain("other"), html("<p>Hello</p>")), want: "Hello"},
		{name: "html reply with quote", raw: html("<p>Yes.</p><blockquote>Lunch?</blockquote>"), want: "Yes.\n\nLunch?"},
		{name: "html with inline image", raw: multi("related", "b", html(`<p>Hello</p><img src="cid:i">`),
			leaf("image/png; name=i.png", b64([]byte("png")), "Content-Transfer-Encoding: base64", "Content-ID: <i>", "Content-Disposition: inline; filename=i.png")), want: "Hello"},
		{name: "related names its first part", raw: strings.Replace(multi("related", "b", leaf("text/html", "<p>Hello</p>", "Content-ID: <r>")), "related;", `related; start="<r>";`, 1), want: "Hello"},
		{name: "nested, with an attachment", raw: multi("mixed", "a",
			multi("related", "b",
				multi("alternative", "c", plain("other"), html("<p>Hello</p>")),
				leaf("image/png", "png", "Content-ID: <i>")),
			leaf("application/pdf; name=a.pdf", "pdf", "Content-Disposition: attachment; filename=a.pdf")), want: "Hello"},
		{name: "forwarded", raw: multi("mixed", "b", plain("See below."), leaf("message/rfc822", multi("mixed", "n", plain("inner")))), want: "See below."},
		{name: "forwarded in the text", raw: plain("Look.\n\n---------- Forwarded message ----------\nFrom: Ada\n\nHello\n"), want: "Look.\n\n---------- Forwarded message ----------\nFrom: Ada\n\nHello\n"},
		{name: "missing closing boundary", raw: "Content-Type: multipart/mixed; boundary=b\n\n--b\n" + plain("Hello\n"), want: "Hello\n"},
		{name: "missing closing boundaries", raw: "Content-Type: multipart/mixed; boundary=a\n\n--a\nContent-Type: multipart/alternative; boundary=b\n\n--b\n" +
			plain("other") + "\n--b\n" + html("<p>Hello</p>\n"), want: "Hello"},
		{name: "inner closing boundary missing at the end", raw: "Content-Type: multipart/mixed; boundary=a\n\n--a\nContent-Type: multipart/alternative; boundary=b\n\n--b\n" +
			html("<p>Hello</p>") + "\n--a--\n\n", want: "Hello"},
		{name: "text around the parts", raw: "Content-Type: multipart/mixed; boundary=b\n\nThis is a MIME message.\n--b\n\nHello\n--b--\nbye\n", want: "Hello"},
		{name: "white space after the boundary", raw: "Content-Type: multipart/mixed; boundary=b\n\n--b \t\n\nHello\n--b-- \n", want: "Hello"},
		{name: "digest", raw: multi("digest", "b", "\nSubject: one\n\nHello")},
		{name: "calendar after the text", raw: multi("alternative", "b", plain("Hello"), leaf("text/calendar", "BEGIN:VCALENDAR")), want: "Hello"},
		{name: "plain, image, plain", raw: multi("mixed", "b", plain("one\n"), leaf("image/png", "png"), plain("two\n")), want: "one\n\ntwo\n"},
		{name: "plain footer after html", raw: multi("mixed", "b", html("<p>Hello</p>"), plain("-- \nlist")), want: "Hello\n\n-- \nlist"},
		{name: "folded content type", raw: "Content-Type:\n multipart/mixed;\n\tboundary=\"b\"\n\n--b\n\nHello\n--b--\n", want: "Hello"},
		{name: "names in any case", raw: "CONTENT-TYPE: TEXT/HTML\ncontent-transfer-encoding: BASE64\n\n" + b64([]byte("<p>Hello</p>")), want: "Hello"},
		{name: "unquoted type parameter", raw: strings.Replace(multi("related", "b", html("<p>Hello</p>")), "related;", "related; type=text/html;", 1), want: "Hello"},
		{name: "comment in the content type", raw: leaf("text/html; charset=us-ascii (English)", "<p>Hello</p>"), want: "Hello"},
		{name: "attachment without a usable type", raw: multi("mixed", "b", html("<p>Hello</p>"), leaf("pdf", "x", "Content-Disposition: attachment; filename=a.pdf")), want: "Hello"},
		{name: "attachment with an unknown encoding", raw: multi("mixed", "b", html("<p>Hello</p>"), leaf("application/x", "x", "Content-Transfer-Encoding: x-uuencode")), want: "Hello"},
		{name: "unquoted boundary with an equals sign", raw: "Content-Type: multipart/mixed; boundary=----=_Part_1\n\n------=_Part_1\n\nHello\n------=_Part_1--\n", want: "Hello", removed: true},
		{name: "unquoted boundary with an equals sign, forwarded", raw: "Content-Type: multipart/mixed; boundary=----=_Part_1\n\n------=_Part_1\n\n---------- Forwarded message\n-----\n--\n------=_Part_1--\n", want: "---------- Forwarded message\n-----\n--", removed: true},
		{name: "quoted boundary with an equals sign, malformed type", raw: strings.Replace(multi("related", "a=b", plain("--a\nHello")), "related;", "related; type=text/html;", 1), want: "--a\nHello"},
		{name: "nested unquoted boundaries with an equals sign", raw: "Content-Type: multipart/mixed; boundary=M=1\n\n--M=1\nContent-Type: multipart/mixed; boundary=M=2\n\n--M=2\n\nHello\n--M=2--\n--M=1--\n", want: "Hello", removed: true},
		{name: "unquoted boundary with an equals sign in a part", raw: multi("mixed", "b", plain("Lunch?\n"), "Content-Type: multipart/mixed; boundary=M=1\n\n--M=1\n\nHello\n--M=1--\n"), want: "Lunch?\n\nHello", removed: true},
		{name: "quoted boundary with an equals sign", raw: multi("mixed", "a=b", plain("--a\nHello")), want: "--a\nHello"},
		{name: "same content type twice", raw: "Content-Type: text/html\n" + leaf("text/html", "<p>Hello</p>"), want: "Hello"},
		{name: "malformed line in an attachment", raw: multi("mixed", "b", html("<p>Hello</p>"), leaf("application/pdf;\nname=a.pdf", "x")), want: "Hello"},
		{name: "white space line before the content type", raw: "Subject: hi\n \n" + html("<p>Hello</p>"), want: "Hello"},
		{name: "calendar only", raw: leaf("text/calendar", "BEGIN:VCALENDAR")},
	})

	t.Run("LF line breaks", func(t *testing.T) {
		raw := multi("alternative", "b", plain("other"), html("<p>Hello</p>"))
		if text, truncated, removed := messageText([]byte(raw), maxMessageBytes); text != "Hello" || truncated || removed {
			t.Errorf("%q %v %v", text, truncated, removed)
		}
	})
}

func TestStyledTextIsLeftOut(t *testing.T) {
	html := leaf("text/html; charset=utf-8", styled)
	plain := leaf("text/plain", "other")
	encoded := base64.StdEncoding.EncodeToString([]byte(styled))
	checkTexts(t, maxMessageBytes, []textCase{
		{name: "html only", raw: html, want: "Hello", removed: true},
		{name: "alternative", raw: multi("alternative", "b", plain, html), want: "Hello", removed: true},
		{name: "style sheet that is not read", raw: leaf("text/html", "<link rel=stylesheet href='cid:sheet'><p>Hello</p>"), want: "Hello", removed: true},
		{name: "style sheet of a web server", raw: leaf("text/html", "<link rel=stylesheet href='https://x.example/a.css'><p>Hello</p>"), want: "Hello"},
		{name: "nested", raw: multi("mixed", "a", multi("related", "b", multi("alternative", "c", plain, html), leaf("image/png", "x"))), want: "Hello", removed: true},
		{name: "related in alternative", raw: multi("alternative", "a", plain, multi("related", "b", html, leaf("image/png", "x"))), want: "Hello", removed: true},
		{name: "base64", raw: leaf("text/html", encoded[:40]+"\n"+encoded[40:], "Content-Transfer-Encoding: base64"), want: "Hello", removed: true},
		{name: "quoted-printable", raw: leaf("text/html", strings.ReplaceAll(strings.ReplaceAll(styled, "=", "=3D"), "Hello", "Hel=\nlo"), "Content-Transfer-Encoding: quoted-printable"), want: "Hello", removed: true},
		{name: "malformed line before the content type", raw: "Subject: hi\nnot a field\n" + html, want: "Hello", removed: true},
		{name: "malformed line in a part", raw: multi("mixed", "b", "not a field\n"+html), want: "Hello", removed: true},
		{name: "space before the colon", raw: "Content-Type : text/html\n\n" + styled, want: "Hello", removed: true},
		{name: "style in the other part", raw: multi("mixed", "b", leaf("text/html", `<p>Hello</p><p class="x">aside</p>`), leaf("text/html", `<style>.x{display:none}</style><p>there</p>`)), want: "Hello\n\nthere", removed: true},
		{name: "characters that draw nothing", raw: leaf("text/plain; charset=utf-8", "Hel"+zw+"lo"), want: "Hello", removed: true},
	})
}

// The expected results are what visibleBody in package stalwart gives for the
// same message as a JMAP body. See hidden_test.go there.
func TestShownPartsAreThoseOfTheStalwartBackend(t *testing.T) {
	html, html2 := leaf("text/html", "<p>one</p>"), leaf("text/html", "<p>two</p>")
	plain := leaf("text/plain", "three")
	attached := "Content-Disposition: attachment"
	checkTexts(t, maxMessageBytes, []textCase{
		{name: "alternative of plain and html", raw: multi("alternative", "b", plain, html), want: "one"},
		{name: "alternative of html and plain", raw: multi("alternative", "b", html, plain), removed: true},
		{name: "alternative of html and attached plain", raw: multi("alternative", "b", html, leaf("text/plain", "three", attached)), want: "one"},
		{name: "alternative of two html parts", raw: multi("alternative", "b", html, html2), want: "two", removed: true},
		{name: "alternative of two plain parts", raw: multi("alternative", "b", leaf("text/plain", "four"), plain), want: "three", removed: true},
		{name: "alternative of html and nested plain", raw: multi("alternative", "a", html, multi("mixed", "b", plain)), removed: true},
		{name: "style of an earlier alternative", raw: multi("alternative", "b", leaf("text/html", "<style>.x{display:none}</style>"), leaf("text/html", `<p>two</p><p class="x">aside</p>`)), want: "two", removed: true},
		{name: "mixed html and plain", raw: multi("mixed", "b", html, plain), want: "one\n\nthree"},
		{name: "mixed plain, image, html, plain", raw: multi("mixed", "b", leaf("text/plain", "zero\n"), leaf("image/png", "x"), html, plain), want: "zero\n\none\n\nthree"},
		{name: "blank part between", raw: multi("mixed", "b", plain, leaf("text/plain", " \n"), html), want: "three\n\none"},
		{name: "attached html", raw: multi("mixed", "b", plain, leaf("text/html", "<p>one</p>", attached)), want: "three"},
		{name: "attached plain", raw: multi("mixed", "b", html, leaf("text/plain", "three", attached+"; filename=a.txt")), want: "one"},
		{name: "unknown disposition", raw: multi("mixed", "b", html, leaf("text/plain", "three", "Content-Disposition: other")), want: "one"},
		{name: "inline disposition", raw: multi("mixed", "b", html, leaf("text/plain", "three", "Content-Disposition: INLINE")), want: "one\n\nthree"},
		{name: "alternative of html with an unknown disposition and plain", raw: multi("alternative", "b", leaf("text/html", "<p>one</p>", "Content-Disposition: other"), plain), want: "three"},
		{name: "only an attachment", raw: leaf("text/html", "<p>one</p>", attached)},
		// A mail app may show the part that is left out here, or use a style in it.
		{name: "named text after the first part", raw: multi("mixed", "b", html, leaf("text/plain; name=a.txt", "three")), want: "one", removed: true},
		{name: "text with a file name after the first part", raw: multi("mixed", "b", html, leaf("text/plain", "three", "Content-Disposition: inline; filename=a.txt")), want: "one", removed: true},
		{name: "named text, malformed", raw: multi("mixed", "b", html, leaf("text/plain; (a); name=a.txt", "three")), want: "one", removed: true},
		{name: "plain before an image in an alternative", raw: multi("alternative", "a", plain, multi("mixed", "b", leaf("image/png", "x"))), removed: true},
		{name: "html after the first part of related", raw: multi("related", "b", leaf("text/html", `<p>one</p><p class="x">aside</p>`), leaf("text/html", "<style>.x{display:none}</style><p>two</p>")), want: "one", removed: true},
		{name: "plain after html in an alternative", raw: multi("alternative", "a", leaf("text/plain", "other"), multi("mixed", "b", html, plain)), want: "one", removed: true},
	})
}

func TestCharsets(t *testing.T) {
	utf16 := func(s string, big bool) string {
		var b strings.Builder
		for _, c := range s {
			if big {
				b.WriteString(string([]byte{byte(c >> 8), byte(c)}))
			} else {
				b.WriteString(string([]byte{byte(c), byte(c >> 8)}))
			}
		}
		return base64.StdEncoding.EncodeToString([]byte(b.String()))
	}
	const b64 = "Content-Transfer-Encoding: base64"
	checkTexts(t, maxMessageBytes, []textCase{
		{name: "html latin 1", raw: leaf("text/html; charset=iso-8859-1", "<p>bl\xe5b\xe6r</p>"), want: "blåbær"},
		{name: "plain latin 1", raw: leaf("text/plain; charset=ISO-8859-1", "bl\xe5b\xe6r"), want: "blåbær"},
		{name: "none, valid UTF-8", raw: leaf("text/plain", "blåbær"), want: "blåbær"},
		{name: "none, not UTF-8", raw: leaf("text/html", "<p>bl\xe5b\xe6r</p>"), want: "blåbær"},
		{name: "us-ascii with UTF-8 in it", raw: leaf("text/html; charset=us-ascii", "<p>blåbær</p>"), want: "blåbær"},
		{name: "UTF-8 with invalid bytes", raw: leaf("text/html; charset=utf-8", "<p>a\xffb</p>"), want: "a\uFFFDb"},
		{name: "UTF-8 byte order mark", raw: leaf("text/html; charset=utf-8", bomUTF8+"<p>Hello</p>"), want: "Hello"},
		{name: "shift_jis", raw: leaf("text/html; charset=Shift_JIS", "<p>\x93\xfa\x96{</p>"), want: "日本"},
		{name: "iso-2022-jp", raw: leaf("text/html; charset=iso-2022-jp", "<p>\x1b$BF|K\\\x1b(B</p>"), want: "日本"},
		{name: "plain iso-2022-jp", raw: leaf("text/plain; charset=iso-2022-jp", "\x1b$BF|K\\\x1b(B"), want: "日本"},
		{name: "html iso-2022-jp without a name", raw: leaf("text/html", "<p>\x1b$BF|K\\\x1b(B</p>"), removed: true},
		{name: "html utf-7", raw: leaf("text/html; charset=utf-7", "<p>Hello +ADw-</p>"), removed: true},
		{name: "plain utf-7", raw: leaf("text/plain; charset=utf-7", "Hello"), want: "Hello", removed: true},
		{name: "plain unknown charset", raw: leaf("text/plain; charset=x-other", "a\xffb"+zw), want: "a\uFFFDb", removed: true},
		{name: "html charset that is refused", raw: leaf("text/html; charset=iso-2022-kr", "<p>Hello</p>"), removed: true},
		{name: "html charset named twice", raw: leaf("text/html; charset=utf-8; charset=iso-2022-jp", "<p>Hello</p>"), removed: true},
		{name: "html charset named twice, malformed", raw: leaf("text/html; charset=utf-8; (charset=utf-7)", "<p>Hello</p>"), removed: true},
		{name: "html charset in parts", raw: leaf("text/html; charset*=utf-8''utf-8", "<p>Hello</p>"), removed: true},
		{name: "utf-16 with a byte order mark", raw: leaf("text/html; charset=utf-16", utf16("\ufeff<p>Hello</p>", true), b64), want: "Hello"},
		{name: "utf-16, little endian mark", raw: leaf("text/html; charset=utf-16", utf16("\ufeff<p>Hello</p>", false), b64), want: "Hello"},
		{name: "utf-16le", raw: leaf("text/html; charset=utf-16le", utf16("<p>Hello</p>", false), b64), want: "Hello"},
		{name: "utf-16 without a byte order mark", raw: leaf("text/html; charset=utf-16", utf16("<p>Hello</p>", true), b64), removed: true},
		{name: "utf-16be with the other mark", raw: leaf("text/html; charset=utf-16be", utf16("\ufeff<p>Hello</p>", false), b64), removed: true},
		{name: "utf-16 without a name", raw: leaf("text/html", utf16("<p>Hello</p>", false), b64), removed: true},
		{name: "utf-16 mark under another name", raw: leaf("text/html; charset=utf-8", utf16("\ufeff<p>Hello</p>", false), b64), removed: true},
		{name: "utf-16 with a UTF-8 mark", raw: leaf("text/html; charset=utf-16le", bomUTF8+"<p>Hello</p>"), removed: true},
		{name: "header before meta", raw: leaf("text/html; charset=iso-8859-1", "<meta charset=iso-8859-5><p>bl\xe5</p>"), want: "blå"},
		{name: "meta only", raw: leaf("text/html", "<meta charset=iso-8859-5><p>\xb4\xd0</p>"), want: "Да"},
		{name: "meta http-equiv", raw: leaf("text/html", `<META http-equiv=Content-Type content="text/html; charset=iso-8859-5"><p>`+"\xb4\xd0</p>"), want: "Да"},
		{name: "unknown meta", raw: leaf("text/html", "<meta charset=utf-7><p>Hello</p>"), removed: true},
		{name: "utf-16 meta", raw: leaf("text/html", "<meta charset=utf-16><p>Hello</p>"), removed: true},
		{name: "multi-byte meta", raw: leaf("text/html", "<meta charset=shift_jis><p>\x93\xfa\x96{</p>"), removed: true},
		{name: "multi-byte meta, ASCII text", raw: leaf("text/html", "<meta charset=gbk><p>Hello</p>"), want: "Hello"},
		{name: "one unreadable html part", raw: multi("mixed", "b", leaf("text/plain", "one"), leaf("text/html", "<p>two</p>"), leaf("text/html; charset=utf-7", "x")), want: "one", removed: true},
	})
}

// Bytes that mail apps read in more than one way are kept in the text of a page,
// but not where they could decide which style rule applies.
func TestUnclearBytesInAPage(t *testing.T) {
	const rest = "{display:none}</style><p>Hello</p>"
	page := func(charset, body string) string {
		if charset != "" {
			charset = "; charset=" + charset
		}
		return leaf("text/html"+charset, body)
	}
	gone := func(name, charset, body string) textCase {
		return textCase{name: name, raw: page(charset, body), removed: true}
	}
	kept := func(name, charset, body, want string, removed bool) textCase {
		return textCase{name: name, raw: page(charset, body), want: want, removed: removed}
	}
	checkTexts(t, maxMessageBytes, []textCase{
		gone("utf-8, style", "utf-8", "<style>.\xff\xff"+rest+"<div class='&#xfffd;&#xfffd;'>aside</div>"),
		gone("utf-8, cut characters", "utf-8", "<style>.\xe2\x82\xe2\x82"+rest+"<div class='&#xfffd;&#xfffd;'>aside</div>"),
		gone("utf-8, attribute", "utf-8", "<p class='\xff'>Hello</p>"),
		gone("utf-8, attribute name", "utf-8", "<p \xff=a>Hello</p>"),
		gone("utf-8, tag name", "utf-8", "<p\xff>Hello</p>"),
		gone("utf-8, style in svg", "utf-8", "<svg><style>.\xff{display:none}</style></svg><p>Hello</p>"),
		kept("utf-8, text", "utf-8", "<p class='&#xfffd;&eacute;é'>a\xff\xffb</p>", "a\uFFFDb", false),
		kept("utf-8, comment", "utf-8", "<!-- \xff --><p>Hello</p>", "Hello", false),
		kept("utf-8, valid class", "utf-8", "<style>.é"+rest+"<div class='&eacute;'>aside</div>", "Hello", true),
		gone("windows-1252, undefined byte", "windows-1252", "<style>.x\x81"+rest+"<div class='x&#x81;'>aside</div>"),
		kept("windows-1252, undefined byte in text", "windows-1252", "<p>a\x81b</p>", "a\uFFFDb", false),
		kept("windows-1252, class", "windows-1252", "<style>.\xe9"+rest+"<div class='&eacute;'>aside</div>", "Hello", true),
		gone("shift_jis, bad pair", "shift_jis", "<style>.a\x82{}.b"+rest+"<div class=b>aside</div>"),
		gone("shift_jis, bad pair in text", "shift_jis", "<p>a\x82<</p>"),
		gone("big5, bad pair", "big5", "<style>.a\x81{}.b"+rest+"<div class=b>aside</div>"),
		gone("big5, letter and accent", "big5", "<p class='\x88\x62'>Hello</p>"),
		gone("iso-2022-jp, half a character", "iso-2022-jp", "<p>Hello</p>\x1b$B!\x1b(B<div style=\"display:none\">\x1b(Baside</div>"),
		gone("iso-2022-jp, two escapes in a row", "iso-2022-jp", "<p>Hello</p>\x1b$B\x1b(B"),
		gone("iso-2022-jp, other escape", "iso-2022-jp", "<p>Hello</p>\x1b(Hx"),
		gone("iso-2022-jp, cut escape", "iso-2022-jp", "<p>Hello</p>\x1b("),
		gone("iso-2022-jp, line break in a character", "iso-2022-jp", "<p>Hello</p>\x1b$B\n!\x1b(B"),
		gone("iso-2022-jp, line break after half a character", "iso-2022-jp", "<p>Hello</p>\x1b$B!\n\x1b(B"),
		gone("iso-2022-jp, shift out", "iso-2022-jp", "<p>Hello\x0e</p>"),
		gone("iso-2022-jp, eight bits", "iso-2022-jp", "<p>Hello\xb1</p>"),
		gone("iso-2022-jp, yen sign", "iso-2022-jp", "<p>\x1b(J\\\x1b(B</p>"),
		gone("iso-2022-jp, outside of katakana", "iso-2022-jp", "<p>\x1b(Ia\x1b(B</p>"),
		kept("iso-2022-jp, katakana and roman", "iso-2022-jp", "<p>\x1b(I1\x1b(Ja\x1b(B\\</p>", "ｱa\\", false),
		gone("gb18030, bad pair", "gb18030", "<p>Hello</p><p title=\x81>\xa11<style>.b"+rest+"<div class=b>aside</div>"),
		gone("gbk, bad pair", "gbk", "<p>Hello</p><p title=\x81>\xa11</p>"),
		kept("gbk, four bytes", "gbk", "<style>.\x81\x30\x84\x36"+rest+"<div class='&yen;'>aside</div>", "Hello", true),
		kept("gbk", "gb2312", "<p>\xc4\xe3\xba\xc3</p>", "你好", false),
		gone("no charset, style", "", "<meta charset=windows-1252><style>.\xc3\xa9"+rest+"<div class='&#xc3;&#xa9;'>aside</div>"),
		gone("us-ascii, style", "us-ascii", "<style>.\xc3\xa9"+rest+"<div class='&#xc3;&#xa9;'>aside</div>"),
		gone("us-ascii, attribute", "us-ascii", "<p class='\xe9'>Hello</p>"),
		kept("no charset, text", "", "<p class='&eacute;'>blåbær</p>", "blåbær", false),
		gone("no charset, end of a section", "", "<p>Lunch?</p><svg><![CDATA[\xa0]]></svg><p>Hello</p><svg><![CDATA[]]></svg>"),
		gone("us-ascii, end of a section", "us-ascii", "<p>Lunch?</p><svg><![CDATA[\u200b]]></svg><p>Hello</p><svg><![CDATA[]]></svg>"),
		gone("UTF-8 mark under another name, end of a section", "windows-1252", bomUTF8+"<p>Lunch?</p><svg><![CDATA[\u0081]]></svg><p>Hello</p>"),
		kept("no charset, section in ASCII", "", "<p>Lunch?</p><svg><![CDATA[a]]></svg><p>Hello</p>", "Lunch?\n\nHello", true),
		kept("utf-8, section", "utf-8", "<p>Lunch?</p><svg><![CDATA[å]]></svg><p>Hello</p>", "Lunch?\n\nHello", true),
		gone("no charset, page names another", "", "<meta charset=hz-gb-2312><p>Hello</p>"),
		gone("no charset, page names another after a bracket", "", "<meta a='>' charset=hz-gb-2312><p>Hello</p>"),
		gone("no charset, page names another with a reference", "", "<meta char&#115;et=iso-2022-kr><p>Hello</p>"),
		gone("no charset, page names another second", "", "<META charset=utf-8><META a='>' CHARSET = 'utf-16'><p>Hello</p>"),
		kept("no charset, page names one after a bracket", "", "<meta a='>' charset=gbk><p>Hello</p>", "Hello", false),
		kept("no charset, name in the text", "", "<p>charset=hz-gb-2312</p>", "charset=hz-gb-2312", false),
		gone("UTF-8 mark under another name, style", "windows-1252", bomUTF8+"<style>.é"+rest),
		kept("UTF-8 mark under another name, text", "windows-1252", bomUTF8+"<p>é</p>", "é", false),
		kept("UTF-8 mark and no charset", "", bomUTF8+"<style>.é"+rest+"<div class='&eacute;'>aside</div>", "Hello", true),
	})
}

// A page whose header names no charset may name one itself, and mail apps do not
// all look for it in the same places.
func TestCharsetNamedInAPage(t *testing.T) {
	const hello, link = "<p>Hello</p>", "<p><a href='https://x.example/?charset=utf-8&a=1'>Hello</a></p>"
	const linked = "Hello (https://x.example/?charset=utf-8&a=1)"
	var cases []textCase
	for name, body := range map[string]string{
		"declaration":                    `<?xml version="1.0" encoding="hz-gb-2312"?>` + hello,
		"declaration, single quotes":     `<?xml version='1.0' encoding = 'hz-gb-2312'?>` + hello,
		"declaration, upper case":        `<?XML VERSION="1.0" ENCODING="HZ-GB-2312"?>` + hello,
		"declaration, charset":           `<?xml version="1.0" charset="hz-gb-2312"?>` + hello,
		"declaration, no end":            `<?xml version="1.0" encoding="hz-gb-2312"`,
		"declaration, bracket in quotes": `<?xml version="1.0>" encoding="hz-gb-2312"?>` + hello,
		"declaration, unknown":           `<?xml version="1.0" encoding="utf-32"?>` + hello,
		"declaration, utf-16":            `<?xml version="1.0" encoding="utf-16"?>` + hello,
		"declaration, multi-byte":        `<?xml version="1.0" encoding="gbk"?><p>` + "\xc4\xe3</p>",
		"declaration, space before":      " \n\f\v\t" + `<?xml version="1.0" encoding="hz-gb-2312"?>` + hello,
		"declaration, mark before":       "\n" + bomUTF8 + `<?xml version="1.0" encoding="hz-gb-2312"?>` + hello,
		"declaration and meta":           `<?xml version="1.0" encoding="utf-8"?><meta charset=iso-8859-1><p>` + "bl\xe5</p>",
		"reference before the name":      `<meta http-equiv=content-type content="text/html;&#xcharset=hz-gb-2312">` + hello,
		"reference in the name":          `<meta http-equiv=content-type content="text/html;&#x63;harset=hz-gb-2312">` + hello,
		"reference in the value":         `<meta charset=h&#122;-gb-2312>` + hello,
		"control character":              "<meta charset\x01=\x02hz-gb-2312>" + hello,
		"line breaks":                    "<meta\ncharset\n=\n'\nhz-gb-2312'>" + hello,
		"slash":                          "<meta/charset=hz-gb-2312/>" + hello,
		"unknown":                        `<meta charset="x-other">` + hello,
		"bracket in quotes":              `<meta name="a>b" content='>' charset="hz-gb-2312">` + hello,
		"quote in a value":               `<meta a=b" c=">" charset=hz-gb-2312>` + hello,
		"quote in a name":                `<meta a"b c=">" charset=hz-gb-2312>` + hello,
		"equals sign first":              `<meta ="x=">" charset=hz-gb-2312>` + hello,
		"equals sign after a slash":      `<meta a/="x=">" charset=hz-gb-2312>` + hello,
		"equals sign after a value":      `<meta a="b"="x=">" charset=hz-gb-2312>` + hello,
		"space around an equals sign":    "<meta a \n= \t'>' charset=hz-gb-2312>" + hello,
		"other quote in double quotes":   `<meta a=b" c="' '>" charset=hz-gb-2312>` + hello,
		"other quote in single quotes":   `<meta a=b" c='"' d= '>' charset=hz-gb-2312>` + hello,
		"quote with a loose end":         `<meta a "> b" charset=hz-gb-2312>` + hello,
		"single quote with a loose end":  `<meta a '> b' charset=hz-gb-2312>` + hello,
		"no quote at the end":            `<meta a=">` + hello + `<p>charset=hz-gb-2312`,
		"no end":                         `<p>Hello</p><meta charset=hz-gb-2312`,
		"in a tag with no end":           `<meta a="<meta charset=hz-gb-2312>` + hello,
		"in a comment":                   `<!-- <meta charset=hz-gb-2312> -->` + hello,
		"after a comment in a title":     `<title><!--</title><meta charset=hz-gb-2312>` + hello,
		"in a script":                    `<script>"<meta charset=hz-gb-2312>"</script>` + hello,
		"in an attribute":                `<p title="<meta charset=hz-gb-2312>">Hello</p>`,
		"far into the page":              hello + strings.Repeat("<!-- a -->", 1000) + `<meta charset=hz-gb-2312>`,
		"second in one tag":              `<meta charset=utf-8 content="charset=hz-gb-2312">` + hello,
		"two that differ":                "<meta charset=iso-8859-1><meta charset=iso-8859-5><p>\xb4\xd0</p>",
		"two that differ, UTF-8":         "<meta charset=utf-8><meta charset=iso-8859-5><p>blå</p>",
	} {
		cases = append(cases, textCase{name: name, raw: leaf("text/html", body), removed: true})
	}
	for _, tc := range []struct{ name, body, want string }{
		{"in a link", `<meta name="viewport" content="width=device-width">` + link, linked},
		{"in a link, after a charset", `<meta charset="utf-8">` + link, linked},
		{"in the text", `<meta name=viewport content=a><p>Set charset=utf-8.</p>`, "Set charset=utf-8."},
		{"in the text, before the tag", `<p>Set charset=utf-8.</p><meta name=viewport content=a />`, "Set charset=utf-8."},
		{"in the text, after quotes", `<meta name="it's" content='a "b" c'><p>Set charset=utf-8.</p>`, "Set charset=utf-8."},
		{"in the text, declaration", `<?xml version="1.0" encoding="utf-8"?><p>encoding=x charset=y</p>`, "encoding=x charset=y"},
		{"in the text, other start", `<p>&lt;?xml encoding="hz-gb-2312"?> &lt;meta charset=x></p>`, `<?xml encoding="hz-gb-2312"?> <meta charset=x>`},
		{"picks one", "<meta charset=iso-8859-1><p>bl\xe5</p>", "blå"},
		{"picks one after a bracket", "<meta a='>' charset=iso-8859-5><p>\xb4\xd0</p>", "Да"},
		{"picks that of a declaration", "<?xml version='1.0' encoding='iso-8859-5'?><p>\xb4\xd0</p>", "Да"},
		{"names for one charset", "<?xml version='1.0' encoding='windows-1252'?><meta charset=iso-8859-1><meta charset=latin1><p>bl\xe5</p>", "blå"},
		{"two that differ, ASCII", "<meta charset=utf-8><meta charset=iso-8859-1>" + hello, "Hello"},
	} {
		cases = append(cases, textCase{name: tc.name, raw: leaf("text/html", tc.body), want: tc.want})
	}
	checkTexts(t, maxMessageBytes, cases)
}

// Ordinary mail has letters in descriptions and addresses. They matter only when
// a style tests them.
func TestUnclearBytesInADescription(t *testing.T) {
	const image, tail = "<img alt='Bl\u00e5b\u00e6r'><p>Hello</p>", "{display:none}"
	style := func(css string) string { return "<style>" + css + "</style>" }
	for name, body := range map[string]string{
		"page names its charset":      "<meta charset=utf-8>" + image,
		"page names it in http-equiv": "<meta http-equiv=Content-Type content='text/html; charset=utf-8'><a title='K\u00f8b'>Hello</a>",
		"nothing names it":            image,
		"label":                       "<p aria-label='\u00e5'>Hello</p>",
		"image address":               "<img src='http://x.example/\u00e5.png'><p>Hello</p>",
		"area":                        "<area href='\u00e5'><p>Hello</p>",
		"tests of other attributes":   style("a[ x-apple-data-detectors ],[class*=a],[lang|=en],[id = title]"+tail) + image,
		"Outlook style":               style("v\\:* {behavior:url(#default#VML)} .title{src:a}") + image,
		"style from a web server":     "<link rel=stylesheet href='https://x.example/a.css'>" + style("@import url( 'https://x.example/b.css' );") + image,
		"icon":                        "<link rel=icon href='cid:icon'>" + image,
		"style attribute":             "<p style='color:red'>Hello</p><img alt='\u00e5'>",
		"test of a clear attribute":   style(`a[href^="tel"],img[src*="x"]`+tail) + image + "<a href='https://a.example'></a><img src='a.png'>",
		"bracket in a comment":        style("/* [if a] */ p{background:url(a.png),url('b.png');font-family:\"A\"} /* it's [b */") + image,
		"letter in a comment":         style("v\\:*{color:red} /* Bl\u00e5b\u00e6r */") + "<p>Hello</p>",
		"escaped slash in a style":    style(".w-1\\/2{color:red} /* Bl\u00e5b\u00e6r */") + "<p>Hello</p>",
		"section in a style":          style("/*<![CDATA[*/p{color:red}/*]]>*/") + image,
		"page description":            "<meta name=description content='Bl\u00e5b\u00e6r'><p>Hello</p>",
		"page property":               "<meta property='og:title' content='Bl\u00e5b\u00e6r'><p>Hello</p>",
		"table summary":               "<table summary='Bl\u00e5b\u00e6r'><tr><td>Hello</td></tr></table>",
		"name of a link":              "<a name='Bl\u00e5b\u00e6r'></a><p>Hello</p>",
		"placeholder":                 "<input placeholder='Bl\u00e5b\u00e6r'><textarea placeholder='Bl\u00e5b\u00e6r'></textarea><p>Hello</p>",
	} {
		for kind, raw := range map[string]string{
			"utf-8":        leaf("text/html", body),
			"us-ascii":     leaf("text/html; charset=us-ascii", body),
			"bad byte":     leaf("text/html; charset=utf-8", strings.NewReplacer("\u00e5", "\xe5", "\u00f8", "\xc3").Replace(body)),
			"windows-1252": leaf("text/html; charset=windows-1252", strings.NewReplacer("\u00e5", "\x81", "\u00f8", "\x81").Replace(body)),
			"alternative":  multi("alternative", "b", leaf("text/plain", "other"), leaf("text/html", body)),
		} {
			t.Run(name+", "+kind, func(t *testing.T) {
				checkTexts(t, maxMessageBytes, []textCase{{name: "text", raw: raw, want: "Hello"}})
			})
		}
	}
	var gone []textCase
	for name, body := range map[string]string{
		"style, letter":          style("[title=\u00e5]"+tail) + "<p title='\u00e5'>Hello</p>",
		"style, escape":          style(`[title='\c3\a5']`+tail) + "<p title='\u00e5'>Hello</p>",
		"style, dropped byte":    style("[title=ab]"+tail) + "<p title='a\u00e5b'>Hello</p>",
		"style, name in capital": style("[TITLE=ab]"+tail) + "<p title='a\u00e5b'>Hello</p>",
		"style, escaped name":    style(`[\74itle=ab]`+tail) + "<p title='a\u00e5b'>Hello</p>",
		"style, comment":         style("[/*]*/title=ab]"+tail) + "<p title='a\u00e5b'>Hello</p>",
		"style, namespace":       style("[*|title=ab]"+tail) + "<p title='a\u00e5b'>Hello</p>",
		"style, named space":     style("[a|title=ab]"+tail) + "<p title='a\u00e5b'>Hello</p>",
		"style, no end":          style("[title") + "<p title='a\u00e5b'>Hello</p>",
		"style, alt":             style("[alt=ab]"+tail) + "<img alt='a\u00e5b'><p>Hello</p>",
		"style, label":           style("[aria-label=ab]"+tail) + "<p aria-label='a\u00e5b'>Hello</p>",
		"style, href":            style("[href=ab]"+tail) + "<a href='a\u00e5b'>Hello</a>",
		"style, src":             style("[src=ab]"+tail) + "<img src='a\u00e5b'><p>Hello</p>",
		"style in svg":           "<svg><style>[title<a>=ab]</a>" + tail + "</style></svg><p title='a\u00e5b'>Hello</p>",
		"letter in svg style":    "<svg><style><a>.\u00e5</a>" + tail + "</style></svg><p>Hello</p>",
		"value in a style":       "<p title='none\u00e5' style='display:attr(title type(*))'>Hello</p>",
		"value, escaped name":    style(`p{display:\61 ttr(title type(*))}`) + "<p title='none\u00e5'>Hello</p>",
		"element in a style":     "<svg><style>[<g>x</g>title='a']" + tail + "</style></svg><p title='a\u00e5'>Hello</p>",
		"title of a style":       "<style title='\u00e5'></style><p>Hello</p>",
		"title of a link":        "<link title='\u00e5'><p>Hello</p>",
		"address of a link":      "<link href='\u00e5'><p>Hello</p>",
		"address in svg":         "<svg><a href='\u00e5'></a></svg><p>Hello</p>",
		"address of another":     "<iframe src='\u00e5'></iframe><p>Hello</p>",
		"style, then a class":    style("[title=ab]"+tail) + "<p title='a\u00e5b' class=a>Hello</p>",
		"style in an address":    "<link rel=stylesheet href='da\nta:text/css,p{color:red}'>" + image,
		"import of an address":   style("@import/**/'data:text/css,p{color:red}';") + image,
		"import, escaped name":   style(`@\69mport 'data:text/css,p{color:red}';`) + image,
		"class":                  "<p class='\u00e5'>Hello</p>",
		"style, part of an alt":  style(`img[alt*="x"]`+tail) + image,
		"style, content":         style("[content=ab]"+tail) + "<meta name=description content='a\u00e5b'><p>Hello</p>",
		"style, summary":         style("[summary=ab]"+tail) + "<table summary='a\u00e5b'><tr><td>Hello</td></tr></table>",
		"style, name":            style("[name=ab]"+tail) + "<a name='a\u00e5b'>Hello</a>",
		"style, placeholder":     style("[placeholder=ab]"+tail) + "<input placeholder='a\u00e5b'><p>Hello</p>",
		"after a comment":        style("/* a */[alt=ab]"+tail) + image,
		"comment in a string":    style(`p{content:"/*"}[alt=ab]`+tail+`p{content:"*/"}`) + image,
		"comment in an address":  style(`p{background:url(/*)}[alt=ab]`+tail+`p{background:url(*/)}`) + image,
		"comment, escaped name":  style(`p{background:u\72l(/*)}[alt=ab]`+tail+`/* a */`) + image,
		"comment, open string":   style("p{content:\"\n}p{content:\"/*\"}[alt=ab]"+tail+"p{content:\"*/\"}p{content:\"") + image,
		"comment, open address":  style(`p{background:url('a)/*')}[alt=ab]`+tail+`/* a */`) + image,
		"comment, long address":  style(`p{background:url(a\)/*)}[alt=ab]`+tail+`/* a */`) + image,
		"comment, escaped slash": style(".a\\/*{color:red} /* Bl\u00e5b\u00e6r */") + "<p>Hello</p>",
		"comment, no end":        style("/* a */ /* [alt=ab]"+tail) + image,
		"comment in svg style":   "<svg><style><a>/*</a>[alt=ab]" + tail + "<a>*/</a></style></svg>" + image,
		"letter in svg comment":  "<svg><style><a>/*</a>.\u00e5" + tail + "<a>*/</a></style></svg><p>Hello</p>",
		"letter after a comment": style("/* a */.\u00e5"+tail) + "<p>Hello</p>",
		"letter in a string":     style("/* a */p{font-family:\"\u00e5\"}") + "<p>Hello</p>",
		"font name":              "<p style='font-family:\u00e5'>Hello</p>",
		"content type":           "<meta http-equiv=refresh content='\u00e5'><p>Hello</p>",
		"name, then http-equiv":  "<meta name=description content='\u00e5' http-equiv=a><p>Hello</p>",
		"width of the page":      "<meta name=viewport content='\u00e5'><p>Hello</p>",
		"colours of the page":    "<meta name=' Color-Scheme' content='\u00e5'><p>Hello</p>",
		"summary of another":     "<p summary='\u00e5'>Hello</p>",
		"name of another":        "<p name='\u00e5'>Hello</p>",
		"placeholder of another": "<p placeholder='\u00e5'>Hello</p>",
		"other data":             "<p data-a='\u00e5'>Hello</p>",
		"section in svg":         "<svg><![CDATA[\u00e5]]></svg><p>Hello</p>",
		"section in MathML":      "<MATH><![CDATA[\u00e5]]></MATH><p>Hello</p>",
	} {
		gone = append(gone,
			textCase{name: name, raw: leaf("text/html", body), removed: true},
			textCase{name: name + ", bad byte", raw: leaf("text/html; charset=utf-8", strings.ReplaceAll(body, "\u00e5", "\xe5")), removed: true})
	}
	plain, page := leaf("text/plain", "two"), leaf("text/html", image)
	other := leaf("text/html; charset=utf-8", style("[alt=ab]"+tail)+"<p>one</p>")
	gone = append(gone,
		textCase{name: "style in a later part", raw: multi("mixed", "b", plain, page, other), want: "two", removed: true},
		textCase{name: "section in one part, svg in another", raw: multi("mixed", "b", leaf("text/html", "<p>one</p><svg>"), plain, leaf("text/html", "<![CDATA[\u00e5]]>")), want: "two", removed: true},
		textCase{name: "style in an earlier part", raw: multi("mixed", "b", other, plain, page), want: "two", removed: true},
		textCase{name: "style in an alternative", raw: multi("alternative", "b", other, page), removed: true})
	checkTexts(t, maxMessageBytes, gone)
}

func TestTransferEncodings(t *testing.T) {
	part := func(encoding, body string) string {
		return leaf("text/html", body, "Content-Transfer-Encoding: "+encoding)
	}
	digits := base64.StdEncoding.EncodeToString([]byte("<p>Hello</p>!")) // ends in ==
	line := "<p>" + strings.Repeat("word ", 3000) + "</p>"
	checkTexts(t, maxMessageBytes, []textCase{
		{name: "7bit", raw: part("7bit", "<p>Hello</p>"), want: "Hello"},
		{name: "8BIT", raw: part("8BIT", "<p>Hello</p>"), want: "Hello"},
		{name: "binary", raw: part(" binary ", "<p>Hello</p>"), want: "Hello"},
		{name: "empty", raw: part("", "<p>Hello</p>"), want: "Hello"},
		{name: "8-bit", raw: part("8-bit", "<p>Hello</p>"), want: "Hello"},
		{name: "7bit with a semicolon", raw: part("7bit;", "<p>Hello</p>"), want: "Hello"},
		{name: "7bit with a comment", raw: part("7bit (plain)", "<p>Hello</p>"), want: "Hello"},
		{name: "a charset", raw: part("utf-8", "<p>Hello</p>"), want: "Hello"},
		{name: "same twice", raw: part("base64\nContent-Transfer-Encoding: base64", digits), want: "Hello\n\n!"},
		{name: "two in one field", raw: part("7bit base64", digits), removed: true},
		{name: "two in one field, quoted-printable", raw: part("7bit; quoted-printable", "<p>Hello</p>"), removed: true},
		{name: "base64 with a semicolon", raw: part("base64;", digits), removed: true},
		{name: "unknown", raw: part("x-other", "<p>Hello</p>"), removed: true},
		{name: "given twice", raw: part("7bit\nContent-Transfer-Encoding: base64", digits), removed: true},
		{name: "base64", raw: part("base64", digits), want: "Hello\n\n!"},
		{name: "base64 with other characters", raw: part("base64", "*"+digits[:5]+" \n!"+digits[5:]+"\n"), want: "Hello\n\n!"},
		{name: "base64 without padding", raw: part("base64", strings.TrimRight(digits, "=")), want: "Hello\n\n!"},
		{name: "base64 with data after the padding", raw: part("base64", digits+digits), removed: true},
		{name: "base64 of an impossible length", raw: part("base64", digits[:9]), removed: true},
		{name: "quoted-printable", raw: part("Quoted-Printable", "<p>bl=C3=A5 =\nb=c3=a6r=3D</p>"), want: "blå bær="},
		{name: "quoted-printable, bare equals sign", raw: part("quoted-printable", `<p class="a">Hello</p>`), want: "Hello"},
		{name: "quoted-printable, control character", raw: part("quoted-printable", "<p>Hello</p>\x01"), removed: true},
		{name: "quoted-printable, long line", raw: part("quoted-printable", line), want: strings.TrimSpace(strings.Repeat("word ", 3000))},
		{name: "plain with an unknown encoding", raw: leaf("text/plain", "Hello", "Content-Transfer-Encoding: x-other"), removed: true},
		{name: "other plain parts stay", raw: multi("mixed", "b", leaf("text/plain", "one"), leaf("text/plain", "two", "Content-Transfer-Encoding: x-other"), leaf("text/html", "<p>three</p>")), want: "one", removed: true},
		{name: "plain alternative is not read", raw: multi("alternative", "b", leaf("text/plain", "two", "Content-Transfer-Encoding: x-other"), leaf("text/html", "<p>Hello</p>")), want: "Hello"},
	})
}

// Mail apps may split or type these messages in another way than we do.
func TestMessagesInDoubtGiveNoText(t *testing.T) {
	html, plain := leaf("text/html", "<p>one</p>"), leaf("text/plain", "two")
	mixed := func(boundary, body string) string {
		return "Content-Type: multipart/mixed; boundary=\"" + boundary + "\"\n\n" + body
	}
	deep := plain
	for i := range maxDepth {
		deep = multi("mixed", fmt.Sprintf("d%02d", i), deep)
	}
	checkTexts(t, maxMessageBytes, []textCase{
		{name: "two content types", raw: "Content-Type: text/plain\nContent-Type: text/html\n\n<p>one</p>", removed: true},
		{name: "content type without a slash", raw: leaf("text", "<p>one</p>"), removed: true},
		{name: "content type that is refused", raw: leaf("text/html oops", "<p>one</p>"), removed: true},
		{name: "empty content type", raw: "Content-Type:\n\n<p>one</p>", removed: true},
		{name: "refused type in a part", raw: multi("mixed", "b", plain, leaf("text", "x"), html), want: "two", removed: true},
		{name: "two content types in a part", raw: multi("mixed", "a", plain, multi("mixed", "b", leaf("text/plain", "three"), "Content-Type: text/plain\n"+html)), want: "two", removed: true},
		{name: "no boundary", raw: "Content-Type: multipart/mixed\n\n--b\n\none\n--b--\n", removed: true},
		{name: "empty boundary", raw: mixed("", "--\n\none\n----\n"), removed: true},
		{name: "long boundary", raw: multi("mixed", strings.Repeat("b", maxBoundary+1), plain), removed: true},
		{name: "boundary at the longest", raw: multi("mixed", strings.Repeat("b", maxBoundary), plain), want: "two"},
		{name: "boundary that ends in a space", raw: multi("mixed", "b ", plain), removed: true},
		{name: "boundary in parts", raw: "Content-Type: multipart/mixed; boundary*0=b\n\n--b\n\none\n--b--\n", removed: true},
		{name: "two boundaries", raw: strings.Replace(multi("mixed", "b", plain), "mixed;", "mixed; boundary=c;", 1), removed: true},
		{name: "unquoted boundary with a comma", raw: "Content-Type: multipart/mixed; boundary=b,c\n\n--b,c\n\none\n--b,c--\n", removed: true},
		{name: "line that is no field after the content type", raw: "Content-Type: text/html\n<div hidden>\n\n<p>one</p>", removed: true},
		{name: "line with a space in its name after the content type", raw: "Content-Type: text/html\n<div hidden>: a\n\n<p>one</p>", removed: true},
		{name: "white space line after the content type", raw: "Content-Type: text/html\n \nX-A: <div hidden>\n\n<p>one</p>", removed: true},
		{name: "white space line after a later field", raw: "Content-Type: TEXT/html\nX-B: b\n\t\nX-A: <div hidden>\n\n<p>one</p>", removed: true},
		{name: "line that is no field in a multipart header", raw: "Content-Type: multipart/mixed; boundary=b\nx\n--b\n\n--b\n" + html + "\n--b--\n", removed: true},
		{name: "indented first line", raw: " Content-Type: text/plain\n" + leaf("text/html", "<p>one</p>"), removed: true},
		{name: "indented first line, tab", raw: "\tX-A: a\n" + leaf("text/html", "<p>one</p>"), removed: true},
		{name: "indented first line of a part", raw: multi("mixed", "b", plain, " X-A: a\n"+html), removed: true},
		{name: "many values of one field", raw: slicesText("Content-ID: <%d>\n", maxValues+1) + html, removed: true},
		{name: "many values of one field, one of them twice", raw: slicesText("Content-ID: <%d>\n", maxValues) + "Content-ID: <0>\n" + html, want: "one"},
		{name: "as many values of one field as allowed", raw: slicesText("Content-ID: <%d>\n", maxValues) + html, want: "one"},
		{name: "backslash in the boundary", raw: "Content-Type: multipart/mixed; boundary=\"a\\b\"\n\n--ab\n" + plain + "\n--ab--\n", removed: true},
		{name: "backslash in another parameter", raw: "Content-Type: multipart/mixed; x=\"a\\b\"; boundary=b\n\n--b\n" + plain + "\n--b--\n", removed: true},
		{name: "encoded word in the boundary", raw: multi("mixed", "=?us-ascii?q?ab?=", plain), removed: true},
		{name: "end of another name", raw: "Content-Type: multipart/mixed; xboundary=b; (\n\n--b\n" + plain + "\n--b--\n", removed: true},
		{name: "boundary in a comment", raw: "Content-Type: multipart/mixed; (; boundary=b; )\n\n--b\n" + plain + "\n--b--\n", removed: true},
		{name: "unquoted boundary with an equals sign, cut", raw: "Content-Type: multipart/mixed; boundary=a=b\n\n--a=b\n" + plain + "\n--a\n" + html + "\n--a=b--\n", removed: true},
		{name: "unquoted boundary with an equals sign, cut, closing", raw: "Content-Type: multipart/mixed; boundary=a=b\n\n--a=b\n" + plain + "\n--a-- \t\n\n--a=b--\n", removed: true},
		{name: "unquoted boundary with an equals sign, cut, longer line", raw: "Content-Type: multipart/mixed; boundary=a=b\n\n--a=b\n" + plain + "\n--ac\n\n--a=b--\n", removed: true},
		{name: "unquoted boundary with an equals sign, cut, only hyphens", raw: "Content-Type: multipart/mixed; boundary=--=b\n\n----=b\n" + plain + "\n----\n\n----=b--\n", removed: true},
		{name: "unquoted boundary with an equals sign, cut, only hyphens, closing", raw: "Content-Type: multipart/mixed; boundary=--=b\n\n----=b\n" + plain + "\n------ \t\n\n----=b--\n", removed: true},
		{name: "unquoted boundary with an equals sign, cut, before the parts", raw: "Content-Type: multipart/mixed; boundary=a=b\n\n--a\n" + html + "\n--a=b\n" + plain + "\n--a=b--\n", removed: true},
		{name: "unquoted boundary with an equals sign, cut, in a header", raw: "Content-Type: multipart/mixed; boundary=a=b\n\n--a=b\n--a\n" + plain + "\n--a=b--\n", removed: true},
		{name: "inner boundary is the cut outer one", raw: "Content-Type: multipart/mixed; boundary=a=b\n\n--a=b\n" + multi("mixed", "a", plain) + "\n--a=b--\n", removed: true},
		{name: "inner boundary starts with the cut outer one", raw: "Content-Type: multipart/mixed; boundary=a=b\n\n--a=b\n" + multi("mixed", "ac", plain) + "\n--a=b--\n", removed: true},
		{name: "outer boundary starts with the cut inner one", raw: multi("mixed", "ac", "Content-Type: multipart/mixed; boundary=a=b\n\n--a=b\n"+plain+"\n--a=b--\n"), removed: true},
		{name: "unquoted boundary that starts with an equals sign", raw: "Content-Type: multipart/mixed; boundary==b\n\n--=b\n" + plain + "\n--=b--\n", removed: true},
		{name: "no parts", raw: mixed("b", "text\n"), removed: true},
		{name: "only the closing boundary", raw: mixed("b", "--b--\n"), removed: true},
		{name: "longer line in a part", raw: multi("mixed", "b", plain+"\n--b1\nmore"), removed: true},
		{name: "text after the closing hyphens", raw: mixed("b", "--b\n"+plain+"\n--b--x\n"), removed: true},
		{name: "boundary after the closing one", raw: multi("mixed", "b", plain) + "--b\n" + html, removed: true},
		{name: "outer boundary in a nested part", raw: multi("mixed", "a", multi("mixed", "b", plain+"\n--a x\n")), removed: true},
		{name: "longer line in a nested part", raw: multi("mixed", "a", plain, multi("mixed", "b", leaf("text/plain", "three\n--bx\nmore"))), want: "two", removed: true},
		{name: "nested without a closing boundary", raw: mixed("a", "--a\n"+mixed("b", "--b\n"+html)+"\n--a\n"+plain+"\n--a--\n"), want: "two", removed: true},
		{name: "same boundary twice", raw: multi("mixed", "b", multi("mixed", "b", plain)), removed: true},
		{name: "boundary that starts with the outer one", raw: multi("mixed", "b", multi("mixed", "b2", plain)), removed: true},
		{name: "boundary that the outer one starts with", raw: multi("mixed", "b2", plain, multi("mixed", "b", plain)), removed: true},
		{name: "part without a blank line", raw: mixed("b", "--b\nX-A: a\n--b\n"+plain+"\n--b--\n"), removed: true},
		{name: "encoded multipart", raw: strings.Replace(multi("mixed", "b", plain), "\n\n", "\nContent-Transfer-Encoding: base64\n\n", 1), removed: true},
		{name: "attached multipart", raw: multi("mixed", "a", plain, strings.Replace(multi("mixed", "b", html), "\n\n", "\nContent-Disposition: attachment\n\n", 1)), want: "two", removed: true},
		{name: "two dispositions", raw: multi("mixed", "b", plain, leaf("text/html", "x", "Content-Disposition: attachment", "Content-Disposition: inline")), want: "two", removed: true},
		{name: "related starts with another part", raw: strings.Replace(multi("related", "b", html, plain), "related;", `related; start="<r>";`, 1), removed: true},
		{name: "related starts with another part, malformed", raw: strings.Replace(multi("related", "b", html, plain), "related;", `related; type=text/html; start="<r>";`, 1), removed: true},
		{name: "doubt in an alternative", raw: multi("mixed", "a", leaf("text/plain", "three"), multi("alternative", "b", plain, leaf("text", "x"))), want: "three", removed: true},
		{name: "too deep", raw: multi("mixed", "top", deep), removed: true},
		{name: "as deep as allowed", raw: deep, want: "two"},
		{name: "too many parts", raw: multi("mixed", "b", slicesOf(plain, maxParts)...), removed: true},
		{name: "as many parts as allowed", raw: multi("mixed", "b", slicesOf(leaf("text/plain", ""), maxParts-1)...)},
		{name: "long header", raw: "X-A: " + strings.Repeat("a", maxHeaderBytes) + "\n" + plain, removed: true},
		{name: "long header of many lines", raw: strings.Repeat("X-A: a\n", maxHeaderBytes/8+1) + plain, removed: true},
		{name: "header as long as allowed", raw: strings.Repeat("X-A: a\n", maxHeaderBytes/8-10) + plain, want: "two"},
	})
}

func slicesText(format string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, format, i)
	}
	return b.String()
}

func slicesOf(part string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = part
	}
	return out
}

func TestLineBreaksThatAreNotCRLF(t *testing.T) {
	for name, raw := range map[string]string{
		"bare CR before a boundary":        "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n\r\none\r--b\r\n\r\ntwo\r\n--b--\r\n",
		"bare CR after a boundary":         "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n\r\none\r\n--b\rContent-Type: text/html\r\n\r\ntwo\r\n--b--\r\n",
		"boundary lines of two kinds":      "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n\r\none\n--b\n\ntwo\r\n--b--\r\n",
		"bare CR before a content type":    "Subject: a\rContent-Type: text/html\r\n\r\n<p>one</p>",
		"bare CRs that end the header":     "Subject: a\r\r<p>one</p>\r\n\r\ntwo",
		"bare CR before an empty line":     "Subject: a\r\n\r\r\nContent-Type: text/html\r\n\r\n<p>one</p>",
		"bare CR before a boundary header": "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nX-A: a\r--b\r\n\r\none\r\n--b--\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			if text, _, removed := messageText([]byte(raw), maxMessageBytes); text != "" || !removed {
				t.Errorf("text %q removed %v", text, removed)
			}
		})
	}
}

func TestSizeOfTheText(t *testing.T) {
	const limit = mailbackend.MaxTextBytes
	page := func(n int) string { return "<p>" + strings.Repeat("a", n-3) }
	html := func(n int) string { return leaf("text/html", page(n)) }
	words := func(n int) string { return strings.Repeat("a", n) }
	plain := leaf("text/plain", "Hello")
	encoded := base64.StdEncoding.EncodeToString([]byte(page(limit + 1)))
	checkTexts(t, maxMessageBytes, []textCase{
		{name: "html at the limit", raw: html(limit), want: words(limit - 3)},
		{name: "html over the limit", raw: html(limit + 1), removed: true, truncated: true},
		{name: "encoded html over the limit", raw: leaf("text/html", encoded, "Content-Transfer-Encoding: base64"), removed: true, truncated: true},
		{name: "html parts at the limit together", raw: multi("mixed", "b", html(limit-100), html(100)), want: words(limit-103) + "\n\n" + words(97)},
		{name: "html parts over the limit together", raw: multi("mixed", "b", html(limit-100), plain, html(101)), want: "Hello", removed: true, truncated: true},
		{name: "html that is not shown counts too", raw: multi("alternative", "b", html(limit), html(10)), removed: true, truncated: true},
		{name: "plain at the limit", raw: leaf("text/plain", words(limit)), want: words(limit)},
		{name: "plain over the limit", raw: leaf("text/plain", words(limit+1)), want: words(limit), truncated: true},
		{name: "plain far over the limit", raw: leaf("text/plain", words(maxDecoded+9)), want: words(limit), truncated: true},
		{name: "a character at the limit", raw: leaf("text/plain", words(limit-1)+"é"), want: words(limit - 1), truncated: true},
		{name: "line breaks count once", raw: leaf("text/plain", strings.Repeat("a\n", limit/2)), want: strings.Repeat("a\n", limit/2)},
		{name: "two plain parts over the limit", raw: multi("mixed", "b", leaf("text/plain", words(limit-3)), plain), want: words(limit-3) + "\n\nH", truncated: true},
	})
}

func TestMessageThatIsCut(t *testing.T) {
	html, plain := leaf("text/html", "<p>one</p>"), leaf("text/plain", "two")
	rest := "\n" + strings.Repeat("x", 100)
	cut := func(name, raw, after, want string, removed bool) {
		t.Run(name, func(t *testing.T) {
			raw := crlf(raw)
			text, truncated, gone := messageText([]byte(raw+crlf(after)), len(raw))
			if text != want || !truncated || gone != removed {
				t.Errorf("text %q truncated %v removed %v, want %q true %v", text, truncated, gone, want, removed)
			}
		})
	}
	open := func(kind, boundary string, parts ...string) string {
		return strings.TrimSuffix(multi(kind, boundary, parts...), "--"+boundary+"--\n")
	}
	cut("plain", plain, rest, "two", false)
	cut("plain in a character", plain+"\xc3", "\xa5", "two", false)
	cut("plain with an unknown encoding", leaf("text/plain", "two", "Content-Transfer-Encoding: x-other"), rest, "", true)
	cut("plain in doubt", "Content-Type: text/html\n"+plain, rest, "", true)
	cut("plain in base64", leaf("text/plain", "SGVsbG8gdGhlc", "Content-Transfer-Encoding: base64"), "mUh\n", "Hello the", false)
	cut("html", html, rest, "", true)
	cut("mixed", open("mixed", "b", html, plain, leaf("application/pdf", "x")), rest, "two", true)
	cut("in a boundary line", open("mixed", "b", plain)+"--b-", "-\n", "two\n", true)
	cut("open alternative", open("mixed", "a", plain, open("alternative", "b", leaf("text/plain", "other"))), "--b\n"+html, "two", true)
	cut("closed alternative", open("mixed", "a", multi("alternative", "b", plain)), rest, "two", true)
	cut("after the last part", multi("mixed", "b", plain), rest, "two", true)
	cut("in a header", "Subject: a\n", "Content-Type: text/html\n\nx", "", false)
}

func TestGetReadsTheWholeMessageUpToTheLimit(t *testing.T) {
	head := crlf("Content-Type: multipart/mixed; boundary=b\n\n--b\n" + leaf("text/plain", "Hello") + "\n--b\n" + leaf("text/html", "<p>there</p>") +
		"\n--b\n" + leaf("application/octet-stream", "", "Content-Disposition: attachment"))
	tail := "\r\n--b--\r\n"
	fill := maxMessageBytes - len(head) - len(tail)
	for _, honour := range []bool{true, false} {
		got, _ := getRaw(t, head+strings.Repeat("x", fill)+tail, honour)
		if got.Text != "Hello\n\nthere" || got.TextTruncated || got.HiddenTextRemoved {
			t.Errorf("at the limit, partial %v: text %q truncated %v removed %v", honour, short(got.Text), got.TextTruncated, got.HiddenTextRemoved)
		}
		got, _ = getRaw(t, head+strings.Repeat("x", fill+1)+tail, honour)
		if got.Text != "Hello" || !got.TextTruncated || !got.HiddenTextRemoved {
			t.Errorf("over the limit, partial %v: text %q truncated %v removed %v", honour, short(got.Text), got.TextTruncated, got.HiddenTextRemoved)
		}
	}
}

func TestSubjects(t *testing.T) {
	for _, tc := range []struct {
		name, header, want string
		removed            bool
		others             bool // it has other lines, which the answer to a Subject-only fetch must not have
	}{
		{name: "one line", header: "Subject: Hello\r\n\r\n", want: "Hello"},
		{name: "any case", header: "SUBJECT:Hello\r\n\r\n", want: "Hello"},
		{name: "none", header: "\r\n"},
		{name: "folded", header: "Subject: Hello\r\n there\r\n\tyou\r\n\r\n", want: "Hello there you"},
		{name: "folded after the name", header: "Subject:\r\n Hello\r\n\r\n", want: "Hello"},
		{name: "next field", header: "Subject: Hello\r\nTo: Ada\r\n\r\n", want: "Hello", others: true},
		{name: "first of two", header: "Subject: Hello\r\nSubject: there\r\n\r\n", want: "Hello", removed: true},
		{name: "first of two, folded", header: "Subject: Hello\r\nTo: Ada\r\nSubject:\r\n there\r\n\r\n", want: "Hello", removed: true, others: true},
		{name: "empty, then another", header: "Subject:\r\nSubject: there\r\n\r\n", removed: true},
		{name: "space before the colon", header: "Subject \t: Hello\r\n\r\n", want: "Hello"},
		{name: "space before the colon, then another", header: "Subject : Hello\r\nSubject: there\r\n\r\n", want: "Hello", removed: true},
		{name: "tab before the colon of the second", header: "Subject: Hello\r\nSubject\t: there\r\n\r\n", want: "Hello", removed: true},
		{name: "indented first line", header: " Subject: Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "indented first line, tab", header: "\tSubject: Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "longer name", header: "Subject-A: Hello\r\nA Subject: Hello\r\nSubject: there\r\n\r\n", want: "there", others: true},
		{name: "space before the colon, one line", header: "Subject : Lunch\r\n\r\n", want: "Lunch"},
		{name: "colon on the next line", header: "Subject\r\n: Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "colon on the next line, indented", header: "Subject\r\n : Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "form feed before the colon", header: "Subject\f: Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "vertical tab before the name", header: "\vSubject: Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "vertical tab before the second name", header: "Subject: Hello\r\n\v \tSUBJECT \f: there\r\n\r\n", want: "Hello", removed: true},
		{name: "form feed, no other subject", header: "\fSubject: Hello\r\n\r\n", removed: true},
		{name: "line with no colon", header: "Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "NUL in the subject", header: "Subject: Hello\x00 there\r\n\r\n", want: "Hello there", removed: true},
		{name: "NUL in the folded line", header: "Subject: Hello\r\n \x00there\r\n\r\n", want: "Hello there", removed: true},
		{name: "NUL in the name", header: "Sub\x00ject: Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "NUL after the name", header: "Subject\x00: Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "NUL in another field", header: "X-A: a\x00\r\nSubject: Hello\r\n\r\n", want: "Hello", others: true},
		{name: "bare CR in the subject", header: "Subject: Hello\rthere\r\n\r\n", want: "Hello there", removed: true},
		{name: "bare CR before the line break", header: "Subject: Hello\r\r\n\r\n", want: "Hello", removed: true},
		{name: "bare CR in the folded line", header: "Subject: Hello\r\n there\r \r\n\r\n", want: "Hello there", removed: true},
		{name: "bare CR in the name", header: "Sub\rject: Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "bare CR before a subject", header: "X-A: a\rSubject: Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "bare CR before a subject, folded", header: "X-A: a\r\n b\rc\r\vsubject: Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "bare CR before a subject, colon on the next line", header: "X-A: a\rSubject\r\n: Hello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "bare CR before the empty line", header: "Subject: Hello\r\n\r\r\nSubject: there\r\n\r\n", want: "Hello", removed: true},
		{name: "bare CR in another field", header: "X-A: a\rb\r\nSubject: Hello\r\n\r\n", want: "Hello", others: true},
		{name: "bare CR and a folded line in another field", header: "X-A: a\r subject: b\r\n c\r\tsubject: d\r\nSubject: Hello\r\n\r\n", want: "Hello", others: true},
		{name: "LF line breaks", header: "Subject: Hello\n there\n\n", want: "Hello there"},
		{name: "names in a signature", header: "DKIM-Signature: v=1; h=From:To:\r\n\tSubject:Date;\r\n Subject : a\r\nSubject: Hello\r\n\r\n", want: "Hello", others: true},
		{name: "mbox line", header: "From ada@example.com Thu Dec 24 08:00:00 2026\r\nSubject: Hello\r\n\r\n", want: "Hello", others: true},
		{name: "mbox line with no time", header: "From ada@example.com\r\nSubject: Hello\r\n\r\n", want: "Hello", others: true},
		{name: "mbox line, then a line with no colon", header: "From ada@example.com\r\nHello\r\nSubject: there\r\n\r\n", want: "there", removed: true},
		{name: "mbox line that is not the first", header: "Subject: Hello\r\nFrom ada@example.com\r\n\r\n", want: "Hello", removed: true},
		{name: "odd names", header: "X-A:\r\n:\r\nx a: b\r\nX-\xe5: c\r\nThread-Topic: d\r\nSubject: Hello\r\n\r\n", want: "Hello", others: true},
		{name: "same twice", header: "Subject: Hello\r\nX-A: a\r\nsubject:\r\n Hello\r\n\r\n", want: "Hello", others: true},
		{name: "after the header", header: "Subject: Hello\r\n\r\nSubject: there\r\n", want: "Hello"},
		{name: "folded line of another field", header: "Subject: Hello\r\nX-A: a\r\n there\r\n\r\n", want: "Hello", others: true},
		{name: "long header", header: "Subject: Hello\r\nX-A: " + strings.Repeat("a", maxHeaderBytes) + "\r\n\r\n", want: "Hello", removed: true},
		{name: "at the limit", header: "Subject: " + strings.Repeat("a", maxSubject) + "\r\n\r\n", want: strings.Repeat("a", maxSubject)},
		{name: "over the limit", header: "Subject: " + strings.Repeat("a", maxSubject+1) + "\r\n\r\n", want: strings.Repeat("a", maxSubject), removed: true},
		{name: "over the limit, two bytes for a letter", header: "Subject: " + strings.Repeat("å", maxSubject+1) + "\r\n\r\n", want: strings.Repeat("å", maxSubject), removed: true},
		{name: "encoded UTF-8", header: "Subject: Re: =?utf-8?B?YmzDpWLDpnI=?= x\r\n\r\n", want: "Re: blåbær x"},
		{name: "encoded words over two lines", header: "Subject: =?UTF-8?Q?bl=C3=A5?=\r\n =?UTF-8?Q?b=C3=A6r?=\r\n\r\n", want: "blåbær"},
		{name: "windows-1252", header: "Subject: =?windows-1252?Q?it=92s?=\r\n\r\n", want: "it’s"},
		{name: "windows-1252 named latin 1", header: "Subject: =?ISO-8859-1?Q?it=92s_bl=E5?=\r\n\r\n", want: "it’s blå"},
		{name: "charset with a language", header: "Subject: =?utf-8*da?Q?bl=C3=A5?=\r\n\r\n", want: "blå"},
		{name: "windows-1252 named latin 1, with a language", header: "Subject: =?iso-8859-1*en?Q?it=92s?=\r\n\r\n", want: "it’s"},
		{name: "iso-2022-jp", header: "Subject: =?iso-2022-jp?B?GyRCRnxLXBsoQg==?=\r\n\r\n", want: "日本"},
		{name: "unknown charset", header: "Subject: =?utf-7?Q?a?=\r\n b\r\n\r\n", want: "=?utf-7?Q?a?= b"},
		{name: "raw UTF-8", header: "Subject: blåbær\r\n\r\n", want: "blåbær"},
		{name: "raw invalid bytes", header: "Subject: a\xffb\r\n\r\n", want: "a\uFFFDb"},
		{name: "line breaks in an encoded word", header: "Subject: =?utf-8?Q?a=0D=0Ab=0Ac=0Dd=E2=80=A8e=0A?=\r\n\r\n", want: "a b c d e"},
		{name: "characters that draw nothing", header: "Subject: =?utf-8?Q?Hel=E2=80=8Blo?=\r\n\r\n", want: "Hello", removed: true},
		{name: "characters that draw nothing, raw", header: "Subject: Hel" + zw + "lo\r\n\r\n", want: "Hello", removed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, full := range []bool{true, false} {
				want := tc.removed || (tc.others && !full)
				if got, removed := subjectOf([]byte(tc.header), full); got != tc.want || removed != want {
					t.Errorf("full %v: subject %q removed %v, want %q %v", full, got, removed, tc.want, want)
				}
			}
		})
	}
}

// slow is more time than a message of the largest size may take.
var slow = 10 * time.Second

// Messages made to need much work are read in one pass, or a few.
func TestLargeMessagesTakeBoundedTime(t *testing.T) {
	repeat := func(s string) string { return strings.Repeat(s, maxMessageBytes/len(s)) }
	inner := "Content-Type: multipart/mixed; boundary="
	nested, cuts := "", ""
	for i := range maxDepth {
		cuts += fmt.Sprintf("%s%s%02d=\n\n--%[2]s%02[3]d=\n", inner, strings.Repeat("-", 60), i)
		nested += fmt.Sprintf("%sx%02d\n\n--x%02d\n", inner, i, i)
	}
	for name, raw := range map[string]string{
		"hyphens":                  inner + "b\n\n--b\n\n" + repeat("--"),
		"lines of hyphens":         inner + "b\n\n--b\n\n" + repeat("--\n"),
		"nested, near misses":      nested + "\n" + repeat("--x\n"),
		"many parts":               inner + "b\n\n" + repeat("--b\n\n"),
		"nested, cut boundaries":   cuts + "\n" + strings.Repeat("--\n", 2000000),
		"meta tags":                "Content-Type: text/html\n\n" + repeat("<meta "),
		"meta tags in a quote":     "Content-Type: text/html\n\n" + strings.Repeat("<meta a=\"'", 400000),
		"closed meta tags":         "Content-Type: text/html\n\n" + strings.Repeat("<meta>", 600000),
		"names of charsets":        "Content-Type: text/html\n\n<meta " + strings.Repeat("charset=l1 ", 90000),
		"base64 of nothing":        "Content-Type: text/html\nContent-Transfer-Encoding: base64\n\n" + repeat("*"),
		"quoted-printable":         "Content-Type: text/html\nContent-Transfer-Encoding: quoted-printable\n\n" + repeat("=\n"),
		"long header":              repeat("Content-Type: a\n"),
		"different values":         inner + "b\n\n" + strings.Repeat("--b\n"+slicesText("Content-ID: %d\nContent-Type: %[1]d\n", 25000)+"\n", 24),
		"unclear bytes":            "Content-Type: text/html\n\n" + repeat("<p a=b>\xff"),
		"nested styles":            "Content-Type: text/html\n\n" + "<img alt=\xff><svg>" + strings.Repeat("<style>", 400) + strings.Repeat("a<g/>", 200000),
		"style tests":              "Content-Type: text/html\n\n" + "<img alt=\xff><style>" + strings.Repeat("[a]\\a", 200000),
		"escapes":                  "Content-Type: text/html; charset=iso-2022-jp\n\n" + repeat("\x1b$B!!\x1b(Ba"),
		"cut boundary":             inner + "a=b\n\n--a=b\n\n" + repeat("--a "),
		"one line":                 "Content-Type: text/plain\n\n" + repeat("a"),
		"quoted-printable, 1 line": "Content-Type: text/plain\nContent-Transfer-Encoding: quoted-printable\n\n" + repeat("=3D"),
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			checkResult(t, []byte(raw), maxMessageBytes)
			if took := time.Since(start); took > slow {
				t.Errorf("took %v", took)
			}
		})
	}
}

// A page takes no more than a page of its size may, in each place that reads it: for
// characters that are unclear, for styles that test an attribute, and for its text.
func TestMessageTextStopsAtTheParserLimit(t *testing.T) {
	page := "<p>" + slicesText("<b id=%d>", 400)
	page += strings.Repeat("<p>x", (mailbackend.MaxTextBytes-1000-len(page))/4)
	small := "<p>" + slicesText("<b id=%d>", 100) + strings.Repeat("<p>x", 40)
	html, plain := "Content-Type: text/html; charset=utf-8\n\n", "Content-Type: text/plain\n\nMARKER-1\n"
	var parts []string
	for range 500 {
		parts = append(parts, html+"<img alt=\xff>"+small)
	}
	for name, raw := range map[string]string{
		"text":              html + page,
		"unclear character": html + "<img alt=\xff>" + page,
		"in another part":   multi("mixed", "b", html+"<img alt=\xff><p>x", html+page),
		"many parts":        multi("mixed", "b", parts...),
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			text, truncated, removed := messageText([]byte(raw), maxMessageBytes)
			if took := time.Since(start); took > slow {
				t.Errorf("took %v", took)
			}
			if text != "" || truncated || !removed {
				t.Errorf("text %s truncated %v removed %v, want none, false, true", short(text), truncated, removed)
			}
		})
	}
	text, _, removed := messageText([]byte(multi("mixed", "b", plain, html+page)), maxMessageBytes)
	if strings.TrimSpace(text) != "MARKER-1" || !removed {
		t.Errorf("next to plain text: text %s removed %v", short(text), removed)
	}
}

// The parts of a message share the limits of one page, also in the look for unclear
// characters.
func TestThePartsOfAMessageShareOneLimit(t *testing.T) {
	page := "<img alt=\uFFFD><p>" + slicesText("<b id=%d>", 100) + strings.Repeat("<p>x", 20)
	pages := func(n int) ([]string, []bool) {
		return slices.Repeat([]string{page}, n), slices.Repeat([]bool{true}, n)
	}
	if !clearMarkup(pages(1)) {
		t.Error("one page is over the limit")
	}
	if clearMarkup(pages(50)) {
		t.Error("50 pages are below the limit of one message")
	}
}

type cancelAfter struct {
	context.Context
	left int
}

func (c *cancelAfter) Err() error {
	if c.left <= 0 {
		return context.Canceled
	}
	c.left--
	return nil
}

func TestMessageTextContextStopsWhenCancelled(t *testing.T) {
	done, cancel := context.WithCancel(context.Background())
	cancel()

	raw := []byte("Content-Type: text/html; charset=utf-8\r\n\r\n<p>Hello</p>")
	if text, _, _, err := messageTextContext(done, raw, maxMessageBytes); !errors.Is(err, context.Canceled) || text != "" {
		t.Fatalf("done ctx: text %q, err %v", text, err)
	}

	// Cancelling while checking unclear markup stops early.
	unclear := []byte("Content-Type: text/html; charset=utf-8\r\n\r\n<img alt=\xff>" + strings.Repeat("<p>some words</p>", 2000))
	if text, _, _, err := messageTextContext(&cancelAfter{Context: context.Background(), left: 4}, unclear, maxMessageBytes); !errors.Is(err, context.Canceled) || text != "" {
		t.Fatalf("unclear cancel: text %q, err %v", text, err)
	}

	// Cancelling while reading visible HTML stops early.
	clean := []byte("Content-Type: text/html; charset=utf-8\r\n\r\n<style>.a{color:red}</style>" + strings.Repeat("<p class=a>some words</p>", 2000))
	if text, _, _, err := messageTextContext(&cancelAfter{Context: context.Background(), left: 8}, clean, maxMessageBytes); !errors.Is(err, context.Canceled) || text != "" {
		t.Fatalf("visible cancel: text %q, err %v", text, err)
	}
}

func TestClearMarkupStopsWhenCancelled(t *testing.T) {
	pages := []string{"<img alt=\ufffd>" + strings.Repeat("<p>some words</p>", 2000)}
	ctx := &cancelAfter{Context: context.Background(), left: 1}
	if clear, err := clearMarkupContext(ctx, pages, []bool{true}); !errors.Is(err, context.Canceled) || clear {
		t.Fatalf("clear %v, err %v, want false and context.Canceled", clear, err)
	}
}

// closeConn calls closed before it closes the connection.
type closeConn struct {
	net.Conn
	closed func()
}

func (c closeConn) Close() error {
	c.closed()
	return c.Conn.Close()
}

// The connection closes when the whole message is there, so a cancel from then on
// must stop the reading of its text.
func TestGetStopsWhenCancelledAfterTheFetch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	backend, _ := replyBackend(t, "Subject: hello\r\nContent-Type: text/html\r\n\r\n", "<p>Hello</p>\r\n")
	backend.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return closeConn{Conn: conn, closed: cancel}, nil
	}
	got, err := backend.Get(ctx, "ada", "4.8")
	if !errors.Is(err, context.Canceled) || got.Text != "" || got.Subject != "" {
		t.Fatalf("got %+v, err %v, want no message and context.Canceled", got, err)
	}
	if got, err = backend.Get(context.Background(), "ada", "4.8"); err != nil || got.Text != "Hello" {
		t.Fatalf("after the cancel: got %+v, err %v", got, err)
	}
}

func checkResult(t *testing.T, raw []byte, limit int) {
	t.Helper()
	text, truncated, _ := messageText(raw, limit)
	if len(text) > mailbackend.MaxTextBytes {
		t.Errorf("text is %d bytes", len(text))
	}
	if !utf8.ValidString(text) {
		t.Error("text is not valid UTF-8")
	}
	if len(raw) > limit && !truncated {
		t.Error("a cut message is not reported as truncated")
	}
}

func FuzzMessageText(f *testing.F) {
	html, plain := leaf("text/html; charset=iso-8859-1", styled), leaf("text/plain", "other")
	for _, raw := range []string{
		"", "\n", plain, html,
		multi("alternative", "b", plain, html),
		multi("mixed", "a", multi("related", "b", multi("alternative", "c", plain, html), leaf("image/png", "x", "Content-ID: <i>"))),
		multi("digest", "b", "\nSubject: a\n\nb"),
		leaf("text/html", base64.StdEncoding.EncodeToString([]byte(styled)), "Content-Transfer-Encoding: base64"),
		leaf("text/html; charset=utf-16", "=FF=FE<=00", "Content-Transfer-Encoding: quoted-printable"),
		leaf("text/plain; charset=(x", "a", "Content-Disposition: inline; filename=a"),
	} {
		f.Add([]byte(raw), 1<<20)
		f.Add([]byte(crlf(raw)), len(raw)/2)
	}
	f.Fuzz(func(t *testing.T, raw []byte, limit int) {
		start := time.Now()
		checkResult(t, raw, max(limit, 0))
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%d bytes took %v", len(raw), took)
		}
		if subject, _ := subjectOf(raw, limit%2 == 0); !utf8.ValidString(subject) || strings.ContainsAny(subject, "\r\n") {
			t.Errorf("subject %q", subject)
		}
	})
}
