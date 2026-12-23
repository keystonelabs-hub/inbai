// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// slow is far more than any of these inputs takes. It only catches work that grows with
// the square of the input.
const slow = 20 * time.Second

func timed(t *testing.T, src string) (text string, removed bool) {
	t.Helper()
	start := time.Now()
	text, removed = HTML(src)
	if took := time.Since(start); took > slow {
		t.Errorf("HTML took %v for %d bytes", took, len(src))
	}
	return text, removed
}

func TestHTMLFailsClosedOnDeepNesting(t *testing.T) {
	src := strings.Repeat("<div>", 100_000) + "MARKER-1" + strings.Repeat("</div>", 100_000)
	if text, removed := timed(t, src); text != "" || !removed {
		t.Errorf("HTML = %d bytes, %v; want no text, true", len(text), removed)
	}
	// Inline elements are closed and opened again by the parser at each block.
	src = strings.Repeat("<b><i>", 50_000) + "<p>MARKER-1</p>"
	if text, removed := timed(t, src); text != "" || !removed {
		t.Errorf("HTML = %d bytes, %v; want no text, true", len(text), removed)
	}
}

func TestHTMLFailsClosedOnTooMuchSelectorWork(t *testing.T) {
	var b strings.Builder
	b.WriteString("<style>")
	for i := range 4000 {
		fmt.Fprintf(&b, "div div div span.c%d ~ span{color:#111}\n", i)
	}
	b.WriteString("</style><div><div><div>")
	for range 4000 {
		b.WriteString("<span>x</span>")
	}
	b.WriteString("MARKER-1</div></div></div>")
	if text, removed := timed(t, b.String()); text != "" || !removed {
		t.Errorf("HTML = %d bytes, %v; want no text, true", len(text), removed)
	}
}

func TestHTMLFailsClosedOnTooManyRules(t *testing.T) {
	src := "<style>" + strings.Repeat("a,", 200_000) + "a{color:red}</style><p>MARKER-1</p>"
	if text, removed := timed(t, src); text != "" || !removed {
		t.Errorf("HTML = %d bytes, %v; want no text, true", len(text), removed)
	}
}

func TestHTMLHandlesHardInputFast(t *testing.T) {
	const mib = 1 << 20
	fill := func(unit string) string { return strings.Repeat(unit, mib/len(unit)) }
	for name, src := range map[string]string{
		"paragraphs":            fill(`<p style="color:#333;font-size:14px">Some text with a <a href="https://example.com/a">link</a>.</p>` + "\n"),
		"plain text":            fill("word "),
		"table cells":           "<table>" + fill("<tr><td>a</td><td bgcolor=#eeeeee>b</td></tr>") + "</table>",
		"open brackets":         fill("<"),
		"open tags":             fill("<a "),
		"open comments":         fill("<!--"),
		"entities":              fill("&amp;&#x41;&bogus;&"),
		"attributes":            "<p " + fill("a=b ") + ">x</p>",
		"long style attribute":  `<p style="` + fill("color:red;") + `">x</p>`,
		"open parentheses":      `<p style="width:` + fill("(") + `">x</p>`,
		"nested calc":           `<p style="width:` + fill("calc(") + `">x</p>`,
		"nested not":            "<style>" + fill(":not(") + "{color:red}</style><p>x</p>",
		"long selector":         "<style>" + fill("a ") + "{color:red}</style><a><a>x</a></a>",
		"sibling selector":      "<style>" + strings.Repeat("* ~ ", 30) + "*{color:red}</style>" + fill("<i>x</i>"),
		"descendant selector":   "<style>" + strings.Repeat("* ", 30) + "b{color:red}</style>" + strings.Repeat("<div>", 400) + fill("<i>x</i>"),
		"open braces":           "<style>" + fill("a{") + "</style><p>x</p>",
		"nested media":          "<style>" + fill("@media screen{") + "</style><p>x</p>",
		"open strings":          "<style>" + fill(`a{b:"`) + "</style><p>x</p>",
		"css comments":          "<style>" + fill("/*/") + "</style><p>x</p>",
		"css escapes":           `<p style="` + fill(`\0`) + `">x</p>`,
		"many classes":          "<style>.a{color:red}</style><p class=\"" + fill("a b ") + "\">x</p>" + fill("<i class=a>x</i>")[:mib/4],
		"many style elements":   fill("<style>.a{color:red}</style><i class=a>x</i>"),
		"many rules that may":   "<style>@supports (a:b){" + strings.Repeat("i{color:red}", 2000) + "}</style>" + strings.Repeat("<i>x</i>", 2000),
		"many links":            fill(`<a href="https://example.com/">`),
		"long link address":     `<a href="https://example.com/` + fill("a") + `">x</a>`,
		"invisible characters":  fill("\u200B\u2800\u200D\uFE0F"),
		"invalid bytes":         fill("\xff\xc0<\x80"),
		"line breaks":           fill("<br>"),
		"unclosed formatting":   fill("<b>x<p>"),
		"misnested tables":      fill("<table><td><table>"),
		"select and option":     fill("<select><option>x"),
		"svg and math":          fill("<svg><math><mi>x"),
		"template and noscript": fill("<template><noscript>x"),
	} {
		t.Run(name, func(t *testing.T) {
			text, _ := timed(t, src)
			if !utf8.ValidString(text) {
				t.Error("the text is not valid UTF-8")
			}
			if again, more := Clean(text); again != text || more {
				t.Error("Clean changes the text")
			}
		})
	}
}

