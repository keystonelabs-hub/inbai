// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// checkKept checks that text is kept, and nothing is noted as left out.
func checkKept(t *testing.T, cases map[string]string) {
	t.Helper()
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if text, removed := HTML(src); text != "some words" || removed {
				t.Errorf("HTML = %q, %v; want %q, false", text, removed, "some words")
			}
		})
	}
}

// Math with a percentage is a part of the box around the element when that box is known.
func TestHTMLReadsMathInTheRealBox(t *testing.T) {
	const box = `<div style="position:relative;width:600px;height:300px">`
	checkKept(t, map[string]string{
		"placed in the middle":        box + `<div style="position:absolute;top:20px;width:300px;left:calc(50% - 150px)">some words</div></div>`,
		"a wide one in the middle":    box + `<div style="position:absolute;top:20px;width:500px;left:calc(50% - 250px)">some words</div></div>`,
		"placed at the end":           box + `<div style="position:absolute;top:20px;width:200px;left:calc(100% - 220px)">some words</div></div>`,
		"moved to the middle":         `<div style="width:600px"><div style="position:relative;left:calc(50% - 250px);width:500px">some words</div></div>`,
		"the rest of a line":          `<div style="width:1000px"><div style="overflow:hidden;width:calc(100% - 620px)">some words</div></div>`,
		"a column with a least width": `<div style="max-width:600px"><div style="display:inline-block;overflow:hidden;min-width:50%;max-width:100%;width:calc((480px - 100%) * 480)">some words</div></div>`,
		"in a wrapper in the middle":  `<div style="max-width:600px;margin:0 auto">` + box + `<div style="position:absolute;top:20px;width:300px;left:calc(50% - 150px)">some words</div></div></div>`,
	})
}

func TestPlaceOfABox(t *testing.T) {
	win := &window{w: 1000, h: 800}
	page := pageSpan(win, true)
	var s shift
	s.pct, s.v = [2]float64{0.5, 0.5}, -500
	if by, err := page.moved(&s, win); err != scrollBar/2 || by != (rates{}) {
		t.Errorf("half the page less half the window: rate %v, off by %v; want 0 and %v", by, err, scrollBar/2)
	}
	s.pct = [2]float64{}
	if _, err := page.moved(&s, win); err != pageMargin {
		t.Errorf("a fixed distance: off by %v; want %v", err, pageMargin)
	}
	if p := pageSpan(win, false); p != nowhere {
		t.Errorf("a page read in one window: %v; want nowhere", p)
	}
}

// Padding in percent is a part of a known box too, so what is placed in it has a known place.
func TestHTMLKeepsTextPlacedInABoxWithPaddingInPercent(t *testing.T) {
	const card = `<div style="max-width:640px;margin:0 auto">`
	const placed = `<div style="position:absolute;left:calc(50% - 130px)">some words</div>`
	checkKept(t, map[string]string{
		"on two sides":     card + `<div style="padding-inline:5%"><div style="position:relative">` + placed + `</div></div></div>`,
		"on every side":    card + `<div style="padding:0 5%"><div style="position:relative">` + placed + `</div></div></div>`,
		"on the same box":  card + `<div style="padding:0 5%;position:relative">` + placed + `</div></div>`,
		"at the left side": `<div style="max-width:640px"><div style="padding:0 5%;position:relative">` + placed + `</div></div>`,
		"a moved word":     `<b style="position:relative;left:calc(1% + 3px);margin-left:4px">some words</b>`,
		"a moved link":     `<a style="position:relative;left:2%;padding:4px 10%">some words</a>`,
	})
}
