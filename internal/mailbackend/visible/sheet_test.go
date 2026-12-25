// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// What each sheet hides is what Chromium hides.
func TestHTMLEndsARuleWhereABrowserDoes(t *testing.T) {
	for _, c := range []struct{ name, css, want string }{
		{"an address without quotes holds a brace", ".a{background:url(/img/{id}.png)}.b{display:none}", "one three"},
		{"an address without quotes holds a closing brace", ".a{background:url(/img/1}.png)}.b{display:none}", "one three"},
		{"an address without quotes holds a semicolon", ".a{color:red}.b{background:url(/img/1;2.png);display:none}", "one three"},
		{"an address without quotes holds an open bracket", ".a{background:url(/img/a[1.png)}.b{display:none}", "one three"},
		{"an address without quotes holds a comment sign", ".a{background:url(//cdn.example.com/*.png)}.b{display:none}/* end */", "one three"},
		{"an address without quotes holds a space", ".b{background:url(/img/my photo;1.png);display:none}", "one three"},
		{"an address in quotes holds a brace", `.a{background:url( "/img/{id" )}.b{display:none}`, "one three"},
		{"an address with an escaped bracket", `.a{background:url(/img/a\)}.png)}.b{display:none}`, "one three"},
		{"another function with a brace", ".a{width:foo(a{b)}.b{display:none}", "one two three"},
		{"a comment before a rule", "/* .a{ */.b{display:none}", "one three"},
		{"a comment in a value", ".b{display:/* off */none}", "one three"},
		{"a comment in a selector", "p/* text */.b{display:none}", "one three"},
		{"a comment that splits a class", ".b/**/x,.a{display:none}.c{display:none}", "one two"},
		{"a comment with a brace in a selector", "p/* { */.b{display:none}", "one three"},
		{"a comment sign in a string", `.a{content:"/*"}.b{display:none}`, "one three"},
		{"a bracket in a selector", "p:not([class=a],[class=c]){display:none}", "one three"},
		{"a closing brace in a selector", `p:not([title="}"],.a,.c){display:none}`, "one three"},
		{"an open bracket that is not closed", ".a{width:(10px;}.b{display:none}", "one two three"},
		{"a closing bracket of another kind", ".a{width:(10px];height:1px)}.b{display:none}", "one three"},
		{"a closing bracket alone", ".a{width:10px)}.b{display:none}", "one three"},
		{"a string that a line break ends", ".b{font-family:\"Arial\n;display:none}", "one three"},
		{"a string that goes on after a line break", ".a{font-family:\"Arial\\\n{\"}.b{display:none}", "one three"},
		{"a line break of another kind in a string", ".b{font-family:\"Arial\r;display:none}", "one three"},
		{"a block in a custom property", ".b{--box:{width:1px} 2px;display:none}", "one three"},
		{"a block as a value", ".b{width:{1px};display:none}", "one three"},
		{"a rule in a rule", ".b{.x{color:red}display:none}", "one three"},
		{"a rule after a declaration", ".a{color:red;}.b{color:red;;display:none}", "one three"},
		{"an at-rule with an escaped letter", `@m\65 dia all{.b{display:none}}`, "one three"},
		{"an at-rule without a block", "@layer base;.b{display:none}", "one three"},
		{"an at sign that starts no at-rule", "@ x;.a{display:none}.b{display:none}", "one three"},
		{"an escaped letter in important", `.b{display:none!\69mportant;display:inline}`, "one three"},
		{"an escaped letter in a property", `.b{d\69splay:none}`, "one three"},
		{"an HTML comment around the rules", "<!-- .b{display:none} -->", "one three"},
		{"the end of the sheet in a rule", ".a{color:red}.b{display:none", "one three"},
		{"a class name that starts with a digit", ".1a,.a{display:none}.b{display:none}", "one three"},
	} {
		text, removed := HTML("<style>" + c.css + "</style><p class=a>one</p><p class=b>two</p><p class=c>three</p>")
		if got := strings.Join(strings.Fields(text), " "); got != c.want || removed != (c.want != "one two three") {
			t.Errorf("%s: %q removed %v, want %q", c.name, got, removed, c.want)
		}
	}
}

func TestHTMLEndsADeclarationWhereABrowserDoes(t *testing.T) {
	for _, c := range []struct{ name, style string }{
		{"an address with a semicolon", "background:url(/img/1;2.png);display:none"},
		{"a block in a value", "color:{red} blue;display:none"},
		{"a block before a name", "width:1px;{}color:red;display:none"},
		{"a block is not the end of a value", "display:none;color:{red} display:block"},
		{"a string that a line break ends", "font-family:'Arial\n;display:none"},
		{"a closing brace", "color:red};display:none"},
	} {
		if text, removed := HTML(`<p style="` + c.style + `">one</p><p>two</p>`); text != "two" || !removed {
			t.Errorf("%s: %q removed %v, want two", c.name, text, removed)
		}
	}
}

