// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// orderText is a text that wraps in every card of these tests.
const orderText = "Thank you for the order. We send it today and it comes to the shop in the main street before noon on Friday."

// cardOf is a card with round corners, as many newsletters have it, with a table with the text in it.
func cardOf(width, font, in string) string {
	return `<div style="font:` + font + `"><div style="max-width:` + width + `;overflow:hidden;border-radius:8px"><table width="100%" cellpadding="16"><tr><td>` +
		in + `</td></tr></table></div></div>`
}

// checkAll tests that all of the text in is kept without a flag.
func checkAll(t *testing.T, name, src string, in ...string) {
	t.Helper()
	text, removed := HTML(src)
	for _, part := range in {
		if !strings.Contains(text, part) || removed {
			t.Errorf("%s: HTML = %q, %v; want all of it", name, text, removed)
			return
		}
	}
}

// A line ends in a long link, or before it. So the link does not make the card wider than the text.
func TestHTMLKeepsALongLinkInACard(t *testing.T) {
	for _, link := range []string{
		"https://x.test/verify?token=9f8e7d6c5b4a32109f8e7d6c5b4a3210",
		"https://x.test/account/confirm-email-address-for-the-new-account",
		"https://x.test/orders/2026/december/thank-you?id=12345678901234567890",
	} {
		for _, card := range [][2]string{{"600px", "16px Inter,Arial"}, {"600px", "16px/24px Verdana"}, {"320px", "14px Arial"}} {
			a := `<a href="https://x.test">` + link + `</a>`
			checkAll(t, card[0]+" alone", cardOf(card[0], card[1], `<p>Confirm your address:</p><p>`+a+`</p><p>`+orderText+`</p>`), link, orderText)
			checkAll(t, card[0]+" in a sentence", cardOf(card[0], card[1], `<p>To confirm your address open `+a+` within one hour.</p>`), link, "within one hour.")
		}
	}
	const long = "averylongwordwithnosignwherealineendsinitatallsoitstandsoutofthecard"
	checkAll(t, "break-all", cardOf("320px", "14px Arial", `<p style="word-break:break-all">`+long+`</p><p>`+orderText+`</p>`), long, orderText)
	checkAll(t, "anywhere", cardOf("320px", "14px Arial", `<p style="overflow-wrap:anywhere">`+long+`</p><p>`+orderText+`</p>`), long, orderText)
	if text, removed := HTML(cardOf("320px", "14px Arial", `<p>`+long+`</p><p style="text-align:right">one</p>`)); strings.Contains(text, "one") && !removed {
		t.Errorf("a word that does not end: HTML = %q, %v; want the text at the right left out", text, removed)
	}
}

// Fields and large pictures that shrink do not make a card wider than it is.
func TestHTMLKeepsTheTextBesideFieldsAndPictures(t *testing.T) {
	for name, in := range map[string]string{
		"a field":                     `<input type="email">`,
		"a field with a size":         `<input type="text" size="30">`,
		"a text area":                 `<textarea rows="2"></textarea>`,
		"a picture that shrinks":      `<img src="h.png" width="1200" height="400" style="max-width:100%;height:auto" alt="">`,
		"a picture as wide as a card": `<img src="h.png" style="width:100%" alt="">`,
		"a box at the right":          `<div style="float:right;max-width:100%">Order 1234</div>`,
		"a line beside a box":         `<div style="float:right"><hr>Order 1234</div>`,
	} {
		checkAll(t, name, cardOf("600px", "16px/24px Arial", `<p>`+orderText+`</p>`+in+`<p>See you soon</p>`), orderText, "See you soon")
	}
}

// A box at the right that is not a table stays as wide as its width says. What is wider in it goes on past the right edge.
func TestHTMLReadsBoxesAtTheRight(t *testing.T) {
	const far = `<div style="padding-left:320px;width:240px">one</div>`
	rows := []placeRow{
		{"a table at the right in a float", cutting("width:300px", `<div style="float:left"><table align="right"><tr><td><div style="padding-left:280px;width:300px">two three one</div></td></tr></table></div>`), false},
		{"a box with a known width at the right in a float", cutting("width:300px", `<div style="float:left"><div style="float:right;width:580px"><div style="padding-left:320px">one</div></div></div>`), false},
		{"a table with a known width at the right in a float", cutting("width:300px", `<div style="float:left"><table align="right" width="580"><tr><td style="padding-left:320px">one</td></tr></table></div>`), false},
		{"words placed from the right of a float below a wider one", cutting("width:200px", `<div style="float:left;min-width:260px">x</div>two<div style="position:relative;float:left"><div style="position:absolute;white-space:nowrap;right:35px">one three four five</div></div>`), false},
		{"text in a small box at the right", cutting("width:300px", `<div style="float:right;width:50%">one</div>`), true},
		{"text in a box at the right that is as wide as its text", cutting("width:300px", `<div style="float:right;max-width:100%">one</div>`), true},
	}
	for _, width := range []string{"width:50%", "width:100%", "width:calc(100% - 20px)", "width:min(100%,600px)", "max-width:100%", "max-width:100%;width:600px", "inline-size:100%"} {
		rows = append(rows, placeRow{width, cutting("width:300px", `<div style="float:right;`+width+`">`+far+`</div>`), false})
	}
	checkPlaces(t, rows)
}

