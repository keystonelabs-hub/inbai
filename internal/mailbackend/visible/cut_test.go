// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

const cutBox = `<div style="font:16px/20px Arial;overflow:hidden;`

// Text that a box cuts off is left out, or the message says that text is missing.
func TestHTMLNotesTextThatABoxCutsOff(t *testing.T) {
	for _, tt := range []struct{ name, src string }{
		{"in a column past the right side of a phone", cutBox + `"><div style="margin-left:400px;width:300px">Lunch</div></div>`},
		{"at the right, where a later margin moves it", cutBox + `width:600px;direction:rtl"><div style="width:450px"><div style="margin-inline-start:200px;margin-right:-200px">Lunch</div></div></div>`},
		{"in the second of two boxes on one line", cutBox + `white-space:nowrap"><div style="display:inline-block;width:100%">See you</div><div style="display:inline-block;width:100%">Lunch</div></div>`},
		{"at the right, moved further", cutBox + `width:300px"><div style="margin-left:auto;width:100px;transform:translateX(120px)">Lunch</div></div>`},
		{"in a float at the right, moved further", cutBox + `width:300px"><div style="float:right;transform:translateX(100px)">Lunch</div></div>`},
		{"drawn larger", cutBox + `width:300px;height:100px"><div style="width:300px;padding:30px 0;transform:scale(1.6)">Lunch</div></div>`},
		{"drawn nearer", cutBox + `width:200px;height:200px"><div style="width:200px;height:200px;transform:perspective(100px) translateZ(80px)">Lunch</div></div>`},
		{"behind who looks at it", `<div style="transform:perspective(100px) translateZ(120px)">Lunch</div>`},
		{"at the end of a line in a typewriter font", cutBox + `width:300px;white-space:nowrap;font-family:Courier New,monospace">illi illi illi illi illi illi illi illi</div>`},
		{"after wide spaces", cutBox + `width:200px;white-space:nowrap">See you` + strings.Repeat("\u2003", 14) + `Lunch</div>`},
		{"below cells with a wide space", cutBox + `width:367px;font-size:20px;line-height:24px;max-height:48px"><table cellpadding="0" cellspacing="0"><tr><td>Winter1 order2` + "\u2003" + `Copenhagen3</td><td>it4` + "\u2003" + `today5</td></tr></table><div>Lunch</div></div>`},
		{"at the end of a line that stays beside a float", cutBox + `width:220px"><div style="float:left;width:100px;height:60px"></div><pre style="font:16px/20px Arial;margin:0">See you there on Monday Lunch</pre></div>`},
		{"in a grid after a line with only a space", cutBox + `width:400px;height:60px;margin-top:100px"><div style="margin-top:-20px"><div style="display:inline-grid"><div>&nbsp;</div><div style="position:absolute;left:0;margin-left:-60px">Lunch</div><div>See you there</div></div></div></div>`},
		{"in a column past the right side of a page", cutBox + `"><div style="width:33%;margin-left:100%">Lunch</div></div>`},
		{"in the middle of a wide column of a page", cutBox + `"><div style="width:100%;margin-left:60%;text-align:center">See you there on Monday Lunch</div></div>`},
		{"in columns to the left", cutBox + `width:300px"><div style="text-align:center;margin-left:-200px;columns:2">Lunch</div></div>`},
		{"at the right, with a margin at the start side too", cutBox + `width:300px;direction:rtl"><div style="width:450px"><div style="margin-right:300px;margin-inline-end:0">Lunch</div></div></div>`},
		{"at the right, with a margin at the right side too", cutBox + `width:300px;direction:rtl"><div style="width:450px"><div style="margin-inline-start:310px;margin-left:0">Lunch</div></div></div>`},
		{"as wide as its box and drawn larger", cutBox + `width:300px;height:100px"><div style="padding:30px 0;transform:scale(1.6)">See you there on Monday Lunch</div></div>`},
		{"left of a box that is drawn a little larger", cutBox + `max-width:600px"><div style="transform:scale(1.05)"><div style="margin-left:-400px">Lunch</div></div></div>`},
		{"left of a wide box that is drawn a little larger", cutBox + `max-width:600px"><div style="width:100%;transform:scale(1.05)"><div style="margin-left:-400px">Lunch</div></div></div>`},
		{"left of a box that is too wide", cutBox + `width:300px"><div style="width:900px"><div style="margin-left:-200px">Lunch</div></div></div>`},
		{"on a line with a high box beside it", cutBox + `height:40px">Lunch <span style="display:inline-block;height:140px;position:relative;left:-9000px"></span></div>`},
		{"in a table with a wide column", cutBox + `width:600px"><table width="200" style="table-layout:fixed"><tr><td>Hi</td><td><table width="100%" style="table-layout:fixed"><tr><td width="300"><table width="150" align="right" style="table-layout:fixed"><tr><td align="right"><div style="width:500px">Lunch</div></td></tr></table></td></tr></table></td></tr></table></div>`},
		{"in a column past the right side", `<div style="overflow:hidden;max-width:90%"><table width="100%" style="table-layout:fixed"><tr><td><table width="130%"><tr><td></td><td width="100"><table align="right"><tr><td>Lunch</td></tr></table></td></tr><tr><td nowrap>See you there on Monday</td><td><div style="width:300px"></div></td></tr></table></td><td style="width:120px"></td></tr></table></div>`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, removed := HTML(tt.src); !removed {
				t.Errorf("HTML(%s) = %q, false, want true", tt.src, got)
			}
		})
	}
}

