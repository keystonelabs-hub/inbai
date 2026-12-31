// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"fmt"
	"strings"
	"testing"
)

func TestUpperExpand(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"ß", "SS"},
		{"straße", "STRASSE"},
		{"ŉ", "\u02BCN"},
		{"ǰ", "J\u030C"},
		{"\uFB00", "FF"},
		{"\uFB01", "FI"},
		{"\uFB02", "FL"},
		{"\uFB03", "FFI"},
		{"\uFB04", "FFL"},
		{"\uFB05", "ST"},
		{"\uFB06", "ST"},
		{"hello", "HELLO"},
	}
	for _, tc := range cases {
		if got := upperExpand(tc.in); got != tc.want {
			t.Errorf("upperExpand(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAddedPseudoWidthsIn600pxBox(t *testing.T) {
	for _, tc := range []struct {
		width      string
		wantKept   bool
		wantRemove bool
	}{
		{"60px", true, false},
		{"110px", true, false},
		{"150px", true, false},
		{"200px", true, false},
		{"30%", true, false},
		{"50%", true, false},
		{"60%", true, false},
		{"100%", true, false},
	} {
		t.Run(tc.width, func(t *testing.T) {
			html := fmt.Sprintf(
				`<style>.lbl::before{content:"Label";display:inline-block;width:%s}</style>`+
					`<div style="overflow:hidden;width:600px;height:120px;font:16px/20px Arial">`+
					`<div class="lbl">MARKER</div></div>`,
				tc.width,
			)
			got, removed := HTML(html)
			has := strings.Contains(got, "MARKER")
			if has != tc.wantKept || removed != tc.wantRemove {
				t.Errorf("width %s: got %q removed=%v, want kept=%v removed=%v",
					tc.width, got, removed, tc.wantKept, tc.wantRemove)
			}
		})
	}

	t.Run("a box as wide as the element sends the text to the next line", func(t *testing.T) {
		low := `<style>.lbl::before{content:"Label";display:inline-block;width:100%}</style>` +
			`<div style="overflow:hidden;width:600px;height:20px;font:16px/20px Arial">` +
			`<div class="lbl">MARKER</div></div>`
		if got, removed := HTML(low); strings.Contains(got, "MARKER") || !removed {
			t.Errorf("got %q removed=%v, want MARKER dropped with removed=true", got, removed)
		}
	})

	t.Run("explicit width that the label fits has one line", func(t *testing.T) {
		one := `<style>.lbl::before{content:"Label";display:inline-block;width:110px}</style>` +
			`<div style="overflow:hidden;width:600px;height:25px;font:16px/20px Arial">` +
			`<div class="lbl">MARKER</div></div>`
		got, removed := HTML(one)
		if !strings.Contains(got, "MARKER") || removed {
			t.Errorf("label on one line: got %q removed=%v, want MARKER kept with removed=false", got, removed)
		}

		// With more words than fit in the width, the label has more lines and the text is beside the last.
		short := `<style>.lbl::before{content:"Label of an order";display:inline-block;width:50px}</style>` +
			`<div style="overflow:hidden;width:600px;height:25px;font:16px/20px Arial">` +
			`<div class="lbl">MARKER</div></div>`
		got, removed = HTML(short)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("short precaution box: got %q removed=%v, want MARKER dropped with removed=true", got, removed)
		}

		// With width:40px (<=48px), no extra line precaution is added.
		narrow := `<style>.lbl::before{content:"Lab";display:inline-block;width:40px}</style>` +
			`<div style="overflow:hidden;width:600px;height:25px;font:16px/20px Arial">` +
			`<div class="lbl">MARKER</div></div>`
		got, removed = HTML(narrow)
		if !strings.Contains(got, "MARKER") || removed {
			t.Errorf("<=48px box: got %q removed=%v, want MARKER kept with removed=false", got, removed)
		}
	})
}

func TestAddedPseudoLongLabels(t *testing.T) {
	t.Run("label over 24 chars that fits half room is kept", func(t *testing.T) {
		// 30 chars at 10px: 30 * 0.75 * 10 = 225px <= 300px (half of 600px).
		label := "reference-number-section-item:"
		html := fmt.Sprintf(
			`<style>.lbl::before{content:%q;font-size:10px;line-height:14px}</style>`+
				`<div style="overflow:hidden;width:600px;height:120px;font:16px/20px Arial">`+
				`<div class="lbl">MARKER</div></div>`,
			label,
		)
		got, removed := HTML(html)
		if !strings.Contains(got, "MARKER") || removed {
			t.Errorf("fitting 30-char label: got %q removed=%v, want MARKER kept with removed=false", got, removed)
		}
	})

	t.Run("label over 24 chars that pushes text past cut is dropped", func(t *testing.T) {
		label := "reference-number-section-item:"
		html := fmt.Sprintf(
			`<style>.lbl::before{content:%q;font-size:10px;line-height:14px}</style>`+
				`<div style="overflow:hidden;width:260px;height:20px;font:16px/20px Arial;white-space:nowrap">`+
				`<div class="lbl">MARKER</div></div>`,
			label,
		)
		got, removed := HTML(html)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("clipping 30-char label: got %q removed=%v, want MARKER dropped with removed=true", got, removed)
		}
	})

	t.Run("label wider than half room", func(t *testing.T) {
		for _, tc := range []struct {
			box  string
			kept bool
		}{
			{"width:600px;height:120px", true},
			{"width:440px;height:20px", false},
			{"width:440px;height:120px;white-space:nowrap", false},
		} {
			html := fmt.Sprintf(
				`<style>.lbl::before{content:%q}</style>`+
					`<div style="overflow:hidden;%s;font:16px/20px Arial">`+
					`<div class="lbl">MARKER</div></div>`,
				strings.Repeat("a", 50), tc.box,
			)
			got, removed := HTML(html)
			if strings.Contains(got, "MARKER") != tc.kept || removed == tc.kept {
				t.Errorf("wide label in %s: got %q removed=%v, want kept=%v", tc.box, got, removed, tc.kept)
			}
		}
	})

	t.Run("block label that does not wrap has one line", func(t *testing.T) {
		for _, tc := range []struct {
			height string
			kept   bool
		}{{"40px", true}, {"20px", false}} {
			html := `<style>.lbl::before{content:"Delivery address of the order";display:block}</style>` +
				`<div style="overflow:hidden;width:120px;height:` + tc.height + `;font:16px/20px Arial;white-space:nowrap">` +
				`<div class="lbl">MARKER</div></div>`
			got, removed := HTML(html)
			if strings.Contains(got, "MARKER") != tc.kept || removed == tc.kept {
				t.Errorf("height %s: got %q removed=%v, want kept=%v", tc.height, got, removed, tc.kept)
			}
		}
	})
}

