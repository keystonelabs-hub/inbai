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
		{"60%", false, true},
		{"100%", false, true},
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

	t.Run("explicit width above 48px adds one-line height precaution", func(t *testing.T) {
		// With width:110px (>48px) and auto height, one extra line of height precaution (20px)
		// applies so a tight 25px box drops MARKER conservatively, while width:40px (<=48px) keeps it.
		short := `<style>.lbl::before{content:"Label";display:inline-block;width:110px}</style>` +
			`<div style="overflow:hidden;width:600px;height:25px;font:16px/20px Arial">` +
			`<div class="lbl">MARKER</div></div>`
		got, removed := HTML(short)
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

	t.Run("label wider than half room drops with flag", func(t *testing.T) {
		label := strings.Repeat("a", 50)
		html := fmt.Sprintf(
			`<style>.lbl::before{content:%q}</style>`+
				`<div style="overflow:hidden;width:600px;height:120px;font:16px/20px Arial">`+
				`<div class="lbl">MARKER</div></div>`,
			label,
		)
		got, removed := HTML(html)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("wide label: got %q removed=%v, want MARKER dropped with removed=true", got, removed)
		}
	})
}

func TestAddedPseudoSharpSUppercase(t *testing.T) {
	// 4 x 'ß' at 16px:
	// - without uppercase: 4 * 1.3 * 16 = 83.2px
	// - with uppercase ('SSSSSSSS'): 8 * 0.9 * 16 = 115.2px
	// In a 220px nowrap box with MARKER (~70px), plain fits (~153px) while uppercased pushes closer;
	// tune box to 170px so plain keeps MARKER and uppercase drops it.
	plain := `<style>.s::before{content:"ßßßß"}</style>` +
		`<div style="overflow:hidden;width:170px;height:40px;font:16px/20px Arial;white-space:nowrap">` +
		`<div class="s">hi ok END</div></div>`
	got, removed := HTML(plain)
	if !strings.Contains(got, "END") || removed {
		t.Errorf("plain ß: got %q removed=%v, want END kept with removed=false", got, removed)
	}

	upper := `<style>.s::before{content:"ßßßß";text-transform:uppercase}</style>` +
		`<div style="overflow:hidden;width:170px;height:40px;font:16px/20px Arial;white-space:nowrap">` +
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
			`<div style="overflow:hidden;width:120px;height:22px;font:16px/20px Arial;white-space:nowrap">` +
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
		for _, box := range []string{"overflow:hidden;width:300px;height:40px", "overflow:hidden;width:200px;white-space:nowrap"} {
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
