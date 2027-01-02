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
		{"far from the side, on a link in a row", cutCard("", `<div style="display:flex;justify-content:flex-end"><a href="#" style="position:relative">Coat and scarf<b style="position:absolute;top:0;right:190px;white-space:nowrap">MARKER</b></a></div>`)},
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

// A box at the right stands at the end of its parent, which can be less wide than the card.
func TestHTMLReadsABoxAtTheEndOfItsParent(t *testing.T) {
	page := func(parent, label string) string {
		box := `<div style="position:relative;width:fit-content;margin-left:auto"><img src="coat.png" width="100" height="40"><b style="position:absolute;top:0;white-space:nowrap;` + label + `">MARKER</b></div>`
		return `<div style="position:relative;max-width:300px;margin:0 auto;overflow:hidden;font-family:Arial">` + strings.Replace(parent, "%s", box, 1) + `</div>`
	}
	const (
		float  = `<div style="float:left">%s</div>`
		link   = `<div style="display:inline-block">%s</div>`
		wide   = `<table width="100%" cellpadding="0" cellspacing="0"><tr><td>%s</td></tr></table>`
		narrow = `<table cellpadding="0" cellspacing="0"><tr><td>%s</td></tr></table>`
		photo  = `<table width="100%" cellpadding="0" cellspacing="0"><tr><td><img src="photo.png" width="380" height="20"></td></tr><tr><td>%s</td></tr></table>`
		padded = `<table width="100%" cellpadding="10" cellspacing="0"><tr><td>%s</td></tr></table>`
		nested = `<div style="display:flex;justify-content:flex-end"><div>%s</div></div>`
		rtl    = `<div dir="rtl" style="display:flex"><div>%s</div></div>`
	)
	checkBoxes(t, true, []boxCase{
		{"float", page(float, "left:100px")},
		{"link", page(link, "left:100px")},
		{"table", page(narrow, "left:100px")},
		{"table with all of the width", page(wide, "right:160px")},
		{"table with padding", page(padded, "right:160px")},
		{"at the right twice", page(nested, "right:160px")},
	})
	checkBoxes(t, false, []boxCase{
		{"table with all of the width, further", page(wide, "left:100px")},
		{"table with padding, further", page(padded, "left:120px")},
		{"at the right twice, further", page(nested, "left:100px")},
		{"from right to left, further", page(rtl, "left:100px")},
	})
	checkFlag(t, true, []boxCase{
		{"before a float", page(float, "right:160px")},
		{"before a link", page(link, "right:160px")},
		{"before a table", page(narrow, "right:160px")},
		{"table with a wide photo", page(photo, "right:60px")},
		{"table with a wide photo, further", page(photo, "left:20px")},
	})
}

func TestHTMLReadsABoxInRoomThatIsNotKnown(t *testing.T) {
	page := func(s string) string {
		return `<div style="position:relative;max-width:300px;margin:0 auto;overflow:hidden;font-family:Arial">` + s + `</div>`
	}
	box := func(style, width, label string) string {
		return `<div style="position:relative;` + style + `"><img src="coat.png" width="` + width + `" height="40"><b style="position:absolute;top:0;white-space:nowrap;` + label + `">MARKER</b></div>`
	}
	const (
		two    = `<table width="100%" cellpadding="0" cellspacing="0"><tr>`
		photo  = `<td><img src="photo.png" width="220" height="20"></td>`
		price  = `<div style="float:right">A warm coat</div>`
		root   = price + `<div style="display:flow-root">`
		end    = `width:fit-content;margin-left:auto`
		narrow = `<table width="200" align="right" cellpadding="0" cellspacing="0"><tr><td><img src="photo.png" width="280" height="20"></td></tr><tr><td>`
	)
	tags := func(by string) string {
		return page(two + `<td align="right"><table cellpadding="0" cellspacing="0"><tr><td><span style="display:inline-block;transform:translateX(` + by + `)">MARKER</span></td></tr></table></td></tr></table>`)
	}
	rows := func(label string) string {
		return page(`<table width="100%" cellpadding="0" cellspacing="0"><tr><td rowspan="3">Coat</td></tr><tr><td rowspan="2">` + box("float:right", "40", label) + `</td></tr><tr><td><img src="photo.png" width="120" height="20"></td></tr></table>`)
	}
	row := func(style, item, inner string) string {
		return page(`<div style="text-align:right"><div style="display:inline-flex;` + style + `"><div style="` + item + `">` + inner + `</div></div></div>`)
	}
	coat := func(by string) string {
		return `<div style="display:inline-block"><div style="transform:translateX(` + by + `)">Coat in MARKER</div></div>`
	}
	checkBoxes(t, true, []boxCase{
		{"row with one box", row("", "", coat("16px"))},
		{"table in a cell at the right", tags("12px")},
		{"between cells of other rows", rows("left:80px")},
	})
	checkBoxes(t, false, []boxCase{
		{"row with one box, further", row("", "", coat("60px"))},
		{"table in a cell at the right, further", tags("90px")},
		{"between cells of other rows, further", rows("right:150px")},
		{"table with much padding, further", page(`<table width="100%" cellpadding="40" cellspacing="0"><tr><td>` + box(end, "100", "left:140px") + `</td></tr><tr>` + photo + `</tr></table>`)},
		{"before another cell", page(two + `<td>` + box("float:right", "100", "right:200px") + `</td><td width="90">Coat</td></tr></table>`)},
		{"beside a float, further", page(price + `<div style="text-align:right">` + box("display:inline-block", "40", "right:190px") + `</div>`)},
		{"beside a float in a part of its own, further", page(root + box("float:right", "40", "right:190px") + `</div>`)},
	})
	checkFlag(t, false, []boxCase{
		{"row with one box", row("", "", coat("8px"))},
		{"row with a greatest width", page(`<div style="text-align:center"><div style="display:inline-flex;max-width:80px"><div style="min-width:160px">` + box("float:right", "100", "left:60px") + `</div></div></div>`)},
		{"table beside a float with room for it", page(price + `<table width="100%" cellpadding="0" cellspacing="0"><tr><td>` + box(end, "100", "left:60px") + `</td></tr></table>`)},
		{"from right to left", page(`<div dir="rtl">` + box("float:right", "60", "right:10px") + `</div>`)},
		{"a number at the end of a long line, from right to left", page(`<div dir="rtl" style="font-size:20px">Your order with the warm coat in blue comes to your door today at 10</div>`)},
	})
	checkFlag(t, true, []boxCase{
		{"beside another cell", page(two + `<td>` + box("float:right", "100", "left:100px") + `</td><td width="90">Coat</td></tr></table>`)},
		{"after another cell", page(two + `<td width="90">Coat</td><td>` + box("float:right", "100", "left:100px") + `</td></tr></table>`)},
		{"line with less room at its end", page(two + `<td>Coat</td><td align="right"><div style="display:inline-block"><span style="margin-right:-300px">A warm coat in blue</span></div></td></tr></table>`)},
		{"a number that is drawn last, from right to left", page(`<div dir="rtl"><div style="position:relative;float:right"><img src="coat.png" width="60" height="40"><b style="position:absolute;top:0;white-space:nowrap;right:-20px">25 EUR</b></div></div>`)},
		{"in the middle", page(`<div style="width:fit-content;margin:0 auto"><p style="margin:0">WARM COATS MADE</p><div style="position:relative;float:right"><img src="coat.png" width="40" height="40"><b style="position:absolute;top:0;white-space:nowrap;right:190px">29 euro</b></div></div>`)},
		{"narrow table with a wide photo", page(narrow + box(end, "100", "left:20px") + `</td></tr></table>`)},
		{"in a float with a wide photo", page(`<div style="float:left">` + box("float:right", "100", "left:160px") + `<img src="photo.png" width="300" height="9"></div>`)},
		{"table beside a float", page(price + `<div>` + box("display:table;margin-left:auto", "40", "left:60px") + `</div>`)},
		{"beside a float", page(root + box("float:right", "40", "left:140px") + `</div>`)},
	})
}