func TestAddedPseudoSharpSUppercase(t *testing.T) {
	// 4 x 'ß' at 16px:
	// - without uppercase: 4 * 1.3 * 16 = 83.2px
	// - with uppercase ('SSSSSSSS'): 8 * 0.9 * 16 = 115.2px
	// In a 120px nowrap box, END starts past the edge when the label is in capitals.
	plain := `<style>.s::before{content:"ßßßß"}</style>` +
		`<div style="overflow:hidden;width:170px;height:40px;font:16px/20px Arial;white-space:nowrap">` +
		`<div class="s">hi ok END</div></div>`
	got, removed := HTML(plain)
	if !strings.Contains(got, "END") || removed {
		t.Errorf("plain ß: got %q removed=%v, want END kept with removed=false", got, removed)
	}

	upper := `<style>.s::before{content:"ßßßß";text-transform:uppercase}</style>` +
		`<div style="overflow:hidden;width:120px;height:40px;font:16px/20px Arial;white-space:nowrap">` +
		`<div class="s">hi ok END</div></div>`
	got, removed = HTML(upper)
	if strings.Contains(got, "END") || !removed {
		t.Errorf("uppercase ß: got %q removed=%v, want END dropped with removed=true", got, removed)
	}
}

func TestAddedPseudoZeroSizeAndControls(t *testing.T) {
	t.Run("font-size 0 and line-height 0 counts as zero size", func(t *testing.T) {
		html := `<style>.z::before{content:"Hidden Label Text";font-size:0;line-height:0}</style>` +
			`<div style="overflow:hidden;width:100px;height:22px;font:16px/20px Arial;white-space:nowrap">` +
			`<div class="z">MARKER</div></div>`
		got, removed := HTML(html)
		if !strings.Contains(got, "MARKER") || removed {
			t.Errorf("zero-size pseudo: got %q removed=%v, want MARKER kept with removed=false", got, removed)
		}
	})

	t.Run("font-size 0 with nonzero line-height still reserves height", func(t *testing.T) {
		html := `<style>.z::before{content:"x";font-size:0;line-height:40px}</style>` +
			`<div style="overflow:hidden;width:200px;height:25px;font:16px/20px Arial">` +
			`<div class="z">MARKER</div></div>`
		got, removed := HTML(html)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("font-size:0 line-height:40px: got %q removed=%v, want MARKER dropped with removed=true", got, removed)
		}
	})

	t.Run("line-height 0 with nonzero font-size still takes width", func(t *testing.T) {
		html := `<style>.z::before{content:"LABEL";font-size:16px;line-height:0}</style>` +
			`<div style="overflow:hidden;width:60px;height:22px;font:16px/20px Arial;white-space:nowrap">` +
			`<div class="z">hi MARKER</div></div>`
		got, removed := HTML(html)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("line-height:0 font-size:16px: got %q removed=%v, want MARKER dropped with removed=true", got, removed)
		}
	})

	t.Run("ordinary clearfix and label controls", func(t *testing.T) {
		cf := `<style>.cf::after{content:"";display:table;clear:both}</style>` +
			`<div style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial">` +
			`<div class="cf">Visible text</div></div>`
		got, removed := HTML(cf)
		if !strings.Contains(got, "Visible text") || removed {
			t.Errorf("clearfix control: got %q removed=%v, want kept without flag", got, removed)
		}

		lbl := `<style>.tag::before{content:"NEW: "}</style>` +
			`<div style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial">` +
			`<div class="tag">Order ready</div></div>`
		got, removed = HTML(lbl)
		if !strings.Contains(got, "Order ready") || removed {
			t.Errorf("label control: got %q removed=%v, want kept without flag", got, removed)
		}

		sh := newSheet()
		sh.parse(`.tag::before{content:"NEW: "}`, always, 0)
		if sh.reflows {
			t.Errorf("ordinary ::before label set sheet.reflows=true, want false")
		}
	})
}

func TestCounterWidthScanning(t *testing.T) {
	cases := []struct {
		name string
		css  string
		want int
	}{
		{"ordinary increment", `.n{counter-increment:item}`, 1},
		{"small reset", `.n{counter-reset:item 9}`, 1},
		{"four digits", `.n{counter-reset:item 1000}`, 4},
		{"max int32", `.n{counter-reset:item 2147483647}`, 10},
		{"negative four digits", `.n{counter-reset:item -9999}`, 5},
		{"var value", `.n{counter-reset:item var(--n)}`, 11},
		{"large increment step", `.n{counter-increment:item 500}`, 11},
		{"negative large increment step", `.n{counter-increment:item -100}`, 11},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sh := newSheet()
			sh.parse(tc.css, always, 0)
			if sh.counterWidth != tc.want {
				t.Errorf("%s: counterWidth=%d, want %d", tc.css, sh.counterWidth, tc.want)
			}
		})
	}
}

