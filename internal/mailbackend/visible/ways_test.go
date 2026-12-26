// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// order is an order mail in a card that cuts off what is too wide. style is that of the text
// and button that of the button under it.
func order(style, button string) string {
	return `<div style="max-width:600px;overflow:hidden;border-radius:8px"><h1 style="font-size:20px">Thank you for your order</h1>` +
		`<p style="font-size:16px;` + style + `">Hello Anna, we have packed your two blue cups and the tea pot, and the parcel leaves ` +
		`our warehouse tomorrow morning. You get a message with a tracking number as soon as it is on its way. MARKER</p>` +
		`<table><tr><td style="white-space:nowrap">Order 1042</td><td style="white-space:nowrap">2 x cup</td></tr></table>` +
		`<div style="padding:16px"><a href="https://shop.example.com/1042" style="display:inline-block;padding:10px 18px;` + button + `">See the order</a></div></div>`
}

func TestHTMLKeepsAnOrderMail(t *testing.T) {
	for _, c := range []struct{ name, style, button string }{
		{"no style", "", ""},
		{"normal through a variable", "--wrap:normal;white-space:var(--wrap)", ""},
		{"a variable that is not set", "white-space:var(--wrap)", ""},
		{"normal when the variable is not set", "white-space:var(--wrap, normal)", ""},
		{"kept spaces through a variable", "--wrap:pre-wrap;white-space:var(--wrap)", ""},
		{"kept line breaks through a variable", "--wrap:pre-line;white-space:var(--wrap)", ""},
		{"wrap through a variable", "--wrap:wrap;text-wrap:var(--wrap)", ""},
		{"balanced lines through a variable", "--wrap:balance;text-wrap:var(--wrap)", ""},
		{"a button that moves a little", "", "transform:translateY(-1px)"},
		{"a button that moves to the side", "", "transform:translate(2px, 1px)"},
		{"a button that is moved with translate", "", "translate:0 2px"},
		{"a button in its own layer", "", "transform:translate3d(0,0,0)"},
		{"a button that is a bit larger", "", "transform:scale(1.05)"},
		{"a button of one and a half times its size", "", "scale:1.5"},
		{"a button that is turned", "", "transform:rotate(-2deg) translateX(4px)"},
		{"a button as wide as its word", "", "width:min-content"},
		{"a text that moves a little", "transform:translateX(4px)", ""},
	} {
		text, removed := HTML(order(c.style, c.button))
		for _, want := range []string{"Thank you", "Hello Anna", "warehouse", "MARKER", "Order 1042", "2 x cup", "See the order"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %q is missing in %q", c.name, want, text)
			}
		}
		if removed {
			t.Errorf("%s: removed is true", c.name)
		}
	}
}

