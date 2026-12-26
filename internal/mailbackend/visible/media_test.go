// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strconv"
	"strings"
	"testing"
)

const (
	dark  = `<style>.b{background:#fff}.t{color:#111}@media (prefers-color-scheme:dark){.b{background:#111!important}.t{color:#fff!important}}</style>`
	swap  = `<style>.m{display:none}@media (max-width:600px){.m{display:block!important}.d{display:none!important}}</style>`
	phone = `<style>@media (max-width:600px){.x{display:none!important}}</style>`
)

// A rule that depends on the screen hides text on some screens only. That text is dropped.
func TestHTMLDropsTextHiddenOnSomeScreens(t *testing.T) {
	for name, src := range map[string]string{
		"phone":                `<style>@media (max-width:600px){.x{display:none!important}}</style>`,
		"dark scheme":          `<style>@media (prefers-color-scheme:dark){.x{display:none!important}}</style>`,
		"dark colour":          `<style>@media (prefers-color-scheme:dark){.x{color:#fff}}</style>`,
		"dark phone":           `<style>@media (max-width:600px) and (prefers-color-scheme:dark){.x{display:none}}</style>`,
		"nested conditions":    `<style>@media (max-width:600px){@media (prefers-color-scheme:dark){.x{display:none}}}</style>`,
		"in a style rule":      `<style>.x{@media (max-width:600px){display:none}}</style>`,
		"style element":        `<style media="(max-width:600px)">.x{display:none}</style>`,
		"tablet only":          `<style>@media (min-width:700px) and (max-width:900px){.x{display:none}}</style>`,
		"one width":            `<style>@media (width:413px){.x{display:none}}</style>`,
		"wide screen":          `<style>@media (min-width:1600px){.x{display:none}}</style>`,
		"em":                   `<style>@media (max-width:37.5em){.x{display:none}}</style>`,
		"device width":         `<style>@media only screen and (max-device-width:480px){.x{display:none}}</style>`,
		"range":                `<style>@media (width<600px){.x{display:none}}</style>`,
		"range turned round":   `<style>@media (600px>width){.x{display:none}}</style>`,
		"range with two ends":  `<style>@media (400px<=width<=700px){.x{display:none}}</style>`,
		"not":                  `<style>@media not all and (min-width:600px){.x{display:none}}</style>`,
		"low window":           `<style>@media (max-height:500px){.x{display:none}}</style>`,
		"portrait":             `<style>@media (orientation:portrait){.x{display:none}}</style>`,
		"no hover":             `<style>@media (hover:none){.x{display:none}}</style>`,
		"coarse pointer":       `<style>@media (any-pointer:coarse){.x{display:none}}</style>`,
		"less motion":          `<style>@media (prefers-reduced-motion:reduce){.x{display:none}}</style>`,
		"sharp screen":         `<style>@media (-webkit-min-device-pixel-ratio:2){.x{display:none}}</style>`,
		"resolution":           `<style>@media (min-resolution:192dpi){.x{display:none}}</style>`,
		"unknown feature":      `<style>@media (max-width:600px) and (unknown:1){.x{display:none}}</style>`,
		"shown on wide only":   `<style>.x{display:none}@media (min-width:601px){.x{display:block}}</style>`,
		"shown on light only":  `<style>.x{display:none}@media (prefers-color-scheme:light){.x{display:block}}</style>`,
		"second of two phones": `<style>@media (max-width:320px){.x{display:none}}@media (max-width:320px){.x{display:none}}</style>`,
	} {
		t.Run(name, func(t *testing.T) {
			text, removed := HTML(src + `<p>shown</p><div class="x">MARKER text</div><p>also shown</p>`)
			if text != "shown\n\nalso shown" || !removed {
				t.Errorf("HTML = %q, %v; want the lines around the text, true", text, removed)
			}
		})
	}
}

