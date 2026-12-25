// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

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
		{"near the end of a cutting box, pulled back a little", `<div style="overflow:hidden"><p style="position:relative;left:550px;margin-left:-20px">one</p></div>`},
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
