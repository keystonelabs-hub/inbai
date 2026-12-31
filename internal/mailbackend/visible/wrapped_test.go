// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

const tags = "flex-wrap:wrap;gap:8px;"

// A box that has no room beside the ones before it stands on the next line of the row.
func TestHTMLPlacesABoxOnTheNextLineOfARow(t *testing.T) {
	const low, high = letters + "width:200px;height:20px", letters + "width:200px;height:60px"
	for name, in := range map[string]string{
		"box":                      flexRow("flex-wrap:wrap", tag("width:120px", "Shoes")+tag("width:120px", "MARKER")),
		"box after a gap":          flexRow(tags, tag("width:98px", "Shoes")+tag("width:98px", "MARKER")),
		"last word of a box":       flexRow(tags, tag("", "Your order")+tag("", "is on its way to the MARKER")),
		"row in the row":           flexRow(tags, tag("", "Your order today")+flexRow("", "<b>is on its</b> <b>MARKER</b>")),
		"box after a picture":      flexRow(tags, `<img src="a.png" width="120" height="20">`+tag("width:100px", "MARKER")),
		"box after a drawing":      flexRow("flex-wrap:wrap", `<svg width="120" height="20"></svg>`+tag("width:120px", "MARKER")),
		"box after a video":        flexRow("flex-wrap:wrap", `<video style="width:120px;height:20px"></video>`+tag("width:120px", "MARKER")),
		"margin in percent":        flexRow("flex-wrap:wrap;float:left", tag("", "Your order")+tag("margin-left:20%", "MARKER")),
		"gap in percent":           flexRow("flex-wrap:wrap;float:left;column-gap:60%", tag("", "Your order")+tag("", "MARKER")),
		"row that is not as wide":  flexRow("flex-wrap:wrap;width:100px", tag("", "Your order")+tag("", "MARKER")),
		"line end between the two": flexRow("flex-wrap:wrap", tag("width:200px", "Your order")+"<br>"+tag("width:200px", "MARKER")),
	} {
		checkBoxes(t, false, []boxCase{{name, card(low, in)}})
		checkBoxes(t, true, []boxCase{{name + " in a high card", card(high, in)}})
	}
	checkBoxes(t, true, []boxCase{
		{"box that has room", card(low, flexRow("flex-wrap:wrap", tag("width:80px", "Shoes")+tag("width:120px", "MARKER")))},
		{"box that is a part of the row", card(letters+"width:300px;height:20px", flexRow("flex-wrap:wrap", tag("width:50%", "Your order")+tag("width:50%", "MARKER")))},
		{"box in a row that does not wrap", card(low, flexRow("", tag("width:120px", "Shoes")+tag("width:120px", "MARKER")))},
		{"box after a drawing that has room", card(low, flexRow("flex-wrap:wrap", `<svg width="20" height="20"></svg>`+tag("", "MARKER")))},
	})
}

// The lines of a row with a height go up or down with align-content.
func TestHTMLPlacesTheLinesOfARowThatWraps(t *testing.T) {
	half := tag("width:120px", "Shoes")
	lines := strings.Repeat(tag("width:200px", "Shoes"), 3)
	row := func(style, in string) string { return flexRow("flex-wrap:wrap;"+style, in) }
	in := func(high, in string) string { return card(letters+"width:200px;height:"+high, in) }
	checkBoxes(t, false, []boxCase{
		{"at the end of a low row", in("100px", row("height:20px;align-content:flex-end", "MARKER"+lines))},
		{"in the middle of a low row", in("100px", row("height:20px;align-content:center", "MARKER"+lines))},
		{"at the end of a row that is higher than the card", in("40px", row("height:80px;align-content:flex-end", tag("", "MARKER")))},
		{"at the end of a row as high as the box around it", in("40px", tag("display:flex;height:80px", row("align-content:flex-end", tag("", "MARKER"))))},
		{"first of a row from the bottom to the top", in("40px", flexRow("flex-wrap:wrap-reverse;align-content:flex-start;height:80px", tag("", "MARKER")))},
	})
	checkBoxes(t, true, []boxCase{
		{"in the middle of a row with room", in("80px", row("height:60px;align-content:center", tag("width:120px", "MARKER")+half))},
		{"at the start of a low row", in("60px", row("height:20px;align-content:flex-start", tag("width:120px", "MARKER")+half))},
		{"with space between them in a low row", in("60px", row("height:20px;align-content:space-between", tag("width:120px", "MARKER")+half))},
		{"first line of a row that is higher than the card", in("40px", row("height:80px;align-content:space-between", tag("", "MARKER")))},
	})
}

