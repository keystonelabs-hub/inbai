// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

const (
	middle = "align-items:center;"
	atFoot = "align-items:flex-end;"
	icon   = `<img src="a.png" width="16" height="16">`
)

// A row that puts its boxes in the middle or at the bottom keeps its text when it has room.
func TestHTMLKeepsTextInAHeaderBar(t *testing.T) {
	const drawing = `<svg width="24" height="24px"><circle r="9"/></svg>`
	const sent = "Your parcel is on its way to you MARKER"
	const two = "<div>Order 12345<br>was sent today</div>"
	checkBoxes(t, true, []boxCase{
		{"two lines", card(letters+"max-width:260px", flexRow(middle+"height:48px", icon+sent)+"<p>Thanks</p>")},
		{"two lines at the bottom", card(letters+"max-width:260px", flexRow(atFoot+"height:48px", icon+sent))},
		{"paddings in the height", card(letters+"max-width:320px", flexRow(middle+"height:64px;padding:8px 16px;box-sizing:border-box", icon+sent))},
		{"greatest height", card(letters+"max-width:260px", flexRow(middle+"height:80px;max-height:40px", icon+sent))},
		{"least height", card(letters+"max-width:260px", flexRow(middle+"height:20px;min-height:48px", icon+sent))},
		{"card with a height", card(letters+"max-width:260px;height:120px", "<p>Hello Anna</p>"+flexRow(middle+"height:48px", icon+sent))},
		{"after a drawing", card(letters+"max-width:320px", flexRow(middle+"height:48px", drawing+"Track your MARKER"))},
		{"text, box and text", card("width:400px;height:40px", flexRow(middle, "New <span>today</span> MARKER"))},
		{"below a box of two lines", card(letters+"max-width:600px;height:180px", "<p>Hello Anna</p>"+flexRow(atFoot+"padding:16px", "Shoes "+two)+"<p>MARKER</p>")},
		{"first box in a row that is too low for the second", card(letters+"width:300px;height:100px", flexRow(middle+"height:20px", "MARKER "+tag("", "Order<br>was sent<br>today")))},
	})
}

// What is higher than its row goes out at the top of it as well.
func TestHTMLPlacesTextThatIsHigherThanItsRow(t *testing.T) {
	const long = "MARKER<br>is on its way<br>to the shop"
	row := func(style, self string) string {
		return card(letters+"width:300px;height:100px", flexRow(style, `<svg width="20" height="20"></svg>`+tag(self, long)))
	}
	column := func(style string) string {
		return card(letters+"width:300px;height:100px", tag("display:flex;flex-direction:column;"+style, tag("flex:none", long)))
	}
	checkCut(t, []boxCase{
		{"in the middle", row("height:20px;"+middle, "")},
		{"at the bottom", row("height:20px;"+atFoot, "")},
		{"greatest height", row("max-height:20px;"+atFoot, "")},
		{"box that says it itself", row("height:20px", "align-self:flex-end")},
		{"in the middle of a column", column("height:20px;justify-content:center")},
		{"at the bottom of a column", column("height:20px;justify-content:flex-end")},
		{"in the middle of a row, lines of text", card(letters+"max-width:260px;height:100px", flexRow(atFoot+"max-height:20px", icon+"MARKER your parcel is on its way to you"))},
	})
	checkBoxes(t, true, []boxCase{
		{"in the middle of a row with room", row("height:60px;"+middle, "")},
		{"at the bottom of a row with room", row("height:60px;"+atFoot, "")},
		{"at the top", row("height:20px;align-items:flex-start", "")},
		{"box that says it stands at the top", row("height:20px;"+atFoot, "align-self:flex-start")},
		{"in the middle, but not above the top", row("height:20px;align-items:safe center", "")},
		{"in the middle of a box that is no row", card(letters+"width:300px;height:100px", tag("height:20px;align-content:center", long))},
		{"in the middle of a column with room", column("height:60px;justify-content:center")},
	})
}

