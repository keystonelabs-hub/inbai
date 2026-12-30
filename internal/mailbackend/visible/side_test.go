// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

const (
	cutsLine = "overflow:hidden;white-space:nowrap"
	fixed    = `<table cellspacing="0" cellpadding="0" style="table-layout:fixed;width:600px">`
)

// sized are boxes that cut off their text and get their width from the boxes around them. IN is
// what is in the box, which is between 200 and 500 pixels wide.
var sized = map[string]string{
	"a plain box":                `<div style="width:400px"><div style="` + cutsLine + `">IN</div></div>`,
	"a box with margins":         `<div style="width:600px"><div style="margin:0 100px;` + cutsLine + `">IN</div></div>`,
	"a box from right to left":   `<div dir="rtl" style="width:400px"><div style="` + cutsLine + `">IN</div></div>`,
	"a set of fields":            `<div style="width:400px"><fieldset style="min-width:0;` + cutsLine + `">IN</fieldset></div>`,
	"a table cell":               fixed + `<tr><td></td><td style="` + cutsLine + `">IN</td><td></td></tr></table>`,
	"a cell over two columns":    fixed + `<tr><td></td><td></td><td></td></tr><tr><td colspan="2" style="` + cutsLine + `">IN</td><td></td></tr></table>`,
	"a cell beside a tall one":   fixed + `<tr><td width="200" rowspan="2"></td><td width="400"></td></tr><tr><td style="` + cutsLine + `">IN</td></tr></table>`,
	"a box in a cell":            fixed + `<tr><td><div style="` + cutsLine + `">IN</div></td><td></td></tr></table>`,
	"a box drawn as a cell":      `<div style="display:table;table-layout:fixed;width:400px"><div style="display:table-cell;` + cutsLine + `">IN</div></div>`,
	"a box in a float":           `<div style="float:left;width:400px"><div style="` + cutsLine + `">IN</div></div>`,
	"a float":                    `<div style="width:400px"><div style="float:left;max-width:100%;` + cutsLine + `">IN</div></div>`,
	"a box in a line":            `<div style="width:400px"><div style="display:inline-block;max-width:100%;` + cutsLine + `">IN</div></div>`,
	"a box placed at both sides": `<div style="position:relative;width:400px;height:60px"><div style="position:absolute;left:0;right:0;` + cutsLine + `">IN</div></div>`,
	"a part of a row":            `<div style="display:flex;width:400px"><div style="` + cutsLine + `">IN</div></div>`,
	"one of two equal parts":     `<div style="display:flex;width:600px"><div style="flex:1;` + cutsLine + `">IN</div><div style="flex:1"></div></div>`,
	"a part of a column":         `<div style="display:flex;flex-direction:column;width:400px"><div style="` + cutsLine + `">IN</div></div>`,
	"a part at the start of one": `<div style="display:flex;flex-direction:column;align-items:flex-start;width:400px"><div style="max-width:100%;` + cutsLine + `">IN</div></div>`,
	"a grid column":              `<div style="display:grid;grid-template-columns:400px 200px;width:600px"><div style="` + cutsLine + `">IN</div></div>`,
	"a grid column that clips":   `<div style="display:grid;grid-template-columns:400px 200px;width:600px"><div style="overflow:clip;white-space:nowrap">IN</div></div>`,
	"two grid columns":           `<div style="display:grid;grid-template-columns:200px 200px 200px;width:600px"><div style="grid-column:1/3;` + cutsLine + `">IN</div></div>`,
}

// A box that has no width of its own cuts off its text all the same.
func TestHTMLWorksOutTheWidthOfABoxThatCuts(t *testing.T) {
	gap := func(width string) string {
		return `<span style="display:inline-block;width:` + width + `">&nbsp;</span> MARKER`
	}
	var shown, hidden []boxCase
	for name, page := range sized {
		shown = append(shown, boxCase{name, strings.Replace(page, "IN", gap("90px"), 1)})
		hidden = append(hidden, boxCase{name, strings.Replace(page, "IN", gap("700px"), 1)})
	}
	t.Run("shown", func(t *testing.T) { checkBoxes(t, true, shown) })
	t.Run("hidden", func(t *testing.T) { checkBoxes(t, false, hidden) })
}

// A box that gets as wide as what is in it cuts nothing off, however wide that is.
func TestHTMLKeepsTextInABoxAsWideAsItsText(t *testing.T) {
	const wide = `<img width="700" height="9"> some words</div></div>`
	checkKept(t, map[string]string{
		"a float":                         `<div style="width:400px"><div style="float:left;` + cutsLine + `">` + wide,
		"a float with a share of padding": `<div style="width:400px"><div style="float:left;padding:0 5%;` + cutsLine + `">` + wide,
		"a box in a line":                 `<div style="width:400px"><div style="display:inline-block;` + cutsLine + `">` + wide,
		"a part of a row that stays wide": `<div style="display:flex;width:400px"><div style="flex-shrink:0;` + cutsLine + `">` + wide,
	})
}

