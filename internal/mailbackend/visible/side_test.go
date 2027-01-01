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

// A cell with no width of its own is as wide as what is in it, so text at its end is not at the
// end of the table.
func TestHTMLReadsTextAtTheEndOfACellInABoxThatCuts(t *testing.T) {
	const (
		start = `<div style="overflow:hidden"><table><tr><td>Total</td><td>`
		end   = `</td></tr></table></div>`
	)
	checkBoxes(t, true, []boxCase{
		{"on the right", start + `<div style="text-align:right">MARKER</div>` + end},
		{"in the middle", start + `<div align="center">MARKER</div>` + end},
		{"a box in a line", start + `<div style="text-align:right"><b>One</b> <span style="display:inline-block">MARKER</span></div>` + end},
		{"in a box with padding", start + `<div style="padding:0 20px;text-align:right">MARKER</div>` + end},
		{"after a long line", `<div style="width:400px"><div style="overflow:hidden"><table cellpadding="0" cellspacing="0"><tr><td>The oak table is made by hand in Sweden and is ready to ship to your door this week.</td><td>MARKER` + end + `</div>`},
		{"after a long line, in a box with a width", `<div style="overflow:hidden;width:400px"><table cellpadding="0" cellspacing="0"><tr><td>The oak table is made by hand in Sweden and is ready to ship to your door this week.</td><td>MARKER` + end},
		{"after a picture", `<div style="width:600px"><div style="overflow:hidden"><table width="600" cellpadding="0" cellspacing="0"><tr><td width="200"><img src="x" width="180" height="60">Kitchen lamp</td><td width="200"><img src="x" width="180" height="60">Wooden chair</td><td width="200"><img src="x" width="180" height="60">MARKER table` + end + `</div>`},
		{"in a table beside a label", `<div style="overflow:hidden"><table><tr><td>Sale lamp</td><td align="right"><table><tr><td>Total</td><td>MARKER</td></tr></table>` + end},
		{"in a table after a part of the width", `<div style="overflow:hidden"><table><tr><td style="width:30%">Sale lamp</td><td><table><tr><td>Total</td><td>MARKER</td></tr></table>` + end},
	})
	const (
		cut    = `<div style="overflow:hidden;width:300px"><table`
		narrow = `<div style="overflow:hidden;width:200px"><table cellpadding="0" cellspacing="0"`
	)
	checkBoxes(t, false, []boxCase{
		{"after a wide box", cut + `><tr><td width="50%"><div style="width:320px">One</div></td><td><div style="text-align:right">MARKER</div>` + end},
		{"after a wide picture", cut + `><tr><td width="20"><img src="x" width="320" height="20"></td><td><p align="right">MARKER</p>` + end},
		{"in a box pulled out of the table", `<div style="overflow:hidden;width:600px"><table width="100%"><tr><td>Shoes</td><td align="right"><div style="margin-right:-100px">MARKER</div>` + end},
		{"after columns wider than the table", cut + ` style="table-layout:fixed;width:100%"><tr><td width="250">One</td><td width="250"><div style="text-align:right">MARKER</div>` + end},
		{"in a table pulled out of the box", narrow + ` style="margin-right:-60px"><tr><td width="100%">One</td><td>MARKER` + end},
		{"after padding that is a part of the width", narrow + `><tr><td width="130">One</td><td style="padding-left:50%">MARKER` + end},
		{"after pictures that touch", narrow + `><tr><td><img src="x" width="100" height="20"><img src="x" width="100" height="20"></td><td>MARKER` + end},
		{"in a box wider than its cell", narrow + `><tr><td width="100%">One</td><td><div style="width:300%;text-align:right">MARKER</div>` + end},
	})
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
	large(t)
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
	const table = `<table style="display:inline-table"><tr><td>MARKER</td></tr></table>`
	checkBoxes(t, false, []boxCase{
		{"buttons in one line", line(";white-space:nowrap")},
		{"a table in one line", `<div style="overflow:hidden;width:200px;white-space:nowrap"><span style="display:inline-block;width:190px">Shoes</span> <span style="display:inline-table">MARKER</span></div>`},
		{"a table in one line of a part", `<div style="overflow:hidden;width:200px"><nobr><img src="x" width="260" height="9"> ` + table + `</nobr></div>`},
		{"a table in a row", `<div style="display:flex;overflow:hidden;width:200px">One <div style="flex:none;width:260px"></div>` + strings.Replace(table, ` style="display:inline-table"`, "", 1) + `</div>`},
	})
}