func TestHTMLReadsWhiteSpaceThroughAVariable(t *testing.T) {
	const long = "Your parcel is on its way and comes tomorrow between nine and twelve MARKER"
	box := func(style, text string) string {
		return `<div style="width:200px;overflow:hidden"><div style="` + style + `">` + text + `</div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"one line", box("--w:nowrap;white-space:var(--w)", long)},
		{"spaces and one line", box("--w:pre;white-space:var(--w)", long)},
		{"one line when the variable is not set", box("white-space:var(--w, nowrap)", long)},
		{"the variable is set in a sheet", "<style>:root{--w:nowrap}</style>" + box("white-space:var(--w)", long)},
		{"on the box that cuts", `<div style="width:200px;overflow:hidden;--w:nowrap;white-space:var(--w)">` + long + `</div>`},
		{"set outside the box that cuts", `<div style="--w:nowrap;white-space:var(--w)">` + box("", long) + `</div>`},
		{"text-wrap", box("--w:nowrap;text-wrap:var(--w)", long)},
		{"text-wrap-mode", box("--w:nowrap;text-wrap-mode:var(--w)", long)},
		{"many spaces", box("--w:pre;white-space:var(--w)", "cups"+strings.Repeat(" ", 80)+"MARKER")},
		{"a variable in another one", box("--v:nowrap;--w:var(--v);white-space:var(--w)", long)},
	})
	checkBoxes(t, true, []boxCase{
		{"lines that wrap", box("--w:normal;white-space:var(--w)", long)},
		{"a word that is no value", box("--w:none;white-space:var(--w)", long)},
		{"another variable beside it", box("--c:red;--w:normal;white-space:var(--w);border-color:var(--c)", long)},
		{"a short text on one line", box("--w:nowrap;white-space:var(--w)", "MARKER")},
		{"line breaks in one line", box("--w:nowrap;white-space:var(--w)", "Your parcel<br>is on its way<br>MARKER")},
		{"wraps again inside", box("--w:nowrap;white-space:var(--w)", `<p style="white-space:normal">`+long+`</p>`)},
		{"no box that cuts", `<div style="--w:nowrap;white-space:var(--w)">` + long + `</div>`},
		{"letters that are more than one byte", box("--w:pre-line;white-space:var(--w)", "Pakken kommer på lørdag før kl. tolv, og sjåføren ringer først MARKER")},
	})
	// What stands before the edge is kept.
	if text, removed := HTML(box("--w:nowrap;white-space:var(--w)", "Så kommer "+long)); !strings.HasPrefix(text, "Så kommer Your") || !removed {
		t.Errorf("text %q, removed %v", text, removed)
	}
}

func TestOtherWays(t *testing.T) {
	const normal, line, pre, preLine, breaks = 1, 2, 4, 8, 16
	for _, c := range []struct {
		from uint8
		v    string
		want uint8
	}{
		{normal, "normal", 0},
		{line, "nowrap", 0},
		{normal, opaqueMore, normal},
		{line, opaqueMore, normal | line},
		{normal, opaqueLine, normal | line},
		{breaks, opaqueLine, normal | line | breaks | breaks<<1},
		{normal, opaqueSpace, normal | pre},
		{normal, opaqueValue, normal | line | pre | preLine},
	} {
		if got := otherWays(c.from, c.v); got != c.want {
			t.Errorf("otherWays(%06b, %q) = %06b, want %06b", c.from, c.v, got, c.want)
		}
	}
}

func TestVarSpace(t *testing.T) {
	for _, c := range []struct{ val, want string }{
		{"var(--a)", "var(--a)"},
		{"var( --a ,Normal )", "var(--a normal)"},
		{"var(--a, var(--b))", opaqueValue},
		{"var(--a) var(--b)", opaqueValue},
		{"env(a)", opaqueValue},
	} {
		if got := varSpace(c.val); got != c.want {
			t.Errorf("varSpace(%q) = %q, want %q", c.val, got, c.want)
		}
	}
}

func TestHTMLFollowsATransformInABoxThatCuts(t *testing.T) {
	box := func(style, inner string) string {
		return `<div style="width:200px;height:60px;overflow:hidden"><div style="` + style + `">` + inner + `</div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"to the right", box("transform:translateX(230px)", "MARKER")},
		{"to the left", box("transform:translate(-120px, 0)", "MARKER")},
		{"up", box("transform:translateY(-70px)", "MARKER")},
		{"down", box("transform:translate3d(0, 70px, 0)", "MARKER")},
		{"translate", box("translate:230px", "MARKER")},
		{"two moves", box("translate:120px;transform:translateX(120px)", "MARKER")},
		{"a move of a larger box", box("transform:scale(2) translateX(120px)", "MARKER")},
		{"matrix", box("transform:matrix(1, 0, 0, 1, 230, 0)", "MARKER")},
		{"a box in it that cuts too", box("transform:translateX(230px)", `<div style="width:90px;height:30px;overflow:hidden">MARKER</div>`)},
		{"a button", `<div style="width:200px;height:60px;overflow:hidden">one <a style="display:inline-block;transform:translateX(-160px)">MARKER</a></div>`},
		{"a placed box in it", box("height:20px;transform:translateY(60px)", `<div style="position:absolute;top:0;left:0">MARKER</div>`)},
		{"a fixed box in it", box("height:20px;transform:translateY(60px)", `<div style="position:fixed;top:0;left:0">MARKER</div>`)},
		{"a placed box in one that is larger", box("height:20px;transform:scale(3)", `<div style="position:absolute;top:30px;left:0">MARKER</div>`)},
		{"a placed box in one that is not moved", box("height:20px;margin-top:70px;transform:scale(1)", `<div style="position:absolute;top:0;left:0">MARKER</div>`)},
		{"a fixed box in one with a filter", box("height:20px;margin-top:70px;filter:grayscale(1)", `<div style="position:fixed;top:0;left:0">MARKER</div>`)},
		{"a placed box in one with a layout of its own", box("height:20px;margin-top:70px;contain:layout", `<div style="position:absolute;top:0;left:0">MARKER</div>`)},
		{"a placed box in one below a space", box("height:20px;margin-top:70px;position:relative", `<div style="position:absolute;top:0;left:0">MARKER</div>`)},
		{"a placed box in one moved by translate", box("height:20px;translate:0 60px", `<div style="position:absolute;top:0">MARKER</div>`)},
		{"a placed box in one with a scale", box("height:20px;margin-top:70px;scale:1", `<div style="position:absolute;top:0">MARKER</div>`)},
		{"a box without a width that ends at the left edge", `<div style="width:200px;height:60px;overflow:hidden"><div style="position:relative;height:40px">one<div style="position:absolute;right:200px">MARKER</div></div></div>`},
		{"a box without a width that ends before the left edge by its margin", `<div style="width:200px;height:60px;overflow:hidden"><div style="position:relative;height:40px">one<div style="position:absolute;right:190px;margin-right:12px">MARKER</div></div></div>`},
		{"a box placed from the right past the space at the side", `<div style="width:600px;height:200px;overflow:hidden"><div style="position:relative;padding:40px 100px;height:120px">one<div style="position:absolute;top:20px;right:620px;width:100px">MARKER</div></div></div>`},
		{"a box without a width that is moved less than back", `<div style="width:200px;height:60px;overflow:hidden"><div style="position:relative;height:40px">one<div style="position:absolute;right:300px;transform:translateX(80px)">MARKER</div></div></div>`},
		{"a box without a width that is moved further to the left", `<div style="width:200px;height:60px;overflow:hidden"><div style="position:relative;height:40px">one<div style="position:absolute;right:200px;transform:translateX(-80px)">MARKER</div></div></div>`},
		{"a table that starts far to the right in a box before the edge", `<div style="width:200px;height:60px;overflow:hidden"><div style="position:relative;height:40px">one<div style="position:absolute;right:200px"><table><tr><td width=9990>one<td>MARKER</table></div></div></div>`},
		{"moved away under one of two names", box("transform:none;-moz-transform:translateX(230px)", "MARKER")},
		{"moved away under the plain one of two names", box("transform:translateX(230px);-moz-transform:none", "MARKER")},
		{"made small under one of two names", box("transform:translateX(1px);-moz-transform:scale(0)", "MARKER")},
		{"a fixed box in one that is moved under one of two names", box("height:20px;transform:none;-moz-transform:translateY(70px)", `<div style="position:fixed;top:0;left:0">MARKER</div>`)},
		{"lines in a box with a style that is not known", `<style>:root{--w:pre}</style><div style="width:200px;height:60px;font:14px/20px Arial;overflow:hidden">one` + "<div style=\"white-space:var(--w)\">a\nb\nc</div>MARKER</div>"},
		{"many times larger", box("transform:scale(8);transform-origin:-90px 0", "MARKER")},
	})
	checkBoxes(t, true, []boxCase{
		{"a small move of a button", `<div style="width:200px;height:60px;overflow:hidden">one <a style="display:inline-block;padding:4px 10px;transform:translateY(-1px)">MARKER</a></div>`},
		{"a small move", box("transform:translate(10px, 4px)", "MARKER")},
		{"there and back", box("transform:translateX(230px)", `<div style="transform:translateX(-230px)">MARKER</div>`)},
		{"back from a margin", box("margin-left:-230px;transform:translateX(230px)", "MARKER")},
		{"a placed box in it that is back", box("height:20px;transform:translateY(60px)", `<div style="position:absolute;top:-50px;left:0">MARKER</div>`)},
		{"a fixed box that no box holds", box("height:20px;margin-top:70px", `<div style="position:fixed;top:0;left:0">MARKER</div>`)},
		{"a fixed box in one that is only placed", box("position:relative;height:20px;margin-top:70px", `<div style="position:fixed;top:0">MARKER</div>`)},
		{"a box without a width that ends past the left edge by its margin", `<div style="width:200px;height:60px;overflow:hidden"><div style="position:relative;height:40px">one<div style="position:absolute;right:200px;margin-right:-80px">MARKER</div></div></div>`},
		{"a box without a width that ends past the left edge", `<div style="width:200px;height:60px;overflow:hidden"><div style="position:relative;height:40px">one<div style="position:absolute;right:120px">MARKER</div></div></div>`},
		{"a placed box in one with no transform", box("height:20px;margin-top:70px;transform:none", `<div style="position:absolute;top:0">MARKER</div>`)},
		{"a box placed from the right in one with a transform with space at its sides", `<div style="width:600px;height:200px;overflow:hidden"><div style="transform:translateZ(0);padding:40px 100px;height:120px">one<div style="position:absolute;top:20px;right:20px;width:420px">MARKER</div></div></div>`},
		{"a box placed from the right in one with a filter with space at its sides", `<div style="width:600px;height:200px;overflow:hidden"><div style="filter:brightness(1);padding:40px 100px;height:120px">one<div style="position:absolute;top:20px;right:20px;width:420px">MARKER</div></div></div>`},
		{"a box placed from the right in a placed one with space at its sides", `<div style="width:600px;height:200px;overflow:hidden"><div style="position:relative;padding:40px 100px;height:120px">one<div style="position:absolute;top:20px;right:20px;width:420px">MARKER</div></div></div>`},
		{"a box without a width that is moved back", `<div style="width:200px;height:60px;overflow:hidden"><div style="position:relative;height:40px">one<div style="position:absolute;right:200px;transform:translateX(80px)">MARKER</div></div></div>`},
		{"a box without a width that translate moves back", `<div style="width:200px;height:60px;overflow:hidden"><div style="position:relative;height:40px">one<div style="position:absolute;right:200px;translate:80px">MARKER</div></div></div>`},
		{"a box from the right with a width", `<div style="width:200px;height:60px;overflow:hidden"><div style="position:relative;height:40px">one<div style="position:absolute;right:100px;width:100px">MARKER</div></div></div>`},
		{"a box with a largest width", `<div style="width:200px;height:60px;overflow:hidden"><div style="position:relative;height:40px">one<div style="position:absolute;right:200px;max-width:20px;white-space:nowrap">to us all in MARKER</div></div></div>`},
		{"moved a little under two names", box("transform:translateX(9px);-moz-transform:translateX(12px)", "MARKER")},
		{"after a box that is moved", box("transform:translateX(230px)", "one") + "MARKER"},
		{"next to a box that is moved", `<div style="width:200px;height:60px;overflow:hidden"><div style="transform:translateX(230px)">one</div>MARKER</div>`},
		{"a span, which is not moved", `<div style="width:200px;height:60px;overflow:hidden"><span style="transform:translateX(230px)">MARKER</span></div>`},
		{"the box that cuts moves", `<div style="width:200px;height:60px;overflow:hidden;transform:translateX(230px)">MARKER</div>`},
		{"in the middle", `<div style="position:relative;width:200px;height:60px;overflow:hidden"><div style="position:absolute;left:50%;top:50%;transform:translate(-50%,-50%)">MARKER</div></div>`},
		{"larger, in a box that does not cut", `<div style="transform:scale(3)">MARKER</div>`},
	})
}