// A label with a least width that is a share of the box it counts from starts further to the left
// than its text is wide. On a narrow screen that can be before the side of the card.
func TestHTMLReadsALabelWithALeastWidth(t *testing.T) {
	const (
		middle = `<div style="display:flex;flex-direction:column;align-items:center">%s</div>`
		line   = `<div style="text-align:center">%s</div>`
		end    = `<div style="display:flex;justify-content:flex-end">%s</div>`
		table  = `<div style="display:table;margin-left:auto"><div>%s</div></div>`
	)
	page := func(around, style, label string) string {
		box := `<div style="position:relative;padding-bottom:40px;` + style + `">Lamp on sale<div style="position:absolute;top:20px;` + label + `"><i>MARKER</i></div></div>`
		return `<div style="overflow:hidden;max-width:600px;margin:0 auto;font:16px Arial">` + strings.Replace(around, "%s", box, 1) + `</div>`
	}
	checkBoxes(t, true, []boxCase{
		{"on a link in the middle", page(line, "display:inline-block;padding-left:80px", "right:20px;min-width:50%")},
		{"at the right", page(end, "padding-left:80px", "right:20px;width:40px;min-width:120px")},
	})
	checkFlag(t, false, []boxCase{
		{"on a link in the middle", page(line, "display:inline-block;padding-left:80px", "right:20px;min-width:50%")},
		{"at the right", page(end, "padding-left:80px", "right:20px;width:40px;min-width:120px")},
	})
	checkFlag(t, true, []boxCase{
		{"in the middle", page(middle, "padding-left:0", "right:192px;min-width:100%")},
		{"on a link in the middle", page(line, "display:inline-block;padding-left:80px", "right:210px;min-width:50%")},
		{"with a margin", page(line, "display:inline-block;padding-left:80px", "right:230px;margin-right:10%")},
		{"at the right", page(end, "padding-left:80px", "right:280px;min-width:100%")},
		{"at the right, with a width", page(end, "", "right:280px;width:40px;min-width:120px")},
		{"in a table at the right, with a width", page(table, "", "right:280px;width:40px;min-width:120px")},
	})
}

// When a label is cut off on one screen and not on another, the words beside it are kept and a mark
// stands where the label was.
func TestHTMLMarksWhereALabelWasCutOff(t *testing.T) {
	const label = `<b style="position:absolute;top:0;right:-12px">`
	card := func(in string) string {
		return `<!doctype html><div style="overflow:hidden;max-width:600px;margin:0 auto"><p>Hello</p>` + in + `<p>Thanks</p></div>`
	}
	table := func(in string) string {
		return card(`<table align="right"><tr><td style="position:relative">` + in + `</td></tr></table>`)
	}
	for _, c := range []struct{ name, src, want string }{
		{"at the end", table("Cart " + label + "3</b>"), "Hello\n\nCart […]\n\nThanks"},
		{"in the middle", table("Winter offer " + label + "new</b> Small account"), "Hello\n\nWinter offer […] Small account\n\nThanks"},
		{"a word that matters", table("Do " + label + "not</b> pay Bob"), "Hello\n\nDo […] pay Bob\n\nThanks"},
		{"beside other text", card(`<div style="display:flex"><div>Shop</div><div style="margin-left:auto;position:relative">Cart ` + label + `3</b></div></div>`), "Hello\n\nShop\nCart […]\n\nThanks"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got, removed := HTML(c.src); got != c.want || !removed {
				t.Errorf("HTML = %q, %v; want %q and true", got, removed, c.want)
			}
		})
	}
}

