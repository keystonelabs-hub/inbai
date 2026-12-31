// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"fmt"
	"strings"
	"testing"
)

// priceList is a table with the attributes attrs and rows rows, in a box of 300 px that cuts off
// what does not fit. The row at has MARKER in it, counted from 0.
func priceList(attrs string, rows, at int) string {
	var b strings.Builder
	b.WriteString(`<div style="height:300px;overflow:hidden"><table` + attrs + `>`)
	for i := range rows {
		item := fmt.Sprint("item ", i)
		if i == at {
			item = "MARKER"
		}
		b.WriteString(`<tr><td>` + item + `</td></tr>`)
	}
	return b.String() + `</table></div>`
}

// The room between the rows of a table, and above and below the text in its cells, moves the
// rows further down.
func TestHTMLCountsTheRoomBetweenTheRowsOfATable(t *testing.T) {
	const low, high = 18, 20 // how high a browser makes a line of text here
	var in, out []boxCase
	for _, width := range []string{"", ` width="100%"`, ` width="280"`} {
		for _, spacing := range []int{-1, 0, 1, 4, 10, 40} {
			for _, padding := range []int{-1, 0, 1, 4, 10, 40} {
				attrs, gap, pad := width, 2, 1
				if spacing >= 0 {
					attrs, gap = attrs+fmt.Sprintf(` cellspacing="%d"`, spacing), spacing
				}
				if padding >= 0 {
					attrs, pad = attrs+fmt.Sprintf(` cellpadding="%d"`, padding), padding
				}
				last := (300 - gap - pad - high) / (high + 2*pad + gap)
				after := (300-gap-pad)/(low+2*pad+gap) + 1
				in = append(in, boxCase{attrs, priceList(attrs, last+1, last)})
				out = append(out, boxCase{attrs, priceList(attrs, after+3, after)})
			}
		}
	}
	checkBoxes(t, true, in)
	checkBoxes(t, false, out)
}

// A table that fits keeps all its rows, and what comes after it stays where a browser has it.
func TestHTMLCountsTheRoomInATableOnce(t *testing.T) {
	const (
		box  = `<div style="height:100px;overflow:hidden">`
		div  = `<div style="height:20px">x</div>`
		cell = `<tr><td>` + div + `</td></tr>`
		last = `<tr><td><div style="height:20px">MARKER</div></td></tr>`
		text = `<div style="height:20px">MARKER</div></div>`
	)
	rows := func(n int, more string) string { return strings.Repeat(cell, n) + more }
	checkBoxes(t, true, []boxCase{
		{"four rows", box + `<table>` + rows(3, last) + `</table></div>`},                                                                        // 98
		{"after three rows", box + `<table>` + rows(3, "") + `</table>` + text},                                                                  // 74 to 94
		{"after three rows of a wide table", box + `<table width="100%">` + rows(3, "") + `</table>` + text},                                     // 74 to 94
		{"with sections", box + `<table><thead>` + cell + `</thead><tbody>` + rows(2, "") + `</tbody><tfoot>` + last + `</tfoot></table></div>`}, // 98
		{"empty table", box + `<table cellspacing="40"></table><table cellspacing="40"><tbody></tbody></table><p>one</p><p>MARKER</p></div>`},
		{"rows that are not shown", box + `<table cellspacing="40"><tr style="display:none"><td>a</td></tr><tr style="display:none"><td>b</td></tr></table><p>one</p><p>MARKER</p></div>`},
		{"rows that are not shown between others", box + `<table cellspacing="20">` + cell + `<tr style="display:none"><td>a</td></tr>` + last + `</table></div>`}, // 63 to 83
		{"the picture and three rows beside it", box + `<table><tr><td rowspan="4">x</td><td>` + div + `</td></tr>` + rows(2, last) + `</table></div>`},
		{"borders that are one", box + `<table cellspacing="40" cellpadding="0" style="border-collapse:collapse">` + rows(3, last) + `</table></div>`},
		{"a style that wins over the padding", box + `<table cellspacing="0" cellpadding="40">` + strings.Repeat(`<tr><td style="padding:0">`+div+`</td></tr>`, 3) +
			`<tr><td style="padding:0"><div style="height:20px">MARKER</div></td></tr></table></div>`},
		{"rows that float beside each other", box + `<table cellspacing="30" cellpadding="0"><tr style="float:left"><td>a</td></tr><tr style="float:left"><td>MARKER</td></tr></table></div>`}, // 60 to 80
		{"a table in a table", box + `<table cellspacing="0" cellpadding="0"><tr><td><table cellspacing="4" cellpadding="0">` + rows(3, last) + `</table></td></tr></table></div>`},            // 100
		{"a table in a table with more room", box + `<table cellspacing="10" cellpadding="0"><tr><td><table cellspacing="0" cellpadding="0">` + rows(3, last) + `</table></td></tr></table></div>`},
	})
}

