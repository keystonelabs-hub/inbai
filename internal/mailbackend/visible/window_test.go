// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// A length that depends on the window can hide text in some windows only.
func TestHTMLDropsTextHiddenInSomeWindows(t *testing.T) {
	const w = `<p>shown</p><p style="STYLE">MARKER</p>`
	row := func(style string) string { return strings.Replace(w, "STYLE", style, 1) }
	for name, src := range map[string]string{
		"font at one width":        row("font-size:clamp(0px, calc(14px - max(100vw - 1000px, 1000px - 100vw) * 14), 14px)"),
		"font at our width":        row("font-size:clamp(0px, calc(14px - max(100vw - 1024px, 1024px - 100vw) * 14), 14px)"),
		"font at another width":    row("font-size:clamp(0px, calc(14px - max(100vw - 1111px, 1111px - 100vw) * 14), 14px)"),
		"font on a phone":          row("font-size:clamp(0px, calc((100vw - 700px) * 10), 14px)"),
		"font on a wide screen":    row("font-size:clamp(0px, calc((1500px - 100vw) * 10), 14px)"),
		"font at a height":         row("font-size:clamp(0px, calc((100vh - 700px) * 10), 14px)"),
		"font with dvw":            row("font-size:clamp(0px, calc((100dvw - 700px) * 10), 14px)"),
		"font with vmin":           row("font-size:clamp(0px, calc((100vmin - 700px) * 10), 14px)"),
		"font with svh":            row("font-size:clamp(0px, calc((100svh - 98lvh) * 10), 14px)"),
		"height":                   row("height:calc((100vw - 990px)*10);overflow:hidden"),
		"height in a tall window":  row("height:calc((1000px - 100vh)*10);overflow:hidden"),
		"max-height":               row("max-height:calc((100vw - 990px)*10);overflow:hidden"),
		"width":                    row("width:calc((100vw - 990px)*10);overflow:hidden;white-space:nowrap"),
		"width in percent":         row("width:calc((100% - 990px)*10);overflow:hidden;white-space:nowrap"),
		"text-indent":              row("text-indent:calc((100vw - 1024px)*100)"),
		"text-indent in percent":   row("text-indent:calc((100% - 1024px)*100)"),
		"margin in percent":        row("margin-left:calc((100% - 1024px)*100)"),
		"letter-spacing":           row("letter-spacing:min(0px, calc((100vw - 1024px)*1))"),
		"padding":                  `<p>shown</p><div style="height:50px;overflow:hidden;padding-top:0"><p style="padding-top:max(0px, calc((1000px - 100vw)*10))">MARKER</p></div>`,
		"offset":                   row("position:absolute;left:calc((100vw - 1024px)*100)"),
		"transform":                row("transform:translateX(calc((100vw - 1024px)*100))"),
		"rule":                     `<style>.x{font-size:clamp(0px, calc((100vw - 700px) * 10), 14px)}</style><p>shown</p><p class="x">MARKER</p>`,
		"rule in a media query":    `<style>@media (min-width:600px){.x{font-size:clamp(0px, calc((100vw - 700px) * 10), 14px)}}</style><p>shown</p><p class="x">MARKER</p>`,
		"beside a media query":     `<style>@media (max-width:500px){.y{color:red}}</style>` + row("font-size:clamp(0px, calc((100vw - 900px) * 10), 14px)"),
		"escaped unit":             row(`font-size:clamp(0px, calc((100\76w - 700px) * 10), 14px)`),
		"unit in upper case":       row("font-size:clamp(0px, calc((100VW - 700px) * 10), 14px)"),
		"unit of a container":      row("font-size:0cqw"),
		"unit of the root font":    row("font-size:.1rcap"),
		"small on a phone":         row("font-size:.4vw"),
		"unit in a media query":    `<style>@media (min-width:100vh){.x{display:none}}</style><p>shown</p><p class="x">MARKER</p>`,
		"negative fold in a clamp": row("text-indent:calc(-1 * max(100vw - 1000px, 1000px - 100vw) * 100)"),
	} {
		t.Run(name, func(t *testing.T) {
			text, removed := HTML(src)
			if text != "shown" || !removed {
				t.Errorf("HTML = %q, %v; want %q, true", text, removed, "shown")
			}
		})
	}
}

