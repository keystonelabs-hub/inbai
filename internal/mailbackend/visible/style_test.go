// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// A value with math is more work than another one of the same length, and each part of the
// math adds to it.
func TestCostCountsThePartsOfMath(t *testing.T) {
	cost := func(v string) int {
		var p props
		p[pWidth] = pval{v: v, set: true}
		return p.cost(&computed{})
	}
	for name, two := range map[string][2]string{
		"no math":  {"100000000000000000000px", "calc(1000000000000000px)"},
		"sum":      {"calc(10px + 10000000px)", "calc(10px + 1px + 1px)"},
		"less":     {"calc(10px - 10000000px)", "calc(10px - 1px - 1px)"},
		"product":  {"calc(10px * 10000000)", "calc(10px*1*1*1*1*1*1)"},
		"quotient": {"calc(10px / 10000000)", "calc(10px/1/1/1/1/1/1)"},
		"choice":   {"min(10px,1000000000px)", "min(1px,1px,1px,1px,1px)"},
	} {
		if few, many := cost(two[0]), cost(two[1]); few >= many {
			t.Errorf("%s: cost %d and %d, want more for the second", name, few, many)
		}
	}
}

func TestHTMLWordSpacing(t *testing.T) {
	// Positive word-spacing in a cutting box pushes later words past the edge.
	checkBoxes(t, false, []boxCase{
		{"nowrap direct", `<div style="overflow:hidden;width:150px;height:30px;white-space:nowrap;font:16px/20px Arial;word-spacing:200px">one MARKER</div>`},
		{"nowrap inherited", `<div style="word-spacing:200px;font:16px/20px Arial"><div style="overflow:hidden;width:150px;height:30px;white-space:nowrap">one MARKER</div></div>`},
		{"wrapped inherited", `<div style="word-spacing:200px;font:16px/20px Arial"><div style="overflow:hidden;width:200px;height:20px">one MARKER</div></div>`},
		{"wrapped unknown font", `<div style="word-spacing:200px;font:16px/20px CustomFont"><div style="overflow:hidden;width:200px;height:20px">one MARKER</div></div>`},
		{"wrapped across inline spans", `<div style="word-spacing:200px;font:16px/20px CustomFont"><div style="overflow:hidden;width:200px;height:20px"><span>one</span> <span>MARKER</span></div></div>`},
	})
	// Normal, zero, and small positive word-spacing keep text without setting removed.
	for _, ws := range []string{"0", "normal", "2px", "0.1em", "0.1ch", "0.1rem"} {
		t.Run("keep positive "+ws, func(t *testing.T) {
			src := `<div style="word-spacing:` + ws + `;font:16px/20px Arial"><div style="overflow:hidden;width:200px;height:40px">one two</div></div>`
			got, removed := HTML(src)
			if got != "one two" || removed {
				t.Errorf("HTML = %q, removed %v; want %q, false", got, removed, "one two")
			}
		})
	}
	// Large negative or unresolvable word-spacing hides the element.
	for _, ws := range []string{"-1em", "-1.5em", "-20px", "var(--ws)", "invalid", "50%", "calc(10px - 40px)"} {
		t.Run("hide "+ws, func(t *testing.T) {
			src := `<p>start</p><div style="font-size:16px;word-spacing:` + ws + `">secret words</div>`
			got, removed := HTML(src)
			if got != "start" || !removed {
				t.Errorf("HTML = %q, removed %v; want %q, true", got, removed, "start")
			}
		})
	}
	// Ordinary headline negative values keep text without a flag.
	for _, ws := range []string{"-0.05em", "-0.1em", "-0.2em", "-1px", "-2px"} {
		t.Run("keep negative "+ws, func(t *testing.T) {
			src := `<div style="font-size:16px;word-spacing:` + ws + `">headline text</div>`
			got, removed := HTML(src)
			if got != "headline text" || removed {
				t.Errorf("HTML = %q, removed %v; want %q, false", got, removed, "headline text")
			}
		})
	}
	// Child resetting inherited negative word-spacing shows its text.
	for _, reset := range []string{"normal", "0"} {
		t.Run("child reset "+reset, func(t *testing.T) {
			src := `<div style="font-size:16px;word-spacing:-2em"><span style="word-spacing:` + reset + `">shown words</span></div>`
			got, removed := HTML(src)
			if got != "shown words" || removed {
				t.Errorf("HTML = %q, removed %v; want %q, false", got, removed, "shown words")
			}
		})
	}
	// Inherited negative word-spacing hides nested text when not reset.
	t.Run("inherited negative hides child", func(t *testing.T) {
		src := `<p>start</p><div style="font-size:16px;word-spacing:-2em"><span>hidden words</span></div>`
		got, removed := HTML(src)
		if got != "start" || !removed {
			t.Errorf("HTML = %q, removed %v; want %q, true", got, removed, "start")
		}
	})
}
