// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"fmt"
	"strings"
	"testing"
)

const letters = "font:14px/20px Arial,sans-serif;"

func tag(style, in string) string { return `<div style="` + style + `">` + in + `</div>` }

// checkCut reads each page, in which nobody sees MARKER, and checks that it is left out or that
// removed says that something is not seen.
func checkCut(t *testing.T, cases []boxCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got, removed := HTML("<p>start</p>" + c.src); !removed || !strings.Contains(got, "start") {
				t.Errorf("text %q, removed is %v", got, removed)
			}
		})
	}
}

// Text between the boxes of a row starts after what stands before it.
func TestHTMLPlacesTextBetweenTheBoxesOfARow(t *testing.T) {
	const wide, words = "width:280px", " the autumn list MARKER"
	picture := func(width int) string {
		return fmt.Sprintf(`<img src="a.png" width="%d" height="90">`, width)
	}
	table := func(width int) string {
		return fmt.Sprintf(`<table width="%d" style="flex-shrink:0"><tr><td>Monday</td></tr></table>`, width)
	}
	inLine := func(width int) boxCase {
		return boxCase{"after a picture, row in a line", card(wide, `<div style="display:inline-flex">New: `+picture(width)+words+`</div>`)}
	}
	rows := func(width int) []boxCase {
		return []boxCase{
			{"after a picture", card(wide, flexRow("", "New: "+picture(width)+words))},
			{"after a picture in a box", card(wide, flexRow("", "New: "+tag(fmt.Sprintf("flex:none;width:%dpx", width), picture(width))+words))},
			{"after a picture, card with a height", card(wide+";height:120px", flexRow("", picture(width)+words))},
			{"with a comment in it", card(wide, flexRow("", picture(width)+" the autumn<!-- season --> list MARKER"))},
			{"after a table that keeps its width", card(wide, flexRow("", table(width)+words))},
			{"box after a text and a picture", card(wide, flexRow("", picture(60)+" the autumn list "+picture(width)+`<div>MARKER</div>`))},
		}
	}
	checkBoxes(t, true, rows(60))
	checkBoxes(t, false, rows(300))
	checkBoxes(t, true, []boxCase{inLine(60)})
	checkCut(t, []boxCase{inLine(300)})
	days := strings.Repeat("Monday ", 5)
	checkBoxes(t, true, []boxCase{
		{"before a wide picture", card(wide, flexRow("", "MARKER the autumn list "+picture(300)))},
		{"two texts and a picture, wide card with a height", card("width:480px;height:120px", flexRow("", "New: "+picture(60)+words))},
		{"box after a short text on one line", card(wide, flexRow("white-space:nowrap", "New: <div>MARKER</div>"))},
	})
	checkBoxes(t, false, []boxCase{
		{"long text before a wide picture", card(wide+";height:60px", flexRow("", days+"MARKER "+picture(300)))},
		{"box after a long text on one line", card(wide, flexRow("white-space:nowrap", "Your order number 1234567 is now packed and <div>MARKER on its way</div>"))},
	})
}

// A picture beside a text keeps the width it has, and the text gets the lines that takes.
func TestHTMLPlacesTextBesideAWidePicture(t *testing.T) {
	const wide = "width:280px;line-height:20px"
	in := func(width string) string {
		return `The autumn list has shoes and coats and hats MARKER <img src="a.png" width="` + width + `" height="20">`
	}
	var cut, shown []boxCase
	for _, c := range [][2]string{{"height", "height:48px"}, {"greatest height", "max-height:48px"}, {"in the middle", "align-items:center;height:48px"}} {
		cut = append(cut, boxCase{c[0], card(wide, flexRow(c[1], in("280")))})
		shown = append(shown, boxCase{c[0] + ", small picture", card(wide, flexRow(c[1], in("20")))})
	}
	cut = append(cut,
		boxCase{"height of the card", card(wide+";height:48px", flexRow("", in("280")))},
		boxCase{"height of the box around the row", card(wide, tag("height:48px", flexRow("", in("280"))))},
	)
	checkCut(t, cut)
	checkBoxes(t, true, shown)
}

