// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"errors"
	"strconv"

	"golang.org/x/net/html"
)

// maxColumns is how many columns of a table are looked at.
const maxColumns = 1000

// collapsedCells adds to w.gone the cells of table n that stand in a collapsed column. c
// and alts are the styles the table may have.
func (w *walker) collapsedCells(n *html.Node, c *computed, alts []computed) {
	collapsed := make([]bool, 0, 8)
	any := false
	add := func(col *html.Node, own *computed, alts []computed) {
		gone := own.collapsed
		for i := range alts {
			gone = gone || alts[i].collapsed
		}
		any = any || gone
		for range w.span(col, "span") {
			collapsed = append(collapsed, gone)
		}
	}
	for g := range n.ChildNodes() {
		if g.Type != html.ElementNode || g.Data != "colgroup" {
			continue
		}
		w.m.read(g)
		group, groupAlts, hide := w.style(g, c, alts)
		if hide {
			continue // it makes no columns
		}
		cols := false
		for col := range g.ChildNodes() {
			if col.Type != html.ElementNode || col.Data != "col" {
				continue
			}
			cols = true
			w.m.read(col)
			if own, ownAlts, hide := w.style(col, &group, groupAlts); !hide {
				add(col, &own, ownAlts)
			}
		}
		if !cols {
			add(g, &group, groupAlts)
		}
	}
	if !any {
		return
	}
	collapsed = collapsed[:min(len(collapsed), maxColumns)]
	for part := range n.ChildNodes() {
		if part.Type != html.ElementNode || !w.m.pay(len(collapsed)/16) {
			continue
		}
		// taken is for how many more rows a cell from a row above fills each column.
		taken := make([]int, len(collapsed))
		for row := range part.ChildNodes() {
			if row.Type != html.ElementNode || row.Data != "tr" || !w.m.pay(len(taken)/16) {
				continue
			}
			at := 0
			for cell := range row.ChildNodes() {
				if cell.Type != html.ElementNode || (cell.Data != "td" && cell.Data != "th") {
					continue
				}
				for at < len(taken) && taken[at] > 0 {
					at++
				}
				rows := w.span(cell, "rowspan")
				if v, _ := attrOf(cell, "rowspan"); cssTrim(v) == "0" {
					rows = 1 << 16 // down to the end of this part of the table
				}
				for range w.span(cell, "colspan") {
					if at < len(taken) {
						if collapsed[at] {
							if w.gone == nil {
								w.gone = map[*html.Node]bool{}
							}
							w.gone[cell] = true
						}
						taken[at] = rows
					}
					at++
				}
			}
			for i := range taken {
				taken[i] = max(0, taken[i]-1)
			}
		}
	}
}

// inColumns starts table n, or a cell, which stands at p. A cell over all the columns is as
// wide as the table. Its lines are as wide too when the table leaves no room around its cells.
func (w *walker) inColumns(n *html.Node, cell bool, p *place) {
	if cell {
		if w.flow.tight && w.columns > 0 && w.span(n, "colspan") >= w.columns {
			w.flow.tight = p.before.tight
			if px, ok := w.betweenCells(n, 1); ok && px == 0 {
				w.flow.guess = p.before.guess
			}
		}
		w.columns = 0
		return
	}
	w.columns = 0
	for part := range n.ChildNodes() {
		for row := range part.ChildNodes() {
			if !w.m.pay(1) {
				return
			}
			count := 0
			for cell := range row.ChildNodes() {
				if cell.Type == html.ElementNode {
					count += w.span(cell, "colspan")
				}
			}
			w.columns = max(w.columns, count)
		}
	}
}

// span reads how many columns or rows an element takes.
func (w *walker) span(n *html.Node, name string) int {
	v, _ := attrOf(n, name)
	v = cssTrim(v)
	end := 0
	for end < len(v) && v[end] >= '0' && v[end] <= '9' {
		end++
	}
	count, err := strconv.Atoi(v[:end])
	if errors.Is(err, strconv.ErrRange) {
		count = maxColumns
	} else if err != nil || count < 1 {
		count = 1
	}
	count = min(count, maxColumns)
	w.m.steps -= count
	return count
}