// A column of a table with a fixed layout has the width that col or colgroup gives it.
func TestHTMLReadsTheWidthOfAColumn(t *testing.T) {
	checkPlaces(t, []placeRow{
		{"a col", cutting("width:300px", `<table width="100%" style="table-layout:fixed"><col width="400"><tr><td>x</td><td>one</td></tr></table>`), false},
		{"a colgroup", cutting("width:300px", `<table width="100%" style="table-layout:fixed"><colgroup width="400"></colgroup><tr><td>x</td><td>one</td></tr></table>`), false},
		{"a small col", cutting("width:300px", `<table width="100%" style="table-layout:fixed"><col width="100"><tr><td>x</td><td>one</td></tr></table>`), true},
	})
}

// A box that cuts off its text and has text in columns with a height shows the columns beside each other.
func TestHTMLReadsColumnsBesideEachOther(t *testing.T) {
	words := strings.Fields(strings.Repeat("your order is on its way to the shop in the main street ", 6))
	all := strings.Join(words, " ")
	for name, row := range map[string]struct {
		style string
		all   bool
	}{
		"two columns":             {"column-count:2;column-gap:20px;height:200px", true},
		"two columns, short name": {"columns:2;column-gap:20px;height:200px", true},
		"three columns":           {"column-count:3;column-gap:20px;height:240px", true},
		"too low for the text":    {"column-count:2;column-gap:20px;height:40px", false},
		"one column":              {"column-count:1;height:60px", false},
	} {
		text, removed := HTML(cutting("width:600px", `<div style="`+row.style+`">`+all+` goodbye</div>`))
		if !removed { // the text in them can go on to the next column at another place
			t.Errorf("%s: the flag is not set", name)
		}
		if !strings.HasPrefix(text, "your order is on") || strings.HasSuffix(text, "goodbye") != row.all {
			t.Errorf("%s: HTML = %q; want all of it: %v", name, text, row.all)
		}
	}
	text, removed := HTML(cutting("width:600px", `<div style="column-count:2;height:40px">`+all+` goodbye</div>`))
	if strings.Contains(text, "goodbye") || !removed {
		t.Errorf("past the last column: HTML = %q, %v", text, removed)
	}
	text, removed = HTML(cutting("width:400px;font:16px/20px Arial", `<div style="column-count:2;height:200px">Your order <span style="position:relative;left:300px">`+all+` goodbye</span></div>`))
	if strings.Contains(text, "goodbye") || !removed {
		t.Errorf("moved out of the last column: HTML = %q, %v", text, removed)
	}
}

// A font that comes with the message can make a space in ch or ex of any size. The text is then kept
// as if the font were an ordinary one, and the message has the flag.
func TestHTMLKeepsTextBesideASpaceInAFontOfTheMessage(t *testing.T) {
	const face = `<style>@font-face{font-family:Brand;src:url(b.woff2)}</style>`
	for _, style := range []string{"padding:1ex 2ch", "max-width:60ch", "padding-left:3ch"} {
		text, removed := HTML(face + `<div style="max-width:600px;overflow:hidden;font:16px/24px Brand,Arial"><div style="` + style + `">` + orderText + `</div></div>`)
		if text != orderText || !removed {
			t.Errorf("%s: HTML = %q, %v; want all of it and the flag", style, text, removed)
		}
	}
	if text, _ := HTML(face + `<div style="width:300px;overflow:hidden;font:16px/24px Brand,Arial"><div style="padding-left:60ch">one</div></div>`); strings.Contains(text, "one") {
		t.Errorf("a wide space: HTML = %q; want the text left out", text)
	}
}

// Many boxes in boxes at the right take more work than one message gets. The message then has the flag.
func TestHTMLFlagsWidthsItDoesNotWorkOut(t *testing.T) {
	nest := strings.Repeat(`<div style="float:right">`, 20) + strings.Repeat("<b>a</b> ", 20) + strings.Repeat("</div>", 20)
	src := strings.Repeat(`<div style="overflow:hidden;width:300px">`+nest+`</div>`, 100)
	if text, removed := HTML(src); !removed {
		t.Errorf("HTML = %d bytes, %v; want the flag", len(text), removed)
	}
}

