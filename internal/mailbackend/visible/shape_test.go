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
		{"trimmed below a picture", `<div style="clip-path:inset(0 0 1px 0);padding:10px"><img src="a.png" width="280"><p>MARKER</p></div>`},
		{"trimmed sides in a padding", `<div style="padding:20px;clip-path:inset(10px)">MARKER</div>`},
		{"a narrow cell", `<table><tr><td style="clip-path:inset(0)">MARKER</td><td>More</td></tr></table>`},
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

// A round or slanted shape shows only a part of the box around it. inbAI reads words where the
// shape is, and leaves out those in its empty corners.
func TestHTMLReadsARoundOrSlantedShape(t *testing.T) {
	square := func(shape, text string) string {
		return `<div style="width:200px;height:200px;clip-path:` + shape + `">` + text + `</div>`
	}
	low := `<div style="padding-top:170px">MARKER</div>`
	arrow := "polygon(0 0,90% 0,100% 50%,90% 100%,0 100%)"
	checkWhole(t, []boxCase{
		{"a round badge", `<div style="width:120px;height:120px;line-height:120px;text-align:center;clip-path:circle(50%)">MARKER</div>`},
		{"a wide round section", `<div style="width:300px;padding:60px;text-align:center;clip-path:ellipse(50% 40%)">MARKER</div>`},
		{"a trimmed corner", square("polygon(0 0,80% 0,100% 20%,100% 100%,0 100%)", low)},
		{"an arrow", `<div style="width:300px;padding:12px 40px 12px 16px;clip-path:` + arrow + `">Order now MARKER</div>`},
		{"an arrow without a width", `<div style="padding:12px 40px 12px 16px;clip-path:` + arrow + `">MARKER</div>`},
		{"a button like an arrow", `<a style="display:inline-block;padding:12px 40px 12px 16px;clip-path:` + arrow + `">MARKER</a>`},
		{"an arrow from right to left", `<div dir="rtl" style="width:300px;padding:12px 16px 12px 40px;clip-path:polygon(100% 0,10% 0,0 50%,10% 100%,100% 100%)">MARKER</div>`},
		{"a cell like an arrow", `<table width="100%"><tr><td style="padding:12px 40px 12px 16px;clip-path:` + arrow + `">MARKER</td><td>More</td></tr></table>`},
		{"a table without a width like an arrow", `<table style="clip-path:` + arrow + `"><tr><td style="padding:20px 40px">MARKER</td></tr></table>`},
		{"a section with both edges slanted", `<div style="padding:60px 20px;clip-path:polygon(0 5%,100% 0,100% 95%,0 100%)">MARKER</div>`},
	})
	checkFlagged(t, []boxCase{ // much of the square is taken off
		{"a triangle with the text in its full corner", square("polygon(0 0,100% 0,0 100%)", "MARKER")},
		{"the lower corner of a triangle", square("polygon(0 0,100% 100%,0 100%)", low)},
	})
	checkBoxes(t, false, []boxCase{
		{"beside a round picture area", square("circle(50%)", "MARKER")},
		{"the empty corner of a triangle", square("polygon(100% 0,100% 100%,0 100%)", "MARKER")},
		{"the other empty corner", square("polygon(0 0,100% 0,0 100%)", `<div style="text-align:right;padding-top:170px">MARKER</div>`)},
		{"beside a narrow shape", square("polygon(45% 0,55% 0,55% 100%,45% 100%,45% 60%,0 60%,0 55%,45% 55%)", "MARKER")},
		{"a shape with crossing sides", square("polygon(0 0,100% 100%,100% 0,0 100%)", `<div style="padding-top:90px">MARKER</div>`)},
		{"a frame with a hole", square("polygon(0 0,100% 0,100% 100%,0 100%,0 0,10% 10%,10% 90%,90% 90%,90% 10%,10% 10%)", `<div style="padding:90px 60px">MARKER</div>`)},
		{"a rule for the parts that are filled", square("polygon(evenodd,0 0,100% 0,100% 100%,0 100%)", "MARKER")},
		{"a drawing", square("path('M0 0H200V200H0Z')", "MARKER")},
		{"a drawing with commands", square("shape(from 0 0,hline to 100%,vline to 100%,hline to 0,close)", "MARKER")},
		{"a drawing somewhere else", square("url(#card)", "MARKER")},
	})
}

