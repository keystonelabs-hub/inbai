// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"fmt"
	"strings"
	"testing"
)

// The parts of a card with a picture and a text beside each other.
const (
	photo = `<img src="a.png" width="120" height="90">`
	// photoBox is a box of its own that keeps its width.
	photoBox = `<div style="flex:none;width:120px">` + photo + `</div>`
)

// story is a text of that many short words, each with its number.
func story(words int) string {
	var b strings.Builder
	for i := range words {
		fmt.Fprintf(&b, "%s%d ", []string{"we", "ship", "your", "order", "on", "Monday"}[i%6], i)
	}
	return b.String()
}

// missing is the words of story that are not in what is read of src.
func missing(src string, words int) (lost []string) {
	text, _ := HTML("<p>start</p>" + src)
	seen := map[string]bool{}
	for _, w := range strings.Fields(text) {
		seen[w] = true
	}
	for _, w := range strings.Fields(story(words)) {
		if !seen[w] {
			lost = append(lost, w)
		}
	}
	return lost
}

// checkStory reads each page, which has story(39) in it, and checks that all of it is kept.
func checkStory(t *testing.T, cases []boxCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if lost := missing(c.src, 39); len(lost) > 0 {
				t.Errorf("%d of 39 words are missing: %v", len(lost), lost)
			}
		})
	}
}

func card(style, in string) string {
	return `<div style="overflow:hidden;` + style + `">` + in + `</div>`
}

func flexRow(style, in string) string {
	return `<div style="display:flex;` + style + `">` + in + `</div>`
}

func oneRow(attrs, in string) string {
	return `<table ` + attrs + `><tr>` + in + `</tr></table>`
}

// The text beside a picture wraps in the room that is left, so none of it is past the edge.
func TestHTMLKeepsTextBesideAPicture(t *testing.T) {
	text := `<div>` + story(39) + `</div>`
	cell := `<td>` + story(39) + `</td>`
	const wide, most = "width:400px", "max-width:600px"
	checkStory(t, []boxCase{
		{"flex row", card(wide, flexRow("", photo+text))},
		{"flex row, greatest width", card(most, flexRow("", photo+text))},
		{"flex row, picture in a box", card(wide, flexRow("", photoBox+text))},
		{"flex row, picture in a box without a width", card(wide, flexRow("", `<div>`+photo+`</div>`+text))},
		{"table row", card(wide, oneRow("", `<td>`+photo+`</td>`+cell))},
		{"table row, greatest width", card(most, oneRow("", `<td>`+photo+`</td>`+cell))},
		{"table row as wide as the card", card(most, oneRow(`width="100%" cellpadding="0" cellspacing="0"`, `<td width="120">`+photo+`</td>`+cell))},
		{"table row with cells in percent", card(wide, oneRow(`width="100%"`, `<td width="30%">`+photo+`</td><td width="70%">`+story(39)+`</td>`))},

		{"in the middle", card(wide, flexRow("align-items:center", photo+text))},
		{"at the top", card(wide, flexRow("align-items:flex-start", photo+text))},
		{"at the bottom", card(wide, flexRow("align-items:flex-end", photo+text))},
		{"middle, round corners", card(most+";border-radius:12px", flexRow("align-items:center;gap:16px", photoBox+text))},
		{"cell in the middle", card(wide, oneRow("", `<td valign="middle">`+photo+`</td><td valign="middle">`+story(39)+`</td>`))},

		{"picture last", card(wide, flexRow("", text+photoBox))},
		{"picture last in a table", card(wide, oneRow("", cell+`<td>`+photo+`</td>`))},
		{"picture on both sides", card("width:600px", flexRow("", photoBox+text+photoBox))},
		{"row the other way round", card(wide, flexRow("flex-direction:row-reverse", photoBox+text))},
		{"other order", card(wide, flexRow("", `<div style="flex:none;width:120px;order:2">`+photo+`</div>`+text))},
		{"at the end of the row", card(wide, flexRow("justify-content:flex-end", photoBox+text))},
		{"room between", card(wide, flexRow("justify-content:space-between", photoBox+text))},
		{"something placed over the row", card(wide, flexRow("position:relative", photoBox+text+`<b style="position:absolute;top:0;left:0">new</b>`))},

		{"text that grows", card(wide, flexRow("", photoBox+`<div style="flex:1">`+story(39)+`</div>`))},
		{"text that grows from its own width", card(wide, flexRow("", photoBox+`<div style="flex:1 1 auto">`+story(39)+`</div>`))},
		{"a heading and a text", card(wide, flexRow("", photoBox+`<div style="flex:1;padding-left:16px"><h3>News</h3><p>`+story(39)+`</p></div>`))},
		{"a link in it", card(wide, flexRow("", photoBox+`<div><a href="https://example.com/">Read</a> <b>more</b> `+story(39)+`</div>`))},
		{"a small table in it", card(wide, flexRow("", photoBox+`<div><table><tr><td>`+story(39)+`</td></tr></table></div>`))},

		{"padding of the card in percent", card(most+";padding:5%", flexRow("align-items:center", photoBox+text))},
		{"padding of the row in percent", card(most, flexRow("padding:0 4%", photoBox+text))},
		{"space in percent", card(most, flexRow("gap:4%", photoBox+text))},
		{"space in parts of the window", card(most, flexRow("gap:2vw", photoBox+text))},
		{"picture box in percent", card(most, flexRow("", `<div style="flex:none;width:30%"><img src="a.png" width="60" height="60"></div>`+text))},
		{"picture box in parts of the window", card(most, flexRow("", `<div style="flex:none;width:20vw"><img src="a.png" width="60" height="60"></div>`+text))},
		{"card in percent", card("width:90%", flexRow("", photoBox+text))},

		{"card with room enough below", card(wide+";height:400px", flexRow("", photoBox+text))},
	})
	for _, width := range []int{320, 390, 600, 768, 1440, 1920} {
		size := fmt.Sprintf("width:%dpx", width)
		checkStory(t, []boxCase{
			{"flex row, " + size, card(size, flexRow("align-items:center", photoBox+text))},
			{"table row, " + size, card(size, oneRow("", `<td>`+photo+`</td>`+cell))},
		})
	}
}

