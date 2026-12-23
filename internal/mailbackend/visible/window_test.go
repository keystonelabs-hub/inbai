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