func TestAddedPseudoLargeCounters(t *testing.T) {
	// In a 300px nowrap box at 16px Arial (narrow runeWidth estimate):
	//   "alpha beta gamma delta epsilon END" is ~210px wide.
	//   3 digits (36px) + space (9.9px) + 210px = ~256px <= 300px (kept)
	//   4 digits (48px) + space (9.9px) + 210px = ~268px <= 300px (kept)
	//   5 digits (60px) + space (9.9px) + 210px = ~280px <= 300px (kept)
	//   10 digits (120px) + space (9.9px) + 210px = ~340px > 300px (dropped, removed=true)
	//   11 digits (132px) + space (9.9px) + 210px = ~352px > 300px (dropped, removed=true)
	cases := []struct {
		name       string
		decl       string
		inline     bool
		wantKept   bool
		wantRemove bool
	}{
		{"ordinary counter increment", `counter-increment:item`, false, true, false},
		{"small reset 9", `counter-reset:item 9`, false, true, false},
		{"reset 1000 fits", `counter-reset:item 1000`, false, true, false},
		{"reset 2147483647 pushes out", `counter-reset:item 2147483647`, false, false, true},
		{"inline reset 2147483647 pushes out", `counter-reset:item 2147483647`, true, false, true},
		{"negative -9999 fits at 5 chars", `counter-reset:item -9999`, false, true, false},
		{"var counter resets to 11", `counter-reset:item var(--n)`, false, false, true},
		{"large increment 500 resets to 11", `counter-increment:item 500`, false, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var html string
			if tc.inline {
				html = fmt.Sprintf(
					`<style>.n::before{content:counter(item) " "}</style>`+
						`<div style="overflow:hidden;width:300px;height:40px;font:16px/20px Arial;white-space:nowrap;%s">`+
						`<span class="n">alpha beta gamma delta epsilon END</span></div>`,
					tc.decl,
				)
			} else {
				html = fmt.Sprintf(
					`<style>.wrap{%s}.n::before{content:counter(item) " "}</style>`+
						`<div class="wrap" style="overflow:hidden;width:300px;height:40px;font:16px/20px Arial;white-space:nowrap">`+
						`<span class="n">alpha beta gamma delta epsilon END</span></div>`,
					tc.decl,
				)
			}
			got, removed := HTML(html)
			has := strings.Contains(got, "END")
			if has != tc.wantKept || removed != tc.wantRemove {
				t.Errorf("%s: got %q removed=%v, want kept=%v removed=%v",
					tc.name, got, removed, tc.wantKept, tc.wantRemove)
			}
		})
	}
}

