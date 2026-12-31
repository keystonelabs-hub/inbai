// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"fmt"
	"strings"
	"testing"
)

func TestHTMLKeepsTextOnLinesWithRaisedParts(t *testing.T) {
	const card = `<div style="overflow:hidden;width:300px;height:90px;font:16px/20px Arial">`
	const icon = `<img alt="" width="24" height="24" style="vertical-align:middle"> `
	const low = `<div style="overflow:hidden;width:300px;height:70px;font:16px/20px Arial">`
	const button = `<button style="padding:12px 24px;border:0;font:16px/20px Arial">`
	checkBoxes(t, true, []boxCase{
		{"price", card + `<p style="margin:0;font-size:24px;line-height:30px">49<sup>95</sup></p><p style="margin:0">MARKER per month</p></div>`},
		{"price in a cell", card + `<table cellpadding="0" cellspacing="0"><tr><td style="font-size:24px;line-height:30px">49<sup>95</sup></td></tr><tr><td>MARKER</td></tr></table></div>`},
		{"footnote", card + `Free delivery<sup>1</sup><br>on all orders<sub>2</sub><br>MARKER</div>`},
		{"list with icons", card + `<div>` + icon + `Fast</div><div>` + icon + `Safe</div><div>` + icon + `MARKER</div></div>`},
		{"icon at the top", card + `<img alt="" width="48" height="48" style="vertical-align:top"> MARKER</div>`},
		{"badge", card + `New <span style="vertical-align:2px;font-size:11px">beta</span><br>MARKER</div>`},
		{"word before a small picture", card + `MARKER <img alt="" width="40" height="40"></div>`},
		{"raised by a part of the line", card + `Now <span style="vertical-align:10%">here</span><br>MARKER</div>`},
		{"small print", card + `<span style="font-size:11px">Terms apply</span><br>MARKER</div>`},
		{"search field", card + `<input type="text" name="q" style="vertical-align:middle"> Search<br>MARKER</div>`},
		{"word before a lowered field", card + `MARKER <input type="text" name="q" style="vertical-align:-60px"></div>`},
		{"heading before a paragraph", card + `<p style="margin:0">Hello</p><p style="margin:0">MARKER <a href="https://example.com">more</a></p></div>`},
		{"word in a button", `<div style="overflow:hidden;width:300px;height:50px;font:16px/20px Arial">` + button + `MARKER</button></div>`},
		{"word below a button", low + button + `Buy</button><p style="margin:0">MARKER</p></div>`},
		{"choice of a field in a line", card + `Size <select><option>MARKER</option></select></div>`},
		{"choice of a field beside a picture", card + `<img alt="" width="48" height="48"> <select><option>MARKER</option></select></div>`},
		{"word below a button made of a row", low + `<a href="https://example.com" style="display:inline-flex;align-items:center;padding:12px 24px">Buy</a><p style="margin:0">MARKER</p></div>`},
		{"word below a table in a line", low + `<table cellpadding="0" cellspacing="0" style="display:inline-table"><tr><td style="padding:12px 24px">Buy</td></tr></table><p style="margin:0">MARKER</p></div>`},
	})
}

func TestHTMLLeavesOutTextBelowAHighLine(t *testing.T) {
	const card = `<div style="overflow:hidden;width:300px;height:40px;font:16px/20px Arial">`
	many := func(display string) string {
		return `<img alt="" width="40" height="200"> <a style="display:` + display + `;line-height:200px"><span style="display:block;line-height:20px">` + strings.Repeat("small<br>", 9) + `MARKER</span></a>`
	}
	checkBoxes(t, false, []boxCase{
		{"raised word", card + `Offer <span style="vertical-align:30px">new</span><br>MARKER</div>`},
		{"lowered word", card + `Offer <span style="vertical-align:-30px">new</span><br>MARKER</div>`},
		{"raised by a part of the line", card + `Offer <span style="vertical-align:150%">new</span><br>MARKER</div>`},
		{"lines of small letters", `<div style="overflow:hidden;width:300px;height:115px;font:16px/20px Arial">` + strings.Repeat(`<span style="font-size:10px">small</span><br>`, 5) + `MARKER</div>`},
		{"word before a tall picture", card + `MARKER <img alt="" width="40" height="200"></div>`},
		{"word before a tall picture and a paragraph", card + `MARKER <img alt="" width="40" height="200"><p style="margin:0">more</p></div>`},
		{"word before a tall box", card + `MARKER <span style="display:inline-block;height:200px;width:40px"></span></div>`},
		{"word before a tall picture and a box with a placed note", `<div style="overflow:hidden;width:300px;height:140px;font:16px/20px Arial"><div>first</div><div>MARKER one <img alt="" width="40" height="200"><div style="overflow:hidden;height:50px;margin-top:-150px;position:relative">two<div style="position:absolute;top:10px">three</div></div></div></div>`},
		{"word before a raised one", card + `MARKER <span style="vertical-align:60px">new</span></div>`},
		{"word before a raised field", card + `MARKER <input type="text" name="q" style="vertical-align:60px"></div>`},
		{"word in a cell before a tall picture", card + `<table cellpadding="0" cellspacing="0"><tr><td>MARKER <img alt="" width="40" height="200"></td></tr></table></div>`},
		{"word below a button", card + `<button style="padding:12px 24px;border:0;font:16px/20px Arial">Buy</button><p style="margin:0">MARKER</p></div>`},
		{"word before a high button made of a row", card + `MARKER <a href="https://example.com" style="display:inline-flex;align-items:center;padding:60px 24px">Buy</a></div>`},
		{"word before a raised button", card + `MARKER <button style="padding:12px 24px;border:0;font:16px/20px Arial;vertical-align:40px">Buy</button></div>`},
		{"choice of a field after a tall picture", card + `<img alt="" width="3" height="100"> <select><option>MARKER</option></select></div>`},
		{"choice of a field before a tall picture", card + `<select><option>MARKER</option></select><img alt="" width="3" height="100"></div>`},
		{"list after a tall picture", card + `<img alt="" width="3" height="200"> <select size="3"><option>MARKER</option></select></div>`},
		{"list before a tall picture", card + `<select size="3"><option>MARKER</option></select><img alt="" width="3" height="200"></div>`},
		{"last of many small lines in a grid with a high line", `<div style="overflow:hidden;width:400px;height:230px;font:16px/20px Arial">` + many("inline-grid") + `</div>`},
		{"last of many small lines in a table with a high line", `<div style="overflow:hidden;width:400px;height:230px;font:16px/20px Arial">` + many("inline-table") + `</div>`},
	})
}

