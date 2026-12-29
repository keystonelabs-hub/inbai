// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

type offsetRow struct{ name, src string }

func TestOffsetsKeepTextOnThePage(t *testing.T) {
	for _, row := range []offsetRow{
		{"a box over the full width", `<div style="position:relative;width:600px;height:100px"><p style="position:absolute;right:0;width:600px">one</p></div>`},
		{"a box over the full width with room at the end", `<div style="position:relative;width:600px;height:100px"><p style="position:absolute;right:0;width:600px;padding-right:40px;box-sizing:border-box">one</p></div>`},
		{"room at the end of a box from side to side", `<div style="position:relative;width:900px;height:100px;overflow:hidden"><p style="position:absolute;left:0;right:0;padding-right:600px">one</p></div>`},
		{"room below in a box from top to bottom", `<div style="position:relative;height:40px;overflow:hidden"><p style="position:absolute;top:0;bottom:0;padding-bottom:40px">one</p></div>`},
		{"a label in a box that stays at the top", `<div style="position:sticky;top:0"><b style="position:absolute;right:-300px">one</b></div>`},
		{"a label below a box that stays at the top", `<div style="position:sticky;top:0"><b style="position:absolute;bottom:-300px">one</b></div>`},
		{"a label below a box that stays at the side", `<div style="position:sticky;left:0;width:300px"><b style="position:absolute;bottom:-300px">one</b></div>`},
		{"a right to left box, from the left", `<div dir="rtl"><p style="position:absolute;left:700px">one</p></div>`},
		{"a right to left box, moved from the left", `<div dir="rtl"><p style="position:relative;left:150px">one</p></div>`},
		{"a right to left page, from the right", `<body dir="rtl"><p style="position:absolute;right:700px">one</p></body>`},
		{"a right to left page, moved from the right", `<body dir="rtl"><p style="position:relative;right:900px">one</p></body>`},
		{"a right to left page by the html element", `<html dir="rtl"><body><p style="position:relative;left:-300px">one</p></body></html>`},
		{"a left to right page that is a container", `<body style="container-type:inline-size"><p style="position:absolute;left:150px">one</p></body>`},
		{"a body with an unknown direction", `<body dir="none"><p style="position:absolute;left:150px">one</p></body>`},
		{"a right to left page, a little from the left", `<body dir="rtl"><p style="position:absolute;left:150px">one</p></body>`},
		{"a right to left page, right goes before left", `<body dir="rtl"><p style="position:absolute;left:700px;right:100px">one</p></body>`},
		{"a left to right body, left goes before right", `<html dir="rtl"><body dir="ltr"><p style="position:absolute;left:100px;right:900px;width:200px">one</p></body></html>`},
		{"a right to left page, moved from the right in a cutting box", `<body dir="rtl"><div style="overflow:hidden"><p style="position:relative;right:150px">one</p></div></body>`},
		{"a label just above its box", `<p>two</p><div style="position:relative;height:40px"><b style="position:absolute;bottom:44px">one</b></div>`},
		{"a label higher above its box", `<div style="height:200px">two</div><div style="position:relative;height:40px"><b style="position:absolute;bottom:100px">one</b></div>`},
		{"a label in a cutting box", `<div style="position:relative;height:200px;overflow:hidden"><b style="position:absolute;bottom:150px">one</b></div>`},
		{"a label in the room of a cutting box", `<div style="position:relative;height:20px;padding:20px;overflow:hidden"><b style="position:absolute;bottom:40px">one</b></div>`},
		{"top goes before bottom in a cutting box", `<div style="position:relative;height:40px;overflow:hidden"><p style="position:absolute;top:0;bottom:300px;height:20px">one</p></div>`},
		{"right with automatic margins", `<div style="position:relative;width:600px;height:100px"><p style="position:absolute;left:0;right:100px;width:100px;margin:auto">one</p></div>`},
		{"more right than room, with automatic margins", `<div style="position:relative;width:600px;height:100px"><p style="position:absolute;left:0;right:600px;width:100px;margin:auto">one</p></div>`},
		{"more right than room, with a margin after it", `<div style="position:relative;width:600px;height:100px"><p style="position:absolute;left:0;right:600px;width:100px;margin-right:auto">one</p></div>`},
		{"more right than room, centred", `<div style="position:relative;width:600px;height:100px"><p style="position:absolute;left:0;right:600px;width:100px;justify-self:center">one</p></div>`},
		{"more right than room, at the end", `<div style="position:relative;width:600px;height:100px"><p style="position:absolute;left:0;right:600px;width:100px;place-self:center end">one</p></div>`},
		{"more right than room, at the start", `<div style="position:relative;width:600px;height:100px"><p style="position:absolute;left:0;right:600px;width:100px;place-self:start start">one</p></div>`},
		{"the page cuts what is outside it", `<body style="overflow:hidden"><p style="position:relative;left:100%">one</p></body>`},
		{"a wide box that cuts", `<div style="width:900px"><div style="overflow:hidden"><p style="position:relative;left:700px">one</p></div></div>`},
		{"a box that cuts only below", `<div style="overflow-y:clip"><p style="position:relative;left:700px">one</p></div>`},
		{"beside a narrow column in a box that cuts", `<div style="overflow:hidden"><div style="width:100px"><p style="position:relative;left:100%">one</p></div></div>`},
		{"pulled back into a cutting box", `<div style="overflow:hidden"><p style="position:relative;left:100%;margin-left:-200px;width:200px">one</p></div>`},
		{"pulled back into a cutting box by a part", `<div style="overflow:hidden"><p style="position:relative;left:100%;margin-left:-50%">one</p></div>`},
		{"pulled back from a mail width in a cutting box", `<div style="overflow:hidden;width:600px"><p style="position:relative;left:600px;margin-left:-160px">one</p></div>`},
		{"near the end of a cutting box, pulled back a little", `<div style="overflow:hidden;width:600px"><p style="position:relative;left:550px;margin-left:-20px">one</p></div>`},
		{"a fixed box from the left", `<div style="position:fixed;left:300px;top:500px">one</div>`},
		{"a fixed box in the middle", `<div style="position:fixed;left:50%;top:50%">one</div>`},
		{"a factor in math", `<p style="position:relative;left:calc(2 * 3 * 2px);right:900px">one</p>`},
		{"math that is no length", `<p style="position:relative;left:calc(5000px * 1px)">one</p>`},
		{"down in text from top to bottom", `<p style="position:absolute;writing-mode:vertical-rl;top:300px">one</p>`},
		{"far down in text from top to bottom", `<p style="position:absolute;writing-mode:vertical-rl;top:900px">one</p>`},
		{"all sides after the start in text from top to bottom", `<p style="position:relative;writing-mode:vertical-rl;inset-block-start:900px;inset:0;margin:0">one</p>`},
		{"a little from the start in text from top to bottom", `<p style="position:relative;writing-mode:vertical-lr;inset-block-start:30px">one</p>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); removed || len(text) < 3 || text[len(text)-3:] != "one" {
				t.Errorf("HTML = %q, %v; want the text in full", text, removed)
			}
		})
	}
}

func TestOffsetsLeaveOutTextOffThePage(t *testing.T) {
	for _, row := range []offsetRow{
		{"right wins with a margin before it", `<div style="position:relative;width:600px;height:100px"><p style="position:absolute;left:0;right:700px;width:100px;margin-left:auto">one</p></div>`},
		{"a right to left page, from the left", `<body dir="rtl"><p style="position:absolute;left:2000px">one</p></body>`},
		{"a right to left page, a mail width from the left", `<body dir="rtl"><p style="position:absolute;left:700px">one</p></body>`},
		{"a right to left page, moved from the left", `<body dir="rtl"><p style="position:relative;left:150px">one</p></body>`},
		{"a right to left page by the html element", `<html dir="rtl"><body><p style="position:relative;left:700px">one</p></body></html>`},
		{"moved to the left in a body that is a container", `<body dir="rtl" style="container-type:inline-size"><p style="position:relative;left:-700px">one</p></body>`},
		{"moved to the left in a body with containment", `<body dir="rtl" style="contain:layout"><p style="position:absolute;left:-700px">one</p></body>`},
		{"moved from the right in a body a browser may skip", `<body dir="rtl" style="content-visibility:auto"><p style="position:relative;right:700px">one</p></body>`},
		{"moved to the left in a body without a box", `<body dir="rtl" style="display:contents"><p style="position:relative;left:-700px">one</p></body>`},
		{"moved to the left, with containment on the html element", `<html style="contain:style"><body dir="rtl"><p style="position:relative;left:-700px">one</p></body></html>`},
		{"moved to the left in a body with an unknown direction", `<html dir="rtl"><body dir="none"><p style="position:relative;left:-700px">one</p></body></html>`},
		{"a right to left page by a style", `<style>body{direction:rtl}</style><p style="position:relative;left:700px">one</p>`},
		{"right goes with math that is no length", `<p style="position:relative;left:calc(1px * 1px);right:900px">one</p>`},
		{"above a cutting box", `<div style="position:relative;height:40px;overflow:hidden"><p style="position:absolute;bottom:60px">one</p></div>`},
		{"above a cutting box by a margin", `<div style="position:relative;height:40px;overflow:hidden"><p style="position:absolute;bottom:0;margin-bottom:60px">one</p></div>`},
		{"above a cutting box by the room below it", `<div style="position:relative;height:40px;overflow:hidden"><p style="position:absolute;bottom:0;padding-bottom:60px">one</p></div>`},
		{"above a cutting box with a margin above", `<div style="position:relative;height:40px;overflow:hidden"><p style="position:absolute;top:0;bottom:300px;height:20px;margin-top:auto">one</p></div>`},
		{"above a cutting box in percent", `<div style="position:relative;height:40px;overflow:hidden"><p style="position:absolute;bottom:calc(90% + 20px)">one</p></div>`},
		{"far above its box", `<div style="position:relative;height:40px"><p style="position:absolute;bottom:300px">one</p></div>`},
		{"far above its box with a margin above", `<div style="position:relative;height:40px"><p style="position:absolute;top:0;bottom:300px;height:20px;margin-top:auto">one</p></div>`},
		{"a full width into a cutting box", `<div style="overflow:hidden"><p style="position:relative;left:100%">one</p></div>`},
		{"a full width into a cutting box, pulled back a little", `<div style="overflow:hidden"><p style="position:relative;left:100%;margin-left:-20px">one</p></div>`},
		{"twice the width into a cutting box, pulled back", `<div style="overflow:hidden"><p style="position:relative;left:200%;margin-left:-120px">one</p></div>`},
		{"a full width into a cutting box, pulled back with room before it", `<div style="overflow:hidden"><p style="position:relative;left:100%;margin-left:-200px;padding-left:200px">one</p></div>`},
		{"a full width into a cutting box, pulled back, with a wide border", `<div style="overflow:hidden"><div style="position:relative;left:100%;margin-left:-200px;border-left:300px solid">one</div></div>`},
		{"a full width into a cutting box, pulled back, with the text mirrored", `<div style="overflow:hidden"><div style="position:relative;left:100%;margin-left:-200px;scale:-1 1">one</div></div>`},
		{"a full width into a cutting box, pulled back, with the text turned", `<div style="overflow:hidden"><div style="position:relative;left:100%;margin-left:-200px;rotate:180deg">one</div></div>`},
		{"a full width into a cutting box, pulled back, with the text at the end of a row", `<div style="overflow:hidden"><div style="position:relative;left:100%;margin-left:-200px;display:flex;justify-content:end">one</div></div>`},
		{"a full width into a cutting box, pulled back, with a row from the other side", `<div style="overflow:hidden"><div style="position:relative;left:100%;margin-left:-200px;display:flex;flex-direction:row-reverse">one</div></div>`},
		{"a full width into a cutting box, pulled back, with the text at the end of a grid", `<div style="overflow:hidden"><div style="position:relative;left:100%;margin-left:-200px;display:grid;justify-items:right">one</div></div>`},
		{"a full width into a cutting box, wider at the other side", `<div style="overflow:hidden"><p style="position:relative;left:100%;margin-left:-200px;text-align:right">one</p></div>`},
		{"a full width into a cutting box, at the end of a row", `<div style="overflow:hidden;display:flex;justify-content:flex-end"><p style="position:relative;left:100%;margin-left:-200px;width:300px">one</p></div>`},
		{"from the right in a cutting box in a right to left page", `<body dir="rtl"><div style="overflow:hidden"><p style="direction:ltr;position:relative;right:110px">one</p></div></body>`},
		{"a full window into a cutting box", `<div style="overflow:hidden"><p style="position:relative;left:100vw">one</p></div>`},
		{"a mail width into a cutting box", `<div style="overflow:hidden"><p style="position:relative;left:600px">one</p></div>`},
		{"a mail width along a line in a cutting box", `<div style="width:300px;overflow:hidden"><b style="position:relative;left:700px">one</b></div>`},
		{"a fixed box far from the left", `<div style="position:fixed;left:700px">one</div>`},
		{"a fixed box far down", `<div style="position:fixed;top:1300px">one</div>`},
		{"a wide margin at the end", `<div style="position:relative;height:100px"><p style="position:absolute;right:0;margin-right:900px">one</p></div>`},
		{"wide room at the end", `<div style="position:relative;height:100px"><p style="position:absolute;right:0;padding-right:900px">one</p></div>`},
		{"right and a margin", `<div style="position:relative;height:100px"><p style="position:absolute;right:300px;margin-right:300px">one</p></div>`},
		{"beside a box that stays at the side", `<div style="position:sticky;left:0;width:300px"><b style="position:absolute;right:-300px">one</b></div>`},
		{"far from the start in text from top to bottom", `<p style="position:relative;writing-mode:vertical-rl;inset-block-start:900px">one</p>`},
		{"far from the end in text from top to bottom", `<p style="position:absolute;writing-mode:vertical-lr;inset-block-end:900px">one</p>`},
		{"far from the start at the top, in text from top to bottom", `<p style="position:relative;writing-mode:vertical-rl;inset-block-start:900px;top:0">one</p>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML("<p>two</p>" + row.src); text != "two" || !removed {
				t.Errorf("HTML = %q, %v; want \"two\", true", text, removed)
			}
		})
	}
}

