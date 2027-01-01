// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// Text beside a box that floats starts where that box starts, and text that goes below the
// box starts where it ends.
func TestHTMLKeepsTextBesideAFloat(t *testing.T) {
	const box = `<div style="overflow:hidden;width:600px;height:100px">`
	checkBoxes(t, true, []boxCase{
		{"floating image", box + `<img style="float:left;width:200px;height:300px">MARKER</div>`},
		{"image with align", box + `<img align="right" width="200" height="300"><p>MARKER</p></div>`},
		{"floating box", box + `<div style="float:left;width:200px;height:300px"></div><p>MARKER</p></div>`},
		{"table with align", box + `<table align="left" width="200" height="300"><tr><td>some words</td></tr></table><p>MARKER</p></div>`},
		{"image on both sides", box + `<img align="left" width="150" height="300"><img align="right" width="150" height="300">MARKER</div>`},
		{"heading and text", box + `<img align="left" width="200" height="90"><h1 style="margin:0">Hi</h1><p style="margin:0">MARKER</p></div>`},
		{"box of its own", box + `<img align="left" width="200" height="300"><div style="overflow:hidden">MARKER</div></div>`},
		{"table with a width", box + `<img align="left" width="200" height="300"><table width="300"><tr><td>MARKER</td></tr></table></div>`},
		{"table without a width", box + `<img align="left" width="200" height="300"><table><tr><td>MARKER</td></tr></table></div>`},
		{"two boxes in a row", box + `<div style="float:left;width:300px;height:90px">Hi</div><div style="float:left;width:300px">MARKER</div></div>`},
		{"box without a width in a row", box + `<div style="float:left;height:90px">some words</div><div style="float:right">MARKER</div></div>`},
		{"image that is not shown", box + `<img align="left" width="200" height="300" style="opacity:0">MARKER</div>`},
		{"below a small image", box + `<img align="left" width="600" height="60"><p style="margin:0">MARKER</p></div>`},
		{"below, after a clear", box + `<img align="left" width="200" height="60"><div style="clear:both">MARKER</div></div>`},
		{"clear of the other side", box + `<img align="left" width="200" height="300"><div style="clear:right">MARKER</div></div>`},
		{"break with a clear", box + `<img align="left" width="200" height="60"><br clear="all">MARKER</div>`},
		{"break beside it", box + `<img align="right" width="200" height="300"><br>MARKER</div>`},
	})
}

// A word stays beside a picture or a box when it has room there, also when the room is small.
func TestHTMLKeepsAWordThatFitsBesideAFloat(t *testing.T) {
	const box = `<div style="overflow:hidden;width:240px;height:100px;font:16px Arial">`
	const picture = `<img align="left" width="160" height="200">`
	checkBoxes(t, true, []boxCase{
		{"picture", box + picture + `MARKER</div>`},
		{"picture on the right", box + `<img align="right" width="160" height="200">MARKER</div>`},
		{"picture with a margin", box + `<img style="float:left;width:150px;height:200px;margin-right:10px"><p style="margin:0">MARKER</p></div>`},
		{"box", box + `<div style="float:left;width:160px;height:200px"></div>MARKER</div>`},
		{"heading", box + picture + `<h3 style="margin:0">Hello</h3>MARKER</div>`},
		{"words before it", box + picture + `Thank you MARKER</div>`},
		{"German", box + picture + `Rechnung für MARKER</div>`},
		{"Danish", box + picture + `Din pakke MARKER</div>`},
	})
}

// A word can be wider than the room beside a box only when its letters are wide.
func TestMostWidth(t *testing.T) {
	width := func(word string) (w, most float64) {
		for _, r := range word {
			w += runeWidth(r)
			most += mostWidth(r, runeWidth(r))
		}
		return w, most
	}
	for _, word := range []string{"Thanks", "Lieferung", "pakken", "order-2041"} {
		if w, most := width(word); most != w {
			t.Errorf("%s can be %v wide, want %v", word, most, w)
		}
	}
	// What the word takes in Arial, times the font size.
	for word, real := range map[string]float64{"mmm": 2.49, "www": 2.16, "WM": 1.77, "мир": 1.8, "你好": 2} {
		if w, most := width(word); most <= w || most < real {
			t.Errorf("%s can be %v wide, want %v or more", word, most, real)
		}
	}
}

