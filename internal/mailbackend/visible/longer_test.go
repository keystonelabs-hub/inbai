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

// A box as wide as its words on one line goes past the edge, also when they would fit on more lines.
func TestHTMLReadsBoxesAsWideAsTheirWords(t *testing.T) {
	const words = "two three four five six seven eight nine ten eleven twelve one"
	checkPlaces(t, []placeRow{
		{"a box as wide as its words on one line", cutting("width:300px", `<div style="width:max-content">`+words+`</div>`), false},
		{"a box as wide as its words, with room", cutting("width:300px", `<div style="width:max-content">two three one</div>`), true},
		{"a box as wide as its words up to a width", cutting("width:300px", `<div style="width:max-content;max-width:280px">`+words+`</div>`), true},
		{"a box as wide as its words up to a width with no room for it", cutting("width:300px", `<div style="width:max-content;max-width:600px">`+words+`</div>`), false},
		{"a table in a box as wide as its words up to a width", cutting("width:300px", `<div style="width:max-content;max-width:600px"><table><tr><td>`+words+`</td></tr></table></div>`), false},
		{"a paragraph in a box as wide as its words", cutting("width:300px", `<div style="width:-moz-max-content;width:-webkit-max-content"><p>`+words+`</p></div>`), false},
		{"a part of a row that keeps its width", cutting("width:300px", `<div style="display:flex"><div style="flex:none">`+words+`</div></div>`), false},
		{"a part of a row that keeps its width, with room", cutting("width:300px", `<div style="display:flex"><div style="flex:none">two three one</div></div>`), true},
		{"a part of a row that scrolls and keeps its width", cutting("width:300px", `<div style="display:flex"><div style="flex:none;overflow:auto">`+words+`</div></div>`), false},
		{"a part of a row that keeps some of its width", cutting("width:300px", `<div style="display:flex"><div style="flex-shrink:.1">`+words+`</div></div>`), false},
		{"a part of a row that gives way", cutting("width:300px", `<div style="display:flex"><div style="flex:0 1 auto">`+words+`</div></div>`), true},
		{"a part of rows that keeps its width", cutting("width:300px", `<div style="display:flex;flex-wrap:wrap"><span>first</span><div style="flex:none">`+words+`</div></div>`), false},
		{"a part of rows that gives way", cutting("width:300px", `<div style="display:flex;flex-wrap:wrap"><span>first</span><div>`+words+`</div></div>`), true},
		{"a column as wide as its words", cutting("width:300px", `<div style="display:grid;grid-template-columns:max-content"><div>`+words+`</div></div>`), false},
		{"a column as wide as its room", cutting("width:300px", `<div style="display:grid;grid-template-columns:auto"><div>`+words+`</div></div>`), true},
		{"a table in a part of a grid as wide as its words", cutting("width:300px", `<div style="display:grid"><div style="width:max-content"><table><tr><td>`+words+`</td></tr></table></div></div>`), false},
		{"an everyday sentence that just fits", cutting("width:300px", `<div style="display:flex"><div style="flex:none">Your order 48213 from Monday is on its one</div></div>`), true},
		{"an everyday sentence that just fits, in a box as wide as its words", cutting("width:300px", `<div style="width:max-content">Your order 48213 <b>from Monday</b> is on its one</div>`), true},
		{"an everyday sentence that does not fit", cutting("width:300px", `<div style="display:flex"><div style="flex:none">Your order 48213 from Monday is on its way to you again one</div></div>`), false},
	})
}

// What has no room in a row that stands in the middle or at the right goes out at the left side too.
func TestHTMLPlacesBoxesPastTheLeftSide(t *testing.T) {
	in := func(style, in string) string {
		return cutting("width:270px", `<div style="display:flex;`+style+`">`+in+`</div>`)
	}
	const wide, small = `<div style="flex:none;width:500px">one</div>`, `<div style="flex:none;width:200px">one</div>`
	const picture, icon = `<div style="flex:none">one</div><img src="a.png" width="500" height="20">`, `<div style="flex:none">one</div><img src="a.png" width="200" height="20">`
	const long, short = `one <div style="flex:none;width:500px">two</div>`, `one <div style="flex:none;width:200px">two</div>`
	for _, style := range []string{"justify-content:center", "justify-content:flex-end", "flex-direction:row-reverse"} {
		checkPlaces(t, []placeRow{
			{style, in(style, wide), false},
			{style + ", with room", in(style, small), true},
			{style + ", rows", in(style+";flex-wrap:wrap", small), true},
		})
	}
	for _, style := range []string{"justify-content:center", "justify-content:flex-end"} {
		checkPlaces(t, []placeRow{
			{style + ", before a wide picture", in(style, picture), false},
			{style + ", before a picture, with room", in(style, icon), true},
			{style + ", text before a wide box", in(style, long), false},
			{style + ", text before a box, with room", in(style, short), true},
			{style + ", rows, no room", in(style+";flex-wrap:wrap", wide), false},
		})
	}
	checkPlaces(t, []placeRow{
		{"at the left", in("", wide), true},
		{"at the left, before a wide picture", in("", picture), true},
		{"in the middle of a column", in("flex-direction:column;align-items:center", wide), false},
		{"in the middle of a column, with room", in("flex-direction:column;align-items:center", small), true},
		{"at the right of a column", in("flex-direction:column;align-items:flex-end", wide), false},
		{"at the left of a column", in("flex-direction:column;align-items:flex-start", wide), true},
		{"box that says it stands at the right of a column", in("flex-direction:column", `<div style="align-self:flex-end;width:500px">one</div>`), false},
		{"box that says it stands at the left of a column", in("flex-direction:column;align-items:center", `<div style="align-self:flex-start;width:500px">one</div>`), true},
	})
}

// Boxes that get narrower until they fit do not go out at the left side.
func TestHTMLKeepsBoxesThatGetNarrower(t *testing.T) {
	const said = "Your order is packed and will reach you on Friday one"
	in := func(style, in string) string {
		return cutting("width:480px", `<div style="display:flex;`+style+`">`+in+`</div>`)
	}
	for _, style := range []string{"justify-content:center", "justify-content:flex-end"} {
		checkPlaces(t, []placeRow{
			{style + ", wide box", in(style, tag("width:600px", said)), true},
			{style + ", all of the width and a padding", in(style, tag("width:100%;padding:20px", said)), true},
			{style + ", two boxes and a gap", in(style+";gap:20px", tag("width:240px", said)+tag("width:240px", "two")), true},
			{style + ", box that keeps its width", in(style, tag("width:600px;flex-shrink:0", "one")), false},
			{style + ", box with a wide least width", in(style, tag("width:600px;min-width:600px", "one")), false},
			{style + ", two boxes that keep their width", in(style+";gap:20px", tag("flex:0 0 300px", "one")+tag("flex:0 0 300px", "two")), false},
			{style + ", box with a long word", in(style, "one"+tag("width:600px", strings.Repeat("abcdefgh", 12))), false},
		})
	}
}