// A box is as high as the row or the column around it makes it.
func TestHTMLPlacesTextInABoxAsHighAsTheRow(t *testing.T) {
	in := func(style, in string) string { return card(letters+"width:300px;height:40px", tag(style, in)) }
	word := func(style string) string { return tag(style, tag("", "MARKER")) }
	checkCut(t, []boxCase{
		{"row in a row", in("display:flex;height:200px", word("display:flex;"+atFoot))},
		{"row in the middle of a row", in("display:flex;height:200px", word("display:flex;"+middle))},
		{"column in a row", in("display:flex;height:200px", word("display:flex;flex-direction:column;justify-content:flex-end"))},
		{"row that grows in a column", in("display:flex;flex-direction:column;height:200px", word("flex:1;display:flex;"+atFoot))},
		{"row with a basis in a column", in("display:flex;flex-direction:column", word("flex:0 0 200px;display:flex;"+atFoot))},
	})
	checkBoxes(t, true, []boxCase{
		{"row at the top of a row", in("display:flex;height:200px", word("display:flex"))},
		{"row in a low row", in("display:flex;height:40px", word("display:flex;"+atFoot))},
		{"row in a row that puts it at the top", in("display:flex;height:200px;align-items:flex-start", word("display:flex;"+atFoot))},
		{"row that does not grow in a column", in("display:flex;flex-direction:column;height:200px", word("display:flex;"+atFoot))},
		{"row with a small basis in a column", in("display:flex;flex-direction:column", word("flex:0 0 30px;display:flex;"+atFoot))},
	})
}

// A row without a height is as high as the highest box in it.
func TestHTMLKeepsARowInTheMiddle(t *testing.T) {
	const phone, wide = letters + "max-width:260px;", letters + "max-width:600px;"
	const title, sent, after = "Blue cotton shirt with long sleeves size M", "Your parcel is on its way to you MARKER", "<p>MARKER</p>"
	product := tag("flex:1", title) + "12 EUR"
	checkBoxes(t, true, []boxCase{
		{"two lines", card(phone+"height:50px", flexRow(middle, icon+sent))},
		{"two lines at the bottom", card(phone+"height:50px", flexRow(atFoot, icon+sent))},
		{"two lines below a row", card(phone+"height:140px", flexRow(middle, product)+flexRow(middle, icon+sent))},
		{"two lines at the end of the card", card(phone+"height:100px", flexRow(middle, product)+flexRow(middle, icon+sent))},
		{"below a row", card(wide+"height:140px", flexRow(middle, product)+after)},
		{"below a row at the bottom", card(wide+"height:140px", flexRow(atFoot, product)+after)},
		{"below a row, greatest height", card(wide+"max-height:140px", flexRow(middle, product)+after)},
		{"below three rows", card(wide+"height:400px", strings.Repeat(flexRow(middle, product), 3)+after)},
		{"below a row with a box in a box", card(wide+"height:140px", flexRow(middle, tag("flex:1", tag("", title))+"12 EUR")+after)},
		{"beside a box that does not take all of the room", card(wide+"height:100px", flexRow(atFoot, tag("flex:0.5 1 50px", title)+"sent today MARKER"))},
	})
	checkBoxes(t, false, []boxCase{
		{"many lines above", card(wide+"height:140px", flexRow(middle, tag("flex:1", story(120))+"12 EUR")+after)},
		{"many rows above", card(wide+"height:140px", strings.Repeat(flexRow(middle, product), 8)+after)},
	})
}

