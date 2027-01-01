// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"slices"
	"strconv"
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
	large(t)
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

// low is a text placed from the bottom of its card, with lines before the MARKER and after it.
func low(style string, before, after int) string {
	return `<div style="position:absolute;left:0;line-height:20px;` + style + `">` +
		strings.Repeat("Soft shoes<br>", before) + "MARKER" + strings.Repeat("<br>Free returns", after) + `</div>`
}

func TestHTMLDropsTextPlacedPastTheBottomOfACardWithAHeight(t *testing.T) {
	const card = "height:100px"
	checkBoxes(t, false, atWidths([]boxCase{
		{"just below the edge", fixedCard(card, "<p>New</p>"+low("bottom:-20px", 0, 0))},
		{"the last of three lines", fixedCard(card, "<p>New</p>"+low("bottom:-20px", 2, 0))},
		{"the last two of three lines", fixedCard(card, "<p>New</p>"+low("bottom:-40px", 1, 1))},
		{"all three lines", fixedCard(card, "<p>New</p>"+low("bottom:-60px", 0, 2))},
		{"a top of the whole height", fixedCard(card, "<p>New</p>"+low("top:101%", 0, 0))},
		{"a top of nearly the whole height", fixedCard(card, "<p>New</p>"+low("top:80%", 1, 0))},
		{"above the top edge", fixedCard(card, "<p>New</p>"+low("bottom:0", 0, 5))},
		{"in a card in a row", fixedCard(card+";display:flex", "<p>New</p>"+low("bottom:-20px", 0, 0))},
		{"in a cell", `<table><tr><td>New</td><td>` + fixedCard(card, "Shoes"+low("bottom:-20px", 0, 0)) + `</td></tr></table>`},
		{"below the border", fixedCard(card+";box-sizing:border-box;border:10px solid #ccc", "<p>New</p>"+low("bottom:-20px", 0, 0))},
		{"past half of the card", fixedCard(card, "<p>New</p>"+low("bottom:0;max-height:50%;overflow:hidden", 3, 0))},
		{"past half of the card, from the top", fixedCard(card, "<p>New</p>"+low("top:0;max-height:50%;overflow:hidden", 3, 0))},
		{"past a height of half of the card", fixedCard(card, "<p>New</p>"+low("bottom:0;height:50%;overflow:hidden", 3, 0))},
		{"past half of a card that is as high as its text", fixedCard("line-height:50px", "New<br>Shoes"+low("bottom:0;max-height:50%;overflow:hidden", 3, 0))},
		{"above a small card in the card", fixedCard(card, "<p>New</p>"+`<div style="position:absolute;bottom:0;overflow:hidden">Shoes`+low("bottom:0", 0, 3)+`</div>`)},
	}))
}

func TestHTMLKeepsTextPlacedAtTheBottomOfACardWithAHeight(t *testing.T) {
	const card = "height:100px"
	lines := strings.Repeat("Soft shoes<br>", 12)
	checkBoxes(t, true, atWidths([]boxCase{
		{"at the edge", fixedCard(card, "<p>New</p>"+low("bottom:0", 0, 0))},
		{"above lines past the edge", fixedCard(card, "<p>New</p>"+low("bottom:-40px", 0, 2))},
		{"after more lines than fit", fixedCard(card, lines+low("bottom:0", 0, 0))},
		{"before more lines than fit", fixedCard(card, low("bottom:0", 0, 0)+lines)},
		{"the last of more lines than fit", fixedCard(card, "<p>New</p>"+low("bottom:0", 11, 0))},
		{"a badge a little above the edge", fixedCard(card, "<p>New</p>"+low("bottom:10px;right:10px", 0, 0))},
		{"a button", fixedCard("height:200px", `<h2>Shoes</h2><p>For the winter</p><div style="position:absolute;bottom:0;left:0"><a href="https://example.com" style="display:inline-block;padding:10px 20px">MARKER</a></div>`)},
		{"a button after a long text", fixedCard("height:200px", lines+lines+`<div style="position:absolute;bottom:10px;left:0"><a href="https://example.com" style="display:inline-block;padding:10px 20px">MARKER</a></div>`)},
		{"a caption over a picture", fixedCard("height:200px", `<img src="cid:shoes" width="100%">`+low("bottom:0;right:0", 0, 0))},
		{"a caption below a picture with a height", fixedCard("height:200px", `<p>New</p><div style="position:absolute;bottom:0;left:0"><img src="cid:shoes" width="80" height="60"><br>MARKER</div>`)},
		{"a top in percent", fixedCard(card, "<p>New</p>"+low("top:60%", 0, 0))},
		{"a top in percent after more lines than fit", fixedCard(card, lines+low("top:50%", 0, 0))},
		{"in a card in a row", fixedCard(card+";display:flex", "<p>New</p>"+low("bottom:40px", 0, 0))},
		{"in a card in a row that is as high as its text", shutCard(`<div style="display:flex;position:relative"><p style="line-height:60px">New</p>` + low("bottom:30px", 0, 0) + `</div>`)},
		{"in the space around the text", fixedCard("height:60px;padding:20px", lines+low("bottom:0", 0, 0))},
		{"in a card that counts from a box around it", `<div style="position:relative;height:300px"><div style="overflow:hidden;height:100px">New` + low("bottom:0", 0, 0) + `</div></div>`},
		{"in half of the card", fixedCard(card, "<p>New</p>"+low("bottom:0;max-height:50%;overflow:hidden", 1, 0))},
		{"in half of the card, with space around it", fixedCard(card, "<p>New</p>"+low("bottom:0;max-height:50%;padding:10px 0;overflow:hidden", 1, 0))},
		{"in a card as high as a part of the window", fixedCard("height:clamp(90px,20vw,200px)", "<p>New</p>"+low("bottom:0", 0, 0))},
		{"in a card with a shape", fixedCard("aspect-ratio:3/1", "<p>New</p>"+low("bottom:0", 0, 0))},
		{"in a box that only some mail apps place it in", `<div style="position:relative;height:100px;overflow:hidden"><div style="will-change:transform;height:60px">New` + low("bottom:0", 0, 0) + `</div></div>`},
	}))
}