func TestHTMLLooksAtAPlaceFromBothBoxes(t *testing.T) {
	// The word is in view when it counts from the inner box, and not when it counts from the outer one.
	inner := func(style, word string) string {
		return `<div style="position:relative;width:400px;height:60px;overflow:hidden"><div style="margin-top:-80px;` + style + `">` + word + `</div></div>`
	}
	word := func(place string) string { return `<div style="position:absolute;` + place + `">MARKER</div>` }
	low := word("top:80px")
	for _, style := range []string{
		"transform:scale(1)", "transform:rotate(0deg)", "transform:translateZ(0)", "transform:translate3d(0, 0, 0)", "transform:matrix(1, 0, 0, 1, 0, 0)",
		"transform:skew(0deg, 0deg)", "translate:0", "scale:1 1", "filter:blur(0)", "filter:blur(1px) grayscale(50%)", "filter:hue-rotate(20deg)",
		"contain:layout", "contain:style layout", "transform:rotate(0);-ms-transform:scale(1)", "position:relative", "position:relative;filter:blur(1)",
		"display:flex;transform:scale(1)", "position:sticky", "position:-webkit-sticky;position:sticky",
	} {
		checkBoxes(t, true, []boxCase{{style, inner(style, low)}})
	}
	for _, style := range []string{
		"color:navy", "-ms-transform:scale(1)", "-moz-transform:scale(1)", "-o-transform:scale(1)", "-ms-transform:scale(1);-moz-transform:scale(1) rotate(0deg)", "transform:translateX(1)", "transform:scale(1px)",
		"transform:scale(1,)", "transform:scale(1.)", "transform:rotate(10)", "transform:matrix(1, 0, 0, 1)", "transform:scale(1) translateY(1)", "scale:1 1 1 1",
		"filter:blur(1)", "filter:grayscale(-1)", "filter:alpha(opacity=100)", "filter:progid:DXImageTransform.Microsoft.Alpha(opacity=100)", "filter:hue-rotate(20)",
		"contain:layout layout", "contain:layout none", "contain:paint", "contain:content", "content-visibility:auto", "transform:scale(1);contain:paint",
		"display:inline-block;transform:scale(1)", "display:table-cell;transform:scale(1)", "display:table-row;transform:scale(1)",
		"position:-webkit-sticky", "position:relative;position:-webkit-sticky", "position:var(--place)",
	} {
		checkBoxes(t, false, []boxCase{{style, inner(style, low)}})
		checkBoxes(t, false, []boxCase{{style + " twice", inner(style, `<div style="`+style+`">`+low+`</div>`)}})
	}
	// What is in view from both is kept.
	for _, style := range []string{"-ms-transform:scale(1)", "filter:alpha(opacity=100)", "display:inline-block;transform:scale(1)", "position:-webkit-sticky"} {
		checkBoxes(t, true, []boxCase{
			{style, `<div style="position:relative;width:400px;height:90px;overflow:hidden"><div style="margin-top:20px;` + style + `">` + `<div style="position:absolute;top:10px;left:10px">MARKER</div></div></div>`},
			{style + ", from the right", `<div style="position:relative;width:400px;height:90px;overflow:hidden"><div style="margin-top:20px;` + style + `">` + `<div style="position:absolute;top:10px;right:10px;width:120px">MARKER</div></div></div>`},
		})
	}
	fixed := `<div style="position:fixed;top:80px">MARKER</div>`
	side := func(style, inner string) string {
		return `<div style="position:relative;width:200px;height:60px;overflow:hidden"><div style="-ms-transform:scale(1);` + style + `">` + inner + `</div></div>`
	}
	checkBoxes(t, true, []boxCase{
		{"a fixed box", inner("transform:scale(1)", fixed)},
		{"in a legend", `<div style="position:relative;width:400px;height:90px;overflow:hidden"><fieldset><legend style="position:relative">` + word("top:10px") + `</legend>one</fieldset></div>`},
	})
	for _, style := range []string{"position:relative", "transform:scale(1)"} {
		legend := `<fieldset><legend style="margin-top:-80px;` + style + `">` + low + `</legend></fieldset>`
		checkBoxes(t, false, []boxCase{{style + " on a legend", `<div style="position:relative;width:400px;height:60px;overflow:hidden">` + legend + `</div>`}})
	}
	checkBoxes(t, false, []boxCase{
		{"a fixed box below the edge", `<div style="transform:scale(1);width:400px;height:60px;overflow:hidden"><div style="margin-top:-80px;position:relative;-ms-transform:scale(1)">` + fixed + `</div></div>`},
		{"in many boxes", side("", strings.Repeat(`<div style="-ms-transform:scale(1)">`, 12)+word("top:10px")+strings.Repeat(`</div>`, 12))},
		{"above", side("margin-top:40px", word("top:-30px"))},
		{"to the left", side("margin-left:80px", word("left:-70px"))},
		{"to the right", side("margin-left:-120px", word("left:210px"))},
	})
}

