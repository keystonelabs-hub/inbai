// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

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

func TestHTMLTablesInFlexAndGridItems(t *testing.T) {
	checkBoxes(t, false, []boxCase{
		{"flex fixed basis cuts wide table", `<div style="display:flex;width:600px"><div style="overflow:hidden;flex:0 0 300px"><table width="500" cellpadding="0" cellspacing="0"><tr><td width="350">a</td><td>MARKER</td></tr></table></div></div>`},
		{"flex-basis without grow cuts wide table", `<div style="display:flex;width:600px"><div style="overflow:hidden;flex-grow:0;flex-shrink:0;flex-basis:300px"><table width="500" cellpadding="0" cellspacing="0"><tr><td width="350">a</td><td>MARKER</td></tr></table></div></div>`},
		{"shrinking flex item cuts wide table", `<div style="display:flex;width:300px"><div style="overflow:hidden;width:500px"><table width="500" cellpadding="0" cellspacing="0"><tr><td width="350">a</td><td>MARKER</td></tr></table></div></div>`},
		{"lone growing flex item cuts table wider than row", `<div style="display:flex;width:300px"><div style="overflow:hidden;flex:1"><table width="500" cellpadding="0" cellspacing="0"><tr><td width="350">a</td><td>MARKER</td></tr></table></div></div>`},
		{"several growing flex items cut wide table", `<div style="display:flex;width:600px"><div style="overflow:hidden;flex:1"><table width="500" cellpadding="0" cellspacing="0"><tr><td width="350">a</td><td>MARKER</td></tr></table></div><div style="overflow:hidden;flex:1">other</div></div>`},
		{"growing flex item with explicit width next to fixed sibling", `<div style="display:flex;width:400px;gap:20px"><div style="flex:0 0 100px">side</div><div style="overflow:hidden;flex:1;width:150px"><table width="400" cellpadding="0" cellspacing="0"><tr><td width="200">a</td><td>MARKER</td></tr></table></div></div>`},
		{"grid px track cuts wide table", `<div style="display:grid;grid-template-columns:200px 1fr;width:600px"><div style="overflow:hidden"><table width="400" cellpadding="0" cellspacing="0"><tr><td width="250">a</td><td>MARKER</td></tr></table></div><div>other</div></div>`},
		{"grid percent track cuts wide table", `<div style="display:grid;grid-template-columns:50% 50%;width:600px"><div style="overflow:hidden"><table width="450" cellpadding="0" cellspacing="0"><tr><td width="350">a</td><td>MARKER</td></tr></table></div><div>other</div></div>`},
		{"table width exceeding max-width cuts right:0", `<div style="overflow:hidden;width:350px"><table width="600" style="max-width:300px" cellpadding="0" cellspacing="0"><tr><td style="position:relative">a<div style="position:absolute;right:0;top:0">MARKER</div></td></tr></table></div>`},
	})

	checkBoxes(t, true, []boxCase{
		{"flex fixed basis keeps table that fits", `<div style="display:flex;width:600px"><div style="overflow:hidden;flex:0 0 300px"><table width="250" cellpadding="0" cellspacing="0"><tr><td>MARKER</td></tr></table></div></div>`},
		{"lone growing flex item keeps table that fits", `<div style="display:flex;width:400px"><div style="overflow:hidden;flex:1"><table width="350" cellpadding="0" cellspacing="0"><tr><td width="200">a</td><td>MARKER</td></tr></table></div></div>`},
		{"several growing flex items keep table that fits", `<div style="display:flex;width:600px"><div style="overflow:hidden;flex:1"><table width="250" cellpadding="0" cellspacing="0"><tr><td>MARKER</td></tr></table></div><div style="overflow:hidden;flex:1">other</div></div>`},
		{"grid percent track keeps table that fits", `<div style="display:grid;grid-template-columns:50% 50%;width:600px"><div style="overflow:hidden"><table width="250" cellpadding="0" cellspacing="0"><tr><td>MARKER</td></tr></table></div><div>other</div></div>`},
	})
}

func TestHTMLTableRowWithGridFlexAndBlockDisplay(t *testing.T) {
	checkBoxes(t, false, []boxCase{
		{"tr display:grid stacks td vertically past cut", `<div style="overflow:hidden;height:22px;width:400px"><table cellpadding="0" cellspacing="0"><tr style="display:grid"><td height="20">first</td><td>MARKER</td></tr></table></div>`},
		{"tr display:inline-grid stacks td vertically past cut", `<div style="overflow:hidden;height:22px;width:400px"><table cellpadding="0" cellspacing="0"><tr style="display:inline-grid"><td height="20">first</td><td>MARKER</td></tr></table></div>`},
		{"tr display:grid with explicit table-cell on td", `<div style="overflow:hidden;height:22px;width:400px"><table cellpadding="0" cellspacing="0"><tr style="display:grid"><td style="display:table-cell;height:20px">first</td><td style="display:table-cell">MARKER</td></tr></table></div>`},
		{"tr display:flex treats td as flex item past width", `<div style="overflow:hidden;width:200px"><table cellpadding="0" cellspacing="0"><tr style="display:flex;width:400px"><td style="flex:0 0 250px">first</td><td style="flex:0 0 100px">MARKER</td></tr></table></div>`},
		{"tr display:block stacks td with block display", `<div style="overflow:hidden;height:22px;width:400px"><table cellpadding="0" cellspacing="0"><tr style="display:block"><td style="display:block;height:20px">first</td><td style="display:block">MARKER</td></tr></table></div>`},
	})

	checkBoxes(t, true, []boxCase{
		{"default tr keeps td side by side", `<div style="overflow:hidden;height:26px;width:400px"><table cellpadding="0" cellspacing="0"><tr><td>first</td><td>MARKER</td></tr></table></div>`},
		{"tr display:grid keeps stacked td in tall box", `<div style="overflow:hidden;height:80px;width:400px"><table cellpadding="0" cellspacing="0"><tr style="display:grid"><td height="20">first</td><td>MARKER</td></tr></table></div>`},
		{"tr display:flex keeps fitting flex td", `<div style="overflow:hidden;width:400px"><table cellpadding="0" cellspacing="0"><tr style="display:flex;width:400px"><td style="flex:0 0 150px">first</td><td style="flex:0 0 150px">MARKER</td></tr></table></div>`},
		{"tr display:block keeps ordinary responsive newsletter cells", `<div style="overflow:hidden;height:80px;width:400px"><table cellpadding="0" cellspacing="0"><tr style="display:block"><td style="display:block">first</td><td style="display:block">MARKER</td></tr></table></div>`},
	})
}

func TestHTMLTableInAGridColumnAndAGridWithAHeight(t *testing.T) {
	const lines = `<table cellpadding="0" cellspacing="0"><tr><td>Total</td><td>MARKER</td></tr></table>`
	side := func(columns string) string {
		return `<div style="overflow:hidden;width:300px"><div style="display:grid;grid-template-columns:` + columns + `"><div>Blue jacket</div><div>` + lines + `</div></div></div>`
	}
	rows := `<table cellpadding="0" cellspacing="0">` + strings.Repeat(`<tr><td height="30">Blue jacket</td></tr>`, 7) + `<tr><td height="30">MARKER</td></tr></table>`
	high := func(height string) string {
		return `<div style="display:grid;height:` + height + `"><div>Your order</div><div style="overflow:hidden">` + rows + `</div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"table in a column past the card", side("300px 150px")},
		{"table in a low grid", high("120px")},
	})
	checkWhole(t, []boxCase{
		{"table in a column that fits", side("150px 150px")},
		{"table in a high grid", high("600px")},
	})
}