// A box beside a floating image is as wide as the room beside it, and so is what is in it.
func TestHTMLKeepsTextInAColumnBesideAFloat(t *testing.T) {
	const box = `<div style="max-width:600px;overflow:hidden"><img align="left" width="200" height="200">`
	const words = "some words some words some words MARKER"
	checkBoxes(t, true, []boxCase{
		{"text", box + `<div style="overflow:hidden">` + words + `</div></div>`},
		{"text at the end", box + `<div style="overflow:hidden"><p style="text-align:right">MARKER</p></div></div>`},
		{"text in the middle", box + `<div style="overflow:hidden;text-align:center"><p>MARKER</p></div></div>`},
		{"boxes in a row", box + `<div style="display:flex"><div style="width:50%">Hi</div><div style="width:50%">MARKER</div></div></div>`},
		{"box at the end of a row", box + `<div style="display:flex;justify-content:flex-end"><div>MARKER</div></div></div>`},
		{"cells", box + `<div style="overflow:hidden"><div style="display:grid"><div>` + words + `</div></div></div></div>`},
	})
}

// A box in a row is not as wide as the row, but text beside or below a float in it is shown.
func TestHTMLKeepsTextBesideAFloatInARow(t *testing.T) {
	const box = `<div style="overflow:hidden;max-width:600px;height:300px">`
	const img = `<img align="left" width="80" height="80" style="margin:0 12px 8px 0">`
	const words = "some words some words some words MARKER"
	checkBoxes(t, true, []boxCase{
		{"item", box + `<div style="display:flex"><div style="flex:1">` + img + words + `</div><div style="flex:1">` + words + `</div></div></div>`},
		{"next item", box + `<div style="display:flex"><div style="flex:1">` + img + `Hi</div><div style="flex:1">` + words + `</div></div></div>`},
		{"cells", box + `<table width="100%"><tr><td>` + img + words + `</td><td>` + words + `</td></tr></table></div>`},
		{"grid", box + `<div style="display:grid;grid-template-columns:1fr 1fr"><div>` + img + words + `</div><div>` + words + `</div></div></div>`},
		{"only cell", `<div style="overflow:hidden;max-width:600px;height:100px"><table width="100%"><tr>
<td><img align="left" width="200" height="200">` + words + `</td>
</tr></table></div>`},
		{"cell over two", `<div style="overflow:hidden;max-width:600px;height:150px"><table width="100%"><tr>
<td colspan="2"><img align="left" width="200" height="200">` + words + `</td></tr>
<tr><td>Hi</td><td>Hi</td></tr></table></div>`},
		{"box beside two", box + `<div style="float:left;width:100px;height:20px"></div><div style="float:left;clear:left;width:200px;height:250px"></div><div style="overflow:hidden">` + words + `</div></div>`},
	})
}

func TestHTMLKeepsTextAfterAFloatBelowOtherText(t *testing.T) {
	const end = `</div>`
	const box = `<div style="overflow:hidden;width:600px;height:160px">`
	const clearfix = `<style>.row::after{content:"";display:table;clear:both}</style>`
	checkBoxes(t, true, []boxCase{
		{"bare text after a clear", box + `Hi<img align="left" width="100" height="60"><div style="clear:both"></div>MARKER` + end},
		{"bare text after a box", box + `Hi<div style="float:left;width:300px;height:40px">some words</div><div style="clear:left">some words</div>MARKER` + end},
		{"image with a border", box + `<img align="left" width="200" height="300" style="border:4px solid #ddd">MARKER` + end},
		{"image with a border from an attribute", box + `<img align="left" width="200" height="300" border="2">MARKER` + end},
		{"image with space around it", box + `<img align="left" width="200" height="300" hspace="10" vspace="5">MARKER` + end},
		{"image with a width in percent", box + `<img align="left" width="40%" height="300">MARKER` + end},
		{"row that ends with a clear", clearfix + box + `<div class="row"><img align="left" width="200" height="60">Hi</div>MARKER` + end},
		{"link with space around it", box + `<img align="left" width="200" height="300"><a style="padding:0 20px">MARKER</a>` + end},
	})
}

