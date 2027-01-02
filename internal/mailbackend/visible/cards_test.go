// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// checkFlag reads each page and checks that the flag is set as want says. The text itself can
// be kept where it is not certain which part of it a person sees.
func checkFlag(t *testing.T, want bool, cases []boxCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, removed := HTML("<p>start</p>" + c.src)
			if !strings.Contains(got, "start") {
				t.Fatalf("the first line is missing: %q", got)
			}
			if removed != want {
				t.Errorf("text %q, removed %v, want %v", got, removed, want)
			}
		})
	}
}

// The columns of a grid can have a share of its width, or be as wide as the longest line in
// them, and the grid can put them at its end.
func TestHTMLReadsTheSharesOfAGridInACard(t *testing.T) {
	grid := func(style, first string) string {
		return cutCard("", `<div style="display:grid;`+style+`"><div>`+first+`</div><div>Price MARKER</div></div>`)
	}
	const long = "Blue jacket in size medium with two pockets and a hood that is sent to the shop in the main street on Friday morning"
	checkBoxes(t, false, []boxCase{
		{"first column as wide as the card", grid("grid-template-columns:100% 50%", "Blue jacket")},
		{"first column as wide as its line", grid("grid-template-columns:max-content 120px", long)},
	})
	checkBoxes(t, true, []boxCase{
		{"two shares that fit", grid("grid-template-columns:60% 40%", "Blue jacket")},
		{"a short line", grid("grid-template-columns:max-content 120px", "Blue jacket")},
		{"columns at the end that fit", grid("grid-template-columns:100px 100px;justify-content:end", "Blue jacket")},
	})
	checkFlag(t, true, []boxCase{
		{"columns at the end", grid("grid-template-columns:300px 120px;justify-content:end", "Blue jacket")},
		{"columns in the middle", grid("grid-template-columns:300px 120px;justify-content:center", "Blue jacket")},
	})
}

// A box in a later row of a grid starts below the rows before it.
func TestHTMLReadsTheRowsOfAGridInACard(t *testing.T) {
	grid := func(style string) string {
		return cutCard("height:60px", `<div style="display:grid;`+style+`"><div>Blue jacket</div><div>Size M</div><div>Price MARKER</div></div>`)
	}
	checkBoxes(t, false, []boxCase{
		{"third row", grid("grid-template-rows:40px 40px auto")},
		{"second row of two columns", grid("grid-template-rows:80px auto;grid-template-columns:1fr 1fr")},
		{"rows that repeat", grid("grid-template-rows:repeat(2,40px)")},
	})
	checkBoxes(t, true, []boxCase{
		{"low rows", grid("grid-template-rows:20px 20px auto")},
		{"low rows that repeat", grid("grid-template-rows:repeat(2,20px)")},
		{"second row of rows that repeat", grid("grid-template-rows:repeat(2,40px);grid-template-columns:1fr 1fr")},
		{"one row of three columns", grid("grid-template-rows:80px auto;grid-template-columns:1fr 1fr 1fr")},
	})
	// A receipt in a card that is high enough for its rows.
	const jacket = "Blue jacket in size medium with a hood"
	receipt := func(style string) string {
		return cutCard("height:100px", `<div style="display:grid;`+style+`"><div>`+jacket+`</div><div>40 EUR</div><div>Shipping</div>`+
			`<div>5 EUR</div><div>Total</div><div>Price MARKER</div></div>`)
	}
	checkFlag(t, false, []boxCase{
		{"receipt with a first row with a height", receipt("grid-template-columns:1fr 80px;grid-template-rows:60px")},
		{"receipt with a first row with a least height", receipt("grid-template-columns:1fr 80px;grid-template-rows:minmax(60px,auto)")},
		{"receipt with rows that repeat", cutCard("height:100px", `<div style="display:grid;grid-template-rows:repeat(2,40px)"><div>Shipping</div>`+
			`<div>`+jacket+` and two</div><div>Price MARKER</div></div>`)},
	})
	// One where the price is partly or all before the side of the card.
	narrow := func(style, item string) string {
		return `<div style="width:200px;height:80px;overflow:hidden;font-family:Arial"><div style="display:grid;` + style + `"><div>` + item +
			`</div><div>7260EUR</div></div></div>`
	}
	checkFlag(t, false, []boxCase{
		{"receipt with shares", narrow("grid-template-columns:70% 30%", "Blue jacket in size medium")},
	})
	checkBoxes(t, true, []boxCase{
		{"receipt with a long line after the first price", cutCard("height:100px", `<div style="display:grid;grid-template-columns:max-content 80px">`+
			`<div>Blue jacket</div><div>40 EUR</div><div>MARKER scarf in red wool with a long fringe and a label from the shop in the main street</div>`+
			`<div>25 EUR</div></div>`)},
	})
}

