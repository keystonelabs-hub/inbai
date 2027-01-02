// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"errors"
	"hash/maphash"
	"strconv"
	"strings"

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
	sum := uint64(0)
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
								w.gone, w.goneIn = map[*html.Node]bool{}, map[*html.Node]uint64{}
							}
							if !w.gone[cell] {
								sum += maphash.Comparable(onceSeed, cell)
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
	for ; n != nil && sum != 0; n = n.Parent {
		w.goneIn[n] += sum
	}
}

// inColumns starts table n, or a cell, which stands at p. A cell over all the columns is as
// wide as the table. Its lines are as wide too when the table leaves no room around its cells.
func (w *walker) inColumns(n *html.Node, cell bool, p *place) {
	if cell {
		if w.flow.tight && w.columns > 0 && w.span(n, "colspan") >= w.columns {
			w.flow.tight = p.before.tight
			if px, ok := w.betweenCells(n, 1); ok {
				w.flow.guess = p.before.guess || px != 0
				w.flow.hazy, w.flow.less = p.before.hazy, p.before.less+px
			}
		}
		p.single = w.single
		w.columns, w.single = 0, false
		return
	}
	w.columns, w.single = 0, false
	other := false
	for part := range n.ChildNodes() {
		other = other || part.Type == html.ElementNode && partOf(part.Data, "") != partRows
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
	w.single = !other && w.columns == 1
}

// span reads how many columns or rows an element takes.
func (w *walker) span(n *html.Node, name string) int {
	v, _ := attrOf(n, name)
	v = cssTrim(v)
	end := 0
	for end < len(v) && v[end] >= '0' && v[end] <= '9' {
		end++
	}
	if end == 0 {
		w.m.steps--
		return 1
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

// tableCols holds solved or unsolved column widths for the table being walked.
type tableCols struct {
	tableW   float64   // inner content width available to columns
	tableSet bool      // true when the table has an explicit width
	fixed    bool      // table-layout: fixed
	wider    bool      // a browser can make the table wider than tableW
	n        int       // column count
	spacing  float64   // the room between columns (0 when borders collapse)
	rowSpace tall      // the room between rows
	rowCount int       // number of tr rows seen so far
	odd      bool      // the last one is one that a browser makes: see walker.oddRow
	widths   []float64 // solved outer column widths (content+padding+border), nil if unsolved
	colAt    int       // next column index in the current row
	taken    []int     // remaining rowspan per column
}

// solveColumns computes column widths for table n when its width is known.
// A single-column table always stretches its sole column to the full table width, and under
// table-layout: fixed the table grows to a wider one.
// Under table-layout: fixed, when all columns have explicit widths summing to less than the
// table width, the remainder is shared across the columns.
func (w *walker) solveColumns(n *html.Node, c *computed, tableW float64, tableSet bool) *tableCols {
	cols := &tableCols{
		tableW:   tableW,
		tableSet: tableSet,
		fixed:    c.own[pTableLayout] == "fixed",
	}
	if !c.collapses {
		cols.spacing = c.cellGap.across.px
	}
	cols.rowSpace = c.rowRoom()
	// Count columns across colgroups and rows.
	var firstRow, firstHeadRow *html.Node
	var colNodes []*html.Node
	nCols := 0
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type != html.ElementNode {
			continue
		}
		switch ch.Data {
		case "colgroup":
			hasCol := false
			for col := ch.FirstChild; col != nil; col = col.NextSibling {
				if col.Type == html.ElementNode && col.Data == "col" {
					hasCol = true
					for range w.span(col, "span") {
						if len(colNodes) < maxColumns {
							colNodes = append(colNodes, col)
						}
					}
				}
			}
			if !hasCol {
				for range w.span(ch, "span") {
					if len(colNodes) < maxColumns {
						colNodes = append(colNodes, ch)
					}
				}
			}
		case "thead", "tbody", "tfoot":
			for row := ch.FirstChild; row != nil; row = row.NextSibling {
				if row.Type != html.ElementNode || row.Data != "tr" || !w.m.pay(1) {
					continue
				}
				if firstHeadRow == nil && ch.Data == "thead" {
					firstHeadRow = row
				}
				if firstRow == nil && ch.Data != "tfoot" {
					firstRow = row
				}
				count := 0
				for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
					if cell.Type == html.ElementNode && (cell.Data == "td" || cell.Data == "th") {
						count += w.span(cell, "colspan")
					}
				}
				nCols = max(nCols, count)
			}
		case "tr":
			if !w.m.pay(1) {
				return cols
			}
			if firstRow == nil {
				firstRow = ch
			}
			count := 0
			for cell := ch.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Type == html.ElementNode && (cell.Data == "td" || cell.Data == "th") {
					count += w.span(cell, "colspan")
				}
			}
			nCols = max(nCols, count)
		}
	}
	if len(colNodes) > nCols {
		nCols = len(colNodes)
	}
	cols.n = min(nCols, maxColumns)
	if !tableSet || cols.n == 0 {
		return cols
	}
	avail := max(0, tableW-cols.spacing*float64(cols.n+1))
	if cols.n == 1 {
		if firstRow != nil && cols.fixed {
			// Such a table is as wide as its column. A share of the table does not make it wider.
			for cell := range firstRow.ChildNodes() {
				if cell.Data != "td" && cell.Data != "th" {
					continue
				}
				if px, ok, _ := w.colWidth(cell, c, 0, true); ok && px > avail {
					c.wide += px - avail
					avail = px
				}
				break
			}
		}
		cols.widths = []float64{avail}
		return cols
	}
	if !cols.fixed || !w.m.pay(cols.n) {
		return cols
	}
	if firstHeadRow != nil {
		firstRow = firstHeadRow
	}
	raw := make([]float64, cols.n)
	has := make([]bool, cols.n)
	for i, col := range colNodes {
		if i >= cols.n {
			break
		}
		if px, ok, _ := w.colWidth(col, c, avail, false); ok {
			raw[i], has[i] = px, true
		}
	}
	if firstRow != nil {
		at := 0
		for cell := firstRow.FirstChild; cell != nil && at < cols.n; cell = cell.NextSibling {
			if cell.Type != html.ElementNode || (cell.Data != "td" && cell.Data != "th") {
				continue
			}
			span := w.span(cell, "colspan")
			if px, ok, _ := w.colWidth(cell, c, avail, true); ok {
				each := px / float64(span)
				for k := range span {
					if at+k < cols.n && !has[at+k] {
						raw[at+k], has[at+k] = each, true
					}
				}
			}
			at += span
		}
	}
	fixedSum, autoCount := 0.0, 0
	for i := range cols.n {
		if has[i] {
			fixedSum += raw[i]
		} else {
			autoCount++
		}
	}
	switch {
	case autoCount == 0 && fixedSum > 0 && fixedSum < avail:
		// Share remainder proportionally across all explicitly sized columns.
		for i := range cols.n {
			raw[i] = raw[i] * avail / fixedSum
		}
	case autoCount > 0:
		each := max(0, avail-fixedSum) / float64(autoCount)
		for i := range cols.n {
			if !has[i] {
				raw[i] = each
			}
		}
	}
	cols.widths = raw
	return cols
}