func TestHTMLLeavesOutRowsThatTheRoomInATableMovesOut(t *testing.T) {
	const (
		box   = `<div style="height:100px;overflow:hidden">`
		div   = `<div style="height:20px">x</div>`
		cell  = `<tr><td>` + div + `</td></tr>`
		last  = `<tr><td><div style="height:20px">MARKER</div></td></tr>`
		text  = `<div style="height:20px">MARKER</div></div>`
		large = ` cellspacing="20" cellpadding="0"`
	)
	rows := func(n int, more string) string { return strings.Repeat(cell, n) + more }
	checkBoxes(t, false, []boxCase{
		{"rows", box + `<table` + large + `>` + rows(2, last) + `</table></div>`},                                                                                                                // 100
		{"after the table", box + `<table` + large + `>` + rows(2, "") + `</table>` + text},                                                                                                      // 100
		{"sections", box + `<table` + large + `><thead>` + cell + `</thead><tbody>` + cell + `</tbody><tfoot>` + last + `</tfoot></table></div>`},                                                // 100
		{"a header cell", box + `<table` + large + `>` + rows(2, "") + `<tr><th>MARKER</th></tr></table></div>`},                                                                                 // 100
		{"a cell over two rows", box + `<table` + large + `><tr><td rowspan="2">x</td><td>` + div + `</td></tr>` + cell + last + `</table></div>`},                                               // 100
		{"a cell at the bottom of two rows", box + `<table cellspacing="60" cellpadding="0"><tr><td rowspan="2" valign="bottom">MARKER</td><td>` + div + `</td></tr>` + cell + `</table></div>`}, // 140 to 160
		{"cells under each other", box + `<table` + large + `>` + strings.Repeat(`<tr><td style="display:block">`+div+`</td></tr>`, 2) +
			`<tr><td style="display:block">MARKER</td></tr></table></div>`}, // 100
		{"padded cells under each other", box + `<table cellspacing="0" cellpadding="10"><tr>` + strings.Repeat(`<td style="display:block">`+div+`</td>`, 3) +
			`<td style="display:block">MARKER</td></tr></table></div>`}, // 130
		{"a table as a block", box + `<table` + large + ` style="display:block">` + rows(2, last) + `</table></div>`}, // 100
		{"a table as a block with one row", box + `<table cellspacing="200" style="display:block"><tr><td>MARKER</td></tr></table></div>`},
		{"a table as a block on a line", `<div style="font:14px/20px Arial;overflow:hidden;height:60px">AA <table cellpadding="0" cellspacing="30" style="display:inline-block;vertical-align:middle"><tr><td height="80">MARKER</td></tr></table></div>`},
		{"a style that wins over the padding", box + `<table cellspacing="0" cellpadding="0">` + strings.Repeat(`<tr><td style="padding:10px 0">`+div+`</td></tr>`, 3) + last + `</table></div>`}, // 120
		{"a table in a table", box + `<table cellspacing="0" cellpadding="0"><tr><td><table` + large + `>` + rows(2, last) + `</table></td></tr></table></div>`},                                  // 100
		{"the row after a table in a table", box + `<table` + large + `><tr><td><table cellspacing="10" cellpadding="0">` + cell + `</table></td></tr>` + cell + last + `</table></div>`},         // 140
		{"rows that float", box + `<table cellspacing="30" cellpadding="0">` + `<tr style="float:left;clear:both"><td>` + div + `</td></tr>` +
			`<tr style="float:left;clear:both"><td>MARKER</td></tr></table></div>`}, // 110
		{"after a row with a place of its own", box + `<table cellspacing="30" cellpadding="0"><tr style="position:absolute"><td>x</td></tr>` + cell + last + `</table></div>`}, // 110
		{"both tables", box + `<table cellspacing="30" cellpadding="0"><tr><td><table cellspacing="30" cellpadding="0">` + cell + last + `</table></td></tr></table></div>`},    // 140
	})
}