// A style can add a box before or after what is in an element, and that box takes room too.
func TestHTMLLeavesOutTextAfterABoxAddedByAStyle(t *testing.T) {
	const (
		low  = `<div style="overflow:hidden;width:300px;height:40px">`
		card = `<div class="card" style="overflow:hidden;width:300px;height:40px">MARKER</div>`
		line = `<div class="card" style="overflow:hidden;width:300px;white-space:nowrap">MARKER</div>`
	)
	before := func(decls string) string { return `<style>.card::before{content:"";` + decls + `}</style>` }
	checkBoxes(t, false, []boxCase{
		{"a block with a height", before("display:block;height:60px") + card},
		{"a block with a least height", before("display:block;min-height:60px") + card},
		{"a table with a height", before("display:table;height:60px") + card},
		{"a block with a logical height", before("display:block;block-size:60px") + card},
		{"a block with padding", before("display:block;padding-top:60px") + card},
		{"a block with padding on all sides", before("display:block;padding:30px 0 30px") + card},
		{"a block with padding at the end", before("display:block;padding:0 0 60px") + card},
		{"a block that is pulled up after a line", `<style>.card::after{content:"";display:block;margin-top:-90px}</style><div style="overflow:hidden"><div class="card">one</div><div>MARKER</div></div>`},
		{"a block with a margin", before("display:block;margin-bottom:60px") + card},
		{"a block with a border", before("display:block;border-top:60px solid red") + card},
		{"a block that pulls up", before("display:block;margin-bottom:-60px") + card},
		{"a block with a border at the end", before("display:block;border-block-end:60px solid red") + card},
		{"a block with borders", before("display:block;border:60px solid red") + card},
		{"a block with a height in percent", before("display:block;height:100%") + card},
		{"a block with letters", `<style>.card::before{content:"New";display:block;font-size:60px}</style>` + card},
		{"a block with letters and a high line", `<style>.card::before{content:"New";display:block;line-height:60px}</style>` + card},
		{"a block with letters and many times the line", `<style>.card::before{content:"New";display:block;line-height:4}</style>` + card},
		{"a block with letters twice as high", `<style>.card::before{content:"New";display:block;font-size:30px}</style><div class="card" style="overflow:hidden;height:30px;font:16px/20px Arial">MARKER</div>`},
		{"a block with letters of a named size", `<style>.card::before{content:"New";display:block;font-size:xx-large}</style><div class="card" style="overflow:hidden;height:30px;font:16px/20px Arial">MARKER</div>`},
		{"high letters in the line", `<style>.card::before{content:"*";font-size:60px}</style>` + low + `<span class="card">one</span><div>MARKER</div></div>`},
		{"a block in an element with large letters", `<style>.card::before{content:"New";display:block}</style><div class="card" style="overflow:hidden;height:50px;font-size:60px;line-height:1">MARKER</div>`},
		{"a block with a picture", `<style>.card::before{content:url(photo.png);display:block}</style>` + card},
		{"a block with a text of its own", `<style>.card::before{content:attr(title);display:block}</style><div class="card" title="Our news for the month of May" style="overflow:hidden;width:300px;height:40px">MARKER</div>`},
		{"a float", before("float:left;width:290px;height:20px") + `<div class="card" style="overflow:hidden;width:300px;height:20px">MARKER</div>`},
		{"a narrow float with a height", before("float:left;width:9px;height:60px") + `<div class="card" style="overflow:hidden;width:300px;height:40px"><div style="clear:both">MARKER</div></div>`},
		{"a line of spaces", `<style>.card:before{content:" ";display:block;white-space:preserve nowrap}</style><div class="card" style="overflow:hidden;width:300px;height:20px;line-height:20px">MARKER</div>`},
		{"a line of spaces in an element that keeps them", `<style>.card:before{content:" ";display:block}</style><div class="card" style="overflow:hidden;width:300px;height:20px;line-height:20px;white-space-collapse:preserve">MARKER</div>`},
		{"a space that the text goes below", before("padding-left:290px") + `<div class="card" style="overflow:hidden;width:300px;height:20px">MARKER</div>`},
		{"a box beside a picture that the text goes below", before("display:inline-block;width:290px;height:10px") + `<div style="overflow:hidden;width:300px;height:60px;font:16px/20px Arial"><img width="80" height="50" style="float:left"><div class="card">New MARKER</div></div>`},
		{"a float on a line", before("float:left;width:300px;height:20px") + line},
		{"a box in the line", before("display:inline-block;width:300px") + line},
		{"padding in the line", before("padding-left:300px") + line},
		{"padding on both sides in the line", before("padding:0 150px") + line},
		{"a margin in the line", before("margin-right:300px") + line},
		{"a logical margin in the line", before("margin-inline:300px") + line},
		{"many letters in the line", `<style>.card::before{content:"Our news for the month of May: "}</style>` + line},
		{"a high box in the line", before("display:inline-block;height:60px") + low + `<span class="card">one</span><div>MARKER</div></div>`},
		{"after the text", `<style>.card::after{content:"";display:block;height:60px}</style>` + low + `<div class="card">one</div><div>MARKER</div></div>`},
		{"after a part of the line", `<style>.card::after{content:"";padding-left:300px}</style><div style="overflow:hidden;width:300px;white-space:nowrap"><b class="card">one</b> MARKER</div>`},
		{"a block in a part of the line", `<style>.card::before{content:"";display:block}</style>` + `<div style="overflow:hidden;width:300px;height:20px">one <span class="card">MARKER</span></div>`},
		{"set by two rules", `<style>p::before,.card::before{content:""}.card::before{display:block;height:60px}</style>` + card},
		{"put back in the text by a second rule", `<style>.card::before{content:"";position:absolute;display:block;height:60px}.card::before{position:static}</style>` + card},
		{"shown by a second rule", `<style>.card::before{content:"";display:none;height:60px}.card::before{display:block}</style>` + card},
		{"set in a nested rule", `<style>.card::before{content:"";@media screen{height:60px;display:block}}</style>` + card},
		{"with an escape in a name", before(`display:block;h\65ight:60px`) + card},
		{"set with an important height", before("display:block;height:60px !important") + card},
		{"a block that an animation makes higher", `<style>@keyframes open{from{height:60px}}</style>` + before("display:block;animation:open 1s") + card},
		{"an animation in another rule", `<style>@keyframes open{from{height:60px}}.card::before{animation:open 1s}</style>` + before("display:block") + card},
		{"a sign of a list with nothing after it", `<style>.card::before{content:"";display:list-item}</style><div class="card" style="overflow:hidden;width:300px;height:20px;line-height:20px">MARKER</div>`},
		{"letters in a line that goes down", `<style>.card::before{content:"New for May";display:block;writing-mode:vertical-rl}</style>` + card},
		{"a line break", `<style>.card::before{content:"\a\a\a";white-space:pre}</style>` + card},
		{"a line break in an element that keeps it", `<style>.card::before{content:"\a\a\a"}</style><div class="card" style="overflow:hidden;height:40px;white-space:pre">MARKER</div>`},
		{"spaces that stay", `<style>.card::before{content:"            ";white-space:pre;font-size:30px}</style><div class="card" style="overflow:hidden;width:100px;white-space:nowrap">MARKER</div>`},
		{"wide letters", `<style>.card::before{content:"WWWWWWWWWWWWWW"}</style><div class="card" style="overflow:hidden;width:240px;white-space:nowrap">MARKER</div>`},
		{"letters far apart", `<style>.card::before{content:"New";letter-spacing:99px}</style>` + line},
		{"letters far apart, from the element", `<style>.card::before{content:"New"}</style><div style="overflow:hidden;width:200px;white-space:nowrap"><b class="card" style="letter-spacing:99px"></b>MARKER</div>`},
		{"words far apart", `<style>.card::before{content:"a b";word-spacing:299px}</style>` + line},
		{"a first line that starts far in", `<style>.card::before{content:"x";display:inline-block;text-indent:299px}</style>` + line},
		{"a box that stands high in its line", `<style>.card::before{content:"";display:inline-block;height:9px;vertical-align:90px}</style>` + card},
		{"a larger box", before("display:block;height:9px;zoom:9") + card},
		{"a box with a shape", before("display:block;width:40px;aspect-ratio:1/9") + card},
		{"a grid with a high row", before("display:grid;grid-template-rows:60px") + card},
		{"a table with space in it", before("display:table;border-spacing:60px") + card},
		{"a narrow box with some words", `<style>.card::before{content:"Our news for May";display:block;width:1px}</style>` + card},
		{"an older name of a space", before("display:block;-webkit-padding-before:60px") + card},
		{"long quote marks", `<style>.card::before{content:open-quote}.card{quotes:"Our news for the month of May: " ""}</style>` + line},
		{"long quote marks of a quote", `<div style="overflow:hidden;width:300px;white-space:nowrap;quotes:'Our news for the whole month of May: ' ''"><q>MARKER</q></div>`},
		{"a number with a style of its own", `<style>@counter-style news{system:cyclic;symbols:"Our news for the month of May"}.card::before{content:counter(item,news)}</style>` + line},
		{"a long sign before a part of a list", `<style>li::marker{content:"Our news for the whole month of May: "}</style><ul style="overflow:hidden;width:300px;white-space:nowrap;list-style-position:inside"><li>MARKER</li></ul>`},
		{"a large sign before a part of a list", `<style>li::marker{font-size:200px}</style><ul style="overflow:hidden;width:300px;height:40px;list-style-position:inside"><li>MARKER</li></ul>`},
		{"a long sign from a list style", `<ul style="overflow:hidden;width:300px;white-space:nowrap;list-style:inside 'Our news for the whole month of May: '"><li>MARKER</li></ul>`},
	})
}

// A label with no space before it takes the last word with it to the next line.
func TestHTMLWarnsWhenALabelTakesTheLastWordDown(t *testing.T) {
	for _, row := range []struct {
		name, content string
		removed       bool
	}{
		{"a label that is too long for the line", `content:"New";padding-left:60px`, true},
		{"a label that is short", `content:"*"`, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			text, removed := HTML(`<style>.card::after{` + row.content + `}</style><div style="overflow:hidden;width:240px;height:22px;font:16px/20px Arial"><span class="card">one two three four MARKER</span></div>`)
			if removed != row.removed {
				t.Errorf("removed is %v for %q", removed, text)
			}
		})
	}
}

