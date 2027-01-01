// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

// fillTo repeats unit after head until the page has size bytes.
func fillTo(size int, head, unit string) string {
	return head + strings.Repeat(unit, max(0, size-len(head))/len(unit))
}

func numbered(n int, format string) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, format, i)
	}
	return b.String()
}

// allocated runs f and returns how long it took and what it allocated, in MiB.
func allocated(f func()) (time.Duration, uint64) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	f()
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	return took, (after.TotalAlloc - before.TotalAlloc) >> 20
}

// The meter reads fields of the parser that are not exported. When a new version of the
// parser has other ones, no HTML can be read, and this test says why.
func TestMeterKnowsTheParser(t *testing.T) {
	if _, err := Parse("<p>x"); err != nil {
		t.Fatalf("golang.org/x/net/html has changed, so meter must change too: %v", err)
	}
}

func TestMeterRefusesAnotherParser(t *testing.T) {
	type node []*html.Node
	try := func(name string, option func(m *meter)) {
		m := &meter{page: "<p>x", left: allow(4)}
		option(m)
		if n, err := m.Read(make([]byte, 100)); n != 0 || !errors.Is(err, errParser) {
			t.Errorf("%s: Read = %d, %v; want 0, %v", name, n, err, errParser)
		}
	}
	try("never called", func(*meter) {})
	try("no struct", func(m *meter) { watch(m, func(*int) {})(new(int)) })
	try("no fields", func(m *meter) { watch(m, func(*struct{}) {})(&struct{}{}) })
	type other struct {
		oe, afe   []string
		tokenizer *html.Tokenizer
	}
	try("other lists", func(m *meter) { watch(m, func(*other) {})(&other{oe: nil, afe: nil, tokenizer: nil}) })
	type nilTokenizer struct {
		oe, afe   node
		tokenizer *html.Tokenizer
	}
	try("no tokenizer", func(m *meter) { watch(m, func(*nilTokenizer) {})(&nilTokenizer{oe: nil, afe: nil, tokenizer: nil}) })
}

func TestParseGivesTheTreeOfThePlainParser(t *testing.T) {
	pages := append([]string{
		"<p title='a>b'>x</p><!-- a > b --><script>if (a > b) {}</script><b>x<p>y</b>z",
		strings.Repeat("long text without a tag ", 5000) + "<p>x",
		"<p title='" + strings.Repeat("long value > ", 5000) + "'>x",
		numbered(30, "<b id=%d>") + strings.Repeat("<p>x", 20),
		"<!-- a > b <p> --><p>1 > 2 > 3<b>x</b> > 4<!--> y > <i>z",
		"<!-- a > b --!> <p>c<!----!> > d<!--a>--> > <b>e",
		"<style>a > b > c{}</style><style><!-- a > b</style><p>x > y<b>--></b>z",
		"<textarea><!-- a > b</textarea><p>x<b> > y --></b><svg><style><!-- > --><p>z</style>",
		"<svg><![CDATA[ a > b > <c> ]]> > d<p>e",
		"<!--" + strings.Repeat("<w:x a='>'/>", 5000) + "--><p>x",
		"<p>a > < b <> c << d <= e <- f <% g %> <1> <\x00> <é><b>x</b> <",
		"<p>a > </ b> > </1> </> > <//p> > <? x ?> > <! y > > z </",
		"<p>a > <!",
		"<title>> < a <> </ </title><textarea>> <- <b> </textarea><xmp>> << </xmp><p>x",
		"<script>a > < b; <!--<script> > <% </script> > <</script><style>a > b < c{}</style><p>x",
		"<iframe>> < </iframe><noscript>> <> </noscript><noembed>> <= </noembed><noframes>> <</noframes>x",
		"<p>x<plaintext>> < <b> </plaintext> <",
		"<p title='> < <> <p>'>x > <\n<i a='<'>y",
		strings.Repeat("a < b > c <> <- <% << ", 5000) + "<p>x" + strings.Repeat("> < ", 5000),
	}, fuzzSeeds...)
	for _, row := range hiddenRows {
		pages = append(pages, row.src)
	}
	for _, page := range pages {
		want, wantErr := html.ParseWithOptions(strings.NewReader(page), html.ParseOptionEnableScripting(false))
		got, err := Parse(page)
		if (err != nil) != (wantErr != nil) {
			t.Errorf("%.80q: err %v, want %v", page, err, wantErr)
			continue
		}
		if err != nil {
			continue
		}
		var a, b strings.Builder
		if err := errors.Join(html.Render(&a, got[0]), html.Render(&b, want)); err != nil {
			t.Fatal(err)
		}
		if a.String() != b.String() {
			t.Errorf("%.80q: the tree is %.200q, want %.200q", page, a.String(), b.String())
		}
	}
}