// A box that does not get narrower runs past the edge, and its text with it.
func TestHTMLDropsTextPastTheEdgeOfARow(t *testing.T) {
	const wide = "width:400px"
	text := story(60) + "MARKER"
	row := func(item, in string) string {
		return card(wide, flexRow("", photoBox+`<div style="`+item+`">`+in+`</div>`))
	}
	long := strings.Repeat("a", 150) + "MARKER"
	checkBoxes(t, false, []boxCase{
		{"one line", row("white-space:nowrap", text)},
		{"one line inside", row("", `<p style="white-space:nowrap">`+text+`</p>`)},
		{"one long word", row("", long)},
		{"one long word in a cell", card(wide, oneRow("", `<td>`+photo+`</td><td>`+long+`</td>`))},
	})
}

// A style or something in the box can keep it wider than that room, or move it. Then the last
// words of a line are past the edge.
func TestHTMLDropsTheEndOfALinePastTheEdgeOfARow(t *testing.T) {
	const wide = "width:400px"
	flex := func(item, in string) string {
		return card(wide, flexRow("", photoBox+`<div style="`+item+`">`+in+story(39)+`</div>`))
	}
	for _, c := range []boxCase{
		{"flex none", flex("flex:none", "")},
		{"no shrink", flex("flex-shrink:0", "")},
		{"no shrink in the short form", flex("flex:1 0 auto", "")},
		{"one line in a cell", card(wide, oneRow("", `<td>`+photo+`</td><td nowrap>`+story(39)+`</td>`))},
		{"least width", flex("min-width:390px", "")},
		{"width of its own", flex("flex-shrink:0;width:390px", "")},
		{"width before it shrinks", flex("flex:0 0 390px", "")},
		{"moved to the side", flex("position:relative;left:120px", "")},
		{"moved by a transform", flex("transform:translateX(120px)", "")},
		{"wide picture in it", flex("", `<img src="a.png" width="390" height="10">`)},
		{"wide box in it", flex("", `<div style="width:390px">wide</div>`)},
		{"wide line in it", flex("", `<hr width="390">`)},
		{"wide table in it", flex("", `<table width="390"><tr><td>wide</td></tr></table>`)},
		{"box as wide as its text in it", flex("", `<div style="width:max-content">one line that is as wide as all of its words together</div>`)},
		{"wide border on a picture in it", flex("", `<img src="a.png" width="20" height="20" border="150">`)},
		{"text moved in", flex("text-indent:350px", "")},
	} {
		t.Run(c.name, func(t *testing.T) {
			if len(missing(c.src, 39)) == 0 {
				t.Error("every word is kept, also those past the edge")
			}
		})
	}
}