// A picture without a height moves the start of a box at the bottom, and not the text below it.
func TestHTMLKeepsACaptionBelowAPictureWithoutAHeight(t *testing.T) {
	const card = `<div style="position:relative;overflow:hidden;height:200px"><p>New</p>` +
		`<div style="position:absolute;bottom:0;left:0"><img src="cid:shoes" width="80"><br>Soft shoes</div></div>`
	if got, removed := HTML("<!DOCTYPE html>" + card); !strings.Contains(got, "Soft shoes") || removed {
		t.Errorf("text %q, removed is %v", got, removed)
	}
}

// Text that sticks out of a low box is read to the end of the box around it. When that one
// scrolls, it is only readable if it is high enough, and a box after it whose height depends on
// the device does not make room for certain.
func TestHTMLDropsTextBelowALowBox(t *testing.T) {
	const (
		scroll = `<div style="font:14px/20px Arial;overflow:auto">`
		cut    = `<div style="font:14px/20px Arial;overflow:hidden">`
		low    = `<div style="height:20px">Tea<br>`
		end    = `</div></div>`
	)
	checkBoxes(t, true, []boxCase{
		{"the first line of a box that scrolls", scroll + `<div style="height:20px">MARKER<br>Tea` + end},
		{"a box that is high enough to scroll", scroll + `<div style="height:60px">Tea<br>Cake<br>Milk<br>MARKER` + end},
		{"room below in a box that scrolls", scroll + low + `Cake<br>MARKER</div><p style="margin:0;height:60px">Paid</p></div>`},
		{"a field below", cut + low + `MARKER</div><textarea></textarea></div>`},
		{"a picture below", cut + low + `MARKER</div><img src="cid:logo"></div>`},
	})
	checkBoxes(t, false, []boxCase{
		{"a box that scrolls", scroll + low + `MARKER` + end},
		{"two lines in a box that scrolls", scroll + `<div style="height:40px">Tea<br>Cake<br>MARKER` + end},
		{"a box that does not scroll", cut + low + `MARKER` + end},
		{"a height of the device", cut + low + `MARKER</div><div style="height:env(safe-area-inset-top)"></div></div>`},
		{"a height that is not set", cut + low + `MARKER</div><div style="height:var(--gap)"></div></div>`},
	})
}

// inLow puts body in a box that is only as high as what is in it, in a card with a height.
func inLow(card, body string) string {
	return fixedCard(card, `<p style="margin:0;line-height:20px">Order 1042</p><div style="position:relative;line-height:20px">`+body+`</div>`)
}