func TestHTMLReadsAFullSizeMessage(t *testing.T) {
	row := `<tr><td class="cell" style="padding:8px;color:#333333"><p>Line with <b>bold</b> and a <a href="https://example.com/a">link</a>.</p></td></tr>` + "\n"
	src := "<html><head><style>.cell{font-size:14px} td p{margin:0} .cell a{color:#1a73e8}</style></head><body><table>" +
		strings.Repeat(row, (1<<20)/len(row)) + "</table><p>MARKER-END</p></body></html>"
	text, removed := timed(t, src)
	if removed || !strings.HasSuffix(text, "MARKER-END") || !strings.HasPrefix(text, "Line with bold and a link (https://example.com/a).") {
		t.Errorf("HTML = %d bytes, removed %v, starts %.60q", len(text), removed, text)
	}
}

var fuzzSeeds = []string{
	"",
	"plain text",
	newsletter,
	`<p>one</p><div style="display:none">two</div>`,
	`<style>.a{display:none} @media screen{#b{color:#fff}} @supports (x:y){i{opacity:0}}</style><p class=a>x</p><p id=b>y</p><i>z</i>`,
	`<a href="https://example.com/?q=1">link</a><a href="javascript:x">js</a><a href=mailto:a@example.com>a@example.com</a>`,
	`<table bgcolor=#000><tr><td><font color=white size=1>x</font></td></tr></table>`,
	`<div style="font:0/0 a;color:rgba(0,0,0,.01);transform:scale(0);clip-path:inset(50%)">x</div>`,
	`<div style="position:absolute;left:-9999px;clip:rect(0 0 0 0);text-indent:calc(-1px * 999)">x</div>`,
	`<svg><style>.a{}</style><text>x</text></svg><math><mi>x</mi></math><iframe>x</iframe><noscript>y</noscript>`,
	`<details><summary>a</summary>b</details><dialog>c</dialog><template>d</template><select><option>e</select>`,
	`<pre>  a
   b</pre><ul><li>one<li>two</ul><br><br><h1>t</h1>`,
	"<p>z\u200Bw \U000E0041 \u202Eabc \U0001F468\u200D\U0001F469\u200D\U0001F467 \u2764\uFE0F می\u200Cخواهم</p>",
	"<p>\xff\xfe</p><!-- c --><!DOCTYPE html>",
	`<style>a:not(.b):nth-child(2n+1) > b ~ i, [x^="y" i], *|c, d::before{color:red !important}</style>`,
	`<div style="d\69splay:n\6f ne;/**/color:var(--x);background:url(x) #fff">x</div>`,
	strings.Repeat("<div>", 600) + "deep",
	`<b><i><p>x</b></i></p><table><p>y<td>z</table>`,
}

func FuzzHTML(f *testing.F) {
	for _, seed := range fuzzSeeds {
		f.Add(seed)
	}
	for _, row := range hiddenRows {
		f.Add(row.src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		text, _ := HTML(src)
		if !utf8.ValidString(text) {
			t.Fatalf("the text is not valid UTF-8: %q", text)
		}
		if again, more := Clean(text); again != text || more {
			t.Fatalf("Clean changes the text %q to %q", text, again)
		}
		if text != strings.TrimSpace(text) {
			t.Fatalf("the text is not trimmed: %q", text)
		}
		if strings.Contains(text, "\n\n\n") {
			t.Fatalf("the text has two blank lines in a row: %q", text)
		}
		if preview := Preview(text); utf8.RuneCountInString(preview) > previewRunes || preview != strings.TrimSpace(preview) {
			t.Fatalf("bad preview %q", preview)
		}
	})
}

func FuzzClean(f *testing.F) {
	for _, seed := range []string{"", "plain", "a\u200Bb", "\uFE0F\uFE0Fa\uFE0F", "می\u200Cخواهم", "\u2800\u2800\u200B\u2800", "\xff", "\U0001F468\u200D\U0001F469", "ក\u200C\u17B4ក"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out, _ := Clean(s)
		if !utf8.ValidString(out) {
			t.Fatalf("Clean(%q) is not valid UTF-8", s)
		}
		if again, more := Clean(out); again != out || more {
			t.Fatalf("Clean(%q) = %q, and Clean of that = %q, %v", s, out, again, more)
		}
	})
}

// The parts of one message share one budget of work, so many parts cannot take many
// times the work of one. When it runs out, no part gives text.
func TestPartsShareOneBudget(t *testing.T) {
	var b strings.Builder
	b.WriteString("<style>")
	for i := range 50 {
		fmt.Fprintf(&b, "div div div span.c%d ~ span{color:#111}\n", i)
	}
	b.WriteString("</style><div><div><div>")
	for range 50 {
		b.WriteString("<span>x</span>")
	}
	b.WriteString("MARKER-1</div></div></div>")
	one := b.String()
	if text, removed := HTML(one); !strings.Contains(text, "MARKER-1") || removed {
		t.Fatalf("one part: HTML = %d bytes, %v; want its text", len(text), removed)
	}
	parts := make([]string, 400)
	for i := range parts {
		parts[i] = one
	}
	start := time.Now()
	texts, removed := Parts(parts)
	if took := time.Since(start); took > slow {
		t.Errorf("Parts took %v", took)
	}
	if !removed || len(texts) != len(parts) {
		t.Fatalf("Parts = %d texts, %v; want %d, true", len(texts), removed, len(parts))
	}
	for i, text := range texts {
		if text != "" {
			t.Fatalf("part %d has text, want none", i)
		}
	}
}

func TestPartsFailsClosedWhenOnePartCannotBeRead(t *testing.T) {
	deep := strings.Repeat("<div>", 100_000) + "MARKER-2"
	texts, removed := Parts([]string{"<p>MARKER-1</p>", deep})
	if len(texts) != 2 || texts[0] != "" || texts[1] != "" || !removed {
		t.Errorf("Parts = %q, %v; want no text, true", texts, removed)
	}
}
