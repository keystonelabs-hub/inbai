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