func TestHTMLPlacesTextFromTheBottomOfABoxWithoutAHeight(t *testing.T) {
	const card = "height:100px"
	receipt := func(style string) string {
		return `Two mugs<br>One bowl<div style="position:absolute;left:0;` + style + `">MARKER</div>`
	}
	checkBoxes(t, false, atWidths([]boxCase{
		{"above the card", inLow(card, receipt("bottom:61px"))},
		{"below the card", inLow(card, receipt("bottom:-60px"))},
		{"just below the card", inLow(card, receipt("bottom:-61px"))},
		{"above the card, in a box that a style moves", fixedCard(card, `<div style="transform:translateX(1px)">Two mugs`+low("bottom:21px", 0, 0)+`</div>`)},
		{"below the card, in a box with a least height", fixedCard(card, `<div style="position:relative;min-height:40px">Two mugs`+low("bottom:-80px", 0, 0)+`</div>`)},
		{"below the card, in a small card in it", fixedCard(card, `<div style="position:relative"><div style="overflow:hidden;line-height:20px">Two mugs<br>One bowl<div>`+low("bottom:-80px", 0, 0)+`</div></div></div>`)},
		{"in a text above the card", inLow(card, `Two mugs`+low("bottom:0", 0, 2))},
	}))
	checkBoxes(t, true, atWidths([]boxCase{
		{"at the bottom", inLow(card, receipt("bottom:0"))},
		{"at the top", inLow(card, receipt("bottom:20px"))},
		{"at the top of the card", inLow(card, receipt("bottom:40px"))},
		{"below the text", inLow(card, receipt("bottom:-40px"))},
		{"the last of some lines", inLow(card, `Two mugs`+low("bottom:0", 3, 0))},
		{"a caption over a picture", fixedCard("height:200px", `<div style="position:relative"><img src="cid:mug" width="300" height="150" style="display:block">`+low("bottom:10px", 0, 0)+`</div>`)},
		{"in a small card in it", fixedCard(card, `<div style="position:relative"><div style="overflow:hidden;line-height:20px">Two mugs<br>One bowl<div>`+low("bottom:0", 0, 0)+`</div></div></div>`)},
	}))
}

func TestHTMLPlacesABoxFromTheRightByAllOfItsWidth(t *testing.T) {
	box := func(style, in string) string {
		return `<div style="overflow:hidden;width:300px;height:100px;font:14px/20px Arial"><div style="position:relative;height:80px">Order <div style="position:absolute;top:30px;` + style + `">` + in + `</div></div></div>`
	}
	const words = "Two large blue MARKER"
	checkBoxes(t, false, []boxCase{
		{"space around the text", box("right:170px;width:100px;padding:0 100px", "MARKER of blue mugs")},
		{"a border", box("right:170px;width:100px;border:0 solid #ccc;border-width:0 100px", "MARKER of blue mugs")},
		{"a margin on the right", box("right:150px;width:200px;margin-right:50px", "MARKER of two large blue mugs")},
		{"a margin on the right below 0", box("right:-110px;width:140px;margin-right:-40px", words)},
	})
	checkBoxes(t, true, []boxCase{
		{"space around the text", box("right:-60px;width:160px;padding:0 50px", words)},
		{"a border", box("right:-60px;width:160px;border-right:60px solid #ccc", words)},
		{"a margin on the right", box("right:-60px;width:160px;margin-right:60px", words)},
		{"space in the width", box("right:10px;width:240px;padding-right:40px;box-sizing:border-box", words)},
	})
}

func TestHTMLStartsALineAfterAPictureAsWideAsItsLine(t *testing.T) {
	page := func(style, in string) string {
		return `<div style="overflow:hidden;width:600px;` + style + `"><img src="cid:shop" width="600" height="60">` + in + `</div>`
	}
	checkBoxes(t, false, []boxCase{
		{"no line break", page("white-space:nowrap", "MARKER is packed")},
		{"a card as high as the picture", page("height:60px", "MARKER is packed")},
		{"a card as high as the picture, in a known font", page("height:60px;font-family:Arial", "MARKER is packed")},
	})
	checkBoxes(t, true, []boxCase{
		{"a word", page("", "MARKER is packed")},
		{"a word in a known font", page("font-family:Arial", "MARKER is packed")},
		{"a word in bold letters", page("", "<b>MARKER</b> is packed")},
		{"a word in a card with room for it", page("height:100px", "MARKER is packed")},
		{"a space and a word", page("", " MARKER is packed")},
	})
}