// How far an offset can move a box and leave its text on the page depends on where the box stands,
// and on how wide the window is.
func TestOffsetsCountFromWhereTheBoxStands(t *testing.T) {
	const box, placed = `<div style="position:relative;width:200px;height:50px">`, `<div style="position:absolute;`
	const right, narrow = `<div style="margin-left:400px;width:200px">`, `<div style="margin-left:200px">`
	for _, row := range []offsetRow{
		{"right of a box in the right column", right + box + placed + `right:300px">one</div></div></div>`},
		{"more right of a box in the right column", right + box + placed + `right:500px">one</div></div></div>`},
		{"right in percent in the right column", right + `<div style="position:relative;right:60%">one</div></div>`},
		{"a full width back in the right column", right + `<div style="position:relative;right:99%">one</div></div>`},
		{"left in percent in the right column", right + `<div style="position:relative;left:-80%">one</div></div>`},
		{"right after a margin", narrow + `<div style="position:relative;right:99px">one</div></div>`},
		{"left after a margin", narrow + `<div style="position:relative;left:-99px">one</div></div>`},
		{"a word after a margin", narrow + `<b style="position:relative;left:-99px">one</b></div>`},
		{"a word at the end of a line", `<div>two and three and four <b style="position:relative;left:-80px">one</b></div>`},
		{"a word in the second of two columns", `<div style="width:640px;font-size:0"><div style="display:inline-block;width:440px;font-size:16px">two</div>` +
			`<div style="display:inline-block;width:200px;font-size:16px"><b style="position:relative;left:-60px">one</b></div></div>`},
		{"a word on a centred line", `<div style="text-align:center"><b style="position:relative;left:-80px">one</b></div>`},
		{"a badge past the corner of a card", `<div style="max-width:600px;margin:0 auto;position:relative"><p>two</p><b style="position:absolute;top:-8px;right:-12px">one</b></div>`},
		{"a label a little to the left", `<div style="position:relative;left:-12px">one</div>`},
		{"a label over the full width", `<div style="max-width:600px;margin:0 auto;position:relative;height:50px">` + placed + `right:0;width:100%">one</div></div>`},
		{"a label over a picture that cuts", `<div style="position:relative;height:200px;overflow:hidden">` + placed + `left:20px;right:20px;bottom:20px">one</div></div>`},
		{"a column in the middle of a box that cuts", `<div style="position:relative;height:200px;overflow:hidden">` + placed + `left:50%;width:200px;margin-left:-100px;text-align:center">one</div></div>`},
		{"past the edge of a page that can be scrolled", `<div style="position:relative;height:50px">` + placed + `left:500px">one</div></div>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); removed || len(text) < 3 || text[len(text)-3:] != "one" {
				t.Errorf("HTML = %q, %v; want the text in full", text, removed)
			}
		})
	}
	for _, row := range []offsetRow{
		{"right of a box in the left column", box + placed + `right:300px">one</div></div>`},
		{"more right of a box in the left column", box + placed + `right:500px">one</div></div>`},
		{"right in percent", `<div style="position:relative;right:60%">one</div>`},
		{"a full width back", `<div style="position:relative;right:99%">one</div>`},
		{"left in percent", `<div style="position:relative;left:-80%">one</div>`},
		{"right", `<div style="position:relative;right:99px">one</div>`},
		{"left", `<div style="position:relative;left:-99px">one</div>`},
		{"a word at the start of a line", `<div><b style="position:relative;left:-80px">one</b></div>`},
		{"a word after a line break", `<div><br> <!-- a note --><b style="position:relative;left:-80px">one</b></div>`},
		{"three boxes, each a little to the left", `<div style="position:relative;right:90px"><div style="position:relative;right:90px"><div style="position:relative;right:90px">one</div></div></div>`},
		{"past the edge of a box that cuts in a narrow window", `<div style="position:relative;height:50px;overflow:hidden">` + placed + `left:500px">one</div></div>`},
		{"before the start of a box that cuts", right + `<div style="height:50px;overflow:hidden"><div style="position:relative;right:80px">one</div></div></div>`},
		{"between two sides with no room left", box + placed + `left:-90px;right:260px">one</div></div>`},
		{"an offset for a class", `<style>.a{position:relative}</style><div class="a" style="left : -80px">one</div>`},
		{"all four offsets for a class", `<style>.a{position:relative}</style><div class="a" style="inset:0 auto 0 -80px">one</div>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML("<p>two</p>" + row.src); text != "two" || !removed {
				t.Errorf("HTML = %q, %v; want \"two\", true", text, removed)
			}
		})
	}
}

// A box that an offset moves past an edge can still hold text that is on the page.
func TestOffsetsJudgeTheLinesInAMovedBox(t *testing.T) {
	const back, cut, on = `<div style="position:relative;left:-60px">`, `<div style="overflow:hidden;height:60px">`, `<div style="position:relative;left:50%">`
	const card, aside = `<div style="max-width:600px;margin:0 auto;overflow:hidden">`, `<div style="position:relative;left:15%">`
	const long = "one two three four five six seven eight nine ten "
	for _, row := range []offsetRow{
		{"beside a picture on the left", `<img align="left" width="200" height="100"><p style="position:relative;left:-80px">one</p>`},
		{"beside a column on the left", `<div style="float:left;width:200px;height:100px">two</div><p style="position:relative;left:-80px">one</p>`},
		{"beside a column with a class", `<style>.f{float:left;width:200px;height:90px}</style><div class="f">two</div><p style="position:relative;left:-60px">one</p>`},
		{"beside a table on the left", `<table align="left" width="200"><tr><td>two<br>two<br>two</td></tr></table><p style="position:relative;left:-80px">one</p>`},
		{"after a margin", back + `<p style="margin-left:80px">one</p></div>`},
		{"after padding", back + `<p style="padding-left:80px">one</p></div>`},
		{"after a picture on the line", back + `<img src="x" width="100" height="20" alt=""> one</div>`},
		{"beside a drawing on the left", `<svg style="float:left" width="200" height="100"></svg><p style="position:relative;left:-80px">one</p>`},
		{"after a column that floats", back + `<div style="float:left;width:100px;height:20px"></div><span style="display:table-cell">one</span></div>`},
		{"in the second cell", back + `<table><tr><td width="100"></td><td>one</td></tr></table></div>`},
		{"in a table in the middle", back + `<table align="center"><tr><td>one</td></tr></table></div>`},
		{"in the middle", back + `<p align="center">one</p></div>`},
		{"on the right", back + `<p style="text-align:right">one</p></div>`},
		{"floating to the right", back + `<p style="float:right">one</p></div>`},
		{"in a box in the middle", back + `<p style="width:100px;margin:0 auto">one</p></div>`},
		{"moved the other way", back + `<p style="position:relative;left:60px">one</p></div>`},
		{"placed in it", back + `<p style="position:absolute;left:100px">one</p></div>`},
		{"in a box that scrolls", `<div style="position:relative;width:200px;height:60px;overflow:auto"><div style="position:absolute;left:400px">one</div></div>`},
		{"in a box that scrolls sideways", `<div style="position:relative;width:200px;height:60px;overflow-x:scroll"><div style="position:absolute;left:400px">one</div></div>`},
		{"at the start, past the end of a box that cuts", cut + on + `<p>one</p></div></div>`},
		{"in a table, a little past the end", card + aside + `<table><tr><td><img src="x" width="20" height="20" alt=""> two</td><td>one</td></tr></table></div></div>`},
		{"in the middle, a little past the end", card + aside + `<center>one</center></div></div>`},
		{"in a paragraph in the middle, a little past the end", card + aside + `<p style="text-align:center">one</p></div></div>`},
		{"after a small picture, a little past the end", card + aside + `<p><img src="x" width="20" height="20" alt=""> one</p></div></div>`},
		{"in the second column, a little past the end", card + aside + `<div style="float:left;width:80px">two</div><div style="float:left;width:80px">one</div></div></div>`},
		{"in the second box on a line, a little past the end", card + aside + `<div style="display:flex"><p>two</p><p>one</p></div></div></div>`},
		{"first in a row, past the end of a box that cuts", cut + on + `<div style="display:flex"><p>one</p></div></div></div>`},
		{"after a small margin, in a box that cuts", cut + on + `<p style="margin-left:20px;width:90px">one</p></div></div>`},
		{"a paragraph in a low box that stays in place", `<div style="position:relative;left:0;max-width:600px;height:44px;overflow:hidden">` + strings.Repeat(long, 2) + `one</div>`},
		{"a paragraph after one that stays in place", `<p style="position:relative;left:0">` + strings.Repeat(long, 4) + `</p><div style="max-width:600px;height:40px;overflow:hidden">one</div>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); removed || len(text) < 3 || text[len(text)-3:] != "one" {
				t.Errorf("HTML = %q, %v; want the text in full", text, removed)
			}
		})
	}
	for _, row := range []offsetRow{
		{"in a paragraph", back + `<p>one</p></div>`},
		{"in a word in bold", back + `<b>one</b></div>`},
		{"in a word on a line, before the start of a box that cuts", `<div style="overflow:hidden;width:200px"><b style="position:relative;left:-60px">one</b></div>`},
		{"in a box that scrolls, before its start", `<div style="overflow:auto;width:200px">` + back + `one</div></div>`},
		{"in an element with a name of its own", `<div style="position:relative;left:-80px"><my-word>one</my-word></div>`},
		{"after a line break", back + `<br>one</div>`},
		{"in a link", back + `<a href="#">one</a></div>`},
		{"after a little padding", back + `<p style="padding-left:2px">one</p></div>`},
		{"in the first cell", `<div style="position:relative;left:-99px"><table><tr><td>one</td></tr></table></div>`},
		{"first in a row", `<div style="position:relative;left:-99px"><div style="display:flex"><p>one</p></div></div>`},
		{"floating to the left in it", `<div style="position:relative;left:-99px"><div style="float:left">one</div></div>`},
		{"beside a picture that the box does not go by", `<div style="position:relative"><img align="left" width="200" height="100" alt=""><p style="position:absolute;left:-99px">one</p></div>`},
		{"on the right, past the end", cut + on + `<p style="text-align:right">one</p></div></div>`},
		{"in the right cell, past the end", cut + on + `<table width="100%"><tr><td align="right">one</td></tr></table></div></div>`},
		{"after a margin, past the end", cut + on + `<p style="margin-left:60%">one</p></div></div>`},
		{"at the end of a row, past the end", cut + on + `<div style="display:flex;justify-content:flex-end">one</div></div></div>`},
		{"at the end of a grid, past the end", cut + on + `<div style="display:grid;justify-items:end">one</div></div></div>`},
		{"after a wide picture, past the end", cut + on + `<img src="x" width="900" height="20" alt=""> one</div></div>`},
		{"in the second column, past the end", cut + `<div style="position:relative;left:50%;columns:2;height:50px"><p style="margin:0;height:50px"></p><p style="margin:0">one</p></div></div>`},
		{"a line in the second column, past the end", cut + `<div style="position:relative;left:50%;columns:2;height:50px"><img src="x" width="1" height="50" alt="" style="display:block">one</div></div>`},
		{"a line after a paragraph in columns, past the end", `<div style="overflow:hidden"><div style="position:relative;left:50%;columns:2;height:50px"><p style="margin:0;height:50px"></p>one</div></div>`},
		{"beside a wide column, past the end", cut + on + `<p style="float:left;width:90%;height:20px"></p>one</div></div>`},
		{"floating to the right, past the end", cut + on + `<p style="float:right">one</p></div></div>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML("<p>two</p>" + row.src); text != "two" || !removed {
				t.Errorf("HTML = %q, %v; want \"two\", true", text, removed)
			}
		})
	}
}

// In a box that cuts, a block that starts a little before it loses only the words that are cut off.
func TestOffsetsKeepTheWordsThatAreNotCutOff(t *testing.T) {
	const cut = `<div style="overflow:hidden;width:200px">`
	for _, row := range []offsetRow{
		{"moved to the left", cut + `<div style="position:relative;left:-60px">Order confirmed today</div></div>`},
		{"moved from the right", cut + `<div style="position:relative;right:60px">Order confirmed today</div></div>`},
		{"in the middle of the page", `<div style="margin:0 auto;overflow:hidden;width:400px"><p style="position:relative;left:-60px">Order confirmed today</p></div>`},
		{"in a box that scrolls in it", cut + `<div style="overflow:auto"><div style="position:relative;left:-60px">Order confirmed today</div></div></div>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); text != "confirmed today" || !removed {
				t.Errorf("HTML = %q, %v; want %q, true", text, removed, "confirmed today")
			}
		})
	}
}

