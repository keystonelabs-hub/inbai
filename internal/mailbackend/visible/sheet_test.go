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
		"\"a\nb":                     "\"a\"\uFFFD\nb",
		"'a\\\nb'":                   "'a\\\nb'",
		"'a\\61\nb'":                 "'a\\61\nb'",
		"url(/a.png?x=1)":            "url(/a.png?x=1)",
		"url( /{a}[1]! )":            "url( /%7Ba%7D%5B1%5D%21 )",
		"url(/*.png) /* a */":        "url(/*.png) \x00",
		`url(a\)b\61 c)`:             "url(a%29bac)",
		`url(a\\\,`:                  "url(a%5C,)",
		`url(\`:                      "url(%EF%BF%BD)",
		"url(\uFFFD)":                "url(%EF%BF%BD)",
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

func TestHTMLUsesARuleOnlyWhereABrowserDoes(t *testing.T) {
	const off, on = ".b{display:none}", "{display:block!important}"
	for _, c := range []struct{ name, css, want string }{
		{"spaces around the sign of nth-child", off + ".b:nth-child( -n + 9 )" + on, "one two three"},
		{"no spaces in nth-child", off + ".b:nth-child(-n+9)" + on, "one two three"},
		{"a space before the n of nth-child", off + ".b:nth-child(2 n)" + on, "one three"},
		{"a space after the first sign of nth-child", off + ".b:nth-child(- n + 9)" + on, "one three"},
		{"a selector that takes capitals for small letters", off + "[class=B i]" + on, "one two three"},
		{"a selector that keeps them apart, which not every browser reads", off + "[class=b s]" + on, "one three"},
		{"the same to leave text out", "[class=b s]{display:none}", "one three"},
		{"-webkit-any", off + ":-webkit-any(.b, .x)" + on, "one two three"},
		{"-webkit-any with a longer selector", off + ":-webkit-any(body .b)" + on, "one three"},
		{"the name of is() in old browsers", off + ":matches(.b)" + on, "one three"},
		{"the name of is() in Firefox", off + ":-moz-any(.b)" + on, "one three"},
		{"is", off + ":is(body .b)" + on, "one two three"},
		{"a namespace with a prefix", "@namespace svg url(http://www.w3.org/2000/svg);" + off + ".b" + on, "one two three"},
		{"the namespace of HTML", "@namespace url(http://www.w3.org/1999/xhtml);" + off + ".b" + on, "one two three"},
		{"the namespace of images", "@namespace url(http://www.w3.org/2000/svg);" + off + ".b" + on, "one three"},
		{"the namespace of images in quotes", `@namespace "http://www.w3.org/2000/svg";` + off + ".b" + on, "one three"},
		{"the last namespace counts", `@namespace "http://www.w3.org/2000/svg";@namespace "http://www.w3.org/1999/xhtml";` + off + ".b" + on, "one two three"},
		{"a namespace without an address", "@namespace;" + off + ".b" + on, "one two three"},
		{"a rule in a rule that a browser drops", ".b!{ .b{display:none} }", "one two three"},
		{"the same with a rule that shows", off + ".b!{ &" + on + ".b" + on + " }", "one three"},
		{"a rule in a rule", "body{ .b{display:none} }", "one three"},
		{"a rule after one that a browser drops", ".b!{ .a{display:none} } .b{display:none}", "one three"},
	} {
		text, removed := HTML("<style>" + c.css + "</style><p class=a>one</p><p class=b>two</p><p class=c>three</p>")
		if got := strings.Join(strings.Fields(text), " "); got != c.want || removed != (c.want != "one two three") {
			t.Errorf("%s: %q removed %v, want %q", c.name, got, removed, c.want)
		}
	}
}

func TestHTMLReadsASelectorWithManyParts(t *testing.T) {
	const depth = maxCompounds + 4
	src := func(rules string) string {
		return "<style>" + rules + "</style>" + strings.Repeat("<div>", depth) + "<p>one</p><p class=b>two</p>" + strings.Repeat("</div>", depth)
	}
	long := strings.Repeat("div ", depth) + ".b"
	if text, removed := HTML(src(long + "{display:none}")); text != "one" || !removed {
		t.Errorf("text %q, removed %v", text, removed)
	}
	if text, removed := HTML(src(long + "{color:#333}")); text != "one\n\ntwo" || removed {
		t.Errorf("text %q, removed %v", text, removed)
	}
}

func TestHTMLReadsTheTypeOfAStyleElement(t *testing.T) {
	for kind, used := range map[string]bool{"text/css": true, "TEXT/CSS": true, "": true, "text/css ": false, " text/css": false, " ": false, "text/plain": false} {
		text, _ := HTML(`<style type="` + kind + `">.b{display:none}</style><p>one</p><p class=b>two</p>`)
		if got := !strings.Contains(text, "two"); got != used {
			t.Errorf("type %q: used %v, want %v", kind, got, used)
		}
	}
}

// Not every mail app follows a policy in the message, so text is kept when it is shown with
// the styles that the policy is about and without them.
func TestHTMLReadsAPolicyForStyles(t *testing.T) {
	const tag = `<meta http-equiv="Content-Security-Policy" content="`
	const body = `</head><body><p>one</p><p class=b>two</p><p style="display:none">three</p><p class=c>four</p><p class=d><font color=white>five</font></p>`
	const css = "<style>.b{display:none}.c{color:#333}.d{background:#333}</style>"
	for _, c := range []struct{ name, head, want string }{
		{"no policy", css, "one four five"},
		{"a policy for images", tag + `img-src https:">` + css, "one four five"},
		{"styles in the message are allowed", tag + `default-src 'none'; style-src 'unsafe-inline'">` + css, "one four five"},
		{"no styles", tag + `style-src 'none'">` + css, "one four"},
		{"nothing at all", tag + `default-src 'none'">` + css, "one four"},
		{"no styles after the style element", css + tag + `style-src 'none'">`, "one four five"},
		{"only style attributes", tag + `style-src-attr 'none'">` + css, "one four five"},
		{"another name", `<meta name="Content-Security-Policy" content="style-src 'none'">` + css, "one four five"},
	} {
		text, removed := HTML("<html><head>" + c.head + body)
		if got := strings.Join(strings.Fields(text), " "); got != c.want || !removed {
			t.Errorf("%s: %q removed %v, want %q", c.name, got, removed, c.want)
		}
	}
	// A policy tag in the body is not used.
	if text, _ := HTML("<head>" + css + "</head><body>" + tag + `style-src 'none'">` + `<p class=d><font color=white>five</font></p>`); text != "five" {
		t.Errorf("a tag in the body: %q", text)
	}
	// A browser reads the style attribute of the page before the policy.
	page := `<html style="display:block"><head>` + tag + `style-src-attr 'none'">` + `<style>html{display:none}</style></head><body>MARKER</body></html>`
	if text, removed := HTML(page); text != "MARKER" || removed {
		t.Errorf("a style element for the page: %q removed %v", text, removed)
	}
	// An order mail with a policy keeps its text.
	dark := tag + `style-src 'none'">` + `<style>.head{background:#123;color:#fff}.a{padding:4px}.a.a{margin:0}@media (max-width:600px){.a{width:100%}}</style></head>` +
		`<body><table><tr><td class=head style="background:#123;color:#fff">Order 1042</td></tr><tr><td class=a>Two cups</td></tr></table>`
	if text, removed := HTML("<html><head>" + dark); text != "Order 1042\nTwo cups" || removed {
		t.Errorf("an order mail: %q removed %v", text, removed)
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

func TestFontFaceMetricsAndSideSpace(t *testing.T) {
	// size-adjust <= 125% stays within the widest-letter margin; > 125% or invalid drops
	// text using that family in a cutting box with hiddenTextRemoved.
	for _, sa := range []string{"90%", "110%", "125%"} {
		t.Run("size-adjust keep "+sa, func(t *testing.T) {
			src := `<style>@font-face{font-family:"Custom";src:url(c.woff);size-adjust:` + sa + `}</style>` +
				`<div style="overflow:hidden;width:300px;height:60px;font:16px/20px Custom">hello world</div>`
			got, removed := HTML(src)
			if got != "hello world" || removed {
				t.Errorf("HTML = %q, removed %v; want %q, false", got, removed, "hello world")
			}
		})
	}
	for _, sa := range []string{"150%", "invalid", "-10%", "150px"} {
		t.Run("size-adjust drop "+sa, func(t *testing.T) {
			src := `<style>@font-face{font-family:"Custom";src:url(c.woff);size-adjust:` + sa + `}</style>` +
				`<div style="overflow:hidden;width:300px;height:60px;font:16px/20px Custom">hello world</div>`
			got, removed := HTML(src)
			if got != "" || !removed {
				t.Errorf("HTML = %q, removed %v; want %q, true", got, removed, "")
			}
		})
	}

	// ascent-override, descent-override, line-gap-override affect normal line-height only.
	for _, tc := range []struct {
		name, desc string
	}{
		{"ascent", "ascent-override:140%"},
		{"descent", "descent-override:50%"},
		{"line-gap", "line-gap-override:50%"},
		{"omitted line-gap pushes over normal", "ascent-override:90%;descent-override:20%"},
		{"sum over normal", "ascent-override:90%;descent-override:30%;line-gap-override:0%"},
		{"invalid ascent", "ascent-override:bogus"},
		{"invalid descent", "descent-override:-5%"},
		{"invalid line-gap", "line-gap-override:20px"},
	} {
		t.Run(tc.name+" normal", func(t *testing.T) {
			src := `<style>@font-face{font-family:"Tall";src:url(t.woff);` + tc.desc + `}</style>` +
				`<div style="overflow:hidden;width:300px;height:60px;font-family:Tall;font-size:16px;line-height:normal">hello world</div>`
			got, removed := HTML(src)
			if got != "" || !removed {
				t.Errorf("HTML = %q, removed %v; want %q, true", got, removed, "")
			}
		})
		t.Run(tc.name+" explicit 20px", func(t *testing.T) {
			src := `<style>@font-face{font-family:"Tall";src:url(t.woff);` + tc.desc + `}</style>` +
				`<div style="overflow:hidden;width:300px;height:60px;font-family:Tall;font-size:16px;line-height:20px">hello world</div>`
			got, removed := HTML(src)
			if got != "hello world" || removed {
				t.Errorf("HTML = %q, removed %v; want %q, false", got, removed, "hello world")
			}
		})
	}
	t.Run("overrides within normalLine keep text", func(t *testing.T) {
		src := `<style>@font-face{font-family:"Compact";src:url(c.woff);ascent-override:85%;descent-override:20%;line-gap-override:0%}</style>` +
			`<div style="overflow:hidden;width:300px;height:60px;font-family:Compact;font-size:16px;line-height:normal">hello world</div>`
		got, removed := HTML(src)
		if got != "hello world" || removed {
			t.Errorf("HTML = %q, removed %v; want %q, false", got, removed, "hello world")
		}
	})

	// Unused @font-face must not affect other fonts.
	t.Run("unused font-face ignored", func(t *testing.T) {
		src := `<style>@font-face{font-family:"Unused";src:url(u.woff);size-adjust:150%;ascent-override:200%}</style>` +
			`<div style="overflow:hidden;width:300px;height:60px;font:16px/20px Arial,sans-serif">hello world</div>`
		got, removed := HTML(src)
		if got != "hello world" || removed {
			t.Errorf("HTML = %q, removed %v; want %q, false", got, removed, "hello world")
		}
	})

	// Side space with brought font vs standard font when two words do not surely fit.
	for _, side := range []struct {
		name, css string
	}{
		{"padding", "padding:0 15px"},
		{"margin", "margin:0 15px"},
		{"border", "border-left:15px solid #000;border-right:15px solid #000"},
	} {
		t.Run("brought font side "+side.name, func(t *testing.T) {
			src := `<style>@font-face{font-family:"Brought";src:url(b.woff)}</style>` +
				`<div style="overflow:hidden;width:130px;height:40px;font:16px/20px Brought">` +
				`<div style="box-sizing:border-box;` + side.css + `">hello world<br>later</div></div>`
			got, removed := HTML(src)
			if strings.Contains(got, "later") || !removed {
				t.Errorf("HTML = %q, removed %v; want later dropped with removed=true", got, removed)
			}
		})
		t.Run("standard font side "+side.name, func(t *testing.T) {
			src := `<div style="overflow:hidden;width:130px;height:40px;font:16px/20px Arial,sans-serif">` +
				`<div style="box-sizing:border-box;` + side.css + `">hello world<br>later</div></div>`
			got, removed := HTML(src)
			if !strings.Contains(got, "later") || removed {
				t.Errorf("HTML = %q, removed %v; want later kept with removed=false", got, removed)
			}
		})
	}
}