// Text that is pulled back after a picture wider than its card is on the next line, and the pull
// counts there too.
func TestHTMLCountsThePullOfTextAfterAWidePicture(t *testing.T) {
	page := func(picture, style, in string) string {
		return `<div style="font:14px/16px Arial;overflow:hidden;width:120px"><img src="cid:shop" ` + picture + ` height="20"><span style="` + style + `">` + in + `</span></div>`
	}
	const words = "MARKER&nbsp;is&nbsp;packed&nbsp;and&nbsp;sent"
	checkBoxes(t, false, []boxCase{
		{"a word", page(`width="150"`, "margin-left:-30px", "MARKER is packed")},
		{"a sentence", page(`width="350"`, "margin-left:-230px", words)},
		{"a sentence, a bit less far", page(`width="350"`, "margin-left:-228px", words)},
		{"a sentence, a bit further", page(`width="350"`, "margin-left:-232px", words)},
	})
	checkBoxes(t, true, []boxCase{
		{"a picture as wide as the card", page(`width="120"`, "", "MARKER is packed")},
		{"a gap after a picture with a pull of its own", page(`width="120" style="margin-right:-3px"`, "margin-left:5px", "MARKER is packed")},
	})
}

// A box that is as wide as what is in it, or that starts near a side, leaves little room for low
// text in it. That text then has many short lines, and its first ones are far up.
func TestHTMLPlacesLowTextInANarrowBox(t *testing.T) {
	const few = "MARKER two mugs one bowl three plates four spoons five forks six cups"
	card := func(box, before, style, in string) string {
		return `<div style="font:14px/20px Arial;position:relative;overflow:hidden;width:300px;height:100px"><div style="height:60px"></div><div style="` + box + `">` + before + `<div style="position:absolute;` + style + `">` + in + `</div></div></div>`
	}
	const (
		float  = "position:relative;float:left"
		block  = "position:relative"
		placed = "position:absolute"
	)
	checkBoxes(t, false, []boxCase{
		{"in a float", card(float, "ab", "bottom:0", few)},
		{"in a float, as wide as it", card(float, "ab", "bottom:0;width:100%", few)},
		{"in a float, no wider than it", card("position:relative;float:right", "ab", "bottom:0;max-width:100%", few)},
		{"in a float, with a least width", card(float, "ab", "bottom:0;min-width:60px", few)},
		{"in a float without text", card(float+";height:20px", "", "bottom:0", few)},
		{"in a placed box", card(placed, "ab", "bottom:0", few)},
		{"in a table", card("position:relative;display:table", "ab", "bottom:0;left:0;right:0", few)},
		{"in a cell", `<div style="font:14px/20px Arial;position:relative;overflow:hidden;width:300px;height:100px"><div style="height:60px"></div><table><tr><td style="position:relative">ab<div style="position:absolute;bottom:0;width:100%">` + few + `</div></td></tr></table></div>`},
		{"in a text", `<div style="font:14px/20px Arial;position:relative;overflow:hidden;width:300px;height:100px"><div style="height:60px"></div><span style="position:relative">ab<span style="position:absolute;bottom:0;width:100%">` + few + `</span></span></div>`},
		{"near the left side", card(block, "ab", "bottom:0;right:270px", few)},
		{"near the left side in percent", card(block, "ab", "bottom:0;right:90%", few)},
		{"a wide margin", card(block, "ab", "bottom:0;margin-right:270px", few)},
		{"a wide padding", card(block, "ab", "bottom:0;padding-right:270px", few)},
		{"a height in percent with more in it", `<div style="font:14px/20px Arial;position:relative;overflow:hidden;width:300px;height:100px"><div style="position:relative;height:50%"><div style="height:140px"></div><div style="position:absolute;bottom:50px">MARKER</div></div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"over the width of the card", card(block, "ab", "bottom:0", few)},
		{"in a float with a width", card(float+";width:280px", "ab", "bottom:0", few)},
		{"in a float, with a width", card(float, "ab", "bottom:0;width:280px", few)},
		{"in a placed box with two sides", card(block+`"><div style="position:absolute;left:0;right:0`, "ab", "bottom:0", few) + `</div>`},
		{"a word in a float", card(float, "Two mugs", "bottom:0", "MARKER")},
		{"a word near the right side", card(block, "ab", "bottom:0;right:10px", "MARKER")},
		{"a height in percent", `<div style="font:14px/20px Arial;position:relative;overflow:hidden;width:300px;height:100px"><div style="position:relative;height:50%"><div style="height:140px"></div><div style="position:absolute;bottom:0">MARKER</div></div></div>`},
	})
}

// A link or a price at the end of a column is shown when it has room there on every line that it
// can take, also when it is not known how wide the column is.
func TestHTMLKeepsAFewLowWordsInAColumn(t *testing.T) {
	const low = "position:absolute;bottom:0;left:0"
	columns := func(outer, column, style, in string) string {
		one := `<div style="position:relative;` + column + `">Some text here<a href=x style="` + style + `">` + in + `</a></div>`
		return `<div style="font:16px/20px Arial;overflow:hidden"><div style="` + outer + `">` + one + one + `</div></div>`
	}
	const flex, part = "display:flex", "flex:1;padding-bottom:36px"
	checkBoxes(t, true, atWidths([]boxCase{
		{"a word", columns(flex, part, low, "MARKER")},
		{"words on one line", columns(flex, part, low+";white-space:nowrap", "Read MARKER")},
		{"a button", columns(flex, part, low+";padding:6px 12px", "MARKER")},
		{"from side to side", columns(flex, part, low+";right:0;text-align:center", "MARKER")},
		{"at the right side", columns(flex, part, "position:absolute;bottom:0;right:0", "MARKER")},
		{"with a height", columns(flex, part, low+";height:30px;line-height:30px", "MARKER")},
		{"two words with room for two lines", columns(flex, "flex:1;padding-bottom:60px", low, "Read MARKER")},
		{"half of the width", columns(flex, "width:50%;padding-bottom:36px", low, "MARKER")},
		{"a grid", columns("display:grid;grid-template-columns:1fr 1fr", "height:150px", low, "MARKER")},
		{"on a picture", `<div style="overflow:hidden"><div style="float:left;position:relative"><img src=x width=200 height=120><span style="` + low + `">MARKER</span></div></div>`},
		{"on a picture in a cell", `<div style="overflow:hidden"><table><tr><td style="position:relative"><img src=x width=200 height=120><span style="` + low + `">MARKER</span></td></tr></table></div>`},
		{"in a high cell", `<table width="100%" style="overflow:hidden"><tr><td style="position:relative;height:300px">Hi<div style="position:absolute;bottom:20px;left:20px">MARKER</div></td></tr></table>`},
	}))
}

// The same text is left out when its lines can reach past the start or the end of the card.
func TestHTMLDropsLowWordsThatCanLeaveTheCard(t *testing.T) {
	page := func(box, style, in string) string {
		return `<div style="font:16px/20px Arial;overflow:hidden;width:300px;height:60px"><div style="position:relative;` + box + `">ab<div style="height:40px"></div><div style="position:absolute;bottom:0;` + style + `">` + in + `</div></div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"many words", page("float:left", "", "MARKER two mugs one bowl three plates")},
		{"a word that is cut at every letter", page("float:left", "word-break:break-all", "MARKER plate")},
		{"a long word that is cut", page("float:left", "width:100%;overflow-wrap:break-word", "MARKER plate")},
		{"in a box that is cut too", `<div style="font:16px/20px Arial"><div style="position:absolute;overflow:hidden;bottom:0">Sale<div style="position:absolute;top:20px">MARKER two mugs one bowl three plates</div></div></div>`},
		{"a float under a line", `<div style="font:16px/20px Arial;overflow:clip;width:300px"><b>Shop now here</b> <div style="float:left">MARKER the mugs and bowls</div></div>`},
		{"words that wrap in a box as wide as its text", `<div style="font:16px/20px Arial"><div style="position:absolute;overflow:hidden">ok ok ok<b style="position:absolute;left:40px">two mugs one MARKER</b></div></div>`},
		{"in a box as wide as its longest word", `<div style="font:16px/20px Arial;overflow:hidden;width:200px;height:60px"><div style="display:grid;grid-template-columns:min-content 1fr"><div style="position:relative">abcd efgh ijkl mnop qrst<div style="height:40px"></div><div style="position:absolute;bottom:0;white-space:nowrap">two MARKER</div></div></div></div>`},
	})
}