// A step goes on past a < only when the parser reads it as text.
func TestStepEndsBeforeATagAsTheTokenizerReadsIt(t *testing.T) {
	for c := range 256 {
		page := "<i>x><" + string([]byte{byte(c)}) + "x>"
		z := html.NewTokenizer(strings.NewReader(page))
		want, at := len(page), 0
		for tt := z.Next(); tt != html.ErrorToken; tt = z.Next() {
			if at > 0 && tt != html.TextToken {
				want = strings.LastIndexByte(page[:at], '>') + 1
				break
			}
			at += len(z.Raw())
		}
		m := &meter{page: page, token: reflect.ValueOf(0), raw: reflect.ValueOf("")}
		if got := m.step(len(page)); got != want {
			t.Errorf("byte %#02x: step = %d, want %d", c, got, want)
		}
	}
}

// Each of these takes far more to parse than its size, by another way through the parser.
var costlyPages = []struct{ name, head, unit string }{
	{"formatting, plain names", "<p><a><b><big><code><em><font><i><nobr><s><small><strike><strong><tt><u>" + numbered(3, "<b a%d><i a%[1]d><u a%[1]d><s a%[1]d><em a%[1]d><tt a%[1]d><big a%[1]d><code a%[1]d><small a%[1]d>"), "<p>x"},
	{"formatting, different values", "<p>" + numbered(400, "<b id=%d>"), "<p>x"},
	{"formatting, in links", "<div><a>" + numbered(400, "<b id=%d>"), "<a>"},
	{"formatting, in tables", numbered(300, "<b id=%d>"), "<table><td>x</table>"},
	{"formatting, end tags", numbered(100, "<b id=%d>") + strings.Repeat("<div>", 300), "</b><div>"},
	{"many attributes", "<p><b" + numbered(2000, " a%d") + ">", "<p>x"},
	{"many attributes, two steps", "<p><b" + numbered(2000, " a%d") + ">", "<p>x<!--<b>-->"},
	{"long value", "<p><b style='" + strings.Repeat("color:red;", 800) + "'>", "<p>x"},
	{"attributes of body", "<body" + numbered(5000, " a%d") + ">", "<BODY>"},
	{"attributes of html", "<html" + numbered(5000, " a%d") + ">", "<html b='>'>"},
	{"open elements, end of p", strings.Repeat("<div>", 500), "</p>"},
	{"open elements, end of h1", strings.Repeat("<div>", 500), "</h1>"},
	{"open elements, items", strings.Repeat("<div>", 500), "<li></li>"},
	{"open elements, unknown", strings.Repeat("<x>", 500), "</y>"},
	{"open elements, svg", strings.Repeat("<div>", 500), "<svg></p>"},
	{"open elements, text in a table", strings.Repeat("<div>", 480) + "<table>", "x<br>"},
	{"styles in a style", "<svg>" + strings.Repeat("<style>", 480), "a{color:red}"},
}

// fullSize is the most HTML a message may have. With the race detector it is less.
var fullSize = 1 << 20