func TestHTMLCountsTheLineHeightOfTheBlockAroundSmallerLines(t *testing.T) {
	const card = `<div style="overflow:hidden;width:300px;font:16px/20px Arial;height:`
	const small = `<span style="line-height:14px">`
	div := func(s string) string { return `<div style="line-height:40px">` + small + s + `</span></div>` }
	p := func(s string) string { return `<p style="margin:0;line-height:40px">` + small + s + `</span></p>` }
	table := func(rows ...string) string {
		s := `<table cellpadding="0" cellspacing="0">`
		for _, row := range rows {
			s += `<tr><td style="line-height:40px">` + small + row + `</span></td></tr>`
		}
		return s + `</table>`
	}
	cards := []struct{ name, body string }{
		{"two lines in a div", div("Terms apply<br>MARKER")},
		{"two lines in a paragraph", p("Terms apply<br>MARKER")},
		{"two lines in a cell", table("Terms apply<br>MARKER")},
		{"two divs", div("Terms apply") + div("MARKER")},
		{"two paragraphs", p("Terms apply") + p("MARKER")},
		{"two cells", table("Terms apply", "MARKER")},
		{"an empty line", div("<br>MARKER")},
		{"a number for the line height", `<div style="line-height:2.5">` + small + `Terms apply<br>MARKER</span></div>`},
		{"a normal line height", `<div style="line-height:40px"><span style="line-height:normal">Terms apply<br>MARKER</span></div>`},
		{"a normal line height for small letters", `<div style="line-height:40px"><span style="font-size:12px;line-height:normal">Terms apply<br>MARKER</span></div>`},
	}
	var cut, high []boxCase
	for _, c := range cards {
		cut = append(cut, boxCase{c.name, card + `40px">` + c.body + `</div>`})
		high = append(high, boxCase{c.name, card + `100px">` + c.body + `</div>`})
	}
	checkBoxes(t, false, cut)
	checkBoxes(t, true, high)
}

// Small print at the top or at the bottom of a line leaves the line as high as the block asks for.
func TestHTMLCountsTheLineHeightOfTheBlockAroundSmallPrintAtTheEdgeOfALine(t *testing.T) {
	const card = `<div style="overflow:hidden;width:300px;font:16px/20px Arial;height:`
	print := func(at string) string { return `<span style="line-height:14px;vertical-align:` + at + `">` }
	field := func(body string) string { return `<div style="line-height:40px">` + body + `</div>` }
	cards := []struct{ name, body string }{
		{"at the top", field(print("top") + "Terms apply<br>See our website<br>MARKER</span>")},
		{"at the bottom", field(print("bottom") + "Terms apply<br>See our website<br>MARKER</span>")},
		{"at the top in small letters", field(`<span style="font-size:11px;line-height:14px;vertical-align:top">Terms apply<br>See our website<br>MARKER</span>`)},
		{"at the top after a picture", field(`<img alt="" src="a.png" width="10" height="10">` + print("top") + "Terms apply<br>See our website<br>MARKER</span>")},
		{"at the bottom after a picture", field(`<img alt="" src="a.png" width="10" height="10">` + print("bottom") + "Terms apply<br>See our website<br>MARKER</span>")},
		{"at the top with a line of text after it", field(print("top")+"Terms apply<br>See our website</span>") + "<div>MARKER</div>"},
		{"at the bottom with a line of text after it", field(print("bottom")+"Terms apply<br>See our website</span>") + "<div>MARKER</div>"},
	}
	var cut, high []boxCase
	for _, c := range cards {
		cut = append(cut, boxCase{c.name, card + `60px">` + c.body + `</div>`})
		high = append(high, boxCase{c.name, card + `125px">` + c.body + `</div>`})
	}
	checkBoxes(t, false, cut)
	checkBoxes(t, true, high)
	// Small print stands at the top of its line, so a box that ends below it there shows it.
	checkBoxes(t, true, []boxCase{
		{"one line at the top", card + `20px">` + field(print("top")+"MARKER</span>") + `</div>`},
		{"a cell with its text at the top", card + `60px"><table cellspacing="0" cellpadding="0"><tr><td style="vertical-align:top;line-height:14px">Terms apply<br>See our website<br>MARKER</td></tr></table></div>`},
		{"small letters at the bottom, in a cell", card + `40px"><table cellspacing="0" cellpadding="0"><tr><td><span style="font-size:11px;vertical-align:bottom">MARKER</span></td></tr></table></div>`},
	})
	checkBoxes(t, false, []boxCase{
		{"one line at the bottom", card + `20px">` + field(print("bottom")+"MARKER</span>") + `</div>`},
		{"one line at the bottom, moved up", card + `100px"><div style="margin-top:-16px">` + field(print("bottom")+"MARKER</span>") + `</div></div>`},
	})
}