// Text in a narrow box takes more lines, and those below the end of the card are cut off.
func TestHTMLDropsTextBelowTheEndOfARow(t *testing.T) {
	const low = "width:400px;height:100px"
	text := story(60) + "MARKER"
	item := `<div>` + text + `</div>`
	cells := `<td>` + photo + `</td><td>` + text + `</td>`
	checkBoxes(t, false, []boxCase{
		{"flex row", card(low, flexRow("", photoBox+item))},
		{"table row", card(low, oneRow("", cells))},
		{"greatest height", card("width:400px;max-height:100px", flexRow("", photoBox+item))},
		{"greatest width", card("max-width:600px;height:80px", flexRow("", photoBox+item))},
		{"in the middle", card(low, flexRow("align-items:center", photoBox+item))},
		{"picture last", card(low, flexRow("", item+photoBox))},
		{"row the other way round", card(low, flexRow("flex-direction:row-reverse", photoBox+item))},
		{"other order", card(low, flexRow("", `<div style="flex:none;width:120px;order:2">`+photo+`</div>`+item))},
		{"at the end of the row", card(low, flexRow("justify-content:flex-end", photoBox+item))},
		{"space between", card(low, flexRow("gap:10%", photoBox+item))},
		{"space in parts of the window", card(low, flexRow("gap:2vw", photoBox+item))},
		{"something placed over the row", card(low, flexRow("position:relative", photoBox+item+`<b style="position:absolute;top:0;left:0">new</b>`))},
		{"the row has the height", card("width:400px", `<div style="display:flex;height:100px;overflow:hidden">`+photoBox+item+`</div>`)},
		{"two lines", card("width:400px", flexRow("", photoBox+`<div><div style="display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden">`+text+`</div></div>`))},
		{"below the row", card(low, flexRow("", photoBox+`<div>`+story(60)+`</div>`)+`<p>MARKER</p>`)},
		{"below a table row", card(low, oneRow("", `<td>`+photo+`</td><td>`+story(60)+`</td>`)+`<p>MARKER</p>`)},
		{"below the row, moved up a little", card(low, flexRow("", photoBox+`<div>`+story(60)+`</div>`)+`<p style="margin-top:-20px">MARKER</p>`)},
		{"beside a float", card(low, `<img src="a.png" width="100" height="90" style="float:left">`+flexRow("", photoBox+item))},
		{"rows that wrap", card(low, flexRow("flex-wrap:wrap", photoBox+item))},
		{"a column", card(low, flexRow("flex-direction:column", photoBox+item))},
	})
	checkBoxes(t, true, []boxCase{
		{"text that fits", card(low, flexRow("", photoBox+`<div>Your order is on its way MARKER</div>`))},
		{"below a row that fits", card("width:400px;height:200px", flexRow("", photoBox+`<div>Your order is on its way</div>`)+`<p>MARKER</p>`)},
		{"below a row without a height", card("width:400px", flexRow("", photoBox+item)+`<p>MARKER</p>`)},
	})
}

// A long message has many rows. Each is read, and the text after them too.
func TestHTMLReadsManyRows(t *testing.T) {
	row := flexRow("", photo+`<div>`+strings.Repeat("some words here ", 40)+`</div>`)
	const rows = 1500
	text, _ := timed(t, card("width:400px", strings.Repeat(row, rows)+"<p>The end</p>")+"<p>after</p>")
	if !strings.Contains(text, "The end") || !strings.Contains(text, "after") {
		t.Error("the text after the rows is missing")
	}
	if words := len(strings.Fields(text)); words < rows*80 {
		t.Errorf("only %d words are kept", words)
	}
	deep := strings.Repeat(`<table><tr><td>`, 60) + "MARKER" + strings.Repeat(`</td></tr></table>`, 60)
	if text, _ := timed(t, card("width:400px", flexRow("", photoBox+`<div>`+story(39)+`</div>`)+deep)); !strings.Contains(text, "MARKER") {
		t.Error("the text in the inner table is missing")
	}
}

