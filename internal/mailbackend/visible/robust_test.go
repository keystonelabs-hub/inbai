// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// slow is far more than any of these inputs takes. It only catches work that grows with
// the square of the input.
var slow = 20 * time.Second

// withRace is true when the race detector is on.
var withRace bool

// large is called first in a test that reads so much that it takes minutes with the race
// detector. The package starts no goroutine, so the detector has nothing to find in it, and
// every run without the detector still has the test.
func large(t *testing.T) {
	t.Helper()
	if withRace {
		t.Skip("too slow with the race detector; runs without it")
	}
}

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

// lowBoxes is a card with n times deep boxes in each other, each with text at its bottom.
func lowBoxes(style string, n, deep int) string {
	one := strings.Repeat(`<div style="`+style+`">a b`, deep) + strings.Repeat(`<p style="position:absolute;bottom:0">x y z</p></div>`, deep)
	return `<div style="overflow:hidden;height:100px;width:300px">` + strings.Repeat(one, n) + `</div>`
}

func TestHTMLHandlesHardInputFast(t *testing.T) {
	large(t)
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
		"mixed open brackets":   `<p style="` + fill("([{") + `">x</p>`,
		"blocks in a value":     `<p style="` + fill("{}") + `">x</p>`,
		"blocks in a property":  "<style>a{--b:" + fill("{}") + "}</style><p>x</p>",
		"open addresses":        "<style>" + fill("a{b:url(") + "</style><p>x</p>",
		"nested calc":           `<p style="width:` + fill("calc(") + `">x</p>`,
		"nested images":         `<p style='background:` + strings.Repeat("image-set(", 50000) + `"a"` + strings.Repeat(")", 50000) + `'>x</p>`,
		"nested light-dark":     `<p style='background:` + strings.Repeat("image-set(light-dark(none,", 25000) + "url(a)" + strings.Repeat("))", 25000) + ` white'>x</p>`,
		"nested colours":        `<p style='background:` + strings.Repeat("light-dark(red,", 50000) + "red" + strings.Repeat(")", 50000) + `'>x</p>`,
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
		"floats with low text":  lowBoxes("position:relative;float:left", 100, 30),
		"boxes with low text":   lowBoxes("position:relative", 4, 400),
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

// One long text in a box with a height takes time in step with its length, with a font whose
// letter widths are known and with one whose widths are not.
func TestHTMLReadsALongTextInABoxFast(t *testing.T) {
	large(t)
	const mib = 1 << 20
	fill := func(unit string) string { return strings.Repeat(unit, mib/len(unit)) }
	texts := map[string]string{
		"signs that each may end a line": fill("漢"),
		"short words":                    fill("a "),
		"words":                          fill("hello there friend "),
		"one word":                       fill("a"),
		"long words between signs":       fill(strings.Repeat("a", 50_000) + "漢"),
		"hyphens":                        fill("a-"),
		"spaces that do not break":       fill("a\u00A0") + "漢",
		"letters and signs in turn":      fill("a漢"),
	}
	for _, font := range []string{"Arial", "Lato"} {
		for name, text := range texts {
			t.Run(font+", "+name, func(t *testing.T) {
				box := `<div style="width:300px;height:100px;overflow:hidden;font:16px/20px ` + font + `,sans-serif">`
				got, removed := timed(t, "<p>start</p>"+box+text+"</div><p>end</p>")
				if !strings.HasPrefix(got, "start") || !strings.HasSuffix(got, "end") || len(got) > 400 || !removed {
					t.Errorf("HTML = %.40q of %d bytes, %v; want the text around the box and its first lines at most, true", got, len(got), removed)
				}
			})
		}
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
	dark + `<div class=b><p class=t>x</div>`, swap + `<a class=d href="https://a.example"><img></a>\tx y<p class=m>x<p>y`,
	`<style>@media (400px<=width<1e9px),not (hover){p{float:left;padding:1px 2px;@media (dark){top:0}}}</style><p>x`,
	`<style>:root{color-scheme:light dark}p{width:calc(50vw - 9em);height:min(9dvh,1cqw)}@media (min-width:50vw){p{color:canvastext}}</style><p>x`,
	`<div style="display:inline-flex;flex-direction:column-reverse;gap:1px 2em;height:9px;overflow:hidden">x<p style=order:-1>y<ul><li>z</ul></div>`,
	`<style>@media (max-width:9px){.x{display:none}}</style><table><tr><td>x<td class=x>y<td>z</table>`,
	`<table><colgroup span=2 style=visibility:collapse><tr><td rowspan=0 colspan=3>x<td>y</table>`,
	"<p>\u1820\u180B\u200D\u1820 \u180Fx</p>",
}

func FuzzHTML(f *testing.F) {
	for _, seed := range fuzzSeeds {
		f.Add(seed)
	}
	for _, row := range hiddenRows {
		f.Add(row.src)
	}
	f.Add("<style>t~t{color:red}</style><p>" + strings.Repeat("<name>", 520) + "x<t>y<br>z<t>v</p>w")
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
	for _, seed := range []string{"", "plain", "a\u200Bb", "\uFE0F\uFE0Fa\uFE0F", "می\u200Cخواهم", "\u2800\u2800\u200B\u2800", "\xff", "\U0001F468\u200D\U0001F469", "ក\u200C\u17B4ក", "\u1820\u180B\u200D\u1820\u2800\u180B\u2800\u2800"} {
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

// peak runs f and returns how long it took and the most heap that was in use, in MiB.
func peak(f func()) (took time.Duration, mib uint64) {
	runtime.GC()
	stop, most := make(chan struct{}), make(chan uint64)
	go func() {
		var top uint64
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			top = max(top, m.HeapAlloc)
			select {
			case <-stop:
				most <- top
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	}()
	start := time.Now()
	f()
	took = time.Since(start)
	close(stop)
	return took, <-most >> 20
}

// A message of the largest size must not take much time or memory, whatever is in it.
func TestPartsWorkIsLimited(t *testing.T) {
	large(t)
	const size = 1 << 20
	fill := func(head, row, tail string) string {
		return head + strings.Repeat(row, (size-len(head)-len(tail))/len(row)) + tail
	}
	split := func(n int, head, row string) []string {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = head + strings.Repeat(row, max(1, (size/n-len(head))/len(row)))
		}
		return parts
	}
	rules := func(n int, format string) string {
		var b strings.Builder
		b.WriteString("<style>")
		for i := range n {
			fmt.Fprintf(&b, format, 300+i)
		}
		return b.String() + "</style>"
	}
	row := `<tr><td class="cell" style="padding:8px;color:#333333"><p>Line with <b>bold</b> and a <a href="https://example.com/a">link</a>.</p></td></tr>`
	usual := `<style>.cell{font-size:14px}@media (max-width:600px){.cell{padding:0!important}}@media (max-width:480px){.cell{width:100%!important}}` +
		`@media (prefers-color-scheme:dark){.cell{background:#111!important;color:#eee!important}}</style>`
	for _, c := range []struct {
		name  string
		parts []string
		kept  bool // it is ordinary enough to be read
	}{
		{"full size, several screens", []string{usual + "<table>" + strings.Repeat(row, 300_000/len(row)) + "</table>"}, true},
		{"largest size, several screens", []string{fill(usual+"<table>", row, "</table>")}, false},
		{"many breakpoints", []string{fill(rules(5000, "@media (max-width:%dpx){.x{display:none}}"), "<p class=x>one</p>", "")}, false},
		{"breakpoints on every axis", []string{fill(rules(30, "@media (max-width:%[1]dpx){.x{color:red}}@media (max-height:%[1]dpx){.x{color:red}}@media (max-device-width:%[1]dpx){.x{color:red}}"), "<p class=x>one</p>", "")}, false},
		{"as many screens as allowed", []string{fill(rules(100, "@media (max-width:%dpx){.x{color:red}}"), "<p class=x>one</p>", "")}, false},
		{"sizes of the window", []string{usual + "<table width=100% style='width:100vw;min-height:100vh'>" + strings.Repeat(row, 200_000/len(row)) + "</table>"}, true},
		{"sizes of the window, many rules", []string{fill(rules(2000, "@media (max-width:%[1]dpx){.x{width:%[1]dvw;height:calc(9px + %[1]dvh)}}"), "<p class=x>one</p>", "")}, false},
		{"both colour schemes", []string{fill(usual+"<style>:root{color-scheme:light dark}p{color:canvastext;width:calc(1vmin + 1vmax)}</style>", "<p>one</p>", "")}, false},
		{"boxes in another order", []string{fill("", `<div style="display:flex;flex-direction:column-reverse;height:9px;overflow:hidden">a<p style="order:2">b</p>`, "")}, false},
		{"many parts", split(1000, usual, row), false},
		{"many small parts", split(50_000, "", "<p>one</p>"), true},
		{"many elements", []string{fill("", "<p>a", "")}, true},
		{"many elements, several screens", []string{fill(usual, "<p>a", "")}, false},
		{"lines in another order", []string{fill(swap, "<p class=d>a b c<p class=m>c<p>b<p class=m>a", "")}, false},
		{"the same start", []string{fill(swap, "<p class=d>aaaaaaaaaaaaaaab<p class=m>aaaaaaaaaaaaaaac", "")}, false},
		{"clipped boxes", []string{fill(`<div style="height:900px;overflow:hidden">`, `<div style="padding:1px;height:9px;overflow:hidden">a b c</div>`, "")}, true},
		{"wide table spans", []string{fill(`<table><col style="visibility:collapse">`, `<tr><td colspan=1000 rowspan=1000>a`, "")}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var texts []string
			var removed bool
			took, mib := peak(func() { texts, removed = Parts(c.parts) })
			t.Logf("%v, %d MiB, %d bytes of text, removed %v", took.Round(time.Millisecond), mib, len(texts[0]), removed)
			if took > slow {
				t.Errorf("Parts took %v", took)
			}
			if mib > 2048 {
				t.Errorf("Parts used %d MiB", mib)
			}
			if c.kept && texts[0] == "" {
				t.Error("Parts gave no text")
			}
		})
	}
}