// A box in a row is at least as wide as its longest word, also when that leaves no room for the
// box after it.
func TestHTMLKeepsTheLongestWordOfABoxInARow(t *testing.T) {
	const code = "Confirmation_number:AB12CD34EF56GH78IJ90KL12MN34"
	row := func(size, item, in string) string {
		return card(letters+size, flexRow("", tag(item, in)+tag("", "MARKER")))
	}
	const link = `<a href="https://example.com/a">https://example.com/order/1234567890abcdefghijklmnopqrstuvwxyz</a>`
	checkBoxes(t, false, []boxCase{
		{"long word", row("width:200px", "", code)},
		{"long word in a box that shares the row", row("width:200px", "flex:1", code)},
		{"long address", row("width:200px", "flex:1", link)},
		{"long word with room around it", row("width:200px", "flex:1;padding:0 40px", "Confirmation12345678")},
	})
	checkBoxes(t, true, []boxCase{
		{"short words", row("width:200px", "flex:1", "Your order is on its way to you")},
		{"long word in a wide card", row("width:600px", "flex:1", code)},
		{"long address in a wide card", row("width:700px", "flex:1", link)},
	})
}

func TestHTMLKeepsTheLeastWidthOfABoxInARow(t *testing.T) {
	row := func(item string) string {
		return card("width:280px", flexRow("", tag(item, "Monday")+tag("", "MARKER")))
	}
	checkBoxes(t, true, []boxCase{
		{"least width", row("min-width:60px")},
		{"least width in percent", row("min-width:24%")},
		{"least width and padding", row("min-width:30px;padding:0 20px")},
		{"basis", row("flex:0 0 60px")},
		{"wide basis of a box that gets narrower", row("flex:0 1 300px")},
	})
	checkBoxes(t, false, []boxCase{
		{"least width", row("min-width:300px")},
		{"least width in percent", row("min-width:120%")},
		{"least width and padding", row("min-width:270px;padding:0 20px")},
		{"basis", row("flex:0 0 300px")},
	})
}

// A box that does not grow is no wider than its flex-basis, so its text takes more lines.
func TestHTMLPlacesTheLinesOfABoxWithABasis(t *testing.T) {
	const sent = "Your order is on its way MARKER"
	in := func(size, style, item string) string {
		return card(letters+"width:300px;"+size, flexRow(style, tag(item, sent)))
	}
	for _, c := range [][3]string{
		{"width in px", "", "flex:0 0 100px"},
		{"part of the row", "", "flex:0 0 40%"},
		{"that can shrink", "", "flex:0 1 100px;min-width:0"},
		{"text from right to left", "direction:rtl", "flex:0 0 100px"},
	} {
		checkCut(t, []boxCase{{c[0], in("max-height:20px", c[1], c[2])}})
		checkBoxes(t, true, []boxCase{{c[0] + ", high card", in("max-height:120px", c[1], c[2])}})
	}
	checkBoxes(t, true, []boxCase{
		{"wide enough", in("max-height:20px", "", "flex:0 0 280px")},
		{"box that grows", in("max-height:20px", "", "flex:1 0 100px")},
	})
}

// A box is no wider than its max-width, also when the row has no room for all its boxes.
func TestHTMLKeepsTheMostWidthOfABoxInARow(t *testing.T) {
	const offer = "all the summer shoes are half the price today"
	in := func(high, style string) string {
		return card(letters+"width:300px;height:"+high, flexRow("", tag(style, "Read the full story here MARKER")+tag("", offer)))
	}
	for _, style := range []string{"max-width:80px", "width:200px;max-width:80px", "flex:1;max-width:80px"} {
		checkCut(t, []boxCase{{style, in("44px", style)}})
		checkBoxes(t, true, []boxCase{{style + ", with room", in("124px", style)}})
	}
}

