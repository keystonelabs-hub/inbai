// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

func TestHTMLKeepsTextInACellOfACard(t *testing.T) {
	const card = `<div style="overflow:hidden;max-width:600px;height:220px;border-radius:8px">`
	const end = `</div>`
	checkBoxes(t, true, []boxCase{
		{"beside a picture", card + `<table><tr><td><img alt="" width="160" height="160"></td><td>MARKER</td></tr></table>` + end},
		{"top", card + `<table><tr><td valign="top">MARKER</td><td height="600"></td></tr></table>` + end},
		{"top of the row", card + `<table><tr valign="top"><td>MARKER</td><td height="600"></td></tr></table>` + end},
		{"top in a style", card + `<table><tr><td style="vertical-align:top">MARKER</td><td height="600"></td></tr></table>` + end},
		{"on the line of the row", card + `<table><tr><td valign="baseline">MARKER</td><td height="600"></td></tr></table>` + end},
		{"bottom", card + `<table><tr><td valign="bottom">MARKER</td><td height="150">x</td></tr></table>` + end},
		{"boxes shown as cells", card + `<div style="display:table"><div style="display:table-cell">MARKER</div><div style="display:table-cell;height:600px">x</div></div>` + end},
		{"cell over two rows", card + `<table><tr><td rowspan="2">MARKER</td><td height="80">x</td></tr><tr><td height="80">x</td></tr></table>` + end},
		{"table in a cell", card + `<table><tr><td height="180"><table><tr><td>MARKER</td><td>x</td></tr></table></td><td>x</td></tr></table>` + end},
		{"box that is as high as its content", `<div style="overflow:hidden;max-width:600px"><table><tr><td>MARKER</td><td height="900">x</td></tr></table></div>`},
	})
}

func TestHTMLKeepsTheOtherLinesOfACell(t *testing.T) {
	got, _ := HTML(`<p>before</p><div style="overflow:hidden;width:300px;height:100px"><table cellspacing="0" cellpadding="0"><tr><td valign="top" style="line-height:20px">first<br>second<br>third</td><td>beside</td></tr></table></div><p>after</p>`)
	for _, want := range []string{"before", "first", "second", "third", "beside", "after"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in %q", want, got)
		}
	}
}

func TestHTMLKeepsTextInItemsWithAnOrder(t *testing.T) {
	const card = `<div style="overflow:hidden;max-width:600px;height:220px;display:`
	checkBoxes(t, true, []boxCase{
		{"picture first", card + `grid"><div>MARKER</div><div style="order:-1;height:80px">x</div></div>`},
		{"beside each other", card + `flex"><div>MARKER</div><div style="order:-1;height:200px;width:100px">x</div></div>`},
		{"text first", card + `grid"><div style="height:200px">x</div><div style="order:-1">MARKER</div></div>`},
	})
}

func TestHTMLKeepsTextBesideRulesThatMayApply(t *testing.T) {
	const card = `<div style="overflow:hidden;max-width:600px;height:220px">`
	checkBoxes(t, true, []boxCase{
		{"small change of a space", `<style>@supports (display:grid){.i{padding-bottom:24px}}</style>` + card + `<div class="i">x</div><p>MARKER</p></div>`},
		{"height of what is after the text", `<style>@supports (display:grid){.i{height:600px}}</style>` + card + `<p>MARKER</p><div class="i">x</div></div>`},
		{"colour", `<style>@supports (display:grid){.i{color:#333}}</style>` + card + `<div class="i" style="height:150px">x</div><p>MARKER</p></div>`},
		{"card without a height", `<style>@supports (display:grid){.i{height:600px}}</style><div style="overflow:hidden;max-width:600px"><div class="i">x</div><p>MARKER</p></div>`},
		{"columns", `<style>@supports (display:grid){.i{display:grid}}</style>` + card + `<div class="i"><div>x</div><div>MARKER</div></div></div>`},
	})
}

