// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"fmt"
	"strings"
	"testing"
)

// teaser is a box with more in it than its style shows.
func teaser(style string) string {
	return `<div style="` + style + `"><div style="height:200px">The first lines.</div><div>MARKER</div></div>`
}

func TestHTMLDropsTextOutsideTheShapeOfABox(t *testing.T) {
	var cases []boxCase
	for _, style := range []string{
		"clip-path:inset(0);height:40px", "clip-path:inset(0 round 8px);height:40px", "clip-path:inset(0);max-height:40px",
		"-webkit-clip-path:inset(0);height:40px", "clip-path:inset(0 0 180px 0)", "clip-path:inset(0 0 90% 0)",
		"clip-path:rect(0 100% 40px 0)", "clip-path:rect(auto auto 40px auto)", "clip-path:xywh(0 0 100% 40px)",
		"clip-path:polygon(0 0,100% 0,100% 100%,0 100%);height:40px", "clip-path:polygon(evenodd,0 0,100% 0,100% 40px,0 30px)",
		"clip-path:circle(60px at 50% 20px)", "clip-path:ellipse(50% 40px at 50% 0)", "clip-path:circle(closest-side);height:40px",
		"clip-path:border-box;height:40px", "clip-path:padding-box;height:40px", "clip-path:inset(0) content-box;height:40px;padding:4px",
		"clip-path:circle(50cqw);height:40px",
		"position:absolute;clip:rect(0,300px,40px,0)", "position:absolute;clip:rect(auto,auto,40px,auto)", "position:fixed;top:0;clip:rect(0 300px 40px 0)",
		"overflow-block:hidden;height:40px", "overflow-block:clip;height:40px", "overflow-inline:hidden;height:40px", "overflow-y:visible;overflow-block:hidden;height:40px", "overflow:hidden;overflow-block:visible;height:40px",
		"overflow-block:auto;height:0", "overflow:visible;overflow-block:auto;height:0", "overflow:hidden;overflow-block:auto;height:40px",
		"clip-path:inset(0 0 180px 0);clip-path:circle(50% at 1px 2px 3px)",
		"writing-mode:vertical-rl;overflow-inline:hidden;height:40px;width:40px",
	} {
		cases = append(cases, boxCase{style, teaser(style)})
	}
	card := func(in string) string { return `<div style="clip-path:inset(0);position:relative">` + in + `</div>` }
	cases = append(cases, []boxCase{
		{"to the left of the shape", `<div style="clip-path:inset(0 0 0 200px)">MARKER</div>`},
		{"above the shape", `<div style="clip-path:inset(60px 0 0 0)">MARKER<div style="height:200px">More</div></div>`},
		{"beside a box with a width", `<div style="clip-path:inset(0);width:200px"><div style="margin-left:260px">MARKER</div></div>`},
		{"placed below a card", card("New" + placedLow)},
		{"placed beside a card", card(`New<div style="position:absolute;left:100%;top:0">MARKER</div>`)},
		{"placed from a box further out", `<div style="position:relative"><div style="clip-path:inset(0);height:40px">New<div style="position:absolute;top:200px">MARKER</div></div></div>`},
		{"moved below a card with a height", `<div style="clip-path:inset(0);height:40px">New<div style="position:relative;top:60px">MARKER</div></div>`},
		{"margin above a card", `<div style="clip-path:inset(0);padding-top:1px"><div style="margin-top:-60px">MARKER</div><div style="height:100px">New</div></div>`},
		{"card in a card", card(`<div style="clip-path:inset(0);height:200px"><div style="height:80px">New</div></div><div style="clip-path:inset(0);height:20px"><div style="height:40px">New</div>MARKER</div>`)},
		{"shape and clip", `<div style="position:absolute;clip:rect(0,300px,400px,0);clip-path:inset(0 0 180px 0)"><div style="height:200px">New</div>MARKER</div>`},
		{"on a phone", `<style>@media (max-width:600px){.a{clip-path:inset(0);height:40px}}</style><div class="a"><div style="height:200px">New</div>MARKER</div>`},
		{"with many sums", teaser("clip-path:polygon(0 0,100% 0,100% 40px" + sumPoints(20) + ")")},
	}...)
	checkBoxes(t, false, cases)
}