// A style can show the rows as blocks. A browser then makes a table for the cells of each one, so
// a high row does not move the text of the row above it.
func TestHTMLKeepsTheTextOfARowThatIsABlock(t *testing.T) {
	const box = `<div style="height:80px;overflow:hidden"><table>`
	checkBoxes(t, true, []boxCase{
		{"above a high row", box + `<tr style="display:block"><td>MARKER</td></tr><tr style="display:block"><td>a<br>b<br>c<br>d<br>e<br>f<br>g<br>h<br>i<br>j<br>k</td></tr></table></div>`},
	})
	checkBoxes(t, false, []boxCase{
		{"beside a high cell", box + `<tr style="display:block"><td>MARKER</td><td>a<br>b<br>c<br>d<br>e<br>f<br>g<br>h<br>i<br>j<br>k</td></tr></table></div>`},
	})
}

// The letters on a line stand beside the first row of a table that is on it, however many rows
// the table has.
func TestHTMLPutsATableOnALine(t *testing.T) {
	const (
		box  = `<div style="height:100px;overflow:hidden">`
		div  = `<div style="height:20px">x</div>`
		mark = `<div style="height:20px">MARKER</div>`
		cell = `<tr><td>` + div + `</td></tr>`
		last = `<tr><td>` + mark + `</td></tr>`
		high = `<div style="height:130px">x</div>`
		line = `<table style="display:inline-table">`
		end  = `</table></div>`
	)
	rows := func(n int, more string) string { return strings.Repeat(cell, n) + more }
	checkBoxes(t, true, []boxCase{
		{"one row", box + line + last + end},
		{"four rows", box + line + rows(3, last) + end},
		{"between two words", box + `<span>See ` + line + rows(2, last) + `</table> here</span></div>`},
		{"text before four rows", box + `MARKER ` + line + rows(4, "") + end},
		{"text after four rows", box + line + rows(4, "") + `</table> MARKER</div>`},
		{"text beside a high cell", box + `MARKER ` + line + `<tr valign="baseline"><td>one</td><td valign="top">` + high + `</td></tr>` + end},
		{"after the table", box + line + rows(2, "") + `</table>` + mark + `</div>`},
		{"text before a head, a body and a foot", box + `MARKER ` + line + `<thead>` + cell + `</thead><tbody>` + rows(2, "") + `</tbody><tfoot>` + cell + `</tfoot>` + end},
		{"text before a table with a caption", box + `MARKER ` + line + `<caption>Prices</caption>` + cell + end},
		{"text before a table in a table", box + `MARKER ` + line + `<tr valign="baseline"><td><table>` + cell + `</table></td></tr>` + end},
	})
	checkBoxes(t, false, []boxCase{
		{"a sixth row", box + line + rows(5, last) + end},
		{"text before a high row", box + `MARKER ` + line + `<tr><td>` + high + `</td></tr>` + end},
		{"text after a high row", box + line + `<tr><td>` + high + `</td></tr></table> MARKER</div>`},
		{"text beside a cell in the middle", box + `MARKER ` + line + `<tr><td>one</td><td valign="top">` + high + high + `</td></tr>` + end},
		{"text beside a padded row", box + `MARKER <table cellpadding="110" style="display:inline-table">` + rows(1, "") + end},
		{"text before a foot that comes first", box + `MARKER ` + line + `<tfoot>` + cell + `</tfoot><tbody><tr><td>` + high + `</td></tr></tbody>` + end},
		{"text before a head that comes last", box + `MARKER ` + line + `<tbody>` + cell + `</tbody><thead><tr><td>` + high + `</td></tr></thead>` + end},
		{"text before a caption that comes last", box + `MARKER ` + line + cell + `<caption>` + high + `</caption>` + end},
		{"text beside a cell that floats", box + `MARKER ` + line + `<tr><td>one</td><td style="float:left">` + high + `</td></tr>` + end},
		{"text before a high table in a table", box + `MARKER ` + line + `<tr valign="baseline"><td><table><tr><td>` + high + `</td></tr></table></td></tr>` + end},
	})
}

