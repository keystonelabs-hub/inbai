// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// boxCase is a page with the text MARKER in it.
type boxCase struct{ name, src string }

// checkBoxes reads each page and checks that MARKER is in its text when shown is true, and
// that it is left out and the flag set when shown is false.
func checkBoxes(t *testing.T, shown bool, cases []boxCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, removed := HTML("<p>start</p>" + c.src)
			if !strings.Contains(got, "start") {
				t.Fatalf("the first line is missing: %q", got)
			}
			if has := strings.Contains(got, "MARKER"); has != shown {
				t.Errorf("text %q, want MARKER shown: %v", got, shown)
			}
			if !shown && !removed {
				t.Error("removed is false")
			}
		})
	}
}

const (
	lowBox  = `<div style="--a:900px;overflow:hidden;height:100px">`
	wideBox = `<div style="--a:20px;overflow:hidden;max-width:600px">`
	lineBox = `<div style="--a:900px;overflow:hidden;width:300px;white-space:nowrap">`
)

func TestHTMLKeepsTextThatALengthThatIsNotKnownDoesNotMove(t *testing.T) {
	checkBoxes(t, true, []boxCase{
		{"nothing clips", `<div style="--a:900px"><div style="height:var(--a)"></div>MARKER</div>`},
		{"text before it", lowBox + `MARKER<div style="height:var(--a)"></div></div>`},
		{"in a box with its own height", lowBox + `<div style="height:20px"><div style="height:var(--a)"></div></div>MARKER</div>`},
		{"clipped only at the sides", wideBox + `<div style="height:var(--a)">x</div>MARKER</div>`},
		{"padding, clipped only at the sides", wideBox + `<div style="padding-bottom:var(--a)">x</div>MARKER</div>`},
		{"greatest height, clipped only at the sides", wideBox + `<div style="max-height:var(--a)">x</div>MARKER</div>`},
		{"in a lower box of its own", wideBox + `<div style="height:var(--a)"></div><div style="overflow:hidden;height:50px">MARKER</div></div>`},
		{"the clipping box is lower on the page", `<div style="--a:900px;height:var(--a)"></div><div style="overflow:hidden;height:50px">MARKER</div>`},
		{"a box out of the flow", `<div style="--a:900px;overflow:hidden;height:100px;position:relative"><div style="position:absolute;height:var(--a)">x</div>MARKER</div>`},
		{"text with its own place", `<div style="--a:900px;overflow:hidden;height:100px;position:relative"><div style="height:var(--a)"></div><div style="position:absolute;top:5px">MARKER</div></div>`},
		{"a cell beside it", lowBox + `<table><tr><td style="height:var(--a)"></td><td valign=top>MARKER</td></tr></table></div>`},
		{"padding below in the clipping box", `<div style="--a:20px;overflow:hidden;height:100px;padding-bottom:var(--a)">MARKER</div>`},
	})
}

// The same space is no reason to leave out text that fits every window.
func TestHTMLKeepsTextBelowASpaceInPercent(t *testing.T) {
	low := func(height, in string) string {
		return `<div style="overflow:hidden;height:` + height + `">` + in + `</div>`
	}
	checkBoxes(t, true, []boxCase{
		{"nothing clips", `<div style="padding-top:29%">MARKER</div>`},
		{"the box has no height", `<div style="overflow:hidden;border-radius:8px"><div style="padding-top:20%"></div><p>MARKER</p></div>`},
		{"a box around it has a width", `<div style="max-width:600px">` + low("400px", `<div style="padding-top:29%">MARKER</div>`) + `</div>`},
		{"it fits every window", low("400px", `<div style="padding-top:10%">MARKER</div>`)},
	})
}

// Math that gives less than 0 does not pull the text out of its box, and a plain number
// below 0 does nothing.
func TestHTMLKeepsTextBesideMathBelowZero(t *testing.T) {
	checkBoxes(t, true, []boxCase{
		{"a plain line height below 0", `<div style="overflow:hidden;line-height:-10px">MARKER</div>`},
		{"height", `<div style="overflow:hidden;height:100px"><div style="height:calc(10px - 160px)">x</div>MARKER</div>`},
		{"padding on the left", `<div style="overflow:hidden;width:300px"><div style="padding-left:calc(10px - 160px)">MARKER</div></div>`},
		{"padding above", `<div style="overflow:hidden;height:100px"><div style="padding-top:calc(10px - 160px)">MARKER</div></div>`},
		{"padding of the clipping box", `<div style="overflow:hidden;height:20px;padding-top:calc(10px - 160px)">MARKER</div>`},
	})
}