func TestHTMLKeepsTextThatABoxShows(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"at the right, where a later margin keeps it", cutBox + `width:600px;direction:rtl"><div style="width:450px"><div style="margin-right:-200px;margin-inline-start:20px">Lunch</div></div></div>`, "Lunch"},
		{"at the right, moved a little", cutBox + `width:300px"><div style="margin-left:auto;width:100px;transform:translateX(20px)">Lunch</div></div>`, "Lunch"},
		{"in a float at the right", cutBox + `width:300px"><div style="float:right">Lunch</div></div>`, "Lunch"},
		{"drawn a little larger", cutBox + `width:300px;height:100px"><div style="width:300px;padding:30px 0;text-align:center;transform:scale(1.2)">Lunch</div></div>`, "Lunch"},
		{"drawn a little nearer", cutBox + `width:200px;height:60px"><div style="padding:20px 0;text-align:center;transform:perspective(100px) translateZ(10px)">Lunch</div></div>`, "Lunch"},
		{"in a typewriter font", cutBox + `width:300px;white-space:nowrap;font-family:Courier New,monospace">illi illi illi illi</div>`, "illi illi illi illi"},
		{"after a few wide spaces", cutBox + `width:200px;white-space:nowrap">See you` + "\u2003\u2003\u2003" + `Lunch</div>`, "See you\u2003\u2003\u2003Lunch"},
		{"on a line that stays beside a float", cutBox + `width:330px"><div style="float:left;width:100px;height:60px"></div><p style="margin:0;white-space:nowrap">See you there on Monday</p></div>`, "See you there on Monday"},
		{"in two columns", cutBox + `width:600px"><div style="float:left;width:48%">Lunch</div><div style="float:right;width:48%">on Monday</div></div>`, "Lunch\non Monday"},
		{"in two columns of a fixed width", cutBox + `width:600px"><div style="float:left;width:280px">Lunch</div><div style="float:right;width:280px">on Monday</div></div>`, "Lunch\non Monday"},
		{"in two columns of a page", cutBox + `"><div style="float:left;width:48%">Lunch</div><div style="float:right;width:48%">on Monday</div></div>`, "Lunch\non Monday"},
		{"in columns that go below each other on a phone", cutBox + `"><div style="float:left;width:300px">Lunch</div><div style="float:left;width:300px">on Monday</div><div style="float:right;width:300px">at noon</div></div>`, "Lunch\non Monday\nat noon"},
		{"in a column at the right of a page", cutBox + `"><div style="margin-left:auto;width:300px">Lunch</div></div>`, "Lunch"},
		{"beside a column of a page", cutBox + `"><div style="float:left;width:48%">Lunch</div><div style="margin-left:50%">on Monday</div></div>`, "Lunch\non Monday"},
		{"after a box with only a space", cutBox + `width:400px;white-space:nowrap"><span style="display:inline-block;width:60px">&nbsp;</span>Lunch</div>`, "Lunch"},
		{"after a small box with a wide space", cutBox + `width:400px"><span style="display:inline-block;white-space:nowrap;font-size:6px">` + "\u2003" + `</span>Lunch</div>`, "Lunch"},
		{"in a line below a low box with a space", cutBox + `"><div style="height:10px">&nbsp;</div><p style="margin:0">Lunch <span style="display:inline-block">on Monday</span> <b>at noon</b></p></div>`, "Lunch on Monday at noon"},
		{"in a line with a button below a low box with a space", cutBox + `"><div style="height:10px">&nbsp;</div><h2 style="margin:0;line-height:20px"><a style="display:inline-block;padding:6px 12px">Lunch</a><b>on Monday</b></h2></div>`, "Lunch on Monday"},
		{"at the right, with two margins at the left", cutBox + `width:300px;direction:rtl"><div style="width:450px;margin-left:300px;margin-inline-start:20px">Lunch</div></div>`, "Lunch"},
		{"in a button at the right, moved a little", cutBox + `width:300px"><div style="text-align:right">Lunch <a style="display:inline-block;padding:4px 16px;position:relative;left:2px">Monday</a></div></div>`, "Lunch Monday"},
		{"in a float at the right, moved a little", cutBox + `width:600px"><div style="text-align:right;padding-right:10px"><div style="float:right;position:relative;left:1px">Lunch</div></div></div>`, "Lunch"},
		{"in a button at the right of a page", cutBox + `"><div style="text-align:right"><a style="display:inline-block;width:100px;white-space:nowrap">Lunch</a></div></div>`, "Lunch"},
		{"in two boxes at the right of a page", cutBox + `"><div style="text-align:right;white-space:nowrap"><span style="display:inline-block;width:100px">Lunch</span><span style="display:inline-block;width:100px">Monday</span></div></div>`, "Lunch Monday"},
		{"in a price with small spaces", cutBox + `width:200px">The new price for this order is 1` + "\u202F299\u202F" + `kr today. See you there.</div>`, "The new price for this order is 1\u202F299\u202Fkr today. See you there."},
		{"in a price with small spaces in a part of its own", cutBox + `width:180px">Your new total for this order is <b>1` + "\u202F299\u202F" + `kr</b> today. See you there.</div>`, "Your new total for this order is 1\u202F299\u202Fkr today. See you there."},
		{"in a price with small spaces after a picture", cutBox + `width:200px"><img src="x" width="200" height="60"><b>12` + "\u202F299\u202F" + `kr</b><br>Blue lamp</div>`, "12\u202F299\u202Fkr\nBlue lamp"},
		{"in a price with small spaces after a label", cutBox + `width:200px"><span style="display:inline-block;width:200px">Order total</span><b>12` + "\u202F299\u202F" + `kr</b><br>Blue lamp</div>`, "Order total 12\u202F299\u202Fkr\nBlue lamp"},
		{"after a line with only a space", cutBox + `height:60px"><div>&nbsp;</div><div>Lunch</div></div>`, "Lunch"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, removed := HTML(tt.src); got != tt.want || removed {
				t.Errorf("HTML(%s) = %q, %v, want %q, false", tt.src, got, removed, tt.want)
			}
		})
	}
}

// A fixed table can have many columns, and each of its cells counts those before it.
func TestHTMLPlacesTheCellsOfAWideTable(t *testing.T) {
	cells := strings.Repeat(`<td>a</td>`, 3000)
	src := `<table style="table-layout:fixed;width:600px">` + strings.Repeat(`<tr>`+cells+`</tr>`, 10) + `</table>`
	if _, removed := HTML(src); removed {
		t.Error("HTML of a wide table says that text is missing")
	}
}
