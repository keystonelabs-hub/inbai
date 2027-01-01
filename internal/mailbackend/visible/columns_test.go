// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// cutCard is a box 300px wide that cuts off what does not fit in it.
func cutCard(height, in string) string {
	return `<div style="width:300px;overflow:hidden;font-family:Arial;` + height + `">` + in + `</div>`
}

// Text that does not fit in the height of a column goes on in the next one. In a box that cuts
// off its text the next column can be past the side of the box.
func TestHTMLReadsTheFirstColumn(t *testing.T) {
	const first = "Hello Anna"
	rest := strings.Repeat("your order is on its way to the shop in the main street ", 6) + "goodbye"
	for _, columns := range []string{"columns:1", "column-count:1", "columns:2", "column-width:300px", "-webkit-columns:1", "-webkit-column-count:2"} {
		for _, height := range []string{"height:60px", "max-height:60px"} {
			for name, cut := range map[string]string{"card": "width:300px;height:400px", "card without a size": ""} {
				t.Run(columns+" "+height+" "+name, func(t *testing.T) {
					text, removed := HTML(`<div style="overflow:hidden;font-family:Arial;` + cut + `"><div style="` + columns + ";" + height + `">` +
						first + `<br>` + rest + `</div></div>`)
					if !strings.HasPrefix(text, "Hello") || strings.Contains(text, "goodbye") || !removed {
						t.Errorf("HTML = %q, %v; want the start of the text only", text, removed)
					}
				})
			}
		}
	}
	all := first + " " + rest
	for name, src := range map[string]string{
		"no height":        cutCard("height:400px", `<div style="columns:1">`+all+`</div>`),
		"nothing cut off":  `<div style="columns:1;height:60px">` + all + `</div>`,
		"room for it all":  cutCard("height:400px", `<div style="columns:1;height:300px">`+all+`</div>`),
		"no columns":       cutCard("height:400px", `<div style="column-count:auto;height:300px">`+all+`</div>`),
		"no size, no cols": `<div style="overflow:hidden"><div style="columns:2">` + all + `</div></div>`,
	} {
		t.Run(name, func(t *testing.T) {
			if text, removed := HTML(src); text != all || removed {
				t.Errorf("HTML = %q, %v; want %q, false", text, removed, all)
			}
		})
	}
}

// A style can say that the next column starts before or after a box.
func TestHTMLReadsWhereAColumnEnds(t *testing.T) {
	for _, src := range []string{
		`<p>First page</p><p style="break-before:column">Second page</p>`,
		`<p>First page</p><p style="-webkit-column-break-before:always">Second page</p>`,
		`<p style="break-after:column">First page</p><p>Second page</p>`,
	} {
		text, removed := HTML(cutCard("height:400px", `<div style="columns:1">`+src+`</div>`))
		if text != "First page" || !removed {
			t.Errorf("%s: HTML = %q, %v; want the first page only", src, text, removed)
		}
	}
}

// The columns of a grid can be wider together than the card around it.
func TestHTMLReadsTheColumnsOfAGridInACard(t *testing.T) {
	grid := func(columns, first string) string {
		return cutCard("", `<div style="display:grid;grid-template-columns:`+columns+`"><div>`+first+`</div><div>Price MARKER</div></div>`)
	}
	checkBoxes(t, false, []boxCase{
		{"second column past the card", grid("300px 120px", "Blue jacket")},
		{"in em", grid("20em 8em", "Blue jacket")},
		{"repeated", grid("repeat(2,300px)", "Blue jacket")},
		{"with a gap", grid("200px 100px;gap:120px", "Blue jacket")},
		{"third column", cutCard("", `<div style="display:grid;grid-template-columns:150px 150px 100px"><div>Blue</div><div>jacket</div><div>MARKER</div></div>`)},
		{"as wide as a long word", `<div style="overflow:hidden;width:150px;font:14px Arial"><div style="display:grid;grid-template-columns:auto auto"><div>Ordernumber2026000417ABCD</div><div>Price MARKER</div></div></div>`},
	})
	checkWhole(t, []boxCase{
		{"columns that fit", grid("180px 120px", "Blue jacket")},
		{"shared room", grid("1fr 1fr", "Blue jacket")},
		{"as wide as short words", grid("auto auto", "Blue jacket")},
		{"one column", grid("300px", "Blue jacket")},
		{"product cards", cutCard("", `<div style="display:grid;grid-template-columns:repeat(2,1fr);gap:12px"><div><img alt="" width="120" height="120"><br>Blue jacket</div><div><img alt="" width="120" height="120"><br>Scarf MARKER</div></div>`)},
	})
}