// A table with a height is as high as that without its caption, and a browser puts a cell around
// what floats between the rows, so the row after it starts below.
func TestHTMLCountsACaptionAndAFloatInATable(t *testing.T) {
	const (
		box     = `<div style="height:%dpx;width:300px;overflow:hidden;font:14px/20px Arial"><table cellspacing="0" cellpadding="0"%s>`
		total   = `<tr><td>Total</td></tr>`
		caption = `<caption>Receipt</caption>`
		end     = `</table></div>`
	)
	at := func(height int, attrs, rows string) string { return fmt.Sprintf(box, height, attrs) + rows }
	const (
		below  = caption + total + `</table><div>MARKER</div></div>` // 80 to 100
		foot   = total + `<caption style="caption-side:bottom">MARKER</caption>` + end
		beside = `<tr style="float:left"><td>Tea</td></tr><tr><td>MARKER</td></tr>` + end
		head   = `<thead style="float:left"><tr><td>Tea</td></tr></thead><tr><td>MARKER</td></tr>` + end
	)
	checkBoxes(t, true, []boxCase{
		{"text below a table with a caption", at(100, ` height="60"`, below)},
		{"a caption at the end", at(80, ` height="60"`, foot)},
		{"a row after one that floats", at(40, "", beside)},
		{"a row after a head that floats", at(40, "", head)},
	})
	checkBoxes(t, false, []boxCase{
		{"text below a table with a caption", at(80, ` height="60"`, below)},
		{"a caption at the end", at(60, ` height="60"`, foot)},
		{"a row after one that floats", at(20, "", beside)},
		{"a row after a head that floats", at(20, "", head)},
	})
}

// A table on a line is placed by the first row that is seen, also when that row comes later in
// the message, or has no letters in it.
func TestHTMLPutsATableOnALineByTheRowThatIsSeenFirst(t *testing.T) {
	const (
		box     = `<div style="height:%dpx;overflow:hidden;font:14px/20px Arial">%s <table cellspacing="0" cellpadding="0" style="display:inline-table">`
		end     = `</table></div>`
		empty   = `<tr><td height="20"></td></tr>`
		picture = `<tr><td><img src="cid:tea" width="20" height="20"></td></tr>`
	)
	list := func(foot, head, row string) string {
		return `<tfoot><tr><td>` + foot + `</td></tr></tfoot><thead><tr><td>` + head + `</td></tr></thead><tr><td>` + row + `</td></tr>` + end
	}
	at := func(height int, before, rows string) string { return fmt.Sprintf(box, height, before) + rows }
	checkBoxes(t, true, []boxCase{
		{"text before a foot that comes first", at(40, "MARKER", list("Total", "Item", "Tea"))},
		{"a head after the foot", at(40, "Order", list("Total", "MARKER", "Tea"))},
		{"a foot that comes first", at(60, "Order", list("MARKER", "Item", "Tea"))},
		{"text before an empty row", at(40, "MARKER", empty+`<tr><td>Tea</td></tr>`+end)},
		{"a row after an empty one", at(80, "Order", empty+`<tr><td>MARKER</td></tr>`+end)},
		{"text before a row with only a box", at(20, "MARKER", `<tr><td><div style="height:20px"></div></td></tr><tr><td>Tea</td></tr>`+end)},
		{"a row after a picture", at(80, "Order", picture+`<tr><td>MARKER</td></tr>`+end)},
	})
	checkBoxes(t, false, []boxCase{
		{"a foot that comes first", at(40, "Order", list("MARKER", "Item", "Tea"))},
		{"text before an empty row", at(20, "MARKER", empty+`<tr><td>Tea</td></tr>`+end)}, // some browsers show it
		{"a row after an empty one", at(20, "Order", empty+`<tr><td>MARKER</td></tr>`+end)},
	})
}

// Some browsers put the letters on a line beside the lower end of a table when nothing at all is
// in its first row.
func TestHTMLPutsLettersBesideATableWithAnEmptyRow(t *testing.T) {
	const (
		box   = `<div style="height:%dpx;overflow:hidden;font:14px/20px Arial"><div style="height:10px"></div>`
		start = `<table cellspacing="0" cellpadding="0" style="display:inline-table">`
		high  = `<tr><td><div style="height:80px">one</div></td></tr></table>`
		low   = start + `<tr><td>MARKER</td></tr></table>`
		end   = `</div>`
	)
	at := func(height int, first, text string) string {
		return fmt.Sprintf(box, height) + start + first + high + text + end
	}
	const (
		empty  = `<tr><td></td></tr>`
		padded = `<tr><td style="padding:5px 0;border:1px solid"></td><td style="height:9px"></td></tr>`
	)
	checkBoxes(t, true, []boxCase{
		{"text in a high box", at(110, empty, ` MARKER`)},
		{"a table in a high box", at(110, empty, ` `+low)},
	})
	checkBoxes(t, false, []boxCase{
		{"text", at(60, empty, ` MARKER`)},
		{"a table", at(60, empty, ` `+low)},
		{"a table after cells with only a height", at(60, padded, ` `+low)},
	})
}