// A box out of the flow is as wide as its text when no line in it can end for want of room, also
// when the box that it counts from has less room. When a line can end there, it does.
func TestHTMLReadsAPlacedWordInANarrowBox(t *testing.T) {
	var rows []placeRow
	for _, style := range []string{"width:50px", "float:left;width:50px", "float:left;min-width:50px"} {
		in := func(place, text string) string {
			return cutting("width:300px", `<div style="position:relative;`+style+`">two <b style="position:absolute;`+place+`">`+text+`</b></div>`)
		}
		for _, place := range []string{"left:60%", "left:30px;top:0", "left:60%;bottom:0"} {
			rows = append(rows, placeRow{style + ", " + place, in(place, "one"), true})
		}
		rows = append(rows,
			placeRow{style + ", many words", in("left:60%;top:0", "aa bb cc dd one"), false},
			placeRow{style + ", words from the bottom", in("left:60%;bottom:0", "one aa bb cc dd"), false},
			placeRow{style + ", a word that can end anywhere", in("left:60%;top:0", `<span style="overflow-wrap:anywhere">aaaaaaaa one</span>`), false},
			placeRow{style + ", a width in percent", in("left:60%;top:0;width:40%", "aa bb cc one"), false})
	}
	low := func(place, text string) string {
		return cutting("width:300px;height:22px", `<div style="position:relative;float:left;min-width:50px">two<div style="position:absolute;left:60%;bottom:0;`+place+`">`+text+`</div></div>`)
	}
	for _, sign := range []string{"\u2009", "\u2002", "\u2013", "\u2026", "\u00ad", "\u200b"} {
		rows = append(rows, placeRow{"a line that can end after " + strconv.QuoteToASCII(sign), low("", strings.Join([]string{"one", "aaaa", "bbbb", "cccc"}, sign)), false})
	}
	held := func(place, text string) string {
		return cutting("width:300px;height:60px", `<div style="position:relative;float:left;min-width:50px">two<br>two<div style="position:absolute;`+place+`"><img width="260" height="10" style="display:block">`+text+`</div></div>`)
	}
	part := func(edge string) string {
		return `<div style="font:12px/16px Helvetica,sans-serif"><div style="overflow:hidden;width:200px;height:30px;position:relative"><div style="position:relative;float:left;min-width:50px;min-height:50px"><div style="position:absolute;left:0;bottom:-20px;` + edge + `">Wednesday1<br>one</div></div></div></div><p>end</p>`
	}
	rows = append(rows,
		placeRow{"letters with a mark", low("", "one\u00e9"), true},
		placeRow{"two sides held, from the top", held("left:0;right:0;top:0", "aa bb cc dd ee ff<br>one"), false},
		placeRow{"two sides held, from the bottom", held("left:0;right:0;bottom:0", "one aa bb cc dd<br>ee ff"), false},
		placeRow{"padding in percent", part("padding:20%"), false})
	checkPlaces(t, rows)
}

