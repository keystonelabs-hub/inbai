// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

func TestHTMLTableColumnWidthAndFixedLayout(t *testing.T) {
	const clip = `<div style="overflow:hidden;width:300px">`
	const low = `<div style="overflow:hidden;width:600px;height:40px">`
	const end = `</div>`

	checkBoxes(t, false, []boxCase{
		{"single cell narrower than table stretches for right:0", clip +
			`<table width="600" cellpadding="0" cellspacing="0"><tr><td width="120" style="position:relative">item<div style="position:absolute;right:0;top:0;width:80px">MARKER</div></td></tr></table>` + end},
		{"single cell with right:0 no width", clip +
			`<table width="600" cellpadding="0" cellspacing="0"><tr><td width="120" style="position:relative">item<div style="position:absolute;right:0;top:0">MARKER</div></td></tr></table>` + end},
		{"unsolved multi-column table wider than cell width", clip +
			`<table width="600" cellpadding="0" cellspacing="0"><tr><td width="120" style="position:relative">item<div style="position:absolute;right:0;top:0">MARKER</div></td><td width="120">other</td></tr></table>` + end},
		{"fixed layout single 50% cell stretches to full table", clip +
			`<table width="600" style="table-layout:fixed" cellpadding="0" cellspacing="0"><tr><td width="50%" style="position:relative">item<div style="position:absolute;right:0;top:0">MARKER</div></td></tr></table>` + end},
		{"fixed layout 30%+30% shares remainder to 300+300", clip +
			`<table width="600" style="table-layout:fixed" cellpadding="0" cellspacing="0"><tr><td width="30%">left</td><td width="30%" style="position:relative">right<div style="position:absolute;right:0;top:0">MARKER</div></td></tr></table>` + end},
		{"fixed layout 100px+100px shares remainder to 300+300", clip +
			`<table width="600" style="table-layout:fixed" cellpadding="0" cellspacing="0"><tr><td width="100">left</td><td width="100" style="position:relative">right<div style="position:absolute;right:0;top:0">MARKER</div></td></tr></table>` + end},
		{"fixed layout after low table cuts below", low +
			`<table width="600" style="table-layout:fixed" cellpadding="0" cellspacing="0"><tr><td width="30%" height="50">a</td><td width="30%" height="50">b</td></tr></table><p>MARKER</p>` + end},
	})

	checkBoxes(t, true, []boxCase{
		{"single cell fits inside wide clip", `<div style="overflow:hidden;width:650px"><table width="600" cellpadding="0" cellspacing="0"><tr><td width="120" style="position:relative">item<div style="position:absolute;right:0;top:0;width:80px">MARKER</div></td></tr></table></div>`},
		{"fixed layout 30%+30% fits in wide box", `<div style="overflow:hidden;width:650px"><table width="600" style="table-layout:fixed" cellpadding="0" cellspacing="0"><tr><td width="30%">left</td><td width="30%" style="position:relative">right<div style="position:absolute;right:0;top:0;width:80px">MARKER</div></td></tr></table></div>`},
		{"fixed layout single 50% keeps text on one line", `<div style="overflow:hidden;width:600px;height:60px"><table width="600" style="table-layout:fixed" cellpadding="0" cellspacing="0"><tr><td width="50%">Invoice summary for order number 1042</td></tr></table><p>MARKER</p></div>`},
		{"fixed layout 100px+100px keeps text fitting", `<div style="overflow:hidden;width:600px;height:60px"><table width="600" style="table-layout:fixed" cellpadding="0" cellspacing="0"><tr><td width="100">Invoice summary</td><td width="100">MARKER</td></tr></table></div>`},
	})
}

func TestHTMLTableTrailingCellspacingAndNestedTables(t *testing.T) {
	checkBoxes(t, false, []boxCase{
		{"trailing cellspacing pushes following text below cut", `<div style="overflow:hidden;height:60px"><table cellspacing="20" cellpadding="0"><tr><td height="20">item</td></tr></table><p>MARKER</p></div>`},
		{"trailing cellspacing with unsolved columns", `<div style="overflow:hidden;height:100px"><table cellspacing="20" cellpadding="0"><tr><td width="80" height="20">a</td><td width="80" height="20">b</td></tr><tr><td height="20">c</td><td height="20">d</td></tr></table><p>MARKER</p></div>`},
		{"nested table with explicit px height pushes text below cut", `<div style="overflow:hidden;height:150px"><table cellpadding="0" cellspacing="0"><tr><td><table cellpadding="0" cellspacing="0" height="200"><tr><td>inner</td></tr></table></td></tr></table><p>MARKER</p></div>`},
		{"nested table with percent height stays cautious near cut", `<div style="overflow:hidden;height:150px"><table cellpadding="0" cellspacing="0" height="200"><tr><td><table cellpadding="0" cellspacing="0" style="height:100%"><tr><td>inner</td></tr></table></td></tr></table><p>MARKER</p></div>`},
	})

	checkBoxes(t, true, []boxCase{
		{"trailing cellspacing fits in tall box", `<div style="overflow:hidden;height:120px"><table cellspacing="20" cellpadding="0"><tr><td height="20">item</td></tr></table><p>MARKER</p></div>`},
		{"nested table with explicit px height fits in tall box", `<div style="overflow:hidden;height:260px"><table cellpadding="0" cellspacing="0"><tr><td><table cellpadding="0" cellspacing="0" height="200"><tr><td>inner</td></tr></table></td></tr></table><p>MARKER</p></div>`},
		{"nested table with explicit px height keeps inner text", `<div style="overflow:hidden;height:260px"><table cellpadding="0" cellspacing="0"><tr><td><table cellpadding="0" cellspacing="0" height="120"><tr><td valign="bottom">MARKER</td></tr></table></td></tr></table></div>`},
		{"absolute descendant does not break row solver", `<div style="overflow:hidden;width:400px"><div style="display:flex"><div style="flex:none;width:120px">img</div><div><div style="position:relative">MARKER<span style="position:absolute;top:0;right:0">tag</span></div></div></div></div>`},
	})
}