func TestParseDeclsEndsAValueAtABlock(t *testing.T) {
	const last = "color:red"
	for body, want := range map[string]struct{ inRule, inAttr bool }{
		"":                   {true, true},
		"width:1px;":         {true, true},
		"b{}":                {true, false},
		"{}":                 {true, false},
		"width:{}":           {true, false},
		"width:a{}":          {true, false},
		"width:{1px};":       {true, true},
		"@media all{}":       {true, true},
		"@ {}":               {true, false},
		"--box:{}":           {false, false},
		"--box:a{}":          {false, false},
		"--box :{} {};":      {true, true},
		"--\\62 ox:{}":       {false, false},
		"--box{}":            {true, false},
		"foo(a){}":           {false, false},
		"foo(a) b{};":        {true, true},
		"url(a){}":           {true, false},
		"url( 'a'){}":        {false, false},
		"b foo(a){}":         {true, false},
		"width:(;];":         {false, false},
		"width:(;);":         {true, true},
		"width:[;);];":       {true, true},
		"width:);":           {true, true},
		"width:'(';":         {true, true},
		"font-family:\"a\n;": {true, true},
	} {
		var nested []nestedRule
		has := func(list []decl) bool { return len(list) > 0 && list[len(list)-1].p == pColour }
		body = stripComments(body + last)
		if got := has(parseDecls(body, &nested)); got != want.inRule {
			t.Errorf("%q in a rule: %v, want %v", body, got, want.inRule)
		}
		if got := has(parseDecls(body, nil)); got != want.inAttr {
			t.Errorf("%q in an attribute: %v, want %v", body, got, want.inAttr)
		}
	}
}