// Words are kept when every screen shows them, whatever element does.
func TestHTMLKeepsTextShownOnEveryScreen(t *testing.T) {
	for _, row := range []struct{ name, src, want string }{
		{"dark mail", dark + `<div class="b"><p class="t">Hello there.</p><p class="t">Second line</p></div>`, "Hello there.\n\nSecond line"},
		{"swap", swap + `<div class="d">Your order is on its way.</div><div class="m">Your order is on its way.</div>`, "Your order is on its way."},
		{"swap in another place", swap + `<div class="d">Menu and more</div><p>Text</p><div class="m">Menu and more</div>`, "Menu and more\n\nText"},
		{"swap in other lines", swap + `<div class="d">Your order is on its way.</div><div class="m">Your order<br>is on its <b>way.</b></div>`, "Your order is on its way."},
		{"swap with another address", swap + `<div class="d"><a href="https://a.example/1">Track it</a> now</div><div class="m"><a href="https://a.example/2">Track it</a> now</div>`, "Track it (https://a.example/1) now"},
		{"swap of an image link", swap + `<a class="d" href="https://a.example/1"><img src="a"></a><a class="m" href="https://a.example/2"><img src="b"></a>`, "(https://a.example/1)"},
		{"cells that stack", `<style>@media (max-width:600px){td{display:block!important;width:100%!important}}</style>` +
			`<table><tr><td>One thing</td><td>Another thing</td></tr></table>`, "One thing\tAnother thing"},
		{"a column that goes", phone + `<table><tr><td>Blue shirt</td><td class="x">Qty 2</td><td>19 EUR</td><td class="x">Sale</td></tr>` +
			`<tr><td class="x">New</td><td><a href="https://a.example/">Red shirt</a></td><td>9 EUR</td></tr></table>`,
			"Blue shirt\t[…]\t19 EUR\t[…]\n[…]\tRed shirt (https://a.example/)\t9 EUR"},
		{"boxes that stack", `<style>.c{display:inline-block}@media (max-width:600px){.c{display:block!important}}</style>` +
			`<div class="c">One thing</div><div class="c">Another thing</div>`, "One thing Another thing"},
		{"repeated words", swap + `<p>Read more</p><div class="d">Read more</div><div class="m">Read more</div><p>Read more</p>`, "Read more\n\nRead more\n\nRead more"},
		{"fluid layout", `<style>@media (max-width:600px){.w{width:100%!important;padding:0 10px!important}h1{font-size:20px!important}}</style>` +
			`<div class="w"><h1>Title</h1>Text</div>`, "Title\n\nText"},
		{"a separator that goes", phone + `<p><a href="https://a.example/">One</a><span class="x"> | </span><a href="https://b.example/">Two</a></p>`,
			"One (https://a.example/) | Two (https://b.example/)"},
		{"a rule that matches nothing", `<style>@media (max-width:600px){.nothing{display:none}}</style><p>one</p>`, "one"},
		{"a screen nobody has", `<style>@media (max-width:20px){.x{display:none}}</style><p class="x">one</p>`, "one"},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, _ := HTML(row.src); text != row.want {
				t.Errorf("HTML = %q, want %q", text, row.want)
			}
		})
	}
}

// Text for some screens must not be kept because a screen without it shows something that
// only looks like it.
func TestHTMLViewsCannotBeCheated(t *testing.T) {
	for name, src := range map[string]string{
		"address after its text": `<a class="x" href="https://MARKER.example/">hi</a><p>shown</p>`,
		"address below its text": `<a class="x" href="https://MARKER.example/"><div>hi</div></a><p>shown</p>`,
		"address of an image":    `<a class="x" href="https://MARKER.example/"><img src="a"></a><p>shown</p>`,
		"said twice, shown once": `<div class="x">MARKER pay</div><p>shown</p><div class="m">MARKER pay</div><div class="x">MARKER pay</div>`,
		"part of a word":         `<div class="x">MARKER</div><p>shown</p><div class="m">MARKERS</div>`,
		"part of a line":         `<div class="x">MARKER pay</div><p>shown</p><div class="m">Never MARKER pay</div>`,
		"joined to a shown line": `<p>shown</p><p>Hello <span class="x">MARKER pay</span></p>`,
		"joined over a line":     `<p>shown</p><div>one <span class="x">MARKER</span><br class="x">two</div>`,
		"split over cells":       `<p>shown</p><table><tr><td>one</td><td class="x">MARKER</td></tr></table>`,
		"the same letters elsewhere": `<div class="x">MARKER one two three four five six</div><p>shown</p>` +
			`<div class="m">six five four three two one MARKER</div>`,
	} {
		t.Run(name, func(t *testing.T) {
			text, removed := HTML(phone + swap + src)
			if name == "said twice, shown once" {
				if strings.Count(text, "MARKER") > 1 || !removed {
					t.Errorf("HTML = %q, %v; want the words at most once", text, removed)
				}
				return
			}
			if strings.Contains(text, "MARKER") || !strings.Contains(text, "shown") || !removed {
				t.Errorf("HTML = %q, %v; want shown, true", text, removed)
			}
		})
	}
	text, _ := HTML(phone + `<div class="x">(https://a.example/pay)</div><a href="https://a.example/pay">shown</a>`)
	if want := "shown (https://a.example/pay)"; text != want {
		t.Errorf("words in an address: HTML = %q, want %q", text, want)
	}
	// Each word is somewhere on the phone, but not where a person reads them together.
	words := strings.Fields("send all the money to this new account today please")
	src := phone + swap + `<p>shown</p>`
	for _, w := range words {
		src += `<div class="x">` + w + `</div>`
	}
	for i := len(words) - 1; i >= 0; i-- {
		src += `<div class="m">` + words[i] + `</div>`
	}
	if text, removed := HTML(src); text != "shown" || !removed {
		t.Errorf("scattered words: HTML = %q, %v; want %q, true", text, removed, "shown")
	}
}

