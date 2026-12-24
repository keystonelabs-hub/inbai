// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
)

func TestDataSheet(t *testing.T) {
	const css = ".a{color:red}"
	packed := base64.StdEncoding.EncodeToString([]byte(css))
	for _, c := range []struct{ name, in, want string }{
		{"plain", "text/css," + css, css},
		{"percent", "text/css;charset=utf-8," + url.PathEscape(css), css},
		{"percent that is not an escape", "text/css,.a{width:50%}", ".a{width:50%}"},
		{"base64", "text/css;base64," + packed, css},
		{"base64 with spaces and no padding", "text/css ; charset=\"UTF-8\"; BASE64," + strings.TrimRight(packed[:4]+" "+packed[4:], "="), css},
		{"base64 with escapes", "Text/CSS;base64," + url.QueryEscape(packed), css},
		{"other parameter", "text/css;x=y," + css, css},
		{"ascii", "text/css;charset=us-ascii," + css, css},
		{"letters", "text/css,.%C3%A5{}", ".å{}"},
		{"byte order mark", "text/css,%EF%BB%BF" + css, css},
		{"charset in the sheet", `text/css,@charset "UTF-8";` + css, `@charset "UTF-8";` + css},
		{"line breaks", "text/css,a%0D%0Ab%0Dc", "a\nb\nc"},
	} {
		if got, ok := dataSheet(c.in); !ok || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got, ok, c.want)
		}
	}
	for name, in := range map[string]string{
		"no comma":                       "text/css",
		"no type":                        "," + css,
		"other type":                     "text/plain," + css,
		"other charset":                  "text/css;charset=utf-16," + css,
		"other charset in the sheet":     `text/css,@charset "shift_jis";` + css,
		"letters in a sheet for ascii":   "text/css;charset=us-ascii,.%C3%A5{}",
		"not UTF-8":                      "text/css,.%E5{}",
		"base64 with another character":  "text/css;base64,*" + packed,
		"base64 of an impossible length": "text/css;base64,abcde",
	} {
		if got, ok := dataSheet(in); ok || got != "" {
			t.Errorf("%s: %q %v, want none", name, got, ok)
		}
	}
}

func TestSheetAddress(t *testing.T) {
	for in, want := range map[string][2]string{
		`"a.css" screen`:          {"a.css", "screen"},
		` 'a b.css'`:              {"a b.css", ""},
		`url(a.css)print`:         {"a.css", "print"},
		`URL( "a.css" ) print`:    {"a.css", "print"},
		`url( a.css`:              {"a.css", ""},
		`"\61\2e css"`:            {"a.css", ""},
		"\"a\\\n.css\"":           {"a.css", ""},
		`url(data:text/css,a\)b)`: {"data:text/css,a)b", ""},
	} {
		if addr, rest, ok := sheetAddress(in); !ok || addr != want[0] || rest != want[1] {
			t.Errorf("%s: %q %q %v, want %q", in, addr, rest, ok, want)
		}
	}
	for _, in := range []string{"", "a.css", "url(", "url(a b)", `url("a" b)`, "\"a\nb\"", "\"a\\\"\nb\"", "src('a')"} {
		if addr, rest, ok := sheetAddress(in); ok {
			t.Errorf("%q: %q %q, want none", in, addr, rest)
		}
	}
}

// What a style sheet hides is not known when it cannot be read. The text stays, and removed
// tells that something may be missing.
func TestHTMLNotesAStyleSheetItCannotRead(t *testing.T) {
	const ok = `"data:text/css,b{color:red}"`
	link := func(attrs string) string { return "<link " + attrs + ">" }
	style := func(css string) string { return "<style>" + css + "</style>" }
	for _, c := range []struct {
		name, src string
		removed   bool
	}{
		{"another part", link(`rel=stylesheet href="cid:a"`), true},
		{"address of its own", link(`rel="x STYLESHEET" href="a.css"`), true},
		{"other type", link(`rel=stylesheet href="data:text/plain,b{}"`), true},
		{"other charset", link(`rel=stylesheet href="data:text/css;charset=utf-16,b{}"`), true},
		{"part after a number sign", link(`rel=stylesheet href="data:text/css,b{color:#f00}"`), true},
		{"import of another part", style(`@import "cid:a";`), true},
		{"import of a file", style(`@import url(a.css) screen;b{color:red}`), true},
		{"import that is not clear", style(`@import a.css;`), true},
		{"import in a sheet", link(`rel=stylesheet href="data:text/css,@import 'cid:a'"`), true},
		{"web server", link(`rel=stylesheet href="https://example.com/a.css"`), false},
		{"web server, no scheme", link(`rel=stylesheet href=" //example.com/a.css"`), false},
		{"import from a web server", style(`@import url("http://example.com/a.css");@import 'HTTPS://example.com/b';`), false},
		{"sheet that is read", link(`rel=stylesheet href=` + ok), false},
		{"import that is read", style(`@import url(` + ok + `) screen;`), false},
		{"no address", link(`rel=stylesheet`) + link(`rel=stylesheet href=""`), false},
		{"icon", link(`rel=icon href="cid:a"`), false},
		{"printer", link(`rel=stylesheet media=print href="cid:a"`), false},
		{"import for a printer", style(`@import "cid:a" print;`), false},
		{"other language", link(`rel=stylesheet type="text/less" href="cid:a"`), false},
		{"template", "<template>" + link(`rel=stylesheet href="cid:a"`) + "</template>", false},
	} {
		if text, removed := HTML(c.src + "<p>some <b>words</b></p>"); text != "some words" || removed != c.removed {
			t.Errorf("%s: %q removed %v, want %v", c.name, text, removed, c.removed)
		}
	}
}

// sheetIn returns css as a style sheet that depth-1 others name, each in the next.
func sheetIn(css string, depth int) string {
	for range depth {
		css = `@import "data:text/css;base64,` + base64.StdEncoding.EncodeToString([]byte(css)) + `";`
	}
	return "<style>" + css + "</style><p>some words</p>"
}

func TestHTMLReadsStyleSheetsInEachOther(t *testing.T) {
	for depth := 1; depth <= maxSheets+1; depth++ {
		if text, removed := HTML(sheetIn("b{color:red}", depth)); text != "some words" || removed != (depth > maxSheets) {
			t.Errorf("depth %d: %q removed %v", depth, text, removed)
		}
	}
}

// A newsletter reads the same when its style is in a sheet that a link names.
func TestHTMLKeepsANewsletterWithAStyleSheetInALink(t *testing.T) {
	want, removed := HTML(newsletter)
	start, end := strings.Index(newsletter, "<style>"), strings.Index(newsletter, "</style>")
	if start < 0 || end < start {
		t.Fatal("no style in the newsletter")
	}
	href := "data:text/css;charset=utf-8," + url.PathEscape(newsletter[start+len("<style>"):end])
	got, gone := HTML(newsletter[:start] + `<link rel="stylesheet" href="` + href + `">` + newsletter[end+len("</style>"):])
	if got != want || gone != removed {
		t.Errorf("got %q %v\nwant %q %v", got, gone, want, removed)
	}
}
