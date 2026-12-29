// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// checkWords reads each page and checks that all of its words are kept, and that nothing is
// noted as left out.
func checkWords(t *testing.T, cases []struct{ name, src, want string }) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, removed := HTML(c.src)
			if got = strings.Join(strings.Fields(got), " "); got != c.want || removed {
				t.Errorf("HTML = %q, %v; want %q, false", got, removed, c.want)
			}
		})
	}
}

// The thin lines around the parts of an ordinary order mail take no words from it.
func TestHTMLKeepsAllWordsOfCardsWithThinBorders(t *testing.T) {
	const card = `<div style="max-width:600px;margin:0 auto;border:1px solid #ddd;border-radius:8px;overflow:hidden">`
	const row = `<tr><td style="border:1px solid #ddd;padding:8px">Tea, green</td><td style="border:1px solid #ddd;padding:8px">2</td><td style="border:1px solid #ddd;padding:8px">40.00</td></tr>`
	checkWords(t, []struct{ name, src, want string }{
		{"an order card", card + `<div style="padding:16px;border-bottom:1px solid #ddd"><h1 style="margin:0">Your order</h1></div><div style="padding:16px"><p>Thank you. We send it on Monday.</p></div><div style="padding:16px;border-top:1px solid #ddd">Total 40.00</div></div>`,
			"Your order Thank you. We send it on Monday. Total 40.00"},
		{"a card with a height", `<div style="width:300px;height:90px;overflow:hidden;border:1px solid #ddd"><div style="border-bottom:1px solid #ddd">Order 1201</div><div style="border-bottom:1px solid #ddd">Two parcels</div><div>Sent on Monday</div></div>`,
			"Order 1201 Two parcels Sent on Monday"},
		{"a low card that counts its border", `<div style="box-sizing:border-box;width:300px;height:40px;overflow:hidden;border:1px solid #ddd;padding:9px">Order 1201</div>`,
			"Order 1201"},
		{"rows with a line below each", card + strings.Repeat(`<div style="padding:4px;border-bottom:1px solid #eee">One row</div>`, 3) + `</div>`,
			"One row One row One row"},
		{"a table with lines", card + `<table width="100%" style="border-collapse:collapse">` + row + row + `</table><p>Thank you</p></div>`,
			"Tea, green 2 40.00 Tea, green 2 40.00 Thank you"},
		{"a table with lines in a box with a height", `<div style="overflow:hidden;height:100px"><table style="border-collapse:collapse">` + row + row + `</table>Thank you</div>`,
			"Tea, green 2 40.00 Tea, green 2 40.00 Thank you"},
		{"a table with a border attribute", card + `<table border="1" cellpadding="4" width="100%"><tr><td>Tea</td><td>40.00</td></tr><tr><td>Total</td><td>40.00</td></tr></table>Thank you</div>`,
			"Tea 40.00 Total 40.00 Thank you"},
		{"a table with a border attribute in a box with a height", `<div style="overflow:hidden;height:90px"><table border="1"><tr><td>Tea</td></tr><tr><td>Total</td></tr></table>Thank you</div>`,
			"Tea Total Thank you"},
		{"a wide frame around a card", `<div style="max-width:600px;border:20px solid #eee;overflow:hidden"><p>Your order is sent</p></div>`,
			"Your order is sent"},
		{"a mark at the side", card + `<blockquote style="margin:0;padding:8px;border-left:4px solid #ccc">We send it on Monday</blockquote><p>Thank you</p></div>`,
			"We send it on Monday Thank you"},
		{"a card with a line in a newer colour", `<div style="overflow:hidden;max-width:600px;border-radius:8px;border:1px solid light-dark(#ccc,#333)"><h1>Your order</h1><p>Total 40.00</p></div>`,
			"Your order Total 40.00"},
		{"a line in a newer colour with an older one before it", `<div style="overflow:hidden;max-width:600px;border:2px solid #ccc;border:1px solid oklch(0.9 0.01 250)"><p>Total 40.00</p></div>`,
			"Total 40.00"},
		{"lines that are first turned off", `<style>*{border:0 solid oklch(0.9 0.01 250)}.c{border:1px solid lch(90 1 250)}</style><div class="c" style="overflow:hidden;max-width:600px"><p style="border:none;border-top:1px solid lch(90 1 250)">Total 40.00</p></div>`,
			"Total 40.00"},
		{"a line across", card + `<p>Your order</p><hr style="border:0;border-top:1px solid #ddd"><p>Thank you</p></div>`,
			"Your order Thank you"},
		{"a border that is turned off", `<div style="overflow:hidden;height:40px"><div style="border:60px solid #ccc;border-style:none"></div><div style="border-top:60px"></div>Thank you</div>`,
			"Thank you"},
	})
}