func TestTabSizeAndPreSpaces(t *testing.T) {
	// Default tab-size is 8 spaces; in a 60px box at 16px monospace (~9.76px/char),
	// one tab advances past the right edge and drops text.
	for _, row := range []offsetRow{
		{"default tab pushes past cut box", `<pre style="overflow:hidden;width:60px;font-family:monospace;font-size:16px">` + "\t" + `MARKER</pre>`},
		{"pre-wrap tab pushes past cut box", `<div style="overflow:hidden;width:60px;height:20px;white-space:pre-wrap;font-family:monospace;font-size:16px">` + "\t" + `MARKER</div>`},
		{"break-spaces tab pushes past cut box", `<div style="overflow:hidden;width:60px;height:20px;white-space:break-spaces;font-family:monospace;font-size:16px">` + "\t" + `MARKER</div>`},
		{"tab-size px pushes past cut box", `<pre style="overflow:hidden;width:100px;tab-size:120px;font-size:16px">` + "\t" + `MARKER</pre>`},
		{"tab-size em pushes past cut box", `<pre style="overflow:hidden;width:100px;tab-size:8em;font-size:16px">` + "\t" + `MARKER</pre>`},
		{"tab-size var is uncertain in cut box", `<style>:root{--t:2}</style><pre style="overflow:hidden;width:200px;tab-size:var(--t);font-size:16px">` + "\t" + `MARKER</pre>`},
		{"tab-size percent is invalid/uncertain", `<pre style="overflow:hidden;width:200px;tab-size:50%;font-size:16px">` + "\t" + `MARKER</pre>`},
		{"monospace spaces count full width", `<pre style="overflow:hidden;width:100px;font-family:monospace;font-size:16px">            MARKER</pre>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			text, removed := HTML("<p>keep</p>" + row.src)
			if strings.Contains(text, "MARKER") || !removed {
				t.Errorf("HTML = %q, %v; want MARKER dropped with removed=true", text, removed)
			}
		})
	}
	for _, row := range []offsetRow{
		{"tab-size 2 fits in cut box", `<pre style="overflow:hidden;width:200px;tab-size:2;font-family:monospace;font-size:16px">` + "\t" + `one</pre>`},
		{"tab-size 16px fits in cut box", `<pre style="overflow:hidden;width:200px;tab-size:16px;font-size:16px">` + "\t" + `one</pre>`},
		{"tab-size 2em fits in cut box", `<pre style="overflow:hidden;width:200px;tab-size:2em;font-size:16px">` + "\t" + `one</pre>`},
		{"few monospace spaces fit in cut box", `<pre style="overflow:hidden;width:200px;font-family:monospace;font-size:16px">  one</pre>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); removed || !strings.Contains(text, "one") {
				t.Errorf("HTML = %q, %v; want \"one\" kept, removed=false", text, removed)
			}
		})
	}
}