func TestGapIn(t *testing.T) {
	for _, c := range []struct {
		short, long string
		want        int
	}{
		{"pay Bob", "do not pay Bob", 1},
		{"do pay Bob", "do not pay Bob", 4},
		{"do pay", "do pay Bob", 7},
		{"å pay", "å not pay", 4},
		{"a bcd", "a xbcd", 0}, // a part of a word
		{"do", "done it", 0},
		{"do pay Bob", "do not ever say Bob", 0},
		{"pay Bob", "pay Bob", 0},
		{"pay Bob now", "pay Bob", 0},
		{"", "pay Bob", 0},
	} {
		if got := gapIn(c.short, c.long); got != c.want {
			t.Errorf("gapIn(%q, %q) = %d, want %d", c.short, c.long, got, c.want)
		}
	}
}

// Text on one line can be longer than the box at the right side that it stands in, and goes on past the
// side of the card.
func TestHTMLReadsALongLineInANarrowBoxAtTheRight(t *testing.T) {
	page := func(around, size, end string) string {
		return `<div style="overflow:hidden;max-width:600px;margin:0 auto;font:16px Arial">` +
			strings.Replace(around, "%s", `<div style="`+size+`;white-space:nowrap">Cart total for your order of Monday `+end+`</div>`, 1) + `</div>`
	}
	var out, in []boxCase
	for _, b := range []struct{ name, src string }{
		{"row", `<div style="display:flex;justify-content:flex-end">%s</div>`},
		{"row of two", `<div style="display:flex;justify-content:space-between"><div>Shop</div>%s</div>`},
		{"grid", `<div style="display:grid;justify-items:end">%s</div>`},
		{"column", `<div style="display:flex;flex-direction:column;align-items:flex-end">%s</div>`},
	} {
		for _, size := range []string{"width:60px", "max-width:60px"} {
			out = append(out, boxCase{b.name + " " + size, page(b.src, size, "MARKER")})
		}
		in = append(in, boxCase{b.name, page(b.src, "width:330px", "MARKER")})
	}
	checkBoxes(t, false, out)
	checkBoxes(t, true, in)
}

// In a box that is read from right to left an indent below 0 moves the first line out at the right side.
func TestHTMLReadsAnIndentFromRightToLeft(t *testing.T) {
	page := func(box, more string) string {
		return cutCard("", `<div dir="rtl"><div style="`+box+`">MARKER`+more+`</div></div>`)
	}
	var out, in []boxCase
	for _, more := range []string{"", `<span style="left:1px"> </span>`, `<i style="position:absolute;left:9px"></i>`} {
		out = append(out, boxCase{"float " + more, page("float:right;text-indent:-90px", more)},
			boxCase{"width " + more, page("width:100px;text-indent:-90px", more)})
		in = append(in, boxCase{"float " + more, page("float:right;text-indent:-4px", more)})
	}
	checkBoxes(t, false, out)
	checkBoxes(t, true, in)
}

// A small move to the left adds up with a margin.
func TestHTMLAddsUpAMoveToTheLeftAndAMargin(t *testing.T) {
	page := func(box, style string) string {
		return cutCard("", `<div style="`+box+`"><b style="position:relative;`+style+`">MARKER</b></div>`)
	}
	checkBoxes(t, false, []boxCase{
		{"at the right", page("float:right;width:200px", "left:-90px;margin-left:-90px")},
		{"from the right side", page("float:right;width:200px", "right:90px;margin-left:-90px")},
		{"at the left", page("padding-left:20px", "left:-90px")},
		{"in another one", cutCard("", `<div><b style="position:relative;left:-60px"><i style="position:relative;left:-60px">MARKER</i></b></div>`)},
	})
	checkWhole(t, []boxCase{
		{"at the right", page("float:right;width:200px", "left:-90px")},
		{"and back", cutCard("", `<div><b style="position:relative;left:-60px"><i style="position:relative;left:60px">MARKER</i></b></div>`)},
		{"at the left", page("padding-left:100px", "left:-90px")},
	})
}

// Where text from right to left stands when the spaces beside it are wider than its box is not worked
// out, and neither is where a length that is not in px moves it, so the flag is set.
func TestHTMLFlagsTextItCannotPlace(t *testing.T) {
	checkFlagged(t, []boxCase{
		{"padding", cutCard("", `<div dir="rtl"><div style="padding-right:310px">MARKER</div></div>`)},
		{"margin", cutCard("", `<div dir="rtl"><b style="margin-right:-90px">MARKER</b></div>`)},
		{"from the left", cutCard("", `<div dir="rtl"><b style="position:relative;left:90%">MARKER</b></div>`)},
	})
	checkWhole(t, []boxCase{
		{"padding", cutCard("", `<div dir="rtl"><div style="padding-right:100px">MARKER</div></div>`)},
		{"margin", cutCard("", `<div dir="rtl"><b style="margin-right:-4px">MARKER</b></div>`)},
	})
}

