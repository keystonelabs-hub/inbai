// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"context"
	"errors"
	"runtime"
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

// manyBoxes is a mail with deep boxes in each other, as some builders of newsletters make them,
// with a short line in each and a product in the last one.
func manyBoxes(open, end string, deep int) string {
	const product = `<div style="overflow:hidden">Blue shoes<div style="padding-left:30%">29 euro</div></div>`
	return strings.Repeat(open+"New ", deep) + product + strings.Repeat(end, deep)
}

// The widths of boxes in boxes are worked out once, not again for each box around them: a page of a
// list with such messages takes little more memory than the steps that are counted for it. The
// memory is counted and not the time, which depends on the computer.
func TestBudgetCountsTheWidthsOfBoxesInBoxes(t *testing.T) {
	var page [][2]string
	for _, box := range [][3]string{
		{"floats", `<div style="overflow:hidden;float:left">`, "</div>"},
		{"rows", `<div style="display:flex"><div style="overflow:hidden">`, "</div></div>"},
		{"tables", `<table align="left"><tr><td style="overflow:hidden">`, "</table>"},
		{"lists", `<ul style="overflow:hidden;float:left"><li>`, "</ul>"},
	} {
		page = append(page, [2]string{box[0] + ", 45 deep", manyBoxes(box[1], box[2], 45)})
		if box[0] != "tables" { // those are deeper than a message may be
			page = append(page, [2]string{box[0] + ", 180 deep", manyBoxes(box[1], box[2], 180)})
		}
	}
	b := NewBudget(5)
	for i := range max(len(page), 25*fullSize>>20) { // fewer with the race detector
		mail := page[i%len(page)]
		left := b.left
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		texts, _, ok := b.Parts([]string{mail[1]})
		runtime.ReadMemStats(&after)
		if !ok || !strings.Contains(texts[0], "29 euro") {
			t.Fatalf("message %d, %s: %q, read %v", i, mail[0], texts, ok)
		}
		if made, steps := after.Mallocs-before.Mallocs, left-b.left; made > uint64(2*steps) || steps > maxSteps/3 {
			t.Errorf("message %d, %s: %d pieces of memory for %d steps", i, mail[0], made, steps)
		}
	}
}

// Laying out what is in a box one more time to see how wide the box is counts too. Nearly all the
// work for text in columns is that.
func TestBudgetCountsBoxesAsWideAsTheirText(t *testing.T) {
	src := []string{manyBoxes(`<div style="columns:2;overflow:hidden;float:left">`, "</div>", 45)}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, _, work := parts(src)
	runtime.ReadMemStats(&after)
	if made := after.Mallocs - before.Mallocs; made > uint64(8*work) {
		t.Errorf("%d pieces of memory for %d steps", made, work)
	}
}

// The rows and the columns of a grid are read once, and not again for each box in it.
func TestBudgetCountsTheRowsOfAGridOnce(t *testing.T) {
	const boxes = 1000
	work := func(rows, columns string) int {
		_, _, work := parts([]string{`<div style="overflow:hidden;width:600px;height:400px"><div style="display:grid;grid-template-rows:` + rows +
			`;grid-template-columns:` + columns + `">` + strings.Repeat("<div>Cup</div>", boxes) + `</div></div>`})
		return work
	}
	short := work("20px 20px", "100px 100px")
	for name, more := range map[string]int{
		"rows":    work(strings.Repeat("20px ", 190), "100px 100px"),
		"columns": work("20px 20px", "100px 100px "+strings.Repeat("0px ", 190)),
	} {
		if more-short > 10*boxes {
			t.Errorf("long list of %s: %d steps, and %d with a short one", name, more, short)
		}
	}
}

// cancelAfter cancels once Err has been checked left times.
type cancelAfter struct {
	context.Context
	left int
}

func (c *cancelAfter) Err() error {
	if c.left <= 0 {
		return context.Canceled
	}
	c.left--
	return nil
}

func TestPartsContextStopsWhenCancelled(t *testing.T) {
	done, cancel := context.WithCancel(context.Background())
	cancel()

	if docs, err := ParseContext(done, "<p>Hello</p>"); !errors.Is(err, context.Canceled) || docs != nil {
		t.Fatalf("ParseContext(done): %v, %v", docs, err)
	}
	if texts, removed, err := PartsContext(done, []string{"<p>Hello</p>"}); !errors.Is(err, context.Canceled) || texts != nil || !removed {
		t.Fatalf("PartsContext(done): %q, removed %v, %v", texts, removed, err)
	}
	b := NewBudget(1)
	start := b.left
	if texts, removed, ok, err := b.PartsContext(done, []string{"<p>Hello</p>"}); !errors.Is(err, context.Canceled) || texts != nil || !removed || ok || b.left != start {
		t.Fatalf("Budget.PartsContext(done): %q, removed %v, ok %v, left %d, %v", texts, removed, ok, b.left, err)
	}

	// Cancelling during HTML parsing stops before finishing the page.
	big := strings.Repeat("<p>some words</p>", 2000)
	if docs, err := ParseContext(&cancelAfter{Context: context.Background(), left: 4}, big); !errors.Is(err, context.Canceled) || docs != nil {
		t.Fatalf("ParseContext mid-parse: %v, %v", docs, err)
	}

	// Cancelling during style parsing stops before finishing the stylesheet.
	styled := "<style>" + strings.Repeat(".a{color:red}", 3000) + "</style><p class=a>Hello</p>"
	if texts, removed, err := PartsContext(&cancelAfter{Context: context.Background(), left: 6}, []string{styled}); !errors.Is(err, context.Canceled) || texts != nil || !removed {
		t.Fatalf("PartsContext mid-style: %q, removed %v, %v", texts, removed, err)
	}

	// Cancelling during layout stops partway through one message and leaves the budget intact.
	heavy := []string{"<style>.a{color:red}@media (max-width:600px){.a{color:blue}}</style>" + strings.Repeat("<p class=a>some words</p>", 2000)}
	_, _, full := parts(heavy)
	texts, removed, work, err := partsContext(&cancelAfter{Context: context.Background(), left: 20}, heavy)
	if !errors.Is(err, context.Canceled) || texts != nil || !removed {
		t.Fatalf("partsContext mid-walk: %q, removed %v, %v", texts, removed, err)
	}
	if work >= full/2 {
		t.Errorf("cancelled walk did %d steps, full message did %d", work, full)
	}
	texts, removed, ok, err := b.PartsContext(&cancelAfter{Context: context.Background(), left: 20}, heavy)
	if !errors.Is(err, context.Canceled) || texts != nil || !removed || ok || b.left != start {
		t.Fatalf("Budget.PartsContext mid-walk: %q, removed %v, ok %v, left %d, %v", texts, removed, ok, b.left, err)
	}
}
