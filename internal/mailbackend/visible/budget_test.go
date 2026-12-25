// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"slices"
	"strings"
	"testing"
)

func TestBudgetIsSharedByMessages(t *testing.T) {
	src := []string{"<style>.a{color:red}</style>" + strings.Repeat("<p class=a>some words</p>", 200), "<p>more"}
	want, _, work := parts(src)
	if work <= 200 || work > maxSteps/10 {
		t.Fatalf("one message took %d steps", work)
	}
	b := &Budget{left: 2*work + 1}
	for i, read := range []bool{true, true, true, false, false} {
		texts, removed, ok := b.Parts(src)
		if ok != read || removed == read || len(texts) != 2 || slices.Equal(texts, want) != read {
			t.Errorf("message %d: %q, removed %v, read %v", i, texts, removed, ok)
		}
		if !ok && strings.Join(texts, "") != "" {
			t.Errorf("message %d: %q, want no text", i, texts)
		}
	}
}

// Each kind of work takes from the budget, also in a message that is not read in full.
func TestBudgetCountsTheWork(t *testing.T) {
	page := strings.Repeat("<p>x", 2000)
	_, _, plain := parts([]string{page})
	for name, src := range map[string]string{
		"parser":        strings.Repeat("<div>", 400) + page,
		"rules":         "<style>" + strings.Repeat("b+p{color:red}", 20) + "</style>" + page,
		"screens":       "<style>@media (max-width:600px){p{color:red}}</style>" + page,
		"nested deeper": strings.Repeat("<div>", 600) + page,
	} {
		if _, _, work := parts([]string{src}); work < plain*5/4 {
			t.Errorf("%s: %d steps, and %d without it", name, work, plain)
		}
	}
}

// A mail with an offset is read in more windows than one, and that is far from all the work a
// message can take.
func TestBudgetIsEnoughForManyOffsets(t *testing.T) {
	row := func(style string) string {
		return `<table width="600" align="center" cellpadding="0" cellspacing="0"><tr><td width="300" style="padding:10px">` +
			`<span style="` + style + `">New</span> <b>Shoes</b><br>Now in all sizes and colours.</td>` +
			`<td width="300" style="padding:10px"><a href="https://example.com/shoes">See them all</a></td></tr></table>`
	}
	plain, _, less := parts([]string{strings.Repeat(row("color:#b00"), 400)})
	texts, removed, work := parts([]string{strings.Repeat(row("position:relative;left:4px"), 400)})
	if removed || !slices.Equal(texts, plain) || work <= less || work > maxSteps/10 {
		t.Errorf("removed %v, %d of %d letters, %d steps and %d without the offsets", removed, len(texts[0]), len(plain[0]), work, less)
	}
}