// The letters of a line reach below a table on it whose rows are lower than the line.
func TestHTMLCountsTheLettersBelowATableOnALine(t *testing.T) {
	const (
		box   = `<div style="height:%dpx;overflow:hidden;font:14px/20px Arial"><div style="line-height:40px">`
		table = `<table cellspacing="0" cellpadding="0" style="display:inline-table;line-height:20px"><tr><td>one</td></tr><tr><td>two</td></tr></table>`
		text  = `</div>MARKER</div>` // 45 to 65
	)
	checkBoxes(t, true, []boxCase{{"high enough", fmt.Sprintf(box, 65) + table + text}})
	checkBoxes(t, false, []boxCase{{"too low", fmt.Sprintf(box, 50) + table + text}})
}

// A form between the rows of a table is no row, and a row that is a flex box has none in it.
func TestHTMLCountsTheRoomOncePerRow(t *testing.T) {
	const (
		box  = `<div style="height:100px;overflow:hidden">`
		div  = `<div style="height:20px">x</div>`
		mark = `<div style="height:20px">MARKER</div>`
		cell = `<tr><td>` + div + `</td></tr>`
		last = `<tr><td>` + mark + `</td></tr>`
		form = `<form action="https://example.com"><input type="hidden" name="a" value="b"></form>`
		flex = `<tr style="display:flex"><td>`
		end  = `</table></div>`
	)
	checkBoxes(t, true, []boxCase{
		{"forms between the rows", box + `<table cellspacing="10" cellpadding="0">` + strings.Repeat(form+cell, 2) + form + last + end},                 // 70 to 90
		{"a form around the rows", box + `<table cellspacing="25" cellpadding="0"><form action="https://example.com">` + cell + last + `</form>` + end}, // 70 to 90
		{"rows that are flex boxes", box + `<table cellspacing="10" cellpadding="0">` + strings.Repeat(flex+div+`</td></tr>`, 3) + flex + mark + `</td></tr>` + end},
	})
}

// rowList is a table with the attributes attrs in a box of 300 px. Its rows, each made by row
// from a text, come after first. The last of them has MARKER in it.
func rowList(attrs, first string, row func(string) string, rows int) string {
	var b strings.Builder
	b.WriteString(`<div style="height:300px;overflow:hidden"><table` + attrs + `>` + first)
	for i := range rows - 1 {
		b.WriteString(row(fmt.Sprint("item ", i)))
	}
	return b.String() + row("MARKER") + `</table></div>`
}

// rowsIn is how many rows fit in that box, with gap between them and pad above and below a text
// of line px. outOf is how many it takes for the text of the last one to start below the box.
func rowsIn(gap, pad, line int) int { return (300-gap-pad-line)/(line+2*pad+gap) + 1 }
func outOf(gap, pad, line int) int  { return (299-gap-pad)/(line+2*pad+gap) + 2 }

// The rows of a table are as far down when inbAI does not work out how wide its columns are.
func TestHTMLCountsTheRoomInEveryKindOfTable(t *testing.T) {
	two := func(s string) string { return `<tr><td>` + s + `</td><td>10</td></tr>` }
	kinds := []struct {
		name, attrs, first string
		row                func(string) string
	}{
		{"columns", ``, `<col width="120"><col>`, two},
		{"a group of columns", ``, `<colgroup><col style="width:120px"><col></colgroup>`, two},
		{"a cell over two columns", ``, ``, func(s string) string { return `<tr><td colspan="2">` + s + `</td></tr>` }},
		{"a floating table", ` style="float:left"`, ``, two},
		{"a table at the right", ` align="right"`, ``, two},
		{"right to left", ``, ``, func(s string) string { return `<tr><td dir="rtl">` + s + `</td><td>10</td></tr>` }},
		{"a cell with a least width", ``, ``, func(s string) string { return `<tr><td style="min-width:80px">` + s + `</td><td>10</td></tr>` }},
		{"room from a style", ` style="border-spacing:0 9px"`, ``, two},
	}
	var in, out []boxCase
	for _, k := range kinds {
		for _, more := range []struct {
			attrs    string
			gap, pad int
		}{{``, 2, 1}, {` cellpadding="5"`, 2, 5}, {` cellspacing="5"`, 5, 1}, {` cellspacing="0" cellpadding="0"`, 0, 0}} {
			if strings.Contains(k.attrs, "spacing") {
				more.gap = 9
			}
			name, attrs := k.name+more.attrs, k.attrs+more.attrs
			in = append(in, boxCase{name, rowList(attrs, k.first, k.row, rowsIn(more.gap, more.pad, 20))})
			out = append(out, boxCase{name, rowList(attrs, k.first, k.row, outOf(more.gap, more.pad, 18))})
		}
	}
	checkBoxes(t, true, in)
	checkBoxes(t, false, out)
}