// A price at the right side of a column is read when its column is in the card, and left out
// when the column can end past the card.
func TestHTMLReadsAPriceAtTheRightOfAColumn(t *testing.T) {
	const price = `<div style="text-align:right">MARKER</div>`
	receipt := func(columns, lines string) string {
		return `<div style="font:14px/20px Arial;width:600px;overflow:hidden;border-radius:8px"><div style="display:grid;grid-template-columns:` +
			columns + `">` + lines + `</div><p>Thank you for your order.</p></div>`
	}
	two := `<div>Blue jacket</div><div style="text-align:right">49.99</div><div>Shipping</div><div style="text-align:right">5.00</div><div>Total</div>` + price
	three := `<div>1</div><div>Blue jacket</div><div style="text-align:right">49.99</div><div>2</div><div>Scarf</div>` + price
	checkWhole(t, atWidths([]boxCase{
		{"price in a column as wide as its text", receipt("1fr auto", two)},
		{"two columns as wide as their text", receipt("auto auto", two)},
		{"count, name and price", receipt("auto 1fr auto", three)},
		{"name as narrow as it can be", receipt("min-content 1fr", two)},
		{"three columns as wide as their text", receipt("repeat(3,auto)", three)},
		{"name with a least width", receipt("minmax(100px,auto) 1fr", two)},
		{"two columns of text", receipt("1fr 1fr", `<div>Your parcel is on its way to the shop in the main street.</div><div>You can get it from Monday. MARKER</div>`)},
	}))
	card := func(style, grid, first, second string) string {
		return `<div style="overflow:hidden;font:16px/20px Arial;` + style + `"><div style="display:grid;` + grid + `">` + first + `<div>` + second + `</div></div></div>`
	}
	const number = "<div>Ordernumber2026000417ABCDEFGH</div>"
	checkBoxes(t, false, []boxCase{
		{"grid wider than the card", card("width:400px", "grid-template-columns:1fr 1fr;width:700px", "<div>Total</div>", price)},
		{"grid that ends past the card", card("width:400px", "grid-template-columns:1fr 1fr;margin-right:-300px", "<div>Total</div>", `<div dir="rtl">MARKER</div>`)},
		{"column after a long word", card("width:200px", "grid-template-columns:auto 1fr;padding:10px", number, `<div style="margin-left:-80px">MARKER</div>`)},
		{"part at the end of the second of three columns", `<div style="overflow:hidden;font:16px/20px Arial;width:200px"><div style="display:grid;grid-template-columns:repeat(3,200px)"><div>Total</div><div style="margin-left:auto"><div style="position:relative;left:-80px">MARKER</div></div></div></div>`},
		{"part wider than its column", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:200px 200px"><div>Total</div><div style="width:150%">` + price + `</div></div></div>`},
		{"word that breaks anywhere", card("width:400px", "grid-template-columns:min-content 1fr", `<div style="line-break:anywhere">Ordernumber2026000417ABCD</div>`, `<div style="position:relative;left:-120px">MARKER</div>`)},
		{"widths without a unit", card("width:400px", "grid-template-columns:200 200", "<div>Total</div>", `<div style="position:relative;left:-120px">MARKER</div>`)},
		{"element without a box", card("width:400px", "grid-template-columns:200px 200px", `<meta name="a">`, `<div style="position:relative;left:-120px">MARKER</div>`)},
		{"empty slot", card("width:400px", "grid-template-columns:200px 200px", `<slot></slot>`, `<div style="position:relative;left:-120px">MARKER</div>`)},
	})
}

// A part of a grid or a row with a size or a place of its own is read where it is.
func TestHTMLReadsPartsOfAGridWithSizesOfTheirOwn(t *testing.T) {
	checkWhole(t, []boxCase{
		{"a part at the right, text from the right", `<div style="overflow:hidden;font:16px/20px Arial;width:200px"><div style="display:grid;grid-template-columns:minmax(100px,300px) 1fr"><div>Order number 2026</div><div><div dir="rtl">MARKER</div></div></div></div>`},
		{"a part at the right, text to the right", `<div style="overflow:hidden;font:16px/20px Arial;width:200px"><div style="display:grid;grid-template-columns:minmax(100px,300px) 1fr"><div>Ordernumber2026000417</div><div style="text-align:right">MARKER</div></div></div>`},
		{"a part as wide as its column", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:1fr auto"><div><b>Ordernumber2026</b></div><div style="width:100%;text-align:right"><div>MARKER</div></div></div></div>`},
		{"a part as wide as its column, set first column", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:150px 1fr"><div><b>Ordernumber2026</b></div><div style="width:100%;text-align:right"><div>MARKER</div></div></div></div>`},
		{"a first part with a width", `<div style="font:14px Arial"><div style="display:flex;width:160px"><div style="width:50px">Order Ordernumber2026000417ABCD</div><div style="overflow:hidden">Total MARKER</div></div></div>`},
		{"a first part with a width and padding", `<div style="font:14px Arial"><div style="display:flex;width:160px"><div style="width:50px">Order Ordernumber2026000417ABCD</div><div style="overflow:hidden;flex:1 1 0">Total MARKER</div></div></div>`},
		{"a first part with a most width", `<div style="font:14px Arial"><div style="display:flex;width:160px;justify-content:flex-end"><div style="max-width:60px">Order Ordernumber2026000417ABCD</div><div style="overflow:hidden;flex:1 1 0">Total MARKER</div></div></div>`},
		{"a long word that breaks", `<div style="font:14px Arial"><div style="display:flex;width:120px"><div style="word-break:break-all">Order Ordernumber2026000417ABCD</div><div style="overflow:hidden;padding:4px">Total MARKER</div></div></div>`},
		{"a long word that wraps", `<div style="font:14px Arial"><div style="display:flex;width:120px"><div style="overflow-wrap:anywhere">Order Ordernumber2026000417ABCD</div><div style="overflow:hidden;padding:4px">Total MARKER</div></div></div>`},
		{"a long word in a box with a width", `<div style="font:14px Arial"><div style="display:flex;width:120px"><div><div style="width:40px">Ordernumber2026000417ABCD</div></div><div style="overflow:hidden">Thank you. MARKER</div></div></div>`},
		{"a long word in a box with a most width", `<div style="font:14px Arial"><div style="display:flex;width:120px"><div><div style="max-width:40px">Ordernumber2026000417ABCD</div></div><div style="overflow:hidden">Thank you. MARKER</div></div></div>`},
		{"columns at the end", `<div style="font:14px/18px Arial;overflow:hidden;width:200px"><div style="display:grid;grid-template-columns:200px 100px;justify-content:end"><div style="text-align:right">Shop</div><div>MARKER</div></div></div>`},
		{"columns at the right", `<div style="font:14px/18px Arial;overflow:hidden;width:200px"><div style="display:grid;grid-template-columns:200px 100px;justify-content:right"><div style="text-align:right">Shop</div><div>MARKER</div></div></div>`},
		{"columns in the middle", `<div style="font:14px/18px Arial;overflow:hidden;width:200px"><div style="display:grid;grid-template-columns:200px 100px;justify-content:center"><div style="text-align:right">Shop</div><div>MARKER</div></div></div>`},
		{"columns at the end of a row", `<div style="font:14px/18px Arial;overflow:hidden;width:200px"><div style="display:grid;grid-template-columns:200px 100px;justify-content:flex-end"><div style="text-align:right">Shop</div><div>MARKER</div></div></div>`},
		{"a part at the start of its column", `<div style="overflow:hidden;font:16px/20px Arial;width:250px"><div style="display:grid;grid-template-columns:100px 300px"><div>Total</div><div style="justify-self:start;text-align:right">MARKER</div></div></div>`},
		{"a part in the middle of its column", `<div style="overflow:hidden;font:16px/20px Arial;width:250px"><div style="display:grid;grid-template-columns:100px 300px"><div>Total</div><div style="justify-self:start"><div dir="rtl">MARKER</div></div></div></div>`},
		{"parts at the start of their columns", `<div style="overflow:hidden;font:16px/20px Arial;width:250px"><div style="display:grid;grid-template-columns:100px 300px;justify-items:start"><div>Total</div><div style="text-align:right">MARKER</div></div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"a grid wider than its card", `<div style="overflow:hidden;width:640px;padding:16px;font:16px/24px Arial"><div style="display:grid;grid-template-columns:32px 1fr auto auto;padding:12px;width:700px"><div>3</div><div>Blue jacket</div><div style="text-align:right;white-space:nowrap">DKK MARKER</div><div style="text-align:right;white-space:nowrap">Tuesday</div></div><p style="margin:0">Thank you for your order.</p></div>`},
		{"a grid wider than its card, first column as its text", `<div style="overflow:hidden;width:640px;padding:16px;font:16px/24px Arial"><div style="display:grid;grid-template-columns:auto 1fr auto auto;padding:12px;width:700px"><div>3</div><div>Blue jacket</div><div style="text-align:right;white-space:nowrap">DKK MARKER</div><div style="text-align:right;white-space:nowrap">Tuesday</div></div><p style="margin:0">Thank you for your order.</p></div>`},
		{"a grid wider than its card, a column that can be narrow", `<div style="overflow:hidden;width:640px;padding:16px;font:16px/24px Arial"><div style="display:grid;grid-template-columns:auto minmax(0,1fr) auto auto;padding:12px;width:700px"><div>3</div><div>Blue jacket</div><div style="text-align:right;white-space:nowrap">DKK MARKER</div><div style="text-align:right;white-space:nowrap">Tuesday</div></div><p style="margin:0">Thank you for your order.</p></div>`},
	})
}

// A part with a size of its own in set columns is read where it is, and so is a price at the
// right of it.
func TestHTMLReadsPartsWithASizeOfTheirOwnInSetColumns(t *testing.T) {
	checkWhole(t, []boxCase{
		{"a number without a unit for a column", `<div style="overflow:hidden;font:16px/20px Arial;width:300px"><div style="display:grid;grid-template-columns:400 100px"><div>Total</div><div>MARKER</div></div></div>`},
		{"a first part with a share and a bit as its width", `<div style="font:14px Arial;display:flex;width:100px"><div style="width:calc(10% + 10px)">Ordernumber2026000417ABCD</div><div style="overflow:hidden">Thank you. MARKER</div></div>`},
		{"a first part that reaches past its box", `<div style="font:14px Arial;display:flex;width:100px"><div style=""><div style="margin-right:-150px">Ordernumber2026000417ABCD</div></div><div style="overflow:hidden">Thank you. MARKER</div></div>`},
		{"a grid with a height", `<div style="font:16px/1.5 Arial;height:150px;display:grid;grid-template-columns:100px 1fr"><div>Your order</div><div style="overflow:hidden">Thank you for your order. Thank you for your order. Thank you for your order. Thank you for your order. Thank you for your order. MARKER</div></div><p>Hello</p>`},
		{"a price pushed to the right", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:1fr auto"><div><b>Ordernumber2026</b></div><div style="margin-left:auto;text-align:right"><div>MARKER</div></div></div></div>`},
		{"a price with room in a share of the width", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:1fr auto"><div><b>Ordernumber2026</b></div><div style="padding:0 5%;text-align:right"><div>MARKER</div></div></div></div>`},
		{"a price with a least width", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:1fr auto"><div><b>Ordernumber2026</b></div><div style="min-width:50px;text-align:right"><div>MARKER</div></div></div></div>`},
		{"a price with a margin in a share of the width", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:1fr auto"><div><b>Ordernumber2026</b></div><div style="margin-right:2%;text-align:right"><div>MARKER</div></div></div></div>`},
		{"a price pushed to the right, columns as their text", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:auto auto"><div><b>Ordernumber2026</b></div><div style="margin-left:auto;text-align:right"><div>MARKER</div></div></div></div>`},
		{"a price with a least width, first column set", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:150px 1fr"><div><b>Ordernumber2026</b></div><div style="min-width:50px;text-align:right"><div>MARKER</div></div></div></div>`},
		{"a price with room that is worked out", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:1fr auto"><div><b>Ordernumber2026</b></div><div style="padding-right:calc(1em + 2px);text-align:right"><div style="">MARKER</div></div></div></div>`},
		{"a price with room that is worked out, columns as their text", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:auto auto"><div><b>Ordernumber2026</b></div><div style="padding-right:calc(1em + 2px);text-align:right"><div style="">MARKER</div></div></div></div>`},
		{"a price with room that is worked out, narrow first column", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:min-content 1fr"><div><b>Ordernumber2026</b></div><div style="padding-right:calc(1em + 2px);text-align:right"><div style="">MARKER</div></div></div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"a part with a width in narrow columns", `<div style="overflow:hidden;font:16px/20px Arial;width:420px;height:40px"><div style="display:grid;grid-template-columns:100px 60px"><div>Total</div><div style="width:300px">Blue winter jacket with a MARKER in size large, and a red scarf</div></div></div>`},
		{"a part that reaches past narrow columns", `<div style="overflow:hidden;font:16px/20px Arial;width:420px;height:40px"><div style="display:grid;grid-template-columns:100px 60px"><div>Total</div><div style="margin-right:-200px">Blue winter jacket with a MARKER in size large, and a red scarf</div></div></div>`},
	})
	checkBoxes(t, false, []boxCase{
		{"a second column past the edge", `<div style="font:14px/18px Arial;overflow:hidden;width:200px"><div style="display:grid;grid-template-columns:200px 100px"><p>Total</p><p>MARKER scarf for the winter, in blue or in red, as you like it</p></div></div>`},
		{"a part with a least width past the edge", `<div style="overflow:hidden;font:16px/20px Arial;width:400px"><div style="display:grid;grid-template-columns:repeat(2,200px)"><div>Total</div><div style="min-width:300px;text-align:right">MARKER</div></div></div>`},
		{"a long word in a box at the start of its column", `<div style="overflow:hidden;font:16px/20px Arial;width:300px"><div style="display:grid;grid-template-columns:repeat(3,1fr)"><div style="justify-self:start"><p style="margin:0">Ordernumber2026000417ABCDEFGHIJKLMNOP</p></div><div>MARKER</div></div></div>`},
	})
}

// Text in a column that starts at the edge of its card is left out.
func TestHTMLLeavesOutAColumnAtTheEdgeOfACard(t *testing.T) {
	text, removed := HTML(`<div style="font:14px/18px Arial;overflow:hidden;width:200px"><div style="display:grid;grid-template-columns:200px 100px"><p>Total</p><p>a scarf for the winter, in blue or in red, as you like it</p></div></div>`)
	if text != "Total" || !removed {
		t.Errorf("text %q, removed %v", text, removed)
	}
}

// A grid can have more rows than it has parts, and then each of its row heights counts.
func TestHTMLCountsTheRowsOfAGridWithMoreRowsThanParts(t *testing.T) {
	card := func(grid, parts string) string {
		return `<div style="overflow:hidden;font:16px/20px Arial;width:400px;height:120px"><div class="order" style="display:grid;grid-auto-rows:20px 300px;` + grid + `">` +
			parts + `</div><div>Total MARKER</div></div>`
	}
	// A part with a set height, and more lines in it than fit in that.
	tall := func(height, grid, part string) string {
		return `<div style="overflow:hidden;font:16px/20px Arial;width:300px;height:` + height + `"><div style="display:grid;grid-auto-rows:60px 20px;margin-top:30px;` + grid +
			`"><div style="height:20px;` + part + `"><p style="margin:0">Blue jacket</p><p style="margin:0">Scarf</p><p style="margin:0">Shipping</p><p style="margin:0">Total MARKER</p></div></div></div>`
	}
	const lines = `<div>Blue jacket</div><div>Scarf</div><div>Shipping</div>`
	checkBoxes(t, false, []boxCase{
		{"lines in a box that is not there itself", card("", `<div style="display:contents">`+lines+`</div>`)},
		{"lines in a link that is not there itself", card("", `<a href="https://shop.example/order" style="display:contents">`+lines+`</a>`)},
		{"lines in two such boxes", card("", `<div style="display:contents"><div style="display:contents">`+lines+`</div></div>`)},
		{"such a box from a style sheet", `<style>.lines{display:contents}</style>` + card("", `<div class="lines">`+lines+`</div>`)},
		{"such a box on a wide screen", `<style>@media (min-width:300px){.lines{display:contents}}</style>` + card("", `<div class="lines">`+lines+`</div>`)},
		{"such a box in some mail apps", `<style>@supports (display:contents){.lines{display:contents}}</style>` + card("", `<div class="lines">`+lines+`</div>`)},
		{"lines in a placeholder", card("", `<slot><span>Blue jacket</span><span>Scarf</span><span>Shipping</span></slot>`)},
		{"named places", card(`grid-template-areas:'name' 'price' 'note'`, `<div>Blue jacket</div>`)},
		{"named places in some mail apps", `<style>@supports (display:grid){.order{grid-template-areas:'name' 'price' 'note'}}</style>` + card("", `<div>Blue jacket</div>`)},
		{"a line before and a line after from the style sheet", `<style>.order::before{content:"Your order"}.order::after{content:"Thank you"}</style>` + card("", `<div>Blue jacket</div>`)},
		{"such lines on a wide screen", `<style>@media (min-width:300px){.order::before{content:"Your order"}.order::after{content:"Thank you"}}</style>` + card("", `<div>Blue jacket</div>`)},
		{"a part at the end of its row", tall("100px", "", "align-self:end")},
		{"each part at the end of its row", tall("100px", "align-items:end", "")},
	})
	checkWhole(t, []boxCase{
		{"one part", card("", `<div>Blue jacket</div>`)},
		{"a part at the end of its row in a high card", tall("160px", "", "align-self:end")},
		{"each part at the end of its row in a high card", tall("160px", "align-items:end", "")},
	})
}

// Columns that share the room they leave between them stand further to the right.
func TestHTMLReadsColumnsWithRoomBetweenThem(t *testing.T) {
	card := func(width, grid string) string {
		return `<div style="overflow:hidden;font:16px/20px Arial;width:` + width + `"><div style="display:grid;grid-template-columns:100px 100px;width:600px;` + grid +
			`"><div>Total</div><div style="text-align:right">MARKER</div></div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"room between the columns", card("300px", "justify-content:space-between")},
		{"room between the columns, short form", card("300px", "place-content:space-between")},
		{"room between the columns, both ways", card("300px", "place-content:start space-between")},
	})
	checkWhole(t, []boxCase{
		{"columns at the start", card("300px", "")},
		{"columns at the start, said so", card("300px", "justify-content:start")},
		{"room between the columns in a wide card", card("600px", "justify-content:space-between")},
	})
}

// A column with a worked-out width keeps that width when the columns do not fit.
func TestHTMLReadsAPriceAfterAColumnWithAWorkedOutWidth(t *testing.T) {
	card := func(width, first string) string {
		return `<div style="overflow:hidden;font:16px/20px Arial;width:` + width + `"><div style="display:grid;width:600px;column-gap:200px;grid-template-columns:` + first +
			` 100px 100px"><div>Total</div><div style="text-align:right">MARKER</div></div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"a share and a bit", card("300px", "calc(50px + 10%)")},
		{"the larger of two", card("300px", "max(50px,18%)")},
		{"the smaller of two", card("300px", "min(110px,90%)")},
		{"between two", card("300px", "clamp(50px,18%,200px)")},
		{"a least width that is a share and a bit", card("300px", "minmax(calc(50px + 10%),auto)")},
		{"a least width that is a share and a bit, then the room left", card("300px", "minmax(calc(50px + 10%),1fr)")},
	})
	checkWhole(t, []boxCase{
		{"a share and a bit in a wide card", card("450px", "calc(50px + 10%)")},
		{"the larger of two in a wide card", card("450px", "max(50px,18%)")},
		{"a set width in a wide card", card("450px", "110px")},
		{"a least width that is a share and a bit, then the room left, in a wide card", card("450px", "minmax(calc(50px + 10%),1fr)")},
	})
}

// Text in the middle or at the left of a column is as far to the right as its column can start.
func TestHTMLReadsTextInAColumnThatCanStartFurtherRight(t *testing.T) {
	card := func(width, columns, part string) string {
		return `<div style="overflow:hidden;font:16px/20px Arial;width:` + width + `"><div style="display:grid;width:600px;gap:20px;grid-template-columns:` + columns +
			`"><div>Lamp</div>` + part + `</div></div>`
	}
	wide := func(width, grid, columns, part string) string {
		return `<div style="overflow:hidden;font:16px/20px Arial;width:` + width + `"><div style="display:grid;` + grid + `;grid-template-columns:` + columns +
			`"><div>Lamp</div>` + part + `</div></div>`
	}
	const middle, left = `<div style="text-align:center">MARKER</div>`, `<div>MARKER</div>`
	const long = `<div>Blue jacket in size medium, colour navy</div>`
	const indent = `<div><p style="margin:0;text-indent:50%">MARKER</p></div>`
	const lastLine = `<div>Blue jacket</div><div style="text-align:right;text-align-last:center">MARKER</div><div style="white-space:nowrap">Delivered on Tuesday the fifth</div>`
	const boxed = `<div>Blue jacket</div><div style="text-align:right"><p style="margin:0;text-align:center">MARKER</p></div><div style="white-space:nowrap">Delivered on Tuesday the fifth</div>`
	checkBoxes(t, false, []boxCase{
		{"in the middle, after a share", card("160px", "20% 100px", middle)},
		{"in the middle, after a share and a bit", card("160px", "calc(20% + 1px) 100px", middle)},
		{"in the middle, after a column between two widths", card("160px", "minmax(50px,120px) 100px", middle)},
		{"in the middle of a box in it", card("160px", "20% 100px", `<div><p style="margin:0;text-align:center">MARKER</p></div>`)},
		{"at the left, after a share", card("140px", "20% 100px", left)},
		{"at the left, after two shares", card("280px", "20% 20% 100px", `<div>Shade</div>`+left)},
		{"at the left, after a column that takes the room left", wide("200px", "width:150%", "100px 1fr 100px", `<div>Shade</div>`+left)},
		{"in the middle, with room between the columns that is a share", wide("180px", "width:600px;column-gap:10%", "110px 100px", middle)},
		{"in the middle, with much room between two columns that is a share", wide("200px", "width:900px;column-gap:10%", "100px 100px", middle)},
		{"a first line that starts further in, with such room", wide("200px", "min-width:500px;column-gap:10%", "minmax(100px,auto) 100px 100px 100px", indent)},
		{"a first line that starts further in, after a share", wide("160px", "width:320px;gap:20px", "30% 100px", indent)},
		{"in the middle of a box in a part with its text at the right", wide("330px", "width:700px", "32px 1fr auto auto", boxed)},
		{"a last line in the middle of a part with its text at the right", wide("330px", "width:700px", "32px 1fr auto auto", lastLine)},
		{"in the middle, after a column that is at least a share and a bit", wide("210px", "width:300px;column-gap:20px", "minmax(calc(20% + 141px),1fr) 60px 300px", middle)},
		{"at the left, after the one column that takes the room left", wide("380px", "width:600px", "auto 100px 100px", left+`<div>Shade</div>`)},
		{"at the left, after two columns that take the room left", wide("380px", "width:600px", "auto auto 100px", `<div>Shade</div>`+left)},
		{"at the left, after a long name in one of two such columns", wide("360px", "width:600px", "32px auto auto", long+left)},
		{"at the left, after a long word in a column that is at most a share and a bit", wide("170px", "width:600px", "100px minmax(min-content,calc(20px + 5%)) 100px", `<div>Wednesday</div>`+left)},
		{"at the left, after a column that is at most a share and a bit", wide("100px", "width:600px", "minmax(min-content,calc(50px + 10%)) 100px 100px", left)},
	})
	checkWhole(t, []boxCase{
		{"in the middle, wide card", card("300px", "20% 100px", middle)},
		{"at the left, wide card", card("300px", "20% 100px", left)},
		{"at the right", card("260px", "20% 100px", `<div style="text-align:right">MARKER</div>`)},
		{"at the left, after two shares, wide card", card("400px", "20% 20% 100px", `<div>Shade</div>`+left)},
		{"at the left, after a column that takes the room left, wide card", wide("320px", "width:300px", "100px 1fr 100px", `<div>Shade</div>`+left)},
		{"in the middle, with room that is a share, wide card", wide("300px", "width:600px;column-gap:10%", "110px 100px", middle)},
		{"in the middle, with much room between two columns that is a share, wide card", wide("400px", "width:900px;column-gap:10%", "100px 100px", middle)},
		{"a first line that starts further in, with such room, wide card", wide("500px", "min-width:500px;column-gap:10%", "minmax(100px,auto) 100px 100px 100px", indent)},
		{"a first line that starts further in, after a share, wide card", wide("300px", "width:320px;gap:20px", "30% 100px", indent)},
		{"in the middle of a box in a part with its text at the right, wide card", wide("700px", "width:700px", "32px 1fr auto auto", boxed)},
		{"a last line in the middle of a part with its text at the right, wide card", wide("700px", "width:700px", "32px 1fr auto auto", lastLine)},
		{"in the middle, after a column that is at least a share and a bit, wide card", wide("400px", "width:300px;column-gap:20px", "minmax(calc(20% + 141px),1fr) 60px 300px", middle)},
		{"at the left, after the one column that takes the room left, wide card", wide("600px", "width:600px", "auto 100px 100px", left+`<div>Shade</div>`)},
		{"at the left, after a column that is at most a share and a bit, wide card", wide("300px", "width:600px", "minmax(min-content,calc(50px + 10%)) 100px 100px", left)},
		{"at the left, after a long name in one of two such columns, wide card", wide("600px", "width:600px", "32px auto auto", long+left)},
		{"at the left, after a long word in a column that is at most a share and a bit, wide card", wide("300px", "width:600px", "100px minmax(min-content,calc(20px + 5%)) 100px", `<div>Wednesday</div>`+left)},
		{"at the left, after a share of the room and a column as wide as its words", wide("400px", "width:400px", "1fr auto 100px", left+`<div>Shade</div>`)},
		{"at the left, after two columns that take the room left, wide card", wide("600px", "width:600px", "auto auto 100px", `<div>Shade</div>`+left)},
		{"two shares that fill the card, and room between them", `<div style="overflow:hidden;font:16px/20px Arial;max-width:640px"><div style="display:grid;grid-template-columns:70% 30%;column-gap:24px">` +
			`<div style="padding:8px">Blue jacket in size medium, colour navy, with two pockets and a hood</div><div style="padding:8px">Your order is on its way to you now and the total of it was MARKER kr</div></div></div>`},
	})
}