// colWidth reads an explicit width (px or % of avail) on a col, colgroup, td, or th without
// mutating walker layout state.
func (w *walker) colWidth(el *html.Node, tbl *computed, avail float64, isCell bool) (px float64, ok, known bool) {
	var p props
	w.hints(el, &p)
	f := w.match(el)
	for _, rs := range f.rules {
		state := w.state[rs.r.cond]
		if state == no {
			continue
		}
		if rs.r.unsure || rs.loose || state == maybe || rs.r.part != w.part {
			return 0, false, false
		}
		p.apply(rs.r.decls, rulePrio(rs.ruleSel), false)
	}
	p.apply(f.inline, prioInline, false)
	wv := p[pWidth]
	if !wv.set || wv.v == "" || wv.v == "auto" || globalWords[wv.v] {
		return 0, false, true
	}
	if wv.v == opaqueValue || wv.v == opaqueMore {
		return 0, false, false
	}
	l, valid := evalLength(wv.v, lenCtx{tbl.font, avail, tbl.rem, tbl.win})
	if !valid || l.v <= 0 {
		return 0, false, valid
	}
	px = l.v
	// The padding is part of a width that is a share of the table.
	if isCell && p[pBoxSizing].v != "border-box" && !strings.HasSuffix(wv.v, "%") {
		t := w.table(el)
		pad := 0.0
		for _, pr := range [2]prop{pPadLeft, pPadRight} {
			pv := p[pr]
			if pv.set && pv.v != "" {
				if pl, ok2 := evalLength(pv.v, lenCtx{tbl.font, avail, tbl.rem, tbl.win}); ok2 {
					pad += max(0, pl.v)
				}
			} else if t != nil {
				pad += t.padding.or(1)
			}
		}
		px += pad
	}
	return px, true, true
}

