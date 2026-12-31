// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"fmt"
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

// A browser that knows these elements draws them in a size of its own, and one that does not lays
// out what is in them, so text after one can be outside a box that cuts off its content, whatever
// size the message gives it.
func TestHTMLLeavesOutTextAfterABrowserDrawnControl(t *testing.T) {
	const (
		line = `<div style="overflow:hidden;width:300px;white-space:nowrap">`
		low  = `<div style="overflow:hidden;height:40px">`
		card = `<div style="position:relative;overflow:hidden">`
		tall = `<div style="height:300px"></div>`
		row  = `<div>MARKER</div></div>`
	)
	var cases []boxCase
	for _, tag := range []string{"geolocation", "usermedia", "camera", "microphone", "install", "fencedframe"} {
		control := func(attrs, inner string) string { return "<" + tag + " " + attrs + ">" + inner + "</" + tag + ">" }
		cases = append(cases,
			boxCase{tag + " on the same line", line + control("", "") + "MARKER</div>"},
			boxCase{tag + " on the left", line + control(`style="float:left"`, "") + "MARKER</div>"},
			boxCase{tag + " with a width", line + control(`style="width:1px;max-width:1px"`, "") + "MARKER</div>"},
			boxCase{tag + " with a height", low + control(`style="display:block;height:1px"`, "") + row},
			boxCase{tag + " with a height of 0", low + control(`style="display:block;height:0"`, "") + row},
			boxCase{tag + " with a greatest height", low + control(`style="display:block;max-height:1px"`, tall) + row},
			boxCase{tag + " with a height attribute", low + control(`height="1" style="display:block"`, tall) + row},
			boxCase{tag + " without a box", low + control(`style="display:contents"`, tall) + row},
			boxCase{tag + " without a box, placed", low + control(`style="display:contents;position:absolute"`, tall) + row},
			boxCase{tag + " sized as if empty", low + control(`style="display:block;contain:size"`, tall) + row},
			boxCase{tag + " before a placed line", card + control("", "") + `text<b style="position:absolute;top:150px">MARKER</b></div>`},
			boxCase{tag + " before a line placed from the bottom", card + control("", "") + `<b style="position:absolute;bottom:150px">MARKER</b></div>`},
			boxCase{tag + " before a line placed at the bottom", card + control("", "") + `<b style="position:absolute;bottom:0">MARKER</b></div>`},
			boxCase{tag + " before a line placed above the top", card + control("", "") + `<b style="position:absolute;top:-60px">MARKER</b></div>`},
			boxCase{tag + " after a placed line", card + `<b style="position:absolute;bottom:30px">MARKER</b>` + control("", "") + `</div>`},
			boxCase{tag + " before a line pulled up", `<div style="position:relative;overflow:clip;display:flex">` + control("", "") + `<b style="position:absolute;top:50%;margin-top:-60px">MARKER</b></div>`},
			boxCase{tag + " before a line pulled up in a box that paints alone", `<div style="position:relative;contain:paint">` + control("", "") + `<b style="position:absolute;top:50%;margin-top:-60px">MARKER</b></div>`},
			boxCase{tag + " before a wide float", low + control("", tall) + `<div style="float:left;width:100%">MARKER</div></div>`},
			boxCase{tag + " that floats before a wide float", low + control(`style="float:left"`, tall) + `<div style="float:left;width:100%">MARKER</div></div>`},
			boxCase{tag + " before a table on the left", low + control("", tall) + `<table align=left width=100%><tr><td>MARKER</table></div>`},
			boxCase{tag + " before a line pulled up in a box without a height", `<div style="overflow:hidden">` + control("", "") + `<div style="margin-top:-200px">MARKER</div></div>`},
			boxCase{tag + " in a row", `<div style="overflow:hidden;display:flex;width:300px;height:40px">` + control("", "") + `<div style="flex:none">MARKER</div></div>`},
			boxCase{tag + " with a padding before a placed line", card + control(`height="300" style="padding:200px"`, "") + `text<b style="position:absolute;top:150px">MARKER</b></div>`},
		)
	}
	checkBoxes(t, false, cases)
	// In no such box, and without such an element, text stays.
	checkBoxes(t, true, []boxCase{
		{"in no box", `<div><camera></camera>MARKER</div>`},
		{"after the box", `<div style="overflow:hidden;height:40px"><camera></camera></div>MARKER`},
		{"an element no browser knows", `<div style="overflow:hidden;height:40px"><notice></notice>MARKER</div>`},
		{"in a drawing", `<div style="overflow:hidden;height:40px"><svg width="1" height="1"><camera></camera></svg>MARKER</div>`},
	})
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

// What stands in an element that is not read is laid out too. The text around it is still read.
func TestHTMLReadsThePageAroundAnElementThatIsNotRead(t *testing.T) {
	inside := map[string]string{
		"a table":           "<table><tr><td>a</td><td>b</td></tr></table>",
		"a box in a line":   `a <b style="display:inline-block">b</b>`,
		"a row":             `<div style="display:flex"><p>a</p><p>b</p></div>`,
		"one in the other":  `<camera><table><tr><td>a</td></tr></table></camera>`,
		"a table in a list": "<ul><li><table><tr><td>a</td></tr></table></li></ul>",
	}
	const page = "a page that cuts" // how much room the element takes up in it is not known
	around := map[string]string{
		"a box that cuts": `<div style="overflow:hidden;width:200px">hello %s</div><p>after</p>`,
		page:              `<body style="overflow:hidden"><p>hello</p>%s<p>after</p>`,
		"one line":        `<div style="overflow:hidden;width:200px;white-space:nowrap">hello %s</div><p>after</p>`,
		"a cell":          `<table><tr><td style="overflow:hidden">hello %s</td></tr></table><p>after</p>`,
	}
	for _, tag := range []string{"geolocation", "usermedia", "camera", "microphone", "install", "fencedframe", "datalist", "dialog"} {
		for in, what := range inside {
			for name, src := range around {
				for _, style := range []string{"", ` style="display:inline-block"`} {
					t.Run(tag+"/"+name+"/"+in+style, func(t *testing.T) {
						src := fmt.Sprintf(src, "<"+tag+style+">"+what+"</"+tag+">")
						if text, removed := HTML(src); !strings.Contains(text, "after") && (name != page || !removed) {
							t.Errorf("HTML(%q) = %q, want the text after it", src, text)
						}
					})
				}
			}
		}
	}
}