// A margin below 0 makes a line, or the box around a row, shorter, so what stands at the right side goes
// further to the right.
func TestHTMLFlagsAMarginThatPullsTextPastTheRightSide(t *testing.T) {
	line := func(style string) string {
		return cutCard("", `<div style="text-align:right"><div style="display:inline-block;width:80px"><b style="`+style+`">MARKER</b> Cup</div></div>`)
	}
	row := func(around, style string) string {
		return cutCard("", strings.Replace(around, "%s", `MARKER<b style="`+style+`">Cup</b>`, 1))
	}
	const (
		float = `<div style="float:right;display:flex">%s</div>`
		end   = `<div style="display:flex;justify-content:flex-end"><div style="display:flex">%s</div></div>`
		text  = `<div style="text-align:right"><div style="display:inline-flex">%s</div></div>`
	)
	checkFlagged(t, []boxCase{
		{"line", line("margin-right:-120px")},
		{"float", row(float, "margin-left:-120px")},
		{"end of a row", row(end, "margin-left:-120px")},
		{"text", row(text, "margin-left:-120px")},
		{"from right to left", cutCard("", `<div dir="rtl"><div style="display:inline-flex"><b style="margin-left:-90px">MARKER</b><span>Cup</span></div></div>`)},
	})
	checkWhole(t, []boxCase{
		{"line", line("margin-right:-2px")},
		{"float", row(float, "margin-left:-8px")},
		{"end of a row", row(end, "margin-left:-8px")},
		{"text", row(text, "margin-left:-8px")},
	})
}

// What stands behind a box on its line moves the box to the left, and the label on it goes along.
func TestHTMLReadsALabelOnABoxWithMoreOnItsLine(t *testing.T) {
	page := func(align, left, around string) string {
		box := `<span style="display:inline-block;position:relative">Cup<b style="position:absolute;top:0;white-space:nowrap;left:` + left + `">MARKER</b></span>`
		return cutCard("", `<div style="text-align:`+align+`">`+strings.Replace(around, "%s", box, 1)+`</div>`)
	}
	const more = `Thank you, and see you again soon`
	var out, in []boxCase
	for _, b := range []struct{ name, around string }{
		{"text", `%s ` + more},
		{"text in an element", `<span>%s</span> ` + more},
		{"link", `<i>%s</i> <!-- --><a href="https://shop.example">` + more + `</a>`},
		{"picture", `%s<img src="a.png" width="262" height="18">`},
		{"box", `%s <span style="display:inline-block;width:258px">Tea</span>`},
		{"float", `%s<span style="float:right;width:258px">Tea</span>`},
		{"padding", `<span style="padding-right:262px">%s</span>`},
	} {
		out = append(out, boxCase{b.name, page("right", "-85px", b.around)}, boxCase{b.name + " in the middle", page("center", "-140px", b.around)})
		in = append(in, boxCase{b.name, page("right", "0", b.around)})
	}
	for _, b := range []struct{ name, around string }{
		{"nothing", `%s`},
		{"line end", `%s<br>` + more},
		{"block", `%s<div>` + more + `</div>`},
		{"text before it", `Tea %s`},
	} {
		in = append(in, boxCase{b.name, page("right", "-85px", b.around)})
	}
	checkBoxes(t, false, out)
	checkWhole(t, in)
	checkBoxes(t, true, []boxCase{{"not shown", page("right", "-85px", `%s<span style="display:none">`+more+`</span>`)}})
}

// The box behind one with a label stands where it did.
func TestHTMLReadsABoxBehindOneWithALabel(t *testing.T) {
	var in []boxCase
	for _, align := range []string{"right", "center"} {
		for _, left := range []string{"-40px", "0", "60px"} {
			in = append(in, boxCase{align + " " + left, cutCard("", `<div style="text-align:`+align+`"><span style="display:inline-block;position:relative">Cup`+
				`<b style="position:absolute;top:0;left:`+left+`">new</b></span> <span style="display:inline-block;width:220px">MARKER</span></div>`)})
		}
	}
	checkBoxes(t, true, in)
}

// What stands behind a box can keep it further to the left, and a label at its right side in view, which
// is not worked out. From right to left it does not move the first box of a line.
func TestHTMLKeepsALabelThatMoreOnTheLineCanHoldInView(t *testing.T) {
	page := func(dir, style, more string) string {
		return cutCard("", `<div dir="`+dir+`" style="text-align:right"><span dir="ltr" style="display:inline-block;position:relative">Receipt`+
			`<b style="position:absolute;top:0;white-space:nowrap;`+style+`">MARKER</b></span>`+more+`</div>`)
	}
	const more = ` Thank you, and see you soon`
	checkBoxes(t, true, []boxCase{
		{"text", page("ltr", "left:60px", more)},
		{"from the right side", page("ltr", "right:-90px", more)},
		{"picture", page("ltr", "left:60px", `<img src="a.png" width="200" height="18">`)},
	})
	checkWhole(t, []boxCase{{"from right to left", page("rtl", "left:-85px", more)}})
	checkBoxes(t, false, []boxCase{
		{"nothing", page("ltr", "left:60px", "")},
		{"from right to left", page("rtl", "left:60px", more)},
		{"a label in another box", cutCard("", `<div style="text-align:right"><span style="display:inline-flex"><span style="position:relative">Cup`+
			`<b style="position:absolute;top:0;right:60px">MARKER</b></span></span> Thank you, and we hope to see you</div>`)},
	})
}