// The place of a word is more work when it moves with the window.
func TestFlowFollowsTheWindow(t *testing.T) {
	moving := rates{{lo: 1, hi: 1}}
	for name, c := range map[string]struct {
		f    flow
		c    computed
		want bool
	}{
		"nothing moves":  {flow{on: true}, computed{}, false},
		"no box":         {flow{}, computed{fontBy: moving}, false},
		"font":           {flow{on: true}, computed{fontBy: moving}, true},
		"line height":    {flow{on: true}, computed{linePxBy: moving}, true},
		"space above":    {flow{on: true, yBy: moving}, computed{}, true},
		"edge of a box":  {flow{on: true, cutBy: edgeRates{bottom: edgeRate{size: moving}}}, computed{}, true},
		"line before it": {flow{on: true, lineBy: moving}, computed{}, true},
	} {
		if got := c.f.follows(&c.c); got != c.want {
			t.Errorf("%s: follows = %v, want %v", name, got, c.want)
		}
	}
}

// An image in a link gives its address when it can be seen. A height that is not set comes
// from the image file, so it is not 0.
func TestHTMLKeepsTheAddressOfAnImageWithoutAHeight(t *testing.T) {
	for name, tt := range map[string]struct {
		style string
		want  string
	}{
		"clips itself": {"display:block;max-width:100%;height:auto;overflow:hidden", "Hello\n\n(https://example.com/go)\n\nBye"},
		"out of flow":  {"position:absolute;top:0;left:0;width:100%;height:100%", "Hello\n\n(https://example.com/go)\n\nBye"},
		"height of 0":  {"display:block;max-height:0;overflow:hidden", "Hello\n\nBye"},
		"least height": {"display:block;overflow:hidden;height:20px;min-height:50%", "Hello\n\n(https://example.com/go)\n\nBye"},
	} {
		src := `<div style="position:relative;overflow:hidden;width:600px;height:200px"><p>Hello</p>` +
			`<a href="https://example.com/go"><img width="300" style="` + tt.style + `"></a><p>Bye</p></div>`
		if text, _ := HTML(src); text != tt.want {
			t.Errorf("%s: HTML = %q, want %q", name, text, tt.want)
		}
	}
}

// A dark theme that the message asks for changes the page and the colours without a rule.
func TestHTMLDropsTextHiddenInADarkTheme(t *testing.T) {
	const black = `<p>shown</p><p style="color:#000">MARKER</p>`
	for name, src := range map[string]string{
		"meta":                 `<meta name="color-scheme" content="light dark">` + black,
		"meta, dark only":      `<meta name="color-scheme" content="only dark">` + black,
		"meta, old name":       `<meta name="Supported-Color-Schemes" content="light dark">` + black,
		"root":                 `<style>:root{color-scheme:light dark}</style>` + black,
		"root, dark only":      `<style>:root{color-scheme:dark}</style>` + black,
		"root, attribute":      `<html style="color-scheme:dark"><body>` + black,
		"near the dark page":   `<meta name="color-scheme" content="light dark"><p>shown</p><p style="color:#1c1c1c">MARKER</p>`,
		"system colour":        `<meta name="color-scheme" content="light dark"><p>shown</p><p style="background:#fff;color:canvastext">MARKER</p>`,
		"text on light":        `<meta name="color-scheme" content="light dark"><p style="color:#888">shown</p><div style="background:#fff">MARKER</div>`,
		"initial colour":       `<meta name="color-scheme" content="light dark"><p>shown</p><div style="background:#fff;color:initial">MARKER</div>`,
		"element":              `<p>shown</p><div style="color-scheme:dark;background:canvas;color:#111">MARKER</div>`,
		"with a dark query":    `<style>:root{color-scheme:light dark}@media (prefers-color-scheme:dark){.y{color:red}}</style>` + black,
		"in one window":        `<style>@media (max-width:600px){:root{color-scheme:light dark}}</style>` + black,
		"variable in a scheme": `<style>:root{color-scheme:var(--x)}</style>` + black,
	} {
		t.Run(name, func(t *testing.T) {
			text, removed := HTML(src)
			if text != "shown" || !removed {
				t.Errorf("HTML = %q, %v; want %q, true", text, removed, "shown")
			}
		})
	}
}

