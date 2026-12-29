// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

func TestHTMLClosedSelect(t *testing.T) {
	for _, tc := range []struct {
		name    string
		src     string
		want    string
		removed bool
	}{
		{
			name:    "no selected defaults to first option",
			src:     `<select><option>Small</option><option>Medium</option><option>Large</option></select>`,
			want:    "Small",
			removed: true,
		},
		{
			name:    "one selected",
			src:     `<select><option>Small</option><option selected>Medium</option><option>Large</option></select>`,
			want:    "Medium",
			removed: true,
		},
		{
			name:    "two selected last wins",
			src:     `<select><option selected>Small</option><option>Medium</option><option selected>Large</option></select>`,
			want:    "Large",
			removed: true,
		},
		{
			name:    "first disabled picks first enabled",
			src:     `<select><option disabled>Choose size</option><option>Small</option><option>Medium</option></select>`,
			want:    "Small",
			removed: true,
		},
		{
			name:    "all disabled falls back to first",
			src:     `<select><option disabled>Unavailable</option><option disabled>Sold out</option></select>`,
			want:    "Unavailable",
			removed: true,
		},
		{
			name:    "selected overrides disabled",
			src:     `<select><option disabled selected>Legacy</option><option>Current</option></select>`,
			want:    "Legacy",
			removed: true,
		},
		{
			name:    "optgroup label omitted and disabled optgroup respected",
			src:     `<select><optgroup label="Discontinued" disabled><option>Old Model</option></optgroup><optgroup label="Current"><option>Model A</option><option>Model B</option></optgroup></select>`,
			want:    "Model A",
			removed: true,
		},
		{
			name:    "label attribute shown instead of text content",
			src:     `<select><option label="US" selected>United States of America</option><option label="CA">Canada</option></select>`,
			want:    "US",
			removed: true,
		},
		{
			name:    "multiple emits all options",
			src:     `<select multiple><option>Red</option><option>Blue</option></select>`,
			want:    "Red\nBlue",
			removed: false,
		},
		{
			name:    "size 1 is closed",
			src:     `<select size="1"><option>One</option><option>Two</option></select>`,
			want:    "One",
			removed: true,
		},
		{
			name:    "size 4 is open",
			src:     `<select size="4"><option>One</option><option>Two</option><option>Three</option></select>`,
			want:    "One\nTwo\nThree",
			removed: false,
		},
		{
			name:    "empty first option emits nothing and flags removed",
			src:     `<select><option></option><option>Express</option><option>Standard</option></select>`,
			want:    "",
			removed: true,
		},
		{
			name:    "single option sets no flag",
			src:     `<select><option>Only choice</option></select>`,
			want:    "Only choice",
			removed: false,
		},
		{
			name:    "single option with empty second sets no flag",
			src:     `<select><option>Only choice</option><option>   </option></select>`,
			want:    "Only choice",
			removed: false,
		},
		{
			name:    "inline closed select stays on same line",
			src:     `<p>Size: <select><option>Small</option><option>Large</option></select> ok</p>`,
			want:    "Size: Small ok",
			removed: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, removed := HTML(tc.src)
			if got != tc.want || removed != tc.removed {
				t.Errorf("HTML = %q, removed=%v; want %q, removed=%v", got, removed, tc.want, tc.removed)
			}
		})
	}
}

func TestHTMLSelectIntrinsicWidthAndOpenRows(t *testing.T) {
	t.Run("long hidden option widens closed select", func(t *testing.T) {
		src := `<div style="overflow:hidden;width:160px;white-space:nowrap">` +
			`<select><option selected>Ok</option><option>A very long hidden survey option label here</option></select>` +
			`MARKER</div>`
		got, removed := HTML(src)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("HTML = %q, removed=%v; want MARKER dropped with removed=true", got, removed)
		}
	})

	t.Run("open select with explicit height uses larger option font size", func(t *testing.T) {
		src := `<select size="4" style="height:40px;font-size:12px">` +
			`<option>First</option>` +
			`<option style="font-size:28px">Second</option>` +
			`<option>Third</option></select>`
		got, removed := HTML(src)
		if !strings.Contains(got, "First") {
			t.Errorf("expected First to be kept, got %q", got)
		}
		if strings.Contains(got, "Second") || strings.Contains(got, "Third") || !removed {
			t.Errorf("HTML = %q, removed=%v; want Second and Third dropped with removed=true", got, removed)
		}
	})

	t.Run("open select with plenty of height keeps all options", func(t *testing.T) {
		src := `<select size="4" style="height:120px;font-size:14px">` +
			`<option>First</option><option>Second</option><option>Third</option></select>`
		got, removed := HTML(src)
		if got != "First\nSecond\nThird" || removed {
			t.Errorf("HTML = %q, removed=%v; want all options with removed=false", got, removed)
		}
	})
}