// A box that is not the first of its row can start further to the right than it is read, so a small
// move to the left does not leave its text out.
func TestHTMLKeepsAMoveToTheLeftInALaterBox(t *testing.T) {
	const b, far = `<b style="position:relative;left:-60px">MARKER</b>`, `<b style="position:relative;left:-90px">MARKER</b>`
	checkBoxes(t, true, []boxCase{
		{"cell", cutCard("", `<table width="300"><tr><td width="50%">Cup</td><td>`+b+`</td></tr></table>`)},
		{"row", cutCard("", `<div style="display:flex"><div style="flex:1">Cup</div><div style="flex:1">`+b+`</div></div>`)},
		{"grid", cutCard("", `<div style="display:grid;grid-template-columns:1fr 1fr"><div>Cup</div><div>`+b+`</div></div>`)},
		{"from the right", cutCard("", `<div style="position:absolute;right:0;width:150px">`+b+`</div>`)},
	})
	checkBoxes(t, false, []boxCase{
		{"first cell", cutCard("", `<table width="300"><tr><td width="50%">`+far+`</td><td>Cup</td></tr></table>`)},
		{"first of a row", cutCard("", `<div style="display:flex"><div style="flex:1">`+far+`</div><div style="flex:1">Cup</div></div>`)},
	})
}

// Small margins do not add up over lines, and a move by a share of 0 is none.
func TestHTMLDoesNotFlagSmallMarginsOnManyLines(t *testing.T) {
	lines := strings.Repeat(`<span style="margin-right:-4px">Cup</span><br>`, 20)
	checkWhole(t, []boxCase{
		{"lines", cutCard("", `<div style="text-align:right">`+lines+`MARKER</div>`)},
		{"0%", cutCard("", `<b style="position:relative;left:0%">MARKER</b>`)},
	})
}

// Text that only can go from right to left does not say that a box stands at the right side: dir="auto"
// goes by the first letter in it.
func TestHTMLReadsABoxInTextThatGoesEitherWay(t *testing.T) {
	const line, block = `<span style="display:inline-block;position:relative">%s</span>`, `<div style="position:relative;width:120px">%s</div>`
	page := func(around, box, style string) string {
		label := `Receipt<b style="position:absolute;top:0;white-space:nowrap;` + style + `">MARKER</b>`
		return cutCard("", strings.Replace(around, "%s", strings.Replace(box, "%s", label, 1), 1))
	}
	var out, in []boxCase
	for _, d := range []struct{ name, around string }{
		{"auto", `<div dir="auto">%s</div>`},
		{"auto in a mail", `<div dir="ltr"><div dir="auto">%s<div dir="auto">Kind regards</div></div></div>`},
		{"auto from right to left", `<div dir="rtl"><div dir="auto">%s</div></div>`},
		{"bdi", `<div dir="rtl"><bdi style="display:block">%s</bdi></div>`},
	} {
		for _, b := range []struct{ name, box string }{{"line", line}, {"block", block}} {
			name := d.name + ", " + b.name
			out = append(out, boxCase{name, page(d.around, b.box, "left:-90px")}, boxCase{name + ", margin", page(d.around, b.box, "left:0;margin-left:-90px")})
			in = append(in, boxCase{name, page(d.around, b.box, "left:60px")})
		}
	}
	const other = `<p>&#1513;&#1500;&#1493;&#1501;</p>`
	out = append(out, boxCase{"other letters, line", page(`<div dir="auto">%s`+other+`</div>`, line, "left:-90px")},
		boxCase{"other letters, block", page(`<div dir="auto">%s`+other+`</div>`, block, "left:-90px")},
		boxCase{"plain text", page(`<div dir="rtl" style="unicode-bidi:plaintext">%s</div>`, line, "left:-90px")},
		boxCase{"a part of the line, line", page(`<div dir="auto"><span dir="rtl">%s</span>`+other+`</div>`, line, "left:-90px")},
		boxCase{"a part of the line, block", page(`<div dir="auto"><span dir="rtl">%s</span>`+other+`</div>`, block, "left:-90px")},
		boxCase{"bdi in the line", page(`<div dir="auto"><bdi dir="rtl">%s</bdi>`+other+`</div>`, line, "left:-90px")})
	checkBoxes(t, false, out)
	checkWhole(t, in)
	checkWhole(t, []boxCase{{"from right to left", page(`<div dir="rtl">%s</div>`, line, "left:-90px")}})
}

// How wide a label is can be unknown. With more behind its box, where it ends is not where it starts.
func TestHTMLKeepsALineWithALabelAtItsCorner(t *testing.T) {
	page := func(right string) string {
		return `<div style="overflow:hidden;max-width:600px;font:14px/20px Arial"><p>Dear Anna</p><div style="text-align:right"><span style="display:inline-flex;position:relative">Cart` +
			`<b style="position:absolute;top:-4px;right:` + right + `">new</b></span> <a href="https://shop.example">MARKER</a></div><p>Thank you</p></div>`
	}
	checkBoxes(t, true, []boxCase{{"4", page("-4px")}, {"8", page("-8px")}})
}