// The shape of an element in a line, such as a link, is in the part of it on its first line, and
// nothing of the lines after that is seen.
func TestHTMLReadsTheShapeOfAnElementInALine(t *testing.T) {
	const button = `clip-path:inset(0 round 6px);padding:8px 16px`
	checkWhole(t, []boxCase{
		{"a link", `<p>Order <a style="` + button + `">shoes MARKER</a> now</p>`},
		{"after the link", `<p>Order <a style="` + button + `">shoes</a> MARKER</p>`},
		{"a link in a table", `<table width="600" cellpadding="0" cellspacing="0"><tr><td align="center"><a style="` + button + `">Shoes MARKER</a></td></tr></table>`},
		{"a link in a table in a table", `<table width="100%" cellpadding="0" cellspacing="0"><tr><td align="center"><table cellpadding="0" cellspacing="0"><tr><td><a style="` + button + `">Shoes MARKER</a></td></tr></table></td></tr></table>`},
		{"a button in a cell", `<table><tr><td><a style="` + button + `">Shop MARKER</a></td></tr></table>`},
		{"a button in a table in a table", `<table width="600"><tr><td align="center"><table><tr><td><a style="` + button + `">Shop MARKER</a></td></tr></table></td></tr></table>`},
		{"a button after an icon", `<style>.i::before{content:"";display:inline-block;width:16px;height:16px}</style><p>Order <a class="i" style="` + button + `">shoes MARKER</a></p>`},
		{"a link on one line in a narrow cell", `<table><tr><td>Shoes</td><td><a style="` + button + `;white-space:nowrap">Order MARKER</a></td></tr></table>`},
		{"an item of a list", `<ul><li><a style="clip-path:inset(0)">Shoes MARKER</a></li></ul>`},
		{"text in the middle", `<p style="text-align:center"><span style="clip-path:inset(0)">Shoes MARKER</span></p>`},
		{"a shape with four corners", `<p>Order <b style="clip-path:polygon(0 0,100% 0,100% 100%,0 100%)">shoes MARKER</b></p>`},
		{"an element in the element", `<p><b style="clip-path:inset(0)">Order <i>MARKER</i></b></p>`},
		{"a class", `<style>.a{clip-path:inset(0)}</style><p>Order <a class="a">shoes MARKER</a></p>`},
	})
	narrow := func(in string) string { return `<div style="width:120px">` + in + `</div>` }
	checkBoxes(t, false, []boxCase{
		{"the second line of a link", narrow(`<a style="clip-path:inset(0)">Order some shoes and socks MARKER</a>`)},
		{"a line that ends in the link", `<p><a style="clip-path:inset(0)">Order<br>MARKER</a></p>`},
		{"a line that ends in front of the text", `<style>.i::before{content:"";display:block}</style><p><a class="i" style="clip-path:inset(0)">MARKER</a></p>`},
		{"a line that ends in an element in the link", `<style>.i::after{content:"";display:table}</style><p><a style="clip-path:inset(0)">Order <b class="i">shoes</b> MARKER</a></p>`},
		{"beside the shape", `<p>Order <span style="clip-path:inset(0 0 0 100%)">MARKER</span></p>`},
		{"beside the shape at the end", `<p><span style="clip-path:inset(0 80% 0 0)">Order your shoes MARKER</span></p>`},
		{"below the shape", `<p>Order <span style="clip-path:inset(0 0 100% 0)">MARKER</span></p>`},
		{"a drawing", `<p>Order <span style="clip-path:url(#card)">MARKER</span></p>`},
	})
	// The words on the first line are kept, and so is the rest of the text.
	src := `<p>Hello</p>` + narrow(`See <a style="clip-path:inset(0)">our shoes and all the socks</a> today`)
	if text, removed := HTML(src); !removed || !strings.HasPrefix(text, "Hello\n\nSee our") || strings.Contains(text, "socks") || !strings.HasSuffix(text, "today") {
		t.Errorf("a link on two lines: %q, removed %v", text, removed)
	}
	// It is the same words in each window, so a line that fits only in a wide one is not lost.
	src = `<p>See <a style="clip-path:inset(0)">all the shoes, socks, gloves and hats that we have in the shop</a> today</p>`
	if text, removed := HTML(src); !removed || !strings.HasPrefix(text, "See all the") || !strings.HasSuffix(text, "today") {
		t.Errorf("a long link: %q, removed %v", text, removed)
	}
}