// A part of a row that scrolls and gets next to no room shows none of its text, and a part that
// cuts off its text is at least as high as its least height.
func TestHTMLReadsAPartWithoutRoomInACard(t *testing.T) {
	words := strings.Repeat("jackets ", 19) + "MARKER"
	row := func(width, style string) string {
		return `<div style="display:flex;font:14px/18px Arial;width:` + width + `"><div>Ordernumber1234567</div><div style="` + style + `">Price MARKER</div></div>`
	}
	low := func(least string) string {
		return `<div style="display:grid;height:120px;font:16px/24px Arial">Order<div style="overflow:hidden;width:80px;` + least + `">` + words + `</div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"scrolling part in a narrow row", row("100px", "overflow:auto")},
		{"least height", low("min-height:400px")},
	})
	checkBoxes(t, true, []boxCase{
		{"scrolling part in a wide row", row("300px", "overflow:auto")},
		{"plain part in a narrow row", row("100px", "")},
		{"least height with room for it all", low("min-height:600px")},
	})
}

// A border can have a width in a unit that goes by a box around it.
func TestHTMLReadsABorderInAContainerUnit(t *testing.T) {
	checkBoxes(t, false, []boxCase{
		{"left border", cutCard("", `<div style="border-left:40cqw solid">Price MARKER</div>`)},
		{"all borders", cutCard("", `<div style="border:solid 40cqi #ddd">Price MARKER</div>`)},
	})
	checkBoxes(t, true, []boxCase{
		{"thin border", cutCard("", `<div style="border-left:4px solid">Price MARKER</div>`)},
	})
}

// A table with a width is as wide as that when its columns have room, so the text in a cell
// can be on more lines than its own width says. A cell that asks for one line can be on one.
func TestHTMLReadsATableWithAWidthInACard(t *testing.T) {
	low := func(table string) string {
		return `<div style="font:14px Arial"><div style="overflow:hidden;width:480px;height:60px">` + table + `</div></div>`
	}
	const order = "your order with the blue jacket and the two scarfs is sent on MARKER"
	const short = "parcel with jackets scarfs gloves sent Friday MARKER"
	checkFlag(t, true, []boxCase{
		{"narrow table", low(`<table width=250><tr><td>` + short + `<td width=200>Price</table>`)},
		{"narrow table in a row", low(`<div style="display:flex"><table width=60><tr><td>` + short + `<td nowrap>40 EUR in all</table>Shop</div>`)},
		{"table moved by a rule in a layer", `<style>@layer shop{.total{margin-left:240px}}</style><div style="width:400px;overflow:hidden;font:16px/20px Arial">` +
			`<table width="100%"><tr><td><table class=total style="min-width:200px"><tr><td nowrap>Your order is sent to the shop on MARKER</td></tr></table></td></tr></table></div>`},
		{"cell on one line", `<div style="width:300px;overflow:hidden;font:14px/20px Arial"><table width="100%"><tr><td width=100>Shop</td>` +
			`<td><table><tr><td width=150 nowrap>` + order + `</td></tr></table></td></tr></table></div>`},
	})
	checkFlag(t, false, []boxCase{
		{"wide table", low(`<table width=480><tr><td>` + short + `<td width=60>Price</table>`)},
		{"wide table in a row", low(`<div style="display:flex"><table width=400><tr><td>` + short + `<td nowrap>40 EUR</table>Shop</div>`)},
		{"table moved a little by a rule in a layer", `<style>@layer shop{.total{margin-left:20px}}</style><div style="width:400px;overflow:hidden;font:16px/20px Arial">` +
			`<table width="100%"><tr><td><table class=total style="min-width:200px"><tr><td nowrap>Your order is sent to the shop on MARKER</td></tr></table></td></tr></table></div>`},
		{"cell with short text", `<div style="width:300px;overflow:hidden;font:14px/20px Arial"><table width="100%"><tr><td width=100>Shop</td>` +
			`<td><table><tr><td width=150 nowrap>Price MARKER</td></tr></table></td></tr></table></div>`},
	})
}

// Text at the bottom of a box that is as wide as its longest word is on more lines there.
func TestHTMLReadsLowTextInANarrowBoxInACard(t *testing.T) {
	card := func(style, text string) string {
		around, style, _ := strings.Cut(style, "|")
		return `<div style="font:16px/20px Arial;overflow:hidden;width:300px;height:40px"><div style="position:relative;float:left;` + around + `">Shop` +
			`<div style="position:absolute;bottom:0;` + style + `">` + text + `</div></div></div>`
	}
	const long = "jacket scarfs MARKER"
	checkFlag(t, true, []boxCase{
		{"as wide as the box around it", card("overflow:hidden|", long)},
		{"as wide as its longest word", `<div style="font:16px/20px Arial;overflow:hidden;width:300px;height:100px"><div style="position:relative;float:left">Shop<div style="height:60px"></div>` +
			`<div style="position:absolute;bottom:0;width:min-content">Order number<wbr>1234<wbr>5678<wbr>9012<wbr>3456<wbr>7890<wbr>1234<wbr>MARKER</div></div></div>`},
		{"as wide as its words", card("|width:fit-content", long)},
	})
	checkFlag(t, false, []boxCase{
		{"one word", card("|width:fit-content", "MARKER")},
		{"on one line", card("|width:fit-content;white-space:nowrap", long)},
	})
}

// A long order number or a list of colours can go on a new line after each of its dashes, dots or
// brackets, so a narrow box with one is as high as that makes it.
func TestHTMLReadsAWordWithDashesInANarrowBoxInACard(t *testing.T) {
	box := func(text string) string {
		return `<div style="font:16px/20px Arial;overflow:hidden;width:300px;height:100px"><div style="position:relative;width:min-content">Shop` +
			`<div style="height:60px"></div><div style="position:absolute;bottom:0;max-width:100%">` + text + `</div></div></div>`
	}
	checkFlag(t, true, []boxCase{
		{"number with dashes", box("Order 1234–5678–9012–3456–7890–1234–5678")},
		{"colours with long dashes", box("Order blue—red—green—black—white—grey—brown")},
		{"words with dots between them", box("Order one…two…three…four…five…six…seven")},
		{"three colours with long dashes", box("Order blue—red—green")},
		{"colours in brackets", box("Order (blue)(red)(green)(black)(white)(grey)(brown)")},
		{"number that a style lets end anywhere", box(`Order <span style="line-break:anywhere">12345678901234567890</span>`)},
	})
	checkFlag(t, false, []boxCase{
		{"short number with a dash", box("Order 1234–5678")},
		{"word with signs on its letters", box("Order हिन्दी")},
		{"number with two dashes", box("Order 1234–5678–9012")},
		{"three words with dots between them", box("Order one…two…three")},
		{"number without dashes", box("Order 12345678901234567890")},
		{"number with points", box("Order 12.34.56.78.90.12.34.56")},
		{"price in brackets", box("Order (40 EUR)")},
		{"mail address", box("Order info@shop.example")},
		{"number with a strict style", box(`Order <span style="line-break:strict">12345678901234567890</span>`)},
	})
	row := func(text string) string {
		return `<div style="font:16px/20px Arial;overflow:hidden;width:300px;height:100px"><div style="display:flex"><div style="position:relative">ID` +
			`<div style="height:60px"></div><div style="position:absolute;bottom:0;max-width:100%">` + text + `</div></div><div style="flex:1">Thank you</div></div></div>`
	}
	checkFlag(t, true, []boxCase{{"note in a script without spaces", row("Order คนขนของลงรถคนขนของลงรถ")}})
	checkFlag(t, false, []boxCase{{"note in one long word", row("Order welcometothailandtodayhello")}})
}

// A box in a line that a style draws at another place is as wide as the line when it has no
// width of its own.
func TestHTMLReadsAMovedBoxBesideAPictureInACard(t *testing.T) {
	box := func(style string) string {
		return `<div style="width:300px;overflow:hidden;font:16px/20px Arial">Shop <img src="a.png" width="150" height="40" align="left">` +
			`<div style="display:inline-block;` + style + `">Your total is 40 EUR MARKER</div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"moved to the right", box("position:relative;left:160px")},
		{"drawn to the right", box("transform:translateX(160px)")},
	})
	checkBoxes(t, true, []boxCase{
		{"at its own place", box("")},
		{"moved a little", box("position:relative;left:10px")},
		{"drawn at its own place", box("transform:none")},
	})
}