func TestRotateAndScaleTransforms(t *testing.T) {
	// Edge-on rotate property and combined rotateY hide text in any box.
	for _, row := range []offsetRow{
		{"rotate x 90deg", `<div style="rotate:x 90deg">MARKER</div>`},
		{"rotate y 90deg", `<div style="rotate:y 90deg">MARKER</div>`},
		{"rotate 1 0 0 90deg", `<div style="rotate:1 0 0 90deg">MARKER</div>`},
		{"rotate 90deg y", `<div style="rotate:90deg y">MARKER</div>`},
		{"invalid rotate after hiding rotate", `<div style="rotate:x 90deg;rotate:invalid">MARKER</div>`},
		{"combined rotateY 45deg", `<div style="transform:rotateY(45deg) rotateY(45deg)">MARKER</div>`},
		{"extreme scale 5", `<div style="scale:5">MARKER</div>`},
		{"extreme scale 20", `<div style="scale:20">MARKER</div>`},
		{"extreme scale 50", `<div style="scale:50">MARKER</div>`},
		{"extreme scale 100 1", `<div style="scale:100 1">MARKER</div>`},
		{"extreme scale after scale 1 0", `<div style="scale:1 0;scale:100 1">MARKER</div>`},
		// Non-full turns and mirrors in a cutting box.
		{"rotate 90deg in cut box", `<div style="overflow:hidden;width:200px;height:100px"><div style="transform:rotate(90deg)">MARKER</div></div>`},
		{"rotate 180deg in cut box", `<div style="overflow:hidden;width:200px;height:100px"><div style="transform:rotate(180deg)">MARKER</div></div>`},
		{"scaleX -1 in cut box", `<div style="overflow:hidden;width:200px;height:100px"><div style="transform:scaleX(-1)">MARKER</div></div>`},
		{"scaleY -1 in cut box", `<div style="overflow:hidden;width:200px;height:100px"><div style="transform:scaleY(-1)">MARKER</div></div>`},
		{"rotate and translate in cut box", `<div style="overflow:hidden;width:200px;height:100px"><div style="transform:rotate(10deg) translateX(300px)">MARKER</div></div>`},
		// Percent translate in cutting box.
		{"percent translateX on known width", `<div style="overflow:hidden;width:200px;height:60px"><div style="width:200px;transform:translateX(150%)">MARKER</div></div>`},
		{"percent translateX on unknown width", `<div style="overflow:hidden;width:200px;height:60px"><div style="transform:translateX(80%)">MARKER</div></div>`},
		// scale(s) with 1 < s <= 2 and non-center transform-origin in a cutting box.
		{"scale 1.5 non-center origin in cut box", `<div style="overflow:hidden;width:200px;height:60px"><div style="transform:scale(1.5);transform-origin:100% 0">MARKER</div></div>`},
		{"scale 2 top left origin in cut box", `<div style="overflow:hidden;width:200px;height:60px"><div style="transform:scale(2);transform-origin:0 0">MARKER</div></div>`},
		// Placed box past bottom of a scaled-down cutting card.
		{"scaled down card uniform", `<div style="overflow:hidden;position:relative;height:60px;transform:scale(0.5)">New<div style="position:absolute;top:90px">MARKER</div></div>`},
		{"scaled down card non-uniform", `<div style="overflow:hidden;position:relative;height:60px;transform:scale(0.8,0.5)">New<div style="position:absolute;top:90px">MARKER</div></div>`},
		{"scale on intermediate descendant", `<div style="overflow:hidden;position:relative;height:60px"><div style="transform:scale(0.5)"><div style="position:absolute;top:90px">MARKER</div></div></div>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			text, removed := HTML("<p>keep</p>" + row.src)
			if strings.Contains(text, "MARKER") || !removed {
				t.Errorf("HTML = %q, %v; want MARKER dropped with removed=true", text, removed)
			}
		})
	}
	for _, row := range []offsetRow{
		{"full rotate 360deg in cut box", `<div style="overflow:hidden;width:200px;height:100px"><div style="transform:rotate(360deg)">one</div></div>`},
		{"short word fits scale > 2 from origin", `<div style="overflow:hidden;width:300px;height:200px"><div style="width:100px;height:60px;transform:scale(3);transform-origin:0 0">Hi</div></div>`},
		{"small percent translateX fits", `<div style="overflow:hidden;width:200px;height:60px"><div style="width:100px;transform:translateX(10%)">one</div></div>`},
		{"placed box inside scaled down card", `<div style="overflow:hidden;position:relative;height:100px;transform:scale(0.5)">New<div style="position:absolute;top:20px">one</div></div>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); removed || !strings.Contains(text, "one") && !strings.Contains(text, "Hi") {
				t.Errorf("HTML = %q, %v; want text kept, removed=false", text, removed)
			}
		})
	}
}

