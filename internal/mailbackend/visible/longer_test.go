// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// cutting is a box with the style that cuts off what does not fit in it.
func cutting(style, in string) string {
	return `<div style="overflow:hidden;font:16px/20px Arial;` + style + `">` + in + `</div>`
}

// placeRow is a message with the word "one". shown is true when a person sees that word.
type placeRow struct {
	name, src string
	shown     bool
}

// checkPlaces tests that the word is kept without a flag when a person sees it, and only then.
func checkPlaces(t *testing.T, rows []placeRow) {
	t.Helper()
	for _, row := range rows {
		text, removed := HTML(row.src)
		if kept := strings.Contains(text, "one"); (kept && !removed) != row.shown {
			t.Errorf("%s: HTML = %q, %v; shown %v", row.name, text, removed, row.shown)
		}
	}
}

// A box can be wider than its room, and what is in it then goes on past the edge.
func TestHTMLReadsBoxesWiderThanTheirRoom(t *testing.T) {
	checkPlaces(t, []placeRow{
		{"the least width of a float", cutting("width:300px", `<div style="float:left;min-width:300%;text-align:right">one</div>`), false},
		{"the least width of an inline block", cutting("width:300px", `<div style="display:inline-block;min-width:300%;text-align:right">one</div>`), false},
		{"a least width with room", cutting("width:300px", `<div style="float:left;min-width:80%;text-align:right">one</div>`), true},
		{"a picture before text in a cell on one line", cutting("width:300px", `<table><tr><td nowrap><img src="a.png" width="400" height="20"> one</td></tr></table>`), false},
		{"a picture with room before it", cutting("width:300px", `<table><tr><td nowrap><img src="a.png" width="100" height="20"> one</td></tr></table>`), true},
		{"a picture as wide as a table that is as wide as its text", cutting("width:300px", `<table width="100%"><tr><td nowrap><img src="a.png" style="width:100%;height:20px"> two three four five six seven eight nine one</td></tr></table>`), false},
		{"an opaque width before a cell", cutting("width:300px", `<table><tr><td><div style="width:sin(1);width:calc(100cqw + 1cap)">x</div></td><td>one</td></tr></table>`), false},
		{"a width by a capital letter", cutting("width:300px", `<div style="float:left;width:50cap;height:20px"></div><div style="white-space:nowrap">two one</div>`), false},
		{"a width by a capital letter before words that wrap", cutting("width:300px", `<div style="float:left;width:50cap;height:20px"></div>one`), true},
		{"a least width by a capital letter", cutting("width:300px", `<div style="float:left;min-width:50cap;height:20px"></div><div style="white-space:nowrap">two one</div>`), false},
		{"a height that fills the box", cutting("width:300px;height:100px", `<div style="height:-webkit-fill-available;height:stretch">x</div>one`), false},
		{"webkit letters", cutting("width:300px;height:60px", `<p style="margin:0;font-size:-webkit-xxx-large;line-height:1.2">x</p><p style="margin:0">one</p>`), false},
		{"a long word before text", cutting("width:200px", `<div style="float:left;max-width:100px">somelongwordthatiswiderthanthat a one</div>`), true},
		{"the widest box of a grid", cutting("width:300px", `<div style="display:grid"><div style="width:600px;height:20px"></div><div style="text-align:right">one</div></div>`), false},
		{"the widest box of a grid with room", cutting("width:300px", `<div style="display:grid"><div style="width:200px;height:20px"></div><div style="text-align:right">one</div></div>`), true},
		{"a grid with columns of a set width", cutting("width:300px", `<div style="display:grid;grid-template-columns:200px"><div style="width:600px;height:20px"></div><div style="text-align:right">one</div></div>`), true},
		{"a table as wide as a long word", cutting("width:200px", `<table style="width:150px"><tr><td><b>averylongwordthatdoesnotfitintheboxaroundit a b c one</td></tr></table>`), true},
		{"a float with a margin that is not known", cutting("width:300px", `<div style="float:left;margin-left:50cap;">one</div>`), false},
	})
}

// An indent goes on to the boxes in a box, and a part of a row takes at least its least width.
func TestHTMLReadsIndentsAndLeastWidths(t *testing.T) {
	checkPlaces(t, []placeRow{
		{"an indent from the box around it", cutting("width:300px", `<div style="width:700px;text-indent:320px"><div>one</div></div>`), false},
		{"an indent from the box around it, with room", cutting("width:300px", `<div style="width:700px;text-indent:120px"><div>one</div></div>`), true},
		{"an indent of a part of the box", cutting("width:300px", `<div style="width:700px;text-indent:50%"><div>one</div></div>`), false},
		{"an indent that a box takes back", cutting("width:300px", `<div style="width:700px;text-indent:320px"><div style="text-indent:0">one</div></div>`), true},
		{"an indent does not go into a table", cutting("width:300px", `<div style="text-indent:320px"><table><tr><td>one</td></tr></table></div>`), true},
		{"an indent from outside the cut box", `<div style="text-indent:400px">` + cutting("width:300px", `one`) + `</div>`, false},
		{"an indent on the right", cutting("width:300px", `<div dir="rtl" style="text-indent:320px"><div style="white-space:nowrap">one</div></div>`), false},
		{"an indent on the right, with room", cutting("width:300px", `<div dir="rtl" style="text-indent:120px"><div>one</div></div>`), true},
		{"the least width of a part of a row", cutting("width:300px", `<div style="display:flex"><div style="min-width:400px">x</div>one</div>`), false},
		{"the least width of a part of a row, with room", cutting("width:300px", `<div style="display:flex"><div style="min-width:200px">x</div>one</div>`), true},
		{"a part of a row that does not give way", cutting("width:300px", `<div style="display:flex"><div style="flex:0 0 400px"></div><div>one</div></div>`), false},
		{"the least width of an empty float", cutting("width:300px;height:60px", `<div style="float:left;height:300px;min-width:290px"></div><div>one</div>`), false},
		{"the least width of an empty float, with room", cutting("width:300px;height:60px", `<div style="float:left;height:300px;min-width:190px"></div><div>one</div>`), true},
	})
}