// Each row of a list of comments starts below the picture of the row above it.
func TestHTMLKeepsAListOfComments(t *testing.T) {
	const css = `<style>.cf:after{content:"";display:table;clear:both}</style>`
	for _, size := range []string{"48", "64"} {
		row := func(name, text string) string {
			return `<div class="cf"><img src="https://example.com/` + name + `.png" width="` + size + `" height="` + size +
				`" style="float:left;margin-right:12px"><div style="overflow:hidden">` + name + `<br>` + text + `</div></div>`
		}
		src := css + `<div style="overflow:hidden;border-radius:8px;max-width:600px">` + row("Anna", "Thanks for the notes") +
			row("Peter", "See you on Monday") + row("Maria", "I will bring the plans") + row("Jens", "Great") + `</div>`
		const want = "Anna\nThanks for the notes\nPeter\nSee you on Monday\nMaria\nI will bring the plans\nJens\nGreat"
		if text, removed := HTML(src); text != want || removed {
			t.Errorf("pictures of %s px: HTML = %q, %v; want %q, false", size, text, removed, want)
		}
	}
}

// A thin border around a link or a label takes next to no room from the line.
func TestHTMLKeepsAWordWithABorderBesideAFloat(t *testing.T) {
	const box = `<div style="overflow:hidden;width:300px;height:100px"><img align="left" width="150" height="400">`
	checkBoxes(t, true, []boxCase{
		{"link", box + `<a style="border:1px solid #ccc;padding:2px 6px">MARKER</a></div>`},
		{"label", box + `New <span style="border:2px solid red">MARKER</span></div>`},
		{"line at the side", box + `<span style="border-left:3px solid #ccc;padding-left:8px">MARKER</span></div>`},
		{"line below it", box + `<a style="border-bottom:1px dotted #333">MARKER</a></div>`},
		{"words after it", box + `<b style="border:3px solid #ccc">New</b> some MARKER</div>`},
	})
}

// A browser can count a box as if it had nothing in it.
func TestHTMLKeepsTextAfterABoxThatCountsAsEmpty(t *testing.T) {
	const box = `<div style="overflow:hidden;height:100px">`
	const end = `<p style="margin:0">MARKER</p></div>`
	checkBoxes(t, true, []boxCase{
		{"content-visibility", box + `<div style="content-visibility:hidden">` + lines(20) + `</div>` + end},
		{"contain size", box + `<div style="contain:size;opacity:0">` + lines(20) + `</div>` + end},
		{"contain strict", box + `<div style="contain:strict">` + lines(20) + `</div>` + end},
		{"zoom", box + `<div style="zoom:0.01">` + lines(20) + `</div>` + end},
		{"zoom in percent", box + `<div style="zoom:1%"><div style="height:800px">some words</div></div>` + end},
		{"some lines of a text", box + `<div style="opacity:0;display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2">` + manyWords(60) + `</div>` + end},
		{"cell beside it", box + `<div style="display:flex"><div style="opacity:0;width:200px;height:300px"></div><div style="width:200px">MARKER</div></div></div>`},
	})
}

func manyWords(n int) string { return strings.Repeat("some words ", n/2) }

// A place that can be a known number of px higher is still a known place, until a length that
// is not known at all is added to it.
func TestRatesKeepHowFarOffAPlaceIs(t *testing.T) {
	r := less(40).plus(less(20))
	if r.unknown() {
		t.Errorf("%v counts as not known", r)
	}
	if px := (*window)(nil).dip(r); px != 60 {
		t.Errorf("the place can be %v px higher, want 60", px)
	}
	if px := (*window)(nil).dip(r.times(0.5, 0.5)); px != 30 {
		t.Errorf("half of it can be %v px higher, want 30", px)
	}
	if r = r.plus(unknownRates); !r.unknown() || !r.times(1e-9, 1e-9).unknown() {
		t.Errorf("%v counts as known", r)
	}
	if px := (*window)(nil).dip(r); px != infinite {
		t.Errorf("the place can be %v px higher, want any number", px)
	}
}