// Text at the right or in the middle of a line that is wider than the box goes with the line.
func TestHTMLLeavesOutTextAtTheEndOfALineThatIsCutOff(t *testing.T) {
	const line = `<div style="width:300px;overflow:hidden"><div style="width:900px;text-align:right"><div style="width:700px;text-align:left">`
	checkBoxes(t, false, []boxCase{
		{"at the right of a column", line + `<div style="display:flex;flex-direction:column;text-align:right">MARKER</div></div></div></div>`},
		{"at the end of a column", line + `<div style="display:flex;flex-direction:column;align-items:flex-end">MARKER</div></div></div></div>`},
		{"in the middle of a grid", line + `<div style="display:grid;justify-content:center">MARKER<b>x</b></div></div></div></div>`},
		{"at the end of a row", line + `<div style="display:flex;justify-content:flex-end">MARKER</div></div></div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"at the left of it", line + `<div style="display:flex;flex-direction:column">MARKER</div></div></div></div>`},
	})
}

// How wide a box is depends on the boxes beside it and around it. Each is measured only once.
func TestHTMLMeasuresManyBoxesThatCutFast(t *testing.T) {
	const cut = `<div style="overflow:hidden">some words<div style="padding-left:30%">more</div></div>`
	fill := func(unit string) string { return strings.Repeat(unit, fullSize/len(unit)) }
	nested := func(open, end string, depth int) string {
		return fill(strings.Repeat(open, depth) + cut + strings.Repeat(end, depth))
	}
	for name, src := range map[string]string{
		"in one row":            `<div style="display:flex">` + fill(cut) + `</div>`,
		"in one grid":           `<div style="display:grid;grid-template-columns:repeat(30,auto)">` + fill(cut) + `</div>`,
		"in a fixed table":      `<table style="table-layout:fixed;width:600px">` + fill("<tr><td>"+cut+"<td colspan=3>"+cut) + "</table>",
		"in one row of a table": `<table style="table-layout:fixed;width:600px"><tr>` + fill("<td>"+cut) + "</table>",
		"in cells over many":    `<table style="table-layout:fixed;width:600px">` + fill("<tr><td colspan=1000 rowspan=99>"+cut) + "</table>",
		"rows in rows":          nested(`<div style="display:flex"><div style="overflow:hidden">a `, "</div></div>", 45),
		"columns in columns":    nested(`<div style="display:flex;flex-direction:column;align-items:center"><div style="overflow:hidden">a `, "</div></div>", 45),
		"grids in grids":        nested(`<div style="display:grid;grid-template-columns:repeat(20,1fr)"><div style="overflow:clip">a `, "</div></div>", 45),
		"floats in floats":      nested(`<div style="overflow:hidden;float:left">a `, "</div>", 45),
		"tables in tables":      nested("<table><tr><td>"+cut+"<td>", "</table>", 20),
	} {
		t.Run(name, func(t *testing.T) { timed(t, src) })
	}
}

// Some widths in a box as wide as its text are a part of that box, so the text in it can be cut
// off after all.
func TestHTMLLeavesOutTextBesideAPartOfABoxAsWideAsItsText(t *testing.T) {
	const cut = `<div style="float:left;` + cutsLine + `">`
	checkBoxes(t, false, []boxCase{
		{"a margin", cut + `<b style="margin-right:100%">One</b> MARKER</div>`},
		{"half a margin", cut + `<b style="margin-right:50%">One</b> MARKER</div>`},
		{"padding", cut + `<b style="padding-right:100%">One</b> MARKER</div>`},
		{"an empty box", cut + `<i style="display:inline-block;width:100%"></i> MARKER</div>`},
		{"an indent", cut + `<p style="text-indent:100%">MARKER</p></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"a small margin", cut + `<b style="margin-right:3%">One</b> <span>MARKER</span> some more words</div>`},
		{"a margin in pixels", cut + `<b style="margin-right:300px">One</b> MARKER</div>`},
	})
}

// A column with no known width still cuts nothing off by itself.
func TestHTMLReadsBesideAColumnOfNoKnownWidth(t *testing.T) {
	const cut = `<div style="overflow:hidden"><div style="margin-left:900px">MARKER</div></div>`
	checkBoxes(t, false, []boxCase{
		{"a grid in a line", `<div style="display:inline-grid;grid-template-columns:200px">` + cut + `<div style="grid-column:2">One</div></div>`},
		{"a grid that floats", `<div style="float:left;display:grid;grid-template-columns:200px">` + cut + `<div style="grid-column:2">One</div></div>`},
	})
}

// Boxes in a line that have no width of their own go to the next line when the line is full.
func TestHTMLKeepsBoxesThatGoToTheNextLine(t *testing.T) {
	const button = `<a style="display:inline-block;padding:8px 20px">`
	line := func(style string) string {
		return `<div style="width:280px"><div style="overflow:hidden` + style + `">` + button + `Order now</a> ` +
			button + `Read more about</a> ` + button + `Contact MARKER</a></div></div>`
	}
	checkBoxes(t, true, []boxCase{
		{"buttons", line("")},
		{"buttons in the middle", line(";text-align:center")},
	})
	checkBoxes(t, false, []boxCase{{"buttons in one line", line(";white-space:nowrap")}})
}

// A column that is a part of a fixed table has its padding in that part.
func TestHTMLCountsThePaddingInAPartOfAFixedTable(t *testing.T) {
	const cell = `<td width="25%" align="right">`
	row := func(padding string) string {
		return `<div style="overflow:hidden"><table width="100%" cellpadding="` + padding + `" style="table-layout:fixed"><tr>` +
			cell + `Item</td>` + cell + `Size</td>` + cell + `Count</td>` + cell + `MARKER</td></tr></table></div>`
	}
	checkBoxes(t, true, []boxCase{{"some", row("10")}, {"more", row("20")}})
}