// Many newsletters add an empty box to end the floats above it, or a sign, or a layer that is
// drawn over a picture. None of them moves the text out of view.
func TestHTMLKeepsTextNextToASmallBoxAddedByAStyle(t *testing.T) {
	const (
		photo = `<img src="p.png" width="100" height="40" style="float:left">`
		card  = `<div class="card" style="overflow:hidden;width:300px;height:100px">` + photo + `<p>MARKER</p></div>`
		tight = `<div class="card" style="overflow:hidden;width:300px;height:20px;line-height:20px">MARKER</div>`
		inner = `<div style="overflow:hidden;width:300px;height:90px"><div class="card">` + photo + `one</div><p style="margin:0">MARKER</p></div>`
	)
	var cases []boxCase
	for _, row := range []struct{ name, decls string }{
		{"a table", `content:"";display:table`},
		{"a table with a space", `content:" ";display:table;clear:both`},
		{"a block with a dot", `content:".";display:block;height:0;clear:both;visibility:hidden`},
		{"a block without a line", `content:"\0020";display:block;clear:both;height:0;font-size:0;line-height:0`},
		{"a block with letters of no size", `content:".";display:block;clear:both;font-size:0;line-height:0`},
		{"a block with a usual size", `content:"";display:block;height:auto;min-height:initial;margin:auto;padding:unset;block-size:none`},
		{"a block with a width", `content:"";display:block;clear:both;width:100%;height:0`},
		{"a table with an important value", `content:""!important;display:table!important;clear:both!important`},
	} {
		sheet := `<style>.card::before,.card::after{` + row.decls + `}</style>`
		cases = append(cases, boxCase{row.name, sheet + card}, boxCase{row.name + ", then a line", sheet + inner})
		if row.name != "a block with a width" {
			cases = append(cases, boxCase{row.name + ", in a box as high as its line", sheet + tight})
		}
	}
	for _, row := range []struct{ name, decls string }{
		{"a sign", `content:"\2022";margin-right:6px`},
		{"a number", `content:counter(item) ". "`},
		{"a layer over the box", `content:"";position:absolute;top:0;left:0;width:100%;height:100%`},
		{"a box that is not shown", `content:"New";display:none;height:90px`},
		{"a float that is not shown", `content:"New";float:left;height:90px;display:none`},
		{"no content", `content:none;display:block;height:90px`},
		{"a small picture", `content:"";display:inline-block;width:16px;height:16px;margin-right:8px`},
		{"a small picture beside the text", `content:"";float:left;width:24px;height:24px;margin:0 8px 0 0;background:url(i.png) no-repeat`},
		{"a short label", `content:"New";display:inline-block;padding:2px 6px;letter-spacing:1px;text-transform:uppercase;border-radius:3px`},
		{"an animation of colors", `content:"";display:block;animation:glow 1s`},
		{"round corners", `content:"";display:block;border-top-left-radius:60px;border:1px solid red`},
		{"a thin line", `content:"";display:block;height:2px;margin:4px 0`},
	} {
		cases = append(cases, boxCase{row.name, `<style>.card::before{` + row.decls + `}</style>` + card})
	}
	cases = append(cases, []boxCase{
		{"a block without content", `<style>.card::before{display:block;height:90px}</style>` + card},
		{"a block with a most height", `<style>.card::before{content:"";display:block;height:90px;max-height:4px}</style>` + card},
		{"a sign with a space around it", `<style>.card::before{content:"\2022";padding:9px 4px}</style>` + tight},
		{"a high box in a box that cuts nothing off", `<style>.card::before{content:"";display:block;height:90px}</style><div class="card" style="height:40px">MARKER</div>`},
		{"a red sign before a part of a list", `<style>li::marker{color:red}</style><ul style="overflow:hidden;width:300px;height:40px"><li>MARKER</li></ul>`},
		{"short quote marks", `<div style="overflow:hidden;width:300px;height:40px;quotes:'\201c' '\201d'"><q>MARKER</q></div>`},
		{"a high box in another element", `<style>.photo::before{content:"";display:block;height:90px}</style>` + card},
		{"a high box after the text", `<style>.card::after{content:"";display:block;height:90px}</style>` + card},
		{"a space that goes away before a box as high as its line", `<style>.card:before{content:" ";display:block;white-space:nowrap}</style>` + tight},
		{"the size of the letters on a phone", `<style>*,*:before,*:after{-webkit-text-size-adjust:100%;box-sizing:border-box}.card:before{content:"\2022 "}</style>` + card},
		{"a table with a fixed layout", `<style>.card::before,.card::after{content:" ";display:table;table-layout:fixed}</style>` + card},
		{"a picture in place of letters", `<style>.icon::before{content:"";display:inline-block;width:16px;height:16px;text-indent:-9999px}</style>` +
			`<div style="overflow:hidden;width:300px"><p class="icon">MARKER</p></div>`},
	}...)
	for i := range cases {
		cases[i].src = `<style>@keyframes glow{from{color:red}}</style>` + cases[i].src
	}
	checkBoxes(t, true, cases)
}

// A style sheet can end right after an opening quote. The page is still read.
func TestHTMLReadsAPageWithALoneQuoteInItsStyle(t *testing.T) {
	for _, quote := range []string{`"`, `'`, `\22`, `\27`} {
		for _, name := range []string{"content", "list-style-type", "list-style", "quotes"} {
			for _, value := range []string{quote, "x " + quote, "'x'" + quote} {
				src := "<style>p{display:list-item}p,p::before,p::after{" + name + ":" + value + "</style><p>hello there</p>"
				if text, _ := HTML(src); !strings.Contains(text, "hello there") {
					t.Errorf("HTML(%q) = %q, want the text of the page", src, text)
				}
			}
		}
	}
}

// A browser reads an opening quote at the end of a style sheet as empty text.
func TestHTMLReadsALoneQuoteAsEmptyText(t *testing.T) {
	long := strings.Repeat("wide words ", 12)
	for _, q := range []string{`"`, `'`} {
		full := q + long + q
		for _, c := range []struct {
			name, style string
			shown       bool
		}{
			{"after a text that fills the box", "div::before{content:" + full + " " + q, false},
			{"after it with no space", "div::before{content:" + full + q, false},
			{"after a counter and a text", "div::before{content:counter(x) " + full + " " + q, false},
			{"after a short value", "div::before{content:" + q + "ab" + q + ";content:" + full + " " + q, false},
			{"alone after a value in the same rule", "div::before{content:" + full + ";content:" + q, true},
			{"alone after a value in an earlier rule", "div::before{content:" + full + "}div::before{content:" + q, true},
		} {
			t.Run(c.name+" "+q, func(t *testing.T) {
				src := "<!DOCTYPE html><body><div>hello there</div><p>after</p><style>div{width:200px;height:20px;overflow:hidden;font:16px/20px Arial}" + c.style + "</style>"
				text, removed := HTML(src)
				if strings.Contains(text, "hello there") != c.shown || removed == c.shown || !strings.Contains(text, "after") {
					t.Errorf("HTML(%q) = %q, %v, want the text in the box shown: %v", src, text, removed, c.shown)
				}
			})
		}
	}
}