func TestHTMLCountsOnAPlainMoveOnly(t *testing.T) {
	// The word stands below the edge of the box that cuts, and the move brings it into view.
	low := func(style string) string {
		return `<div style="width:200px;height:60px;overflow:hidden"><div style="margin-top:80px;` + style + `">MARKER</div></div>`
	}
	for _, style := range []string{
		"transform:translateY(-70px)", "transform:translate(0, -70px)", "transform:translate3d(0, -70px, 0)",
		"transform:translateY(-5em)", "transform:translateY(-10px) translateY(-60px)", "transform:TRANSLATEY(-70PX)",
		"-webkit-transform:translateY(-70px)", "translate:0 -70px", "translate:0 -70px 0", "translate:0 -35px;transform:translateY(-35px)",
		"transform:translateY(-70px);-moz-transform:translateY(-70px)", "-moz-transform:none;transform:translateY(-70px)", "transform:translateY(-70px);-ms-transform:translateY(-70px)", "-ms-transform:translateY(-70px);transform:translateY(-70px)",
		"transform:translateY(-70px);rotate:none",
	} {
		checkBoxes(t, true, []boxCase{{style, low(style)}})
	}
	for _, style := range []string{
		"transform:translateY(-70)", "transform:translateY(-70px foo)", "transform:translateY(-70px, 1px)", "transform:translate(0 -70px)",
		"transform:translate(0, -70px,)", "transform:translate(0, -70px, 0)", "transform:translate3d(0, -70px)", "transform:translate3d(0, -70px, 90px)",
		"transform:matrix(1 0 0 1 0 -70)", "transform:matrix3d(1,0,0,0,0,1,0,0,0,0,1,0,0,-70,0,4)", "transform:none;transform:translateY(-70)",
		"-moz-transform:translateY(-70px)", "transform:translateY(-70px);-moz-transform:none", "transform:none;-moz-transform:translateY(-70px)", "transform:none;-ms-transform:translateY(-70px)", "transform:translateY(-70);-ms-transform:translateY(-70px)",
		"-ms-transform:translateY(-70px)", "-o-transform:translateY(-70px)",
		"translate:0 -70", "translate:0 -70px 1%", "rotate:180deg;transform:translateY(-70px)", "transform:scale(2) translateY(-35px)", "transform:translateY(-10vw)",
	} {
		checkBoxes(t, false, []boxCase{{style, low(style)}})
	}
}