// Small print in a taller element: each line that has a part of that element is as high as it asks for.
func TestHTMLCountsTheLineHeightOfTheElementsAroundSmallPrint(t *testing.T) {
	const card = `<div style="overflow:hidden;width:300px;font:16px/20px Arial;height:`
	const lines = "Terms apply<br>See our website<br>MARKER</span>"
	const print = `<span style="font-size:12px;line-height:14px">`
	const picture = `<img alt="" src="a.png" width="10" height="10">`
	in := func(style, body string) string { return `<span style="` + style + `">` + body + `</span>` }
	taller := func(body string) string { return in("line-height:40px", body) }
	cards := []struct{ name, body string }{
		{"in a taller element", taller(print + lines)},
		{"in two of them", taller(in("line-height:30px", print+lines))},
		{"in two of them, the inner one the taller", in("line-height:30px", taller(print+lines))},
		{"in a font element", `<font style="line-height:40px">` + print + lines + `</font>`},
		{"with the line height of the block", taller(`<span style="line-height:20px">` + lines)},
		{"raised a little", taller(`<span style="font-size:12px;line-height:14px;vertical-align:2px">` + lines)},
		{"at the top in a taller element", taller(`<span style="line-height:14px;vertical-align:top">` + lines)},
		{"in a taller element at the top", in("line-height:40px;vertical-align:top", print+lines)},
		{"in a taller element at the bottom", in("line-height:40px;vertical-align:bottom", print+lines)},
		{"in an element that is as high as the window asks for", in("line-height:4vw", print+lines)},
		{"after lines with a nonbreaking space", strings.Repeat(taller(print+"&nbsp;</span>")+"<br>", 2) + "MARKER"},
		{"after blocks with a nonbreaking space", strings.Repeat("<div>"+taller(print+"&nbsp;</span>")+"</div>", 2) + "MARKER"},
		{"after blocks with a picture", strings.Repeat("<div>"+taller(picture)+"</div>", 2) + "MARKER"},
		{"after lines with a picture", strings.Repeat(taller(picture)+"<br>", 2) + "MARKER"},
	}
	var cut, high []boxCase
	for _, c := range cards {
		cut = append(cut, boxCase{c.name, card + `60px">` + c.body + `</div>`})
		high = append(high, boxCase{c.name, card + `250px">` + c.body + `</div>`})
	}
	checkBoxes(t, false, cut)
	checkBoxes(t, true, high)
	checkBoxes(t, true, []boxCase{
		{"a box that is just high enough", card + `125px">` + taller(print+lines) + `</div>`},
		// Behind the end of the taller element the lines are as high as the block asks for again.
		{"after it ends", card + `84px">` + taller("Terms apply") + `<br>See our website<br>MARKER</div>`},
		{"the next block", card + `64px"><div>` + taller("Terms apply") + `</div><div>` + print + `MARKER</span></div></div>`},
		{"an element without a box", card + `64px">` + in("display:contents;line-height:40px", print+lines) + `</div>`},
		{"a picture with a line height", card + `50px"><img alt="" src="a.png" width="10" height="10" style="line-height:80px">` + print + `Terms apply<br>MARKER</span></div>`},
		{"one line at the bottom", card + `28px">` + in("line-height:40px;vertical-align:bottom", print+"MARKER</span>") + `</div>`},
	})
	up := func(body string) string { return `100px"><div style="margin-top:-16px">` + body + `</div></div>` }
	checkBoxes(t, false, []boxCase{
		{"one line at the top", card + `14px">` + in("line-height:40px;vertical-align:top", print+"MARKER</span>") + `</div>`},
		{"moved up", card + up(taller(print+"MARKER</span>"))},
		{"moved up a little", card + `100px"><div style="margin-top:-12px">` + taller(print+"MARKER</span>") + `</div></div>`},
		{"at the top, moved up", card + up(in("line-height:40px;vertical-align:top", print+"MARKER</span>"))},
		{"at the bottom, moved up", card + up(in("line-height:40px;vertical-align:bottom", print+"MARKER</span>"))},
		{"at the top beside taller text, moved up", card + up(`<span style="line-height:48px">Total</span> <span style="font-size:8px;line-height:10px;vertical-align:top">MARKER</span>`)},
		// Without a doctype, the line of the small print is as high as the print.
		{"in a placed box, moved up", `<div style="overflow:hidden;position:relative;width:300px;font:12px/16px Arial;height:100px"><div style="position:absolute;top:-9px"><span style="font-size:8px;line-height:10px">MARKER</span></div><div>See our website</div></div>`},
		// The line height is not said, so the letters of the bold text say how high their lines are.
		{"bold text beside a picture", `<div style="overflow:hidden;width:318px;font-size:16px;height:135px;padding:16px"><img alt="" src="a.png" width="232" height="127" style="float:left"><strong>You can return any item within thirty days if it does not fit or you change your mind. We have MARKER how you sign in</strong></div>`},
	})
}