// border-spacing says how much room there is, whatever the attribute of the table says.
func TestHTMLReadsTheRoomThatAStyleGives(t *testing.T) {
	const attr = 5
	row := func(s string) string { return `<tr><td>` + s + `</td></tr>` }
	var in, out []boxCase
	for _, c := range []struct {
		style       string
		least, most int // the room, when it is not certain which it is
	}{
		{`border-spacing:9px`, 9, 9},
		{`border-spacing:0 9px`, 9, 9},
		{`BORDER-SPACING:0 9PX !important`, 9, 9},
		{`border-spacing:30px 9px`, 9, 9},
		{`border-spacing:9px 0`, 0, 0},
		{`border-spacing:0`, 0, 0},
		{`border-spacing:1px 1em`, 16, 16},
		{`border-spacing:calc(4px + 5px)`, 9, 9},
		{`border-spacing:initial`, 0, 0},
		{`border-spacing:inherit`, 30, 30},
		{`border-spacing:unset`, 30, 30},
		{`border-spacing:9px;border-spacing:-3px`, 9, 9},
		{`border-spacing:9px;border-spacing:10%`, 9, 9},
		{`border-spacing:9px;border-spacing:1px 2px 3px`, 9, 9},
		{`border-spacing:9px;border-spacing:1px,2px`, 9, 9},
		{`border-spacing:9px;border-spacing:wide`, 9, 9},
		{`border-spacing:9px;border-spacing:`, 9, 9},
		{`border-spacing:9`, attr, 9},
		{`border-spacing:revert`, 2, 2},
		{`border-spacing:9px;border-collapse:collapse`, 0, 0},
		{`border-spacing:9px;border-collapse:separate`, 9, 9},
		{`border-spacing:9px;border-collapse:inherit`, 9, 9},
		{`border-spacing:9px;border-collapse:joined`, 9, 9},
		{`all:initial;display:table`, 0, 0},
		{`all:unset;display:table`, 30, 30},
		{`width:100%`, attr, attr},
	} {
		page := func(rows int) boxCase {
			attrs := fmt.Sprintf(` cellspacing="%d" cellpadding="0" style="%s"`, attr, c.style)
			return boxCase{c.style, `<div style="border-spacing:0 30px">` + rowList(attrs, "", row, rows) + `</div>`}
		}
		in = append(in, page(rowsIn(c.most, 0, 20)))
		out = append(out, page(outOf(c.least, 0, 18)))
	}
	checkBoxes(t, true, in)
	checkBoxes(t, false, out)
}

// It is the table that a row is in that says how far it is from the next one.
func TestHTMLTakesTheRoomFromTheTableOfTheRow(t *testing.T) {
	const (
		box  = `<div style="height:100px;overflow:hidden">`
		div  = `<div style="height:20px">x</div>`
		mark = `<div style="height:20px">MARKER</div>`
		cell = `<tr><td>` + div + `</td></tr>`
		last = `<tr><td>` + mark + `</td></tr>`
		none = ` cellspacing="0" cellpadding="0"`
		wide = none + ` style="border-spacing:0 20px"`
		line = `<div style="display:table-row"><div style="display:table-cell">` + div + `</div></div>`
		end  = `<div style="display:table-row"><div style="display:table-cell">` + mark + `</div></div>`
	)
	rows := func(n int, more string) string { return strings.Repeat(cell, n) + more }
	checkBoxes(t, true, []boxCase{
		{"on a row", `<style>tr,tbody,td{border-spacing:0 20px}</style>` + box + `<table` + none + `>` + rows(4, last) + `</table></div>`},                                                                         // 80 to 100
		{"around the table", `<div style="border-spacing:0 20px">` + box + `<table` + none + `>` + rows(4, last) + `</table></div></div>`},                                                                         // 80 to 100
		{"a table in a table", box + `<table` + wide + `><tr><td><table` + none + `>` + rows(3, last) + `</table></td></tr></table></div>`},                                                                        // 80 to 100
		{"rows made by a style", box + `<table cellpadding="0" style="border-spacing:0 20px;border-collapse:collapse"><tr><td><div style="display:table">` + line + line + end + `</div></td></tr></table></div>`}, // 40 to 60
	})
	checkBoxes(t, false, []boxCase{
		{"rows", box + `<table` + wide + `>` + rows(2, last) + `</table></div>`},                                                                                                                     // 100
		{"after the table", box + `<table` + wide + `>` + rows(2, "") + `</table>` + mark + `</div>`},                                                                                                // 100
		{"sections", box + `<table` + wide + `><thead>` + cell + `</thead><tbody>` + cell + `</tbody><tfoot>` + last + `</tfoot></table></div>`},                                                     // 100
		{"a cell over two rows", box + `<table` + wide + `><tr><td rowspan="2">x</td><td>` + div + `</td></tr>` + cell + last + `</table></div>`},                                                    // 100
		{"a rule for all tables", `<style>table{border-spacing:0 20px}</style>` + box + `<table` + none + `>` + rows(2, last) + `</table></div>`},                                                    // 100
		{"a rule for small screens", `<style>@media (max-width:480px){table{border-spacing:0 20px}}</style>` + box + `<table` + none + `>` + rows(2, last) + `</table></div>`},                       // 100 on such a screen
		{"a table in a table", box + `<table` + none + `><tr><td><table` + wide + `>` + rows(2, last) + `</table></td></tr></table></div>`},                                                          // 100
		{"another table whose borders are one", `<style>.x{border-collapse:collapse}</style>` + box + `<table cellspacing="20" cellpadding="0">` + rows(2, last) + `</table></div>`},                 // 100
		{"rows made by a style", box + `<div style="display:table;border-spacing:0 20px">` + line + line + end + `</div></div>`},                                                                     // 100
		{"rows made by a style in a table", box + `<table cellpadding="0" style="border-spacing:0 20px"><tr><td><div style="display:table">` + line + line + end + `</div></td></tr></table></div>`}, // 120
	})
}