// A row of a grid can have a least height, and the text after the grid then starts below it.
func TestHTMLReadsTextAfterAGridWithHighRows(t *testing.T) {
	after := func(rows string) string {
		return fixedCard("width:400px;height:80px", `<div style="display:grid;`+rows+`"><div>Shop</div></div><div>MARKER</div>`)
	}
	checkBoxes(t, false, []boxCase{
		{"least height", after("grid-template-rows:minmax(200px,auto)")},
		{"least height and a share", after("grid-template-rows:minmax(200px,1fr)")},
		{"most height", after("grid-template-rows:minmax(auto,200px)")},
		{"in em", after("font-size:10px;grid-template-rows:minmax(20em,auto)")},
		{"two rows", after("grid-template-rows:minmax(100px,auto) minmax(100px,auto)")},
		{"repeated", after("grid-template-rows:repeat(2,minmax(100px,auto))")},
		{"rows without a name", after("grid-auto-rows:minmax(200px,auto)")},
	})
	checkWhole(t, []boxCase{
		{"low row", after("grid-template-rows:minmax(20px,auto)")},
		{"row as high as its text", after("grid-template-rows:auto")},
		{"share", after("grid-template-rows:1fr")},
		{"rows that no browser reads", after("grid-auto-rows:repeat(2,minmax(200px,auto))")},
		{"grid on a line", fixedCard("width:400px;height:80px", `<div style="display:inline-grid;grid-template-rows:minmax(20px,auto)"><div>Shop</div></div> MARKER`)},
	})
}

