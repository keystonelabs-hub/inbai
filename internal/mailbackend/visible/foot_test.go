// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"slices"
	"strings"
	"testing"
)

// shutCard is a card that is as high as what is in it and cuts off the rest.
func shutCard(in string) string {
	return `<div style="overflow:hidden;position:relative;border-radius:8px">` + in + `</div>`
}

// fixedCard is a card with a height or another style of its own that cuts off the rest.
func fixedCard(style, in string) string {
	return `<div style="overflow:hidden;position:relative;` + style + `">` + in + `</div>`
}

// atWidths gives each case at the width of a phone, a tablet and a desktop, and in a mail with
// a rule for phones, which is read once for each of them.
func atWidths(cases []boxCase) (all []boxCase) {
	for _, c := range cases {
		all = append(all, c, boxCase{c.name + ", rule for phones", `<style>@media (max-width:480px){.x{padding:4px}}</style>` + c.src})
		for _, width := range []string{"320px", "600px", "1200px"} {
			all = append(all, boxCase{c.name + ", " + width, `<div style="width:` + width + `">` + c.src + `</div>`})
		}
	}
	return all
}

const (
	placedLow = `<div style="position:absolute;top:30px;left:10px">MARKER</div>`
	threeRows = `<p>One line of text.</p><p>One more line.</p><p>The last line.</p>`
	badge     = `<span style="position:absolute;top:8px;right:8px;background:#b00;color:#fff">MARKER</span>`
)

func TestHTMLDropsPlacedTextBelowTheEndOfItsCard(t *testing.T) {
	in := func(style string) string {
		return `<div style="position:relative;` + style + `">New` + placedLow + `</div>`
	}
	checkBoxes(t, false, atWidths([]boxCase{
		{"below one line", shutCard("New" + placedLow)},
		{"written before the line", shutCard(placedLow + "New")},
		{"in an empty card", shutCard(placedLow)},
		{"in an empty card, without an offset", shutCard(`<div style="position:absolute">MARKER</div>`)},
		{"in an empty card, in the middle", shutCard(`<div style="position:absolute;top:50%;transform:translate(0,-50%)">MARKER</div>`)},
		{"below three lines, written before them", shutCard(`<div style="position:absolute;top:300px">MARKER</div>` + threeRows)},
		{"below a box with a height", shutCard(`<div style="height:100px"></div><div style="position:absolute;top:150px">MARKER</div>`)},
		{"below a picture with a height", shutCard(`<img src="a.png" width="280" height="100"><div style="position:absolute;top:150px">MARKER</div>`)},
		{"most of the line is below", shutCard(`<div style="line-height:18px">New</div><div style="position:absolute;top:14px">MARKER</div>`)},
		{"bottom", shutCard(`New<div style="position:absolute;bottom:-30px">MARKER</div>`)},
		{"margin", shutCard(`New<div style="position:absolute;top:0;margin-top:40px">MARKER</div>`)},
		{"below a table", shutCard(`<table><tr><td>New</td></tr></table><div style="position:absolute;top:60px">MARKER</div>`)},
		{"span", shutCard(`New<span style="position:absolute;top:30px">MARKER</span>`)},
		{"one level deeper", shutCard(`New<div>` + placedLow + `</div>`)},
		{"card in a card", `<div style="overflow:hidden">` + `<div style="position:relative">New` + placedLow + `</div></div>`},
		{"on the border", `<div style="overflow:hidden;position:relative;border-bottom:40px solid #ccc">New<div style="position:absolute;top:30px">MARKER</div></div>`},
		{"overflow clip", in("overflow:clip")},
		{"overflow hidden down", in("overflow-y:hidden")},
		{"overflow hidden across", in("overflow-x:hidden")},
		{"contain", in("contain:paint")},
		{"contain without a position", `<div style="contain:content">New` + placedLow + `</div>`},
		{"content-visibility", in("content-visibility:auto")},
		{"automatic height", in("overflow:hidden;height:auto")},
		{"greatest height", in("overflow:hidden;max-height:90px")},
		{"least height", in("overflow:hidden;min-height:9px")},
		{"inline block", in("overflow:hidden;display:inline-block")},
		{"flex", in("overflow:hidden;display:flex")},
		{"floating card", in("overflow:hidden;float:left")},
		{"fixed", `<div style="contain:paint">New<div style="position:fixed;top:30px">MARKER</div></div>`},
		{"fixed in a scaled card", `<div style="overflow:hidden;transform:scale(1)">New<div style="position:fixed;top:30px">MARKER</div></div>`},
		{"floating box in a card that does not grow", `<div style="overflow:clip">New<div style="float:left;clear:both;margin-top:30px">MARKER</div></div>`},
		{"scrolling card that is empty", `<div style="overflow:auto;position:relative">` + placedLow + `</div>`},
	}))
}