func TestStripComments(t *testing.T) {
	for in, want := range map[string]string{
		"p b{}":                      "p b{}",
		"p/* { */b":                  "p\x00b",
		"a /* open":                  "a ",
		`"/* a */" '/*'`:             `"/* a */" '/*'`,
		"a\r\nb\rc\fd":               "a\nb\nc\nd",
		"\"a\nb":                     "\"a\uFFFD\nb",
		"'a\\\nb'":                   "'a\\\nb'",
		"'a\\61\nb'":                 "'a\\61\nb'",
		"url(/a.png?x=1)":            "url(/a.png?x=1)",
		"url( /{a}[1]! )":            "url( /%7Ba%7D%5B1%5D%21 )",
		"url(/*.png) /* a */":        "url(/*.png) \x00",
		`url(a\)b\61 c)`:             `url(a\)b\61 c)`,
		"url(a b) c":                 "url(\uFFFD) c",
		`url(a"b\)) c`:               "url(\uFFFD) c",
		"url(a(b) c":                 "url(\uFFFD) c",
		"url(a":                      "url(a)",
		`URL( "{" )`:                 `URL( "{" )`,
		`u\72l({)`:                   `u\72l(%7B)`,
		"<!--url({)":                 "<!--url(%7B)",
		"--url({) aurl({) #url({)":   "--url({) aurl({) #url({)",
		"url/* a */({) \\75/* a */x": "url\x00({) \\75\x00x",
	} {
		if got := stripComments(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestParseSelectorsReadsNamesAsABrowser(t *testing.T) {
	for in, want := range map[string]bool{
		".a":                             true,
		"\n.a\n":                         true,
		".-a":                            true,
		".--":                            true,
		`.\31 a`:                         true,
		"p/* a */.a":                     true,
		"p /* a */ .a":                   true,
		".a/* a */":                      true,
		":/* a */hover":                  true,
		":nth-child(2n/* a */+/* a */1)": true,
		":nth-child(n/* a */-1)":         true,
		"[class=/* a */a]":               true,
		".1a":                            false,
		".-1a":                           false,
		"#1a":                            false,
		".-":                             false,
		"[class=1a]":                     false,
		"p/* a */b":                      false,
		".a/* a */b":                     false,
		":not/* a */(b)":                 false,
		"[class~/* a */=a]":              false,
		".a\\\n":                         false,
	} {
		if _, unsure, ok := parseSelectors(stripComments(in)); (ok && !unsure) != want {
			t.Errorf("%q: ok %v unsure %v, want %v", in, ok, unsure, want)
		}
	}
}

func TestMediaListInBrackets(t *testing.T) {
	for in, want := range map[string]bool{"print, all": true, "(a, all, b)": false, "all /* a */": true, "print, (a)": false} {
		sh, sure := newSheet(), false
		cond, _ := sh.media(always, stripComments(in))
		for _, q := range sh.conds[cond].list {
			sure = sure || (q.base == yes && len(q.tests) == 0)
		}
		if sure != want {
			t.Errorf("%q: for certain %v, want %v", in, sure, want)
		}
	}
}

// Of the style elements with a title, a browser uses only those with the first title. In got a
// question mark follows a sheet that may not be in use, and a line stands between two parts.
func TestStyleBlocksWithATitle(t *testing.T) {
	const a, b = "<style title=x>a{}</style>", "<style title=y>b{}</style>"
	for _, tt := range []struct{ name, src, want string }{
		{"no title", "<style>a{}</style><style title=''>b{}</style><svg><style>d{}<g>e{}</g></style></svg>", "a{}b{}d{}"},
		{"one title", "<style>c{}</style>" + a + a, "c{}a{}a{}"},
		{"two titles", a + b + a, "a{}b{}?a{}"},
		{"titles that differ in case", a + "<style title=X>b{}</style>", "a{}b{}?"},
		{"usual attributes", "<style type='text/css' media=Screen title=x>a{}</style>" + b, "a{}b{}?"},
		{"another medium first", "<style media=print title=x>a{}</style>" + b + a, "a{}?b{}?a{}?"},
		{"another type first", "<style type='text/plain' title=x>a{}</style>" + b + a, "b{}?a{}?"},
		{"an empty sheet first", "<style title=x> </style>" + b, " ?b{}?"},
		{"in a template first", "<template>" + a + "</template>" + b + a, "b{}?a{}?"},
		{"in a noscript first", "<noscript>" + a + "</noscript>" + b, "a{}?b{}?"},
		{"in an svg first", "<svg>" + a + "</svg>" + b, "a{}?b{}?"},
		{"in a math first", "<math>" + a + "</math>" + b + a, "b{}?a{}?"},
		{"in a table first", "<table>" + a + "<tr><td>" + b + "</table>", "a{}?b{}?"},
		{"in a table, with a box that moves before it", "<table>" + a + "<div>" + b + "</div></table>", "b{}?a{}?"},
		{"before a table", a + "<table><tr><td>text</table>" + b, "a{}b{}?"},
		{"a link with a title", a + "<link rel=stylesheet title=y href='data:text/css,'>", "a{}?data:text/css,?"},
		{"a default title", a + b + "<meta http-equiv='Default-Style ' content=y>", "a{}?b{}?"},
		{"another meta element", "<meta name=viewport content=x title=y>" + a, "a{}"},
		{"the same title in two parts", a + "|" + a + b, "a{}|a{}b{}?"},
		{"another title in the second part", a + "|" + b + a, "a{}|b{}?a{}?"},
		{"another title and an odd one in another part", "<noscript>" + a + "</noscript>|" + b, "a{}?|b{}?"},
		{"a default title in the second part", a + "|<meta http-equiv=default-style content=y>" + b, "a{}?|b{}?"},
		{"a link with a title in the second part", a + "|<link title=y>", "a{}?|"},
		{"an odd one with another title in the second part", a + "|<style media=print title=y>b{}</style>", "a{}?|b{}?"},
		{"one title for one medium", "<style media='only screen' title=x>a{}</style>", "a{}"},
		{"one title, also on an empty sheet", a + "<style title=x></style>", "a{}"},
		{"one title, also for phones", a + "<style media='(max-width:600px)' title=x>b{}</style>", "a{}b{}"},
		{"one title, also in a noscript", a + "<noscript>" + a + "</noscript>", "a{}a{}"},
		{"one title in two parts, one of them in a noscript", "<noscript>" + a + "</noscript>|" + a, "a{}|a{}"},
	} {
		left, got, named := 1000, "", titles{}
		var blocks [][]styleBlock
		for _, part := range strings.Split(tt.src, "|") {
			doc, err := html.ParseWithOptions(strings.NewReader(part), html.ParseOptionEnableScripting(false))
			if err != nil {
				t.Fatal(err)
			}
			blocks = append(blocks, styleBlocks(doc, &left, &named))
		}
		named.settle(blocks)
		for i, part := range blocks {
			if i > 0 {
				got += "|"
			}
			for _, b := range part {
				if got += b.css; b.unsure {
					got += "?"
				}
			}
		}
		if got != tt.want {
			t.Errorf("%s: styles %q, want %q", tt.name, got, tt.want)
		}
	}
	for src, want := range map[string]string{
		"<style title=x>p{color:#333}.a{display:none}</style><p class=a>one</p><p>two</p>":        "two",
		"<style title=x>body{background:#111}p{color:#eee}</style><p>one</p>":                     "one",
		"<style title=x>.o{font-size:0}.o p{font-size:16px}</style><div class=o><p>one</p></div>": "one",
	} {
		if text, removed := HTML(src); text != want || removed != (want == "two") {
			t.Errorf("HTML(%q) = %q, removed %v, want %q", src, text, removed, want)
		}
	}
}

func TestSeveralSheetsInAddresses(t *testing.T) {
	for n, want := range []tri{yes, maybe, maybe} {
		sh := newSheet()
		for range n + 1 {
			sh.load("data:text/css,p{color:red}", "", always)
		}
		for _, r := range sh.inUse {
			if got := sh.conds[r.cond].fixed; got != want {
				t.Errorf("%d sheets: %v, want %v", n+1, got, want)
			}
		}
	}
	const link = `<link rel=stylesheet href="data:text/css,`
	if text, removed := HTML(link + `p{color:%23333}">` + link + `.a{display:none}"><p class=a>one</p><p>two</p>`); text != "two" || !removed {
		t.Errorf("%q removed %v, want two", text, removed)
	}
}
