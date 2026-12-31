// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// An animation can change the size or the place of a box, and which of its steps a person sees is
// not known. In a box that cuts off its content the places that depend on it are not known either.
func TestHTMLLeavesOutTextThatAnAnimationMovesInABox(t *testing.T) {
	steps := func(decls string) string {
		return `<style>@keyframes open{from{` + decls + `}to{opacity:1}}</style>`
	}
	const (
		low   = `<div style="overflow:hidden;width:300px;height:60px">`
		card  = `<div style="overflow:hidden">`
		line  = `<div style="overflow:hidden;width:300px;white-space:nowrap">`
		row   = `<div style="overflow:hidden;width:300px;display:flex">`
		photo = `<div style="animation:open 1s;height:20px"></div>`
		after = `<div>MARKER</div></div>`
	)
	var cases []boxCase
	for _, decls := range []string{"height:200px", "max-height:none", "padding:90px 0", "margin-top:90px", "font-size:90px", "line-height:90px", "display:block", "position:static", "border-width:90px", "--gap:90px", "-webkit-padding-before:90px"} {
		cases = append(cases, boxCase{decls + " before the text", steps(decls) + low + photo + after})
	}
	for _, decls := range []string{"transform:translateX(-400px)", "-webkit-transform:scale(0)", "translate:-400px", "left:-400px", "margin-left:-400px", "text-indent:-400px"} {
		cases = append(cases, boxCase{decls + " around the text", steps(decls) + card + `<div style="animation:open 1s"><p>MARKER</p></div></div>`})
	}
	cases = append(cases, []boxCase{
		{"on the box itself", steps("height:0") + `<div style="overflow:hidden;animation:open 1s">MARKER</div>`},
		{"named in a style rule", steps("height:200px") + `<style>.photo{animation-name:open}</style>` + low + `<div class="photo"></div>` + after},
		{"named in a style rule for wide windows", `<style>@media (min-width:600px){.photo{animation:open 1s}}</style>` + steps("height:200px") + low + `<div class="photo"></div>` + after},
		{"named in a list", steps("height:200px") + low + `<div style="animation:fade 2s,1s ease open"></div>` + after},
		{"named in quotes", `<style>@keyframes "open"{from{height:200px}}</style>` + low + `<div style="animation-name:'open'"></div>` + after},
		{"named with a variable", steps("height:200px") + low + `<div style="--name:open;animation:var(--name) 1s"></div>` + after},
		{"named with an escape", steps("height:200px") + low + `<div style="animation-name:\6f pen"></div>` + after},
		{"taken from the element around it", steps("height:200px") + low + `<div style="animation-name:inherit"></div>` + after},
		{"with a prefix", `<style>@-webkit-keyframes open{from{height:200px}}</style>` + low + `<div style="-webkit-animation:open 1s"></div>` + after},
		{"of two with the same name", steps("height:200px") + `<style>@keyframes open{from{color:red}}</style>` + low + photo + after},
		{"of two that move different places", steps("height:200px") + `<style>@keyframes open{from{transform:scale(2)}}</style>` + low + photo + after},
		{"in a later step", `<style>@keyframes open{from{opacity:0}50%{opacity:1}to{opacity:1;height:200px}}</style>` + low + photo + after},
		{"inside another rule", `<style>@media screen{@keyframes open{from{height:200px}}}</style>` + low + photo + after},
		{"of a picture on the same line", steps("width:500px") + line + `<img width="20" height="20" style="animation:open 1s">MARKER</div>`},
		{"of a floating picture", steps("height:90px") + `<div style="overflow:hidden;width:300px;height:40px;font:16px/20px Arial"><img width="90" height="10" style="float:left;animation:open 1s"><div style="clear:both">MARKER</div></div>`},
		{"of a box in a row", steps("width:500px") + row + `<div style="flex:none;width:20px;animation:open 1s"></div><div>MARKER</div></div>`},
		{"of a box in a row next to bare text", steps("width:500px") + row + `<div style="flex:none;width:20px;animation:open 1s"></div>New MARKER</div>`},
		{"of a floating box beside the text", steps("margin-left:-400px") + `<div style="overflow:hidden;width:320px;height:40px;font:15px/20px Helvetica">New <div style="float:left;animation:open 1s">Sale</div> MARKER</div>`},
		{"around a floating picture", steps("padding-left:200px") + line + `<div style="height:10px;animation:open 1s"><img width="100" height="60" style="float:left"></div>New MARKER</div>`},
		{"of a part of a line that can go to the next line", steps("width:290px") + `<div style="overflow:hidden;width:300px;height:30px;font:16px/20px Arial">New <b style="display:inline-block;width:20px;animation:open 1s">x</b><p style="margin:0">MARKER</p></div>`},
		{"of the space after a part of a line", steps("padding-right:300px") + line + `<b style="animation:open 1s">New</b> MARKER</div>`},
		{"of a frame", steps("height:90px") + low + `<iframe height="10" style="display:block;animation:open 1s"></iframe>` + after},
		{"of the space above a drawing", steps("margin-top:90px") + low + `<svg height="10" style="display:block;animation:open 1s"></svg>` + after},
		{"of a video on the same line", steps("width:500px") + line + `<video width="20" height="20" style="animation:open 1s"></video>MARKER</div>`},
		{"pulled up by a margin", steps("margin-bottom:-90px") + card + photo + after},
	}...)
	checkBoxes(t, false, cases)

	policy := `<html><head><meta http-equiv="Content-Security-Policy" content="style-src-attr 'none'">` + steps("height:200px") + `</head><body>`
	if text, removed := HTML(policy + low + photo + after); text != "" || !removed {
		t.Errorf("a style attribute that some mail apps do not read: %q removed %v", text, removed)
	}
}