// A row of a grid starts right after rows with a height when the text of the box is on one
// line, or the grid has one column. A grid in a row or in another grid, or one with a place of
// its own, can be higher than its rows say.
func TestHTMLReadsARowAfterRowsWithAHeightInACard(t *testing.T) {
	grid := func(last string) string {
		return `<div style="width:400px;height:100px;overflow:hidden;font:20px/24px Arial"><div style="display:grid;grid-template-columns:200px 100px;` +
			`grid-template-rows:40px 40px auto"><div>Blue jacket</div><div>40 EUR</div><div>Shipping to the shop in the main street</div>` +
			`<div>5 EUR</div><div>` + last + `</div></div></div>`
	}
	tall := func(around, style string) string {
		return `<div style="width:400px;height:200px;overflow:hidden;font:12px/30px Arial"><div style="` + around + `"><div style="display:grid;` + style +
			`grid-template-columns:1fr 80px;grid-template-rows:40px auto 40px"><div>Blue jacket</div><div>40 EUR</div>` +
			`<div>Shipping to the shop in the main street on Friday morning at ten or later</div><div>5 EUR</div><div>Total</div>` +
			`<div style="margin-top:30px">Price MARKER</div></div></div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"two lines in the last row", grid("Total for two things MARKER")},
		{"grid in a high column", tall("display:flex;flex-direction:column;height:300px", "flex:1;")},
		{"grid in a high grid", tall("display:grid;height:300px", "")},
		{"grid as high as a high box", tall("position:relative;height:300px", "position:absolute;top:0;bottom:0;left:0;right:0;")},
	})
	checkBoxes(t, true, []boxCase{
		{"one line in the last row", grid("Total MARKER")},
		{"grid in a plain box", tall("", "")},
	})
	// More rows than the grid names follow right after those, as high as what is in them.
	more := func(height, last string) string {
		return `<div style="overflow:hidden;font:16px/20px Arial;width:160px;height:` + height + `"><div style="display:grid;grid-template-rows:60px 60px">` +
			`<div>Cup</div><div>Lamp</div><div>Shoes</div><div>` + last + `</div></div></div>`
	}
	checkBoxes(t, false, []boxCase{{"row after one without a height", more("130px", "MARKER")}})
	checkBoxes(t, true, []boxCase{{"row after one without a height in a high box", more("170px", "MARKER")}})
}

// The room between the columns of a grid can be a share of its width, and columns can share
// the room that the others leave.
func TestHTMLReadsTheRoomBetweenColumnsInACard(t *testing.T) {
	card := func(width, style, in string) string {
		return `<div style="overflow:hidden;width:` + width + `;font:16px/20px Arial"><div style="display:grid;` + style + `">` + in + `</div></div>`
	}
	const (
		shares = "min-width:300px;column-gap:10%;grid-template-columns:100px minmax(60px,1fr) 1fr"
		order  = `<div>Cup</div><div style="text-align:end">Order number<img src="a.png" width="10" height="10"></div>` +
			`<div><div style="margin-left:20px;width:90px">Price MARKER</div></div>`
	)
	checkFlag(t, true, []boxCase{
		{"a box with a width in the last share", card("240px", shares, order)},
	})
	checkFlag(t, false, []boxCase{
		{"a box with a width in a wide card", card("400px", shares, order)},
	})
	checkBoxes(t, true, []boxCase{
		{"a column that is at least as wide as its word", card("120px", "width:100%;column-gap:10%;grid-template-columns:auto minmax(0,60px) minmax(min-content,200px)",
			`<div>Order number<img src="a.png" width="10" height="10"></div><div style="text-align:right">Lamp<img src="a.png" width="40" height="10"></div>`+
				`<div style="text-align:center">Price MARKER</div>`)},
	})
}

// A word that is wider than its column starts where the column does, also when its text is
// at the right or in the middle.
func TestHTMLReadsAWordWiderThanItsColumnInACard(t *testing.T) {
	grid := func(width, columns, style string) string {
		return `<div style="overflow:hidden;width:` + width + `;font:16px/20px Arial">` +
			`<div style="display:grid;width:600px;column-gap:10%;grid-template-columns:` + columns + `"><div>Price</div>` +
			`<div style="` + style + `">MARKER</div></div></div>`
	}
	card := func(width, style string) string { return grid(width, "100px 20px", style) }
	const margin, indent = "margin-left:40px;text-align:right", "text-indent:60px;text-align:center"
	checkBoxes(t, false, []boxCase{
		{"margin in a narrow card", card("200px", margin)},
		{"indent in a narrow card", card("200px", indent)},
	})
	checkBoxes(t, true, []boxCase{
		{"margin in a wide card", card("400px", margin)},
		{"indent in a wide card", card("400px", indent)},
		{"plain in a narrow card", card("200px", "text-align:right")},
		{"column as wide as the word", grid("234px", "100px 72px", "text-align:right")},
	})
}

// A box that cuts off its own text starts below the rows before it as the other boxes of a
// grid do.
func TestHTMLReadsACutBoxInALaterRowInACard(t *testing.T) {
	grid := func(height, style string) string {
		return `<div style="width:300px;overflow:hidden;font:16px/20px Arial;height:` + height + `"><div style="display:grid;` + style + `">` +
			`<div>Blue jacket</div><div>40 EUR</div><div style="overflow:hidden">Price MARKER</div></div></div>`
	}
	const wide, narrow = "grid-template-rows:40px 40px;grid-template-columns:1fr 80px", "grid-template-rows:40px 60px;grid-template-columns:100px 100px"
	checkBoxes(t, false, []boxCase{
		{"two lines in a low card", grid("60px", narrow)},
	})
	checkBoxes(t, true, []boxCase{
		{"one line in a low card", grid("60px", wide)},
		{"one line in a high card", grid("200px", wide)},
		{"two lines in a high card", grid("200px", narrow)},
	})
}

// A table is as wide as its cells need when that is more than its own width, and the text of
// a cell with a width can then take more lines.
func TestHTMLReadsATableWithWideCellsInACard(t *testing.T) {
	const cells = `<tr><td width=150>Blue jacket in size medium with a hood and two pockets MARKER<td nowrap>40 EUR for members</table>`
	plain := func(height string) string {
		return `<div style="width:300px;overflow:hidden;font:16px/20px Arial;height:` + height + `"><table width=120 cellpadding=0 cellspacing=0>` + cells + `</div>`
	}
	row := func(height string) string {
		return `<div style="width:360px;overflow:hidden;font:16px/20px Arial;height:` + height + `"><div style="display:flex;gap:8px">` +
			`<table width=120 style="flex-shrink:0">` + cells + `Shop</div></div>`
	}
	checkFlag(t, true, []boxCase{
		{"low card", plain("80px")},
		{"row in a low card", row("80px")},
	})
	checkFlag(t, false, []boxCase{
		{"high card", plain("300px")},
		{"row in a high card", row("300px")},
	})
}

// A piece of a line that a style draws further to the right is read where it is drawn, in a
// grid and in a row as in a plain box.
func TestHTMLReadsAMovedPieceOfALineInACard(t *testing.T) {
	card := func(around, style string) string {
		return `<div style="width:300px;overflow:hidden;font:16px/20px Arial"><div style="display:` + around + `"><div>Your total is ` +
			`<span style="` + style + `">40 EUR MARKER</span></div></div></div>`
	}
	total := func(width, style string) string {
		return `<div style="overflow:hidden;font:16px/20px Arial;width:` + width + `">Your order<br><div style="display:inline;` + style + `">` +
			`<div style="text-align:right">Total 40 EUR MARKER</div></div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"total at the right, moved far in a narrow card", total("200px", "position:relative;right:-100px")},
		{"total at the right, moved far in a wide card", total("400px", "position:relative;right:-100px")},
		{"grid, moved far", card("grid", "position:relative;left:200px")},
		{"row, moved far", card("flex", "position:relative;left:200px")},
		{"grid, moved far with both sides", card("grid", "position:relative;left:200px;right:0")},
		{"grid, moved past the edge", card("grid", "position:relative;left:160px")},
	})
	checkBoxes(t, true, []boxCase{
		{"total at the right, at its own place", total("200px", "")},
		{"total at the right, moved a little", total("400px", "position:relative;right:-20px")},
		{"grid, at its own place", card("grid", "")},
		{"grid, moved a little", card("grid", "position:relative;left:20px")},
		{"row, moved a little", card("flex", "position:relative;right:-20px")},
		{"grid, moved a little to the left", card("grid", "position:relative;left:-20px")},
		{"grid, moved by a sum", card("grid", "position:relative;left:calc(300px - 80%)")},
		{"grid, text after a moved word", `<div style="width:300px;overflow:hidden;font:16px/20px Arial"><div style="display:grid"><div>Your total ` +
			`<span style="position:relative;left:250px">today</span> is 40 EUR MARKER</div></div></div>`},
	})
}