func TestHTMLKeepsAllWordsOfButtonsWithBorders(t *testing.T) {
	const box = `<div style="max-width:300px;overflow:hidden">`
	const link = `<a style="display:inline-block;border:1px solid #06c;border-radius:4px;padding:8px 16px`
	checkWords(t, []struct{ name, src, want string }{
		{"a button", box + link + `">See your order</a></div>`, "See your order"},
		{"two beside each other", box + link + `">Yes</a> ` + link + `">No</a></div>`, "Yes No"},
		{"two below each other", box + link + `">See your order</a><br>` + link + `">Ask us</a></div>`, "See your order Ask us"},
		{"text after it", `<div style="height:80px;overflow:hidden">` + link + `">See it</a><p style="margin:4px 0">Thank you</p></div>`, "See it Thank you"},
		{"made of borders", box + `<a style="display:inline-block;background:#06c;color:#fff;border:solid #06c;border-width:10px 18px">See your order</a></div>`, "See your order"},
		{"made of borders in the line", box + `<a style="background:#06c;color:#fff;border-top:10px solid #06c;border-bottom:10px solid #06c;border-left:18px solid #06c;border-right:18px solid #06c">See your order</a></div>`, "See your order"},
		{"in a cell", `<table width="300"><tr><td align="center" style="border:2px solid #06c;padding:10px">See your order</td></tr></table>`, "See your order"},
		{"a word with a line below", box + `<b style="border-bottom:2px solid #06c">Ask</b> us</div>`, "Ask us"},
	})
}

// cardBox is a card of a set size that cuts off what does not fit in it.
const cardBox = `<div style="overflow:hidden;width:300px;height:60px;line-height:20px">`

// frames are boxes with a border that take up all the height of a cardBox.
var frames = []boxCase{
	{"a top border", `<div style="border-top:50px solid #ddd">Tea</div>`},
	{"a bottom border", `<div style="border-bottom:50px solid #ddd">Tea</div>`},
	{"a border on all sides", `<div style="border:25px solid #ddd">Tea</div>`},
	{"no text in it", `<div style="border:solid #ddd 35px"></div>`},
	{"a width of its own", `<div style="border-style:solid;border-width:50px 0 0">Tea</div>`},
	{"one side at a time", `<div style="border-top-style:solid;border-top-width:50px">Tea</div>`},
	{"named after the lines", `<div style="border-block-start:50px solid">Tea</div>`},
	{"named after the lines, both", `<div style="border-block:25px solid">Tea</div>`},
	{"in em", `<div style="border-top:4em solid #ddd">Tea</div>`},
	{"no colour", `<div style="border-top:50px solid transparent">Tea</div>`},
	{"a line across", `<hr style="border:0;border-top:70px solid #ddd">`},
	{"an image", `<img src="tea.png" width="100" height="20" style="display:block;border:25px solid #ddd">`},
	{"a table", `<table cellspacing="0" cellpadding="0" style="border:25px solid #ddd"><tr><td>Tea</td></tr></table>`},
	{"a table with an attribute", `<table border="25" cellspacing="0" cellpadding="0"><tr><td>Tea</td></tr></table>`},
	{"a cell", `<table cellspacing="0" cellpadding="0"><tr><td style="border-top:50px solid #ddd">Tea</td></tr></table>`},
	{"cells that share their borders", `<table style="border-collapse:collapse"><tr><td style="padding:0;border:30px solid #ddd">Tea</td></tr></table>`},
	{"a table that shares its border", `<table style="border-collapse:collapse;border:30px solid #ddd"><tr><td style="padding:0">Tea</td></tr></table>`},
	{"a height with the border beside it", `<div style="height:20px;border:20px solid #ddd">Tea</div>`},
	{"a border as high as the box", `<div style="box-sizing:border-box;height:20px;border:35px solid #ddd"></div>`},
}

func TestHTMLCountsTheHeightOfBorders(t *testing.T) {
	var below, noCut []boxCase
	for _, f := range frames {
		below = append(below, boxCase{f.name, cardBox + f.src + `<div>MARKER</div></div>`})
		noCut = append(noCut, boxCase{f.name, f.src + `<div>MARKER</div>`})
	}
	t.Run("below it in a low card", func(t *testing.T) { checkBoxes(t, false, below) })
	t.Run("below it on the page", func(t *testing.T) { checkBoxes(t, true, noCut) })
}

