// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// An element whose content is never read takes up the room it has on the page, and most of
// them have none.
func TestHTMLKeepsTextAfterAnElementThatIsNotRead(t *testing.T) {
	const box = `<div style="overflow:hidden;height:100px">`
	const end = `<p style="margin:0">MARKER</p></div>`
	checkBoxes(t, true, []boxCase{
		{"small drawing", box + `<svg width="24" height="24" viewBox="0 0 24 24"><path d="M0 0h24v24z"/></svg>` + end},
		{"small drawing on its own line", box + `<svg style="display:block;width:24px;height:24px" viewBox="0 0 24 24"></svg>` + end},
		{"drawing with a size from a style sheet", `<style>.icon{width:20px;height:20px}</style>` + box + `<svg class="icon" viewBox="0 0 24 24"></svg>` + end},
		{"drawing in a card without a height", `<div style="overflow:hidden;max-width:600px"><svg viewBox="0 0 600 200"></svg>` + end},
		{"film in a card without a height", `<div style="overflow:hidden;max-width:600px"><video width="600" height="300" controls></video>` + end},
		{"text that is not shown yet", box + `<div hidden>` + lines(20) + `</div>` + end},
		{"height on a box that is not shown", box + `<div hidden style="height:800px">some words</div>` + end},
		{"closed dialog", box + `<dialog style="height:800px">some words</dialog>` + end},
		{"dialog over the page", box + `<dialog style="display:block;height:800px">some words</dialog>` + end},
		{"box over the page", box + `<div popover style="display:block;height:800px">some words</div>` + end},
		{"sound without buttons", box + `<audio style="height:800px"></audio>` + end},
		{"bar", box + `<progress max="100" value="40">` + lines(20) + `</progress>` + end},
		{"formula", `<div style="overflow:hidden"><math><mi>x</mi></math>` + end},
		{"style sheet in the text", box + `<style>p{color:#333}</style>` + end},
		{"template", box + `<template style="display:block">` + lines(20) + `</template>` + end},
	})
}

// The height of a drawing without one of its own comes from its width and its viewBox.
func TestHTMLKeepsTextBelowADrawingWithAViewBox(t *testing.T) {
	const box = `<div style="overflow:hidden;width:600px;height:100px">`
	const wide = `<div style="overflow:hidden;max-width:600px;max-height:600px">`
	const end = `<p style="margin:0">MARKER</p></div>`
	checkBoxes(t, true, []boxCase{
		{"width of an icon", box + `<svg viewBox="0 0 24 24" width="24"></svg>` + end},
		{"width in a style", box + `<svg viewBox="0 0 24 24" style="width:24px"></svg>` + end},
		{"width in a style sheet", `<style>.icon{width:1.5em}</style>` + box + `<svg class="icon" viewBox="0 0 24 24"></svg>` + end},
		{"sizes in em", box + `<svg viewBox="0 0 24 24" width="1em" height="1em"></svg>` + end},
		{"height that is not set", box + `<svg viewBox="0 0 24 24" width="24" height="24" style="height:auto"></svg>` + end},
		{"wide banner", wide + `<svg viewBox="0 0 600 200" width="100%"></svg>` + end},
		{"banner as wide as the box", wide + `<svg viewBox="0 0 600 200" style="display:block"></svg>` + end},
		{"greatest width", wide + `<svg viewBox="0,0,100,100" style="max-width:120px"></svg>` + end},
		{"film with a shape", wide + `<video width="300" style="aspect-ratio:3/2"></video>` + end},
		{"frame with a shape", wide + `<iframe width="300" style="aspect-ratio:2"></iframe>` + end},
	})
}

func lines(n int) string { return strings.Repeat("<p>some words</p>", n) }

func TestHTMLKeepsTheTextOfAnOrdinaryCard(t *testing.T) {
	const fonts = `font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Arial,sans-serif;`
	var cases []boxCase
	for _, card := range []boxCase{
		{"of any height", `<div style="max-width:600px;margin:0 auto;border:1px solid #ddd;border-radius:12px;overflow:hidden">`},
		{"with a height", `<div style="max-width:600px;height:400px;border-radius:12px;overflow:hidden">`},
		{"with a greatest height", `<div style="width:100%;max-width:600px;max-height:500px;overflow:hidden">`},
	} {
		for _, in := range []boxCase{
			{"an image without a height", `<img src="a.png" width="600" alt="Banner" style="display:block;width:100%;height:auto"><p style="padding:0 24px">MARKER</p>`},
			{"an image without a size", `<img src="a.png" alt="Banner" style="max-width:100%"><p>MARKER</p>`},
			{"the fonts of the system", `<div style="` + fonts + `font-size:16px;line-height:1.5;padding:24px"><h2 style="margin:0 0 12px">Hello there</h2><p>MARKER</p></div>`},
			{"a heading and a button", `<div style="padding:32px"><h1 style="margin:0 0 16px;font-size:28px">Some words</h1><a href="https://example.com" style="display:inline-block;padding:12px 24px;border-radius:6px">Go</a><p>MARKER</p></div>`},
			{"a drawing", `<div style="padding:24px"><svg width="24" height="24" viewBox="0 0 24 24"></svg><p>MARKER</p></div>`},
			{"a grid where there is one", `<style>@supports (display:grid){.g{display:grid;grid-template-columns:1fr 1fr;gap:12px}}</style><div class="g"><div>some words</div><div>MARKER</div></div>`},
			{"a box over a coloured one", `<div style="height:120px;background:#06f"></div><div style="margin:-40px 24px 0;background:#fff;padding:24px"><p>MARKER</p></div>`},
		} {
			cases = append(cases, boxCase{card.name + ", " + in.name, card.src + in.src + `</div>`})
		}
	}
	checkBoxes(t, true, cases)
}
