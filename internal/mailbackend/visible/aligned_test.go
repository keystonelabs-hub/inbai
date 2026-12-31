// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// Text in the middle or at the right side of a box that is wider than the room around it is cut
// off where its last words are, and the words before them are still seen.
func TestHTMLPlacesEachWordOfAnAlignedLine(t *testing.T) {
	const (
		cut   = `<div style="overflow:hidden;width:400px">`
		right = cut + `<table width="520"><tr><td align="right">`
		mid   = cut + `<table width="700"><tr><td align="center">`
		text  = cut + `<p style="text-align:right;width:520px`
		end   = `</td></tr></table></div>`
	)
	checkBoxes(t, true, []boxCase{
		{"first of a line at the right", right + `MARKER is the number of the order` + end},
		{"with a line below it", right + `MARKER is the number of the order<br>Thank you` + end},
		{"first of a line in the middle", mid + `MARKER is the number of the order that we sent today` + end},
		{"in a block", text + `">MARKER is the number of the order</p></div>`},
		{"with a known font", text + `;font:14px Arial">MARKER is the number of the order</p></div>`},
		{"with a typewriter font", text + `;font-family:monospace;font-size:14px">MARKER is the number of the order</p></div>`},
	})
	checkBoxes(t, false, []boxCase{
		{"last of a line at the right", right + `Here is the number of the order MARKER` + end},
		{"last of a short line at the right", right + `Order MARKER` + end},
		{"all of a line at the right", right + `MARKER` + end},
		{"short text after it", right + `MARKER is paid` + end},
		{"last of a line in the middle", mid + `Here is the number of the order that we sent MARKER` + end},
		{"after a bold word", cut + `<p style="width:700px;text-align:center">Here is <b>the</b> number of the order that we sent MARKER</p></div>`},
		{"in the middle of a block", cut + `<p style="width:600px;text-align:center">Here is the number of the order that we sent you on Monday MARKER</p></div>`},
	})
}

// A cell of a table whose columns have a known width stands where they say, also when the table
// is wider than the room around it.
func TestHTMLPlacesTheColumnsOfAWideTable(t *testing.T) {
	const cut = `<div style="overflow:hidden;width:400px"><table width="600" style="table-layout:fixed`
	checkBoxes(t, true, []boxCase{
		{"the second of two", cut + `"><tr><td>Total</td><td>MARKER</td></tr></table></div>`},
		{"the second of three", cut + `"><tr><td>Total</td><td>MARKER</td><td>EUR</td></tr></table></div>`},
	})
	checkBoxes(t, false, []boxCase{
		{"the third of three", cut + `"><tr><td>Total</td><td>EUR</td><td>MARKER</td></tr></table></div>`},
		{"at the right side", cut + `"><tr><td>Total</td><td align="right">MARKER</td></tr></table></div>`},
	})
}