func TestHTMLCountsTheRoomBelowAPictureAloneOnALine(t *testing.T) {
	const card = `<div style="overflow:hidden;width:300px;font:16px/20px Arial;height:`
	const picture = `<img alt="" src="a.png" width="60" height="30">`
	const field = `<div style="line-height:60px">` + picture + `</div>`
	cards := []struct{ name, body string }{
		{"a line of text after it", field + `<div style="line-height:30px">MARKER</div>`},
		{"a paragraph after it", field + `<p style="margin:0;line-height:30px">MARKER</p>`},
		{"in a paragraph", `<p style="margin:0;line-height:60px">` + picture + `</p><p style="margin:0;line-height:30px">MARKER</p>`},
		{"in a link", `<div style="line-height:60px"><a href="https://example.com">` + picture + `</a></div><div style="line-height:30px">MARKER</div>`},
		{"a small box", `<div style="line-height:60px"><span style="display:inline-block;width:40px;height:30px"></span></div><div style="line-height:30px">MARKER</div>`},
	}
	var cut, high []boxCase
	for _, c := range cards {
		cut = append(cut, boxCase{c.name, card + `50px">` + c.body + `</div>`})
		high = append(high, boxCase{c.name, card + `100px">` + c.body + `</div>`})
	}
	checkBoxes(t, false, cut)
	checkBoxes(t, true, high)
}

// A row that holds only a nonbreaking space is as high as a line of text, also when the
// width of its box is not known. What comes after such a space on the same line is read as
// it is without that rule.
func TestHTMLCountsARowOfOneNonbreakingSpace(t *testing.T) {
	box := func(height, display, rows string) string {
		return `<div style="overflow:hidden;width:400px;height:` + height + `;font:16px/20px Arial">` +
			`<div style="display:` + display + `">` + rows + `</div></div>`
	}
	const rows = `<div>&nbsp;</div><div>Hello</div><div>See you on Friday</div>`
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"inline grid in a low box", box("90px", "inline-grid", rows), "Hello", true},
		{"inline grid in a high box", box("200px", "inline-grid", rows), "Hello\nSee you on Friday", false},
		{"grid in a low box", box("40px", "grid", rows), "Hello", true},
		{"inline block in a low box", box("40px", "inline-block", rows), "Hello", true},
		{"space before a word", box("200px", "inline-block", `<div>&nbsp;Hello</div><div>See you on Friday</div>`), "Hello\nSee you on Friday", false},
		{"space before a picture", box("80px", "inline-block", `<div>&nbsp;<img src="cid:a" width="40" height="40" alt=""></div><div>Hello</div>`), "Hello", false},
		{"space before a small picture in a low box", box("24px", "inline-block", `<div>&nbsp;<img src="cid:a" width="10" height="10" alt=""></div><div>Hello</div>`), "", true},
		{"space before blocks in a high box", box("100px", "inline-block", `&nbsp;<div>Hello</div><div>See you</div><div>on Friday</div><div>Bye</div>`), "Hello\nSee you\non Friday\nBye", false},
		{"space before blocks in a low box", box("84px", "inline-block", `&nbsp;<div>Hello</div><div>See you</div><div>on Friday</div><div>Bye</div>`), "Hello\nSee you\non Friday", true},
		{"space without a size in a low box", box("28px", "inline-block", `<span style="font-size:0">&nbsp;</span><div>Hello</div>`), "", true},
		{"space before blocks above the box", box("200px", "inline-block", `<div style="margin-top:-50px">&nbsp;<div></div><div>Hello</div></div>`), "", true},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); strings.TrimSpace(text) != row.want || removed != row.removed {
				t.Errorf("HTML = %q, %v; want %q, %v", text, removed, row.want, row.removed)
			}
		})
	}
}

// Placed text without offsets stands at the padding edge of a grid that positions it, not below
// the padding.
func TestHTMLPlacesTextAtThePaddingEdgeOfAGrid(t *testing.T) {
	grid := func(up, style, placed string) string {
		return `<div style="height:100px"></div><div style="overflow:hidden;width:400px;height:300px;font:16px/20px Arial">` +
			`<div style="margin-top:-` + up + `"><div style="` + style + `"><div>&nbsp;</div>` +
			`<div style="position:absolute;` + placed + `">Hello</div><div>See you on Friday</div></div></div></div>`
	}
	const both, last = "Hello\nSee you on Friday", "See you on Friday"
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"grid above the box", grid("20px", "display:grid;position:relative;padding-top:30px", ""), last, true},
		{"grid with a transform above the box", grid("20px", "display:grid;transform:translate(0,0);padding-top:30px", ""), last, true},
		{"only a left offset", grid("20px", "display:grid;position:relative;padding-top:30px", "left:0"), last, true},
		{"grid in the box", grid("0px", "display:grid;position:relative;padding-top:30px", ""), both, false},
		{"at the bottom of the grid", grid("20px", "display:grid;position:relative;padding-top:30px", "bottom:0"), both, false},
		{"below the top of the grid", grid("20px", "display:grid;position:relative;padding-top:30px", "top:25px"), both, false},
		{"grid that does not position it", grid("20px", "display:grid;padding-top:30px", ""), both, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); strings.TrimSpace(text) != row.want || removed != row.removed {
				t.Errorf("HTML = %q, %v; want %q, %v", text, removed, row.want, row.removed)
			}
		})
	}
}