func TestHTMLReadsTheOldNamesOfTransformLast(t *testing.T) {
	page := func(sheet string) string {
		return `<style>` + sheet + `</style><div style="width:200px;height:60px;overflow:hidden"><div class="a b" style="margin-top:80px">MARKER</div></div>`
	}
	const up, still = "transform:translateY(-70px)", "transform:rotate(0deg)"
	checkBoxes(t, true, []boxCase{
		{"plain before", page(`.a{` + up + `}.b{-ms-` + still + `}`)},
		{"plain after", page(`.a{-ms-` + still + `}.b{` + up + `}`)},
		{"important", page(`.a{` + up + `}.b{-o-` + still + `!important}`)},
		{"beside -moz-", page(`.a{` + up + `}.b{-ms-` + still + `;-moz-` + up + `}`)},
	})
	checkBoxes(t, false, []boxCase{
		{"plain before", page(`.a{` + still + `}.b{-ms-` + up + `}`)},
		{"plain after", page(`.a{-ms-` + up + `}.b{` + still + `}`)},
		{"beside -moz-", page(`.a{` + still + `}.b{-ms-` + up + `;-moz-` + up + `}`)},
		{"ends as an old one", page(`.a{` + still + ` rotate(0deg)!important}.b{` + up + `}`)},
		{"two old names", page(`.a{-ms-` + up + `}.b{-o-` + up + `}`)},
	})
}