func TestHTMLNoWrapRunBesideAFloat(t *testing.T) {
	t.Run("nowrap span moves below float and is kept", func(t *testing.T) {
		src := `<div style="overflow:hidden;width:420px;height:100px;font:16px/20px Arial">` +
			`<div style="float:left;width:380px;height:20px"></div>` +
			`<span style="white-space:nowrap">alpha beta gamma</span></div>`
		got, removed := HTML(src)
		if got != "alpha beta gamma" || removed {
			t.Errorf("HTML = %q, %v; want %q, false", got, removed, "alpha beta gamma")
		}
	})
	t.Run("nobr moves below float and is kept", func(t *testing.T) {
		src := `<div style="overflow:hidden;width:420px;height:100px;font:16px/20px Arial">` +
			`<div style="float:left;width:380px;height:20px"></div>` +
			`<nobr>alpha beta gamma</nobr></div>`
		got, removed := HTML(src)
		if got != "alpha beta gamma" || removed {
			t.Errorf("HTML = %q, %v; want %q, false", got, removed, "alpha beta gamma")
		}
	})
	t.Run("pre span moves below float and is kept", func(t *testing.T) {
		src := `<div style="overflow:hidden;width:420px;height:100px;font:16px/20px Arial">` +
			`<div style="float:left;width:380px;height:20px"></div>` +
			`<span style="white-space:pre">alpha beta gamma</span></div>`
		got, removed := HTML(src)
		if got != "alpha beta gamma" || removed {
			t.Errorf("HTML = %q, %v; want %q, false", got, removed, "alpha beta gamma")
		}
	})
	t.Run("nowrap span inside short box is dropped", func(t *testing.T) {
		src := `<div style="overflow:hidden;width:420px;height:20px;font:16px/20px Arial">` +
			`<div style="float:left;width:380px;height:20px"></div>` +
			`<span style="white-space:nowrap">alpha beta gamma</span></div>`
		got, removed := HTML(src)
		if got != "" || !removed {
			t.Errorf("HTML = %q, %v; want %q, true", got, removed, "")
		}
	})
	t.Run("nowrap div keeps start beside float and drops end", func(t *testing.T) {
		src := `<div style="overflow:hidden;width:420px;height:100px;font:16px/20px Arial">` +
			`<div style="white-space:nowrap">` +
			`<div style="float:left;width:200px;height:20px"></div>` +
			`alpha beta gamma delta epsilon zeta eta theta</div></div>`
		got, removed := HTML(src)
		if !strings.Contains(got, "alpha") || strings.Contains(got, "theta") || !removed {
			t.Errorf("HTML = %q, %v; want alpha kept, theta dropped, removed true", got, removed)
		}
	})
	t.Run("nbsp run moves below float and is kept", func(t *testing.T) {
		for _, font := range []string{"16px/20px Arial", "16px/20px Lato,sans-serif"} {
			src := `<div style="overflow:hidden;width:420px;height:100px;font:` + font + `">` +
				`<div style="float:left;width:380px;height:20px"></div>` +
				`alpha&nbsp;beta&nbsp;gamma&nbsp;delta&nbsp;epsilon</div>`
			got, removed := HTML(src)
			if got != "alpha beta gamma delta epsilon" || removed {
				t.Errorf("font %s: HTML = %q, %v; want %q, false", font, got, removed, "alpha beta gamma delta epsilon")
			}
		}
	})
	t.Run("long nowrap run wider than box drops end with flag", func(t *testing.T) {
		src := `<div style="overflow:hidden;width:420px;height:100px;font:16px/20px Arial">` +
			`<div style="float:left;width:380px;height:20px"></div>` +
			`<span style="white-space:nowrap">one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen</span></div>`
		got, removed := HTML(src)
		if !strings.Contains(got, "one") || strings.Contains(got, "fifteen") || !removed {
			t.Errorf("HTML = %q, %v; want one kept, fifteen dropped, removed true", got, removed)
		}
	})
}