func TestHTMLRowspanHeightAndPlacement(t *testing.T) {
	spanTable := func(rows int, spanH, rowH int, right bool, cellAttr, cellText string) string {
		var b strings.Builder
		b.WriteString(`<table cellpadding="0" cellspacing="0">`)
		for i := range rows {
			b.WriteString(`<tr>`)
			rowCell := `<td height="` + itoa(rowH) + `"`
			if i == 0 && cellAttr != "" {
				rowCell += ` ` + cellAttr
			}
			rowCell += `>`
			if i == 0 {
				rowCell += cellText
			} else {
				rowCell += `row`
			}
			rowCell += `</td>`
			tall := `<td rowspan="` + itoa(rows) + `" height="` + itoa(spanH) + `">tall</td>`
			if i == 0 {
				if right {
					b.WriteString(rowCell + tall)
				} else {
					b.WriteString(tall + rowCell)
				}
			} else {
				b.WriteString(rowCell)
			}
			b.WriteString(`</tr>`)
		}
		b.WriteString(`</table>`)
		return b.String()
	}

	// Content placed beyond the true card bottom (after a tall rowspan table) is dropped with the flag.
	for _, n := range []int{1, 2, 4, 8} {
		spanH := max(200, n*40)
		if n == 8 {
			spanH = 400
		}
		trueH := max(spanH, n*40)
		for _, side := range []struct {
			name  string
			right bool
		}{{"left", false}, {"right", true}} {
			card := `<div style="overflow:hidden;position:relative">` +
				spanTable(n, spanH, 40, side.right, "", "r0") +
				`<div style="position:absolute;top:` + itoa(trueH+40) + `px">MARKER</div></div>`
			t.Run("beyond card/"+side.name+"/"+itoa(n), func(t *testing.T) {
				got, removed := HTML("<p>start</p>" + card)
				if strings.Contains(got, "MARKER") || !removed {
					t.Errorf("got %q, removed %v; want MARKER dropped and removed=true", got, removed)
				}
			})
			// Content that genuinely fits inside the card stays.
			fitCard := `<div style="overflow:hidden;position:relative">` +
				spanTable(n, spanH, 40, side.right, "", "r0") +
				`<div style="position:absolute;top:100px">MARKER</div></div>`
			t.Run("inside card/"+side.name+"/"+itoa(n), func(t *testing.T) {
				got, _ := HTML("<p>start</p>" + fitCard)
				if !strings.Contains(got, "MARKER") {
					t.Errorf("got %q; want MARKER kept", got)
				}
			})
		}
	}

	// Tall rowspan=4 cell over 4x40px rows (total 200px) must not push a following row out of a 220px card.
	checkBoxes(t, true, []boxCase{
		{"rowspan 4 with bottom text beside it", `<div style="overflow:hidden;height:120px">` + spanTable(4, 200, 40, false, `valign="bottom"`, "MARKER") + `</div>`},
		{"rowspan 2 with bottom text beside it", `<div style="overflow:hidden;height:140px">` + spanTable(2, 200, 40, true, `valign="bottom"`, "MARKER") + `</div>`},
		{"rowspan 8 with middle text beside it", `<div style="overflow:hidden;height:100px">` + spanTable(8, 320, 40, false, `valign="middle"`, "MARKER") + `</div>`},
		{"rowspan 4 short cell does not inflate table", `<div style="overflow:hidden;height:200px">` + spanTable(4, 100, 40, false, "", "r0") + `<div>MARKER</div></div>`},
	})
	checkBoxes(t, false, []boxCase{
		{"rowspan 4 unknown row height cuts below", `<div style="--h:10px;overflow:hidden;position:relative"><table cellpadding="0" cellspacing="0"><tr><td rowspan="4" height="200">tall</td><td style="height:var(--h)">r0</td></tr><tr><td height="40">r1</td></tr><tr><td height="40">r2</td></tr><tr><td height="40">r3</td></tr></table><div style="position:absolute;top:240px">MARKER</div></div>`},
	})
}