func TestHTMLKeepsPlacedTextInACard(t *testing.T) {
	photo := func(style string) string { return `<img src="a.png" style="display:block;` + style + `">` }
	at := func(style string) string { return `<div style="position:absolute;` + style + `">MARKER</div>` }
	middle := at("top:50%;left:50%;transform:translate(-50%,-50%)")
	checkBoxes(t, true, atWidths([]boxCase{
		{"beside three lines", shutCard(threeRows + at("top:20px;left:0"))},
		{"at the top", shutCard("New" + at("top:0"))},
		{"at the top right", shutCard(threeRows + at("top:0;right:0"))},
		{"at the bottom right", shutCard(threeRows + at("bottom:0;right:0"))},
		{"at the bottom, written first", shutCard(at("bottom:0;right:0") + threeRows)},
		{"a line that is mostly in the card", shutCard(`<div style="line-height:18px">New</div>` + at("top:6px"))},
		{"badge", shutCard(badge + threeRows)},
		{"badge without an offset", shutCard(`<span style="position:absolute">MARKER</span>` + threeRows)},
		{"badge in a cell", `<table cellpadding="10"><tr><td style="position:relative">` + shutCard(badge+threeRows) + `</td></tr></table>`},
		{"badge beside a table", shutCard(`<table cellpadding="12"><tr><td>New</td></tr></table>` + at("top:16px;right:0"))},
		{"in the padding", `<div style="overflow:hidden;position:relative;padding:30px">New` + at("top:40px") + `</div>`},
		{"in the padding below", `<div style="overflow:hidden;position:relative;padding-bottom:40px">New` + at("top:30px") + `</div>`},
		{"least height", `<div style="overflow:hidden;position:relative;min-height:60px">New` + at("top:30px") + `</div>`},
		{"on a picture with a height", shutCard(`<img src="a.png" width="280" height="200" style="display:block">` + at("top:150px"))},
		{"on a picture without a height", shutCard(photo("width:100%") + at("top:150px"))},
		{"at the end of a picture without a height", shutCard(photo("width:100%;max-width:600px;height:auto") + at("bottom:0;left:0;right:0"))},
		{"in the middle of a picture without a height", shutCard(photo("width:100%") + middle)},
		{"on a picture in a table", shutCard(`<table width="100%"><tr><td>` + photo("width:100%") + `</td></tr></table>` + at("top:120px"))},
		{"on a box with a height", shutCard(`<div style="height:100px;background:#eee"></div>` + at("top:60px"))},
		{"in the middle", shutCard(threeRows + middle)},
		{"over the whole card", shutCard(threeRows + at("top:0;bottom:0;left:0;right:0"))},
		{"on a floating box", shutCard(`<div style="float:left;height:120px;width:90px"></div>` + at("top:80px"))},
		{"floating box in a card that grows", `<div style="contain:paint">New<div style="float:left;clear:both;margin-top:30px">MARKER</div></div>`},
		{"card that does not hold it", `<div style="overflow:hidden">New` + at("top:200px") + `</div>`},
		{"card that cuts off nothing", `<div style="position:relative">New` + placedLow + `</div>`},
	}))
}

// What moves the end of the card, or the placed text in it, counts too.
func TestHTMLKeepsPlacedTextInACardThatMovesIt(t *testing.T) {
	checkBoxes(t, true, []boxCase{
		{"a margin that goes through the top of the card", `<div style="overflow:clip;position:relative"><p>New</p><div><p style="position:absolute;top:20%;right:0;margin:0">MARKER</p></div></div>`},
		{"a card that can be scrolled down", `<div style="overflow-x:hidden;position:relative">New<p>Shoes</p><div style="position:absolute;top:300px;bottom:300px;left:10px">MARKER</div></div>`},
		{"a card as high as the row it is in", `<div style="display:flex"><div style="contain:paint;transform:scale(1);flex:1"><div style="position:absolute;top:50%;left:50%">MARKER</div></div><div style="flex:1"><h2>New</h2></div></div>`},
		{"a title moved up by half its height", `<div style="overflow-y:hidden;position:relative"><h3 style="position:absolute;top:50%;transform:translateY(-50%);font-size:11px">MARKER</h3><div style="height:20px"></div></div>`},
	})
}

// A card that is read again starts with an empty label for the link around it, so an address
// that is written out in full is not added a second time.
func TestHTMLGivesTheAddressOfALinkedCardOnce(t *testing.T) {
	const address = "https://shop.example/new"
	got, _ := HTML(`<a href="` + address + `"><div style="overflow:hidden;position:relative">https://shop.exam<i style="position:absolute;top:0;right:0">ple/new</i></div></a>`)
	if got != address {
		t.Errorf("got %q, want %q", got, address)
	}
}