// Many newsletters stack a table on a phone and put a label before each cell, which the style
// takes from an attribute of the cell.
func TestHTMLReadsATableWithALabelFromAnAttributeBeforeEachCell(t *testing.T) {
	const table = `<div style="overflow:hidden"><table class="r" width="100%">` +
		`<tr><td data-label="Item">Kettle</td><td data-label="Qty">2</td><td data-label="Price">349</td></tr>` +
		`<tr><td data-label="">Tray</td><td>1</td><td data-label="Price">199</td></tr></table><p>end</p></div>`
	for name, rule := range map[string]string{
		"a float":        `td::before{content:attr(data-label);float:left;font-weight:bold}`,
		"a colon":        `td::before{content:attr(data-label) ": ";font-weight:bold}`,
		"a block":        `td::before{content:attr(data-label);display:block;font-size:12px}`,
		"in upper case":  `td::before{CONTENT:ATTR(DATA-LABEL);float:left;text-transform:uppercase}`,
		"after the cell": `td::after{content:" (" attr( data-label ) ")"}`,
		"in two rules":   `td::before{content:attr(data-label)}td::before{float:left}`,
		"two attributes": `td::before{content:attr(data-label) attr(data-unit);float:left}`,
		"a small label":  `td::before{content:attr(data-label);display:inline-block;margin-right:8px}`,
	} {
		t.Run(name, func(t *testing.T) {
			src := `<style>@media (max-width:600px){table.r,table.r tbody,table.r tr,table.r td{display:block}` + rule + `}</style>` + table
			text, removed := HTML(src)
			if got := strings.Join(strings.Fields(text), " "); got != "Kettle 2 349 Tray 1 199 end" || removed {
				t.Errorf("HTML = %q, %v; want every cell, false", got, removed)
			}
		})
	}
}

// A label from an attribute reads as the same label written in the style.
func TestHTMLReadsALabelFromAnAttributeAsOneInQuotes(t *testing.T) {
	labels := []string{"", "W", "New", "Order no", "  Qty  ", "Delivery address", "WWWWWWWWWWWW",
		"Estimated delivery date:", "Estimated delivery dates:", "Our news for the month of May and more"}
	for _, decls := range []string{"", "display:block;", "float:left;", "display:inline-block;", "font-size:30px;",
		"letter-spacing:6px;", "white-space:pre;", "position:absolute;"} {
		for _, box := range []string{"overflow:hidden;width:300px;height:40px", "overflow:hidden;width:240px;white-space:nowrap"} {
			for _, label := range labels {
				page := func(content string) string {
					return fmt.Sprintf(`<style>.s::before{%scontent:%s}</style><p>start</p><div class="s" data-x="%s" style="%s">some words</div><p>end</p>`,
						decls, content, label, box)
				}
				text, removed := HTML(page("attr(data-x)"))
				want, flag := HTML(page(`"` + label + `"`))
				if text != want || removed != flag {
					t.Errorf("%s in %s, label %q: HTML = %q, %v; in quotes %q, %v", decls, box, label, text, removed, want, flag)
				}
			}
		}
	}
}

func TestHTMLReadsTextAfterAnAttributeThatIsNotThere(t *testing.T) {
	const card = ` style="overflow:hidden;width:300px;height:40px">MARKER</div>`
	const rule = `<style>.card::before{content:attr(data-label);display:block}</style>`
	checkBoxes(t, true, []boxCase{
		{"no attribute", rule + `<div class="card"` + card},
		{"an empty attribute", rule + `<div class="card" data-label=""` + card},
		{"a short label", rule + `<div class="card" data-label="New"` + card},
		{"a very long name", `<style>.card::before{content:attr(` + strings.Repeat("a", 2000) + `);display:block}</style><div class="card"` + card},
		{"many rules", strings.Repeat(rule, 40) + `<div class="card" data-label="New"` + card},
		{"a label out of the text in one rule and back in another", rule + `<style>.card::before{position:absolute}.card::before{position:static}</style>` +
			`<div class="card" data-label="New"` + card},
	})
}

func TestHTMLLeavesOutTextAfterAnAttributeItCannotCount(t *testing.T) {
	const card = `<div class="card" data-label="New" style="overflow:hidden;width:300px;height:40px">MARKER</div>`
	rule := func(content string) string {
		return `<style>.card::before{content:` + content + `;display:block}</style>`
	}
	long := strings.Repeat("a", 2000)
	checkBoxes(t, false, []boxCase{
		{"a fallback", rule(`attr(data-label, "New")`) + card},
		{"a type", rule(`attr(data-label string)`) + card},
		{"a unit", rule(`attr(data-label px)`) + card},
		{"a namespace", rule(`attr(x|data-label)`) + card},
		{"more than a short label", rule(`attr(data-label)`) + strings.Replace(card, "New", "Our news for the month of May", 1)},
		{"a very long label", rule(`attr(data-label)`) + strings.Replace(card, "New", long, 1)},
		{"many names", rule(strings.Repeat(`attr(data-label) `, 40)) + card},
		{"a label that pushes the text out", `<style>.card::before{content:attr(data-label)}</style>` +
			`<div style="overflow:hidden;width:120px"><p class="card" data-label="Delivery_address" style="white-space:nowrap">MARKER</p></div>`},
		{"an animation of the label", `<style>@keyframes grow{50%{content:"Our news for the month of May"}}` +
			`.card::before{content:attr(data-label);display:block;animation:grow 1s infinite}</style>` + card},
	})
}