func TestCuttingBoxesWithoutHeightAndEdges(t *testing.T) {
	for _, row := range []offsetRow{
		// Downward moves in a cutting box without explicit height.
		{"translateY down without height", `<div style="overflow:hidden"><div style="transform:translateY(40px)">MARKER</div></div>`},
		{"translate down without height", `<div style="overflow:hidden"><div style="translate:0 40px">MARKER</div></div>`},
		{"relative top down without height", `<div style="overflow:hidden"><p style="position:relative;top:40px">MARKER</p></div>`},
		{"relative bottom negative without height", `<div style="overflow:hidden"><p style="position:relative;bottom:-40px">MARKER</p></div>`},
		{"inline-block moved down without height", `<div style="overflow:hidden"><div style="display:inline-block;position:relative;top:40px">MARKER</div></div>`},
		{"float moved down without height", `<div style="overflow:hidden"><div style="float:left;position:relative;top:40px">MARKER</div></div>`},
		{"table-cell moved down without height", `<div style="overflow:hidden"><div style="display:table-cell;position:relative;top:40px">MARKER</div></div>`},
		{"inline-flex moved down without height", `<div style="overflow:hidden"><div style="display:inline-flex;position:relative;top:40px">MARKER</div></div>`},
		// Negative bottom on absolute/fixed boxes.
		{"absolute negative bottom in 40px cut box", `<div style="position:relative;height:40px;overflow:hidden"><div style="position:absolute;bottom:-40px">MARKER</div></div>`},
		{"fixed negative bottom in 40px contained cut box", `<div style="contain:paint;height:40px;overflow:hidden"><div style="position:fixed;bottom:-40px">MARKER</div></div>`},
		// Negative right on placed box.
		{"absolute negative right in 200px cut box", `<div style="position:relative;width:200px;height:60px;overflow:hidden"><div style="position:absolute;right:-80px">MARKER</div></div>`},
		// Relative top on inline text.
		{"inline relative top past bottom", `<div style="height:40px;overflow:hidden"><span style="position:relative;top:50px">MARKER</span></div>`},
		{"inline relative top without height", `<div style="overflow:hidden"><span style="position:relative;top:40px">MARKER</span></div>`},
		// Percent top in trimmed/unknown-height box.
		{"percent top past known height", `<div style="height:60px;overflow:hidden"><div style="position:relative;top:150%">MARKER</div></div>`},
		{"percent top in unknown height cut box", `<div style="overflow:hidden"><div style="position:relative;top:50%">MARKER</div></div>`},
		// Padded position:relative grid with out-of-flow child cut off at padding edge.
		{"padded relative grid absolute cut at top", `<div style="overflow:hidden;position:relative;display:grid;padding-top:40px;height:50px"><div style="position:absolute;margin-top:-30px">MARKER</div></div>`},
		{"padded relative inline-grid absolute cut at bottom", `<div style="overflow:hidden;position:relative;display:inline-grid;padding-top:40px;height:5px"><div style="position:absolute">MARKER</div></div>`},
		// Top/left edge clipping of boxes without height & scrolling boxes.
		{"overflow auto moved above top", `<div style="overflow:auto"><div style="position:relative;top:-50px">MARKER</div></div>`},
		{"overflow auto moved left", `<div style="overflow:auto"><div style="position:relative;left:-80px">MARKER</div></div>`},
		{"overflow-y auto moved above top", `<div style="overflow-y:auto"><div style="position:relative;top:-50px">MARKER</div></div>`},
		{"overflow-x hidden moved above top", `<div style="overflow-x:hidden"><div style="position:relative;top:-50px">MARKER</div></div>`},
		{"overflow-y clip moved above top", `<div style="overflow-y:clip"><div style="position:relative;top:-50px">MARKER</div></div>`},
		{"overflow-x clip moved left", `<div style="overflow-x:clip"><div style="position:relative;left:-80px">MARKER</div></div>`},
		{"overflow auto negative margin-top", `<div style="overflow:auto;height:100px"><div style="margin-top:-50px">MARKER</div></div>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			text, removed := HTML("<p>keep</p>" + row.src)
			if strings.Contains(text, "MARKER") || !removed {
				t.Errorf("HTML = %q, %v; want MARKER dropped with removed=true", text, removed)
			}
		})
	}
	for _, row := range []offsetRow{
		{"small relative top nudge kept", `<div style="overflow:hidden"><p style="position:relative;top:2px">one</p></div>`},
		{"small translateY nudge kept", `<div style="overflow:hidden"><p style="transform:translateY(2px)">one</p></div>`},
		{"absolute bottom 1px kept", `<div style="position:relative;height:40px;overflow:hidden"><div style="position:absolute;bottom:1px">one</div></div>`},
		{"inline relative small nudge kept", `<div style="height:40px;overflow:hidden"><span style="position:relative;top:2px">one</span></div>`},
		{"percent top inside known height kept", `<div style="height:100px;overflow:hidden"><div style="position:relative;top:10%">one</div></div>`},
		{"padded relative grid absolute fits", `<div style="overflow:hidden;position:relative;display:grid;padding-top:40px;height:60px"><div style="position:absolute">one</div></div>`},
		{"flex column unchanged", `<div style="overflow:hidden;position:relative;display:flex;flex-direction:column;padding-top:40px;height:50px"><div style="position:absolute;margin-top:-30px">one</div></div>`},
		{"unpositioned grid unchanged", `<div style="position:relative;height:100px;overflow:hidden"><div style="display:grid;padding-top:40px;height:50px"><div style="position:absolute;margin-top:-30px">one</div></div></div>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); removed || !strings.Contains(text, "one") {
				t.Errorf("HTML = %q, %v; want \"one\" kept, removed=false", text, removed)
			}
		})
	}
	t.Run("inline relative top does not shift sibling text", func(t *testing.T) {
		text, removed := HTML(`<div style="height:40px;overflow:hidden">Hi <span style="position:relative;top:50px">MARKER</span> there</div>`)
		if !removed || !strings.Contains(text, "Hi") || !strings.Contains(text, "there") || strings.Contains(text, "MARKER") {
			t.Errorf("HTML = %q, %v; want Hi and there kept and MARKER removed", text, removed)
		}
	})
}

