// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

func TestListStyleInsideNoGlobalReflow(t *testing.T) {
	for _, css := range []string{
		`ul{list-style-position:inside}`,
		`ol{list-style:decimal inside}`,
		`li{list-style:disc inside}`,
	} {
		sh := newSheet()
		sh.parse(css, always, 0)
		if sh.reflows {
			t.Errorf("%s set sheet.reflows=true, want false", css)
		}
		if !sh.widens {
			t.Errorf("%s left sheet.widens=false, want true", css)
		}
	}
}

func TestListStyleInsideCuttingAndTall(t *testing.T) {
	t.Run("short box drops last item", func(t *testing.T) {
		// In 150px Arial 16px: "Alpha beta gamma" fits on one line (~132px) with outside,
		// but with inside marker (22.4px) it wraps to line 2, pushing MARKER to line 3 past 40px.
		outside := `<div style="overflow:hidden;width:150px;height:40px;font:16px/20px Arial">` +
			`<ul style="margin:0;padding:0;list-style-position:outside">` +
			`<li>Alpha beta gamma</li>` +
			`<li>MARKER</li>` +
			`</ul></div>`
		got, removed := HTML(outside)
		if !strings.Contains(got, "MARKER") || removed {
			t.Errorf("outside control: got %q removed=%v, want MARKER kept with removed=false", got, removed)
		}

		inside := `<div style="overflow:hidden;width:150px;height:40px;font:16px/20px Arial">` +
			`<ul style="margin:0;padding:0;list-style-position:inside">` +
			`<li>Alpha beta gamma</li>` +
			`<li>MARKER</li>` +
			`</ul></div>`
		got, removed = HTML(inside)
		if strings.Contains(got, "MARKER") {
			t.Errorf("expected MARKER to be dropped in short box, got %q (removed=%v)", got, removed)
		}
		if !removed {
			t.Errorf("expected removed=true, got false (text=%q)", got)
		}
	})

	t.Run("tall box keeps all items without flag", func(t *testing.T) {
		html := `<div style="overflow:hidden;width:240px;height:200px;font:16px/20px Arial">` +
			`<ul style="margin:0;padding:0;list-style-position:inside">` +
			`<li>Alpha beta gamma</li>` +
			`<li>Delta epsilon</li>` +
			`</ul></div>`
		got, removed := HTML(html)
		if !strings.Contains(got, "Alpha beta gamma") || !strings.Contains(got, "Delta epsilon") {
			t.Errorf("expected all items kept in tall box, got %q", got)
		}
		if removed {
			t.Errorf("expected removed=false in tall box, got true (text=%q)", got)
		}
	})

	t.Run("long wrapping inside item", func(t *testing.T) {
		short := `<div style="overflow:hidden;width:180px;height:36px;font:16px/20px Arial">` +
			`<ul style="margin:0;padding:0;list-style-position:inside">` +
			`<li>one two three four five six seven eight MARKER</li>` +
			`</ul></div>`
		got, removed := HTML(short)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("short wrapping inside item: got %q removed=%v, want MARKER dropped with removed=true", got, removed)
		}

		tall := `<div style="overflow:hidden;width:180px;height:200px;font:16px/20px Arial">` +
			`<ul style="margin:0;padding:0;list-style-position:inside">` +
			`<li>one two three four five six seven eight</li>` +
			`</ul></div>`
		got, removed = HTML(tall)
		if !strings.Contains(got, "eight") || removed {
			t.Errorf("tall wrapping inside item: got %q removed=%v, want all text with removed=false", got, removed)
		}
	})

	t.Run("two-digit ordered list shifts first line more than bullet", func(t *testing.T) {
		// Inside 180px width at 16px Arial:
		// 10. marker reserves 2.45*16 = 39.2px -> remaining 140.8px, forcing wrap of MARKER past height 22px.
		// Without the two-digit width (with disc 22.4px), shorter text fits on one line.
		ordered := `<div style="overflow:hidden;width:180px;height:22px;font:16px/20px Arial">` +
			`<ol start="10" style="margin:0;padding:0;list-style-position:inside">` +
			`<li>hello world today MARKER</li>` +
			`</ol></div>`
		got, removed := HTML(ordered)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("two-digit ordered list: got %q removed=%v, want MARKER dropped with removed=true", got, removed)
		}

		// Natural 10th item (no start attribute) also gets two-digit marker width.
		var items strings.Builder
		for i := 1; i <= 9; i++ {
			items.WriteString(`<li>a</li>`)
		}
		items.WriteString(`<li>hello world today MARKER</li>`)
		tenItem := `<div style="overflow:hidden;width:180px;height:202px;font:16px/20px Arial">` +
			`<ol style="margin:0;padding:0;list-style-position:inside">` +
			items.String() + `</ol></div>`
		got, removed = HTML(tenItem)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("10th ordered list item: got %q removed=%v, want MARKER dropped with removed=true", got, removed)
		}

		// Tall enough for wrapped two-digit item keeps everything cleanly.
		tallOrdered := `<div style="overflow:hidden;width:180px;height:120px;font:16px/20px Arial">` +
			`<ol start="10" style="margin:0;padding:0;list-style-position:inside">` +
			`<li>hello world today ok</li>` +
			`</ol></div>`
		got, removed = HTML(tallOrdered)
		if !strings.Contains(got, "ok") || removed {
			t.Errorf("tall two-digit ordered list: got %q removed=%v, want text kept without flag", got, removed)
		}
	})

	t.Run("conservative cases drop with flag", func(t *testing.T) {
		cases := []struct {
			name string
			html string
		}{
			{
				"var list-style-position",
				`<div style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial"><ul style="margin:0;padding:0;list-style-position:var(--p)"><li>MARKER</li></ul></div>`,
			},
			{
				"long string marker",
				`<div style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial"><ul style="margin:0;padding:0;list-style:inside '>>>>>> '"><li>MARKER</li></ul></div>`,
			},
			{
				"counter-style rule",
				`<style>@counter-style custom{system:cyclic;symbols:"A" "B";}</style><div style="overflow:hidden;width:300px;height:100px;font:16px/20px Arial"><ul style="margin:0;padding:0;list-style:inside custom"><li>MARKER</li></ul></div>`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, removed := HTML(tc.html)
				if strings.Contains(got, "MARKER") || !removed {
					t.Errorf("%s: got %q removed=%v, want MARKER dropped with removed=true", tc.name, got, removed)
				}
			})
		}
	})
}