func TestHTMLWideFloatAspectRatioAndEmptyTable(t *testing.T) {
	t.Run("wide floating replaced boxes in nowrap box drop text", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			el   string
		}{
			{"img", `<img style="float:left;width:900px;height:40px">`},
			{"svg", `<svg style="float:left;width:900px;height:40px"></svg>`},
			{"video", `<video style="float:left;width:900px;height:40px"></video>`},
			{"object", `<object style="float:left;width:900px;height:40px"></object>`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				src := `<div style="overflow:hidden;width:600px;white-space:nowrap;font:16px/20px Arial">` + tc.el + `hidden text</div>`
				got, removed := HTML(src)
				if got != "" || !removed {
					t.Errorf("HTML = %q, %v; want empty, true", got, removed)
				}
			})
		}
	})
	t.Run("controls for wide float in nowrap box", func(t *testing.T) {
		cases := []struct {
			name string
			src  string
		}{
			{"float that fits", `<div style="overflow:hidden;width:600px;white-space:nowrap;font:16px/20px Arial"><img style="float:left;width:200px;height:40px">visible</div>`},
			{"wrapping block", `<div style="overflow:hidden;width:600px;font:16px/20px Arial"><img style="float:left;width:900px;height:40px">visible</div>`},
			{"nowrap only on span", `<div style="overflow:hidden;width:600px;font:16px/20px Arial"><img style="float:left;width:900px;height:40px"><span style="white-space:nowrap">visible</span></div>`},
			{"float on right", `<div style="overflow:hidden;width:600px;white-space:nowrap;font:16px/20px Arial"><img style="float:right;width:900px;height:40px">visible</div>`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, removed := HTML(tc.src)
				if got != "visible" || removed {
					t.Errorf("HTML = %q, %v; want %q, false", got, removed, "visible")
				}
			})
		}
	})
	t.Run("image with height and aspect-ratio", func(t *testing.T) {
		wide := `<div style="overflow:hidden;width:600px;white-space:nowrap;font:16px/20px Arial"><img style="float:left;height:40px;aspect-ratio:20">hidden</div>`
		if got, removed := HTML(wide); got != "" || !removed {
			t.Errorf("wide aspect-ratio: HTML = %q, %v; want empty, true", got, removed)
		}
		fits := `<div style="overflow:hidden;width:600px;white-space:nowrap;font:16px/20px Arial"><img style="float:left;height:40px;aspect-ratio:5">visible</div>`
		if got, removed := HTML(fits); got != "visible" || removed {
			t.Errorf("fitting aspect-ratio: HTML = %q, %v; want %q, false", got, removed, "visible")
		}
	})
	t.Run("display table overflow hidden with only out-of-flow content", func(t *testing.T) {
		abs := `<div style="display:table;overflow:hidden;position:relative;height:40px"><div style="position:absolute">hidden</div></div>`
		if got, removed := HTML(abs); got != "" || !removed {
			t.Errorf("absolute only: HTML = %q, %v; want empty, true", got, removed)
		}
		fixed := `<div style="display:table;overflow:hidden;transform:translate(0);height:40px"><div style="position:fixed">hidden</div></div>`
		if got, removed := HTML(fixed); got != "" || !removed {
			t.Errorf("fixed only: HTML = %q, %v; want empty, true", got, removed)
		}
		padded := `<div style="display:table;overflow:hidden;position:relative;padding:0 20px;height:40px"><div style="position:absolute;left:0">hi and much longer hidden text</div></div>`
		if got, removed := HTML(padded); !strings.Contains(got, "hi") || strings.Contains(got, "hidden") || !removed {
			t.Errorf("padded: HTML = %q, %v; want hi kept, hidden dropped, removed true", got, removed)
		}
		inFlow := `<div style="display:table;overflow:hidden;position:relative">visible text</div>`
		if got, removed := HTML(inFlow); got != "visible text" || removed {
			t.Errorf("in-flow text: HTML = %q, %v; want %q, false", got, removed, "visible text")
		}
	})
}