// A style sheet can end in the middle of the text of a label. A browser reads that text to its
// end.
func TestHTMLReadsALabelWithAnOpenQuoteInACard(t *testing.T) {
	card := func(rule string) string {
		return `<div class="c">MARKER 1042 is paid</div><p>after</p><style>.c{width:200px;height:20px;overflow:hidden;font:16px/20px Arial}` + rule + `</style>`
	}
	const large = `.c::before{display:block;font-size:300px;content:`
	checkFlag(t, true, []boxCase{
		{"one large letter", card(large + `"N`)},
		{"one large letter after a single quote", card(large + `'N`)},
		{"one large letter after an empty text", card(large + `"" "N`)},
		{"a large letter as a number", card(large + `"\4e`)},
		{"a large letter and a backslash", card(large + `"N\`)},
	})
	checkWhole(t, []boxCase{
		{"a short label", card(`.c::before{content:"No `)},
		{"one small letter", card(`.c::before{content:"N`)},
		{"a backslash only", card(large + `"\`)},
	})
	for _, c := range []struct{ value, want string }{{`"N`, "str:N"}, {`'No`, "str:No"}, {`"N\`, "str:N"}, {`"N\"`, `str:N"`}, {`"N"`, "str:N"}, {`"`, "none"}} {
		if got, ok := parseListStyleType(c.value); !ok || got != c.want {
			t.Errorf("parseListStyleType(%q) = %q, %v, want %q", c.value, got, ok, c.want)
		}
	}
}

// A table in the middle of a cell can have a margin at its sides. A least width of zero is no
// least width.
func TestHTMLReadsATableWithSideMarginsInACard(t *testing.T) {
	card := func(style string) string {
		return `<div style="font:16px/20px Arial;max-width:600px;margin:0 auto;overflow:hidden"><table width="100%"><tr><td align="center">` +
			`<table cellpadding="0" cellspacing="0" style="` + style + `"><tr><td>Your order 1042 has been sent and will arrive on MARKER</td></tr></table></td></tr></table></div>`
	}
	checkWhole(t, []boxCase{
		{"margins at both sides", card("margin:0 20px;min-width:0")},
		{"a margin at the left", card("margin-left:20px;min-width:0")},
		{"a least width with a unit", card("margin:0 20px;min-width:0px")},
		{"no least width", card("margin:0 20px")},
	})
	checkFlag(t, true, []boxCase{
		{"a least width that is a share", card("margin:0 20px;min-width:0%")},
		{"a margin wider than the card", card("margin-left:400px;min-width:0;white-space:nowrap")},
	})
}

// A style can let a browser end a line inside a long word. The text of a narrow box then takes
// more lines.
func TestHTMLReadsALongWordThatCanBeDividedInACard(t *testing.T) {
	card := func(style, word string) string {
		return `<div lang="en" style="font:16px/20px Arial;overflow:hidden;width:300px;height:60px"><div style="position:relative;float:left;min-width:50px">Shop<br>now` +
			`<div style="position:absolute;left:0;bottom:0;` + style + `">MARKER<br>` + word + `</div></div></div><p>end</p>`
	}
	checkFlag(t, true, []boxCase{
		{"a long word", card("hyphens:auto", "internationalisation")},
		{"a shorter word", card("hyphens:auto", "international")},
		{"with the older name", card("-webkit-hyphens:auto", "international")},
	})
	checkWhole(t, []boxCase{
		{"a long word that stays whole", card("", "internationalisation")},
		{"a word divided only where the text says", card("hyphens:manual", "international")},
	})
}

// A label with a place counts from the box around it that has a position. A table, a cell, a link
// on a line and a box beside the text are as wide as what is in them, so a label that counts from
// the right side of one stands where that box ends, and a badge in its corner stays on it.
func TestHTMLPlacesALabelFromABoxAsWideAsWhatIsInIt(t *testing.T) {
	const (
		pic  = `<img src="lamp.png" width="200" height="40" alt="" style="display:block">`
		long = "MARKER for the lamp"
	)
	label := func(style, text string) string {
		return `<span style="position:absolute;` + style + `">` + text + `</span>`
	}
	table := func(in string) string {
		return `<table cellpadding="0" cellspacing="0" style="position:relative;"><tr><td>` + in + `</td></tr></table>`
	}
	cell := func(style, in string) string {
		return `<table cellpadding="0" cellspacing="0"><tr><td>Lamp</td><td style="position:relative;` + style + `">` + in + `</td></tr></table>`
	}
	box := func(style, in string) string { return `<div style="position:relative;` + style + `">` + in + `</div>` }
	line := func(in, after string) string {
		return `<div>Desk lamp <a href="https://shop.example/lamp" style="position:relative">49 kr` + in + `</a>` + after + `</div>`
	}
	wordy := func(in string) string {
		return `<div>Desk lamp for the office <a href="https://shop.example/lamp" style="position:relative">49 kr` + in + `</a></div>`
	}
	col := func(style, in string) string {
		return `<div style="display:flex;flex-direction:column;` + style + `">` + box("", in) + `</div>`
	}
	grid := func(style, in string) string {
		return `<div style="display:grid;` + style + `">` + box("", in) + `</div>`
	}
	card := func(in string) string {
		return `<div style="font:16px/20px Arial;overflow:hidden;width:300px;height:60px">` + in + `</div><p>end</p>`
	}
	mail := func(in string) string {
		return `<div style="font:16px/20px Arial;max-width:600px;margin:0 auto;overflow:hidden"><p>Thank you for your order 1042.</p>` + in + `</div><p>end</p>`
	}
	page := func(in string) string {
		return `<div style="font:16px/20px Arial"><p>Thank you for your order 1042.</p>` + in + `</div><p>end</p>`
	}
	const share = "top:0;left:0;margin-left:calc(100% - 400px);width:150px"
	var far, near []boxCase
	for _, f := range []struct {
		name  string
		in    func(string) string
		right string
	}{{"card", card, "top:0;right:100px"}, {"mail", mail, "top:0;right:100px"}, {"page", page, "top:0;right:400px"}} {
		wide := f.right + ";width:150px"
		far = append(far, []boxCase{
			{f.name + ", a table", f.in(table("Desk lamp" + label(wide, "MARKER")))},
			{f.name + ", a cell", f.in(cell("", "49 kr"+label(wide, "MARKER")))},
			{f.name + ", a box beside the text", f.in(box("float:left", "Desk lamp"+label(wide, "MARKER")))},
			{f.name + ", a box on a line", f.in(box("display:inline-block", "Desk lamp"+label(wide, "MARKER")))},
			{f.name + ", a link on a line", f.in(line(label(wide, "MARKER"), ""))},
			{f.name + ", a link with text after it", f.in(line(label(wide, "MARKER"), " today"))},
			{f.name + ", a box at the start of a column", f.in(col("align-items:flex-start", "Desk lamp"+label(wide, "MARKER")))},
			{f.name + ", a box at the start of a grid", f.in(grid("justify-items:start", "Desk lamp"+label(wide, "MARKER")))},
			{f.name + ", a row on a line", f.in(`<div style="display:inline-flex;position:relative"><div>Desk lamp</div>` + label(wide, "MARKER") + `</div>`)},
			{f.name + ", a label with no width", f.in(table("Desk lamp" + label(f.right+";white-space:nowrap", long)))},
			{f.name + ", a margin that is a share of a table", f.in(table("Desk lamp" + label(share, "MARKER")))},
			{f.name + ", a margin that is a share of a link", f.in(line(label(share, "MARKER"), ""))},
		}...)
		if f.name != "mail" {
			far = append(far, boxCase{f.name + ", a box with a place of its own", f.in(`<div style="height:20px">` + box("position:absolute", "Desk lamp"+label(wide, "MARKER")) + `</div>`)})
		}
		for _, b := range []struct{ name, right string }{{"a badge", "top:0;right:8px"}, {"a corner", "top:0;right:0"}} {
			if f.name != "mail" || b.name != "a corner" {
				near = append(near, boxCase{f.name + ", " + b.name + " on a picture in a cell", f.in(cell("", pic+label(b.right, "MARKER")))})
			}
			near = append(near, []boxCase{
				{f.name + ", " + b.name + " on a picture in a table", f.in(table(pic + label(b.right, "MARKER")))},
				{f.name + ", " + b.name + " on a picture on a line", f.in(box("display:inline-block", pic+label(b.right, "MARKER")))},
				{f.name + ", " + b.name + " on a picture beside the text", f.in(box("float:left", pic+label(b.right, "MARKER")))},
				{f.name + ", " + b.name + " on a picture with a place of its own", f.in(`<div style="height:40px">` + box("position:absolute", pic+label(b.right, "MARKER")) + `</div>`)},
				{f.name + ", " + b.name + " on a link", f.in(line(label(b.right+";font-size:10px", "MARKER"), ""))},
				{f.name + ", " + b.name + " on a picture in a column", f.in(col("align-items:flex-start", pic+label(b.right, "MARKER")))},
				{f.name + ", " + b.name + " on a picture in a grid", f.in(grid("justify-items:start", pic+label(b.right, "MARKER")))},
				{f.name + ", " + b.name + " in a cell with a width", f.in(cell("width:200px", "49 kr"+label(b.right, "MARKER")))},
			}...)
		}
		near = append(near, []boxCase{
			{f.name + ", a box as wide as its column", f.in(col("", "Desk lamp"+label("top:0;right:100px;width:150px", "MARKER")))},
			{f.name + ", a box as wide as its grid", f.in(grid("", "Desk lamp"+label("top:0;right:100px;width:150px", "MARKER")))},
			{f.name + ", a label under a link", f.in(line(label("left:0;bottom:0;font-size:10px", "MARKER"), ""))},
			{f.name + ", a label from the left of a link", f.in(line(label("top:0;left:10px;width:150px", "MARKER"), ""))},
			{f.name + ", a margin that is half of a table", f.in(table(pic + label("top:0;left:0;margin-left:50%", "MARKER")))},
			{f.name + ", a label from the left of a table", f.in(table("Desk lamp" + label("top:0;left:100px;width:150px", "MARKER")))},
		}...)
		if f.name != "mail" {
			const narrow = `<table cellpadding="0" cellspacing="0" style="width:300px"><tr><td style="position:relative">Desk lamp for the office`
			far = append(far, []boxCase{
				{f.name + ", a cell in a narrow table", f.in(narrow + label("top:0;right:0;width:130px", "MARKER") + `</td><td style="width:250px">Delivery in two days</td></tr></table>`)},
				{f.name + ", a box in a row", f.in(`<div style="display:flex;width:300px">` + box("", "Desk lamp for the office"+label("top:0;right:0;width:130px", "MARKER")) +
					`<div style="flex-shrink:0;width:250px">Delivery in two days</div></div>`)},
				{f.name + ", a label on the second line of a link", f.in(`<div><a href="https://shop.example/lamp" style="position:relative">49 kr<br>now with free delivery to your home` +
					label("top:0;right:0;width:160px", "MARKER") + `<br>today</a></div>`)},
			}...)
			near = append(near, []boxCase{
				{f.name + ", a box of one line beside the text", f.in(box("float:left", "Desk lamp for the office"+label("top:20px;right:0;width:100px", "MARKER")))},
				{f.name + ", a box of one line on a line", f.in(box("display:inline-block", "Desk lamp for the office"+label("top:20px;right:0;width:100px", "MARKER")))},
				{f.name + ", a label before a new line in a link", f.in(wordy(label("top:0;right:0;width:100px", "MARKER") + "<br>now"))},
				{f.name + ", a label before more text in a link", f.in(wordy(label("top:0;right:0;width:100px", "MARKER") + " today"))},
			}...)
		}
	}
	far = append(far, []boxCase{
		{"a least width", card(table("Desk lamp" + label("top:0;right:10px;width:20px;min-width:150px", "MARKER")))},
		{"as wide as its text", card(box("float:left", "Desk<br>lamp"+label("right:0;bottom:0;width:max-content", long)))},
		{"above a link", card(line(label("left:0;bottom:100px", "MARKER"), ""))},
		{"above a link in a mail", mail(line(label("left:0;bottom:300px", "MARKER"), ""))},
		{"a high label that ends at a link", card(line(label("left:0;bottom:0;height:200px", "MARKER"), ""))},
		{"moved up from a link", card(line(label("left:0;bottom:0;transform:translateY(-200px)", "MARKER"), ""))},
		{"far to the right of a link", card(line(label("top:0;left:300px", "MARKER"), ""))},
		{"far to the right of a link in a mail", mail(line(label("top:0;left:700px", "MARKER"), ""))},
	}...)
	near = append(near, []boxCase{
		{"a label over a link lower down", mail("<p>More</p><p>More</p>" + line(label("left:0;bottom:20px;font-size:10px", "MARKER"), ""))},
		{"a label over a link lower down on a page", page("<p>More</p><p>More</p>" + line(label("left:0;bottom:20px;font-size:10px", "MARKER"), ""))},
		{"far from the right of a line of text on a page", page(box("", "Desk lamp"+label("top:0;right:300px;width:60px", "MARKER")))},
		{"in a table in the middle of a page", page(`<div style="width:300px;margin:0 auto">` + table("Desk lamp"+label("top:0;right:20px;width:60px", "MARKER")) + `</div>`)},
		{"as wide as a box with a width in ex", `<div style="font:16px/20px Arial;overflow:hidden;position:relative;width:12ex">` +
			`<div style="position:absolute;top:20px;right:0">MARKER for sale</div>Desk lamp for the office</div><p>end</p>`},
		{"a badge as wide as its text on a picture in a table", card(table(pic + label("top:0;right:8px;width:max-content", "MARKER")))},
		{"a badge as wide as its text on a picture beside the text", card(box("float:left", pic+label("right:0;bottom:0;width:max-content", "MARKER")))},
		{"a badge as wide as its text on a page", page(table(pic + label("top:0;right:8px;width:max-content", "MARKER")))},
		{"moved back into a card", `<div style="font:16px/20px Arial;overflow:hidden;position:relative;width:300px;height:60px">Desk lamp` +
			label("top:0;right:-60px;width:60px;transform:translateX(-60px)", "MARKER") + `</div><p>end</p>`},
		{"moved back into a box on a page", page(box("width:300px;height:60px", "Desk lamp"+label("top:0;right:-60px;width:60px;transform:translateX(-60px)", "MARKER")))},
		{"as wide as the box it counts from", card(`<div style="height:20px">` + box("position:absolute", "REKRAM"+label("top:0;right:0;padding-left:2px", "MARKER")) + `</div>`)},
		{"as wide as the box it counts from on a page", page(`<div style="height:20px">` + box("position:absolute", "REKRAM"+label("top:0;right:0;padding-left:2px", "MARKER")) + `</div>`)},
		{"after a price at the right and beside a picture", `<div style="font:16px/24px Arial;overflow:hidden;position:relative;width:400px;height:200px">` +
			`<div>Desk lamp <span style="position:absolute;right:0">49 kr</span></div><div style="position:relative;line-height:60px">` +
			`<img src="lamp.png" alt="" align="right" width="40" height="40"><img src="lamp.png" alt="" width="120" height="45">` +
			`<span style="position:absolute;line-height:14px">MARKER</span></div><div>Delivery in two days</div></div><p>end</p>`},
	}...)
	checkBoxes(t, false, far)
	checkBoxes(t, true, near)
}

// labelCase is a mail with a label. beside is text that stands next to the label and is always kept.
type labelCase struct{ name, src, beside string }

// labelCases are ordinary mails with a small label on a link, a button or a picture, and the same
// mails with the label placed outside.
func labelCases() (near, far []labelCase) {
	label := func(style string) string {
		return `<span style="position:absolute;` + style + `">MARKER</span>`
	}
	link := func(style, in string) string {
		return `<a href="https://shop.example/order" style="position:relative;` + style + `">` + in + `</a>`
	}
	mail := func(in string) string {
		return `<div style="font:16px/24px Arial;padding:20px"><p>Hello Anna</p>` + in + `<p>Thank you</p></div>`
	}
	page := func(in string) string {
		return `<div style="font:16px/24px Arial"><p>Hello Anna</p>` + in + `<p>Thank you</p></div>`
	}
	card := func(in string) string {
		return `<div style="font:16px/24px Arial;overflow:hidden;width:300px"><p>Hello Anna</p>` + in + `</div><p>Thank you</p>`
	}
	order := func(in string) string {
		return `<p>Your order 1234 is on its way and will arrive on Monday. ` + in + ` The total is 499 kr and you can return it within 30 days.</p>`
	}
	const (
		total = "The total is 499 kr and you can return it within 30 days."
		lamp  = "Desk lamp for the office"
		pic   = `<img src="lamp.png" width="200" height="90" alt="">`
		small = ";font-size:11px"
	)
	picture := func(attrs, place string) string {
		return `<p style="margin:0">` + link("", `<img src="lamp.png" width="200" height="90" alt=""`+attrs+`>`+label(place+small)) + `</p>`
	}
	// lines is a label with more words.
	lines := func(style string) string {
		return `<span style="position:absolute;` + style + `">New today MARKER</span>`
	}
	// wide is a label with more words on one line.
	wide := func(style string) string {
		return `<span style="position:absolute;white-space:nowrap;` + style + `">MARKER new today</span>`
	}
	tall := func(attrs string) string {
		return `<p style="margin:0">` + link("", `<img src="lamp.png" width="60" height="200" alt=""`+attrs+`>`+label("left:0;bottom:160px"+small)) + `</p>`
	}
	const (
		word   = "Internationalshipment"
		number = "12345678901234567890123"
	)
	near = []labelCase{
		{"a wide badge before a long name", card(`<p>` + link("", wide("top:0;right:0"+small)+word) + `</p>`), word},
		{"a badge on a word before a number", card(`<p>Your order is on its way ` + link("", "No"+label("top:0;right:30px"+small)) + ` ` + number + `</p>`), number},
		{"a label on a tall picture", `<div style="font:16px/24px Arial;overflow:hidden;width:300px">` + tall("") + `</div><p>Thank you</p>`, "Thank you"},
		{"a label on a picture", `<div style="font:16px/24px Arial;overflow:hidden;width:300px">` + picture("", "left:0;bottom:60px") + `</div><p>Thank you</p>`, "Thank you"},
	}
	top := func(in string) string {
		return `<div style="font:16px/24px Arial;overflow:hidden;width:300px">` + in + `</div><p>Thank you</p>`
	}
	far = []labelCase{
		// Where the place of a label is not sure, only the label is left out too.
		{"a badge on a link in an order mail", mail(order(link("display:inline-flex", "Track it here"+label("top:-8px;right:-8px"+small)))), total},
		{"a badge on a link in an order mail in a card", card(order(link("display:inline-flex", "Track it here"+label("top:-8px;right:-8px"+small)))), total},
		{"a badge on a button", mail(`<p>` + link("display:inline-flex;padding:10px 20px", lamp+label("top:0;right:0"+small)) + `</p>`), lamp},
		{"a badge on a button in a card", card(`<p>` + link("display:inline-flex;padding:10px 20px", lamp+label("top:0;right:0"+small)) + `</p>`), lamp},
		{"a badge before the name", mail(`<p>` + link("", label("top:0;right:0"+small)+lamp) + `</p>`), lamp},
		{"a badge before the name in a card", card(`<p>` + link("", label("top:0;right:0"+small)+lamp) + `</p>`), lamp},
		{"a badge before a picture", card(`<p>` + link("", label("top:0;right:0"+small)+pic) + `</p>`), "Hello Anna"},
		{"a badge as wide as its text", mail(`<div style="position:relative;float:left">` + lamp + label("top:0;right:0;width:fit-content"+small) + `</div><p style="clear:both">Hi</p>`), lamp},
		{"a badge as wide as its text in a card", card(`<div style="position:relative;float:left">` + lamp + label("top:0;right:0;width:fit-content"+small) + `</div><p style="clear:both">Hi</p>`), lamp},
		{"far from a link at the start of a line", page(order(link("display:inline-flex", "Track it here"+label("top:-8px;right:700px"+small)))), total},
		{"far from a link at the start of a page", page(`<p>` + link("display:inline-flex", "Track it here"+label("top:-8px;right:120px"+small)) + " " + total + `</p>`), total},
		{"far from a plain link at the start of a page", page(`<p>` + link("", "Track it here"+label("top:-8px;right:300px"+small)) + " " + total + `</p>`), total},
		{"far from a button", card(`<p>` + link("display:inline-flex;padding:10px 20px", lamp+label("top:0;right:300px"+small)) + `</p>`), lamp},
		{"far before the name", card(`<p>` + link("", label("top:0;right:300px"+small)+lamp) + `</p>`), lamp},
		{"far before a picture", card(`<p>` + link("", label("top:0;right:300px"+small)+pic) + `</p>`), "Hello Anna"},
		{"far and as wide as its text", card(`<div style="position:relative;float:left">` + lamp + label("top:0;right:300px;width:fit-content"+small) + `</div><p style="clear:both">Hi</p>`), lamp},
		{"over a picture at the top of its line", top(picture(` align="top"`, "left:0;bottom:60px")), "Thank you"},
		{"over a picture in the middle of its line", top(picture(` style="vertical-align:middle"`, "left:0;bottom:60px")), "Thank you"},
		{"high over a picture", top(picture("", "left:0;bottom:200px")), "Thank you"},
		{"in three lines on a short button", card(`<p>` + link("display:inline-flex", "Desk"+lines("top:0;right:0")) + `</p>`), "Desk"},
		{"in three lines before a short name", card(`<p>` + link("", lines("top:0;right:0")+"Desk") + `</p>`), "Desk"},
		{"in three lines on a short button after a word", card(`<p>Order ` + link("display:inline-flex", "Desk"+lines("top:0;right:0")) + `</p>`), "Desk"},
		{"over a picture shown at half size", top(picture(` style="zoom:0.5"`, "left:0;bottom:60px")), "Thank you"},
		{"far before a long name at the right of a page", `<div style="font:16px/24px Arial;margin-left:50%"><p>Hello Anna</p><p>` + link("", label("top:0;right:500px")+word) + `</p><p>Thank you</p></div>`, word},
		{"before a long name on two lines", card(`<p>` + link("", wide("top:0;right:0"+small)+word+`<br>x2`) + `</p>`), word},
		{"before a box of another kind", card(`<p>` + link("", label("top:0;right:0"+small)+`<object width="200" height="90"></object>`) + `</p>`), "Hello Anna"},
		{"at another size before a long name", card(`<p>` + link("", label("top:0;right:0;scale:0.1;transform-origin:-300px 0"+small)+word) + `</p>`), word},
		{"after a picture in two columns", `<div style="font:16px/24px Arial;overflow:hidden"><p style="columns:2">` + link("", `<img src="lamp.png" width="300" height="10" alt="">a`+
			`<span style="position:absolute;top:0;right:20px;width:fit-content;padding:2px 6px;border:10px solid red">MARKER</span>`) + `</p></div><p>Thank you</p>`, "Thank you"},
		{"over a picture as high as its width says", top(tall(` style="height:auto"`)), "Thank you"},
		{"over a picture with no height of its own", top(tall(` style="height:unset"`)), "Thank you"},
		{"over a picture set lower on its line", top(tall(` style="vertical-align:-40px"`)), "Thank you"},
		{"over a picture with less room under it", top(tall(` style="margin-bottom:-150px"`)), "Thank you"},
		{"over a picture with a largest height", top(tall(` style="max-height:60px"`)), "Thank you"},
		{"over a picture in a box at another size", top(`<p style="margin:0">` + link("", `<span style="zoom:0.3"><img src="lamp.png" width="60" height="200" alt=""></span>`+label("left:0;bottom:160px"+small)) + `</p>`), "Thank you"},
		{"over a picture with a text for it", top(`<p style="margin:0">` + link("", `<img width="200" height="90" alt="Lamp">`+label("left:0;bottom:60px"+small)) + `</p>`), "Thank you"},
		{"over a picture with an address and a text for it", top(`<p style="margin:0">` + link("", `<img src="lamp.png" width="200" height="90" alt="Lamp">`+label("left:0;bottom:60px"+small)) + `</p>`), "Thank you"},
		{"in more words over a picture wider than the card", top(`<p style="margin:0">` + link("", `<img src="lamp.png" width="560" height="90" alt=""><span style="position:absolute;left:0;bottom:40px">MARKER for the lamp on sale</span>`) + `</p>`), "Thank you"},
		{"over a wide picture in a narrow column", `<div style="font:16px/24px Arial;overflow:hidden;width:20px"><p style="margin:0">` + link("", `<img src="lamp.png" width="300" height="60" alt="">`+
			`<span style="position:absolute;bottom:46px;left:0;white-space:nowrap">New MARKER</span>`) + `</p></div><p>Thank you</p>`, "Thank you"},
		{"in more words over a narrow picture", top(`<p style="margin:0">` + link("", `<img src="lamp.png" width="40" height="90" alt=""><span style="position:absolute;left:0;bottom:60px">MARKER for the lamp</span>`) + `</p>`), "Thank you"},
	}
	return near, far
}

// A label at the edge of a link, a button or a picture is read, and so is the line it stands on.
// When the label is outside, only the label is left out.
func TestHTMLKeepsTheLineBesideALabelAtTheEdge(t *testing.T) {
	near, far := labelCases()
	check := func(cases []labelCase, shown bool) {
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				got, removed := HTML(c.src)
				if !strings.Contains(got, c.beside) || !strings.Contains(got, "Thank you") {
					t.Errorf("text %q, want %q in it", got, c.beside)
				}
				if has := strings.Contains(got, "MARKER"); has != shown {
					t.Errorf("text %q, want MARKER shown: %v", got, shown)
				}
				if removed == shown {
					t.Errorf("removed is %v", removed)
				}
			})
		}
	}
	check(near, true)
	check(far, false)
}