// A part of a line at the right that moves to the left takes the end of the line with it, so the text
// before it stands further to the right.
func TestHTMLReadsAMoveInALineAtTheRight(t *testing.T) {
	page := func(around, parts string) string {
		return `<div style="overflow:hidden;width:600px;font:14px/20px Arial">` + strings.Replace(around, "%s",
			`<div style="display:inline-block;width:300px">Your order number is MARKER `+parts+`</div>`, 1) + `</div>`
	}
	part := func(display, move, text string) string {
		return `<b style="display:` + display + `;margin-left:` + move + `">` + text + `</b>`
	}
	all := []string{"inline", "inline-block", "inline-table", "inline-flex"}
	for _, d := range []struct {
		name, around string
		displays     []string
	}{
		{"cell", `<table width="100%" cellpadding="0"><tr><td align="right">%s</td></tr></table>`, all},
		{"text at the right", `<div style="text-align:right">%s</div>`, all},
		{"from right to left", `<div dir="rtl">%s</div>`, all[:1]},
	} {
		for _, display := range d.displays {
			name := d.name + ", " + display
			checkFlagged(t, []boxCase{{name, page(d.around, part(display, "-290px", "Hi"))},
				{name + ", many moves", page(d.around, strings.Repeat(part(display, "-16px", ""), 18)+"Hi")}})
			checkWhole(t, []boxCase{{name + ", no move", page(d.around, part(display, "0", "Hi"))},
				{name + ", small move", page(d.around, part(display, "-12px", "Hi"))},
				{name + ", a move on each line", page(d.around, strings.Repeat(part(display, "-12px", "Hi")+"<br>", 8))}})
		}
	}
	// The first thing in the line counts as well.
	start := func(around, before, after string) string {
		return `<div style="overflow:hidden;width:600px;font:14px/20px Arial">` + strings.Replace(around, "%s",
			`<div style="width:300px">`+part("inline-block", before, "")+`Your order number is MARKER`+part("inline-block", after, "")+`</div>`, 1) + `</div>`
	}
	const cell, rtl = `<table width="100%" cellpadding="0"><tr><td align="right">%s</td></tr></table>`, `<div dir="rtl">%s</div>`
	checkFlagged(t, []boxCase{{"at the start, from right to left", start(rtl, "-290px", "0")}, {"at the start and the end, cell", start(cell, "-290px", "-600px")}})
	checkWhole(t, []boxCase{{"small move at the start, from right to left", start(rtl, "-12px", "0")}, {"small move at the start, cell", start(cell, "-12px", "0")}})
	checkFlagged(t, []boxCase{{"centre", page(`<div style="text-align:center;white-space:nowrap">%s</div>`, part("inline", "-590px", "Hi"))}})
}