// Boxes that grow by less than one together leave a part of the row free.
func TestHTMLSharesAPartOfTheRow(t *testing.T) {
	in := func(style string) string {
		return card(letters+"width:300px;height:20px", flexRow("", tag("flex:.3 0 0px;min-width:200px", "today")+tag(style, "in MARKER")))
	}
	checkCut(t, []boxCase{{"small part", in("flex:.1 0 0px")}})
	checkBoxes(t, true, []boxCase{{"all that is left", in("flex:.4 0 0px")}})
}

// The padding of a box comes on top of its flex-basis.
func TestHTMLAddsThePaddingToTheBasisOfABox(t *testing.T) {
	in := func(pad string) string {
		return card(letters+"width:300px;height:40px", flexRow("height:40px", tag("display:flex;flex:0 0 200px;padding:0 "+pad, "")+tag("white-space:nowrap", "MARKER")))
	}
	checkCut(t, []boxCase{{"wide padding", in("60px")}})
	checkBoxes(t, true, []boxCase{{"some padding", in("20px")}})
}

// In a row without room, what stands after a box that keeps the width of its words is past the
// edge when these words are.
func TestHTMLPlacesTextAfterABoxAsWideAsItsWords(t *testing.T) {
	in := func(wide, style, first, last string) string {
		return card("font:16px/20px Arial;width:"+wide, flexRow(style, first+tag("flex:none", "Your order is packed")+last))
	}
	const long = "MARKER and the other summer shoes are half the price today"
	const padded, plain = `<div style="padding:10px">one or two days</div>`, "<div>one or two days</div>"
	checkBoxes(t, false, []boxCase{
		{"box", in("200px", "", padded, tag("", long))},
		{"box after a gap", in("210px", "gap:16px", padded, tag("", long))},
		{"text after a gap", in("200px", "gap:16px", plain, "MARKER now")},
		{"box after two boxes", card("font:14px/18px Verdana;width:200px", flexRow("", tag("", "a b c d e f g h i j")+tag("flex:none", "one two")+
			tag("flex:none;width:80px", "x")+tag("min-width:60px", "x")+tag("", "MARKER")))},
		{"box that says it as a basis", card("font:16px/20px Arial;width:200px", flexRow("gap:16px", padded+tag("flex:0 0 auto", "Your order is packed")+tag("", "MARKER now")))},
	})
	checkBoxes(t, true, []boxCase{
		{"box, with room", in("360px", "", padded, tag("", long))},
		{"text after a gap, with room", in("360px", "gap:16px", plain, "MARKER now")},
	})
}

// A box in a row is not wider than its width or its max-width for a long word in it, so what
// comes after that word is on the next lines.
func TestHTMLGivesABoxNoMoreRoomThanItsWidth(t *testing.T) {
	in := func(high, before, style, below string) string {
		return card("font:16px/20px Arial;width:300px;height:"+high, flexRow("", before+tag(style, "unforgettableholiday a b MARKER"))+below)
	}
	for _, style := range []string{
		"width:20px", "max-width:20px", "width:40px", "width:60px;box-sizing:border-box;padding:0 15px",
		"width:80px;max-width:20px", "flex:0 1 100px;width:20px;max-width:40px", "flex:0 1 20px;overflow:hidden",
	} {
		checkBoxes(t, false, []boxCase{
			{style, in("40px", "Shop now", style, "")},
			{style + ", after a box", in("40px", "<div>Shop now</div>", style, "")},
		})
		checkBoxes(t, true, []boxCase{{style + ", high card", in("400px", "Shop now", style, "<p>MARKER</p>")}})
	}
}

// A table in a row is as wide as its columns need together, whatever its style says, so the text
// beside it has less room.
func TestHTMLKeepsTheColumnsOfATableInARow(t *testing.T) {
	in := func(high, style string) string {
		return card(letters+"width:300px;height:"+high, flexRow("", `<table style="`+style+`"><tr><td>Confirmation</td><td>Confirmation</td></tr></table>`+
			tag("", "Your order is packed and will be with you today MARKER")))
	}
	for _, style := range []string{"", "flex:0 1 60px", "flex:1 1 0"} {
		checkBoxes(t, false, []boxCase{{style, in("40px", style)}})
		checkBoxes(t, true, []boxCase{{style + ", high card", in("200px", style)}})
	}
}
