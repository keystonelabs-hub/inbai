// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// atTheRight is each way to put the price of a card at the right side of it, and in the middle. Each
// %s is for the price.
var atTheRight = []struct {
	name, src string
	middle    bool
}{
	{"align", `<div align="right"><div style="display:inline-block">%s</div></div>`, false},
	{"text-align", `<div style="text-align:right"><div style="display:inline-block">%s</div></div>`, false},
	{"margin", `<div style="width:fit-content;margin-left:auto">%s</div>`, false},
	{"row", `<div style="display:flex;justify-content:flex-end"><div>%s</div></div>`, false},
	{"row with a margin", `<div style="display:flex"><div style="margin-left:auto">%s</div></div>`, false},
	{"row of two", `<div style="display:flex;justify-content:flex-end"><div>Coat</div><div>%s</div></div>`, false},
	{"row of two with a margin", `<div style="display:flex"><div>Coat</div><div style="margin-left:auto">%s</div></div>`, false},
	{"column", `<div style="display:flex;flex-direction:column;align-items:flex-end"><div>%s</div></div>`, false},
	{"part of a column", `<div style="display:flex;flex-direction:column"><div style="align-self:flex-end">%s</div></div>`, false},
	{"grid", `<div style="display:grid;justify-items:end"><div>%s</div></div>`, false},
	{"part of a grid", `<div style="display:grid"><div style="justify-self:end">%s</div></div>`, false},
	{"float", `<div style="float:right">%s</div>`, false},
	{"table", `<table align="right" cellpadding="0" cellspacing="0"><tr><td>%s</td></tr></table>`, false},
	{"table with a margin", `<table style="margin-left:auto" cellpadding="0" cellspacing="0"><tr><td>%s</td></tr></table>`, false},
	{"cell", `<table width="100%%" cellpadding="0" cellspacing="0"><tr><td align="right"><div style="display:inline-block">%s</div></td></tr></table>`, false},
	{"rtl", `<div dir="rtl"><div style="display:inline-block" dir="ltr">%s</div></div>`, false},
	{"rtl margin", `<div dir="rtl"><div style="width:fit-content" dir="ltr">%s</div></div>`, false},
	{"rtl row", `<div dir="rtl" style="display:flex"><div dir="ltr">%s</div></div>`, false},
	{"center", `<center><div style="display:inline-block">%s</div></center>`, true},
	{"text-align center", `<div style="text-align:center"><div style="display:inline-block">%s</div></div>`, true},
	{"two margins", `<div style="width:fit-content;margin:0 auto">%s</div>`, true},
	{"row in the middle", `<div style="display:flex;justify-content:center"><div>%s</div></div>`, true},
	{"column in the middle", `<div style="display:flex;flex-direction:column;align-items:center"><div>%s</div></div>`, true},
	{"grid in the middle", `<div style="display:grid;justify-items:center"><div>%s</div></div>`, true},
	{"table in the middle", `<table align="center" cellpadding="0" cellspacing="0"><tr><td>%s</td></tr></table>`, true},
}

// A price at the right side of a card, or in the middle, can have a label that a style draws
// further to the right.
func TestHTMLReadsALabelInABoxAtTheRight(t *testing.T) {
	moves := []struct{ name, near, far, mid string }{ // near is in the card, far and mid are past its side
		{"position", "position:relative;left:-30px", "position:relative;left:90px", "position:relative;left:185px"},
		{"transform", "display:inline-block;transform:translateX(-30px)", "display:inline-block;transform:translateX(90px)", "display:inline-block;transform:translateX(185px)"},
		{"margin", "display:inline-block;margin-left:-20px", "display:inline-block;margin-left:90px;margin-right:-150px", "display:inline-block;margin-left:185px;margin-right:-260px"},
	}
	page := func(src, style string) string {
		return cutCard("", strings.ReplaceAll(strings.Replace(src, "%s", `25 EUR <span style="`+style+`">MARKER</span>`, 1), "%%", "%"))
	}
	for _, m := range moves {
		t.Run(m.name, func(t *testing.T) {
			var in, out []boxCase
			for _, s := range atTheRight {
				far := m.far
				if s.middle {
					far = m.mid
				}
				in = append(in, boxCase{s.name, page(s.src, m.near)})
				out = append(out, boxCase{s.name + " further", page(s.src, far)})
			}
			checkBoxes(t, true, in)
			checkBoxes(t, false, out)
			checkFlag(t, false, in)
		})
	}
}