// Text beside a column goes to the next line when both do not fit, also when it is in a table and
// when the columns are in turn from right to left.
func TestHTMLReadsTheTextBesideAColumnWithAPicture(t *testing.T) {
	const (
		pic  = `<div style="display:inline-block;width:100%;min-width:160px;max-width:220px"><img src="x" width="200" height="20"></div>`
		text = `<div style="display:inline-block;max-width:440px"><table width="100%"><tr><td style="padding:10px">MARKER The oak table is made by hand in Sweden and is ready to ship to your door this week.</td></tr></table></div>`
	)
	for _, dir := range []string{"ltr", "rtl"} {
		cell := `<table width="100%"><tr><td dir="` + dir + `">`
		checkBoxes(t, true, []boxCase{
			{dir + ", one below the other", `<div dir="` + dir + `" style="overflow:hidden"><div style="display:inline-block;width:100%">Shoes</div>` + text + `</div>`},
			{dir + ", in a cell", `<div style="overflow:hidden">` + cell + pic + " " + text + `</td></tr></table></div>`},
		})
	}
	checkBoxes(t, false, []boxCase{
		{"in a low box", `<div style="overflow:hidden;width:300px;height:24px">` + pic + text + `</div>`},
		{"in a low box, from right to left", `<div dir="rtl" style="overflow:hidden;width:300px;height:24px">` + pic + text + `</div>`},
		{"in one line", `<div style="overflow:hidden;width:300px;white-space:nowrap"><div style="display:inline-block;width:290px">Shoes</div>` + text + `</div>`},
		{"after a wide picture, from right to left", `<div style="overflow:hidden;width:200px"><div style="float:left;direction:rtl"><img src="x" width="280" height="1"> <span style="display:inline-block">MARKER</span></div></div>`},
	})
}

// Text from right to left may reach a few pixels past the side.
func TestHTMLReadsABoxPulledALittleFromRightToLeft(t *testing.T) {
	for px, kept := range map[string]bool{"8px": true, "200px": false} {
		text, removed := HTML(`<div dir="rtl" style="overflow:hidden"><div style="width:300px;margin:0 -` + px + `">MARKER</div></div>`)
		if has := strings.Contains(text, "MARKER"); has != kept || removed == kept {
			t.Errorf("%s: HTML = %q, %v; want MARKER shown: %v", px, text, removed, kept)
		}
	}
}

// A box as wide as the cell around it ends where the cell does.
func TestHTMLReadsATableInABoxAsWideAsItsCell(t *testing.T) {
	const (
		start = `<div style="overflow:hidden`
		inner = `"><table><tr><td>Total</td><td>299 kr</td></tr></table></div></td></tr></table></div>`
	)
	for name, c := range map[string]struct {
		src  string
		kept bool
	}{
		"a box with no width": {`"><table><tr><td>Kettle</td><td align="right"><div style="width:100%`, true},
		"a box with a width":  {`;width:600px"><table><tr><td>Kettle</td><td align="right"><div style="width:100%`, true},
		"a wider box":         {`;width:200px"><table width="100%"><tr><td>Kettle</td><td align="right"><div style="width:300%`, false},
	} {
		t.Run(name, func(t *testing.T) {
			text, removed := HTML(start + c.src + inner)
			if has := strings.Contains(text, "Total\t299 kr"); has != c.kept || removed == c.kept {
				t.Errorf("HTML = %q, %v; want the price shown: %v", text, removed, c.kept)
			}
		})
	}
}

// A line can end between two pictures that touch, but not in a cell with no width on an old page.
func TestHTMLReadsTheTextBesideARowOfPictures(t *testing.T) {
	const page = `<div style="overflow:hidden;width:320px"><table cellpadding="0" cellspacing="0"><tr><td><img src="x" width="160" height="20"><img src="x" width="160" height="20"></td><td>MARKER</td></tr></table></div>`
	for name, c := range map[string]struct {
		doctype string
		old     bool
	}{
		"no doctype":     {"", true},
		"now":            {`<!DOCTYPE html>`, false},
		"XHTML":          {`<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Transitional//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-transitional.dtd">`, false},
		"HTML 4.01":      {`<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01 Transitional//EN" "http://www.w3.org/TR/html4/loose.dtd">`, false},
		"HTML 4.01 only": {`<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01 Transitional//EN">`, true},
		"HTML 3.2":       {`<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 3.2 Final//EN">`, true},
		"XHTML only":     {`<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN">`, false},
		"XHTML by IBM":   {`<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Transitional//EN" "http://www.ibm.com/data/dtd/v11/ibmxhtml1-transitional.dtd">`, true},
		"legacy":         {`<!-- Order --> <!DOCTYPE html SYSTEM 'about:legacy-compat'>`, false},
		"more after it":  {`<!DOCTYPE html SYSTEM "about:legacy-compat" html5>`, false},
		"a short word":   {`<!DOCTYPE html 5>`, true},
		"a word":         {`<!DOCTYPE html transitional>`, true},
		"no public name": {`<!DOCTYPE html PUBLIC>`, true},
		"no address":     {`<!DOCTYPE html SYSTEM>`, true},
		"no quotes":      {`<!DOCTYPE html PUBLIC XHTML>`, true},
		"one quote":      {`<!DOCTYPE html SYSTEM "about:legacy-compat>`, true},
		"a sign in it":   {`<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" &quot;xhtml&quot;>`, true},
		"the second one": {`<!DOCTYPE html 5><!DOCTYPE html>`, true},
	} {
		t.Run(name, func(t *testing.T) {
			text, removed := HTML(c.doctype + page)
			if has := strings.Contains(text, "MARKER"); has == c.old || removed != c.old {
				t.Errorf("HTML = %q, %v; want MARKER shown: %v", text, removed, !c.old)
			}
		})
	}
}