func TestHTMLInlineBlockInNoWrapBesideFloat(t *testing.T) {
	t.Run("drops inline-block pushed past edge in nowrap line beside float", func(t *testing.T) {
		src := `<div style="overflow:hidden;width:300px;height:100px;font:14px/20px Arial">` +
			`<div style="white-space:nowrap">` +
			`<div style="float:left;width:40px;height:20px"></div>` +
			`<img style="width:280px;height:10px"> ` +
			`<span style="display:inline-block">after two words</span></div></div>`
		got, removed := HTML(src)
		if got != "" || !removed {
			t.Errorf("HTML = %q, %v; want empty, true", got, removed)
		}
	})
	t.Run("controls", func(t *testing.T) {
		cases := []struct {
			name string
			src  string
			want string
			rem  bool
		}{
			{
				name: "without nowrap goes to the next line",
				src: `<div style="overflow:hidden;width:300px;height:100px;font:14px/20px Arial">` +
					`<div><div style="float:left;width:40px;height:20px"></div>` +
					`<img style="width:280px;height:10px"> ` +
					`<span style="display:inline-block">after two words</span></div></div>`,
				want: "after two words",
				rem:  false,
			},
			{
				name: "without float fits first word",
				src: `<div style="overflow:hidden;width:300px;height:100px;font:14px/20px Arial">` +
					`<div style="white-space:nowrap">` +
					`<img style="width:280px;height:10px"> ` +
					`<span style="display:inline-block">after two words</span></div></div>`,
				want: "after",
				rem:  true,
			},
			{
				name: "float on the right keeps first word",
				src: `<div style="overflow:hidden;width:300px;height:100px;font:14px/20px Arial">` +
					`<div style="white-space:nowrap">` +
					`<div style="float:right;width:40px;height:20px"></div>` +
					`<img style="width:280px;height:10px"> ` +
					`<span style="display:inline-block">after two words</span></div></div>`,
				want: "after",
				rem:  true,
			},
			{
				name: "box that fits beside float",
				src: `<div style="overflow:hidden;width:300px;height:100px;font:14px/20px Arial">` +
					`<div style="white-space:nowrap">` +
					`<div style="float:left;width:40px;height:20px"></div>` +
					`<img style="width:80px;height:10px"> ` +
					`<span style="display:inline-block">after two words</span></div></div>`,
				want: "after two words",
				rem:  false,
			},
			{
				name: "br before the box starts new line",
				src: `<div style="overflow:hidden;width:300px;height:100px;font:14px/20px Arial">` +
					`<div style="white-space:nowrap">` +
					`<div style="float:left;width:40px;height:20px"></div>` +
					`<img style="width:280px;height:10px"><br>` +
					`<span style="display:inline-block">after two words</span></div></div>`,
				want: "after two words",
				rem:  false,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, removed := HTML(tc.src)
				if got != tc.want || removed != tc.rem {
					t.Errorf("HTML = %q, %v; want %q, %v", got, removed, tc.want, tc.rem)
				}
			})
		}
	})
}