// A high picture in the row takes the boxes beside it down.
func TestHTMLPlacesTextBesideAHighPicture(t *testing.T) {
	picture := func(high string) string { return `<img src="a.png" width="16" height="` + high + `">` }
	block := func(high string) string { return tag("width:16px;height:"+high+"px", "") }
	in := func(style, in string) string {
		return card(letters+"width:400px;height:40px", flexRow(style, in))
	}
	for _, c := range []struct {
		name, style string
		in          func(string) string
	}{
		{"text", middle, func(h string) string { return picture(h) + " MARKER" }},
		{"text before the picture", middle, func(h string) string { return "MARKER " + picture(h) }},
		{"text at the bottom", atFoot, func(h string) string { return picture(h) + " MARKER" }},
		{"box", middle, func(h string) string { return picture(h) + tag("", "MARKER") }},
		{"box that grows", middle, func(h string) string { return picture(h) + tag("flex:1", "MARKER") }},
		{"beside a box", middle, func(h string) string { return block(h) + tag("", "MARKER") }},
		{"box that says it itself", "", func(h string) string { return picture(h) + tag("align-self:center", "MARKER") }},
	} {
		checkCut(t, []boxCase{{c.name, in(c.style, c.in("160"))}})
		checkBoxes(t, true, []boxCase{{c.name + ", low picture", in(c.style, c.in("36"))}})
	}
	for _, how := range []string{"center", "flex-end", "safe center", "safe end", "last baseline"} {
		self := func(h string) string { return picture(h) + tag("align-self:"+how, "MARKER") }
		least := func(h string) string { return in("min-height:30px;align-items:"+how, picture(h)+tag("", "MARKER")) }
		checkCut(t, []boxCase{
			{how, in("align-items:"+how, picture("160")+tag("", "MARKER"))},
			{how + ", box that says it itself", in("", self("160"))},
			{how + ", row with a least height", least("160")},
		})
		checkBoxes(t, true, []boxCase{
			{how + ", low picture", in("align-items:"+how, picture("36")+tag("", "MARKER"))},
			{how + ", box that says it itself, low picture", in("", self("36"))},
			{how + ", row with a least height, low picture", least("36")},
		})
	}
	checkBoxes(t, true, []boxCase{
		{"at the top", in("align-items:flex-start", picture("160")+tag("", "MARKER"))},
		{"box that says it stands at the top", in(middle, picture("160")+tag("align-self:flex-start", "MARKER"))},
	})
}

// A box that is stretched, or made narrower, by its row can be higher than what is in it says.
func TestHTMLPlacesTextInABoxThatItsRowMakesHigher(t *testing.T) {
	const narrow = "line-height:30px;max-width:80px"
	picture := func(high string) string { return `<img src="a.png" width="20" height="` + high + `">` }
	in := func(high, style, in string) string {
		return card(letters+"width:300px;height:"+high, flexRow(style, in))
	}
	foot := tag("width:80px;display:flex;"+atFoot, tag("", "MARKER"))
	checkCut(t, []boxCase{
		{"row in a row with a least height", in("80px", "min-height:190px", foot)},
		{"row beside a high picture", in("80px", "", foot+picture("190"))},
		{"beside a box of many lines", in("64px", atFoot, tag(narrow, "Read the full story here Read the full story here")+tag("flex:none", "MARKER"))},
	})
	checkBoxes(t, true, []boxCase{
		{"row in a row with a low least height", in("80px", "min-height:70px", foot)},
		{"row beside a low picture", in("80px", "", foot+picture("60"))},
		{"beside a box of some lines", in("180px", atFoot, tag(narrow, "Read the full story here")+tag("flex:none", "MARKER"))},
	})
}

// The padding and the border of a row are around the row, not once more around the text in it.
func TestHTMLPlacesTheTextOfARowWithPadding(t *testing.T) {
	in := func(high, style, first, last string) string {
		return card("font:16px/20px Arial;width:300px;height:"+high, flexRow(atFoot+style, first+last))
	}
	const picture = `<img src="a.png" width="40" height="60">`
	for _, style := range []string{"padding:20px 0", "border:20px solid", "padding-top:20px"} {
		checkBoxes(t, false, []boxCase{
			{style, in("60px", style, "MARKER", picture)},
			{style + ", picture first", in("60px", style, picture, "MARKER")},
			{style + ", box", in("60px", style, tag("", "MARKER"), picture)},
		})
		checkBoxes(t, true, []boxCase{{style + ", high card", in("90px", style, "MARKER", picture)}})
	}
}