// enterCell adjusts c.wide (or marks c.wideUnsure) for cell n using the enclosing tableCols.
func (c *computed) enterCell(w *walker, n *html.Node) {
	cols := w.cols
	if cols == nil {
		return
	}
	if c.floats() || c.outOfFlow() {
		cols.wider = true // a browser keeps a place for it, so the cells after it stand elsewhere
		return
	}
	if len(cols.taken) < cols.n {
		grown := make([]int, cols.n)
		copy(grown, cols.taken)
		cols.taken = grown
	}
	at := cols.colAt
	for at < len(cols.taken) && cols.taken[at] > 0 {
		at++
	}
	if at > 0 && w.flow.broad { // a cell before it, in this row or one above
		w.flow.xBy = w.flow.xBy.plus(unknownMore)
	}
	cs := w.span(n, "colspan")
	rs := w.span(n, "rowspan")
	if rs > 1 {
		for k := range cs {
			if at+k < len(cols.taken) {
				cols.taken[at+k] = rs
			}
		}
	}
	cols.colAt = at + cs
	if !cols.tableSet {
		return
	}
	if cols.widths != nil && at < len(cols.widths) {
		if at > 0 { // there is room before the first column too
			c.colX, c.colGap = cols.spacing, cols.spacing
		}
		for _, w := range cols.widths[:at] {
			c.colX += w + cols.spacing
		}
		c.colSure = !cols.wider
		end := min(at+cs, len(cols.widths))
		colW := cols.spacing * float64(max(0, end-at-1))
		for k := at; k < end; k++ {
			colW += cols.widths[k]
		}
		innerW := max(0, colW-c.pad(pPadLeft)-c.pad(pPadRight))
		if v, st := c.px(pMaxWidth, cols.tableW); st == lenKnown {
			limit := v
			if c.own[pBoxSizing] == "border-box" {
				limit = max(0, v-c.pad(pPadLeft)-c.pad(pPadRight))
			}
			innerW = min(innerW, limit)
		}
		if innerW > c.wide || (cols.fixed && c.wide != innerW) {
			c.wide = innerW
			c.slim = min(c.slim, innerW)
			pw := innerW
			if c.own[pBoxSizing] == "border-box" {
				pw = colW
			}
			c.own[pWidth] = strconv.FormatFloat(pw, 'f', -1, 64) + "px"
		}
		return
	}
	if cols.widths == nil && cols.tableW > c.wide && w.flow.cut.right < infinite {
		c.wideUnsure = true
	}
}

// cellShare makes c.slim no more than the room that the other columns leave cell n, in a table
// that has a set width. The lines in the cell are then counted for a table that is that narrow.
func (w *walker) cellShare(n *html.Node, c *computed, depth int) {
	table, at := w.tableOf(n, depth)
	if table == nil || at >= depth || w.styles[at] == nil || c.floats() || c.outOfFlow() {
		return
	}
	in := w.styles[at]
	if in.own[pTableLayout] == "fixed" {
		return
	}
	if _, state := in.px(pWidth, 0); state != lenKnown || strings.Contains(in.own[pWidth], "%") {
		if _, state := in.px(pMaxWidth, 0); state != lenKnown || strings.Contains(in.own[pMaxWidth], "%") || !in.auto(pWidth) {
			return
		}
	}
	room := infinite
	if w.spare(at, func() { room = w.columnRoom(n, c, table, at) }) {
		c.slim = min(c.slim, max(0, room))
	}
}

// columnRoom is how wide cell n can be at most in a table with the style at w.styles[at], which is
// as wide as its style says when its columns have room, and as wide as its columns when not.
func (w *walker) columnRoom(n *html.Node, c *computed, table *html.Node, at int) float64 {
	in := w.styles[at]
	from, ok := w.cells(table).places[n]
	if !ok || w.span(n, "colspan") != 1 {
		return infinite
	}
	key := fitKey{table, in.wide, fitColumns, w.sizes.bare}
	list, ok := w.sizes.tracks[key]
	if !ok {
		w.tableFit(table, in, at)
		if list = w.sizes.tracks[key]; list == nil {
			w.sizes.tracks[key] = []track{}
		}
	}
	if from >= len(list) {
		return infinite
	}
	left, own := in.slim, list[from]
	if table.Data == "table" && !in.collapses && in.cellGap.across.by == (rates{}) {
		left -= in.cellGap.across.px * float64(len(list)+1)
	}
	for i, t := range list {
		if t.rest || t.high >= infinite {
			return infinite
		}
		if i == from {
			continue
		}
		least := t.held * (1 - narrowLetters)
		if own.firm == 0 { // a column with a width gets it before this one gets more than it needs
			least = max(least, t.firm)
		}
		left -= least
	}
	room, _ := w.cellRoom(n, c)
	return max(own.held, left) - c.pad(pPadLeft) - c.pad(pPadRight) - room
}