// sumPoints are n points of a polygon that are math.
func sumPoints(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, ",calc(1%% + %dpx) 0", i)
	}
	return b.String()
}

func TestHTMLKeepsTextInsideTheShapeOfABox(t *testing.T) {
	var cases []boxCase
	for _, style := range []string{
		"clip-path:none;height:40px", "clip-path:inset(0)", "clip-path:inset(0 round 12px)", "clip-path:inset(0);height:300px", "clip-path:inset(-500px);height:40px",
		"clip-path:circle(2000px);height:40px", "clip-path:rect(auto auto auto auto)", "clip-path:rect(0 100% 300px 0)", "clip-path:xywh(0 0 100% 100%)",
		"clip-path:polygon(0 0,100% 0,100% 100%,0 95%)", "clip-path:ellipse(100% 100% at 50% 50%)", "clip-path:border-box", "clip-path:margin-box",
		"clip:rect(0,300px,40px,0)", "position:relative;clip:rect(0,300px,40px,0)", "position:absolute;clip:auto;height:40px", "position:absolute;clip:rect(0,300px,300px,0)",
		"overflow-block:visible;height:40px", "overflow-block:hidden", "overflow-block:hidden;overflow-y:visible;height:40px",
		"overflow-block:hidden;height:300px",
	} {
		cases = append(cases, boxCase{style, teaser(style)})
	}
	card := func(in string) string {
		return `<div style="clip-path:inset(0 round 12px);position:relative;background:#eef;padding:16px">` + in + `</div>`
	}
	cases = append(cases, []boxCase{
		{"badge on a card", card(`<img src="a.png" width="280" height="100">` + badge)},
		{"table in a card", card(`<table width="100%"><tr><td style="padding:10px">Shoes</td><td>MARKER</td></tr></table>`)},
		{"margins through the top", `<div style="clip-path:inset(0)"><p style="margin:30px 0">First</p><p>MARKER</p></div>`},
		{"slanted banner", `<div style="clip-path:polygon(0 0,100% 0,100% 85%,0 100%);padding:40px 20px 80px">MARKER</div>`},
		{"round picture with a name below", `<div><img src="a.png" width="80" height="80" style="clip-path:circle(50%)"></div><div>MARKER</div>`},
		{"after the box", `<div style="clip-path:inset(0);height:20px">New</div><p>MARKER</p>`},
		{"table cell", `<table width="100%"><tr><td style="clip-path:inset(0 round 8px);padding:10px">MARKER</td><td>More</td></tr></table>`},
		{"button with a trimmed edge", `<a style="display:inline-block;padding:12px 24px;background:#06c;clip-path:inset(1px round 6px)">MARKER</a>`},
		{"badge with a slanted side", `<span style="display:inline-block;padding:4px 16px;clip-path:polygon(0 0,100% 0,calc(100% - 8px) 100%,0 100%)">MARKER</span>`},
		{"table with a trimmed edge", `<table cellpadding="10" style="clip-path:inset(1px)"><tr><td>Shoes and socks</td><td>MARKER</td></tr></table>`},
		{"cell with a trimmed edge", `<table width="100%"><tr><td style="padding:10px;clip-path:inset(1px)">MARKER</td><td>More</td></tr></table>`},
		{"float with a trimmed edge", `<div style="float:right;padding:8px;clip-path:inset(2px)">Order now MARKER</div>`},
		{"narrow cell with trimmed sides", `<table width="100%"><tr><td width="1" style="padding:4px;clip-path:inset(0 .5px)">MARKER</td><td>More</td></tr></table>`},
		{"text in the middle of a shape", `<div style="text-align:center;padding:20px;clip-path:inset(0 25%)">MARKER</div>`},
		{"a middle element with trimmed sides", `<center style="clip-path:inset(0 20%)">MARKER</center>`},
		{"trimmed below a picture", `<div style="clip-path:inset(0 0 1px 0);padding:10px"><img src="a.png" width="280"><p>MARKER</p></div>`},
		{"not on a phone", `<style>@media (max-width:600px){.a{clip-path:inset(0)}}</style><div class="a"><div style="height:200px">New</div>MARKER</div>`},
	}...)
	checkBoxes(t, true, cases)
	for _, c := range cases {
		if _, removed := HTML(c.src); removed {
			t.Errorf("%s: removed is true", c.name)
		}
	}
}