// The work for a row grows with the number of boxes in it and no faster.
func TestHTMLReadsARowOfManyBoxes(t *testing.T) {
	large(t)
	const boxes = 200000
	many := strings.Repeat("<p>a", boxes)
	for _, style := range []string{"align-items:center", "flex-wrap:wrap;align-items:center"} {
		if text, _ := timed(t, card("width:400px;height:100px", flexRow(style, many))+"<p>after</p>"); !strings.Contains(text, "after") {
			t.Errorf("%q: the text after the row is missing", style)
		}
	}
}

func TestFlexShorthand(t *testing.T) {
	unknown := [3]string{opaqueValue, opaqueValue, opaqueValue}
	for _, c := range []struct {
		name, val string
		want      [3]string // flex-grow, flex-shrink and flex-basis
	}{
		{"flex", "none", [3]string{"0", "0", "auto"}},
		{"flex", "auto", [3]string{"1", "1", "auto"}},
		{"flex", "1", [3]string{"1", "1", "0px"}},
		{"flex", "2 3", [3]string{"2", "3", "0px"}},
		{"flex", "0 0 48px", [3]string{"0", "0", "48px"}},
		{"flex", "30% 1", [3]string{"1", "1", "30%"}},
		{"flex", "1 2 3 4", unknown},
		{"flex", "1 fast", unknown},
		{"flex", "0 0 -48px", unknown},
		{"flex-basis", "48px", [3]string{"", "", "48px"}},
		{"flex-basis", "2", unknown},
		{"flex-shrink", "0", [3]string{"0", "0", ""}},
		{"flex-shrink", "0 1", unknown},
		{"flex-shrink", "-1", unknown},
	} {
		if got := flexDecl(c.name, strings.Fields(c.val)); got != c.want {
			t.Errorf("%s: %s is read as %q, want %q", c.name, c.val, got, c.want)
		}
	}
}

func TestVerticalAlignAboveTheLine(t *testing.T) {
	for val, want := range map[string]string{"4px": "4px", "-0.2em": "-0.2em", "50%": "50%", "0": "baseline", "initial": "baseline", "middle": "middle", "top": "top"} {
		got := parseDecls("vertical-align:"+val, nil)
		if len(got) != 1 || got[0].p != pVAlign || got[0].v != want {
			t.Errorf("vertical-align: %s is read as %v, want %s", val, got, want)
		}
	}
}

func TestWidestLetter(t *testing.T) {
	for _, r := range "aijMW5%\u00c6\u00df\u0436\u20ac\u4e2d" {
		if most, ok := widest(r, false); !ok || most < runeWidth(r)*1.2 {
			t.Errorf("%q is at most %v wide, known: %v, and %v in a narrow font", r, most, ok, runeWidth(r))
		}
	}
	small, _ := widest('a', false)
	if large, _ := widest('a', true); small >= large {
		t.Errorf("a small letter is at most %v wide, and %v when it can become a large one", small, large)
	}
	for _, r := range "\u00AD\u034F\u200B\u200D\u202A\u2060\uFE00\uFEFF" {
		if most, ok := widest(r, false); !ok || most != 0 {
			t.Errorf("%U: %v %t, want no room", r, most, ok)
		}
	}
	// A mark on a letter can move it to another font, and one can ask for a sign as a picture.
	for _, r := range "\u0301\u0336\u1AB0\uFE0F\u0605\u06DD\u20DD\uFE24\u0E31" {
		if _, ok := widest(r, false); ok {
			t.Errorf("%U has a known width", r)
		}
	}
	for _, r := range "\u05D0\u05E9\u05F4" {
		if most, ok := widest(r, false); !ok || most < 0.9 {
			t.Errorf("Hebrew %U: got %v, %v; want >= 0.9 known", r, most, ok)
		}
	}
	for _, r := range "\u0627\u0635\u0644\u0660\u06AA\u06D2" {
		if most, ok := widest(r, false); !ok || most < 1.5 {
			t.Errorf("Arabic %U: got %v, %v; want >= 1.5 known", r, most, ok)
		}
	}
	if _, ok := widest('\u0E01', false); ok {
		t.Error("the width of an unmeasured Thai letter is taken as known")
	}
}

