// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// A long text without spaces in a float or a cell takes time in step with its length.
func TestHTMLReadsALongWordInAFloatFast(t *testing.T) {
	large(t)
	const many = 160_000
	for name, word := range map[string]string{
		"letters":         strings.Repeat("a", many),
		"Chinese signs":   strings.Repeat("中", many),
		"parts of a link": strings.Repeat("a?b-c", many/5),
	} {
		for kind, box := range map[string][2]string{
			"float":                {`<div style="float:left">`, `</div>`},
			"float, breaks":        {`<div style="float:left;word-break:break-all">`, `</div>`},
			"cell":                 {`<table><tr><td>`, `</td></tr></table>`},
			"cell, breaks":         {`<table><tr><td style="overflow-wrap:anywhere">`, `</td></tr></table>`},
			"part of a row":        {`<div style="display:flex"><div>`, `</div></div>`},
			"box with a cut shape": {`<div style="float:left;clip-path:inset(1px);word-break:break-all">`, `</div>`},
		} {
			t.Run(name+" in a "+kind, func(t *testing.T) {
				timed(t, cutting("width:300px", box[0]+word+box[1]))
			})
		}
	}
}

// A box with a least width in percent can be wider than its text, so a place in percent in it
// can be past the edge.
func TestHTMLReadsAPlaceInABoxWithALeastWidth(t *testing.T) {
	var rows []placeRow
	for _, style := range []string{"float:left;min-width:200%", "display:inline-block;min-width:200%", "float:left;min-inline-size:200%", "float:left;min-width:calc(100% + 200px)", "float:left;min-width:50px"} {
		rows = append(rows, placeRow{style, cutting("width:300px", `<div style="position:relative;`+style+`">two <b style="position:absolute;left:60%">one</b></div>`), style == "float:left;min-width:50px"})
	}
	checkPlaces(t, rows)
}

// A row whose part has a margin below 0 at the bottom can end above the text in that part.
func TestHTMLReadsAPartOfARowThatEndsAboveItsText(t *testing.T) {
	const bill = "Pay the invoice now and send your code to us today one"
	row := func(style string) string {
		return `<div style="display:flex"><div style="flex:0 0 200px"></div><div style="margin-bottom:-40px` + style + `">` + bill + `</div></div>two`
	}
	checkPlaces(t, []placeRow{
		{"two lines", cutting("width:480px", row("")), false},
		{"moved to the left", cutting("width:480px", row(";position:relative;right:60px")), false},
		{"moved to the left by left", cutting("width:480px", row(";position:relative;left:-60px")), false},
		{"one line", cutting("width:480px", `<div style="display:flex"><div style="margin-bottom:-20px">one</div></div>`), false},
		{"a small margin", cutting("width:480px", `<div style="display:flex"><div style="margin-bottom:-4px">one</div></div>two`), true},
		{"a link beside another with a margin of a pixel", cutting("width:300px", `<div style="display:flex"><a href="https://example.com/a" style="margin-bottom:-1px">Read more about this offer</a><a href="https://example.com/b">Help one</a></div><p>two</p>`), true},
		{"high lines around low ones", cutting("width:480px", `<div style="display:flex"><div style="flex:0 0 200px"></div><div style="line-height:200px;margin-bottom:-90px"><div style="line-height:20px">`+bill+`</div></div></div>`), false},
		{"no margin", cutting("width:480px", `<div style="display:flex"><div>one</div></div>two`), true},
	})
}

// An indent in percent moves every word of the first line, not only the first one.
func TestHTMLReadsAllWordsAfterAnIndent(t *testing.T) {
	var rows []placeRow
	for _, box := range []string{"float:left;width:160%", "float:left;width:480px", "float:left;min-width:160%", "display:table;width:480px", "display:inline-block;width:480px"} {
		rows = append(rows,
			placeRow{box, cutting("width:300px", `<div style="text-indent:60%;`+box+`"><p>send every one</p></div>`), false},
			placeRow{box + ", a small indent", cutting("width:300px", `<div style="text-indent:5%;`+box+`"><p>send every one</p></div>`), true})
	}
	checkPlaces(t, rows)
}