func TestHTMLCountsTheBordersOfACard(t *testing.T) {
	checkBoxes(t, false, []boxCase{
		{"the lines share the height with the border", `<div style="box-sizing:border-box;overflow:hidden;height:60px;border:20px solid #ddd;line-height:20px">Tea<br>MARKER</div>`},
		{"the first line is moved down", cardBox + `<div style="height:60px;overflow:hidden;border-top:60px solid #ddd">MARKER</div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"the border comes on top of the height", `<div style="overflow:hidden;height:40px;border:20px solid #ddd;line-height:20px">Tea<br>MARKER</div>`},
		{"a border that is not drawn", cardBox + `<div style="border-top:50px none">Tea</div><div>MARKER</div></div>`},
		{"a width without a style", cardBox + `<div style="border-width:50px">Tea</div><div>MARKER</div></div>`},
		{"a border that is taken away again", cardBox + `<div style="border-top:50px solid #ddd;border:0">Tea</div><div>MARKER</div></div>`},
		{"a value that has no effect", cardBox + `<div style="border-top:50px solid nothing">Tea</div><div>MARKER</div></div>`},
		{"two colours", cardBox + `<div style="border-top:50px solid #ddd #eee">Tea</div><div>MARKER</div></div>`},
		{"a name that is of no property", cardBox + `<div style="-webkit-border-top:50px solid #ddd">Tea</div><div>MARKER</div></div>`},
		{"all of the style is taken away again", cardBox + `<div style="border-top:50px solid #ddd;all:initial">Tea</div><div>MARKER</div></div>`},
		{"a row has no border of its own", cardBox + `<table cellspacing="0" cellpadding="0"><tr style="border-top:50px solid #ddd"><td>Tea</td></tr></table><div>MARKER</div></div>`},
	})
}

func TestHTMLCountsTheWidthOfBorders(t *testing.T) {
	const line = `<div style="overflow:hidden;width:200px;white-space:nowrap">`
	checkBoxes(t, false, []boxCase{
		{"to the left of a box", line + `<div style="border-left:220px solid #ddd">MARKER</div></div>`},
		{"named after the text", line + `<div style="border-inline-start:220px solid #ddd">MARKER</div></div>`},
		{"to the left in the line", line + `<span style="border-left:220px solid #ddd">MARKER</span></div>`},
		{"to the right of what is before", line + `<span style="border-right:220px solid #ddd">Tea</span> MARKER</div>`},
		{"both sides of a mark", line + `<b style="border:solid #ddd;border-width:0 110px"></b>MARKER</div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"a thin one", line + `<span style="border-left:4px solid #ddd">MARKER</span></div>`},
		{"to the right of it", line + `<div style="border-right:100px solid #ddd">MARKER</div></div>`},
		{"a column beside another", `<div style="overflow:hidden;width:300px"><div style="float:left;box-sizing:border-box;width:50%;border:1px solid #ddd">Tea</div><div style="float:left;box-sizing:border-box;width:50%;border:1px solid #ddd">MARKER</div></div>`},
	})
}

// A placed box counts its offsets from the inner side of the border of the box it is placed in.
func TestHTMLPlacesABoxInsideTheBorder(t *testing.T) {
	const card = `<div style="overflow:hidden;position:relative;width:300px;height:100px;`
	checkBoxes(t, true, []boxCase{
		{"at the left side", card + `border-left:60px solid #ddd"><div style="position:absolute;left:0">MARKER</div></div>`},
		{"at the top", card + `border-top:60px solid #ddd"><div style="position:absolute;top:0">MARKER</div></div>`},
		{"at the right side", card + `border:60px solid #ddd"><div style="position:absolute;right:0">MARKER</div></div>`},
	})
}