// A sender must not be able to pick words out of a text that every screen shows and put
// them together to say something else on one screen.
func TestHTMLDropsSentencePickedFromShownText(t *testing.T) {
	const style = `<style>.w div{float:left;margin-right:4px}.d{display:none}@media (width:1024px){.d{display:block}.m{display:none}}</style>`
	pieces := func(class, list string) string {
		var b strings.Builder
		b.WriteString(`<div class="w ` + class + `">`)
		for _, s := range strings.Split(list, "|") {
			b.WriteString("<div>" + s + "</div>")
		}
		b.WriteString("</div>")
		return b.String()
	}
	prose := pieces("m", "Please|do not|forward|this mail|to|the boss|before|you|delete|the|old|inbox|rules|and|all|messages|now|thank|you")
	for name, picked := range map[string]string{
		"single words":     "all|rules|delete|now|the boss|forward|inbox|to",
		"pairs":            "delete|the|all|messages|forward|this mail|before|you|thank|you",
		"in order":         "forward|the boss|delete|inbox|all|now",
		"with other words": "delete|a long line that no other screen has|the|all|another long line that no other screen has|messages|forward|this mail|before|you",
	} {
		t.Run(name, func(t *testing.T) {
			text, removed := HTML(style + "<p>shown</p>" + prose + pieces("d", picked))
			if text != "shown" || !removed {
				t.Errorf("HTML = %q, %v; want %q, true", text, removed, "shown")
			}
		})
	}
}

// A list in which each picture and its text change places on a phone keeps all its text.
func TestHTMLKeepsPiecesThatChangePlaces(t *testing.T) {
	src, want := swap, []string{}
	for _, s := range []string{"Red", "Green", "Blue", "White", "Black"} {
		src += `<div class="d">` + s + ` shirt</div><div>` + s + ` costs 10</div><div class="m">` + s + ` shirt</div>`
		want = append(want, s+" shirt", s+" costs 10")
	}
	text, _ := HTML(src)
	if got := strings.Join(strings.Fields(text), " "); got != strings.Join(want, " ") {
		t.Errorf("HTML = %q, want %q", got, strings.Join(want, " "))
	}
}

// A sentence with words that a screen does not show is dropped whole. Without the words it
// could say something else than the sender lets anyone read.
func TestHTMLNeverShortensASentence(t *testing.T) {
	text, removed := HTML(`<style>@media (width:413px){.x{display:none}}</style><p>shown</p><p>Do <b class="x">not</b> pay Bob.</p>`)
	if text != "shown" || !removed {
		t.Errorf("HTML = %q, %v; want %q, true", text, removed, "shown")
	}
}