// A box with a place of its own is shown only as far as it is inside the shape of the box around it.
func TestHTMLReadsABoxPlacedInAShape(t *testing.T) {
	in := func(more, place string) string {
		return `<div style="clip-path:inset(0 0 100px 0);height:400px;` + more + `"><p>Shoes</p><div style="position:absolute;` + place + `">MARKER</div></div>`
	}
	checkBoxes(t, true, []boxCase{
		{"above the lower edge", in("position:relative", "bottom:150px")},
		{"above the lower edge, with a padding", in("position:relative;padding:20px", "bottom:150px")},
		{"at the top", in("position:relative", "top:40px")},
	})
	checkBoxes(t, false, []boxCase{
		{"at the lower edge", in("position:relative", "bottom:20px")},
		{"at the lower edge, with a padding", in("position:relative;padding:20px", "bottom:20px")},
		{"at the end of the page", in("", "bottom:-40px")},
		{"at the end of the page, with a padding", in("padding:20px", "bottom:-40px")},
	})
	// Text in a line that is moved up or down leaves the shape as well.
	moved := func(top string) string {
		return `<div style="clip-path:inset(0);height:60px">Shoes <b style="position:relative;top:` + top + `">MARKER</b></div>`
	}
	checkWhole(t, []boxCase{{"a small move", moved("2px")}})
	checkBoxes(t, false, []boxCase{{"a move below the shape", moved("90px")}, {"a move above the shape", moved("-60px")}})
}

// A box that is only as wide as what is in it ends its shape there, and so does what is placed
// from its right side.
func TestHTMLKeepsABadgeOnAButtonWithAShape(t *testing.T) {
	var kept, left []boxCase
	for name, display := range map[string]string{
		"in a line": "display:inline-block", "a float": "float:left", "as wide as its text": "width:fit-content",
		"a table": "display:table", "placed": "position:absolute",
	} {
		for _, shape := range []string{"inset(0 round 12px)", "polygon(0 0,100% 0,100% 98%,0 100%)"} {
			box := func(in string) string {
				return `<div style="font:16px/24px Arial"><div style="position:relative;` + display + `;padding:24px 60px;clip-path:` + shape + `">` + in + `</div></div>`
			}
			kept = append(kept,
				boxCase{name + ", " + shape, box(`<span style="position:absolute;top:4px;right:8px">MARKER</span>Order your shoes`)},
				boxCase{name + ", after the text, " + shape, box(`Order your shoes<span style="position:absolute;top:4px;right:8px">MARKER</span>`)})
			left = append(left, boxCase{name + ", past the right side, " + shape, box(`Order your shoes<span style="position:absolute;top:4px;left:700px">MARKER</span>`)})
		}
	}
	checkBoxes(t, true, kept)
	checkBoxes(t, false, left)
}

// The text of a low box can end below the box around it, also when a box around both has a shape.
func TestHTMLReadsALowBoxInABoxWithAShape(t *testing.T) {
	low := `<div style="overflow:hidden;line-height:40px">two shoes<div style="height:10px">MARKER</div></div>`
	checkBoxes(t, false, []boxCase{
		{"in a shape", `<div style="clip-path:inset(0)">` + low + `</div>`},
		{"with text after it", `<div style="clip-path:inset(0)">` + low + `<p>more</p></div>`},
		{"in a round shape", `<div style="clip-path:circle(80%)">` + low + `</div>`},
		{"in a cell", `<table><tr><td style="clip-path:inset(0)">` + low + `</td></tr></table>`},
		{"in a box that cuts", `<div style="overflow:hidden">` + low + `<p>more</p></div>`},
	})
	checkBoxes(t, true, []boxCase{
		{"a high box", `<div style="clip-path:inset(0)"><div style="overflow:hidden;line-height:40px">two shoes<div style="height:40px">MARKER</div></div></div>`},
	})
}