func TestHTMLFormFieldHeightsAndPlacement(t *testing.T) {
	field := func(tag, style string) string {
		switch tag {
		case "input":
			return `<input style="` + style + `">`
		case "textarea":
			return `<textarea style="` + style + `"></textarea>`
		case "select":
			return `<select style="` + style + `"><option>One</option></select>`
		case "button":
			return `<button style="` + style + `">Go</button>`
		}
		panic(tag)
	}
	wrap := func(mode, inner, boxH string) string {
		switch mode {
		case "inline":
			return `<div style="overflow:hidden;width:260px;height:` + boxH + `">` + inner + `<div>MARKER</div></div>`
		case "block":
			return `<div style="overflow:hidden;width:260px;height:` + boxH + `">` + inner + `<div>MARKER</div></div>`
		case "float":
			return `<div style="overflow:hidden;width:260px;height:` + boxH + `">` + inner + `<div style="clear:both">MARKER</div></div>`
		case "flex":
			return `<div style="overflow:hidden;width:260px;height:` + boxH + `"><div style="display:flex">` + inner + `</div><div>MARKER</div></div>`
		case "grid":
			return `<div style="overflow:hidden;width:260px;height:` + boxH + `"><div style="display:grid">` + inner + `</div><div>MARKER</div></div>`
		}
		panic(mode)
	}
	modeStyle := func(mode string) string {
		switch mode {
		case "inline":
			return ""
		case "block":
			return "display:block;"
		case "float":
			return "float:left;"
		case "flex", "grid":
			return ""
		}
		panic(mode)
	}
	for _, tag := range []string{"input", "textarea", "select", "button"} {
		for _, mode := range []string{"inline", "block", "float", "flex", "grid"} {
			t.Run(tag+" "+mode+" plain fits", func(t *testing.T) {
				src := wrap(mode, field(tag, modeStyle(mode)), "100px")
				got, removed := HTML(src)
				if !strings.Contains(got, "MARKER") || removed {
					t.Errorf("HTML = %q, removed=%v; want MARKER kept with removed=false", got, removed)
				}
			})
			t.Run(tag+" "+mode+" height:40px cuts", func(t *testing.T) {
				src := wrap(mode, field(tag, modeStyle(mode)+"height:40px"), "45px")
				got, removed := HTML(src)
				if strings.Contains(got, "MARKER") || !removed {
					t.Errorf("HTML = %q, removed=%v; want MARKER dropped with removed=true", got, removed)
				}
			})
			t.Run(tag+" "+mode+" height:40px;padding:8px cuts", func(t *testing.T) {
				src := wrap(mode, field(tag, modeStyle(mode)+"height:40px;padding:8px"), "60px")
				got, removed := HTML(src)
				if strings.Contains(got, "MARKER") || !removed {
					t.Errorf("HTML = %q, removed=%v; want MARKER dropped with removed=true", got, removed)
				}
			})
			t.Run(tag+" "+mode+" height:40px;padding:8px fits", func(t *testing.T) {
				src := wrap(mode, field(tag, modeStyle(mode)+"height:40px;padding:8px"), "120px")
				got, removed := HTML(src)
				if !strings.Contains(got, "MARKER") || removed {
					t.Errorf("HTML = %q, removed=%v; want MARKER kept with removed=false", got, removed)
				}
			})
		}
	}

	for _, tc := range []struct {
		name    string
		src     string
		shown   bool
		removed bool
	}{
		{
			name:    "input min-height and border push text out",
			src:     `<div style="overflow:hidden;height:55px"><input style="min-height:40px;border:8px solid #ccc"><div>MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "button min-height and border push text out",
			src:     `<div style="overflow:hidden;height:55px"><button style="min-height:40px;border:8px solid #ccc">Go</button><div>MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "input percent height inside cutting box drops following text",
			src:     `<div style="overflow:hidden;height:80px"><input style="height:50%"><div>MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "input var height inside cutting box drops following text",
			src:     `<div style="overflow:hidden;height:80px"><input style="height:var(--h)"><div>MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "input native appearance inside cutting box drops following text",
			src:     `<div style="overflow:hidden;height:80px"><input style="appearance:searchfield"><div>MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "marquee in nowrap table cell drops following text",
			src:     `<div style="overflow:hidden;width:200px"><table><tr><td nowrap><marquee>Daily deals</marquee>MARKER</td></tr></table></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "marquee in nowrap box drops following text",
			src:     `<div style="overflow:hidden;width:200px;white-space:nowrap"><marquee>Daily deals</marquee>MARKER</div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "marquee outside cutting box keeps text",
			src:     `<p><marquee>Daily deals</marquee> MARKER</p>`,
			shown:   true,
			removed: false,
		},
		{
			name:    "block input with full width and explicit height keeps following text when tall enough",
			src:     `<div style="overflow:hidden;height:120px"><input style="display:block;width:100%;height:40px"><div>MARKER</div></div>`,
			shown:   true,
			removed: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, removed := HTML(tc.src)
			if strings.Contains(got, "MARKER") != tc.shown {
				t.Errorf("HTML = %q, removed=%v; want MARKER shown=%v", got, removed, tc.shown)
			}
			if removed != tc.removed {
				t.Errorf("HTML = %q, removed=%v; want removed=%v", got, removed, tc.removed)
			}
		})
	}
}