// The caption can take more than one line. It then starts higher up and still ends where the
// card ends, also in a card with a height.
func TestHTMLKeepsAllWordsOfACaptionAtTheBottom(t *testing.T) {
	const words = "Read more about the new chairs and tables for the garden"
	caption := `<div style="position:absolute;left:24px;right:24px;bottom:2px">` + words + `</div>`
	for name, src := range map[string]string{
		"card without a height": shutCard(`<div style="height:200px"></div>` + caption),
		"picture":               shutCard(`<img src="a.png" style="width:100%">` + caption),
		"card with a height":    `<div style="overflow:hidden;position:relative;height:200px">` + caption + `</div>`,
	} {
		if got, _ := HTML(`<div style="max-width:300px">` + src + `</div>`); got != words {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A placed text that is left out takes no other text with it.
func TestHTMLKeepsTheTextBesidePlacedText(t *testing.T) {
	for name, src := range map[string]string{
		"card":          shutCard(`<p>One</p>` + placedLow + placedLow + `<p>Two</p>`),
		"centred card":  `<div style="overflow:hidden;position:relative;display:flex;align-items:center"><p>One</p><p>Two</p><div style="position:absolute;top:90px">MARKER</div></div>`,
		"link and list": shutCard(`<a href="https://example.com/">One</a><ul><li>Two</li></ul><div style="position:absolute;top:120px">MARKER</div>`),
		"table":         shutCard(`<table><tr><td>One</td><td>Two</td></tr></table><div style="position:absolute;top:90px">MARKER</div>`),
	} {
		got, removed := HTML(src + "<p>after</p>")
		for _, want := range []string{"One", "Two", "after"} {
			if strings.Count(got, want) != 1 {
				t.Errorf("%s: %q is not once in %q", name, want, got)
			}
		}
		if name != "card" && (strings.Contains(got, "MARKER") || !removed) {
			t.Errorf("%s: %q, removed %v", name, got, removed)
		}
	}
}

// A card is read at most three times, also when it is in others.
func TestBudgetIsEnoughForManyCards(t *testing.T) {
	const in = `<p>Shoes in all sizes and colours.</p>`
	placed := `<span style="position:absolute;top:0;right:0">New</span>` + in
	flat := `<span>New</span>` + in
	deep := func(in string) string {
		return strings.Repeat(`<div style="overflow:hidden;position:relative">`, 40) + in + strings.Repeat(`</div>`, 40)
	}
	for name, src := range map[string][2]string{
		"beside each other": {strings.Repeat(shutCard(placed), 1000), strings.Repeat(shutCard(flat), 1000)},
		"in each other":     {strings.Repeat(deep(placed), 50), strings.Repeat(deep(flat), 50)},
	} {
		texts, removed, work := parts([]string{src[0]})
		plain, _, less := parts([]string{src[1]})
		if removed || strings.Count(texts[0], "New") != strings.Count(plain[0], "New") || slices.Contains(texts, "") {
			t.Errorf("%s: removed %v, %d of %d letters", name, removed, len(texts[0]), len(plain[0]))
		}
		if work > 4*less {
			t.Errorf("%s: %d steps, and %d without the placed boxes", name, work, less)
		}
	}
}

// A long newsletter with a badge on every card and rules for several screens is read whole.
func TestHTMLReadsALongNewsletterWithBadges(t *testing.T) {
	const cards = 900
	card := `<table width="600" align="center"><tr><td class="cell" style="padding:12px">` + shutCard(
		`<img src="a.png" width="280" height="160">`+
			`<span style="position:absolute;top:8px;right:8px;color:#ffffff;background:#bb0000">New</span>`+
			`<p style="margin:0">Shoes in all sizes and colours, now with 20 percent off.</p>`) + `</td></tr></table>`
	text, removed := HTML(`<style>.cell{font-size:14px}` +
		`@media (max-width:600px){.cell{padding:0!important}}` +
		`@media (max-width:480px){.cell{width:100%!important}}` +
		`@media (prefers-color-scheme:dark){.cell{background:#111111!important;color:#eeeeee!important}}</style>` +
		strings.Repeat(card, cards))
	if removed || strings.Count(text, "New") != cards || strings.Count(text, "Shoes in all") != cards {
		t.Errorf("removed %v, %d badges and %d texts of %d", removed, strings.Count(text, "New"), strings.Count(text, "Shoes in all"), cards)
	}
}

func TestHTMLDropsPlacedTextBelowUncertainCardBottom(t *testing.T) {
	checkBoxes(t, false, []boxCase{
		{"select in card without height", shutCard(`<select><option>Option A</option></select><div style="position:absolute;top:50px">MARKER</div>`)},
		{"grid with explicit short rows", shutCard(`<div style="display:grid;grid-template-rows:10px 10px"><div>Line one</div><div>Line two</div></div><div style="position:absolute;top:30px">MARKER</div>`)},
		{"grid-auto-rows in card without height", shutCard(`<div style="display:grid;grid-auto-rows:12px"><div>Line one</div><div>Line two</div></div><div style="position:absolute;top:30px">MARKER</div>`)},
		{"zoom not equal to 1", shutCard(`<div style="zoom:0.5;height:60px">Scaled</div><div style="position:absolute;top:50px">MARKER</div>`)},
		{"ruby annotation in card without height", shutCard(`<ruby>漢字<rt>かんじ</rt></ruby><div style="position:absolute;top:30px">MARKER</div>`)},
		{"img without width or height", shutCard(`<img src="photo.png"><div style="position:absolute;top:100px">MARKER</div>`)},
		{"img with var height", shutCard(`<img src="photo.png" width="200" style="height:var(--h)"><div style="position:absolute;top:100px">MARKER</div>`)},
		{"img with percent height", shutCard(`<img src="photo.png" width="200" style="height:50%"><div style="position:absolute;top:100px">MARKER</div>`)},
	})
	checkBoxes(t, true, []boxCase{
		{"select inside card with explicit height", `<div style="overflow:hidden;position:relative;height:100px"><select><option>Option A</option></select><div style="position:absolute;top:50px">MARKER</div></div>`},
		{"select inside card with sufficient min-height", `<div style="overflow:hidden;position:relative;min-height:80px"><select><option>Option A</option></select><div style="position:absolute;top:30px">MARKER</div></div>`},
		{"img with explicit width and height", shutCard(`<img src="photo.png" width="200" height="120"><div style="position:absolute;top:60px">MARKER</div>`)},
	})
}

func TestHTMLLooseTextGapAndFlexMarginTopAuto(t *testing.T) {
	checkBoxes(t, false, []boxCase{
		{"loose text in grid receives row-gap", `<div style="display:grid;row-gap:50px;height:60px;overflow:hidden">Intro<div>MARKER</div></div>`},
		{"loose text in flex column receives gap", `<div style="display:flex;flex-direction:column;gap:50px;height:60px;overflow:hidden">Intro<div>MARKER</div></div>`},
		{"margin-top auto in flex row with height", `<div style="overflow:hidden;height:60px"><div style="display:flex;height:100px"><div style="margin-top:auto">MARKER</div></div></div>`},
		{"margin-top auto in flex row with min-height", `<div style="overflow:hidden;height:60px"><div style="display:flex;min-height:100px"><div style="margin-top:auto">MARKER</div></div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"loose text in grid with room fits", `<div style="display:grid;row-gap:50px;height:120px;overflow:hidden">Intro<div>MARKER</div></div>`},
		{"loose text in flex column with room fits", `<div style="display:flex;flex-direction:column;gap:50px;height:120px;overflow:hidden">Intro<div>MARKER</div></div>`},
		{"margin-top auto in flex row with room fits", `<div style="overflow:hidden;height:120px"><div style="display:flex;height:100px"><div style="margin-top:auto">MARKER</div></div></div>`},
		{"margin-top auto inside same-height flex row fits", `<div style="display:flex;height:100px;overflow:hidden"><div style="margin-top:auto">MARKER</div></div>`},
	})
}

func TestHTMLAlignmentFreeRoomAndStackedRowBounds(t *testing.T) {
	checkBoxes(t, false, []boxCase{
		{"flex row align-items flex-end cut", `<div style="overflow:hidden;height:60px"><div style="display:flex;align-items:flex-end;height:100px"><div>MARKER</div></div></div>`},
		{"flex row align-items center cut", `<div style="overflow:hidden;height:60px"><div style="display:flex;align-items:center;height:140px"><div>MARKER</div></div></div>`},
		{"flex column justify-content flex-end cut", `<div style="overflow:hidden;height:60px"><div style="display:flex;flex-direction:column;justify-content:flex-end;height:100px"><div>MARKER</div></div></div>`},
		{"flex column justify-content center cut", `<div style="overflow:hidden;height:60px"><div style="display:flex;flex-direction:column;justify-content:center;height:140px"><div>MARKER</div></div></div>`},
		{"flex item align-self flex-end cut", `<div style="overflow:hidden;height:60px"><div style="display:flex;height:100px"><div style="align-self:flex-end">MARKER</div></div></div>`},
		{"flex item margin-top auto cut", `<div style="overflow:hidden;height:60px"><div style="display:flex;height:100px"><div style="margin-top:auto">MARKER</div></div></div>`},
		{"grid align-items end cut", `<div style="overflow:hidden;height:60px"><div style="display:grid;align-items:end;height:100px"><div>MARKER</div></div></div>`},
		{"grid align-content end cut", `<div style="overflow:hidden;height:60px"><div style="display:grid;align-content:end;height:100px"><div>MARKER</div></div></div>`},
		{"flex direct text align-items flex-end cut", `<div style="overflow:hidden;height:60px"><div style="display:flex;align-items:flex-end;height:100px">MARKER</div></div>`},
		{"flex row align-end with tall empty sibling", `<div style="overflow:hidden;height:60px"><div style="display:flex;align-items:flex-end"><div>MARKER</div><div style="height:100px"></div></div></div>`},
		{"flex row align-center with tall empty sibling", `<div style="overflow:hidden;height:60px"><div style="display:flex;align-items:center"><div>MARKER</div><div style="height:140px"></div></div></div>`},
		{"flex row align-self-end with tall empty sibling", `<div style="overflow:hidden;height:60px"><div style="display:flex"><div style="align-self:flex-end">MARKER</div><div style="height:100px"></div></div></div>`},
		{"flex row margin-top-auto with tall empty sibling", `<div style="overflow:hidden;height:60px"><div style="display:flex"><div style="margin-top:auto">MARKER</div><div style="height:100px"></div></div></div>`},
		{"grid row align-end with tall empty sibling", `<div style="overflow:hidden;height:60px"><div style="display:grid;grid-template-columns:100px 100px;align-items:end"><div>MARKER</div><div style="height:100px"></div></div></div>`},
		{"inline-block before tall sibling", `<div style="overflow:hidden;height:60px"><span style="display:inline-block">MARKER</span><span style="display:inline-block;height:100px"></span></div>`},
		{"inline-block after tall sibling", `<div style="overflow:hidden;height:60px"><span style="display:inline-block;height:100px"></span><span style="display:inline-block">MARKER</span></div>`},
		{"inline-block inside grid before tall sibling", `<div style="overflow:hidden;height:60px"><div style="display:grid"><div><span style="display:inline-block">MARKER</span><span style="display:inline-block;height:100px"></span></div></div></div>`},
		{"inline-block inside flex column before tall sibling", `<div style="overflow:hidden;height:60px"><div style="display:flex;flex-direction:column"><div><span style="display:inline-block">MARKER</span><span style="display:inline-block;height:100px"></span></div></div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"flex row align-items flex-end fits", `<div style="overflow:hidden;height:120px"><div style="display:flex;align-items:flex-end;height:100px"><div>MARKER</div></div></div>`},
		{"flex row align-items center fits", `<div style="overflow:hidden;height:100px"><div style="display:flex;align-items:center;height:100px"><div>MARKER</div></div></div>`},
		{"flex column justify-content flex-end fits", `<div style="overflow:hidden;height:120px"><div style="display:flex;flex-direction:column;justify-content:flex-end;height:100px"><div>MARKER</div></div></div>`},
		{"flex item align-self flex-end fits", `<div style="overflow:hidden;height:120px"><div style="display:flex;height:100px"><div style="align-self:flex-end">MARKER</div></div></div>`},
		{"grid align-items end fits", `<div style="overflow:hidden;height:120px"><div style="display:grid;align-items:end;height:100px"><div>MARKER</div></div></div>`},
		{"grid align-content end fits", `<div style="overflow:hidden;height:120px"><div style="display:grid;align-content:end;height:100px"><div>MARKER</div></div></div>`},
		{"flex align-items flex-end two lines fits", `<div style="overflow:hidden;height:100px;font:16px/20px Arial"><div style="display:flex;align-items:flex-end;height:100px"><div>Line one<br>MARKER</div></div></div>`},
	})
	// Text on an earlier line stays when a later line holds a pushed-down inline-block.
	got, rem := HTML(`<div style="overflow:hidden;height:60px;font:16px/20px Arial"><p style="margin:0">Order summary</p><span style="display:inline-block">MARKER</span><span style="display:inline-block;height:100px"></span></div>`)
	if !strings.Contains(got, "Order summary") || strings.Contains(got, "MARKER") || !rem {
		t.Errorf("got %q rem=%v; want Order summary kept and MARKER dropped with rem=true", got, rem)
	}
}

func TestHTMLLowBoxAtCardEndAndRareLineHeights(t *testing.T) {
	checkBoxes(t, false, []boxCase{
		{"last row height 48px in card without height", `<div style="overflow:hidden;width:200px;font:16px/20px Arial"><div style="display:flex;height:48px"><div>One two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen MARKER</div></div></div>`},
		{"last box max-height 20px in card max-height 140px", `<div style="overflow:hidden;width:200px;max-height:140px;font:16px/20px Arial"><div style="max-height:20px">One two three four five six seven eight nine ten eleven twelve MARKER</div></div>`},
		{"last box max-height 20px in row in card max-height 140px", `<div style="overflow:hidden;width:200px;max-height:140px;font:16px/20px Arial"><div style="display:flex"><div style="max-height:20px">One two three four five six seven eight nine ten eleven twelve MARKER</div></div></div>`},
		{"grid template-rows inside line-height 0", `<div style="overflow:hidden;height:20px"><div style="line-height:0"><div style="display:grid;grid-template-rows:20px"><div>Intro</div></div></div><div>MARKER</div></div>`},
		{"grid template-rows 40px empty inside line-height 0", `<div style="overflow:hidden;height:30px"><div style="line-height:0"><div style="display:grid;grid-template-rows:40px"><div></div></div></div><div>MARKER</div></div>`},
		{"grid auto-rows inside line-height 0", `<div style="overflow:hidden;height:20px"><div style="line-height:0"><div style="display:grid;grid-auto-rows:20px"><div>Intro</div></div></div><div>MARKER</div></div>`},
		{"nbsp line in floated box pushes flow-root below", `<div style="overflow:hidden;width:100px;height:20px;font:16px/20px Lato"><div style="float:left"><span style="line-height:40px">&nbsp;</span></div><div style="display:flow-root;width:98px">MARKER</div></div>`},
		{"nbsp line in inline-block box", `<div style="overflow:hidden;height:20px;font:16px/20px Arial"><div style="display:inline-block"><span style="line-height:20px">&nbsp;</span></div><div>MARKER</div></div>`},
		{"nbsp line in max-content box", `<div style="overflow:hidden;height:20px;font:16px/20px Arial"><div style="width:max-content"><div style="line-height:20px">&nbsp;</div></div><div>MARKER</div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"overflowing box followed by tall content stays", `<div style="overflow:hidden;width:200px;max-height:140px;font:16px/20px Arial"><div style="max-height:20px">One two three four five six MARKER</div><div style="height:100px"></div></div>`},
		{"grid template-rows inside line-height 0 with room fits", `<div style="overflow:hidden;height:80px"><div style="line-height:0"><div style="display:grid;grid-template-rows:40px"><div>Intro</div></div></div><div>MARKER</div></div>`},
	})
}

// A tall box can push down the text before it on its line, and that text is then left out again.
// What is in a box can be laid out with nothing of it written, and that has no such line.
func TestHTMLTallBoxOnALineInACard(t *testing.T) {
	const card = `<p>start</p><div style="font:14px/20px Arial;overflow:hidden;height:60px">`
	for _, c := range []struct{ name, src, want string }{
		{"left out, with text", `Our shop is open <span style="display:inline-block;height:100px;opacity:0">new</span></div>`, "start\n\nOur shop is open"},
		{"left out, in a table", `<table><tr><td>Our shop is open <span style="display:inline-block;height:100px;opacity:0">new</span></td></tr></table></div>`, "start\n\nOur shop is open"},
		{"left out, below a line", `Our shop<br>is open <span style="display:inline-block;height:100px;opacity:0">new</span></div>`, "start\n\nOur shop\nis open"},
		{"moved out of view", `Our shop is open <span style="display:inline-block;height:100px;transform:translate(-9000px,0)">new</span></div>`, "start\n\nOur shop is open"},
		{"in a box that is read again", `Our shop is open <span style="display:inline-block;overflow:hidden"><div style="max-height:80px"><span style="display:inline-block;height:100px"></span></div></span></div>`, "start"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got, removed := HTML(card + c.src + `<p>end</p>`); got != c.want+"\n\nend" || !removed {
				t.Errorf("HTML = %q, %v; want %q, true", got, removed, c.want+"\n\nend")
			}
		})
	}
}

// A line that is taken back for a box that is read again must not be written over.
func TestHTMLLineBeforeALinkThatIsReadAgain(t *testing.T) {
	const box = `<div style="height:100px">shop</div><div style="position:absolute"></div><div style="margin-top:-80px"></div>`
	for _, display := range []string{"inline-block", "inline-flex;flex-direction:column", "inline-grid", "inline-table"} {
		link := `Our shop is open all of this week <a href="https://ab.c" style="overflow:hidden;display:` + display + `">` + box + `</a>`
		for name, src := range map[string]string{"on a line": link, "in a table": `<table><tr><td>` + link + `</td></tr></table>`} {
			t.Run(display+" "+name, func(t *testing.T) {
				got, _ := HTML(`<p>start</p><div style="font:14px/20px Arial;overflow:hidden;height:50px">` + src + `</div><p>end</p>`)
				if want := "start\n\nOur shop is open all of this week\nshop\n(https://ab.c)\n\nend"; got != want {
					t.Errorf("HTML = %q, want %q", got, want)
				}
			})
		}
	}
}

// A block for a picture often has a line-height of 0, so that there is no space below the picture.
// Text in it gives a card no height.
func TestHTMLDropsTextOnLinesWithNoHeightInACard(t *testing.T) {
	const block = `<div style="line-height:0">`
	checkBoxes(t, false, atWidths([]boxCase{
		{"a block", shutCard(block + `MARKER</div>`)},
		{"a block with a small line-height", shutCard(`<div style="line-height:.01">MARKER</div>`)},
		{"a paragraph", shutCard(`<p style="margin:0;line-height:0px">MARKER</p>`)},
		{"several lines", shutCard(block + `Soft shoes<br>MARKER<br>Free returns</div>`)},
		{"a list", shutCard(`<ul style="margin:0;line-height:0"><li>Shoes<li>MARKER</ul>`)},
		{"the card itself", `<div style="overflow:hidden;line-height:0">MARKER</div>`},
		{"a table", shutCard(`<table cellpadding="0" cellspacing="0" style="line-height:0"><tr><td style="padding:0">MARKER</td></tr></table>`)},
		{"in a cell", `<table><tr><td>New</td><td>` + shutCard(block+`MARKER</div>`) + `</td></tr></table>`},
		{"in a row", `<div style="display:flex;align-items:center">` + shutCard(block+`MARKER</div>`) + `<p>Shoes</p></div>`},
		{"with placed text", shutCard(block + `MARKER</div><div style="position:absolute;top:0">New</div>`)},
		{"below the end of a low block", shutCard(`<div style="height:20px;line-height:2px">` + strings.Repeat("Shoes<br>", 30) + `MARKER</div>`)},
	}))
}

// A field stands on a line of the card and makes it no higher than text does.
func TestHTMLDropsTextPlacedBelowAFieldInACard(t *testing.T) {
	below := func(top string) string { return `<div style="position:absolute;top:` + top + `">MARKER</div>` }
	checkBoxes(t, false, atWidths([]boxCase{
		{"field", shutCard(`Name <input>` + below("30px"))},
		{"two buttons in a paragraph", shutCard(`<p><button>Yes</button> <button>No</button></p>` + below("62px"))},
		{"two fields with a label", shutCard(`<label>Name <input></label><br><label>Town <input></label>` + below("57px"))},
		{"groups in each other", shutCard(strings.Repeat(`<fieldset style="border:0;padding:0;margin:0">`, 3) + `New` + strings.Repeat(`</fieldset>`, 3) + below("70px"))},
		{"beside a floating button", shutCard(`New<button style="float:left">Yes</button>` + below("30px"))},
		{"two fields beside a floating text", shutCard(`<div style="float:right">Shoes<br>Boots<br>Socks<br>Hats</div><div><input></div><div><input></div>` + below("80px"))},
		{"in a table beside a floating text", shutCard(`<div style="float:right">Shoes<br>Boots<br>Socks<br>Hats</div><table><tr><td style="line-height:0"><input></td></tr></table>` + below("80px"))},
		{"in a card with a min-height", fixedCard("min-height:40px", `<div style="line-height:0"><input></div>`+below("45px"))},
		{"a low field on no line", shutCard(`<div style="line-height:0"><input style="height:4px;padding:0;border:0"></div>` + below("6px"))},
		{"a low field with a max-height on no line", shutCard(`<div style="line-height:0"><input style="height:30px;max-height:4px;padding:0;border:0"></div>` + below("6px"))},
		{"a field on no line that margins pull at", shutCard(`<div style="line-height:0"><input style="margin:-20px 0"></div><div style="position:absolute;bottom:0">MARKER</div>`)},
		{"text below a high field on no line", fixedCard("max-height:40px", `<div style="line-height:0"><input style="height:60px"></div><div>MARKER</div><div style="position:absolute;top:0;right:0">New</div>`)},
		{"text below two high fields on no lines", fixedCard("max-height:60px", `<div style="line-height:0"><input style="height:40px"></div><div style="line-height:0"><input style="min-height:40px"></div><div>MARKER</div><div style="position:absolute;top:0;right:0">New</div>`)},
		{"a field with a height by its own font", shutCard(`<div style="font-size:28px"><input style="height:3em"></div>` + below("60px"))},
		{"a list with a height by its own font", shutCard(`<div style="font-size:28px"><select style="height:2lh"><option>One</select></div>` + below("75px"))},
		{"a field with a height and a smaller max-height", shutCard(`<input style="height:90px;max-height:20px">` + below("60px"))},
		{"below a floating text and a field with a height", fixedCard("max-height:80px;line-height:20px", `<div style="float:left">Shoes<br>Boots<br>Socks<br>Hats</div><div><input style="height:60px"></div><div style="clear:left">MARKER</div>`)},
	}))
}

func TestHTMLKeepsTextOnLinesWithNoHeight(t *testing.T) {
	const block = `<div style="line-height:0">`
	checkBoxes(t, true, atWidths([]boxCase{
		{"no card", block + `MARKER</div>`},
		{"a part of a line", shutCard(`<p>Take the <span style="line-height:0">MARKER</span> bus</p>`)},
		{"all of a line", shutCard(`<p><span style="line-height:0">MARKER</span></p>`)},
		{"a footnote mark", shutCard(`<p>Ten kroner<sup style="line-height:0">MARKER</sup></p>`)},
		{"beside a picture", shutCard(block + `<img src="cid:shoes" width="60" height="40"> MARKER</div>`)},
		{"beside a picture with no height in the mail", shutCard(block + `<img src="cid:shoes" width="60"> MARKER</div>`)},
		{"below a picture with no height in the mail", shutCard(block + `<img src="cid:shoes" width="200" style="display:block">MARKER</div>`)},
		{"beside a field", shutCard(block + `<input> MARKER</div>`)},
		{"below a field", shutCard(`<input value="Shoes">` + block + `MARKER</div>`)},
		{"placed beside a field with a height", shutCard(`<input style="height:60px"><div style="position:absolute;top:30px;right:0">MARKER</div>`)},
		{"placed beside a field with the font around it", shutCard(`<div style="font-size:28px"><input style="font:inherit;height:3em"></div><div style="position:absolute;top:60px;right:0">MARKER</div>`)},
		{"placed beside a field with a height by its own font", shutCard(`<div style="font-size:8px"><input style="height:3em"></div><div style="position:absolute;top:20px;right:0">MARKER</div>`)},
		{"placed beside a field with a min-height", shutCard(block + `<input style="min-height:60px"></div><div style="position:absolute;top:30px">MARKER</div>`)},
		{"placed beside a field", shutCard(block + `Name</div><input><div style="position:absolute;top:0;right:0">MARKER</div>`)},
		{"placed over a field that a small margin pulls at", shutCard(block + `<input style="margin:-2px 0"></div><div style="position:absolute;top:0">MARKER</div>`)},
		{"below a high field on no line", fixedCard("max-height:90px", block+`<input style="height:60px"></div><div>MARKER</div><div style="position:absolute;top:0;right:0">New</div>`)},
		{"below two fields", shutCard(`<p><input></p><p><input></p>` + block + `MARKER</div>`)},
		{"at the end of a low block", shutCard(`<div style="height:20px;line-height:2px">` + strings.Repeat("Shoes<br>", 9) + `MARKER</div>`)},
		{"in a button", shutCard(block + `<a href="https://example.com" style="display:inline-block;padding:12px 20px">MARKER</a></div>`)},
		{"with a line-height of its own", shutCard(block + `<span style="line-height:20px">MARKER</span></div>`)},
		{"in a block with a line-height of its own", shutCard(block + `<p style="line-height:20px">MARKER</p></div>`)},
		{"in a card with space around it", fixedCard("padding:20px", block+`MARKER</div>`)},
		{"in a card with a height", fixedCard("height:40px", `<p style="margin:10px 0;line-height:0">MARKER</p>`)},
		{"below buttons", shutCard(`<button>Yes</button> <button>No</button>` + block + `MARKER</div>`)},
		{"below a line and buttons", shutCard(`<p>Shoes</p><button>Yes</button>` + block + `MARKER</div>`)},
		{"in a cell with cellpadding", shutCard(`<table cellpadding="10"><tr><td style="line-height:0">MARKER</td></tr></table>`)},
		{"above other text", shutCard(`<div style="line-height:0;padding-top:10px">MARKER</div><p>Shoes</p>`)},
		{"below other text", shutCard(`<p>Shoes</p><p>Boots</p>` + block + `MARKER</div>`)},
		{"beside a card in a row", `<div style="display:flex;align-items:center">` + shutCard(block+`New</div>`) + `<p>MARKER</p></div>`},
		{"after a card", shutCard(block+`New</div>`) + `<p>MARKER</p>`},
		{"placed on a box around the card, beside a block", `<div style="position:relative;height:80px"><div style="overflow:hidden"><div style="line-height:.01">New</div><div style="position:absolute;line-height:20px">MARKER</div></div></div>`},
		{"placed on a box around the card", `<div style="position:relative;height:80px"><div style="overflow:hidden"><table cellpadding="0" cellspacing="0"><tr><td style="line-height:.01">New</td><td><div style="position:absolute;line-height:20px">MARKER</div></td></tr></table></div></div>`},
	}))
}