// The parts of a content value can stand with no space between them, or with a comment. A short
// one reads as one string with the same letters. Where the line may have no room for them, or can
// be higher than its text, more is left out, and the flag says so.
func TestHTMLReadsPartsWithNoSpaceBetweenThemAsOneString(t *testing.T) {
	forms := []struct{ parts, whole string }{
		{`attr(data-x)": "`, `"LABEL: "`},
		{`"- "attr(data-x)": "`, `"- LABEL: "`},
		{`""attr(data-x)""`, `"LABEL"`},
		{`"No. "/* n */attr(data-x)`, `"No. LABEL"`},
		{`attr(data-x) /* n */ " pcs"`, `"LABEL pcs"`},
		{`"\""attr(data-x)'\''`, `"\"LABEL'"`},
		{`open-quote"LABEL"close-quote`, `open-quote "LABEL" close-quote`},
		{`counter(row)". "`, `counter(row) ". "`},
		{`attr(data-x)/"Label"`, `"LABEL"`},
		{`"LABEL"/"A longer text that is only read out"`, `"LABEL"`},
	}
	labels := []string{"", "W", "Qty", "  Qty  ", "Order number", "Delivery address", "Estimated delivery date:"}
	for _, decls := range []string{"", "display:block;", "float:left;", "white-space:pre;"} {
		for _, box := range []string{"overflow:hidden;width:300px;height:40px", "overflow:hidden;width:240px;white-space:nowrap"} {
			for _, label := range labels {
				page := func(content string) string {
					return fmt.Sprintf(`<style>.s::before{%scontent:%s}</style><p>start</p><div class="s" data-x="%s" style="%s">some words</div><p>end</p>`,
						decls, strings.ReplaceAll(content, "LABEL", label), label, box)
				}
				for _, f := range forms {
					text, removed := HTML(page(f.parts))
					want, flag := HTML(page(f.whole))
					ok := text == want && removed == flag
					if long := len(label) > len("  Qty  "); long || decls == "float:left;" {
						ok = ok || removed && strings.HasPrefix(want, strings.TrimSuffix(text, "\n\nend"))
					}
					if !ok {
						t.Errorf("%s in %s, label %q: HTML of %s = %q, %v; of %s %q, %v", decls, box, label, f.parts, text, removed, f.whole, want, flag)
					}
				}
			}
		}
	}
}

// How wide such parts are says where the text after them goes only when the line has room for all
// of it, and is as high as its text.
func TestHTMLKeepsRoomForPartsWithNoSpaceBetweenThem(t *testing.T) {
	const (
		georgia = "font:16px/24px Georgia,serif;"
		menlo   = "font:14px/20px Menlo,monospace;"
		letter  = "font:16px/24px Arial,sans-serif;"
	)
	page := func(side, content, box, body string) string {
		return `<style>.ref::` + side + `{content:` + content + `}</style><div style="overflow:hidden;` + box + `">` + body + `</div>`
	}
	ref := func(kind, text string) string {
		return `<p class="ref" data-kind="` + kind + `" style="margin:0">` + text + `</p>`
	}
	const small = `<small style="font-size:9px;line-height:9px">MARKER</small>`
	checkBoxes(t, false, []boxCase{
		{"more lines than one", page("before", `attr(data-kind)"No. "`, georgia+"width:100px;height:20px", ref("1", "MARKER"))},
		{"a line with a picture", page("before", `attr(data-kind)": "`, georgia+"width:200px;height:20px",
			ref("No", `MARKER <img src="a.png" width="16" height="16"> <img src="b.png" width="60" height="60">`))},
		{"a line with only the parts", page("after", `attr(data-kind)":"`, georgia+"width:200px;height:40px",
			`<div class="ref" data-kind="Total"><br></div><p style="margin:0">MARKER</p>`)},
		{"small text on the line", page("before", `attr(data-kind)": "`, georgia+"width:80px;height:26px", ref("Order", small))},
		{"larger text above", page("before", `attr(data-kind)": "`, georgia+"width:80px;height:36px",
			`<p style="margin:0"><span style="font-size:20px">one</span></p>`+ref("Qty", `<small style="font-size:9px;line-height:12px">MARKER</small>`))},
		{"larger letters than the text", page("before", `"No. "attr(data-kind)" - "`, menlo+"width:240px;height:20px",
			`<div><a class="ref" data-kind="1">delivery</a> <b>order</b> MARKER</div>`)},
		{"thin signs in even letters", page("before", `"..."attr(data-kind)"..."`,
			"font:16px/24px Courier New,monospace;width:86px;white-space:nowrap", ref("...", "MARKER"))},
		{"no attribute", page("before", `""attr(data-kind)`, menlo+"width:68px;white-space:nowrap", `<div class="ref">one two MARKER</div>`)},
		{"a picture further on", page("after", `" No. "attr(data-kind)":";margin-right:10px`, "font:14px/20px Arial,sans-serif;width:240px;height:56px",
			`<div><span style="display:inline-block;width:60px;height:40px">one two</span> <span class="ref" data-kind="Price">delivery three</span>`+
				` MARKER <img src="a.png" width="60" height="40"></div>`)},
		{"a comment between two spaces", page("before", `"No. " /* n */ attr(data-kind)": "`, georgia+"width:200px;height:20px",
			ref("1", `MARKER <img src="a.png" width="16" height="16"> <img src="b.png" width="60" height="60">`))},
		{"a box with lines of its own", page("before", `attr(data-kind)": "`, georgia+"width:200px;height:20px",
			`<div style="display:inline-block">`+ref("No", `MARKER <img src="a.png" width="16" height="16"> <img src="b.png" width="60" height="60">`)+`</div>`)},
		{"text lower on the line", page("before", `attr(data-kind)": "`, georgia+"width:200px;height:24px",
			ref("No", `<span style="vertical-align:-100%">MARKER</span>`))},
		{"parts on a higher line", page("before", `attr(data-kind)": ";line-height:36px`, georgia+"width:200px;height:44px", ref("No", "one")+ref("No", "MARKER"))},
		{"parts that fill a line of their own", page("after", `"No. "attr(data-kind)`, georgia+"width:100px;height:40px",
			ref("12", "Monday 1")+ref("12", "MARKER"))},
		{"a paragraph that floats", page("before", `attr(data-kind)": "`, georgia+"width:120px;height:24px",
			`<p class="ref" data-kind="No" style="margin:0;float:left">one</p><p style="margin:0">MARKER</p>`)},
		{"two paragraphs side by side", page("before", `attr(data-kind)": "`, georgia+"width:150px;height:24px;display:flex",
			ref("No", "MARKER")+`<p style="margin:0">Monday</p>`)},
		{"a line with only the parts and a space", page("before", `attr(data-kind)": "`, letter+"width:200px;height:24px",
			`<table cellpadding="0" cellspacing="0"><tr><td class="ref" data-kind="Total">&nbsp;</td></tr></table>MARKER`)},
		{"a paragraph with only a space", page("before", `attr(data-kind)": "`, letter+"width:200px;height:24px", ref("Total", "&nbsp;")+"MARKER")},
		{"bold with only a space", page("before", `attr(data-kind)": "`, letter+"width:200px;height:24px",
			`<div><b class="ref" data-kind="Total">&nbsp;</b></div>MARKER`)},
		{"a paragraph with only a wide space", page("before", `attr(data-kind)": "`, letter+"width:200px;height:24px", ref("Total", "&emsp;")+"MARKER")},
		{"a cell with only the parts", page("before", `attr(data-kind)": "`, letter+"width:200px;height:24px",
			`<table cellpadding="0" cellspacing="0"><tr><td class="ref" data-kind="Total"></td></tr></table>MARKER`)},
		{"other words for a reader", page("before", `"Order " "no. "/"Order"`, "font:14px/22px Verdana,sans-serif;width:185px;height:24px", ref("No", "one two MARKER"))},
		{"a slash before a space", page("before", `"Order no. "/ "Order"`, "font:14px/22px Verdana,sans-serif;width:185px;height:24px", ref("No", "one two MARKER"))},
		{"a slash after a space", page("before", `"Order no. " /"Order"`, "font:14px/22px Verdana,sans-serif;width:185px;height:24px", ref("No", "one two MARKER"))},
		{"a line with only a space above", page("before", `attr(data-kind)": "`, letter+"width:200px;height:48px",
			`<p style="margin:0">&nbsp;</p>`+ref("Total", "one")+"MARKER")},
		{"a small picture above", page("before", `attr(data-kind)": "`, letter+"width:200px;height:48px",
			`<div><img src="a.png" width="20" height="8"></div>`+ref("Total", "one")+"MARKER")},
	})
	checkBoxes(t, true, []boxCase{
		{"room for a second line", page("before", `attr(data-kind)"No. "`, georgia+"width:160px;height:48px", ref("1", "MARKER"))},
		{"a part of the window", page("before", `attr(data-kind)": "`, georgia+"width:50%;white-space:nowrap", ref("No", "MARKER"))},
		{"a comment and a space", page("before", `"No. "/* n */attr(data-kind) attr(data-kind)`,
			"font:12px/16px Verdana;width:300px;white-space:nowrap", ref("Order", "MARKER"))},
	})
}

