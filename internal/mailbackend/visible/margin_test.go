// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// The margin of the first thing in a box goes through the top of that box, unless something
// there stops it. The text below then starts at the end of the box, not lower.
func TestHTMLKeepsTextBelowABoxWithAMargin(t *testing.T) {
	const box = `<div style="overflow:hidden;height:100px">`
	const end = `<p style="margin:0">MARKER</p></div>`
	const item = `<div style="margin-top:40px">some words</div></div>`
	checkBoxes(t, true, []boxCase{
		{"plain", box + `<div style="margin-top:40px;height:20px">some words</div>` + end},
		{"on the first thing in it", box + `<div style="height:20px">` + item + end},
		{"space above it", box + `<div style="height:70px;padding-top:1px">` + item + end},
		{"a line above it", box + `<div style="height:70px;border-top:1px solid #ccc">` + item + end},
		{"a box that keeps its margins", box + `<div style="height:70px;display:flow-root">` + item + end},
		{"a box that cuts", box + `<div style="height:70px;overflow:hidden">` + item + end},
		{"a margin at the end of a box with a height", box + `<div style="height:70px"><p style="margin:0 0 90px">some words</p></div>` + end},
		{"margins that meet", box + `<p style="margin:0 0 40px">some words</p><div style="margin-top:40px">` + end + `</div>`},
		{"a margin below 0 after a space", box + `<div style="height:150px"></div><div style="margin-top:-150px"></div>` + end},
	})
}

func TestHTMLKeepsTextInABoxThatMovesWithTheMarginInIt(t *testing.T) {
	checkBoxes(t, true, []boxCase{
		{"a paragraph", `<div style="overflow:clip;height:100px"><p>MARKER</p></div>`},
		{"after a table", `<div style="overflow:hidden;height:100px"><p>some words</p><table><tr><td></td></tr></table><p style="margin:0">MARKER</p></div>`},
		{"after a summary", `<div style="overflow:hidden;height:40px"><details><summary>some words</summary><p>more</p></details><p style="margin:0">MARKER</p></div>`},
		{"after an element with a line of its own", `<div style="overflow:hidden;height:40px"><details><p>more</p></details><p style="margin:0">MARKER</p></div>`},
	})
}

func TestHTMLKeepsTextAfterABorder(t *testing.T) {
	checkBoxes(t, true, []boxCase{
		{"below a paragraph", `<div style="overflow:hidden;height:80px"><div style="border-bottom:1px solid #ccc"><p style="margin:0 0 10px">some words</p></div><p style="margin:10px 0 0">MARKER</p></div>`},
		{"in more parts", `<div style="overflow:hidden;height:80px"><div style="border-width:0 0 1px;border-style:solid"><p style="margin:0 0 10px">some words</p></div><p style="margin:10px 0 0">MARKER</p></div>`},
		{"after a button", `<div style="overflow:hidden;height:80px"><p style="margin:0">some words</p><a style="display:inline-block;padding:8px;border:1px solid">more</a><p style="margin:0">MARKER</p></div>`},
		{"after cells without a table", `<div style="overflow:hidden;height:60px"><span style="display:table-cell">some</span><span style="display:table-cell">words</span> MARKER</div>`},
	})
}

func TestEdgeDecl(t *testing.T) {
	for _, c := range []struct{ name, val, above, below string }{
		{"border", "1px solid #ccc", edgeLine, edgeLine},
		{"border-top", "solid 2px red", edgeLine, ""},
		{"border-bottom", "1px solid #ccc", "", edgeLine},
		{"border", "0", "none", "none"},
		{"border-top", "none", "none", ""},
		{"border-bottom", "none", "", "none"},
		{"border", "0.5px solid #ccc", "none", edgeMay},
		{"border-top-width", "0", "none", ""},
		{"border-width", "0 0 1px", "none", edgeMay},
		{"border-width", "0", "none", "none"},
		{"border-bottom", "1px solid var(--line)", "", edgeMay},
		{"border-left", "1px solid red", "", ""},
		{"color", "red", "", ""},
	} {
		if above, below := edgeDecl(c.name, c.val); above != c.above || below != c.below {
			t.Errorf("edgeDecl(%q, %q) = %q, %q, want %q, %q", c.name, c.val, above, below, c.above, c.below)
		}
	}
}

func TestPaddingOnTwoSides(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"padding-block:1px", "1px 0 1px 0"},
		{"padding-block:1px 2em", "1px 0 2em 0"},
		{"padding-inline:1px 5%", "0 5% 0 1px"},
		{"padding-inline:var(--a)", "0 var() 0 var()"},
		{"padding-block:1px 2px 3px", "0 0 0 0"},
		{"padding-block:auto", "0 0 0 0"},
		{"padding-inline:-1px", "0 0 0 0"},
	} {
		var p props
		p.apply(parseDecls("padding:0;"+c.src, nil), 1, false)
		got := p[pPadTop].v + " " + p[pPadRight].v + " " + p[pPadBottom].v + " " + p[pPadLeft].v
		if got != c.want {
			t.Errorf("%s gives the padding %s, want %s", c.src, got, c.want)
		}
	}
}

func TestHTMLKeepsTextBesideSpacesAndSizesFromAVariable(t *testing.T) {
	const box = `<div style="overflow:hidden;width:600px">`
	checkBoxes(t, true, []boxCase{
		{"space above it", box + `<div style="padding-block:60px">some words</div><div style="margin-top:-50px">MARKER</div></div>`},
		{"space at the sides", box + `<div style="padding-inline:40px 20px">MARKER</div></div>`},
		{"below letters of a size that is not known", box + `<h1 style="font-size:var(--a)">some words</h1><p>MARKER</p></div>`},
		{"a size of its own in such letters", box + `<div style="font-size:var(--a)"><p style="font-size:16px">MARKER</p></div></div>`},
	})
}