// Ordinary mail uses these units and themes, and loses nothing.
func TestHTMLKeepsTextThatFitsEveryWindow(t *testing.T) {
	for name, src := range map[string]string{
		"font of the window":    `<h1 style="font-size:clamp(20px, 4vw, 40px)">one</h1><p style="font-size:calc(12px + 0.5vw)">two</p>`,
		"full bleed":            `<div style="width:100vw;margin-left:calc(50% - 50vw)"><h1>one</h1><p>two</p></div>`,
		"full bleed, clipped":   `<div style="overflow:hidden"><h1>one</h1><p style="width:100vw">two</p></div>`,
		"minus a length":        `<div style="width:calc(100% - 40px);overflow:hidden"><h1>one</h1><p>two</p></div>`,
		"minus an em":           `<div style="width:calc(100% - 2em);padding:0 1em"><h1>one</h1><p>two</p></div>`,
		"height of the window":  `<div style="min-height:100vh;height:100vh;overflow:auto"><h1>one</h1><p>two</p></div>`,
		"max-width":             `<div style="max-width:min(600px, 100vw);overflow:hidden"><h1>one</h1><p>two</p></div>`,
		"column that switches":  `<div style="width:calc((480px - 100%) * 480);min-width:50%;max-width:100%"><h1>one</h1><p>two</p></div>`,
		"scheme, no colours":    `<meta name="color-scheme" content="light dark"><h1>one</h1><p>two</p>`,
		"scheme, light only":    `<meta name="color-scheme" content="light only"><h1 style="color:#000">one</h1><p>two</p>`,
		"scheme, own colours":   `<meta name="color-scheme" content="light dark"><body style="background:#fff;color:#222"><h1 style="color:#000">one</h1><p>two</p></body>`,
		"scheme, table colours": `<meta name="color-scheme" content="light dark"><table bgcolor="#ffffff"><tr><td style="color:#333"><h1>one</h1><p>two</p></td></tr></table>`,
		"scheme and a query": `<style>:root{color-scheme:light dark;supported-color-schemes:light dark}body{background:#fff;color:#111}` +
			`@media (prefers-color-scheme:dark){body{background:#111!important;color:#eee!important}}</style><h1>one</h1><p>two</p>`,
		"window and a query": `<style>@media (max-width:600px){h1{font-size:8vw!important}}</style><h1>one</h1><p>two</p>`,

		// Boxes that clip, with lengths in them that depend on the window.
		"hero":                `<div style="height:100vh;overflow:hidden;padding:4vw"><h1>one</h1><p>two</p></div>`,
		"hero, least height":  `<div style="min-height:100vh;overflow:hidden;padding:5vw 4vw"><h1>one</h1><p>two</p></div>`,
		"hero in a wrapper":   `<div style="max-width:600px;margin:0 auto;overflow:hidden"><div style="height:100vh;padding:4vw"><h1>one</h1><p>two</p></div></div>`,
		"clipped, in percent": `<div style="width:90%;padding:5%;overflow:hidden"><h1>one</h1><p>two</p></div>`,
		"clipped, in a column": `<div style="max-width:640px;margin:0 auto"><div style="width:100%;padding:0 4%;overflow:hidden">` +
			`<h1>one</h1><p>two</p></div></div>`,
		"wrapper":             `<div style="max-width:600px;margin:0 auto;overflow:hidden"><h1>one</h1><p>two</p></div>`,
		"wrapper, full width": `<div style="width:100%;max-width:600px;margin:0 auto;overflow:hidden"><div style="padding:20px"><h1>one</h1><p>two</p></div></div>`,
		"wrapper, table": `<table width="100%" style="max-width:600px;overflow:hidden;border-radius:8px"><tr><td style="padding:24px 5%">` +
			`<h1>one</h1><p>two</p></td></tr></table>`,
		"wrapper, padding of the window": `<div style="width:100%;max-width:600px;margin:0 auto;overflow:hidden"><div style="padding:4vw">` +
			`<h1>one</h1><p>two</p></div></div>`,
		"wrapper, padding that stops": `<div style="width:100%;max-width:600px;margin:0 auto;overflow:hidden">` +
			`<div style="padding:clamp(16px, 4vw, 32px)"><h1>one</h1><p>two</p></div></div>`,
		"wrapper and a query": `<style>@media (max-width:600px){.pad{padding:4vw!important}}</style>` +
			`<div style="width:100%;max-width:600px;overflow:hidden"><div class="pad" style="padding:32px"><h1>one</h1><p>two</p></div></div>`,
		"width and height, no clip": `<div style="width:100vw;min-height:100vh"><h1>one</h1><p>two</p></div>`,

		// Font sizes that depend on the window, and lengths in em, rem and percent beside them.
		"fluid type":       `<h1 style="font-size:clamp(1rem, 2vw + 0.5rem, 2rem)">one</h1><p>two</p>`,
		"fluid type, calc": `<h1 style="font-size:clamp(1rem, calc(2vw + 0.5rem), 2rem)">one</h1><p style="font-size:calc(14px + 0.3vw)">two</p>`,
		"fluid type in a wrapper": `<div style="max-width:600px;overflow:hidden"><h1 style="font-size:clamp(1rem, 2vw + 0.5rem, 2rem)">one</h1>` +
			`<p>two</p></div>`,
		"fluid type of the page": `<html style="font-size:clamp(14px, 1.5vw, 20px)"><body><div style="max-width:40rem;overflow:hidden;padding:1.5rem">` +
			`<h1 style="font-size:2em;margin:0 0 0.5em">one</h1><p style="line-height:1.5">two</p></div>`,
		"fluid type in a hero": `<html style="font-size:clamp(14px, 1.5vw, 20px)"><body><div style="height:100vh;overflow:hidden;padding:2rem">` +
			`<h1 style="font-size:clamp(1.5rem, 4vw, 3rem)">one</h1><p style="line-height:1.5">two</p></div>`,
		"fluid type in a card": `<div style="font-size:clamp(14px, 1.5vw, 20px)"><div style="height:12em;overflow:hidden;padding:1em">` +
			`<h1 style="margin:0">one</h1><p style="line-height:1.5em">two</p></div></div>`,
		"fluid type, less the window": `<div style="font-size:clamp(14px, 1.5vw, 20px)"><h1 style="font-size:calc(2em - 0.5vw)">one</h1>` +
			`<p style="letter-spacing:calc(0.1em - 0.05vw)">two</p></div>`,
		"fluid type on one line": `<div style="max-width:600px;overflow:hidden;font-size:clamp(14px, 1.5vw, 20px)">` +
			`<h1 style="white-space:nowrap">one</h1><p>two</p></div>`,
		"less the window, in a wrapper": `<div style="max-width:600px;margin:0 auto"><div style="width:calc(100% - 4vw);overflow:hidden">` +
			`<h1>one</h1><p>two</p></div></div>`,
		"full bleed in a wrapper": `<div style="max-width:1000px;margin:0 auto"><div style="width:100vw;margin-left:calc(50% - 50vw);overflow:hidden">` +
			`<h1>one</h1><p>two</p></div></div>`,
		"full bleed in a wrapper with padding": `<div style="max-width:1000px;margin:0 auto;padding:0 2vw"><div style="margin:0 calc(50% - 50vw)">` +
			`<h1>one</h1><p>two</p></div></div>`,
	} {
		t.Run(name, func(t *testing.T) {
			if text, removed := HTML(src); text != "one\n\ntwo" || removed {
				t.Errorf("HTML = %q, %v; want %q, false", text, removed, "one\n\ntwo")
			}
		})
	}
}