// Doctypes that many mails still have. A browser reads only the lines of such a page as those of
// an old one.
const (
	nearXHTML = `<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Transitional//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-transitional.dtd">`
	nearHTML4 = `<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01 Transitional//EN" "http://www.w3.org/TR/html4/loose.dtd">`
)

// A mail app that reads a message the way old pages are read counts only what is on a line, not
// the line height of the block around it.
func TestHTMLCountsTheLowestHeightOfALine(t *testing.T) {
	up := func(by, display, rows string) string {
		return `<div style="overflow:hidden;width:400px;height:300px;font:16px/20px Arial"><div style="margin-top:-` + by + `">` +
			`<div style="display:` + display + `">` + rows + `</div></div></div>`
	}
	table := func(by, cell string) string {
		return up(by, "inline-block", `<table cellspacing="0" cellpadding="0"><tr><td>`+cell+`</td></tr></table>`)
	}
	usual := func(by, first string) string { // the font says how high the lines are
		return `<div style="overflow:hidden;width:400px;height:300px;font:16px Arial">` + first + `<div style="margin-top:-` + by + `">Hello</div><div>See you on Friday</div></div>`
	}
	const (
		raised = `<span style="vertical-align:20px">&nbsp;</span><div>Hello</div><div>See you on Friday</div>`
		small  = `<div><span style="font-size:10px;line-height:12px">&nbsp;</span></div><div>Hello</div><div>See you on Friday</div>`
		letter = `<div style="line-height:40px"><span style="font-size:12px;line-height:14px">Hello<br>See you on Friday</span></div>`
	)
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"raised space", up("45px", "inline-block", raised), "See you on Friday", true},
		{"raised space, moved less", up("10px", "inline-block", raised), "Hello\nSee you on Friday", false},
		{"small space", up("26px", "inline-block", small), "See you on Friday", true},
		{"small space, moved less", up("8px", "inline-block", small), "Hello\nSee you on Friday", false},
		{"space in a cell without a size", table("20px", `<span style="font-size:0">&nbsp;</span><div>Hello</div><div>See you on Friday</div>`), "See you on Friday", true},
		{"small words", up("15px", "block", letter), "See you on Friday", true},
		{"small words, with a doctype", "<!DOCTYPE html>" + up("15px", "block", letter), "Hello\nSee you on Friday", false},
		{"words", up("0px", "inline-block", `<div>Hello</div><div><b>See you</b> on Friday</div>`), "Hello\nSee you on Friday", false},
		{"small words, with the doctype of XHTML", nearXHTML + up("15px", "block", letter), "See you on Friday", true},
		{"small words, with the doctype of HTML 4.01", nearHTML4 + up("15px", "block", letter), "See you on Friday", true},
		{"small words, with a strict doctype", strings.Replace(nearXHTML, "Transitional", "Strict", 1) + up("15px", "block", letter), "Hello\nSee you on Friday", false},
		{"space without a size", usual("24px", `<div><span style="font-size:0">&nbsp;</span></div>`), "See you on Friday", true},
		{"space without a size, moved less", usual("0px", `<div><span style="font-size:0">&nbsp;</span></div>`), "Hello\nSee you on Friday", false},
		{"space without a size and a line break", usual("24px", `<span style="font-size:0">&nbsp;</span><br>`), "See you on Friday", true},
		{"space on a line with no height and a line break", up("29px", "block", `<span style="line-height:0">&nbsp;</span><br><div>Hello</div><div>See you on Friday</div>`), "See you on Friday", true},
		{"space without a size, with the doctype of XHTML", nearXHTML + usual("24px", `<div><span style="font-size:0">&nbsp;</span></div>`), "See you on Friday", true},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); strings.TrimSpace(text) != row.want || removed != row.removed {
				t.Errorf("HTML = %q, %v; want %q, %v", text, removed, row.want, row.removed)
			}
		})
	}
}

// tableIn is a table with a cell of rows of text, moved up in a box that cuts off what is outside
// it. font is the font around the table.
func tableIn(font, up, height, cell, rows string) string {
	return `<div style="overflow:hidden;width:400px;height:` + height + `;font:` + font + `"><div style="margin-top:-` + up + `">` +
		`<table cellspacing="0" cellpadding="0"><tr><td style="` + cell + `">` + rows + `</td></tr></table></div></div>`
}