// A picture gives up its width in a column when its greatest width is in percent. A meter or a
// progress bar does not, so the next cell is farther to the right.
func TestHTMLReadsTheCellAfterAMeter(t *testing.T) {
	cell := func(what string) string {
		return cutting("width:200px", `<table><tr><td>`+what+`</td><td>one</td></tr></table>`)
	}
	checkPlaces(t, []placeRow{
		{"a meter", cell(`<meter style="width:300px;max-width:100%"></meter>`), false},
		{"a progress bar", cell(`<progress style="width:300px;max-width:100%"></progress>`), false},
		{"a picture", cell(`<img src="a.png" style="width:300px;max-width:100%">`), true},
	})
}

// Text in several columns with a height is kept with a flag, because one line that is a little
// higher moves the text after it to the next column. What is known to be cut off is left out.
func TestHTMLFlagsTextInSeveralColumns(t *testing.T) {
	const long = "your order is on its way to the shop in the main street "
	for _, row := range []struct {
		name, src string
		kept      bool
	}{
		{"plain lines", `<div style="columns:2;height:40px">two<br>three<br>one</div>`, true},
		{"raised text", `<div style="columns:2;height:40px"><sup>two</sup><br>three<br><sup>one</sup></div>`, false},
		{"a grid", `<div style="columns:2;height:40px;display:grid">two<br>three<br>one</div>`, false},
		{"the box beside them in a row", `<div style="display:flex"><div style="column-count:2;height:80px">` + strings.Repeat(long, 4) + `</div><div>one</div></div>`, false},
	} {
		text, removed := HTML(cutting("width:600px", row.src))
		if kept := strings.Contains(text, "one"); kept != row.kept || !removed {
			t.Errorf("%s: HTML = %q, %v; want the last word %v, and the flag", row.name, text, removed, row.kept)
		}
	}
}

// A margin at the left does not make a table narrower than its least width. It can take the
// table past the room it is aligned in, and then the text is kept with a flag.
func TestHTMLFlagsAnAlignedTableWithALeastWidth(t *testing.T) {
	const line = `<tr><td nowrap width=150>Your invoice is ready to pay before Friday</td></tr></table></td></tr></table>`
	for _, row := range []struct {
		name, src string
		flag      bool
	}{
		{"in the middle", `<td align=center><table style="margin-left:240px;min-width:200px">`, true},
		{"at the right", `<td align=right><table style="margin-left:240px;min-width:200px">`, true},
		{"in the middle, with room", `<td align=center><table style="margin-left:8px;min-width:200px">`, false},
		{"at the right, with room", `<td align=right><table style="margin-left:8px;min-width:200px">`, false},
		{"at the right, moved past it", `<td width=100>Shop</td><td align=right><table style="margin:0 -90px;min-width:200px">`, true},
	} {
		text, removed := HTML(cutting("width:400px", `<table width="100%"><tr>`+row.src+line))
		if !strings.Contains(text, "Friday") || removed != row.flag {
			t.Errorf("%s: HTML = %q, %v; want the text, and the flag %v", row.name, text, removed, row.flag)
		}
	}
}

// A margin below 0 at the right takes an aligned box past the room it is aligned in. How wide
// the box is is not known there, so the text is kept with a flag.
func TestHTMLFlagsAnAlignedBoxWithAMarginBelowZero(t *testing.T) {
	const box = `<tr><td>two three one</td></tr></table></div>`
	for _, row := range []struct {
		name, src string
		flag      bool
	}{
		{"at the right", `<div align=right><table style="margin-right:-200px">` + box, true},
		{"in the middle", `<div align=center><table style="margin-right:-200px">` + box, true},
		{"in the middle, a little", `<div align=center><table style="margin-right:-10px">` + box, false},
		{"at the right, no margin", `<div align=right><table>` + box, false},
		{"a list in the middle with a margin at the left", `<div align=center><ul style="margin:0 0 16px 20px;text-align:left"><li>two</li><li>one</li></ul></div>`, false},
		{"a paragraph in the middle with a margin at the left", `<div align=center><p style="margin:0 0 0 24px">one</p></div>`, false},
		{"a box with a width in the middle with a margin at the left", `<div align=center><div style="width:200px;margin-left:200px">one</div></div>`, true},
	} {
		text, removed := HTML(cutting("width:300px", row.src))
		if !strings.Contains(text, "one") || removed != row.flag {
			t.Errorf("%s: HTML = %q, %v; want the text, and the flag %v", row.name, text, removed, row.flag)
		}
	}
}