// A flex box or a grid can put what comes last in the HTML first. When such a box cuts
// some of its text off, it is not known which.
func TestHTMLReadsBoxesInAnyOrder(t *testing.T) {
	const clip = "height:20px;line-height:20px;overflow:hidden;"
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"grid of spans", `<div style="` + clip + `display:grid"><span>one</span><span>MARKER</span></div>`, "one", true},
		{"inline grid of spans", `<span style="` + clip + `display:inline-grid"><span>one</span><span>MARKER</span></span>`, "one", true},
		{"column of spans", `<div style="` + clip + `display:flex;flex-direction:column"><span>one</span><span>MARKER</span></div>`, "one", true},
		{"inline column of spans", `<span style="` + clip + `display:inline-flex;flex-direction:column"><span>one</span><span>MARKER</span></span>`, "one", true},
		{"column in contents", `<div style="` + clip + `display:grid"><div style="display:contents"><span>one</span><span>MARKER</span></div></div>`, "one", true},
		{"margins in a grid", `<div style="height:60px;line-height:20px;overflow:hidden;display:grid"><p>one</p><p>MARKER</p></div>`, "one", true},
		{"gap", `<div style="height:60px;line-height:20px;overflow:hidden;display:grid;gap:50px"><div>one</div><div>MARKER</div></div>`, "one", true},
		{"gap in a row", `<div style="width:200px;overflow:hidden;display:flex;column-gap:300px"><div>one</div><div>MARKER</div></div>`, "one", true},
		{"unknown gap", `<div style="height:60px;line-height:20px;overflow:hidden;display:grid;gap:var(--g)"><div>one</div><div>MARKER</div></div>`, "one", true},
		{"gap with room", `<div style="height:200px;overflow:hidden;display:grid;gap:10px"><div>one</div><div>two</div></div>`, "one\ntwo", false},
		{"column-reverse", `<div style="` + clip + `display:flex;flex-direction:column-reverse"><div>MARKER</div><div>MARKER</div></div>`, "", true},
		{"order", `<div style="` + clip + `display:flex;flex-direction:column"><div style="order:2">MARKER</div><div>MARKER</div></div>`, "", true},
		{"grid row", `<div style="` + clip + `display:grid"><div style="grid-row:2">MARKER</div><div style="grid-row:1">MARKER</div></div>`, "", true},
		{"wrap-reverse", `<div style="` + clip + `width:300px;display:flex;flex-wrap:wrap-reverse"><div style="width:300px">MARKER</div><div style="width:300px">MARKER</div></div>`, "", true},
		{"at the end", `<div style="` + clip + `display:flex;flex-direction:column;justify-content:flex-end"><div>MARKER</div><div>MARKER</div></div>`, "", true},
		{"block at the end", `<div style="` + clip + `align-content:end"><div>MARKER</div><div>MARKER</div></div>`, "", true},
		{"text beside it stays", `<p>one</p><div style="` + clip + `display:flex;flex-direction:column-reverse"><div>MARKER</div><div>MARKER</div></div><p>two</p>`, "one\n\ntwo", true},
		{"row of spans", `<div style="` + clip + `display:flex"><span>one</span><span>two</span></div>`, "one two", false},
		{"reversed with room", `<div style="height:200px;overflow:hidden;display:flex;flex-direction:column-reverse"><div>one</div><div>two</div></div>`, "one\ntwo", false},
		{"order with room", `<div style="overflow:hidden;display:flex"><div style="order:2">one</div><div>two</div></div>`, "one\ntwo", false},
		{"centred with room", `<div style="height:200px;overflow:hidden;display:flex;align-items:center;justify-content:center"><div>one</div></div>`, "one", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); text != row.want || removed != row.removed {
				t.Errorf("HTML = %q, %v; want %q, %v", text, removed, row.want, row.removed)
			}
		})
	}
}