func TestHTMLKeepsHebrewAndArabicInCenteredRow(t *testing.T) {
	hebrew := "שלום וברכה ההזמנה שלך ארוזה ונשלחה היום מהמחסן שלנו ותגיע אליך מחר בבוקר"
	arabic := "مرحبا طلبك تم تجهيزه وشحنه اليوم من مستودعنا وسيصل إليك غدا صباحا بإذن الله"
	for _, tc := range []struct{ name, text, align string }{
		{"hebrew centered", hebrew, "align-items:center"},
		{"hebrew bottom", hebrew, "align-items:flex-end"},
		{"arabic centered", arabic, "align-items:center"},
		{"arabic bottom", arabic, "align-items:flex-end"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := card("width:360px;font:16px/20px Arial", flexRow(tc.align, `<img src="a.png" width="100" height="80"><div>`+tc.text+`</div>`))
			got, rem := HTML(src)
			if rem || !strings.Contains(got, tc.text) {
				t.Errorf("got %q rem=%v; want full text kept", got, rem)
			}
		})
	}
}

func TestHTMLCenteredWrappedTitleAndFlexRoomSharing(t *testing.T) {
	title := "Order confirmation and delivery details for your recent purchase with us"
	got, rem := HTML(`<div style="overflow:hidden;width:340px;font:16px/20px Arial"><div style="display:flex;align-items:center;justify-content:space-between"><div>` + title + `</div><div style="flex:none">New</div></div></div>`)
	if rem || !strings.Contains(got, title) || !strings.Contains(got, "New") {
		t.Errorf("centered wrapped title with badge: got %q rem=%v; want title and badge kept", got, rem)
	}
	// Explicit table spacing/padding is accounted for without rejecting the row.
	if lost := missing(card("width:400px", oneRow(`cellspacing="8" cellpadding="4"`, `<td><img src="a.png" width="80" height="80"></td><td>`+story(39)+`</td>`)), 39); len(lost) > 0 {
		t.Errorf("table with cellspacing/cellpadding lost %d words: %v", len(lost), lost)
	}
	// Flex row room sharing places content below accurately and clips lines past the card end.
	checkBoxes(t, false, []boxCase{
		{"flex row with anonymous text item", `<div style="font:14px/20px Arial;overflow:hidden;width:200px;height:100px"><p>One two</p><div style="display:flex"><div style="flex:1">Your parcel is coming</div>Track it here now</div><p>MARKER</p></div>`},
		{"flex row with two element items", `<div style="font:14px/20px Arial;overflow:hidden;width:200px;height:100px"><p>One two</p><div style="display:flex"><div style="flex:1">Your parcel is coming</div><div>Track it here now</div></div><p>MARKER</p></div>`},
		{"flex row proportional shrink", `<div style="font:14px/20px Arial;overflow:hidden;width:200px;height:100px"><p>One two</p><div style="display:flex"><div style="flex:0 1 auto">Your parcel is coming soon</div><div style="flex:0 2 auto">Track it here now please</div></div><p>MARKER</p></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"flex row room sharing with enough height", `<div style="font:14px/20px Arial;overflow:hidden;width:200px;height:120px"><p>One two</p><div style="display:flex"><div style="flex:1">Your parcel is coming</div>Track it here now</div><p>MARKER</p></div>`},
		{"flex row room sharing with zero paragraph margin", `<div style="font:14px/20px Arial;overflow:hidden;width:200px;height:100px"><p style="margin:0">One two</p><div style="display:flex"><div style="flex:1">Your parcel is coming</div>Track it here now</div><p style="margin:0">MARKER</p></div>`},
	})
}