// The time is only checked against a wide limit, because it depends on the computer. The
// memory does not.
func TestPartsStopsAtTheParserLimit(t *testing.T) {
	const most = 400 // MiB, all of it together, not at one time
	for _, c := range costlyPages {
		t.Run(c.name, func(t *testing.T) {
			for _, size := range []int{8 << 10, 64 << 10, fullSize} {
				page := fillTo(size, c.head, c.unit)
				var texts []string
				var removed bool
				took, mib := allocated(func() { texts, removed = Parts([]string{"<p>MARKER-1", page}) })
				if took > slow || mib > most {
					t.Errorf("%d bytes: took %v and %d MiB", size, took, mib)
				}
				if size == fullSize && (texts[0] != "" || texts[1] != "" || !removed) {
					t.Errorf("%d bytes: Parts = %d and %d bytes, %v; want no text, true", size, len(texts[0]), len(texts[1]), removed)
				}
			}
		})
	}
}

// Many parts cannot take many times what one may.
func TestPartsShareTheParserLimit(t *testing.T) {
	const size = 4 << 10
	one := fillTo(size, strings.Repeat("<div>", 300), "</p>")
	if text, removed := HTML(one + "MARKER-1"); !strings.HasSuffix(text, "MARKER-1") || removed {
		t.Fatalf("one part: HTML = %d bytes, %v; want its text", len(text), removed)
	}
	parts := make([]string, (1<<20)/size)
	for i := range parts {
		parts[i] = one
	}
	if _, err := Parse(parts...); !errors.Is(err, errCostly) {
		t.Fatalf("Parse: %v, want %v", err, errCostly)
	}
}

// Old and badly made mail that is as large as a message may be.
func TestPartsReadsLargeOrdinaryMail(t *testing.T) {
	large(t)
	const line = "Thank you for the message, see you on Monday."
	for name, page := range map[string]string{
		"open font in each paragraph":  fillTo(1<<20, "", "<p><font color=red size=2 face=arial>hello <a href=x>you</a>, "+line),
		"open formatting at the start": fillTo(1<<20, "<b><i><font face=arial size=2><font color=navy>", "<p>"+line+"</p>\n"),
		"open formatting in cells":     fillTo(1<<20, "<table>", "<tr><td><font size=2><b>"+line+"</td><td><i>2</td></tr>\n"),
		"long chain of replies":        fillTo(1<<20, strings.Repeat("<blockquote type=cite><div>", 100), "<div>"+line+" <b>Ada</b></div>\n"),
		"nested tables":                fillTo(1<<20, "", strings.Repeat("<table><tr><td>", 12)+line+strings.Repeat("</td></tr></table>", 12)),
		"many cells":                   fillTo(1<<20, "<table>", "<tr><td>1</td><td>2</td></tr>"),
		"comment of a word processor":  fillTo(1<<20, "<p>"+line+"<!--[if gte mso 9]><xml>", "<w:LsdException Locked=\"false\" Name=\"heading 1\"/>\n") + "</xml><![endif]--><p>",
		"comment with short tags":      fillTo(1<<20, "<!--", "<o:p/>") + "--><p>",
		"quoted lines":                 fillTo(1<<20, "<pre>", "> > "+line+"\n"),
		"arrows in one text":           fillTo(1<<20, "<pre>", "a -> b > c\n"),
		"style with child selectors":   fillTo(1<<20, "<style>", "table > tbody > tr > td > p > a, .note > b{color:#336699;font-family:Arial,Helvetica,sans-serif;font-size:14px;line-height:20px;text-decoration:none}\n") + "</style><p>",
		"line breaks":                  fillTo(1<<20, "<body bgcolor=white text=black>", "a<br>"),
		"lines of a diff":              fillTo(1<<20, "<pre>", "< "+line+"\n> "+line+"\n"),
		"comparisons":                  fillTo(1<<20, "<pre>", "if a < b && c > d { return }\n"),
		"channel arrows":               fillTo(1<<20, "<pre>", "v := <-ch; x -> y\n"),
		"unequal signs":                fillTo(1<<20, "<pre>", "a <> b\n"),
		"template tags":                fillTo(1<<20, "<pre>", "<% if x > 1 %>\n"),
		"shifts":                       fillTo(1<<20, "<pre>", "x = y << 2 >> 1\n"),
		"words in angle brackets":      fillTo(1<<20, "<pre>", "Dear <name>\n"),
		"program code":                 fillTo(1<<20, "<div><font size=2>", "List<String> x = new ArrayList<String>();<br>\n"),
	} {
		t.Run(name, func(t *testing.T) {
			if text, removed := timed(t, page+"MARKER-END"); !strings.Contains(text, "MARKER-END") || removed {
				t.Errorf("HTML = %d bytes, %v; want all text", len(text), removed)
			}
		})
	}
}