// A part of a grid with a set height gets the height that the other parts leave.
func TestHTMLReadsAListInAGridWithAHeight(t *testing.T) {
	list := `<ul style="margin:0">` + strings.Repeat("<li>Blue jacket</li>", 9) + `<li>MARKER</li></ul>`
	grid := func(style, part string) string {
		return `<div style="font:14px/20px Arial;display:grid;` + style + `"><div>Your order</div><div style="` + part + `">` + list + `</div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"low grid", grid("height:100px", "overflow:hidden")},
		{"in em", grid("height:7em", "overflow:hidden")},
		{"shared rows", grid("height:100px;grid-template-rows:1fr 1fr", "overflow:hidden")},
		{"grid on a line", grid("display:inline-grid;height:100px", "overflow:hidden")},
	})
	checkWhole(t, []boxCase{
		{"high grid", grid("height:600px", "overflow:hidden")},
		{"grid as high as its list", grid("min-height:100px", "overflow:hidden")},
		{"list that is not cut off", grid("height:100px", "")},
		{"part at the top", grid("height:100px", "overflow:hidden;align-self:start")},
		{"row with a height", grid("height:100px;grid-template-rows:auto 400px", "overflow:hidden")},
	})
}

// The rows of a grid count for its height only as far as there are parts for them.
func TestHTMLCountsTheRowsOfAGridThatAreThere(t *testing.T) {
	after := func(rows, parts string) string {
		return `<div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div style="display:grid;` + rows + `">` + parts + `</div><p style="margin:0">MARKER</p></div>`
	}
	checkWhole(t, []boxCase{
		{"second size without a row", after("grid-auto-rows:20px 300px", "<div>Shop</div>")},
		{"second least height without a row", after("grid-auto-rows:minmax(20px,auto) minmax(300px,auto)", "<div>Shop</div>")},
		{"rows that a later rule takes away", after("grid-template-rows:minmax(200px,auto);grid-template:auto / auto auto", "<div>Shop</div><div>Order</div>")},
		{"rows that a later short rule takes away", after("grid-template-rows:300px;grid:none / auto auto", "<div>Shop</div><div>Order</div>")},
	})
	checkBoxes(t, false, []boxCase{
		{"two sizes and two rows", after("grid-auto-rows:20px 300px", "<div>Shop</div><div>Order</div>")},
		{"two sizes, a part and text", after("grid-auto-rows:20px 300px", "<div>Shop</div>Order")},
		{"part in the second row", after("grid-auto-rows:20px 300px", `<div style="grid-row:2">Shop</div>`)},
	})
	above := func(grid, margin string) string {
		return `<div style="overflow:hidden;width:400px;font:16px/20px Arial"><div style="display:grid;` + grid + `"></div><div style="margin-top:` + margin + `">MARKER</div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"no row", above("grid-auto-rows:200px", "-110px")},
		{"no row with a most height", above("grid-auto-rows:minmax(0,200px)", "-110px")},
		{"no row and two sizes", above("grid-auto-rows:20px 20%", "-20px")},
		{"list with a size that is none", above("grid-template-rows:200px none", "-110px")},
		{"height without a unit", above("grid-template-rows:200", "-110px")},
		{"text that runs down", above("writing-mode:vertical-rl;grid-template-rows:minmax(200px,auto)", "-110px")},
		{"grid with a set shape", above("aspect-ratio:99/1;grid-template-rows:minmax(0,200px)", "-110px")},
		{"more rows than parts", `<div style="overflow:hidden;width:400px;height:40px;font:16px/20px Arial"><div style="display:grid;grid-template-columns:200px 1fr;grid-template-rows:auto auto 100px"><div>Shop</div><div>Order</div></div><div style="margin-top:-70px">MARKER</div></div>`},
	})
}

// A card in a grid with a link at its lower end is read like the card beside it.
func TestHTMLReadsCardsInAGridWithALinkAtTheEnd(t *testing.T) {
	card := func(text, link string) string {
		return `<div style="position:relative;padding-bottom:30px">` + text + `<a href="https://shop.example/" style="position:absolute;bottom:0;left:0">` + link + `</a></div>`
	}
	checkWhole(t, atWidths([]boxCase{
		{"two cards", `<div style="font:15px/1.5 Arial;max-width:600px;margin:0 auto;overflow:hidden"><div style="padding:16px">Hello Anna</div><div style="display:grid;grid-template-columns:repeat(3,1fr);gap:16px">` +
			card("New arrivals for the whole family", "View all products") +
			card("Our team worked all year on this and we are happy to share it with you today. It comes in four colours and three sizes.", "MARKER") + `</div></div>`},
	}))
	checkBoxes(t, true, []boxCase{
		{"two cards with buttons", `<div style="margin:0;font:15px/1.5 Georgia"><div style="max-width:600px;margin:0 auto;overflow:hidden"><div style="padding:16px">Hello there</div><div style="display:grid;grid-template-columns:repeat(3,1fr);gap:16px"><div style="position:relative;padding-bottom:30px">New arrivals for the whole family<a href="https://shop.example/" style="position:absolute;white-space:nowrap;bottom:0;left:50%;transform:translateX(-50%)">See all the products</a></div><div style="position:relative;padding-bottom:30px">Our team worked all year on this and we are happy to share it with you today. It comes in four colours and three sizes and ships free.<a href="https://shop.example/" style="position:absolute;background:#06c;color:#fff;padding:8px 16px;white-space:nowrap;bottom:12px;right:12px">See all the new MARKER</a></div></div></div><p>Bye now</p></div>`},
	})
}

// The rows of a grid with upright text are counted as before.
func TestHTMLCountsTheRowsOfAGridWithUprightText(t *testing.T) {
	if text, removed := HTML(`<div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="" style="display:grid;grid-auto-rows:20px 300px;writing-mode:vertical-rl"><div>Shop</div><div>Order</div></div><p style="margin:0">MARKER</p></div>`); !removed {
		t.Errorf("text %q, removed is false", text)
	}
}