// A cell that a screen does not show can turn a sentence around as well, but tables put
// many things on one line that are not one sentence. So the line stays and says that a cell
// is missing, whichever screen it is missing on.
func TestHTMLMarksAMissingCell(t *testing.T) {
	const wide = `<style>@media (width:1024px){.x{display:none}}</style>`
	const narrow = `<style>@media (width:413px){.x{display:none}}</style>`
	for _, row := range []struct{ name, src, want string }{
		{"on a phone", narrow + `<table><tr><td>Do</td><td class="x">not</td><td>pay Bob</td></tr></table>`, "Do\t[…]\tpay Bob"},
		{"on a desktop", wide + `<table><tr><td>Do</td><td class="x">not</td><td>pay Bob</td></tr></table>`, "Do\t[…]\tpay Bob"},
		{"two on a desktop", wide + `<table><tr><td>Do</td><td class="x">not</td><td class="x">ever</td><td>pay Bob</td></tr></table>`, "Do\t[…]\tpay Bob"},
		{"the first", wide + `<table><tr><td class="x">Never</td><td>pay Bob</td></tr></table>`, "[…]\tpay Bob"},
		{"the last", wide + `<table><tr><td>Pay Bob</td><td class="x">never</td></tr></table>`, "Pay Bob\t[…]"},
		{"all of a line", narrow + `<table><tr><td class="x">one</td><td class="x">two</td></tr><tr><td>three</td></tr></table>`, "three"},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); text != row.want || !removed {
				t.Errorf("HTML = %q, %v; want %q, true", text, removed, row.want)
			}
		})
	}
	// The same cell twice, one for each screen, is not missing.
	text, _ := HTML(swap + `<table><tr><td class="d">Shirt</td><td class="m">Shirt</td><td>10 EUR</td></tr></table>`)
	if want := "Shirt\t10 EUR"; text != want {
		t.Errorf("HTML = %q, want %q", text, want)
	}
}

// Text wraps in a box with a width, so the side of the box cuts nothing off.
func TestHTMLKeepsTextThatWrapsInAClippedBox(t *testing.T) {
	const want = "Hello there. Your order is on its way and this sentence is long enough to wrap on a narrow card, " +
		"with 日本語のテキスト and a few more words after it so that it wraps on every one of these cards at least once or twice."
	for width := 80; width <= 1000; width += 5 {
		for _, style := range []string{"width:%dpx", "max-width:%dpx", "width:%dpx;padding:20px;box-sizing:border-box", "width:%dpx;text-indent:10px"} {
			style = strings.Replace(style, "%d", strconv.Itoa(width), 1)
			for _, src := range []string{
				`<div style="overflow:hidden;` + style + `"><p>` + want + `</p></div>`,
				`<div style="overflow:hidden;` + style + `"><table width="100%"><tr><td style="padding:0 10px">` + want + `</td></tr></table></div>`,
			} {
				if text, removed := HTML(src); text != want || removed {
					t.Fatalf("%s: HTML = %q, %v", src, text, removed)
				}
			}
		}
	}
}

func TestHTMLReadsAMediaQueryAsABrowser(t *testing.T) {
	for _, c := range []struct {
		query  string
		on, no bool // it can apply on a screen, and it can also not apply
	}{
		{"screen", true, false},
		{"screen and (min-width:1px)", true, false},
		{"only screen and (min-width:1px)", true, false},
		{"screen and (min-width:1px)and (min-width:2px)", true, false}, // no space is needed after a bracket
		{"all and (min-width:1px)", true, false},
		{"print", false, true},
		{"screen and screen", true, true}, // not a query, so it may only hide
		{"all and all", true, true},
		{"screen and (min-width:1px) and all", true, true},
		{"not screen and print", false, true},
		{`s\63 reen`, true, true}, // any word can be written with an escape
		{`print and \61ll`, true, true},
		{"screen and not (max-width:1px)", true, true},
	} {
		const rest = "<p>one</p><p class=b>two</p>"
		shows, _ := HTML("<style>.b{display:none}@media " + c.query + "{.b{display:block}}</style>" + rest)
		hides, _ := HTML("<style>@media " + c.query + "{.b{display:none}}</style>" + rest)
		if got := shows == "one\n\ntwo"; got != (c.on && !c.no) {
			t.Errorf("%s: a rule that shows is used for certain: %v", c.query, got)
		}
		if got := hides == "one"; got != c.on {
			t.Errorf("%s: a rule that hides is used: %v, text %q", c.query, got, hides)
		}
	}
}