// In a mail app that reads a message the way old pages are read, a table does not take over the
// letters and lines around it: the text in it is 16px again.
func TestHTMLReadsATableTheWayOldPagesAreReadToo(t *testing.T) {
	const (
		rows = `<div>One</div><div>Two</div><div>Three</div><div>Hello</div><div>Friday</div>`
		all  = "One\nTwo\nThree\nHello\nFriday"
	)
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"larger font around it", tableIn("24px/28px Arial", "62px", "300px", "", rows), "Hello\nFriday", true},
		{"larger font around it, with a doctype", "<!DOCTYPE html>" + tableIn("24px/28px Arial", "62px", "300px", "", rows), "Three\nHello\nFriday", true},
		{"larger font around it, with the doctype of XHTML", nearXHTML + tableIn("24px/28px Arial", "62px", "300px", "", rows), "Three\nHello\nFriday", true},
		{"smaller font around it, with the doctype of HTML 4.01", nearHTML4 + tableIn("11px/14px Arial", "0px", "72px", "", rows), all, false},
		{"font size in the cell", tableIn("24px/28px Arial", "62px", "300px", "font-size:24px;line-height:28px", rows), "Three\nHello\nFriday", true},
		{"line height in em", tableIn("24px/28px Arial", "116px", "300px", "line-height:2em", rows), "Friday", true},
		{"line height in percent", tableIn("24px/28px Arial", "62px", "300px", "line-height:150%", rows), "Three\nHello\nFriday", true},
		{"smaller font around it", tableIn("11px/14px Arial", "0px", "72px", "", rows), "One\nTwo\nThree\nHello", true},
		{"smaller font around it, higher box", tableIn("11px/14px Arial", "0px", "100px", "", rows), all, false},
		{"smaller font around it, with a doctype", "<!DOCTYPE html>" + tableIn("11px/14px Arial", "0px", "72px", "", rows), all, false},
		{"high lines around it", tableIn("16px/40px Arial", "62px", "300px", "", rows), "Hello\nFriday", true},
		{"high lines in the cell", tableIn("16px/40px Arial", "66px", "300px", "line-height:40px", rows), "Three\nHello\nFriday", true},
		{"high first row", tableIn("16px/40px Arial", "16px", "300px", "", rows), "Two\nThree\nHello\nFriday", true},
		{"no box that cuts", strings.Replace(tableIn("24px/28px Arial", "0px", "20px", "", rows), "overflow:hidden", "color:black", 1), all, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); strings.TrimSpace(text) != row.want || removed != row.removed {
				t.Errorf("HTML = %q, %v; want %q, %v", text, removed, row.want, row.removed)
			}
		})
	}
}

// Only the pieces of text that are cut off in one of the readings are left out. A picture and the
// choice of a field are such pieces too.
func TestHTMLLeavesOutOnlyWhatOldPagesDoNotShow(t *testing.T) {
	card := func(height, rows string) string { return tableIn("11px/14px Arial", "0px", height, "", rows) }
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"part of a text", card("30px", "<div>Hello</div><div>Thank you <b>for</b> the order<br>Friday</div>"), "Hello\nThank you for the order", true},
		{"text after the box", card("30px", "Hello<br>Two<br>Three") + "<p>Friday</p>", "Hello\nTwo\n\nFriday", true},
		{"choice of a field", card("30px", "Hello<br><br><select><option>Friday</option></select>") + "<p>Monday</p>", "Hello\n\nMonday", true},
		{"choice of a field, higher box", card("90px", "Hello<br><select><option>Friday</option></select>") + "<p>Monday</p>", "Hello\nFriday\n\nMonday", false},
		{"link", card("30px", `Hello<br><a href="https://example.com/a">Two</a><br><a href="https://example.com/b">Three</a>`), "Hello\nTwo (https://example.com/a)", true},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); strings.TrimSpace(text) != row.want || removed != row.removed {
				t.Errorf("HTML = %q, %v; want %q, %v", text, removed, row.want, row.removed)
			}
		})
	}
}

// orderIn is a table with a cell that is width wide, in a box that cuts off what is outside it.
// font is the font around the table. The rows of the cell are 20px apart and moved up.
func orderIn(font, box, up, width, cell, rows string) string {
	return `<div style="overflow:hidden;width:` + box + `;height:300px;font:` + font + `"><div style="margin-top:-` + up + `">` +
		`<table cellspacing="0" cellpadding="0" width="` + width + `"><tr><td style="line-height:20px;` + cell + `">` + rows +
		`</td></tr></table></div></div>`
}

// More words go on a line when their letters are smaller, so the text can have fewer lines and
// what is below it can stand higher.
func TestHTMLCountsTheWordsOnALineWithTheFontSizeThatATableStartsWith(t *testing.T) {
	const (
		rows = `<div>Thank you for your order, we will send it on Monday</div><div>Hello</div><div>Friday</div>`
		both = "Hello\nFriday"
	)
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"fewer lines", orderIn("28px/28px Arial", "400px", "56px", "200", "", rows), "Friday", true},
		{"fewer lines, moved less", orderIn("28px/28px Arial", "400px", "36px", "200", "", rows), both, true},
		{"font size in the cell", orderIn("28px/28px Arial", "400px", "56px", "200", "font-size:28px", rows), both, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); strings.TrimSpace(text) != row.want || removed != row.removed {
				t.Errorf("HTML = %q, %v; want %q, %v", text, removed, row.want, row.removed)
			}
		})
	}
}

// Fewer words go on a line when their letters are larger, so the last ones can be on a line more.
func TestHTMLCountsTheLinesOfTextFromRightToLeftWithTheFontSizeThatATableStartsWith(t *testing.T) {
	const both = "Hello Friday"
	cell := func(height, cell string) string {
		return `<div style="direction:rtl;overflow:hidden;width:320px;height:` + height + `;font:13px/1.4 Arial">` +
			`<table border="1"><tr><td ` + cell + `>` + both + `</td></tr></table></div>`
	}
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"one line high", cell("24px", `width="80"`), "Hello", true},
		{"one line high, with a doctype", "<!DOCTYPE html>" + cell("24px", `width="80"`), both, false},
		{"font size in the cell", cell("24px", `width="80" style="font-size:13px"`), both, false},
		{"wider cell", cell("24px", `width="120"`), both, false},
		{"higher box", cell("60px", `width="80"`), both, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); strings.TrimSpace(text) != row.want || removed != row.removed {
				t.Errorf("HTML = %q, %v; want %q, %v", text, removed, row.want, row.removed)
			}
		})
	}
}