// A table without a width is as wide as what is in it, so its right side is known.
func TestHTMLReadsTheShapeOfATableWithoutAWidth(t *testing.T) {
	table := func(shape string) string {
		return `<div style="font:14px/21px Arial"><table style="clip-path:` + shape + `"><tr><td style="padding:20px">Order your shoes MARKER</td></tr></table></div>`
	}
	around := func(shape, in string) string {
		return `<div style="font:14px/21px Arial"><div style="display:inline-block;clip-path:` + shape + `">` + in + `</div></div>`
	}
	var kept, dropped []boxCase
	for _, shape := range []string{"inset(4px)", "inset(0 3px)", "inset(0 4px 0 0)", "inset(1%)", "polygon(3% 0,97% 0,97% 100%,3% 100%)", "inset(4px round 8px)"} {
		kept = append(kept, boxCase{shape, table(shape)})
	}
	for _, shape := range []string{"inset(0 60px 0 0)", "inset(0 40% 0 0)", "polygon(0 0,60% 0,60% 100%,0 100%)"} {
		dropped = append(dropped, boxCase{shape, table(shape)})
	}
	kept = append(kept, []boxCase{
		{"in a box around it", around("inset(4px)", `<table><tr><td style="padding:20px">Order your shoes MARKER</td></tr></table>`)},
		{"room in the cells", `<table cellpadding="20" style="clip-path:inset(4px)"><tr><td>Order your shoes MARKER</td></tr></table>`},
		{"cell with a width", `<table style="clip-path:inset(4px)"><tr><td width="240" style="padding:20px">Order your shoes MARKER</td></tr></table>`},
		{"two rows", `<table style="clip-path:inset(4px)"><tr><td style="padding:20px">Shoes</td></tr><tr><td style="padding:20px">Order your shoes MARKER</td></tr></table>`},
		{"table in a table", `<table style="clip-path:inset(4px)"><tr><td><table><tr><td style="padding:20px">Order your shoes MARKER</td></tr></table></td></tr></table>`},
	}...)
	dropped = append(dropped, []boxCase{
		{"in a box around it", around("inset(0 60px 0 0)", `<table><tr><td style="padding:20px">Order your shoes MARKER</td></tr></table>`)},
		{"room in the cells", `<table cellpadding="20" style="clip-path:inset(0 60px 0 0)"><tr><td>Order your shoes MARKER</td></tr></table>`},
		{"text drawn beside its place", `<table style="clip-path:inset(0 4px)"><tr><td style="padding:20px">Order <span style="position:relative;left:900px">MARKER</span></td></tr></table>`},
		{"space that is a part of the width", `<table align="left" style="clip-path:inset(0 60px)"><tr><td style="padding:5%">MARKER</td></tr></table>`},
	}...)
	checkBoxes(t, true, kept)
	checkBoxes(t, false, dropped)
	for _, c := range kept {
		if _, removed := HTML(c.src); removed {
			t.Errorf("%s: removed is true", c.name)
		}
	}
}