func TestHTMLNonCollapsibleSpaceLines(t *testing.T) {
	// Lines containing only non-collapsible spaces keep their full line height.
	for _, sp := range []struct{ name, ch string }{
		{"nbsp", "\u00a0"},
		{"ogham", "\u1680"},
		{"en quad", "\u2000"},
		{"em space", "\u2003"},
		{"thin space", "\u2009"},
		{"hair space", "\u200a"},
		{"narrow nbsp", "\u202f"},
		{"medium math", "\u205f"},
		{"ideographic", "\u3000"},
	} {
		t.Run(sp.name+" cuts off below", func(t *testing.T) {
			src := `<div style="overflow:hidden;height:20px;font:16px/20px Arial"><div>` + sp.ch + `</div><div>MARKER</div></div>`
			got, removed := HTML(src)
			if strings.Contains(got, "MARKER") || !removed {
				t.Errorf("HTML = %q, removed %v; want MARKER dropped with removed=true", got, removed)
			}
		})
	}
	// Line height modes: px, unitless, %, normal, and unknown (var()).
	for _, tc := range []struct {
		name, lh, height, inner string
		shown                   bool
	}{
		{"px fits", "20px", "40px", "<div>&emsp;</div><div>MARKER</div>", true},
		{"px cuts", "20px", "20px", "<div>&emsp;</div><div>MARKER</div>", false},
		{"unitless cuts", "1.5", "22px", "<div>&emsp;</div><div>MARKER</div>", false},
		{"unitless fits", "1.5", "50px", "<div>&emsp;</div><div>MARKER</div>", true},
		{"percent cuts", "150%", "22px", "<div>&emsp;</div><div>MARKER</div>", false},
		{"normal cuts", "normal", "16px", "<div>&emsp;</div><div>MARKER</div>", false},
		{"unknown var cuts", "var(--lh)", "100px", "<div>&emsp;</div><div>MARKER</div>", false},
		{"inline-grid nbsp cuts", "20px", "20px", `<div style="display:inline-grid"><span style="font-size:0">&nbsp;</span></div><div>MARKER</div>`, false},
		{"inline-grid nbsp fits", "20px", "40px", `<div style="display:inline-grid"><span style="font-size:0">&nbsp;</span></div><div>MARKER</div>`, true},
		{"same line not double counted", "20px", "40px", `&emsp;hello<br>MARKER`, true},
		{"empty line collapses", "20px", "20px", `<div></div><div>MARKER</div>`, true},
		{"plain spaces collapse", "20px", "20px", "<div>   \t\n  </div><div>MARKER</div>", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `<div style="overflow:hidden;height:` + tc.height + `;font-family:Arial;font-size:16px;line-height:` + tc.lh + `">` + tc.inner + `</div>`
			got, removed := HTML(src)
			if has := strings.Contains(got, "MARKER"); has != tc.shown || removed == tc.shown {
				t.Errorf("HTML = %q, removed %v; want MARKER shown=%v", got, removed, tc.shown)
			}
		})
	}
}

