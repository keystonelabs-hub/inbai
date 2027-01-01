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

// A line can end after a picture, so a price that stays on one line goes to the next line when it
// has no room beside the picture.
func TestHTMLPlacesAPriceOnTheLineAfterAPicture(t *testing.T) {
	const (
		picture = `<img src="a.png" width="150" height="40">`
		price   = `<b style="white-space:nowrap">12 299 MARKER</b>`
	)
	for name, in := range map[string]string{
		"price":                     picture + price,
		"space before the price":    picture + " " + price,
		"picture in a link":         `<a href="#">` + picture + `</a>` + price,
		"price in two parts":        picture + `<b style="white-space:nowrap">12 299</b><i style="white-space:nowrap"> MARKER</i>`,
		"bold part in the price":    picture + `<span style="white-space:nowrap">Now <b>12 299 MARKER</b></span>`,
		"small picture before it":   picture + `<span style="white-space:nowrap"><img src="b.png" width="10" height="10">12 299 MARKER</span>`,
		"narrow spaces in it":       picture + "<nobr>12\u202F299\u202FMARKER</nobr>",
		"price in a paragraph":      `<p style="margin:0;text-align:center">` + picture + price + `</p>`,
		"another picture at a side": `<img src="b.png" width="30" height="20" align="left">` + picture + price,
	} {
		checkBoxes(t, true, []boxCase{{name, card(letters+"width:200px;height:72px", in)}})
		checkBoxes(t, false, []boxCase{{name + " in a low box", card(letters+"width:200px;height:44px", in)}})
	}
	// The picture can go to the next line itself, and then the price is on the one below it.
	wide := func(height string) string {
		return card("font:14px/20px Verdana;width:180px;height:"+height, `Lamp <img src="a.png" width="160" height="20">`+price)
	}
	checkBoxes(t, true, []boxCase{{"picture on the second line", wide("72px")}})
	checkBoxes(t, false, []boxCase{{"picture on the second line in a low box", wide("40px")}})
	// Or both of them are there, and the price stands at the foot of the picture.
	foot := func(height string) string {
		return card("font:16px/24px Verdana;width:200px;height:"+height, `Blue cup and <img src="a.png" width="100" height="40"><b style="white-space:nowrap">$ MARKER</b>`)
	}
	checkBoxes(t, true, []boxCase{{"picture and price on the second line", foot("96px")}})
	checkBoxes(t, false, []boxCase{{"picture and price on the second line in a low box", foot("48px")}})
	two := func(height string) string {
		return card("font:14px/20px Verdana;width:340px;height:"+height, `Lamp <img src="a.png" width="140" height="60"> <img src="a.png" width="200" height="40"><b style="white-space:nowrap">$ MARKER</b>`)
	}
	checkBoxes(t, true, []boxCase{{"price after two pictures", two("150px")}})
	checkBoxes(t, false, []boxCase{{"price after two pictures in a low box", two("80px")}})
	// With a low picture that is no lower than the line itself.
	checkBoxes(t, true, []boxCase{{"picture and price at the end of the last line", card("font:16px/22px Arial;width:200px;height:44px",
		`<img src="a.png" width="40" height="10"> <b style="font-weight:normal;white-space:nowrap">with you by Friday</b> <img src="a.png" width="40" height="10"> <b style="font-weight:normal;white-space:nowrap">299 kr MARKER</b>`)}})
	one := func(in string) string { return card(letters+"width:200px;white-space:nowrap", in) }
	checkBoxes(t, false, []boxCase{
		{"picture and price on one line", one(picture + price)},
		{"picture in a link that wraps", one(`<a href="#" style="white-space:normal">` + picture + `</a>` + price)},
		{"picture in the same text", card(letters+"width:200px", `<span style="white-space:nowrap">`+picture+`12 299 MARKER</span>`)},
		{"price wider than the box", card(letters+"width:200px", picture+`<b style="white-space:nowrap">12 299 with the freight and the tax and the glass MARKER</b>`)},
	})
}

// A cell of a table can be wide enough for a picture and the price after it, so that the price is
// not on the next line. That goes for each cell with the nowrap attribute, and in a message
// without a doctype for one that has no width of its own.
func TestHTMLPlacesAPriceAfterAPictureInACell(t *testing.T) {
	const (
		picture = `<img src="a.png" width="150" height="40">`
		price   = `<b style="white-space:nowrap">12 299 MARKER</b>`
		both    = picture + price
		spaced  = picture + " " + price
		beside  = `<img src="a.png" width="180" height="40" align="left">` + "12\u202F299\u202FMARKER"
	)
	cell := func(attrs, in string) string {
		return `<table cellspacing="0" cellpadding="0"><tr><td` + attrs + `>` + in + `</td></tr></table>`
	}
	for _, c := range []struct {
		name, in string
		old, now bool // whether the price is seen in a message without a doctype, and in one with it
	}{
		{"cell", cell("", both), false, true},
		{"link in a cell", cell("", `<a href="#">`+both+`</a>`), false, true},
		{"cell with a width of 0", cell(` width="0"`, both), false, true},
		{"cell with a width of 0 percent", cell(` width="0%"`, both), false, true},
		{"cell with a width of 0, table with a width", strings.Replace(cell(` width="0"`, both), "<table", `<table width="200"`, 1), false, true},
		{"cell in a row with a width, table with a width", strings.Replace(cell("", both), "><tr", ` width="200"><tr style="width:0"`, 1), false, true},
		{"box like a table", tag("display:table", both), false, true},
		{"box like a row", tag("display:table-row", both), false, true},
		{"box like rows", tag("display:table-row-group", both), false, true},
		{"cell with the attribute", cell(" nowrap", both), false, false},
		{"cell with the attribute, space", cell(" nowrap", spaced), false, false},
		{"cell with the attribute, box in it", cell(" nowrap", tag("", both)), false, false},
		{"cell with the attribute, table with a width", strings.Replace(cell(" nowrap", both), "<table", `<table width="200"`, 1), false, false},
		{"heading with the attribute", strings.ReplaceAll(cell(" nowrap", both), "td", "th"), false, false},
		{"cell with the attribute, picture at the side", cell(" nowrap", beside), false, false},
		{"cell with the attribute whose lines end", cell(` nowrap width="200" style="white-space:normal"`, both), true, true},
		{"cell with the attribute, box whose lines end", cell(" nowrap", tag("white-space:normal", both)), true, true},
		{"space in a cell", cell("", spaced), true, true},
		{"cell with a width", cell(` width="200"`, both), true, true},
		{"cell with a part of the width", cell(` width="100%"`, both), true, true},
		{"cell at the side", cell(` style="float:left"`, both), true, true},
		{"box in a cell", cell("", tag("", both)), true, true},
		{"picture at the side in a cell", cell("", beside), true, true},
		{"after a cell", cell("", "Lamp") + both, true, true},
		{"after a cell with the attribute", cell(" nowrap", "Lamp") + both, true, true},
	} {
		for doctype, want := range map[string]bool{"": c.old, "<!DOCTYPE html>": c.now} {
			text, removed := HTML(doctype + "<p>start</p>" + card(letters+"width:200px", c.in))
			if strings.Contains(text, "MARKER") != want || !want && !removed || !strings.Contains(text, "start") {
				t.Errorf("%s, %q: HTML = %q, %v; want MARKER shown: %v", c.name, doctype, text, removed, want)
			}
		}
	}
}