// The first line of text beside a picture in a cell can start under the picture.
func TestHTMLReadsTheTextAfterAPictureInALaterCell(t *testing.T) {
	const page = `<div style="overflow:hidden;width:500px"><table><tr><td>The oak table is made by hand in our own workshop and comes with six chairs and a bench</td><td><img src="x" width="120" height="24">Garden table</td></tr></table></div>`
	for _, doctype := range []string{"", `<!DOCTYPE html>`} {
		text, removed := HTML(doctype + page)
		if !strings.Contains(text, "Garden table") || removed {
			t.Errorf("HTML = %q, %v; want all of it, with the doctype %q", text, removed, doctype)
		}
	}
}

// A margin below 0 makes a table in a later cell wider than the cell, or moves it to the right.
func TestHTMLCutsTheTextInACellThatAMarginPulls(t *testing.T) {
	const page = `<!DOCTYPE html><div style="overflow:hidden;width:200px;font:16px/20px Arial"><table><tr><td width="%s</td></tr></table></div>`
	const words = `The kettle and the six cups you ordered are on their way to you now`
	for name, c := range map[string]struct {
		cell string
		kept bool
	}{
		"a wide table":          {`120">Order</td><td align="center"><table width="100%" style="margin-right:-100px"><tr><td>` + words + `</td></tr></table>`, false},
		"a wide block":          {`120">Order</td><td align="center"><div style="width:100%;margin-right:-100px">` + words + `</div>`, false},
		"a table with no width": {`180">Order</td><td><table style="margin-right:-300px"><tr><td>` + words + `</td></tr></table>`, false},
		"no margin":             {`120">Order</td><td align="center"><table width="100%"><tr><td>` + words + `</td></tr></table>`, true},
	} {
		t.Run(name, func(t *testing.T) {
			text, removed := HTML(strings.Replace(page, "%s", c.cell, 1))
			if removed == c.kept || (c.kept && !strings.Contains(text, words)) {
				t.Errorf("HTML = %q, %v; want all of it shown: %v", text, removed, c.kept)
			}
		})
	}
}

// From right to left, small margins below 0 of boxes in each other add up.
func TestHTMLAddsUpTheMarginsThatPullBoxesToTheRight(t *testing.T) {
	const words = `The kettle and the six cups you ordered are on their way`
	for name, c := range map[string]struct {
		open, end string
		times     int
		kept      bool
	}{
		"wide blocks":         {`<div style="width:100%;margin-right:-8px">`, `</div>`, 25, false},
		"blocks with a width": {`<div style="width:200px;margin-right:-8px">`, `</div>`, 25, false},
		"tables":              {`<table width="100%" cellpadding="0" cellspacing="0" style="margin-right:-8px"><tr><td>`, `</td></tr></table>`, 25, false},
		"narrow tables":       {`<div style="display:table;margin-right:-8px">`, `</div>`, 25, false},
		"one block":           {`<div style="width:100%;margin-right:-8px">`, `</div>`, 1, true},
		"columns":             {`<div style="width:100%;margin:0 -8px"><div style="padding:0 8px">`, `</div></div>`, 6, true},
	} {
		t.Run(name, func(t *testing.T) {
			text, removed := HTML(`<!DOCTYPE html><div style="overflow:hidden;width:200px;direction:rtl;font:16px/20px Arial">` +
				strings.Repeat(c.open, c.times) + words + strings.Repeat(c.end, c.times) + `</div>`)
			if removed == c.kept || (c.kept && !strings.Contains(text, words)) {
				t.Errorf("HTML = %q, %v; want all of it shown: %v", text, removed, c.kept)
			}
		})
	}
}