// So do many boxes that are as wide as what is in them. All of the text is kept.
func TestHTMLFlagsBoxesAsWideAsTheirTextItDoesNotWorkOut(t *testing.T) {
	one := strings.Repeat(`<div style="columns:2;overflow:hidden;float:left">New `, 45) + "shoes" + strings.Repeat("</div>", 45)
	for n, flag := range map[int]bool{2: false, 20: true} {
		text, removed := HTML(strings.Repeat(one, n))
		if strings.Count(text, "shoes") != n || strings.Count(text, "New") != 45*n || removed != flag {
			t.Errorf("%d times: HTML = %d bytes, %v; want all of the text, %v", n, len(text), removed, flag)
		}
	}
}

// The price stands beside a picture in a card. When the work for the widths of a message ends and
// the price is read in a card that is too small for it, the message has the flag, also when that is
// where a card is read again or in a later window.
func TestHTMLFlagsAPriceBesideAPictureWhenTheWidthsEnd(t *testing.T) {
	const most = sizeSteps / sizeStep // how many elements are looked at for the widths
	icons := func(n int) string {
		return `<div style="overflow:hidden"><img style="float:left" width="10" height="10"><div style="float:left">` + strings.Repeat("<i></i>", n) + `</div></div>`
	}
	card := func(width, more string) string {
		return `<div class="card" style="width:` + width + `;height:200px;overflow:hidden;position:relative"><div style="width:600px"><div style="float:left">` +
			`<img width="200" height="30"></div><div style="float:left"><b>29 euro</b><i></i></div></div>` + more + `</div>Goodbye`
	}
	again := func(n int, width string) string {
		return `<!doctype html><div style="overflow:hidden">` + icons(n) + card(width, `<div style="position:absolute;bottom:0">New</div>`) + `</div>`
	}
	window := func(n int, width string) string {
		return `<!doctype html><style>@media (max-width:400px){.card{width:` + width + `!important}}</style>` + icons(n) + card("900px", "")
	}
	for name, src := range map[string]string{"read again": again(most-1, "200px"), "a later window": window(most*6/10, "200px")} {
		if text, removed := HTML(src); !removed || !strings.HasSuffix(text, "Goodbye") {
			t.Errorf("%s: HTML = %q, %v; want the flag", name, text, removed)
		}
	}
	checkAll(t, "read again, with room for the price", again(3, "900px"), "29 euro", "Goodbye")
	checkAll(t, "a later window, with room for the price", window(3, "350px"), "29 euro", "Goodbye")
}

// A box that is looked at more than once has the same width as the first time, with what is known
// about the tables in it by then.
func TestHTMLReadsTablesInBoxesTheSameEachTime(t *testing.T) {
	for name, row := range map[string]struct {
		src, want string
		removed   bool
	}{
		"a column that takes no room, in a float": {`<div style="overflow:hidden;float:left"><table cellspacing="0" cellpadding="0"><col><col style="visibility:collapse"><tr>` +
			`<td style="overflow:hidden">Blue<div style="width:0;white-space:nowrap">shoes for 29 euro</div></td><td><div style="width:300px"></div></td></tr></table></div>`, "Blue\nshoes", true},
		"a column that takes no room, in a table": {`<table style="table-layout:fixed;width:50%;overflow:hidden"><tr><td><table style="max-width:60%"><col><col style="visibility:collapse"><tr>` +
			`<td style="overflow:hidden">Shoes</td><td style="width:max-content"><table><tr><td width="50%"></td></tr></table></td></tr></table></td></tr></table>`, "Shoes", false},
		"the widths of the columns": {`<div style="overflow-x:hidden;width:80px;font-size:20px"><div style="position:absolute"></div><table><col style="visibility:collapse"><tr><td nowrap></td>` +
			`<td nowrap>New blue shoes here</td></tr></table></div>`, "New blue", true},
	} {
		if text, removed := HTML("<!doctype html>" + row.src); text != row.want || removed != row.removed {
			t.Errorf("%s: HTML = %q, %v; want %q, %v", name, text, removed, row.want, row.removed)
		}
	}
}

// Working out the widths of many products in tables in tables does not take more than a message gets.
func TestHTMLReadsManyProductsInTablesInTables(t *testing.T) {
	const products = 130
	one := strings.Repeat(`<table width="100%"><tr><td style="overflow:hidden">New</td><td style="overflow:hidden">`, 5) +
		strings.Repeat(`<div style="overflow:hidden">Blue shoes <b>29 euro</b></div>`, 3) + strings.Repeat("</td></tr></table>", 5)
	text, removed := HTML("<!doctype html>" + strings.Repeat(one, products))
	if n := strings.Count(text, "29 euro"); n != 3*products || removed {
		t.Errorf("HTML = %d of %d products, %v; want all of them", n, 3*products, removed)
	}
}