func TestHTMLKeepsTheLinesOfARowThatWraps(t *testing.T) {
	const wide, high = letters + "max-width:320px", letters + "max-width:320px;height:300px"
	const price = `<b>Total</b> 129 kr `
	button := tag("padding:8px 16px;border-radius:4px", "Shoes")
	shop := strings.Repeat(button, 7)
	checkBoxes(t, true, []boxCase{
		{"last button", card(high, flexRow(tags, shop+tag("padding:8px 16px", "MARKER")))},
		{"text between buttons", card(high, flexRow(tags, price+button+"MARKER "+shop))},
		{"text before the buttons", card(wide, flexRow(tags, "Your MARKER is on its way today "+shop))},
		{"below the row", card(high, flexRow(tags, shop)+"<p>MARKER</p>")},
		{"below a row with text", card(high, flexRow(tags, price+shop)+"<p>MARKER</p>")},
		{"row in the middle", card(high, flexRow(tags+"justify-content:center", shop+tag("", "MARKER")))},
		{"boxes that share the row", card(high, flexRow(tags, strings.Repeat(tag("flex:1 1 140px", "Shoes 129 kr"), 4))+"<p>MARKER</p>")},
		{"pictures", card(high, flexRow(tags, strings.Repeat(`<img src="a.png" width="140" height="80">`, 4))+"<p>MARKER</p>")},
	})
	for name, src := range map[string]string{
		"buttons":                     card(wide, flexRow(tags, shop)),
		"buttons in the middle":       card(wide, flexRow(tags+"justify-content:center", shop)),
		"text and buttons":            card(wide, flexRow(tags, price+shop)),
		"text and buttons, high card": card(high, flexRow(tags, price+shop)),
	} {
		t.Run(name, func(t *testing.T) {
			if got, removed := HTML(src); strings.Count(got, "Shoes") != 7 || removed {
				t.Errorf("text %q, removed is %v", got, removed)
			}
		})
	}
}

// Words that no line ends between go to the next line together, and what comes after them stands
// after them there.
func TestHTMLPlacesWhatIsBehindWordsOnOneLine(t *testing.T) {
	const way = `<span style="white-space:nowrap">is on its way to your home</span>`
	const order = "Your order " + way + " "
	button := func(style string) string {
		return `<a href="#" style="display:inline-block;` + style + `">MARKER</a>`
	}
	for name, in := range map[string]string{
		"button":                       order + button(""),
		"button with room around it":   order + button("padding:4px 12px"),
		"button on one line":           order + button("white-space:nowrap"),
		"button in small letters":      order + button("font-size:11px;line-height:1;padding:3px 8px"),
		"button behind bold text":      `Your order <span style="white-space:nowrap">is <b>on its</b> way to your home</span> ` + button(""),
		"button without a space first": `Your order <span style="white-space:nowrap">is on its way</span><span style="white-space:nowrap"> to your home</span>` + button("white-space:nowrap"),
	} {
		checkBoxes(t, false, []boxCase{{name, card(letters+"width:200px;height:40px", in)}})
		checkBoxes(t, true, []boxCase{{name + " in a high card", card(letters+"width:200px;height:80px", in)}})
	}
}

func TestHTMLReadsManyBoxesInRowsThatWrap(t *testing.T) {
	const depth = 90
	row := `<div style="display:flex;` + tags + `">`
	for name, in := range map[string]string{
		"one row":                row + strings.Repeat("<div>one two</div>", 6000) + "</div>",
		"one row that is shared": row + strings.Repeat(`<div style="flex:1">one two</div>`, 6000) + "</div>",
		"text between boxes":     row + strings.Repeat("<div>box</div> and text ", 3000) + "</div>",
		"rows in rows":           strings.Repeat(row+`<div style="flex:1">a</div><div>b `, depth) + strings.Repeat("word ", 20000),
	} {
		if text, _ := timed(t, "<p>before</p>"+card("width:300px;height:9000px", in)); !strings.Contains(text, "before") {
			t.Errorf("%s: the text before the card is missing", name)
		}
	}
}

// A table that keeps the width of its words does not get narrower in a row, so the end of its line
// is past the edge.
func TestHTMLReadsTheLineOfATableInARow(t *testing.T) {
	in := func(wide, style, before, table string) string {
		return card("font:16px/20px Arial;width:"+wide, flexRow(style, before+`<table style="`+table+`"><tr><td>Your order is packed and on its way to your home today MARKER</td></tr></table>`))
	}
	for _, table := range []string{"flex:none", "flex:0 0 auto", "flex-shrink:0"} {
		checkBoxes(t, false, []boxCase{
			{table + ", row that wraps", in("300px", "flex-wrap:wrap", "Hello ", table)},
			{table + ", alone in a row that wraps", in("300px", "flex-wrap:wrap", "", table)},
			{table + ", alone in a row", in("300px", "", "", table)},
		})
		checkBoxes(t, true, []boxCase{
			{table + ", row that wraps, with room", in("640px", "flex-wrap:wrap", "Hello ", table)},
			{table + ", alone in a row, with room", in("640px", "", "", table)},
		})
	}
	checkBoxes(t, true, []boxCase{{"table that gets narrower", in("300px", "", "", "")}})
}