// A box placed from the right side with no width of its own starts where its content does, so
// text moved further to the right leaves the card.
func TestHTMLReadsAMoveInABoxPlacedFromTheRight(t *testing.T) {
	card := func(outer, box, inner string) string {
		return `<div style="overflow:hidden;` + outer + `"><div style="position:relative;height:40px">Shop<div style="position:absolute;top:0;` + box + `">` + inner + `</div></div></div>`
	}
	var out, in []boxCase
	for _, right := range []string{"right:0", "right:10px"} {
		for _, m := range []struct{ name, moved, plain string }{
			{"relative left", `<div style="position:relative;left:180px">MARKER</div>`, `<div style="position:relative;left:0">MARKER</div>`},
			{"relative left negative", `<div style="position:relative;left:180px">MARKER</div>`, `<div style="position:relative;left:-10px">MARKER</div>`},
			{"relative right", `<div style="position:relative;right:-180px">MARKER</div>`, `<div style="position:relative;right:10px">MARKER</div>`},
			{"inline relative left", `<span style="position:relative;left:180px">MARKER</span>`, `<span style="position:relative;left:-10px">MARKER</span>`},
			{"relative left percent", `<div style="position:relative;left:100%">MARKER</div>`, `<div style="position:relative;left:-20%">MARKER</div>`},
			{"translateX", `<div style="transform:translateX(180px)">MARKER</div>`, `<div style="transform:translateX(-10px)">MARKER</div>`},
			{"translate", `<div style="translate:180px">MARKER</div>`, `<div style="translate:-10px">MARKER</div>`},
			{"inline-block translateX", `<span style="display:inline-block;transform:translateX(180px)">MARKER</span>`, `<span style="display:inline-block;transform:translateX(-10px)">MARKER</span>`},
			{"negative right margin", `<div style="margin-right:-180px">MARKER</div>`, `<div style="margin-right:-2px">MARKER</div>`},
			{"inline negative right margin", `<span style="margin-right:-180px">MARKER</span>`, `<span style="margin-right:-2px">MARKER</span>`},
			{"margin shift", `<div style="margin-left:180px;margin-right:-180px">MARKER</div>`, `<div>MARKER</div>`},
			{"nested absolute", `<div style="position:absolute;left:180px">MARKER</div>`, `<div>MARKER</div>`},
			{"sentence", `<div style="position:relative;left:180px">Order for blue coat MARKER</div>`, `<div>Order for blue coat MARKER</div>`},
			{"sentence margin", `<div style="margin-right:-260px">Order for blue coat MARKER</div>`, `<div>Order for blue coat MARKER</div>`},
		} {
			name := right + " " + m.name
			out = append(out, boxCase{name, card("width:300px", right, m.moved)})
			in = append(in, boxCase{name, card("width:300px", right, m.plain)})
		}
		out = append(out,
			boxCase{right + " own translateX", card("width:300px", right+";transform:translateX(180px)", `MARKER`)},
			boxCase{right + " own negative right margin", card("width:300px", right+";margin-right:-180px", `MARKER`)},
			boxCase{right + " padded", card("width:300px", right+";padding:0 10px;border:2px solid #000", `<div style="position:relative;left:180px">MARKER</div>`)},
			boxCase{right + " margins", card("width:300px", right+";margin-left:20px;margin-right:10px", `<div style="position:relative;left:180px">MARKER</div>`)},
			boxCase{right + " text-align right", card("width:300px", right+";text-align:right", `<div style="position:relative;left:180px">MARKER</div>`)},
			boxCase{right + " max-width", card("width:300px", right+";max-width:80px", `<div style="width:200px;text-align:right">MARKER</div>`)},
			boxCase{right + " max-width nowrap", card("width:300px", right+";max-width:80px;white-space:nowrap", `Order details for MARKER`)},
			boxCase{right + " max-content", card("width:300px", right+";width:max-content", `<div style="position:relative;left:180px">MARKER</div>`)},
			boxCase{right + " responsive card", card("max-width:600px;margin:0 auto", right, `<div style="position:relative;left:180px">MARKER</div>`)},
			boxCase{right + " responsive sentence", card("max-width:600px;margin:0 auto", right, `<div style="position:relative;left:320px">Order for a blue coat and warm scarf MARKER</div>`)},
			boxCase{right + " flex child", card("width:300px", right+";display:flex", `<div style="margin-right:-180px">MARKER</div>`)},
			boxCase{right + " style rule", `<style>.m{position:relative;left:180px}</style>` + card("width:300px", right, `<div class="m">MARKER</div>`)},
			boxCase{right + " fixed in transform", `<div style="overflow:hidden;width:300px;transform:translateX(0px)"><div style="height:40px">Shop<div style="position:fixed;top:0;` + right + `"><div style="position:relative;left:180px">MARKER</div></div></div></div>`},
		)
		in = append(in,
			boxCase{right + " own translateX", card("width:300px", right+";transform:translateX(-10px)", `MARKER`)},
			boxCase{right + " own negative right margin", card("width:300px", right+";margin-right:-2px", `MARKER`)},
			boxCase{right + " padded", card("width:300px", right+";padding:0 10px;border:2px solid #000", `<div style="position:relative;left:-10px">MARKER</div>`)},
			boxCase{right + " margins", card("width:300px", right+";margin-left:20px;margin-right:10px", `<div style="position:relative;left:-10px">MARKER</div>`)},
			boxCase{right + " text-align right", card("width:300px", right+";text-align:right", `<div style="position:relative;left:-10px">MARKER</div>`)},
			boxCase{right + " max-width", card("width:300px", right+";max-width:120px", `MARKER`)},
			boxCase{right + " max-content", card("width:300px", right+";width:max-content", `<div style="position:relative;left:-10px">MARKER</div>`)},
			boxCase{right + " responsive card", card("max-width:600px;margin:0 auto", right, `<div style="position:relative;left:-10px">MARKER</div>`)},
			boxCase{right + " responsive plain", card("max-width:600px;margin:0 auto", right, `<div>MARKER</div>`)},
			boxCase{right + " responsive sentence", card("max-width:600px;margin:0 auto", right, `<div>Order for a blue coat and warm scarf MARKER</div>`)},
			boxCase{right + " fixed in transform", `<div style="overflow:hidden;width:300px;transform:translateX(0px)"><div style="height:40px">Shop<div style="position:fixed;top:0;` + right + `"><div>MARKER</div></div></div></div>`},
		)
	}
	checkBoxes(t, false, out)
	checkWhole(t, in)

	// Where the width of the placed box or its container is not sure, the warning is set.
	flagged := []boxCase{
		{"fit-content relative", card("width:300px", "right:0;width:fit-content", `<div style="position:relative;left:180px">MARKER</div>`)},
		{"fit-content translateX", card("width:300px", "right:0;width:fit-content", `<div style="transform:translateX(180px)">MARKER</div>`)},
		{"fit-content margin", card("width:300px", "right:0;width:fit-content", `<div style="margin-right:-180px">MARKER</div>`)},
		{"fit-content inline margin", card("width:300px", "right:0;width:fit-content", `<span style="margin-right:-180px">MARKER</span>`)},
		{"fit-content width 100%", card("width:300px", "right:0;width:fit-content", `<div style="width:100%;position:relative;left:180px">MARKER</div>`)},
		{"min-content relative", card("width:300px", "right:0;width:min-content", `<div style="position:relative;left:180px">MARKER</div>`)},
		{"child width 100%", card("width:300px", "right:0", `<div style="width:100%;position:relative;left:180px">MARKER</div>`)},
		{"unsized image sibling", card("width:300px", "right:0", `<img src="a.png"><div style="position:relative;left:180px">MARKER</div>`)},
		{"in flex container", `<div style="overflow:hidden;width:300px"><div style="position:relative;display:flex;height:40px"><span>Shop</span><div style="position:absolute;right:0;top:0"><div style="position:relative;left:180px">MARKER</div></div></div></div>`},
		{"in table cell", `<div style="overflow:hidden;width:300px"><table width="300" cellpadding="0" cellspacing="0"><tr><td style="position:relative;height:40px">Confirmation<div style="position:absolute;right:0;top:0"><div style="position:relative;left:180px">MARKER</div></div></td></tr></table></div>`},
		{"in table cell sized", `<div style="overflow:hidden;width:300px"><table width="300" cellpadding="0" cellspacing="0"><tr><td width="300" style="position:relative;height:40px">Shop<div style="position:absolute;right:0;top:0"><div style="position:relative;left:180px">MARKER</div></div></td></tr></table></div>`},
		{"same box overflow and relative", `<div style="overflow:hidden;position:relative;width:300px;height:40px">Shop<div style="position:absolute;right:0;top:0"><div style="position:relative;left:180px">MARKER</div></div></div>`},
		{"overflow clip", `<div style="overflow:clip;width:300px"><div style="position:relative;height:40px">Shop<div style="position:absolute;right:0;top:0"><div style="position:relative;left:180px">MARKER</div></div></div></div>`},
		{"right percent", card("width:300px", "right:0%", `<div style="position:relative;left:180px">MARKER</div>`)},
		{"inset-inline-end", card("width:300px", "inset-inline-end:0", `<div style="position:relative;left:180px">MARKER</div>`)},
		{"bottom anchored", `<div style="overflow:hidden;width:300px"><div style="position:relative;height:40px">Shop<div style="position:absolute;right:0;bottom:0"><div style="position:relative;left:180px">MARKER</div></div></div></div>`},
		{"no vertical offset", `<div style="overflow:hidden;width:300px"><div style="position:relative;height:40px">Shop<div style="position:absolute;right:0"><div style="position:relative;left:180px">MARKER</div></div></div></div>`},
		{"nested moves", card("width:300px", "right:0", `<div style="position:relative;left:90px"><div style="position:relative;left:90px">MARKER</div></div>`)},
		{"mixed relative and translate", card("width:300px", "right:0", `<div style="position:relative;left:90px"><span style="display:inline-block;transform:translateX(90px)">MARKER</span></div>`)},
		{"small move at 12px", `<div style="overflow:hidden;width:300px;font:12px Arial"><div style="position:relative;height:40px">Shop<div style="position:absolute;right:0;top:0"><div style="position:relative;left:70px">MARKER</div></div></div></div>`},
		{"on float right", `<div style="overflow:hidden;width:300px"><div style="position:relative;float:right;height:40px">Shop details<div style="position:absolute;right:0;top:0"><div style="position:relative;left:180px">MARKER</div></div></div></div>`},
		{"rtl text-indent", card("width:300px", "right:0;direction:rtl;text-indent:-180px", `MARKER`)},
		{"table placed from right", `<div style="overflow:hidden;width:300px"><div style="position:relative;height:40px">Shop<table style="position:absolute;right:0;top:0" cellpadding="0" cellspacing="0"><tr><td><div style="position:relative;left:180px">MARKER</div></td></tr></table></div></div>`},
		{"full width card", card("width:100%", "right:0", `<div style="position:relative;left:180px">MARKER</div>`)},
		{"auto width card", card("", "right:0", `<div style="position:relative;left:180px">MARKER</div>`)},
	}
	checkFlag(t, true, flagged)
	checkWhole(t, []boxCase{
		{"fit-content plain", card("width:300px", "right:0;width:fit-content", `<div>MARKER</div>`)},
		{"fit-content left negative", card("width:300px", "right:0;width:fit-content", `<div style="width:100%;position:relative;left:-10px">MARKER</div>`)},
		{"child width 100% plain", card("width:300px", "right:0", `<div style="width:100%">MARKER</div>`)},
		{"in flex container plain", `<div style="overflow:hidden;width:300px"><div style="position:relative;display:flex;height:40px"><span>Shop</span><div style="position:absolute;right:0;top:0"><div>MARKER</div></div></div></div>`},
		{"in table cell plain", `<div style="overflow:hidden;width:300px"><table width="300" cellpadding="0" cellspacing="0"><tr><td style="position:relative;height:40px">Confirmation<div style="position:absolute;right:0;top:0"><div>MARKER</div></div></td></tr></table></div>`},
		{"in table cell sized plain", `<div style="overflow:hidden;width:300px"><table width="300" cellpadding="0" cellspacing="0"><tr><td width="300" style="position:relative;height:40px">Shop<div style="position:absolute;right:0;top:0"><div>MARKER</div></div></td></tr></table></div>`},
		{"same box overflow and relative plain", `<div style="overflow:hidden;position:relative;width:300px;height:40px">Shop<div style="position:absolute;right:0;top:0"><div>MARKER</div></div></div>`},
		{"bottom anchored plain", `<div style="overflow:hidden;width:300px"><div style="position:relative;height:40px">Shop<div style="position:absolute;right:0;bottom:0"><div style="position:relative;left:-10px">MARKER</div></div></div></div>`},
		{"no vertical offset plain", `<div style="overflow:hidden;width:300px"><div style="position:relative;height:40px">Shop<div style="position:absolute;right:0"><div style="position:relative;left:-10px">MARKER</div></div></div></div>`},
		{"on float right plain", `<div style="overflow:hidden;width:300px"><div style="position:relative;float:right;height:40px">Shop details<div style="position:absolute;right:0;top:0"><div style="position:relative;left:-10px">MARKER</div></div></div></div>`},
		{"table placed from right plain", `<div style="overflow:hidden;width:300px"><div style="position:relative;height:40px">Shop<table style="position:absolute;right:0;top:0" cellpadding="0" cellspacing="0"><tr><td><div style="position:relative;left:-10px">MARKER</div></td></tr></table></div></div>`},
		{"full width card plain", card("width:100%", "right:0", `<div style="position:relative;left:-10px">MARKER</div>`)},
		{"auto width card plain", card("", "right:0", `<div style="position:relative;left:-10px">MARKER</div>`)},
	})
}