func TestHTMLRightFloatOverhang(t *testing.T) {
	const words = "first second third fourth fifth sixth seventh eighth"
	for _, dir := range []string{"ltr", "rtl"} {
		t.Run(dir, func(t *testing.T) {
			box := `<div dir="` + dir + `" style="overflow:hidden;width:300px;height:120px;font:16px/20px Arial">`
			t.Run("explicit width", func(t *testing.T) {
				if got, rem := HTML(box + `<div style="float:right;width:240px">` + words + `</div></div>`); got != words || rem {
					t.Errorf("fits: HTML = %q, %v; want all kept, false", got, rem)
				}
				if got, rem := HTML(box + `<div style="float:right;width:360px;white-space:nowrap">` + words + `</div></div>`); strings.Contains(got, "first") || !rem {
					t.Errorf("slightly wider: HTML = %q, %v; want first dropped, removed true", got, rem)
				}
				if got, rem := HTML(box + `<div style="float:right;width:600px;white-space:nowrap">` + words + `</div></div>`); strings.Contains(got, "first") || !rem {
					t.Errorf("much wider: HTML = %q, %v; want first dropped, removed true", got, rem)
				}
			})
			t.Run("percent min-width", func(t *testing.T) {
				if got, rem := HTML(box + `<div style="float:right;min-width:80%">` + words + `</div></div>`); got != words || rem {
					t.Errorf("fits: HTML = %q, %v; want all kept, false", got, rem)
				}
				if got, rem := HTML(box + `<div style="float:right;min-width:120%;white-space:nowrap">` + words + `</div></div>`); strings.Contains(got, "first") || !rem {
					t.Errorf("slightly wider: HTML = %q, %v; want first dropped, removed true", got, rem)
				}
				if got, rem := HTML(box + `<div style="float:right;min-width:150%;white-space:nowrap">` + words + `</div></div>`); strings.Contains(got, "first") || !rem {
					t.Errorf("much wider: HTML = %q, %v; want first dropped, removed true", got, rem)
				}
			})
			t.Run("fixed table without width and min-width", func(t *testing.T) {
				if got, rem := HTML(box + `<table style="float:right;table-layout:fixed;min-width:240px"><tr><td>ok</td></tr></table></div>`); got != "ok" || rem {
					t.Errorf("fits: HTML = %q, %v; want ok, false", got, rem)
				}
				if got, rem := HTML(box + `<table style="float:right;table-layout:fixed;min-width:360px"><tr><td>first word ok</td></tr></table></div>`); strings.Contains(got, "first") || !rem {
					t.Errorf("slightly wider: HTML = %q, %v; want first dropped, removed true", got, rem)
				}
				if got, rem := HTML(box + `<table style="float:right;table-layout:fixed;min-width:600px"><tr><td>first word ok</td></tr></table></div>`); strings.Contains(got, "first") || !rem {
					t.Errorf("much wider: HTML = %q, %v; want first dropped, removed true", got, rem)
				}
			})
			t.Run("fieldset min-width", func(t *testing.T) {
				if got, rem := HTML(box + `<fieldset style="float:right;min-width:240px;margin:0;padding:0;border:0">ok</fieldset></div>`); got != "ok" || rem {
					t.Errorf("fits: HTML = %q, %v; want ok, false", got, rem)
				}
				if got, rem := HTML(box + `<fieldset style="float:right;min-width:360px;margin:0;padding:0;border:0">first word ok</fieldset></div>`); strings.Contains(got, "first") || !rem {
					t.Errorf("slightly wider: HTML = %q, %v; want first dropped, removed true", got, rem)
				}
				if got, rem := HTML(box + `<fieldset style="float:right;min-width:600px;margin:0;padding:0;border:0">first word ok</fieldset></div>`); strings.Contains(got, "first") || !rem {
					t.Errorf("much wider: HTML = %q, %v; want first dropped, removed true", got, rem)
				}
			})
			t.Run("cell max-width limits room", func(t *testing.T) {
				tbl := box + `<table width="400" cellpadding="0" cellspacing="0"><tr><td style="max-width:200px">` +
					`<div style="float:right;width:300px;white-space:nowrap">first hidden tail</div></td></tr></table></div>`
				if got, rem := HTML(tbl); strings.Contains(got, "first") || !rem {
					t.Errorf("HTML = %q, %v; want first dropped, removed true", got, rem)
				}
			})
			t.Run("absolute child shifts with overhanging right float", func(t *testing.T) {
				src := box + `<div style="float:right;position:relative;width:500px;height:60px">` +
					`<div style="position:absolute;left:0;top:0">hidden</div>` +
					`<div style="position:absolute;left:300px;top:0;width:100px">kept</div></div></div>`
				if got, rem := HTML(src); strings.Contains(got, "hidden") || !strings.Contains(got, "kept") || !rem {
					t.Errorf("HTML = %q, %v; want hidden dropped, kept shown, removed true", got, rem)
				}
			})
		})
	}
	t.Run("logical float directions", func(t *testing.T) {
		const long = "start two three four five six seven eight nine ten eleven twelve end"
		ltrEnd := `<div dir="ltr" style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial"><div style="float:inline-end;width:500px;white-space:nowrap">` + long + `</div></div>`
		if got, rem := HTML(ltrEnd); strings.Contains(got, "start") || !rem {
			t.Errorf("ltr inline-end: HTML = %q, %v; want start dropped, removed true", got, rem)
		}
		rtlStart := `<div dir="rtl" style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial"><div style="float:inline-start;width:500px;white-space:nowrap">` + long + `</div></div>`
		if got, rem := HTML(rtlStart); strings.Contains(got, "start") || !rem {
			t.Errorf("rtl inline-start: HTML = %q, %v; want start dropped, removed true", got, rem)
		}
		ltrStart := `<div dir="ltr" style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial"><div style="float:inline-start;width:500px;white-space:nowrap">` + long + `</div></div>`
		if got, rem := HTML(ltrStart); !strings.Contains(got, "start") || strings.Contains(got, "end") || !rem {
			t.Errorf("ltr inline-start: HTML = %q, %v; want start kept, end dropped, removed true", got, rem)
		}
		rtlEnd := `<div dir="rtl" style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial"><div style="float:inline-end;width:500px;white-space:nowrap;direction:ltr">` + long + `</div></div>`
		if got, rem := HTML(rtlEnd); !strings.Contains(got, "start") || strings.Contains(got, "end") || !rem {
			t.Errorf("rtl inline-end: HTML = %q, %v; want start kept, end dropped, removed true", got, rem)
		}
	})
	t.Run("unknown float or direction keeps only text visible both ways", func(t *testing.T) {
		line := strings.Repeat("a ", 21) + "mid " + strings.Repeat("z ", 20)
		varFloat := `<div style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial"><div style="float:var(--side);width:500px;white-space:nowrap">` + line + `</div></div>`
		got, rem := HTML(varFloat)
		if !rem || !strings.Contains(got, "mid") || strings.Count(got, "a") >= 10 || strings.Count(got, "z") >= 10 {
			t.Errorf("var float: HTML = %q, %v; want mid kept and both edges dropped, removed true", got, rem)
		}
		autoDir := `<div dir="auto" style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial">ש<div style="float:inline-end;width:500px;white-space:nowrap">` + line + `</div></div>`
		if got, rem := HTML(autoDir); !rem || strings.Contains(got, "mid") || strings.Contains(got, "z") || strings.Contains(got, "a") {
			t.Errorf("unknown dir: HTML = %q, %v; want uncertain float text dropped, removed true", got, rem)
		}
		fits := `<div style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial"><div style="float:var(--side);width:200px">visible</div></div>`
		if got, rem := HTML(fits); got != "visible" || rem {
			t.Errorf("var float that fits: HTML = %q, %v; want visible, false", got, rem)
		}
	})
	t.Run("overflow modes for overhanging right float", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			style string
			dir   string
			drop  bool
		}{
			{"ltr overflow auto clips left", "overflow:auto", "ltr", true},
			{"ltr overflow-x auto clips left", "overflow-x:auto", "ltr", true},
			{"ltr overflow-x scroll clips left", "overflow-x:scroll", "ltr", true},
			{"ltr overflow-y hidden clips left", "overflow-y:hidden", "ltr", true},
			{"ltr overflow-x clip clips left", "overflow-x:clip", "ltr", true},
			{"ltr overflow-y clip does not clip x", "overflow-y:clip", "ltr", false},
			{"rtl overflow-x hidden clips left", "text-align:left;overflow-x:hidden", "rtl", true},
			{"rtl overflow-x hidden keeps the right end", "overflow-x:hidden", "rtl", false},
			{"rtl overflow-x clip clips left", "text-align:left;overflow-x:clip", "rtl", true},
			{"rtl overflow-x clip keeps the right end", "overflow-x:clip", "rtl", false},
			{"rtl overflow auto allows left scroll", "overflow:auto", "rtl", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				src := `<div dir="` + tc.dir + `" style="` + tc.style + `;width:300px;height:120px;font:16px/20px Arial">` +
					`<div style="float:right;width:500px;white-space:nowrap">first word ok</div></div>`
				got, rem := HTML(src)
				if tc.drop && (strings.Contains(got, "first") || !rem) {
					t.Errorf("HTML = %q, %v; want first dropped, removed true", got, rem)
				}
				if !tc.drop && (got != "first word ok" || rem) {
					t.Errorf("HTML = %q, %v; want all kept, false", got, rem)
				}
			})
		}
	})
}