// Text whose place depends on room that is not known is left out of a box that cuts it off.
func TestHTMLLeavesOutRowsWithRoomThatIsNotKnown(t *testing.T) {
	const (
		box   = `<div style="height:100px;overflow:hidden">`
		div   = `<div style="height:20px">x</div>`
		mark  = `<div style="height:20px">MARKER</div>`
		cell  = `<tr><td>` + div + `</td></tr>`
		last  = `<tr><td>` + mark + `</td></tr>`
		none  = `<table cellspacing="0" cellpadding="0"`
		large = `<table cellspacing="20" cellpadding="0"`
		end   = `</table></div>`
		small = `<style>@media (max-width:480px){.a{border-spacing:0 `
		wide  = `<style>@media (min-width:481px){.a{border-collapse:collapse}}</style>`
	)
	rows := func(n int, more string) string { return strings.Repeat(cell, n) + more }
	checkBoxes(t, false, []boxCase{
		{"rows", box + none + ` style="border-spacing:0 var(--gap)">` + rows(2, last) + end},
		{"after the table", box + none + ` style="border-spacing:0 var(--gap,40px)">` + cell + `</table>` + mark + `</div>`},
		{"borders that can be one", box + none + ` style="border-spacing:0 20px;border-collapse:var(--a,separate)">` + rows(2, last) + end},
		{"borders that are one on some screens", wide + box + large + ` class="a">` + rows(2, last) + end},
		{"more room on some screens", small + `20px}}</style>` + box + none + ` class="a">` + rows(2, last) + end},
	})
	checkBoxes(t, true, []boxCase{
		{"before the table", box + mark + none + ` style="border-spacing:0 var(--gap)">` + cell + end},
		{"more room on some screens that fits", small + `5px}}</style>` + box + none + ` class="a">` + rows(2, last) + end},
		{"a box that cuts nothing off", `<div>` + none + ` style="border-spacing:0 var(--gap)">` + rows(2, last) + end},
	})
}