// A box that moves up or to the left by as much as a border that may be drawn or not takes.
func TestHTMLDoesNotCountOnABorder(t *testing.T) {
	const up, left = cardBox + `<div style="margin-top:-60px">`, `<div style="overflow:hidden;width:200px;line-height:20px;height:20px"><div style="margin-left:-220px">`
	checkBoxes(t, false, []boxCase{
		{"a colour of newer browsers", up + `<div style="border-top:60px solid light-dark(#ddd, #333)">MARKER</div></div></div>`},
		{"a thin one after a colour of newer browsers", up + `<div style="border-top:60px solid light-dark(#ddd, #333);border-top:1px solid light-dark(#ddd, #333)">MARKER</div></div></div>`},
		{"a colour of newer browsers with a style of its own", up + `<div style="border-top:60px solid light-dark(#ddd, #333);border-top-style:solid">MARKER</div></div></div>`},
		{"a colour of newer browsers that weighs less", `<style>p{border-top:60px solid light-dark(#ddd, #333) !important}</style>` + up + `<p style="margin:0;border-top:1px solid #ddd">MARKER</p></div></div>`},
		{"a name that some browsers know", up + `<div style="-webkit-border-before:60px solid #ddd">MARKER</div></div></div>`},
		{"a width under a name that some browsers know", up + `<div style="border-top:0 solid;-webkit-border-before-width:60px">MARKER</div></div></div>`},
		{"a style from a variable", up + `<div style="border-top:60px var(--line)">MARKER</div></div></div>`},
		{"many of them", up + strings.Repeat(`<div style="border-top:4px solid var(--line)">`, 15) + `MARKER` + strings.Repeat(`</div>`, 17)},
		{"a table that says which are drawn", up + `<table border="60" frame="below" cellspacing="0" cellpadding="0"><tr><td>MARKER</td></tr></table></div></div>`},
		{"a style that is taken away again", up + `<div style="padding-top:60px;all:unset">MARKER</div></div></div>`},
		{"an element without a box", left + `<span style="display:contents;padding-left:220px"></span>MARKER</div></div>`},
		{"a place to break a word", left + `<wbr style="margin-left:220px">MARKER</div></div>`},
		{"a hidden field", left + `<input type="hidden" style="margin-left:220px">MARKER</div></div>`},
		{"much smaller than it says", left + `<span style="zoom:.01;padding-left:220px"></span>MARKER</div></div>`},
		{"smaller than it says", left + `<span style="zoom:.1;padding-left:220px"></span>MARKER</div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"one that is drawn", up + `<div style="border-top:60px solid #ddd">MARKER</div></div></div>`},
		{"one that is thin", cardBox + `<div style="border-top:1px solid var(--line, #ddd)">MARKER</div></div>`},
		{"an element with a box", left + `<span style="padding-left:220px"></span>MARKER</div></div>`},
	})
}

func TestLineDecls(t *testing.T) {
	names := map[prop]string{
		pLineTop: "top", pLineRight: "right", pLineBottom: "bottom", pLineLeft: "left",
		pDrawTop: "top style", pDrawRight: "right style", pDrawBottom: "bottom style", pDrawLeft: "left style",
		pCollapse: "collapse",
	}
	for _, c := range []struct{ name, val, want string }{
		{"border-top", "2px solid red", "top=2px, top style=solid"},
		{"border-top", "red solid", "top=3px, top style=solid"},
		{"border-top", "THICK dotted", "top=5px, top style=dotted"},
		{"border-top", "2px", "top=2px, top style=none"},
		{"border-top", "2 solid", ""},
		{"border-top", "-2px solid", ""},
		{"border-top", "10% solid", ""},
		{"border-top", "solid dotted", ""},
		{"border-top", "2px solid !important", "top=2px!, top style=solid!"},
		{"border-top", "var(--line)", "top=" + opaqueValue + ", top style=may"},
		{"border-top", "2px solid var(--line)", "top=2px, top style=may"},
		{"border-top", "2px solid light-dark(red, blue)", "top=2px, top style=may"},
		{"border-top", "solid oklch(0.9 0.01 250)", "top=3px, top style=may"},
		{"border-top", "2px solid rgb(0, 0, 0.)", "top=2px, top style=may"},
		{"border-top", "revert-rule", "top=" + opaqueValue + ", top style=may"},
		{"border-top-width", "-webkit-calc(60px)", "top=" + opaqueValue},
		{"border-top", "2px solid rgb(1 2 3 / 50%)", "top=2px, top style=solid"},
		{"border-top", "2px solid hsl(120, 50%, 50%)", "top=2px, top style=solid"},
		{"border-top", "2px solid red blue", ""},
		{"border-top", "2px solid inherit", ""},
		{"border-top", "revert", "top=" + opaqueValue + ", top style=may"},
		{"border-top-width", "-0px", "top=0px"},
		{"border-top-width", "calc(2)", ""},
		{"border-top-width", "calc(1px + 1px)", "top=calc(1px + 1px)"},
		{"border-top-style", "var(--line)", "top style=may"},
		{"-webkit-border-start", "2px solid", "left=2px, left style=may"},
		{"-moz-border-start-width", "2px", "left=2px"},
		{"-webkit-border-top", "2px solid", ""},
		{"border-before", "2px solid", ""},
		{"border-top-style-width", "2px", ""},
		{"border-inline", "1px solid", "left=1px, left style=solid, right=1px, right style=solid"},
		{"border-width", "1px 2px 3px", "top=1px, right=2px, bottom=3px, left=2px"},
		{"border-width", "1px 2px", "top=1px, right=2px, bottom=1px, left=2px"},
		{"border-width", "1px 2px 3px 4px 5px", ""},
		{"border-block-width", "1px 2px", "top=1px, bottom=2px"},
		{"border-left-width", "medium", "left=3px"},
		{"border-left-width", "inherit", "left=inherit"},
		{"border-style", "none solid", "top style=none, right style=solid, bottom style=none, left style=solid"},
		{"border-style", "wide", ""},
		{"border-top-color", "red", ""},
		{"border-radius", "4px", ""},
		{"border-collapse", "Collapse", "collapse=collapse"},
	} {
		var got []string
		for _, d := range lineDecls(nil, c.name, c.val) {
			v := names[d.p] + "=" + d.v
			if d.important {
				v += "!"
			}
			got = append(got, v)
		}
		if got := strings.Join(got, ", "); got != c.want {
			t.Errorf("lineDecls(%q, %q) = %q, want %q", c.name, c.val, got, c.want)
		}
	}
}

func TestShapeDecl(t *testing.T) {
	for val, want := range map[string]string{
		"2/1": "0.5", "1 / 4": "4", "2": "0.5", "auto": "auto", "auto 2/1": "auto 0.5", "2/1 AUTO": "auto 0.5",
		"0/1": "auto", "inherit": "inherit", "unset": "auto", "calc(1/2)": "odd", "2/1 !important": "0.5",
		"none": "", "wide": "", "-2/1": "", "auto auto": "", "": "",
	} {
		got := ""
		for _, d := range shapeDecl(nil, val) {
			got += d.v
		}
		if got != want {
			t.Errorf("shapeDecl(%q) = %q, want %q", val, got, want)
		}
	}
}

func TestHTMLReadsAspectRatio(t *testing.T) {
	const low = `<div style="overflow:hidden;width:300px;height:100px;line-height:20px">`
	checkBoxes(t, false, []boxCase{
		{"an empty box", low + `<div style="aspect-ratio:2/1"></div>MARKER</div>`},
		{"a box with a width", low + `<div style="width:120px;aspect-ratio:1">Tea</div>MARKER</div>`},
		{"with its padding", low + `<div style="width:80px;aspect-ratio:1;padding:10px 0">Tea</div>MARKER</div>`},
		{"as wide as a part of the card", low + `<div style="width:50%;aspect-ratio:4/3"></div>MARKER</div>`},
		{"a shape after auto", low + `<div style="aspect-ratio:auto 2/1"></div>MARKER</div>`},
		{"a shape, and a thin border around the box", low + `<div style="aspect-ratio:2/1;border:1px solid #ddd"></div>MARKER</div>`},
		{"an image", low + `<img src="tea.png" style="display:block;width:240px;aspect-ratio:2/1">MARKER</div>`},
		{"an image without a width", low + `<img src="tea.png" style="display:block;aspect-ratio:2/1">MARKER</div>`},
		{"a box that floats, and text that goes below it", low + `<div style="float:left;width:240px;aspect-ratio:2/1"></div><div style="clear:left">MARKER</div></div>`},
		{"a width that is not known", low + `<div style="display:inline-block;aspect-ratio:1/2">Tea</div><div>MARKER</div></div>`},
		{"lines in a box that cuts", `<div style="overflow:hidden;width:200px;aspect-ratio:10/1;line-height:20px">Tea<br>MARKER</div>`},
		{"as narrow as its greatest height says", `<div style="overflow:hidden;aspect-ratio:2/1;max-height:30px;white-space:nowrap">Tea and coffee MARKER</div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"on the page", `<div style="aspect-ratio:1/4"></div>MARKER`},
		{"a flat box", low + `<div style="aspect-ratio:6/1"></div>MARKER</div>`},
		{"a flat image", low + `<img src="tea.png" style="display:block;width:240px;aspect-ratio:6/1">MARKER</div>`},
		{"a height of its own", low + `<div style="height:20px;aspect-ratio:1"></div>MARKER</div>`},
		{"a card with a greatest width", `<div style="max-width:300px;height:250px;overflow:hidden;line-height:20px"><img src="tea.png" style="width:100%;aspect-ratio:3/2;display:block">MARKER</div>`},
		{"a greatest width around the card", `<div style="max-width:300px"><div style="height:250px;overflow:hidden;line-height:20px"><div style="aspect-ratio:3/2"></div>MARKER</div></div>`},
		{"a greatest height", low + `<div style="aspect-ratio:1;max-height:20px;width:200px"></div>MARKER</div>`},
		{"auto", low + `<div style="aspect-ratio:auto">Tea</div>MARKER</div>`},
		{"in the box", low + `<div style="aspect-ratio:2/1;overflow:hidden">MARKER</div></div>`},
		{"a box that grows with its text", `<div style="aspect-ratio:20/1;width:200px;line-height:20px">Tea<br>MARKER</div>`},
	})
}