func TestHTMLTableSectionAndCaptionOrder(t *testing.T) {
	const low = `<div style="overflow:hidden;height:100px">`
	const tall = `<div style="overflow:hidden;height:260px">`
	const body = `<tbody><tr><td height="80">b1</td></tr><tr><td height="80">b2</td></tr></tbody>`

	checkBoxes(t, false, []boxCase{
		{"tfoot written first cut below", low + `<table cellpadding="0" cellspacing="0"><tfoot><tr><td height="40">MARKER</td></tr></tfoot>` + body + `</table></div>`},
		{"tfoot written last cut below", low + `<table cellpadding="0" cellspacing="0">` + body + `<tfoot><tr><td height="40">MARKER</td></tr></tfoot></table></div>`},
		{"caption-side bottom cut below", low + `<table cellpadding="0" cellspacing="0" style="caption-side:bottom"><caption>MARKER</caption>` + body + `</table></div>`},
		{"caption-side block-end cut below", low + `<table cellpadding="0" cellspacing="0" style="caption-side:block-end"><caption>MARKER</caption>` + body + `</table></div>`},
		{"caption-side bottom on caption cut below", low + `<table cellpadding="0" cellspacing="0"><caption style="caption-side:bottom">MARKER</caption>` + body + `</table></div>`},
		{"late thead pushes body below cut", low + `<table cellpadding="0" cellspacing="0"><tbody><tr><td height="80">b1</td></tr><tr><td height="40">MARKER</td></tr></tbody><thead><tr><td height="80">head</td></tr></thead></table></div>`},
		{"tfoot first with unknown body height", low + `<div style="--h:10px"><table cellpadding="0" cellspacing="0"><tfoot><tr><td height="20">MARKER</td></tr></tfoot><tbody><tr><td style="height:var(--h)">b</td></tr></tbody></table></div></div>`},
		{"caption-side bottom with unknown body height", low + `<div style="--h:10px"><table cellpadding="0" cellspacing="0" style="caption-side:bottom"><caption>MARKER</caption><tbody><tr><td style="height:var(--h)">b</td></tr></tbody></table></div></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"tfoot written first fits", tall + `<table cellpadding="0" cellspacing="0"><tfoot><tr><td height="40">MARKER</td></tr></tfoot>` + body + `</table></div>`},
		{"caption-side top stays above", low + `<table cellpadding="0" cellspacing="0" style="caption-side:top"><caption>MARKER</caption>` + body + `</table></div>`},
		{"caption-side block-start stays above", low + `<table cellpadding="0" cellspacing="0" style="caption-side:block-start"><caption>MARKER</caption>` + body + `</table></div>`},
		{"caption-side bottom fits in tall box", tall + `<table cellpadding="0" cellspacing="0" style="caption-side:bottom"><caption>MARKER</caption>` + body + `</table></div>`},
		{"late thead fits in tall box", tall + `<table cellpadding="0" cellspacing="0">` + body + `<thead><tr><td height="40">MARKER</td></tr></thead></table></div>`},
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// A long word takes the room of a row, and the part after it can be left with none.
func TestHTMLReadsAPartOfARowWithoutRoom(t *testing.T) {
	row := func(width, first, style string) string {
		return `<div style="font:14px Arial;display:flex;width:` + width + `"><div>` + first + `</div><div style="overflow:hidden;` + style + `">Thank you for your order. MARKER</div></div>`
	}
	const number = "Ordernumber2026000417ABCD"
	checkBoxes(t, false, []boxCase{
		{"narrow row", row("120px", number, "")},
		{"part that may shrink", row("120px", number, "min-width:0")},
		{"part that shares the room", row("120px", number, "flex:1")},
		{"right to left", `<div dir="rtl">` + row("120px", number, "") + `</div>`},
		{"row on a line", `<div style="font:14px Arial;display:inline-flex;width:120px"><div>` + number + `</div><div style="overflow:hidden">Thank you. MARKER</div></div>`},
	})
	checkWhole(t, []boxCase{
		{"wide row", row("600px", number, "")},
		{"short word", row("240px", "Order", "")},
		{"words that can go below each other", row("240px", "Order number 2026", "flex:1")},
		{"first part that may shrink", `<div style="font:14px Arial;display:flex;width:240px"><div style="min-width:0">` + number + `</div><div style="overflow:hidden;flex:none">MARKER</div></div>`},
	})
}

// A part of a row with a set height is as high as the row.
func TestHTMLReadsAPartOfARowWithAHeight(t *testing.T) {
	long := strings.Repeat("Your parcel is on its way to the shop. ", 12) + "MARKER"
	row := func(style, part string) string {
		return `<div style="font:14px/20px Arial;width:300px;display:flex;` + style + `"><div>Order</div><div style="overflow:hidden;` + part + `">` + long + `</div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"low row", row("height:60px", "")},
		{"low column", row("height:60px;flex-direction:column", "")},
	})
	checkWhole(t, []boxCase{
		{"high row", row("height:600px", "")},
		{"row as high as its text", row("min-height:60px", "")},
		{"part at the top", row("height:60px", "align-self:flex-start")},
		{"part with a margin below 0", row("height:60px", "margin-bottom:-400px")},
		{"column that keeps its height", row("height:60px;flex-direction:column", "flex-shrink:0")},
	})
}