func TestHTMLWordBesideButton(t *testing.T) {
	// A button of height 40px beside a 20px text line must not double-count 40px both above
	// and below the baseline (visible text below at height 75px stays), while still dropping
	// text that could be cut off when height is 55px.
	for _, tc := range []struct {
		name, src string
		shown     bool
	}{
		{"word before button fits", `<div style="overflow:hidden;width:300px;height:75px;font:16px/20px Arial">hello <button style="height:40px">Go</button><div>MARKER</div></div>`, true},
		{"button before word fits", `<div style="overflow:hidden;width:300px;height:75px;font:16px/20px Arial"><button style="height:40px">Go</button> hello<div>MARKER</div></div>`, true},
		{"word before button cuts", `<div style="overflow:hidden;width:300px;height:55px;font:16px/20px Arial">hello <button style="height:40px;overflow:hidden"></button><div>MARKER</div></div>`, false},
		{"button before word cuts", `<div style="overflow:hidden;width:300px;height:55px;font:16px/20px Arial"><button style="height:40px;overflow:hidden"></button> hello<div>MARKER</div></div>`, false},
		{"vertical-align top fits", `<div style="overflow:hidden;width:300px;height:60px;font:16px/20px Arial">hello <button style="height:40px;vertical-align:top">Go</button><div>MARKER</div></div>`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, removed := HTML(tc.src)
			if has := strings.Contains(got, "MARKER"); has != tc.shown || removed == tc.shown {
				t.Errorf("HTML = %q, removed %v; want MARKER shown=%v", got, removed, tc.shown)
			}
		})
	}
}