// A price whose spaces join it goes below a picture at the side when it has no room beside it.
func TestHTMLPlacesAPriceBelowAPictureAtTheSide(t *testing.T) {
	picture := func(side, width string) string {
		return `<img src="a.png" width="` + width + `" height="40" align="` + side + `">`
	}
	box := func(height string) string { return letters + "width:200px;height:" + height }
	const price = "12\u202F299\u202FMARKER"
	checkBoxes(t, true, []boxCase{
		{"picture on the left", card(box("auto"), picture("left", "180")+price)},
		{"picture on the right", card(box("auto"), picture("right", "180")+price)},
		{"figure spaces", card(box("auto"), picture("left", "180")+"12\u2007299\u2007MARKER")},
		{"bold price", card(box("auto"), picture("left", "180")+"<b>"+price+"</b>")},
		{"words before it", card(box("auto"), picture("left", "140")+"Lamp "+price)},
		{"price at the end of the box", card(box("64px"), picture("left", "180")+price)},
		{"price beside a small picture", card(box("24px"), picture("left", "40")+price)},
	})
	checkBoxes(t, false, []boxCase{
		{"box that ends at the picture", card(box("48px"), picture("left", "180")+price)},
		{"box that ends at the picture, words before it", card(box("48px"), picture("left", "140")+"Lamp "+price)},
		{"price wider than the box", card(box("auto"), picture("left", "180")+"12\u202F299\u202F000\u202F000\u202F000\u202F000\u202F000\u202F000\u202F000\u202F000\u202F000\u202FMARKER")},
		{"line below the price", card(box("72px"), picture("left", "180")+"12\u202F299\u202Fkr<br>MARKER")},
	})
}