func TestHTMLCountsEveryPartOfAContentValueWithNoSpaces(t *testing.T) {
	const card = `<div class="card" data-label="Delivery addresses and opening hours" style="overflow:hidden;width:240px;white-space:nowrap">MARKER</div>`
	rule := func(content string) string {
		return `<style>.card::before{content:` + content + `}</style>`
	}
	checkBoxes(t, false, []boxCase{
		{"a label between two strings", rule(`"("attr(data-label)")"`) + card},
		{"a label between empty strings", rule(`""attr(data-label)""`) + card},
		{"a label between comments", rule(`""/* a */attr(data-label)/* b */""`) + card},
		{"a string after a number", rule(`counter(row)"Delivery addresses and opening hours"`) + card},
		// The size of the picture is not known.
		{"a picture after a string", rule(`"a"url(logo.png)`) + card},
	})
}

// The text that a style adds before a word takes room on its line, so the word can be on the
// next line, below a box that is one line high.
func TestHTMLCountsTheRoomOfAnAddedTextBeforeAWordWraps(t *testing.T) {
	page := func(content, size string) string {
		return `<style>.ref::before{content:` + content + `}</style><div style="overflow:hidden;line-height:20px;` + size +
			`"><p class="ref" data-kind="no " style="margin:0">MARKER</p></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"one string", page(`"Order no "`, "width:125px;height:20px")},
		{"parts with spaces", page(`"Order " attr(data-kind)`, "width:125px;height:20px")},
		{"parts with no space", page(`"Order "attr(data-kind)`, "width:125px;height:20px")},
	})
	// A line is as high as the box says, also when the word on it is smaller.
	checkBoxes(t, false, []boxCase{
		{"a small word", strings.Replace(page(`"Order "`, "font:16px/24px Georgia,serif;width:80px;height:26px"),
			"MARKER", `<small style="font-size:9px;line-height:12px">MARKER</small>`, 1)},
	})
	// The word can be two lines down: one for the picture, and one for the text.
	const beside = `<style>.ref::before{content:"No. ";%s}</style><div style="overflow:hidden;font:12px/16px Verdana,sans-serif;width:120px;height:40px">` +
		`<p class="ref" style="margin:0">shop<img src="a.png" width="90" height="16" style="vertical-align:top">MARKER</p></div>`
	checkBoxes(t, false, []boxCase{
		{"a high text and a picture beside the word", fmt.Sprintf(beside, "line-height:2")},
		{"a large text and a picture beside the word", fmt.Sprintf(beside, "font-size:24px")},
		{"a text as high as the line and a picture beside the word", fmt.Sprintf(beside, "color:gray")},
	})
}

// A label in a row or a grid is a part of it with a place of its own, not text on the line of the
// text after it.
func TestHTMLKeepsALabelInARowApartFromTheText(t *testing.T) {
	page := func(label, card, row string) string {
		return `<style>.a::before{content:` + label + `}</style><div style="overflow:hidden;` + card + `"><div class="a" style="` + row + `">MARKER</div></div>`
	}
	checkBoxes(t, false, []boxCase{
		{"a wide label in a grid", page(`"";width:200px;grid-column:span 1`, "height:20px", "display:grid;text-indent:-60px")},
		{"a label as wide as a grid", page(`"Total";display:block`, "height:20px", "display:grid")},
	})
	checkBoxes(t, true, []boxCase{
		{"a short label on a line", page(`"Total "`, "height:20px;width:300px;font:14px/20px Arial", "")},
		{"a label in a grid with room", page(`"Total";display:block`, "height:60px;width:300px;font:14px/20px Arial", "display:grid")},
	})
}