func TestQuirksModeTableInParagraph(t *testing.T) {
	// Without a doctype, <p> stays open around <table> in quirks mode, while standards mode
	// closes <p> first and adds its bottom margin above the table.
	const cutting = `<div style="overflow:hidden;height:60px"><p>intro<table cellpadding="0" cellspacing="0"><tr><td height="30">cell</td></tr></table><span>MARKER</span></p></div>`
	const tall = `<div style="overflow:hidden;height:200px"><p>intro<table cellpadding="0" cellspacing="0"><tr><td height="30">cell</td></tr></table><span>MARKER</span></p></div>`
	const legacy = `<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01 Transitional//EN">`

	t.Run("no doctype cuts text hidden in standards mode", func(t *testing.T) {
		got, removed := HTML(cutting)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("got %q, removed %v; want MARKER dropped and removed=true", got, removed)
		}
	})
	t.Run("legacy doctype cuts text hidden in standards mode", func(t *testing.T) {
		got, removed := HTML(legacy + cutting)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("got %q, removed %v; want MARKER dropped and removed=true", got, removed)
		}
	})
	t.Run("no doctype keeps text in tall box without flag", func(t *testing.T) {
		got, removed := HTML(tall)
		if !strings.Contains(got, "MARKER") || removed {
			t.Errorf("got %q, removed %v; want MARKER kept and removed=false", got, removed)
		}
	})
	t.Run("standards doctype parses once and leaves DOM unchanged", func(t *testing.T) {
		src := `<!DOCTYPE html>` + cutting
		docs, err := Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		if hasTableInParagraph(docs[0]) {
			t.Fatal("standards mode should not leave table inside p")
		}
		got, removed := HTML(src)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("got %q, removed %v; want MARKER dropped and removed=true", got, removed)
		}
	})
	t.Run("table outside p parses once", func(t *testing.T) {
		src := `<div style="overflow:hidden;height:200px"><p>intro</p><table cellpadding="0" cellspacing="0"><tr><td>cell</td></tr></table><p>MARKER</p></div>`
		docs, err := Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		if hasTableInParagraph(docs[0]) {
			t.Fatal("table outside p should not trigger second parse")
		}
		got, removed := HTML(src)
		if !strings.Contains(got, "MARKER") || removed {
			t.Errorf("got %q, removed %v; want MARKER kept and removed=false", got, removed)
		}
	})
	t.Run("standardsMode replaces leading legacy doctype", func(t *testing.T) {
		got := standardsMode("  <!-- c --> " + legacy + "<p><table></table>")
		if !strings.Contains(got, "<!DOCTYPE html>") || strings.Contains(got, "4.01") {
			t.Errorf("standardsMode = %q", got)
		}
	})
	t.Run("second parse shares the message budget", func(t *testing.T) {
		// Construct a quirks-mode page with a table inside p whose single parse fits within
		// slightly less than double the allowance, verifying the second parse cannot exceed it.
		src := `<p><table><tr><td>x</td></tr></table>` + strings.Repeat("<div>", 300) + strings.Repeat("</p>", 100)
		size := len(src)
		left := allow(size)
		doc, err := parse(src, left)
		if err != nil {
			t.Fatalf("first parse failed: %v", err)
		}
		if !hasTableInParagraph(doc) {
			t.Fatal("expected table inside p in quirks mode")
		}
		// Consume all but 1 step of the shared allowance before the second parse.
		left.work = 1
		if _, err := parse(standardsMode(src), left); !errors.Is(err, errCostly) {
			t.Fatalf("second parse err = %v; want %v", err, errCostly)
		}
	})
}