// The same goes for text from left to right. A message with a doctype keeps the font size that is
// said around the table, so its text has the lines that the style says.
func TestHTMLCountsTheLinesOfATextWithTheFontSizeThatATableStartsWith(t *testing.T) {
	const (
		order   = "Thank you for your order. We have packed all of it with care, and the parcel will leave our warehouse on Monday"
		all     = order + "\nFriday"
		one     = "Hello Friday"
		html4   = `"-//W3C//DTD HTML 4.01 Transitional//EN"`
		xhtml   = `"-//W3C//DTD XHTML 1.0 Transitional//EN"`
		address = ` "http://www.w3.org/TR/xhtml1/DTD/xhtml1-transitional.dtd"`
	)
	card := func(height, up, table, rows string) string {
		return `<div style="overflow:hidden;width:400px;height:` + height + `;font:11px/14px Arial"><div style="margin-top:-` + up + `">` +
			`<div style="float:left"><table cellspacing="0" cellpadding="0"` + table + `><tr><td>` + rows + `</td></tr></table></div></div></div>`
	}
	rows := card("48px", "0px", "", order+"</td></tr><tr><td>Friday")
	blocks := card("62px", "0px", ` style="line-height:1.25rem"`, "<div>"+order+"</div><div>Friday</div>")
	small := `<div style="overflow:hidden;width:320px;height:24px;font:13px/1.4 Arial"><table border="1"><tr><td width="80">` + one + `</td></tr></table></div>`
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"rows", rows, order, true},
		{"rows, with a doctype", "<!DOCTYPE html>" + rows, all, false},
		{"blocks in a cell", blocks, order, true},
		{"blocks in a cell, with a doctype", "<!DOCTYPE html>" + blocks, all, false},
		{"one line high", small, "Hello", true},
		{"one line high, with a doctype", "\r\n<!doctype HTML >\n" + small, one, false},
		{"doctype of XHTML", "<!DOCTYPE html PUBLIC " + xhtml + address + ">" + small, one, false},
		{"doctype of an old page", "<!DOCTYPE HTML PUBLIC " + html4 + ">" + small, "Hello", true},
		{"doctype with a word too many", "<!DOCTYPE html public>" + small, "Hello", true},
		{"doctype after the text", small + "<!DOCTYPE html>", "Hello", true},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(row.src); strings.TrimSpace(text) != row.want || removed != row.removed {
				t.Errorf("HTML = %q, %v; want %q, %v", text, removed, row.want, row.removed)
			}
		})
	}
	// Some mail apps show the parts of a message as one page.
	if texts, removed := Parts([]string{"<!DOCTYPE html>" + small, "<p>Hello</p>"}); strings.TrimSpace(texts[0]) != "Hello" || !removed {
		t.Errorf("Parts = %q, %v; want %q in the first one, true", texts, removed, "Hello")
	}
}

// A picture is on the letters' line, and the box that sets the line height has its own room below
// it. That room counts the same however the line ends.
func TestHTMLCountsTheRoomBelowAPictureHoweverTheLineEnds(t *testing.T) {
	const (
		img   = `<img src="a.png" alt="" width="200" height="60">`
		block = `<span style="display:inline-block;width:200px;height:60px"></span>`
		end   = `</div><div style="line-height:60px">`
	)
	card := func(height int, src string) string {
		return fmt.Sprintf(`<div style="overflow:hidden;width:300px;font:16px/20px Arial;height:%dpx"><div style="line-height:60px">%s</div><div style="line-height:30px">MARKER</div></div>`, height, src)
	}
	var cut, high []boxCase
	for _, thing := range []boxCase{{"a picture", img}, {"a picture beside text", img + " photo"}, {"an inline block", block}} {
		for _, next := range []boxCase{{"a line break", "<br>"}, {"wrapping", " "}, {"the end of the block", end}} {
			name, src := thing.name+", ended by "+next.name, thing.src+next.src+thing.src
			cut = append(cut, boxCase{name, card(160, src)}, boxCase{name + ", a little more", card(175, src)})
			high = append(high, boxCase{name, card(185, src)})
		}
	}
	cut = append(cut, boxCase{"two line breaks in a row", card(150, img+"<br><br>")})
	high = append(high, boxCase{"two line breaks in a row", card(185, img+"<br><br>")})
	checkBoxes(t, false, cut)
	checkBoxes(t, true, high)
}

// A raised part of a line can make the line lower in an app that lays out a mail without a doctype.
// It does so the same when the line ends with a line break.
func TestHTMLCountsARaisedPartHoweverTheLineEnds(t *testing.T) {
	const (
		card = `<div style="height:100px"></div><div style="overflow:hidden;width:300px;height:200px;font:16px/20px Arial"><div style="position:relative;top:-%dpx"><p style="margin:0"><span style="vertical-align:50%%">%s</span>%sDear Anna</p><div>Hello</div></div></div>`
		end  = `</p><p style="margin:0">`
	)
	for _, row := range []struct {
		name, part, next string
		up               int
		want             string
		removed          bool
	}{
		{"a nonbreaking space and a line break", "&nbsp;", "<br>", 60, "", true},
		{"a nonbreaking space and the end of the block", "&nbsp;", end, 60, "", true},
		{"a word and a line break", "note", "<br>", 60, "", true},
		{"a word and the end of the block", "note", end, 60, "", true},
		{"less far up, a nonbreaking space and a line break", "&nbsp;", "<br>", 45, "Hello", true},
		{"less far up, a word and a line break", "note", "<br>", 45, "Hello", true},
		{"in place, a nonbreaking space and a line break", "&nbsp;", "<br>", 0, "Dear Anna\n\nHello", false},
		{"in place, a word and a line break", "note", "<br>", 0, "note\nDear Anna\n\nHello", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			if text, removed := HTML(fmt.Sprintf(card, row.up, row.part, row.next)); text != row.want || removed != row.removed {
				t.Errorf("HTML = %q, %v; want %q, %v", text, removed, row.want, row.removed)
			}
		})
	}
}

