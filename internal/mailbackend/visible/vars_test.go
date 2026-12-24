// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// A margin from var() only moves the text after it down when no value of it is below 0.
func TestHTMLKeepsTextAfterAMarginFromAVariable(t *testing.T) {
	const card = `<div style="--a:20px;overflow:hidden;border-radius:8px;max-width:600px">`
	const end = `<p>MARKER</p></div>`
	checkBoxes(t, true, []boxCase{
		{"below a heading", card + `<h1 style="margin-bottom:var(--a)">some words</h1>` + end},
		{"above a heading", card + `<h1 style="margin-top:var(--a)">some words</h1>` + end},
		{"as the last side", card + `<h1 style="margin:0 0 var(--a)">some words</h1>` + end},
		{"on two sides", card + `<h1 style="margin:var(--a) 0">some words</h1>` + end},
		{"a set width", `<div style="--a:20px;overflow:hidden;width:600px"><h1 style="margin-bottom:var(--a)">some words</h1>` + end},
		{"a width in percent", `<div style="--a:20px;overflow:hidden;max-width:100%"><h1 style="margin-bottom:var(--a)">some words</h1>` + end},
		{"from a style sheet", `<style>:root{--Gap:1.5em}@media (max-width:500px){:root{--Gap:0}}h1{margin:0 auto var( --Gap )}</style><div style="overflow:hidden;width:600px"><h1>some words</h1>` + end},
		{"another value for no definition", `<div style="overflow:hidden;width:600px"><h1 style="margin-bottom:var(--b, 16px)">some words</h1>` + end},
		{"no definition", `<div style="overflow:hidden;width:600px"><h1 style="margin-bottom:var(--b)">some words</h1>` + end},
		{"another variable below 0", `<div style="--A:-20px;overflow:hidden;width:600px"><h1 style="margin-bottom:var(--a)">some words</h1>` + end},
	})
}

func TestVarMargin(t *testing.T) {
	for _, c := range []struct{ val, want string }{
		{"var(--a)", "var(--a)"},
		{"var( --a , 0 )", "var(--a)"},
		{"0 auto var(--a) var(--B, 1em)", "var(--a --B)"},
		{"var(--a, 5%)", opaqueValue},
		{"var(--a, )", opaqueValue},
		{"var(--a, var(--b))", opaqueValue},
		{"calc(var(--a) + 1px)", opaqueValue},
		{"10% var(--a)", opaqueValue},
		{"env(a)", opaqueValue},
	} {
		if got := varMargin(c.val); got != c.want {
			t.Errorf("varMargin(%q) = %q, want %q", c.val, got, c.want)
		}
	}
}