// A label that counts from a box at the right goes by the side that the box keeps there.
func TestHTMLReadsALabelOnABoxAtTheRight(t *testing.T) {
	badge := func(style, label string) string {
		return `<div style="position:relative;` + style + `">Coat<b style="position:absolute;top:0;` + label + `">MARKER</b></div>`
	}
	right, line := "float:right", `<div style="text-align:center">`
	checkBoxes(t, true, []boxCase{
		{"on a float, as wide as its text", cutCard("", badge(right, "right:0;width:fit-content"))},
		{"on a float, in the other side", cutCard("", badge(right, "right:20px;white-space:nowrap"))},
		{"on a link in the middle", cutCard("", line+`<a href="#" style="position:relative;display:inline-flex">Coat and scarf<b style="position:absolute;top:0;right:-20px">MARKER</b></a></div>`)},
		{"text at the right in a box at the right", cutCard("", `<div style="float:right;width:200px;text-align:right">Coat <b style="position:relative;left:-10px">MARKER</b></div>`)},
		{"after a word, from right to left", cutCard("", `<div style="direction:rtl"><div style="width:fit-content">Coat and scarf <b style="display:inline-block;transform:translateX(70px)">MARKER</b></div></div>`)},
		{"wider than a link at the right", cutCard("", `<div style="text-align:right">`+badge("display:inline-block", "right:-10px")+`</div>`)},
		{"wider than a link in the middle", cutCard("", line+badge("display:inline-block", "right:-20px;font-size:14px;padding:0 6px")+`</div>`)},
		{"on a button at the right", cutCard("", `<div style="text-align:right;padding-right:20px">`+badge("display:inline-block;width:120px", "right:-10px")+`</div>`)},
	})
	checkBoxes(t, false, []boxCase{
		{"past the side of a float", cutCard("", badge(right, "left:60px"))},
		{"past the side of a float, no width", cutCard("", badge(right, "right:0;width:0;white-space:nowrap"))},
		{"past the side of a link in a row", cutCard("", `<div style="display:flex;justify-content:flex-end">`+badge("", "left:60px")+`</div>`)},
		{"before the side of the card", cutCard("", badge(right, "right:330px"))},
	})
	checkFlag(t, true, []boxCase{
		{"on a button that can be past the side", cutCard("", `<div style="display:flex;flex-direction:column;align-items:flex-end"><button style="margin:0;padding:0;position:relative;translate:40px">Coat <b style="position:absolute;bottom:0;right:70px;white-space:nowrap">MARKER</b></button></div>`)},
	})
}

// A table at the right is as wide as its widest row, and its cells are as narrow as what is in them.
func TestHTMLReadsTheCellsOfATableAtTheRight(t *testing.T) {
	table := func(attrs, first, last string) string {
		return cutCard("", `<table `+attrs+` cellpadding="0" cellspacing="0"><tr><td>`+first+`</td><td>25 EUR</td></tr><tr><td>Total</td><td>`+last+`</td></tr></table>`)
	}
	const far, near = `<span style="position:relative;left:70px">MARKER</span>`, `<span style="position:relative;left:-10px">MARKER</span>`
	checkBoxes(t, true, []boxCase{
		{"total", table(`align="right"`, "Coat", "MARKER")},
		{"total moved a little", table(`align="right"`, "Coat", near)},
		{"cells at the right", table(`align="right" width="250"`, "Coat", `<div align="right">MARKER</div>`)},
		{"table with all of the width", table(`width="100%"`, "Coat", `<div style="text-align:right">`+near+`</div>`)},
		{"moved in the first cell", table(`align="right" width="280"`, far, "40 EUR")},
	})
	checkBoxes(t, false, []boxCase{
		{"total further", table(`align="right"`, "Coat", far)},
		{"total further in a margin table", table(`style="margin-left:auto"`, "Coat", far)},
		{"total further in a cell at the right", table(`width="100%"`, "Coat", `<div align="right"><div style="display:inline-block">`+far+`</div></div>`)},
	})
}