func TestEmptyListItemReservesOneLine(t *testing.T) {
	t.Run("empty li with marker pushes text past cut", func(t *testing.T) {
		html := `<div style="overflow:hidden;width:300px;height:25px;font:16px/20px Arial">` +
			`<ul style="margin:0;padding:0"><li></li><li>MARKER</li></ul></div>`
		got, removed := HTML(html)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("empty li with marker: got %q removed=%v, want MARKER dropped with removed=true", got, removed)
		}
	})

	t.Run("empty li with list-style none adds no line", func(t *testing.T) {
		html := `<div style="overflow:hidden;width:300px;height:25px;font:16px/20px Arial">` +
			`<ul style="margin:0;padding:0;list-style:none"><li></li><li>MARKER</li></ul></div>`
		got, removed := HTML(html)
		if !strings.Contains(got, "MARKER") || removed {
			t.Errorf("empty li with list-style:none: got %q removed=%v, want MARKER kept with removed=false", got, removed)
		}
	})

	t.Run("empty li with display block adds no line", func(t *testing.T) {
		html := `<div style="overflow:hidden;width:300px;height:25px;font:16px/20px Arial">` +
			`<ul style="margin:0;padding:0"><li style="display:block"></li><li>MARKER</li></ul></div>`
		got, removed := HTML(html)
		if !strings.Contains(got, "MARKER") || removed {
			t.Errorf("empty li with display:block: got %q removed=%v, want MARKER kept with removed=false", got, removed)
		}
	})
}

func TestNestedListIndentRoom(t *testing.T) {
	t.Run("narrow nested list drops text with flag", func(t *testing.T) {
		// Two default 40px indents = 80px inside an 85px box leaves 5px < edgeRoom (8px).
		html := `<div style="overflow:hidden;width:85px;height:100px;font:16px/20px Arial">` +
			`<ul style="margin:0"><li>a<ul style="margin:0"><li>i</li></ul></li></ul></div>`
		got, removed := HTML(html)
		if strings.Contains(got, "- i") || !removed {
			t.Errorf("narrow nested list: got %q removed=%v, want inner item dropped with removed=true", got, removed)
		}
	})

	t.Run("wide nested list keeps text without flag", func(t *testing.T) {
		html := `<div style="overflow:hidden;width:300px;height:120px;font:16px/20px Arial">` +
			`<ul style="margin:0"><li>outer<ul style="margin:0"><li>inner</li></ul></li></ul></div>`
		got, removed := HTML(html)
		if !strings.Contains(got, "outer") || !strings.Contains(got, "inner") || removed {
			t.Errorf("wide nested list: got %q removed=%v, want both kept with removed=false", got, removed)
		}
	})
}