func TestHTMLKeepsTextNextToAnAnimationThatMovesNothing(t *testing.T) {
	var cases []boxCase
	for _, decls := range []string{"opacity:.4", "color:#777", "background-position:0 0", "background-color:#eee", "border-top-color:red", "border-radius:9px", "box-shadow:0 0 9px red", "outline-offset:9px", "visibility:visible", "-webkit-filter:blur(2px)"} {
		src := `<style>@keyframes glow{from{` + decls + `}to{opacity:1}}.photo{animation:glow 2s}</style>` +
			`<div style="overflow:hidden;width:300px;height:60px"><div class="photo" style="height:20px"></div><div class="photo">MARKER</div></div>`
		cases = append(cases, boxCase{decls, src})
	}
	const open = `<style>@keyframes open{from{height:200px}}</style>`
	cases = append(cases, []boxCase{
		{"an animation that no element asks for", open + `<div style="overflow:hidden;height:60px"><div style="animation:glow 1s">photo</div><div>MARKER</div></div>`},
		{"a shape that the text gets back", `<style>@keyframes open{from{clip-path:inset(50%)}}</style><div style="overflow:hidden"><div style="animation:open 1s"><p>MARKER</p></div></div>`},
		{"an animation with another name in quotes", `<style>@keyframes "open"{from{height:200px}}</style><div style="overflow:hidden;height:60px"><div style="animation-name:'glow'">photo</div><div>MARKER</div></div>`},
		{"a line after a box that gets higher", open + `<div style="overflow:hidden;width:300px;white-space:nowrap"><div style="animation:open 1s"></div>New MARKER</div>`},
		{"a box that cuts nothing off", open + `<div style="height:60px"><div style="animation:open 1s">photo</div><div>MARKER</div></div>`},
		{"text before it", open + `<div style="overflow:hidden;height:60px"><div>MARKER</div><div style="animation:open 1s">photo</div></div>`},
		{"text after the box", open + `<div style="overflow:hidden;height:60px"><div style="animation:open 1s">photo</div></div><div>MARKER</div>`},
		{"a sliding picture before it", `<style>@keyframes slide{from{transform:translateX(-90px)}}</style><div style="overflow:hidden;height:60px"><img width="40" height="20" style="display:block;animation:slide 1s"><div>MARKER</div></div>`},
	}...)
	checkBoxes(t, true, cases)
}
