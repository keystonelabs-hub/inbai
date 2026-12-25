// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// Text with words such as <name> in it reads the same however many of them it has.
func TestHTMLReadsManyWordsInAngleBrackets(t *testing.T) {
	for name, c := range map[string]struct{ head, line, text string }{
		"program code":         {"<pre>", "List<String> x = new ArrayList<String>();\n", "List x = new ArrayList();\n"},
		"placeholders":         {"<pre>", "<name>\n", "\n"},
		"placeholders in text": {"<p>", "Dear <first-name> <last-name>, ", "Dear , "},
		"mail addresses":       {"<pre>", "From: Ada <ada@example.com>\n", "From: Ada \n"},
		"in a cell":            {"<table><tr><td><font size=2>", "Dear <name>, ", "Dear , "},
		"with other signs":     {"<pre>", "if a > b { Map<K, V> c < d }\n", "if a > b { Map c < d }\n"},
	} {
		for _, lines := range []int{3, 250, 500, 520, 5000} {
			want, _ := HTML(c.head + "start " + strings.Repeat(c.text, lines) + "end")
			text, removed := HTML(c.head + "start " + strings.Repeat(c.line, lines) + "end")
			if text != want || removed || !strings.HasPrefix(text, "start") || !strings.HasSuffix(text, "end") {
				t.Errorf("%s, %d lines: %d bytes that end in %.40q, %v; want %d bytes and false", name, lines, len(text), text[max(0, len(text)-40):], removed, len(want))
			}
		}
	}
	// As in a browser, a line break past the limit comes after all text of the open element.
	text, removed := HTML(strings.Repeat("Dear <name>,<br>", 2000) + "end")
	if removed || strings.Count(text, "Dear") != 2000 || strings.Count(text, "\n") != 1999 || !strings.HasSuffix(text, "end") {
		t.Errorf("line breaks: %d bytes that end in %.40q, %v", len(text), text[max(0, len(text)-40):], removed)
	}
}

// The trees are those Chromium builds.
func TestParseTreePastTheLimit(t *testing.T) {
	for _, c := range []struct{ page, want string }{
		{"a", "a"},
		{"a<t>b<t>c", "a<t>b</t><t>c</t>"},
		{"a<t x=1><T/>b", `a<t x="1"></t><t>b</t>`},
		{"a<br>b<br>c", "a<br/>b<br/>c"},
		{"<t>a<br>b<t>c", "<t>a<br/>b</t><t>c</t>"},
		{"<t>a<t>b<br>c<br/>d<t>e", "<t>a</t><t>bcd</t><br/><br/><t>e</t>"},
		{"<t>a<t>b<img alt='x > y'>c > d < e", `<t>a</t><t>bc &gt; d &lt; e</t><img alt="x &gt; y"/>`},
		{"<t>a<t x='1 > 2'>b<wbr><wbr>", `<t>a</t><t x="1 &gt; 2">b</t><wbr/><wbr/>`},
		{"<t>a<t>b</body></html>c<t>d", "<t>a</t><t>bc</t><t>d</t>"},
		{"<t>a<t>b<br", "<t>a</t><t>b</t>"},
		{"<t>a<t>b</p", "<t>a</t><t>b</t>"},
		{"<t>a<t>b <", "<t>a</t><t>b &lt;</t>"},
	} {
		docs, err := Parse(strings.Repeat("<name>", maxOpen-2) + c.page)
		if err != nil {
			t.Errorf("%s: %v", c.page, err)
			continue
		}
		base := docs[0].FirstChild
		for range maxOpen - 1 {
			base = base.LastChild
			if base.Type == html.TextNode {
				base = base.PrevSibling
			}
		}
		var got strings.Builder
		for n := base.FirstChild; n != nil; n = n.NextSibling {
			if err := html.Render(&got, n); err != nil {
				t.Fatal(err)
			}
		}
		if got.String() != c.want {
			t.Errorf("%s: %s, want %s", c.page, got.String(), c.want)
		}
	}
}

func TestHTMLPastTheLimit(t *testing.T) {
	names := strings.Repeat("<name>", maxOpen-2)
	for name, c := range map[string]struct{ page, want string }{
		"end of a paragraph":  {"<p>one " + names + "two</p>three", "one two\n\nthree"},
		"end of a box":        {"<div>one " + names + "two<br>three</div>four", "one two\nthree\nfour"},
		"start of a box":      {"<p>one " + names + "two<p>three", "one two\n\nthree"},
		"end of a cell":       {"<table><tr><td>one " + names + "two</td><td>three</table>", "one two\tthree"},
		"start of a cell":     {"<table><tr><td>one " + names + "two<td>three</table>", "one two\tthree"},
		"end of a table":      {"<table><tr><td>one " + names + "two</table>three", "one two\nthree"},
		"end of bold":         {"<b>one " + names + "two</b> three", "one two three"},
		"many times":          {strings.Repeat("<div>one "+names+"two</div>", 3), "one two\none two\none two"},
		"hides by name":       {"<style>t{display:none}</style>" + names + "one<t>two<x>three", "onethree"},
		"hides by depth":      {"<style>name name t{display:none}</style>" + names + "one<t>two<x>three", "onethree"},
		"hides within itself": {"<style>t t{display:none}</style>" + names + "one<t>two<t>three<t>four", "onetwothreefour"},
		"hides what follows":  {"<style>t~t{display:none}</style>" + names + "one<t>two<t>three<t>four", "onetwo"},
		"hides the next one":  {"<style>x+t{display:none}</style>" + names + "one<x>two<t>three<t>four", "onetwofour"},
		"hides by number":     {"<style>t:nth-child(3){display:none}</style>" + names + "one<t>two<t>three<t>four<t>five", "onetwothreefive"},
		"hides the last":      {"<style>t:last-child{display:none}</style>" + names + "one<t>two<t>three", "onetwo"},
		"hides an early one":  {"<style>.k{display:none}</style>one<name class=k>two" + names + "three<t>four", "one"},
	} {
		text, removed := HTML(c.page)
		if hides := strings.HasPrefix(name, "hides") && name != "hides within itself"; text != c.want || removed != hides {
			t.Errorf("%s: %q, %v; want %q, %v", name, text, removed, c.want, hides)
		}
	}
}

// An element HTML knows, or an end tag that leaves some of the elements past the limit open,
// is not read there.
func TestHTMLHasNoTextWhenOtherTagsNestTooDeep(t *testing.T) {
	names := strings.Repeat("<name>", maxOpen-2)
	for name, page := range map[string]string{
		"List<Object>, a known name":  strings.Repeat("List<Object> x\n", 600),
		"camera, a known name":        strings.Repeat("<name> x\n", 520) + strings.Repeat("<camera> x\n", 5),
		"a known element":             names + "one<b>two",
		"a known element, later":      names + "one<t>two<t>three<b>four</b>",
		"an end tag":                  names + "one<t>two<t>three</t>four",
		"an end tag of an early name": names + "one<t>two<t>three</name>four",
		"names in a table":            strings.Repeat("<name>", maxOpen-3) + "<table><name>one<name>two",
		"bold over a box":             "<b><i><u><s><tt><div>one</b>" + names + "two<t>three",
	} {
		if text, removed := HTML(page); text != "" || !removed {
			t.Errorf("%s: %d bytes, %v; want no text, true", name, len(text), removed)
		}
	}
}