func TestHTMLReadsMarginsToTheRight(t *testing.T) {
	const card = `<div style="overflow:hidden;width:300px">`
	const wide = `<div style="overflow:hidden">`
	checkBoxes(t, false, []boxCase{
		{"a box at the right", card + `<div style="float:right;width:120px;margin-right:-140px">MARKER</div>Tea</div>`},
		{"a table at the right", card + `<table align="right" width="120" style="margin-right:-140px"><tr><td>MARKER</td></tr></table>Tea</div>`},
		{"a box that is pushed to the right", card + `<div style="width:120px;margin-left:auto;margin-right:-140px">MARKER</div>Tea</div>`},
		{"a width that is not known", card + `<div style="float:right;margin-right:-140px">MARKER</div>Tea</div>`},
		{"a card as wide as the page", wide + `<div style="float:right;width:120px;margin-right:-140px">MARKER</div>Tea</div>`},
		{"a card as wide as the page, pushed", wide + `<div style="width:120px;margin-left:auto;margin-right:-140px">MARKER</div>Tea</div>`},
		{"a card as wide as the page, a part of it", wide + `<div style="float:right;width:50%;margin-right:-50%">MARKER</div>Tea</div>`},
		{"a card as wide as the page, with room in it", wide + `<div style="margin:0 10px;padding:0 10px"><div style="float:right;width:100px;margin-right:-130px">MARKER</div>Tea</div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"into the padding", `<div style="overflow:hidden;width:300px;padding:0 20px"><div style="float:right;width:120px;margin-right:-20px">MARKER</div>Tea</div>`},
		{"into the padding of a wide card", `<div style="overflow:hidden;padding:0 20px"><div style="float:right;margin-right:-20px">MARKER</div>Tea</div>`},
		{"a row of columns", wide + `<div style="margin:0 -15px"><div style="float:left;box-sizing:border-box;width:50%;padding:0 15px">Tea</div><div style="float:right;box-sizing:border-box;width:50%;padding:0 15px">MARKER</div></div></div>`},
		{"half of a box", wide + `<div style="float:right;width:200px;margin-right:-60px">MARKER</div>Tea</div>`},
		{"nothing cuts", `<div style="float:right;width:120px;margin-right:-140px">MARKER</div>Tea`},
		{"a line that starts further to the left", card + `<span style="margin-left:-4px">MARKER</span></div>`},
	})
	checkBoxes(t, false, []boxCase{
		{"text before the start of a card", card + `<span style="margin-left:-120px">MARKER</span></div>`},
	})
}

// A border or a shape in a row changes the room that is left for the text beside a picture.
func TestHTMLReadsTheRoomBesideAPictureWithABorder(t *testing.T) {
	const low = "width:500px;height:120px;font:14px/20px Arial"
	text := `<div>` + story(39) + `</div>`
	checkStory(t, []boxCase{
		{"around the picture", card(low, flexRow("", `<div style="flex:none"><img src="a.png" width="100" height="70" style="border:10px solid #ddd"></div>`+text))},
		{"around the box of the picture", card(low, flexRow("", `<div style="flex:none;width:100px;border:10px solid #ddd"><img src="a.png" width="100" height="70"></div>`+text))},
		{"space beside the picture", card(low, flexRow("", `<div style="flex:none"><img src="a.png" width="100" height="70" hspace="10"></div>`+text))},
		{"around the row", card("width:500px;height:140px;font:14px/20px Arial", flexRow("border:10px solid #ddd", photoBox+text))},
	})
	const wide = "width:500px;font:14px/20px Arial"
	const right = `<p style="margin:0;text-align:right">MARKER</p>`
	checkBoxes(t, false, []boxCase{
		{"at the end of a line as wide as a picture", card(wide, flexRow("", photoBox+`<div><img src="b.png" width="280" height="20" style="border:100px solid #ddd">`+right+`</div>`))},
		{"in a table", card(wide, oneRow(`width="100%" cellspacing="0" cellpadding="0"`, `<td width="120">`+photo+`</td><td><img src="b.png" width="280" height="20" hspace="100">`+right+`</td>`))},
		{"a box as wide as its shape says", card(wide, flexRow("", photoBox+`<div style="height:60px;aspect-ratio:8/1">`+right+`</div>`))},
		{"in a box of its own", card(wide, flexRow("", photoBox+`<div><div style="height:60px;aspect-ratio:8/1">`+right+`</div></div>`))},
	})
	checkBoxes(t, true, []boxCase{
		{"below such a row", card(wide, flexRow("", photoBox+`<div style="height:60px;aspect-ratio:8/1">Tea</div>`)+`<p>MARKER</p>`)},
		{"a shape without a height", card(wide, flexRow("", photoBox+`<div style="aspect-ratio:8/1">MARKER</div>`))},
		{"a cell with a shape", card(wide, oneRow(`width="100%" cellspacing="0" cellpadding="0"`, `<td width="120">`+photo+`</td><td style="height:60px;aspect-ratio:8/1">MARKER</td>`))},
	})
}

func TestAllReset(t *testing.T) {
	if !globalWords["revert-rule"] {
		t.Error("revert-rule missing from globalWords")
	}
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"display none reset by all unset", `<div style="display:none;all:unset">Summary</div>`, "Summary", false},
		{"opacity zero reset by all unset", `<div style="opacity:0;all:unset">Summary</div>`, "Summary", false},
		{"visibility hidden reset by all initial", `<div style="visibility:hidden;all:initial">Summary</div>`, "Summary", false},
		{"clip-path reset by all unset", `<div style="clip-path:inset(100%);all:unset">Summary</div>`, "Summary", false},
		{"position off-screen reset by all unset", `<div style="position:absolute;left:-9999px;all:unset">Summary</div>`, "Summary", false},
		{"inherited font-size zero after all unset", `<div style="font-size:0"><p style="font-size:16px;all:unset">details</p></div><p>Summary</p>`, "Summary", true},
		{"inherited visibility hidden after all unset", `<div style="visibility:hidden"><p style="visibility:visible;all:unset">details</p></div><p>Summary</p>`, "Summary", true},
		{"inherited colour after all unset", `<div style="color:#fff;background:#fff"><p style="color:#000;all:unset">details</p></div><p>Summary</p>`, "Summary", true},
		{"direction rtl preserved by all unset", `<div style="direction:rtl;padding-inline-start:20px;all:unset">Summary</div>`, "Summary", false},
	} {
		text, removed := HTML(row.src)
		if text = strings.Join(strings.Fields(text), " "); text != row.want || removed != row.removed {
			t.Errorf("%s: got (%q, removed=%v), want (%q, removed=%v)", row.name, text, removed, row.want, row.removed)
		}
	}
}

func TestJoinedInlineTextWrapping(t *testing.T) {
	const box = `<div style="overflow:hidden;width:120px;height:40px;font:14px/20px Arial">`
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"joined span pushed right", box + `<span>alpha</span><span style="padding-left:150px"></span><span>details</span></div>`, "alpha", true},
		{"joined with nbsp", box + `<span>alpha</span>&nbsp;<span style="padding-left:150px"></span><span>details</span></div>`, "alpha", true},
		{"joined with dot", box + `<span>alpha</span><span style="padding-left:150px"></span>.<span>details</span></div>`, "alpha", true},
		{"joined with comma", box + `<span>alpha</span><span style="padding-left:150px"></span>,<span>details</span></div>`, "alpha", true},
		{"joined with slash", box + `<span>alpha</span><span style="padding-left:150px"></span>/<span>details</span></div>`, "alpha", true},
		{"wbr allows wrap", box + `<span>alpha</span><span style="padding-left:150px"></span><wbr><span>details</span></div>`, "alphadetails", false},
		{"hyphen allows wrap", box + `<span>alpha</span><span style="padding-left:150px"></span>-<span>details</span></div>`, "alpha details", true},
		{"zero-width space allows wrap", box + "<span>alpha</span><span style=\"padding-left:150px\"></span>\u200B<span>details</span></div>", "alpha details", false},
		{"soft hyphen allows wrap", box + "<span>alpha</span><span style=\"padding-left:150px\"></span>\u00AD<span>details</span></div>", "alpha details", false},
		{"ascii space allows wrap", box + `<span>alpha</span><span style="padding-left:150px"></span> <span>details</span></div>`, "alpha details", false},
		{"long url in normal flow kept", `<p>https://example.com/orders/12345/confirmation</p>`, "https://example.com/orders/12345/confirmation", false},
		{"url wraps together after space", box + `<span>See</span> <span>a.b/c</span></div>`, "See a.b/c", false},
	} {
		text, removed := HTML(row.src)
		if text = strings.Join(strings.Fields(text), " "); text != row.want || removed != row.removed {
			t.Errorf("%s: got (%q, removed=%v), want (%q, removed=%v)", row.name, text, removed, row.want, row.removed)
		}
	}
}

func TestIgnoredTablePaddingsVerticalModesAndDialog(t *testing.T) {
	const up = cardBox + `<div style="margin-top:-60px">`
	// Ignored paddings/margins on table tracks and collapsed table borders.
	checkBoxes(t, false, []boxCase{
		{"tr padding ignored", up + `<table cellspacing="0" cellpadding="0"><tr style="padding-top:60px"><td>MARKER</td></tr></table></div></div>`},
		{"tbody padding ignored", up + `<table cellspacing="0" cellpadding="0"><tbody style="padding-top:60px"><tr><td>MARKER</td></tr></tbody></table></div></div>`},
		{"thead padding ignored", up + `<table cellspacing="0" cellpadding="0"><thead style="padding-top:60px"><tr><th>MARKER</th></tr></thead></table></div></div>`},
		{"tfoot padding ignored", up + `<table cellspacing="0" cellpadding="0"><tfoot style="padding-top:60px"><tr><td>MARKER</td></tr></tfoot></table></div></div>`},
		{"tr margin ignored", up + `<table cellspacing="0" cellpadding="0"><tr style="margin-top:60px"><td>MARKER</td></tr></table></div></div>`},
		{"collapsed table padding ignored", up + `<table cellspacing="0" cellpadding="0" style="border-collapse:collapse;padding-top:60px"><tr><td>MARKER</td></tr></table></div></div>`},
		{"collapsed table hidden border wins over cell border", up + `<table cellspacing="0" cellpadding="0" style="border-collapse:collapse;border-top-style:hidden"><tr><td style="border-top:60px solid #ddd">MARKER</td></tr></table></div></div>`},
		{"vertical-rl logical padding-block-start not trusted as top", up + `<div style="writing-mode:vertical-rl;padding-block-start:60px">MARKER</div></div></div>`},
		{"vertical-lr logical padding-block-start not trusted as top", up + `<div style="writing-mode:vertical-lr;padding-block-start:60px">MARKER</div></div></div>`},
		{"sideways-rl logical padding-block-start not trusted as top", up + `<div style="writing-mode:sideways-rl;padding-block-start:60px">MARKER</div></div></div>`},
		{"sideways-lr logical padding-block-start not trusted as top", up + `<div style="writing-mode:sideways-lr;padding-block-start:60px">MARKER</div></div></div>`},
		{"rtl inline-start padding goes right not left", `<div style="overflow:hidden;width:200px;height:40px;line-height:20px"><div style="margin-left:-220px;direction:rtl;padding-inline-start:220px">MARKER</div></div>`},
		{"open dialog out of flow", up + `<dialog open style="border-top:60px solid #ddd;height:60px"></dialog>MARKER</div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"child reset to horizontal-tb works normally", up + `<div style="writing-mode:vertical-rl"><div style="writing-mode:horizontal-tb;padding-block-start:60px">MARKER</div></div></div></div>`},
		{"open dialog does not push normal flow content down", cardBox + `<dialog open style="border-top:60px solid #ddd;height:60px"></dialog><p style="margin:0">MARKER</p></div>`},
	})
	// Ordinary RTL newsletter with padding-inline-start stays visible.
	if got, removed := HTML(`<div dir="rtl" style="padding-inline-start:20px">Order summary</div>`); got != "Order summary" || removed {
		t.Errorf("rtl inline-start: got (%q, removed=%v), want (\"Order summary\", false)", got, removed)
	}
}

func TestFieldsetLegendUnitsDoubtAndZoom(t *testing.T) {
	// 1. Fieldset legend placement.
	checkBoxes(t, true, []boxCase{
		{"first legend at fieldset top edge", cardBox + `<fieldset style="border-top:60px solid #ddd;padding-top:0;margin:0"><legend style="height:20px">MARKER</legend></fieldset></div>`},
		{"content after legend uses max(borderTop, legendHeight) + paddingTop", cardBox + `<fieldset style="border-top:2px solid #ddd;padding-top:10px;margin:0"><legend style="height:30px">Title</legend><p style="margin:0">MARKER</p></fieldset></div>`},
	})
	checkBoxes(t, false, []boxCase{
		{"content after thick borderTop still pushed past card", cardBox + `<fieldset style="border-top:60px solid #ddd;padding-top:0;margin:0"><legend style="height:20px">Title</legend><p style="margin:0">MARKER</p></fieldset></div>`},
		{"legend inside margin-top -60px is above card", cardBox + `<div style="margin-top:-60px"><fieldset style="border-top:60px solid #ddd;padding-top:0;margin:0"><legend style="height:20px">MARKER</legend></fieldset></div></div>`},
		{"content after tall legend pushed past card", cardBox + `<fieldset style="border-top:2px solid #ddd;padding-top:0;margin:0"><legend style="height:60px">Title</legend><p style="margin:0">MARKER</p></fieldset></div>`},
	})

	// 2. Non-px border units in pxValue / widerLine.
	for _, c := range []struct {
		v    string
		want float64
		ok   bool
	}{
		{"0", 0, true},
		{"4px", 4, true},
		{"12pt", 16, true},
		{"1pc", 16, true},
		{"1in", 96, true},
		{"2.54cm", 96, true},
		{"25.4mm", 96, true},
		{"101.6q", 96, true},
		{"2em", 0, false},
		{"2rem", 0, false},
		{"-1px", 0, false},
	} {
		got, ok := pxValue(c.v)
		if ok != c.ok || (ok && (got < c.want-0.01 || got > c.want+0.01)) {
			t.Errorf("pxValue(%q) = (%v, %v), want (%v, %v)", c.v, got, ok, c.want, c.ok)
		}
	}
	if got := widerLine("12pt", "10px"); got != "12pt" {
		t.Errorf("widerLine(12pt, 10px) = %q, want 12pt", got)
	}
	if got := widerLine("2em", "10px"); got != opaqueValue {
		t.Errorf("widerLine(2em, 10px) = %q, want %q", got, opaqueValue)
	}

	// 3. Inherited border width doubt.
	const up = cardBox + `<div style="margin-top:-60px">`
	checkBoxes(t, false, []boxCase{
		{"inherited doubtful border width", up + `<div style="border-top:60px solid light-dark(#ddd,#333)"><div style="border-top-style:solid;border-top-width:inherit">MARKER</div></div></div></div>`},
	})

	// 4. Doubtful side borders range between with-border and without-border (keep visible text).
	if got, removed := HTML(`<div style="box-sizing:border-box;overflow:hidden;width:200px;height:60px;line-height:20px;border-left:20px solid light-dark(#ddd,#333)">Order summary</div>`); got != "Order summary" || removed {
		t.Errorf("doubtful side border keeps text: got (%q, removed=%v), want (\"Order summary\", false)", got, removed)
	}
	checkBoxes(t, false, []boxCase{
		{"doubtful left border hides text shifted past left edge", `<div style="overflow:hidden;width:100px;height:60px;line-height:20px;border-left:20px solid light-dark(#ddd,#333)"><div style="margin-left:-80px">MARKER</div></div>`},
		{"outer clip with doubtful left border and negative margin", `<div style="overflow:hidden;width:200px;height:60px;line-height:20px"><div style="margin-left:-60px"><div style="border-left:60px solid light-dark(#ddd,#333)">MARKER</div></div></div>`},
	})

	// 5. Doubtful zero border over an explicit drawn style widens to medium (3px).
	var pr props
	pr.apply(parseDecls("border-top-style:solid;border-top:0 solid light-dark(red)", nil), 1, false)
	if pr[pLineTop].v != "3px" {
		t.Errorf("doubtful zero border over solid style: lineTop=%q, want 3px", pr[pLineTop].v)
	}

	// 6. zoom scales box height, border, padding, and margin.
	checkBoxes(t, false, []boxCase{
		{"zoom .5 height 60px is only 30px", up + `<div style="zoom:.5;height:60px"></div>MARKER</div></div>`},
		{"zoom .5 border-top 60px is only 30px", up + `<div style="zoom:.5;border-top:60px solid #ddd"></div>MARKER</div></div>`},
		{"zoom .5 padding-top 60px is only 30px", up + `<div style="zoom:.5;padding-top:60px"></div>MARKER</div></div>`},
		{"zoom .5 margin-top 60px is only 30px", up + `<div style="zoom:.5;margin-top:60px"></div>MARKER</div></div>`},
		{"ancestor zoom .5 scales inner height", up + `<div style="zoom:.5"><div style="height:60px"></div>MARKER</div></div></div>`},
	})
}
