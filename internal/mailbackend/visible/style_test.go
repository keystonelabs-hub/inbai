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