// Rows that a grid does not have, or has in another way, add no height to it.
func TestHTMLReadsTextAfterAGridWithOtherRows(t *testing.T) {
	checkWhole(t, []boxCase{
		{"a list of rows with a word that is no size", `<div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="" style="display:grid;grid-template-rows:200px none"><div>Shop</div></div><p style="margin:0">MARKER</p></div>`},
		{"a list of rows with a word that is no size, no part", `<div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="" style="display:grid;grid-template-rows:200px none"></div><p style="margin:0">MARKER</p></div>`},
		{"a shape and rows from nothing up", `<div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="" style="display:grid;grid-auto-rows:minmax(0,300px);aspect-ratio:3"><div>Shop</div></div><p style="margin:0">MARKER</p></div>`},
		{"a shape and set rows from nothing up", `<div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="" style="display:grid;grid-template-rows:minmax(0,300px);aspect-ratio:3"><div>Shop</div></div><p style="margin:0">MARKER</p></div>`},
		{"a shape and rows from one line up", `<div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="" style="display:grid;grid-auto-rows:minmax(20px,300px);aspect-ratio:3"><div>Shop</div></div><p style="margin:0">MARKER</p></div>`},
		{"rows set to none after the other rows", `<div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="" style="display:grid;grid-auto-rows:300px;grid:none / auto auto"><div>Shop</div></div><p style="margin:0">MARKER</p></div>`},
		{"a grid in a line", `<div style="font:14px/18px Arial;overflow:hidden;width:600px;height:75px"><div style="display:inline-grid;grid-template-rows:minmax(200px,auto)"><div>Shop</div></div> Thank you. MARKER</div>`},
		{"rows as a share of the window", `<div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="" style="display:grid;grid-auto-rows:30vh"></div><p style="margin:0">MARKER</p></div>`},
		{"a part in a plain box with a height", `<div style="font:14px/20px Arial;height:100px"><div>Your order</div><div style="overflow:hidden"><ul style="margin:0"><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>MARKER</li></ul></div></div>`},
		{"a part with a height in a grid", `<div style="font:14px/20px Arial;display:grid;height:100px"><div>Your order</div><div style="overflow:hidden;height:400px"><ul style="margin:0"><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>MARKER</li></ul></div></div>`},
		{"a part with a height in a row", `<div style="font:14px/20px Arial;display:flex;height:100px"><div>Your order</div><div style="overflow:hidden;height:400px"><ul style="margin:0"><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>Blue jacket</li><li>MARKER</li></ul></div></div>`},
		{"a part with a least height in a grid", `<div style="font:14px/20px Arial;display:grid;height:40px"><div style="overflow:hidden;min-height:200px"><p style="margin:0">Blue jacket</p><p style="margin:0">Scarf</p><p style="margin:0">Shipping</p><p style="margin:0">Total</p><p style="margin:0">MARKER</p></div></div>`},
		{"a part with a least height in a row", `<div style="font:14px/20px Arial;display:flex;flex-direction:column;height:40px"><div style="overflow:hidden;min-height:200px"><p style="margin:0">Blue jacket</p><p style="margin:0">Scarf</p><p style="margin:0">Shipping</p><p style="margin:0">Total</p><p style="margin:0">MARKER</p></div></div>`},
		{"a part that shows all of its text", `<div style="overflow:hidden;font:16px/24px Arial;width:100px;height:150px"><div style="display:flex;height:30px"><section>Blue jacket and a scarf MARKER</section></div></div>`},
	})
	checkBoxes(t, false, []boxCase{
		{"a second row made by the style sheet, before", `<style>.b::before{content:"x"}</style><div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="b" style="display:grid;grid-auto-rows:20px 300px"><div>Shop</div></div><p style="margin:0">MARKER</p></div>`},
		{"a second row made by the style sheet, after", `<style>.b::after{content:"x"}</style><div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="b" style="display:grid;grid-auto-rows:20px 300px"><div>Shop</div></div><p style="margin:0">MARKER</p></div>`},
		{"a shape and a high row", `<div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="" style="display:grid;grid-auto-rows:300px;aspect-ratio:3"><div>Shop</div></div><p style="margin:0">MARKER</p></div>`},
		{"a shape and a row that is high at least", `<div style="font:14px/20px Arial;width:300px;height:160px;overflow:hidden"><div class="" style="display:grid;grid-auto-rows:minmax(300px,400px);aspect-ratio:3"><div>Shop</div></div><p style="margin:0">MARKER</p></div>`},
	})
}