// A cell with a place of its own and no left or right side stands behind the cells before it.
func TestHTMLReadsACellPlacedBesideItsRow(t *testing.T) {
	in := func(box, table string) string {
		return `<div style="` + box + `"><table ` + table + `><tr><td>Order</td><td>shoes</td><td style="position:absolute;top:0">MARKER</td></tr></table>Socks</div>`
	}
	checkBoxes(t, true, []boxCase{
		{"a wide box", in("position:relative;overflow:hidden;width:300px", "")},
		{"a box that cuts nothing", in("position:relative", "")},
	})
	checkBoxes(t, false, []boxCase{
		{"a narrow box", in("position:relative;overflow:hidden;width:60px", "")},
		{"a table with a shape", in("", `style="clip-path:inset(0)"`)},
		{"a table with a shape in a column", `<div style="position:absolute;overflow:hidden"><div style="column-width:100px;padding-top:60px"><table style="clip-path:inset(0)"><tr><td>Shoes</td><td style="position:absolute;top:60px">MARKER</td></tr></table></div>Socks</div>`},
	})
}

// A shape that takes much off a box keeps the text inside it, with the flag. A box in it that moves
// by a part of its own size is left out.
func TestHTMLSetsTheFlagInAMuchTrimmedBox(t *testing.T) {
	checkFlagged(t, []boxCase{
		{"a wide trimmed edge in a wider padding", `<div style="padding:80px 0;clip-path:inset(60px 0)">MARKER</div>`},
		{"a picture below the text", `<div style="clip-path:inset(0 0 120px 0)"><p>MARKER</p><img src="a.png" width="200" height="200"></div>`},
		{"text in the middle of a shape", `<div style="text-align:center;padding:20px;clip-path:inset(0 25%)">MARKER</div>`},
		{"a middle element with trimmed sides", `<center style="clip-path:inset(0 20%)">MARKER</center>`},
	})
	checkWhole(t, []boxCase{
		{"text after the box", `<div style="padding:80px 0;clip-path:inset(60px 0)"><img src="a.png" width="20" height="20"></div><p>MARKER</p>`},
	})
	moved := func(shape, by string) string {
		return `<div style="width:600px;` + shape + `"><div style="width:200px;transform:translateX(` + by + `)">MARKER</div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"moved to the right by its width", moved("clip-path:inset(0 400px 0 0)", "100%")},
		{"moved to the left by half its width", moved("clip-path:inset(0 0 0 120px)", "-50%")},
	})
	checkBoxes(t, true, []boxCase{{"moved by a length", moved("clip-path:inset(0 400px 0 0)", "10px")}})
	// However the sides are written, and whatever moves the text.
	for _, shape := range []string{
		"inset(0 50% 0 0)", "polygon(0 0,50% 0,50% 100%,0 100%)", "rect(0 50% 100% 0)", "xywh(0 0 50% 100%)",
		"circle(200px at 100px 50%)", "ellipse(150px 90% at 0 50%)", "polygon(0 0,70% 0,30% 100%,0 100%)",
	} {
		for _, in := range []string{
			`<div style="transform:rotate(180deg)">MARKER</div>`, `<div style="transform:scaleX(-1)">MARKER</div>`, `<div style="translate:60%">MARKER</div>`,
			`<div style="display:grid;grid-template-columns:1fr 1fr"><div>Shoes</div><div>MARKER</div></div>`, `<div style="columns:2"><p>Shoes</p><p>MARKER</p></div>`,
		} {
			for _, width := range []string{"", "width:600px;"} {
				if _, removed := HTML(`<div style="` + width + `clip-path:` + shape + `">` + in + `</div>`); !removed {
					t.Errorf("%s%s around %s: removed is false", width, shape, in)
				}
			}
		}
	}
}

// A shape on a word does not change how a line past the side of the page is read.
func TestHTMLSetsTheFlagForALongLineBesideAShape(t *testing.T) {
	long := "<pre>" + strings.Repeat("order ", 400) + "</pre>end"
	checkFlagged(t, []boxCase{
		{"no shape", `<body style="overflow:hidden"><b>MARKER</b>` + long},
		{"a shape", `<body style="overflow:hidden"><b style="clip-path:inset(0)">MARKER</b>` + long},
		{"a shape that grows", `<body style="overflow:hidden"><b style="clip-path:circle(100%)">MARKER</b>` + long},
		{"a shape with corners", `<body style="overflow:hidden"><b style="clip-path:polygon(0 0,100% 0,100% 100%,0 100%)">MARKER</b>` + long},
	})
}

// A box as wide as what is in it is not smaller than its min-width, and a word at its right side
// can be past the edge of the box around it.
func TestHTMLLeavesOutTextInAShapeWithALeastWidth(t *testing.T) {
	const word = `<span style="position:absolute;top:2px;right:8px">MARKER</span>Order</div></div>`
	const outer, inner = `<div style="width:150px;overflow:hidden;font:16px/24px Arial">`, `<div style="position:relative;clip-path:inset(0);`
	checkBoxes(t, false, []boxCase{
		{"a float", outer + inner + `float:left;min-width:400px">` + word},
		{"a table", outer + inner + `display:table;min-width:400px">` + word},
		{"a part of the box around it", outer + inner + `float:left;min-width:200%">` + word},
	})
	checkBoxes(t, true, []boxCase{
		{"a least width that fits", outer + inner + `float:left;min-width:100px">` + word},
	})
}

// A small label at the right side of a button with a least width is in the shape of the button.
func TestHTMLKeepsALabelOnAButtonWithALeastWidth(t *testing.T) {
	const label = `<span style="position:absolute;top:0;right:0;font-size:11px">MARKER</span>Order now</a></div>`
	checkBoxes(t, true, []boxCase{
		{"a button", `<div style="font:16px/24px Arial"><a style="display:inline-block;min-width:200px;position:relative;clip-path:inset(0)">` + label},
	})
}

// A placed label is not on the line of the link that it is in, so the link's own words stay in the
// first line of its shape.
func TestHTMLKeepsTheWordsOfALinkWithALabelAndAShape(t *testing.T) {
	const link = `<p style="font:16px/24px Arial">Hi <a style="position:relative;clip-path:inset(0)">`
	const label = `<span style="position:absolute;top:2px;left:2px">New</span>`
	checkBoxes(t, true, []boxCase{
		{"no label", link + `MARKER</a> and more</p>`},
		{"an empty label", link + `<span style="position:absolute;top:2px;left:2px"></span>MARKER</a> and more</p>`},
	})
	if text, _ := HTML(link + label + `Order now</a> and more</p>`); !strings.Contains(text, "Order now") {
		t.Errorf("the words of the link are left out: %q", text)
	}
	checkBoxes(t, false, []boxCase{
		{"a later line", `<div style="width:120px">` + link + label + `Order this now<br>MARKER</a></p></div>`},
	})
}

// A shape that an animation leaves on an element counts as one in its style. One that it takes away
// again does not.
func TestHTMLReadsAShapeThatAnAnimationSets(t *testing.T) {
	steps := func(body, src string) string {
		return `<style>@keyframes open{` + body + `}.x{animation:open 1s both}</style>` + src
	}
	const (
		half = `to{clip-path:inset(0 50% 0 0)}`
		all  = `from{clip-path:inset(0 100% 0 0)}to{clip-path:inset(0)}`
		wide = `<div class="x" style="width:300px"><p style="margin:0 0 0 200px">MARKER</p></div>`
		link = `<div style="width:120px;font:16px/24px Arial">Hi <a class="x">Order this<br>MARKER</a></div>`
	)
	checkBoxes(t, false, []boxCase{
		{"a box", steps(half, wide)},
		{"a box that cuts off its text", steps(half, `<div style="overflow:hidden">`+wide+`</div>`)},
		{"a second line", steps(all, link)},
		{"a second line, in the style attribute", `<style>@keyframes open{` + all + `}</style>` + strings.Replace(link, `class="x"`, `style="animation:open 1s both"`, 1)},
		{"at any step", strings.Replace(steps(all, wide), "both", "infinite", 1)},
	})
	checkBoxes(t, true, []boxCase{
		{"a box that opens", steps(all, wide)},
		{"a box that opens in one that cuts off its text", steps(all, `<div style="overflow:hidden">`+wide+`</div>`)},
		{"a shape that ends", strings.Replace(steps(half, wide), " both", "", 1)},
		{"a first line", steps(all, `<p>Hi <a class="x">MARKER</a></p>`)},
	})
}

// A word past the side of the page is found beside a box that cuts at its right side.
func TestHTMLSetsTheFlagForAWideBoxBesideAShape(t *testing.T) {
	const wide = `<div style="width:3000px;text-align:right">MARKER</div>end`
	checkFlagged(t, []boxCase{
		{"no shape", `<body style="margin:0;overflow:hidden"><b>hi</b>` + wide},
		{"a shape", `<body style="margin:0;overflow:hidden"><b style="clip-path:inset(0)">hi</b>` + wide},
	})
}

// The numbers past the edge are left out and the ones before it stay.
func TestHTMLReadsNumbersInANarrowShape(t *testing.T) {
	src := `<div style="width:300px;white-space:nowrap;clip-path:inset(0 200px 0 0)">w1 w2 w3 w10 w11 w12 w13 w14 w15 w16</div>`
	text, removed := HTML(src)
	if !removed || !strings.HasPrefix(text, "w1 w2") || strings.Contains(text, "w13") {
		t.Errorf("numbers in a narrow shape: %q, removed %v", text, removed)
	}
}

// The sides of a rect() can be very far away.
func TestHTMLReadsARectWithSidesFarAway(t *testing.T) {
	rect := func(v string) string { return `<div style="position:absolute;clip:rect(` + v + `)">MARKER</div>` }
	checkWhole(t, []boxCase{
		{"9999px", rect("0,9999px,9999px,0")}, {"auto", rect("auto,auto,auto,auto")},
		{"99999999px", rect("0px,99999999px,99999999px,0px")}, {"from far above", rect("-9999px,9999px,9999px,-9999px")},
	})
	checkBoxes(t, false, []boxCase{
		{"from too far to the left", rect("0,99999999px,9999px,-99999999px")},
		{"from too far above", rect("-99999999px,9999px,99999999px,0")},
	})
}

// checkFlagged checks that MARKER is kept in each case, with the flag.
func checkFlagged(t *testing.T, cases []boxCase) {
	t.Helper()
	checkBoxes(t, true, cases)
	for _, c := range cases {
		if _, removed := HTML(c.src); !removed {
			t.Errorf("%s: removed is false", c.name)
		}
	}
}

// checkWhole checks that MARKER is kept in each case and that nothing is left out.
func checkWhole(t *testing.T, cases []boxCase) {
	t.Helper()
	checkBoxes(t, true, cases)
	for _, c := range cases {
		if _, removed := HTML(c.src); removed {
			t.Errorf("%s: removed is true", c.name)
		}
	}
}

// Working out a shape is counted, so a message full of them stops at the limit of the work.
func TestHTMLCountsTheWorkOfShapes(t *testing.T) {
	large(t)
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

// A polygon is read once, and only its outermost points say where it ends. One with very many
// points is not worked out.
func TestShapeOfALongPolygon(t *testing.T) {
	round := func(n int) string {
		var b strings.Builder
		fmt.Fprintf(&b, "polygon(0 %dpx", (n-1)*(n-1))
		for i := range n {
			fmt.Fprintf(&b, ",%dpx %dpx", i, i*i)
		}
		return b.String() + ")"
	}
	sh, c := newSheet(), &computed{font: 16, rem: 16}
	s := sh.shapeOf(round(100))
	if !s.known || s.none || len(s.points[0]) != 101 || len(s.ends[0]) > 4 || len(s.ends[1]) > 4 || sh.shapeOf(round(100)) != s {
		t.Errorf("%d points, %d and %d ends, known %v, none %v", len(s.points[0]), len(s.ends[0]), len(s.ends[1]), s.known, s.none)
	}
	if got, _ := c.shapeSides(s, "div", frame{tall{px: 200}, tall{px: 100}}); got.right.px != 99 || got.bottom.px != 99*99 {
		t.Errorf("it ends at %v and %v", got.right.px, got.bottom.px)
	}
	if s := sh.shapeOf(round(10_000)); !s.known || !s.none {
		t.Errorf("a polygon with 10,000 points: known %v, none %v", s.known, s.none)
	}
}