// The text in a cell breaks at the end of the cell, not at the end of the table.
func TestHTMLBreaksTheTextInACellAtTheEndOfTheCell(t *testing.T) {
	const wide = `<table style="width:100%"><tr>`
	words := strings.Repeat("words ", 60) + `</td></tr></table></div>`
	for name, c := range map[string]struct {
		src  string
		kept bool
	}{
		"a table as wide as the box": {`<div style="overflow:hidden;width:600px">` + wide + `<td>Thanks</td><td>` + words, true},
		"a table with no width":      {`<div style="overflow:hidden;width:600px"><table><tr><td>Thanks</td><td>` + words, true},
		"half a table":               {`<div style="overflow:hidden">` + wide + `<td width="50%">Thanks</td><td>` + words, true},
		"a column in pixels":         {`<div style="overflow:hidden">` + wide + `<td width="300">Thanks</td><td>` + words, true},
		"a table wider than the box": {`<div style="overflow:hidden;width:500px">` + wide +
			`<td><img src="x" width="150" height="20"></td><td><div style="width:420px">One</div>` + words, false},
		"a cell with one line": {`<div style="overflow:hidden;width:500px">` + wide + `<td>Thanks</td><td nowrap>` + words, false},
	} {
		t.Run(name, func(t *testing.T) {
			text, removed := HTML(c.src)
			if kept := strings.Count(text, "words") == 60; kept != c.kept || !c.kept && !removed {
				t.Errorf("HTML = %q, %v; want all the words: %v", text, removed, c.kept)
			}
		})
	}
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

// A table at the right that is wider than its room starts further to the left.
func TestHTMLReadsWideTablesAtTheRight(t *testing.T) {
	checkPlaces(t, []placeRow{
		{"a table with a wide box", cutting("width:400px", `<table cellpadding="10" cellspacing="0" align="right"><tr><td width="100"><div style="width:500px">one</div></td></tr></table>`), false},
		{"a table with a box with room", cutting("width:400px", `<table cellpadding="10" cellspacing="0" align="right"><tr><td width="100"><div style="width:200px">one</div></td></tr></table>`), true},
		{"a table with a set width and a wide box", cutting("width:400px", `<table width="150" style="float:right"><tr><td><div style="width:700px">one</div></td></tr></table>`), false},
		{"a cell on one line", cutting("width:150px", `<table align="right"><tr><td nowrap>one two three four five six seven eight nine ten</td></tr></table>`), false},
		{"a cell on one line, with room", cutting("width:400px", `<table align="right"><tr><td nowrap>one two three four five six</td></tr></table>`), true},
		{"text beside a float in a cell", cutting("width:480px", `<table cellspacing="0" cellpadding="0" style="table-layout:fixed;width:160px"><tr><td>x</td><td nowrap><div style="float:left;width:390px">x</div>two three one</td></tr></table>`), false},
		{"text beside a float in a cell, with room", cutting("width:480px", `<table cellspacing="0" cellpadding="0" style="table-layout:fixed;width:160px"><tr><td>x</td><td nowrap><div style="float:left;width:200px">x</div>one</td></tr></table>`), true},
		{"a box with a width by a capital letter", cutting("width:240px", `<div style="float:right;width:50cap">one</div>`), false},
		{"a word below a wide picture", cutting("width:300px", `<table align="right"><tr><td width="60"><img src="a.png" width="400" height="10">one</td></tr></table>`), false},
		{"a word before a wide picture in a cell on one line", cutting("width:300px", `<table align="right"><tr><td nowrap>one <img src="a.png" width="400" height="10"></td></tr></table>`), false},
		{"a cell at the right", cutting("width:180px", `<table><tr><td nowrap style="float:right"><img src="a.png" width="200" height="10">one</td></tr></table>`), false},
	})
}

// A small table in a line is only as wide as what is in it, so the price at its right side is
// inside the edge.
func TestHTMLReadsThePriceInASmallTableInALine(t *testing.T) {
	const (
		picture = `<img src="a.png" width="150" height="40">`
		price   = `<td align="right">MARKER</td></tr></table>`
		table   = `<table cellspacing="0" cellpadding="0"><tr><td>Lamp</td>` + price
		full    = `<table width="100%"><tr><td>Blue cup</td><td align="right">299 kr</td></tr></table>`
	)
	for _, display := range []string{"inline-block", "inline-flex", "inline-grid", "inline-table"} {
		box := func(in string) string { return `<div style="display:` + display + `">` + in + `</div> ` }
		checkBoxes(t, true, []boxCase{
			{display + " beside a picture", card(letters+"width:400px", picture+box(table))},
			{display + " beside a picture in a low box", card(letters+"width:400px;height:56px", picture+box(table))},
			{display + " after words", card(letters+"width:400px", "In your order today "+box(table))},
		})
		checkBoxes(t, false, []boxCase{
			{display + " with a wide table", card(letters+"width:400px;white-space:nowrap", picture+box(`<table width="330"><tr><td>Lamp</td>`+price))},
			{display + " below the picture in a low box", card(letters+"width:400px;height:48px", picture+box(`<table width="300"><tr><td>Lamp</td>`+price))},
		})
		if display == "inline-grid" {
			continue
		}
		for _, width := range []string{"400px", "600px"} {
			checkAll(t, display+" in a row of tables in "+width, card("font:16px/24px Arial;width:"+width, strings.Repeat(box(full), 6)),
				strings.TrimSpace(strings.Repeat("Blue cup\t299 kr\n", 6)))
		}
	}
	checkBoxes(t, true, []boxCase{
		{"a table that starts the next line", card(letters+"width:300px", `Your order <div style="display:inline-block"><table><tr><td>Blue cup and a spoon</td>`+price+`</div>`)},
		{"words that start the next line", card("font:16px/24px Arial;width:360px", `<img src="a.png" width="200" height="20"> <div style="display:inline-table">Lamp with a shade and a MARKER</div>`)},
		{"words that end where the line does", card("font:16px/24px Arial;width:400px;height:24px", `Your order <div style="display:inline-block">Lamp with a shade and a MARKER</div>`)},
		{"words beside a picture at the side, from right to left", card(letters+"width:300px;direction:rtl", `<img src="a.png" width="60" height="40" align="left">Your order <div style="display:inline-block"><div style="text-align:center">Blue cup and a spoon, MARKER</div></div>`)},
		{"words in a part of the box", card(letters+"width:400px;height:52px", `<img src="a.png" width="100" height="40"> <div style="display:inline-block"><div style="width:60%">Lamp and a MARKER</div></div>`)},
	})
}

// A box in a line is as wide as what is in it, and something wide in it counts as well. So the
// price at its right side can be past the edge.
func TestHTMLCountsSomethingWideInABoxInALine(t *testing.T) {
	const (
		picture = `<img src="a.png" width="150" height="40">`
		price   = `<div style="text-align:right">MARKER</div></div>`
		total   = `<div><span style="float:right">MARKER</span></div></div>`
	)
	small := func(in string) string {
		return card(letters+"width:400px;white-space:nowrap", picture+`<div style="display:inline-block;white-space:normal">`+in+price)
	}
	table := func(in string) string {
		return card(letters+"width:400px", picture+`<div style="display:inline-table">`+in+total)
	}
	word := func(in string) string {
		return card(letters+"width:250px", `Your order <div style="display:inline-block">`+in+price)
	}
	room := func(width string) string {
		return card(letters+"width:320px", `<div style="text-align:center;width:`+width+`"><img src="a.png" width="300" height="40"><div style="display:inline-block">`+
			`<div>Lamp with a shade and a cord, in blue or in red or in white</div>`+price+`</div>`)
	}
	checkBoxes(t, true, []boxCase{
		{"a line", small(`<hr>Lamp with a shade`)},
		{"a line after a word", word(`<hr>Lamp with a shade`)},
		{"columns", small(`<div style="display:grid;grid-template-columns:120px"><i>Lamp</i></div>`)},
		{"a width", table(`<div style="width:80px">Lamp</div>`)},
		{"a least width", table(`<div style="min-width:80px">Lamp</div>`)},
		{"padding", table(`<div style="padding-left:60px">Lamp</div>`)},
		{"the padding of a word", table(`<div><b style="padding-left:60px">Lamp</b></div>`)},
		{"large letters", table(`<div style="font-size:25px;line-height:20px">Lamp</div>`)},
		{"a box in it", table(`<div style="display:inline-block;width:80px">Lamp</div>`)},
		{"a box at the side", table(`<div style="float:left;width:60px">Lamp</div>`)},
		{"a table in it", table(`<table><tr><td><div style="width:80px">Lamp</div></td></tr></table>`)},
		{"words on the next line", room("320px")},
	})
	checkBoxes(t, false, []boxCase{
		{"a wide line", small(`<hr width="300">`)},
		{"a wide line after a word", word(`<hr width="300">`)},
		{"wide columns", small(`<div style="display:grid;grid-auto-columns:300px"><i>Lamp</i></div>`)},
		{"columns that follow the window", table(`<div style="display:grid;grid-template-columns:80vw"><i>Lamp</i></div>`)},
		{"columns that are wider than the box", card(letters+"width:400px", `<img src="a.png" width="230" height="40"><div style="display:inline-table">`+
			`<div style="display:grid;grid-template-columns:200%"><div style="text-align:right">MARKER</div><div>Lamp with a shade</div></div></div>`)},
		{"a width that follows the window", table(`<div style="width:80vw">Lamp</div>`)},
		{"a least width that follows the window", table(`<div style="min-width:80vmin">Lamp</div>`)},
		{"padding that follows the window", table(`<div style="padding-left:60vw">Lamp</div>`)},
		{"a word with padding that follows the window", table(`<div><b style="padding-left:60vw">Lamp</b></div>`)},
		{"letters that follow the window", table(`<div style="font-size:25vw;line-height:20px">Lamp</div>`)},
		{"columns that follow the box around them", table(`<div style="display:grid;grid-template-columns:80cqw"><i>Lamp</i></div>`)},
		{"a box that follows the window", table(`<div style="display:inline-block;width:80vw">Lamp</div>`)},
		{"a box at the side that follows the window", table(`<div style="float:left;width:60vw">Lamp</div>`)},
		{"a column with a width set elsewhere", small(`<table style="--wide:400px"><col style="width:var(--wide)"><tr><td>Lamp</td></tr></table>`)},
		{"a column with the width of its group", small(`<table><colgroup style="width:400px"><col></colgroup><tr><td>Lamp</td></tr></table>`)},
		{"a box like a column", small(`<div style="display:table"><i style="display:table-column;width:400px"></i>Lamp</div>`)},
		{"a table that follows the window", table(`<table><tr><td><div style="width:80vw">Lamp</div></td></tr></table>`)},
		{"words on the next line in a wider box", room("360px")},
		{"from right to left, past the start of the line", card(letters+"width:400px;direction:rtl", `<div style="display:inline-block"><div style="display:inline-block;width:280px">Your order</div>`+
			`<div style="display:inline-block;margin-right:-60px"><div style="margin-left:120px">Lamp and a MARKER</div></div></div>`)},
	})
}

// Two boxes in an element that keeps its text on one line are beside each other, and the price in
// the second one is past the edge.
func TestHTMLKeepsBoxesOnOneLine(t *testing.T) {
	const (
		cell  = `<table cellspacing="0" cellpadding="0" width="320"><tr>`
		table = `<img src="a.png" width="150" height="40"><table style="display:inline-table;white-space:normal" width="220"><tr><td>Lamp</td><td align="right">MARKER</td></tr></table>`
	)
	box := func(width, price string) string {
		return `<div style="display:inline-block;` + width + `"><div>Lamp</div><div style="text-align:right">` + price + `</div></div>`
	}
	one := func(in string) string { return `<span style="white-space:nowrap">` + in + `</span>` }
	in := func(s string) string { return card(letters+"width:320px", s) }
	for _, width := range []string{"min-width:90%", "width:90%", "width:280px"} {
		first, last := box(width, "299 kr")+" ", box(width, "499 MARKER")
		checkBoxes(t, true, []boxCase{
			{width + ", on two lines", in(`<span>` + first + last + `</span>`)},
			{width + ", in a cell", in(cell + `<td>` + first + last + `</td></tr></table>`)},
		})
		checkBoxes(t, false, []boxCase{
			{width + ", in an element", in(one(first + last))},
			{width + ", in a cell on one line", in(cell + `<td nowrap>` + first + last + `</td></tr></table>`)},
		})
	}
	// A box is no wider than its greatest width and its padding.
	most := func(width string) string {
		return in(one(box("width:100%;max-width:"+width, "299 kr") + " " + box("width:100%;max-width:"+width, "499 MARKER")))
	}
	checkBoxes(t, true, []boxCase{{"a greatest width", most("140px")}, {"a greatest width in percent", most("45%")}})
	const window = `<div style="display:inline-block;width:100%;max-width:60vw">`
	checkBoxes(t, true, []boxCase{{"a greatest width that follows the window", in(one(window + `MARKER</div>` + window + `299 kr a cup</div>`))}})
	checkBoxes(t, false, []boxCase{{"a large greatest width", most("280px")}, {"a greatest width and padding", most("150px;padding:0 40px")}})
	checkBoxes(t, true, []boxCase{
		{"a table on the next line", in(`<span>` + table + `</span>`)},
		{"a box first in the element", in(`<div style="display:inline-block;width:200px">Your order</div>` + one(`<div style="display:inline-block;width:280px"><div style="text-align:right">MARKER</div></div>`))},
	})
	checkBoxes(t, false, []boxCase{
		{"a table beside a picture", in(one(table))},
		{"a table with long words in a cell on one line", in(cell + `<td nowrap><img src="a.png" width="150" height="40">` +
			`<table cellspacing="0" cellpadding="0" style="display:inline-table"><tr><td><nobr>Lamp with a shade, blue</nobr></td><td align="right">MARKER</td></tr></table></td></tr></table>`)},
	})

	// Only what is in the same box counts, and a line can still end at words that are not kept on one.
	checkBoxes(t, true, []boxCase{
		{"in a box of its own", in(one(`Your <div style="display:inline-block;white-space:normal"><img src="a.png" width="150" height="40"> ` + one(box("width:220px", "MARKER")) + `</div>`))},
		{"after a space", in(one("\n" + box("width:280px", "299 kr") + `</span> <span style="white-space:nowrap">&nbsp;` + box("width:280px", "MARKER")))},
		{"after other words", in(one(`Your <b style="white-space:normal">order is here and now ` + box("width:200px", "MARKER") + `</b>`))},
		{"after another box", in(one(`Your <b style="white-space:normal">own cup ` + box("width:60%", "299 kr") + box("width:120px", "MARKER") + `</b>`))},
		{"after a space in it", in(one(`Your order is here now<b style="white-space:normal"> ` + box("width:280px", "MARKER") + `</b>`))},
		{"after a picture", in(one(`Your <b style="white-space:normal"><img src="a.png" width="200" height="40">` + box("width:180px", "MARKER") + `</b>`))},
	})

	// What takes no room is not before a box: the line can end before both.
	for _, first := range []string{"<!-- cup -->", `<a name="cup"></a>`, `<i style="display:none">Lamp</i>`, `<i style="float:left"></i>`, `<b style="white-space:normal"> </b>`, `<b style="white-space:normal">&nbsp;</b>`} {
		checkBoxes(t, true, []boxCase{{"after " + first, in("Your order number:1234567" + one(first+box("width:280px", "MARKER")))}})
	}
	for _, first := range []string{" ", "&nbsp;", "<b> </b>"} {
		checkBoxes(t, false, []boxCase{{"a word and " + first, in("Your order number:1234567" + one(first+box("width:280px", "MARKER")))}})
	}
	checkBoxes(t, false, []boxCase{{"after a word", in("Your order " + one("today or tomorrow "+box("width:280px", "MARKER")))}})

	// The words before a box go to the next line with it.
	checkBoxes(t, true, []boxCase{
		{"on the next line", in("Your order is here now " + one("today "+box("width:200px", "MARKER")))},
		{"a word and a box on the next line", in("Your order is here now (" + one("today "+box("width:200px", "MARKER")))},
		{"two boxes on the next line", in("Your order is here now " + one("today "+box("width:60px", "Cup")+box("width:200px", "MARKER")))},
	})
	checkBoxes(t, false, []boxCase{
		{"first on the line", in(one("Your order is here now, today or tomorrow " + box("width:200px", "MARKER")))},
		{"a long word and a box", in("Your order number:1234567890123" + one("today or tomorrow "+box("width:200px", "MARKER")))},
		{"two boxes that go to the next line", in("Your order is here now " + one(box("width:280px", "299 kr")+box("width:200px", "MARKER")))},
		{"after an empty box", in("Your order " + one(`<i style="display:inline-block;width:130px;height:9px"></i>`+box("width:280px", "MARKER")))},
		{"a long word after a line break", in(`<img src="a.png" width="150" height="40"><br>number:12345678901234567` + one(" at 2 "+box("width:200px", "MARKER")))},
		{"after a line break", in("Your order is here now " + one("today<br>Lamp with a shade and a cord, in blue "+box("width:200px", "MARKER")))},
		{"in a box after a word", in("Your order is here now " + one("today "+`<div style="display:inline-block;width:200px">Lamp with a shade, in blue `+box("width:200px", "MARKER")+`</div>`))},
	})
	old := func(before, in, width string) string {
		return card(letters+"width:320px", cell+`<td>`+before+one(in+box(width, "MARKER"))+`</td></tr></table>`)
	}
	const picture = `<img src="a.png" width="150" height="40">`
	for _, tt := range []struct {
		before, in, width string
		want              bool
	}{
		{picture, "Lamp ", "width:260px", false},
		{"Your order is here now ", "Lamp ", "width:260px", true},
		// A box of a known width stays beside a picture at the start of the line, and no other box does.
		{picture, " ", "width:280px", false},
		{picture, "<!-- cup -->", "width:280px", false},
		{picture, " ", "width:90%", true},
		{"Your " + picture, " ", "width:280px", true},
		{picture + " ", " ", "width:280px", true},
	} {
		if text, _ := HTML(old(tt.before, tt.in, tt.width)); strings.Contains(text, "MARKER") != tt.want {
			t.Errorf("after %s and %q in an old mail, HTML() = %q, want a price: %v", tt.before, tt.in, text, tt.want)
		}
	}

	// A space at the end of an element on one line keeps the next one on that line.
	checkBoxes(t, true, []boxCase{
		{"a space after a picture", in(picture + one(` <table style="display:inline-table"><tr><td>Lamp with a shade</td><td align="right">MARKER</td></tr></table>`))},
		{"an empty part before a box", in("Your order " + one(picture+`<b style="white-space:normal"><i style="padding-left:9px"></i>`+box("width:200px", "MARKER")+`</b>`))},
		{"a word before an element", in(one("Your order number") + one(box("width:280px", "MARKER")))},
		{"two elements on the next line", in("Your order number " + one("today ") + one("at 2 "+box("width:200px", "MARKER")))},
		{"a space and words that are not kept", in("Your order number " + one(`today <b style="white-space:normal">&nbsp;`+box("width:280px", "MARKER")+`</b>`))},
		{"words of two lines", in(`<i style="display:inline-block;width:250px;height:9px"></i><br>Your order ` + one("at 2 "+box("width:240px", "MARKER")))},
	})
	for _, space := range []string{" ", " <b> </b>"} {
		checkBoxes(t, false, []boxCase{{"two elements on one line", in(one("Your order number"+space) + one(box("width:280px", "MARKER")))}})
	}

	// How wide a part of a box is that is as wide as what is in it, is not known.
	share := func(around string) string {
		return in(strings.Replace(around, "%", one(box("width:500px;max-width:30%", "299 kr")+box("", "Blue cup and spoon, MARKER")), 1))
	}
	checkBoxes(t, true, []boxCase{{"a part of a box", share(`<div style="float:left;width:320px"><p>%</p></div>`)}})
	checkBoxes(t, false, []boxCase{
		{"a part of a box at the side", share(`<div style="float:left">%</div>`)},
		{"a part of a group of fields", share(`<fieldset style="border:0;margin:0;padding:0">%</fieldset>`)},
		{"a part of a cell", share(`<table cellspacing="0" cellpadding="0"><tr><td>%</td></tr></table>`)},
	})

	// What a style adds is before the box as well.
	added := func(name string) string {
		return `<style>.` + name + `::before{content:"Now only today: "}</style>` + in(`<span class="now" style="white-space:nowrap"><div style="display:inline-block;white-space:normal">`+
			`<div>Lamp with a shade and a cord of two meters, in</div><div style="text-align:right">MARKER</div></div></span>`)
	}
	checkBoxes(t, true, []boxCase{{"no words before it", added("old")}})
	checkBoxes(t, false, []boxCase{{"words before it", added("now")}})

	// In a low box the line can end before all of them, and the last one is then lower.
	pair := func(width string) string {
		return card(letters+"height:64px;width:"+width, `<img src="a.png" width="60" height="40">`+one(box("", "299 kr")+" "+box("", "499 MARKER")))
	}
	checkBoxes(t, true, []boxCase{{"two boxes beside a picture", pair("200px")}})
	checkCut(t, []boxCase{{"two boxes below a picture", pair("180px")}})
}

// A box in a line stays as wide as the room when the line it is on counts.
func TestHTMLKeepsABoxInALineWide(t *testing.T) {
	low := func(height string) string {
		return card("font:16px/24px Verdana;width:300px;text-align:right;"+height, `<img src="a.png" width="200" height="60"> <span style="white-space:nowrap"><div style="display:inline-block">`+
			`<div style="display:flex;justify-content:space-between"><span>Lamp</span><span>MARKER</span></div></div></span>`)
	}
	part := func(margin string) string {
		return card("font:14px/24px Arial;width:480px;height:24px", `Your order<div style="display:inline-block;text-align:right"><div style="margin-left:`+margin+`">Tea MARKER</div></div>`)
	}
	checkBoxes(t, true, []boxCase{{"below a picture", low("")}, {"after a word", part("50px")}})
	checkBoxes(t, false, []boxCase{{"below a picture in a low box", low("height:48px")}, {"half of the box", part("50%")}})
}