// Points in px stand beside points in percent, and a 0 can have a unit.
func TestHTMLReadsASlantedSectionWithPointsInPx(t *testing.T) {
	section := func(points string) string {
		return `<div style="padding:30px 20px;clip-path:polygon(` + points + `)"><h1 style="font-size:clamp(24px,5vw,48px);margin:0">MARKER</h1><p>Order your shoes</p></div>`
	}
	var kept, dropped []boxCase
	for _, points := range []string{
		"0 0,100% 0,100% 100%,20px 100%", "20px 0,100% 0,100% 100%,0 100%", "0px 0px,100% 0px,100% 90%,0px 100%", "0 0,100% 0,calc(100% - 20px) 100%,0 100%",
		"0 0,100% 0,100% calc(100% - 4vw),0 100%",
	} {
		kept = append(kept, boxCase{points, section(points)})
	}
	for _, points := range []string{"0 0,100% 0,100% 20px,0 20px", "300px 0,100% 0,100% 100%,60% 100%", "0px 0px,100% 0px,100% 5%,0px 2%"} {
		dropped = append(dropped, boxCase{points, section(points)})
	}
	checkBoxes(t, true, kept)
	checkBoxes(t, false, dropped)
	for _, c := range kept {
		if _, removed := HTML(c.src); removed {
			t.Errorf("%s: removed is true", c.name)
		}
	}
}

// What is too wide for a box with lines from right to left sticks out on its left. As on the other
// side, a newsletter that has the room on a desktop keeps its text in a narrower window.
func TestHTMLReadsAShapeAroundTextFromRightToLeft(t *testing.T) {
	const phones = `<style>.t{width:600px}@media(max-width:480px){.t{width:100%!important}}</style>`
	section := func(css, text string) string { return phones + `<div dir="rtl" style="` + css + `">` + text + `</div>` }
	table := `<table class="t"><tr><td style="padding:20px">MARKER</td></tr></table>`
	kept := []boxCase{
		{"a slanted section", section("clip-path:polygon(0 0,100% 0,100% 90%,0 100%)", table)},
		{"a lower edge that is trimmed", section("clip-path:inset(0 0 10% 0)", table)},
		{"all sides trimmed", section("clip-path:inset(3px)", table)},
		{"a table with a width in a section with a padding", section("clip-path:inset(0 0 10% 0);padding:20px", `<table width="600"><tr><td>MARKER</td></tr></table>`)},
		{"a wide box", section("clip-path:inset(0 0 10% 0)", `<div style="width:600px">MARKER</div>`)},
		{"no more than the empty right side is trimmed", section("clip-path:inset(0 20px 0 0);padding:0 20px", `<p>MARKER</p>`)},
	}
	checkBoxes(t, true, kept)
	for _, c := range kept {
		if _, removed := HTML(c.src); removed {
			t.Errorf("%s: removed is true", c.name)
		}
	}
	checkBoxes(t, false, []boxCase{
		{"the right side is trimmed", section("clip-path:inset(0 40% 0 0)", `<p>MARKER</p>`)},
		{"a line to the right of the box", section("clip-path:inset(0)", `<p>Hello</p><p style="margin-right:-3000px">MARKER</p>`)},
		{"a line at the left of a trimmed box", section("clip-path:inset(0 0 0 200px)", `<p>Hello</p><p style="text-align:left">MARKER</p>`)},
		{"a box to the left of the box", section("clip-path:inset(0)", `<p>Hello</p><div style="width:300px;position:absolute;left:-600px">MARKER</div>`)},
		{"a wide box in one with a width", section("clip-path:inset(0);width:300px", `<div style="width:600px"><div dir="ltr">MARKER</div></div>`)},
	})
}

// Working out a shape is counted, so a message full of them stops at the limit of the work.
func TestHTMLCountsTheWorkOfShapes(t *testing.T) {
	const style = `<style>i{display:inline-block;clip-path:polygon(0 0,99% 0,9vw 99%)}</style>`
	if text, removed := HTML(style + strings.Repeat("<i>Shoes</i> ", 40_000)); !removed || text != "" {
		t.Errorf("a message with 40,000 shapes gave %d bytes, removed %v", len(text), removed)
	}
	if text, _ := HTML(strings.Repeat(`<p><a style="display:inline-block;padding:12px;clip-path:inset(0 round 6px)">Shoes</a></p>`, 2000)); strings.Count(text, "Shoes") != 2000 {
		t.Errorf("a message with 2,000 buttons kept %d", strings.Count(text, "Shoes"))
	}
}