// Placed text without a top of its own goes where it stands in the text. After something on a line,
// a browser puts it on that line or on the next one, so it has to be in view at both.
func TestHTMLPutsPlacedTextOnItsLineOrTheNext(t *testing.T) {
	const (
		card = `<div style="height:100px"></div><div style="overflow:hidden;position:relative;width:300px;height:200px;font:16px/20px Arial"><div style="margin-top:%dpx">%s<div>See you on Friday</div></div></div>`
		rest = "See you on Friday"
	)
	for _, before := range []struct{ name, src, text string }{
		{"after a word", "Hi ", "Hi"},
		{"after a nonbreaking space", "&nbsp;", ""},
		{"after a picture", `<img src="a.png" alt="" width="20" height="20">`, ""},
		{"on an empty line", "", ""},
	} {
		for _, tag := range []string{"span", "div"} {
			for _, style := range []string{"", "margin-top:0", "margin-top:-4px"} {
				src := fmt.Sprintf(`%s<%s style="position:absolute;%s">Hello</%s>`, before.src, tag, style, tag)
				t.Run(before.name+", "+tag+", "+style, func(t *testing.T) {
					want := rest
					if before.src == "" { // here the next line is the first one, and that is cut off too
						want = ""
					}
					if text, removed := HTML(fmt.Sprintf(card, -20, src)); text != want || !removed {
						t.Errorf("first line cut off: HTML = %q, %v; want %q, true", text, removed, want)
					}
					want = strings.Join(strings.Fields(before.text+" Hello "+rest), " ")
					if text, removed := HTML(fmt.Sprintf(card, 0, src)); strings.Join(strings.Fields(text), " ") != want || removed {
						t.Errorf("in view: HTML = %q, %v; want %q, false", text, removed, want)
					}
				})
			}
		}
	}
	const last = `<div style="overflow:hidden;position:relative;width:300px;height:20px;font:16px/20px Arial">Hi <%s style="position:absolute">Hello</%s></div>`
	for _, tag := range []string{"span", "div"} {
		t.Run("next line cut off, "+tag, func(t *testing.T) {
			if text, removed := HTML(fmt.Sprintf(last, tag, tag)); text != "Hi" || !removed {
				t.Errorf("HTML = %q, %v; want %q, true", text, removed, "Hi")
			}
		})
	}
}

// A box as wide as its text has no room after the last word, so text that is placed there is cut off.
func TestHTMLPutsPlacedTextBesideTheWordsBeforeIt(t *testing.T) {
	const (
		placed = `<span style="position:absolute">MARKER</span>`
		box    = `<div style="overflow:hidden;position:relative;font:16px/20px Arial;%s">%s</div>`
	)
	var out, in []boxCase
	for _, kind := range []boxCase{
		{"a float", "float:left"}, {"an inline block", "display:inline-block"}, {"a table", "display:table"},
		{"a box with a fitting width", "width:fit-content"}, {"a float with an indent", "float:left;text-indent:40px"},
	} {
		out = append(out, boxCase{kind.name, fmt.Sprintf(box, kind.src, "Order number one"+placed)})
		in = append(in,
			boxCase{kind.name + ", with a longer line below", fmt.Sprintf(box, kind.src, "Order"+placed+"<br>Thank you for your order")},
			boxCase{kind.name + ", with room of its own", fmt.Sprintf(box, kind.src+";padding-right:90px", "Order"+placed)},
		)
	}
	out = append(out, boxCase{"a float with text on the right", fmt.Sprintf(box, "float:left;text-align:right", "Order"+placed+"<br>Thank you for your order")})
	const cell = `<table cellpadding="0"><tr><td style="overflow:hidden;position:relative;font:16px/20px Arial"%s>Order` + placed + `</td></tr></table>`
	out = append(out, boxCase{"a table cell", fmt.Sprintf(cell, "")})
	in = append(in,
		boxCase{"a table cell with a width", fmt.Sprintf(cell, ` width="200"`)},
		boxCase{"a block", fmt.Sprintf(box, "", "Order number one"+placed)},
		boxCase{"a float with a width", fmt.Sprintf(box, "float:left;width:300px", "Order number one"+placed)},
	)
	checkBoxes(t, false, out)
	checkBoxes(t, true, in)
}

// How wide a table without a width is says nothing about how high its lines are.
func TestHTMLCountsTheLinesOfATableWithoutAWidth(t *testing.T) {
	table := `<table cellpadding="0" cellspacing="0"><caption>Orders</caption>` +
		`<tr><td>desk</td></tr><tr><td>lamp</td></tr><tr><td>chair</td></tr><tr><td>shelf</td></tr>` +
		`<tr><td>table</td></tr><tr><td>stool</td></tr></table>`
	got, removed := HTML(`<div style="overflow:hidden;height:100px">` + table + `</div>`)
	if want := "Orders\ndesk\nlamp\nchair\nshelf\ntable"; got != want || !removed {
		t.Errorf("got %q removed=%v, want %q and removed", got, removed, want)
	}
}