// Text stands in the middle of a cell, so also a table beside the text or one that is placed has
// to be read to its end before it is known where its text stands.
func TestHTMLPutsTextInTheMiddleOfATableThatIsPlaced(t *testing.T) {
	const (
		box  = `<div style="position:relative;overflow:hidden;height:80px;font:14px/20px Arial">`
		one  = `<tr><td>MARKER</td></tr></table></div>`
		two  = `<tr><td>Tea</td></tr><tr><td>MARKER</td></tr></table></div>`
		high = `<tr><td valign="top">MARKER</td></tr></table></div>`
	)
	at := func(style string) string { return box + `<table style="` + style + `">` }
	checkBoxes(t, true, []boxCase{
		{"a table that floats", at("float:left;height:120px") + one},
		{"text at the top of one that floats", at("float:left;height:200px") + high},
		{"a table that is placed", at("position:absolute;top:0;height:120px") + one},
		{"text at the top of one that is placed", at("position:absolute;top:50%;height:200px") + high},
		{"as high as the box", at("position:absolute;top:0;height:100%") + two},
		{"at the bottom", at("position:absolute;bottom:0;height:100%") + one},
		{"a table that is higher than it asks for", at("position:absolute;bottom:0;height:20px") + two},
	})
	checkBoxes(t, false, []boxCase{
		{"a table that floats", at("float:left;height:200px") + one},
		{"the second row of one that floats", at("float:left;height:140px") + two},
		{"a table that is placed", at("position:absolute;top:0;height:200px") + one},
		{"a table with a clip of its own", at("position:absolute;top:60px;height:100px;overflow:hidden") + one},
		{"higher than the box", at("position:absolute;top:0;height:200%") + two},
		{"a least height", at("position:absolute;top:0;min-height:200%") + two},
		{"placed lower", at("position:absolute;top:70%;height:100%") + one},
	})
}

// A cell that floats or is placed is out of its row, and a browser makes one more column for a cell
// after it, so the columns of a table of a known width are narrower or further to the right.
func TestHTMLCountsTheColumnsAfterACellThatIsOutOfItsRow(t *testing.T) {
	page := func(cells string) string {
		return `<!doctype html><div style="font:16px/20px Arial;overflow:hidden;width:200px"><table style="table-layout:fixed;width:300px"><tr>` + cells + `</tr></table></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"a cell that floats", page(`<td>Tea</td><td style="float:left">1</td><td>MARKER</td>`)},
		{"a cell that is placed", page(`<td>Tea</td><td style="position:absolute">1</td><td>MARKER</td>`)},
	})
	checkBoxes(t, true, []boxCase{
		{"before a cell that floats", page(`<td>MARKER</td><td style="float:left">1</td><td>Tea</td>`)},
		{"cells in their row", page(`<td>Tea</td><td>MARKER</td><td>1</td>`)},
	})
}

// A table that a browser makes around rows and cells has the room between its cells from the box
// that it is in, not from the rows.
func TestHTMLTakesTheRoomInAMadeTableFromTheBoxAroundIt(t *testing.T) {
	page := func(outer, style string) string {
		return `<div style="font:14px/20px Arial;overflow:hidden;width:300px;height:60px">Order 1042<div style="` + outer + `"><div style="` + style + `"><div style="display:table-cell">Two mugs</div></div></div>MARKER</div>`
	}
	checkBoxes(t, false, []boxCase{
		{"none on the rows", page("border-spacing:15px", "display:table-row-group;border-spacing:0")},
		{"none on the row", page("border-spacing:15px", "display:table-row;border-spacing:0")},
		{"borders that are one on the rows", page("border-spacing:15px", "display:table-row-group;border-collapse:collapse")},
	})
	checkBoxes(t, true, []boxCase{
		{"room on the rows", page("", "display:table-row-group;border-spacing:15px")},
		{"room on the row", page("", "display:table-row;border-spacing:15px")},
		{"room on a table", page("", "display:table;border-spacing:0")},
	})
}

// The room between the columns of a table is before the first one too.
func TestHTMLCountsTheRoomBeforeTheFirstColumn(t *testing.T) {
	page := func(table, last string) string {
		return `<!doctype html><div style="font:14px/20px Arial;overflow:hidden;width:300px"><table ` + table + `><tr><td>Tea</td><td>` + last + `</td></tr></table></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"a wide table", page(`style="table-layout:fixed;width:600px;border-spacing:40px"`, "MARKER")},
		{"a table twice as wide as the card", page(`cellspacing=20 style="table-layout:fixed;width:200%"`, `<small style="font-size:7px">MARKER</small>`)},
	})
	checkBoxes(t, true, []boxCase{
		{"a table that fits", page(`cellspacing=20 style="table-layout:fixed;width:100%"`, "MARKER")},
		{"a wide table without room", page(`cellspacing=0 style="table-layout:fixed;width:500px"`, "MARKER")},
	})
	// On a narrow screen the first column is narrower, so a price beside it is not cut off there.
	card := `<div style="max-width:600px;overflow:hidden"><table width="100%" style="table-layout:fixed"><tr><td>Two mugs</td><td style="white-space:nowrap">delta</td></tr></table></div>`
	if got, removed := HTML(card); removed || !strings.Contains(got, "delta") {
		t.Errorf("text %q, removed %v, want all of it", got, removed)
	}
}