func TestHTMLReadsMinContent(t *testing.T) {
	const words = "one two three four MARKER"
	for _, width := range []string{"width:min-content", "max-width:min-content", "width:-webkit-min-content", "inline-size:min-content"} {
		checkBoxes(t, false, []boxCase{
			{width + " in a low box", `<div style="width:200px;height:40px;overflow:hidden"><div style="` + width + `">` + words + `</div></div>`},
			{width + " on a low box", `<div style="height:40px;overflow:hidden;` + width + `">` + words + `</div>`},
			{width + " and a word that breaks at each letter", `<div style="width:200px;height:80px;font:14px/20px Arial;overflow:hidden"><div style="` + width + `">a-b-c-d</div>MARKER</div>`},
			{width + " and a word that breaks", `<div style="height:40px;font:16px/20px Arial;overflow:hidden;` + width + `">one-two-three MARKER</div>`},
		})
		checkBoxes(t, true, []boxCase{
			{width + " and no height", `<div style="overflow:hidden;` + width + `">` + words + `</div>`},
			{width + " and room for each word", `<div style="height:60px;font:16px/20px Arial;overflow:hidden;` + width + `">one, two MARKER</div>`},
			{width + " and the first word", `<div style="height:40px;overflow:hidden;` + width + `">MARKER one two three</div>`},
			{width + " and one line", `<div style="width:300px;height:40px;overflow:hidden"><div style="white-space:nowrap;` + width + `">` + words + `</div></div>`},
			{width + " around a box with a width", `<div style="width:300px;height:40px;overflow:hidden"><div style="` + width + `"><div style="width:280px">` + words + `</div></div></div>`},
			{"after " + width, `<div style="width:200px;height:60px;overflow:hidden"><div style="` + width + `">one</div>MARKER</div>`},
		})
	}
}