func TestTightThresholdAndMovedBoxEdgeCases(t *testing.T) {
	for _, row := range []offsetRow{
		{"known-width negative margin-left past -100px", `<div style="width:200px;margin-left:-150px">MARKER</div>`},
		{"known-width negative margin-left past width", `<div style="width:80px;margin-left:-90px">MARKER</div>`},
		{"negative translateX past -100px", `<div style="transform:translateX(-150px)">MARKER</div>`},
		{"negative translate property past -100px", `<div style="translate:-150px">MARKER</div>`},
		{"known-width negative translateX past width", `<div style="width:80px;transform:translateX(-90px)">MARKER</div>`},
		{"left -60% hides text", `<div style="position:relative;left:-60%">MARKER</div>`},
		{"empty zero-width float does not rescue shifted text", `<div style="float:left;width:0;height:0"></div><p style="position:relative;left:-80px">MARKER</p>`},
		{"zero-width img does not rescue shifted text", `<img src="x" width="0" height="0" alt=""><b style="position:relative;left:-80px">MARKER</b>`},
		{"zero-styled img does not rescue shifted text", `<img src="x" style="width:0;height:0" alt=""><b style="position:relative;left:-80px">MARKER</b>`},
		{"zero-size svg does not rescue shifted text", `<svg width="0" height="0"></svg><p style="position:relative;left:-80px">MARKER</p>`},
		{"empty span with width 0 does not rescue shifted text", `<span style="width:0"></span><b style="position:relative;left:-80px">MARKER</b>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			text, removed := HTML("<p>keep</p>" + row.src)
			if strings.Contains(text, "MARKER") || !removed {
				t.Errorf("HTML = %q, %v; want MARKER dropped with removed=true", text, removed)
			}
		})
	}
	t.Run("absolute left -60px in cut box keeps visible tail", func(t *testing.T) {
		text, removed := HTML(`<div style="position:relative;overflow:hidden;width:200px;height:60px"><div style="position:absolute;left:-60px">Order confirmed today</div></div>`)
		if !removed || !strings.Contains(text, "confirmed today") || strings.Contains(text, "Order") {
			t.Errorf("HTML = %q, %v; want \"confirmed today\", true", text, removed)
		}
	})
	t.Run("relative left -60px in scrolling box keeps visible tail", func(t *testing.T) {
		text, removed := HTML(`<div style="overflow:auto;width:200px"><div style="position:relative;left:-60px">Order confirmed today</div></div>`)
		if !removed || !strings.Contains(text, "confirmed today") || strings.Contains(text, "Order") {
			t.Errorf("HTML = %q, %v; want \"confirmed today\", true", text, removed)
		}
	})
	t.Run("percent left -15% in centered max-width card keeps visible tail", func(t *testing.T) {
		src := `<div style="max-width:600px;margin:0 auto;overflow:hidden"><p style="position:relative;left:-15%">Order confirmed today</p></div>`
		text, removed := HTML(src)
		if !removed || !strings.Contains(text, "today") || strings.Contains(text, "Order") {
			t.Errorf("HTML = %q, %v; want visible tail \"today\" kept with removed=true", text, removed)
		}
	})
	t.Run("inline-block beside cut-off inline-block stays visible", func(t *testing.T) {
		text, removed := HTML(`<div style="overflow:hidden;width:200px"><div style="display:inline-block;position:relative;left:-150px">MARKER</div><div style="display:inline-block">visible</div></div>`)
		if !removed || strings.Contains(text, "MARKER") || !strings.Contains(text, "visible") {
			t.Errorf("HTML = %q, %v; want visible kept and MARKER dropped", text, removed)
		}
	})
}

func TestPulledBackAndNestedPxOffsets(t *testing.T) {
	// No-op transforms allow pullsBack recognition.
	for _, row := range []offsetRow{
		{"pullsBack with scale 1", `<div style="overflow:hidden"><p style="position:relative;left:100%;margin-left:-200px;width:200px;scale:1">one</p></div>`},
		{"pullsBack with scale none", `<div style="overflow:hidden"><p style="position:relative;left:100%;margin-left:-200px;width:200px;scale:none">one</p></div>`},
		{"pullsBack with transform none", `<div style="overflow:hidden"><p style="position:relative;left:100%;margin-left:-200px;width:200px;transform:none">one</p></div>`},
		{"right-aligned inside exact-width pulled-back box", `<div style="overflow:hidden"><div style="position:relative;left:100%;margin-left:-200px;width:200px"><p style="text-align:right">one</p></div></div>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); removed || !strings.Contains(text, "one") {
				t.Errorf("HTML = %q, %v; want \"one\" kept, removed=false", text, removed)
			}
		})
	}

	// Pulled-back / shifted-right boxes with right-aligned children pushed past cut edge.
	for _, row := range []offsetRow{
		{"shifted left 140px with text-align right", `<div style="overflow:hidden"><div style="position:relative;left:140px"><p style="text-align:right">MARKER</p></div></div>`},
		{"shifted left 140px with align right", `<div style="overflow:hidden"><div style="position:relative;left:140px"><p align="right">MARKER</p></div></div>`},
		{"shifted left 140px with float right", `<div style="overflow:hidden"><div style="position:relative;left:140px"><div style="float:right">MARKER</div></div></div>`},
		{"margin-left 140px width 100% with text-align right", `<div style="overflow:hidden"><div style="margin-left:140px;width:100%"><p style="text-align:right">MARKER</p></div></div>`},
		{"pulled back without width with text-align right", `<div style="overflow:hidden"><div style="position:relative;left:100%;margin-left:-200px"><p style="text-align:right">MARKER</p></div></div>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			text, removed := HTML("<p>keep</p>" + row.src)
			if strings.Contains(text, "MARKER") || !removed {
				t.Errorf("HTML = %q, %v; want MARKER dropped with removed=true", text, removed)
			}
		})
	}

	// Nested fixed-px offsets out + back again: kept when net is in view, dropped when net <= -100px.
	for _, row := range []struct {
		name, src string
		want      string
	}{
		{"left -300px then +300px kept", `<div style="position:relative;left:-300px">outer<div style="position:relative;left:300px">kept</div></div>`, "kept"},
		{"left -300px then translateX +300px kept", `<div style="position:relative;left:-300px">outer<div style="transform:translateX(300px)">kept</div></div>`, "kept"},
		{"right 300px then left 300px kept", `<div style="position:relative;right:300px">outer<div style="position:relative;left:300px">kept</div></div>`, "kept"},
		{"top -300px then +300px kept", `<div style="position:relative;top:-300px">outer<div style="position:relative;top:300px">kept</div></div>`, "kept"},
		{"bottom 300px then top 300px kept", `<div style="position:relative;bottom:300px">outer<div style="position:relative;top:300px">kept</div></div>`, "kept"},
		{"left -300px then +300px without outer text still flags removed", `<div style="position:relative;left:-300px"><div style="position:relative;left:300px">kept</div></div>`, "kept"},
	} {
		t.Run(row.name, func(t *testing.T) {
			text, removed := HTML(row.src)
			if !removed || text != row.want {
				t.Errorf("HTML = %q, %v; want %q, true", text, removed, row.want)
			}
		})
	}

	// Hidden twins and unclear cases that must stay dropped with removed=true.
	for _, row := range []offsetRow{
		{"left -300px then +150px net -150px dropped", `<div style="position:relative;left:-300px"><div style="position:relative;left:150px">MARKER</div></div>`},
		{"left -300px then translateX +150px net -150px dropped", `<div style="position:relative;left:-300px"><div style="transform:translateX(150px)">MARKER</div></div>`},
		{"left -300px then child with no offset dropped", `<div style="position:relative;left:-300px"><p>MARKER</p></div>`},
		{"top -300px then +150px net -150px dropped", `<div style="position:relative;top:-300px"><div style="position:relative;top:150px">MARKER</div></div>`},
		{"percent offset dropped", `<div style="position:relative;left:-100%"><div style="position:relative;left:100%">MARKER</div></div>`},
		{"calc offset dropped", `<div style="position:relative;left:calc(-300px)"><div style="position:relative;left:300px">MARKER</div></div>`},
		{"viewport unit offset dropped", `<div style="position:relative;left:-100vw"><div style="position:relative;left:100vw">MARKER</div></div>`},
		{"RTL offset dropped", `<div dir="rtl" style="position:relative;left:-300px"><div style="position:relative;left:300px">MARKER</div></div>`},
		{"animation offset dropped", `<div style="position:relative;left:-300px;animation:slide 1s"><div style="position:relative;left:300px">MARKER</div></div>`},
		{"media query offset dropped", `<style>@media (max-width:480px){.x{padding:2px}}</style><div style="position:relative;left:-300px"><div style="position:relative;left:300px">MARKER</div></div>`},
		{"cutting outer box dropped", `<div style="overflow:hidden"><div style="position:relative;left:-300px"><div style="position:relative;left:300px">MARKER</div></div></div>`},
		{"float moved box dropped", `<div style="float:left;position:relative;left:-300px"><div style="position:relative;left:300px">MARKER</div></div>`},
		{"table moved box dropped", `<table style="position:relative;left:-300px"><tr><td><div style="position:relative;left:300px">MARKER</div></td></tr></table>`},
	} {
		t.Run(row.name, func(t *testing.T) {
			text, removed := HTML("<p>keep</p>" + row.src)
			if strings.Contains(text, "MARKER") || !removed {
				t.Errorf("HTML = %q, %v; want MARKER dropped with removed=true", text, removed)
			}
		})
	}
}