func TestShapeSides(t *testing.T) {
	c := &computed{font: 16, rem: 16, win: &desktopWindow}
	for p, v := range map[prop]string{pPadTop: "10px", pPadRight: "20px", pPadBottom: "30px", pPadLeft: "40px"} {
		c.own[p] = v
	}
	for v, want := range map[string]string{
		"inset(0)":                                  "0 200 100 0",
		"inset(5px)":                                "5 195 95 5",
		"inset(5px 10%)":                            "5 180 95 20",
		"inset(5px 10% 50%)":                        "5 180 50 20",
		"inset(1px 2px 3px 4px round 5px)":          "1 198 97 4",
		"inset(-10px)":                              "-10 210 110 -10",
		"inset(calc(10% + 1px) 0 0 1em)":            "11 200 100 16",
		"inset(0) content-box":                      "10 180 70 40",
		"content-box":                               "10 180 70 40",
		"border-box":                                "0 200 100 0",
		"rect(10px 150px 90% 5px round 4px)":        "10 150 90 5",
		"rect(auto auto 0 auto)":                    "0 200 0 0",
		"xywh(10px 20% 50% 30px)":                   "20 110 50 10",
		"circle(30px)":                              "20 130 80 70",
		"circle()":                                  "0 150 100 50",
		"circle(farthest-side)":                     "-50 200 150 0",
		"circle(10px at 20px 30px)":                 "20 30 40 10",
		"circle(10px at right 20px bottom 30px)":    "60 190 80 170",
		"circle(10px at bottom left)":               "90 10 110 -10",
		"circle(10px at top)":                       "-10 110 10 90",
		"ellipse(25% 50%)":                          "0 150 100 50",
		"ellipse(farthest-side 10px at 0 0)":        "-10 200 10 -200",
		"polygon(50% 0,100% 100%,0 80%)":            "0 200 100 0",
		"polygon(evenodd,10px 5px,60px 5px,1em 9%)": "5 60 9 10",
		"polygon(10px 5px,calc(50% + 1px) 5px,20px 40px,30px 20px,15px 30px)": "5 101 40 10",
		"inset(0 0 1% 0)":               "0 200 99 0",
		"path(\"M0 0h10v10z\")":         "",
		"url(#a)":                       "",
		"shape(from 0 0,hline to 100%)": "",
		"inset(1cqw)":                   "",
	} {
		s, known := c.shapeSides(readShape(v), "div", frame{tall{px: 200}, tall{px: 100}})
		got := ""
		if known {
			got = fmt.Sprintf("%.4g %.4g %.4g %.4g", s.top.px, s.right.px, s.bottom.px, s.left.px)
		}
		if got != want {
			t.Errorf("%s: %q, want %q", v, got, want)
		}
	}
}

// A polygon is read once, and only its outermost points count.
func TestShapeOfALongPolygon(t *testing.T) {
	var b strings.Builder
	b.WriteString("polygon(0 0")
	for i := range 5000 {
		fmt.Fprintf(&b, ",%d%% %dpx,%dpx %dem", i%100, i, i, i%7)
	}
	sh := newSheet()
	v := b.String() + ")"
	s := sh.shapeOf(v)
	if !s.known || s.none || len(s.points[0]) > 6 || len(s.points[1]) > 6 || sh.shapeOf(v) != s {
		t.Errorf("%d and %d places, known %v, none %v", len(s.points[0]), len(s.points[1]), s.known, s.none)
	}
	c := &computed{font: 16, rem: 16}
	if got, _ := c.shapeSides(s, "div", frame{tall{px: 200}, tall{px: 100}}); got.right.px != 4999 || got.bottom.px != 4999 {
		t.Errorf("it ends at %v and %v", got.right.px, got.bottom.px)
	}
}