// A label on a grid or flex item goes by the width of the item, not by that of the row.
func TestHTMLReadsALabelOnAnItemOfARow(t *testing.T) {
	row := func(style, item, label string) string {
		return cutCard("", `<div style="display:`+style+`"><div style="position:relative;`+item+`">Coat<b style="position:absolute;top:0;`+label+`">MARKER</b></div><div style="flex:1">Scarf</div></div>`)
	}
	checkBoxes(t, true, []boxCase{
		{"on a track", row("grid;grid-template-columns:150px 150px", "", "right:0")},
		{"on a track that is wider than the grid", row("grid;grid-template-columns:500px", "", "right:260px")},
		{"on an item with a width", row("flex", "flex:0 0 150px", "right:20px")},
		{"past the end of an item with a width", row("flex", "flex:0 0 150px", "right:-80px")},
		{"on an item in the middle of a track", row("grid;grid-template-columns:500px", "margin:0 auto", "right:0")},
		{"on a share of the grid", row("grid;grid-template-columns:1fr 1fr", "", "right:0")},
		{"on a share of the row", row("flex", "flex:1", "right:0")},
		{"on an item as wide as its height says", row("grid;grid-template-columns:100px 200px", "aspect-ratio:3;height:80px", "right:150px")},
		{"on an item with long text in the middle of a track", row("grid;grid-template-columns:50px 250px", "margin:auto;white-space:nowrap;font-size:30px", "right:0;font-size:12px")},
		{"beside an item in a row that goes up", cutCard("", `<div style="display:flex;flex-wrap:wrap-reverse"><div style="position:relative;flex:0 0 100px">Coat<b style="position:absolute;top:0;right:190px">blue</b></div><div>MARKER</div></div>`)},
		{"on an item that is alone", cutCard("", `<div style="display:flex"><div style="position:relative;flex:1">Coat<b style="position:absolute;top:0;right:120px">MARKER</b></div></div>`)},
	})
	checkBoxes(t, false, []boxCase{
		{"before a track", row("grid;grid-template-columns:100px 200px", "", "right:190px")},
		{"before a track that is less wide than its text", row("grid;grid-template-columns:50px 250px", "font-size:30px;white-space:nowrap", "right:90px;font-size:12px")},
		{"at the end of a track that is wider than the grid", row("grid;grid-template-columns:500px", "", "right:0")},
		{"before an item with a width", row("flex", "flex:0 0 100px", "right:190px")},
	})
	const far = "right:190px"
	checkFlag(t, true, []boxCase{
		{"share of the grid", row("grid;grid-template-columns:1fr 2fr", "", far)},
		{"share of the row", row("flex", "flex:1", far)},
		{"as wide as its text in a row", row("flex", "", far)},
		{"two words on a box that is as wide as its text", cutCard("", `<div style="display:inline-block;position:relative">Coat<b style="position:absolute;top:0;right:-10px">New price</b></div>`)},
		{"as wide as its text in a grid", row("grid;justify-items:start", "", far)},
		{"badge past the end of a track with room around it", row("grid;grid-template-columns:200px;place-content:start space-around", "left:40px", "right:-60px")},
	})
	checkFlag(t, false, []boxCase{
		{"badge on a share of the grid", row("grid;grid-template-columns:1fr 1fr", "", "right:0")},
		{"badge on a share of the row", row("flex", "flex:1", "right:0")},
		{"badge past the end of an item with a width", cutCard("", `<div style="display:flex"><div style="position:relative;flex:0 0 200px">Coat<b style="position:absolute;top:0;right:-60px">MARKER</b></div></div>`)},
		{"badge on a list of cards", row("grid;grid-template-columns:repeat(auto-fit,minmax(120px,1fr))", "", "right:0")},
	})
}

// A grid with one column that is not as wide as the grid: a box at the end of it stands where the
// column ends.
func TestHTMLReadsABoxAtTheEndOfAColumn(t *testing.T) {
	column := func(style, label string) string {
		return `<div style="max-width:300px;margin:0 auto;overflow:hidden;font-family:Arial"><div style="display:grid;` + style + `"><div style="position:relative;justify-self:end"><img src="coat.png" width="100" height="40"><b style="position:absolute;top:0;white-space:nowrap;` + label + `">MARKER</b></div></div></div>`
	}
	checkBoxes(t, true, []boxCase{
		{"as wide as the grid", column("", "right:160px")},
		{"with a width", column("grid-template-columns:200px", "right:60px")},
		{"moved past the column", column("grid-template-columns:200px", "right:-60px")},
	})
	checkBoxes(t, false, []boxCase{
		{"with a width", column("grid-template-columns:200px", "right:190px")},
	})
	checkFlag(t, true, []boxCase{
		{"as wide as the picture", column("grid-template-columns:max-content", "right:160px")},
		{"as wide as the picture at the left", column("justify-content:start", "right:160px")},
		{"with a smaller width", column("grid-template-columns:140px", "right:160px")},
	})
}