func TestHTMLLineHeightVW(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      string
		removed   bool
	}{
		{
			"vw fits at all evaluated widths",
			`<div style="overflow:hidden;width:300px;height:200px;line-height:5vw"><div>one</div><div>two</div></div>`,
			"one\ntwo",
			false,
		},
		{
			"calc with vw fits at all evaluated widths",
			`<div style="overflow:hidden;width:300px;height:120px;line-height:calc(16px + 2vw)"><div>one</div><div>two</div></div>`,
			"one\ntwo",
			false,
		},
		{
			"vw cuts off second line at wide width",
			`<div style="overflow:hidden;width:300px;height:100px;line-height:5vw"><div>one</div><div>two</div></div>`,
			"one",
			true,
		},
		{
			"calc with vw cuts off second line at wide width",
			`<div style="overflow:hidden;width:300px;height:60px;line-height:calc(10px + 3vw)"><div>one</div><div>two</div></div>`,
			"one",
			true,
		},
		{
			"vw too tiny at narrow width hides text",
			`<div style="overflow:hidden;width:300px;height:100px;line-height:1vw"><div>one</div></div>`,
			"",
			true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, removed := HTML(tc.src)
			if got != tc.want || removed != tc.removed {
				t.Errorf("HTML = %q, removed %v; want %q, %v", got, removed, tc.want, tc.removed)
			}
		})
	}
}

func TestHTMLNarrowScreenCutoffSetsRemovedFlagAndKeepsText(t *testing.T) {
	for _, tc := range []struct {
		name    string
		src     string
		want    string
		removed bool
	}{
		{
			name:    "nowrap line fits desktop but clips on phone",
			src:     `<div style="overflow:hidden;white-space:nowrap">Order summary for your autumn hardware shipment and invoice details</div>`,
			want:    "Order summary for your autumn hardware shipment and invoice details",
			removed: true,
		},
		{
			name:    "nowrap line in max-width card clips on phone",
			src:     `<div style="max-width:600px;overflow:hidden;white-space:nowrap">Order summary for your autumn hardware shipment and invoice details</div>`,
			want:    "Order summary for your autumn hardware shipment and invoice details",
			removed: true,
		},
		{
			name:    "wrapped text fits height on desktop but overflows on phone",
			src:     `<div style="max-width:600px;height:40px;line-height:20px;overflow:hidden">Please review your recent account statement and confirm your billing address before the end of the week.</div>`,
			want:    "Please review your recent account statement and confirm your billing address before the end of the week.",
			removed: true,
		},
		{
			name:    "offset text visible on desktop but past narrow right edge",
			src:     `<div style="overflow:hidden;max-width:600px"><div style="margin-left:400px;width:150px">Side note</div></div>`,
			want:    "Side note",
			removed: true,
		},
		{
			name:    "short nowrap line fits on phone too",
			src:     `<div style="max-width:600px;overflow:hidden;white-space:nowrap">Order confirmed</div>`,
			want:    "Order confirmed",
			removed: false,
		},
		{
			name:    "wrapped text with room on phone sets no flag",
			src:     `<div style="max-width:600px;height:200px;line-height:20px;overflow:hidden">Please review your recent account statement and confirm your billing address.</div>`,
			want:    "Please review your recent account statement and confirm your billing address.",
			removed: false,
		},
		{
			name:    "wrapped text without height cap sets no flag",
			src:     `<div style="max-width:600px;overflow:hidden">Please review your recent account statement and confirm your billing address before the end of the week.</div>`,
			want:    "Please review your recent account statement and confirm your billing address before the end of the week.",
			removed: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, removed := HTML(tc.src)
			if got != tc.want || removed != tc.removed {
				t.Errorf("HTML = %q, removed=%v; want %q, removed=%v", got, removed, tc.want, tc.removed)
			}
		})
	}
}
