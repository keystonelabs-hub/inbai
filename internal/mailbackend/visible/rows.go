// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"strings"

	"golang.org/x/net/html"
)

// This file moves what is in the cells of a table down. The flow sets it at the top of its row.
// How high the row is, and so where a cell stands that is lower than it, is known only when the
// row or the table has been read. Text that is cut off there is taken out again.

// rise is where in its row what is in a cell stands.
type rise uint8

const (
	riseBaseline rise = iota // so that its first line ends where those of the others do
	riseTop
	riseMiddle
	riseBottom
)

// riseOf reads the vertical-align v of an element.
func riseOf(tag, v string, parent *computed) rise {
	switch v {
	case "top":
		return riseTop
	case "middle":
		return riseMiddle
	case "bottom", opaqueValue: // when it is not known, the one that is the furthest down
		return riseBottom
	case "":
		switch tag {
		case "tbody", "thead", "tfoot":
			return riseMiddle
		case "tr", "td", "th":
			return parent.rise
		}
	}
	return riseBaseline
}

// riseIn reads the align-content v of a cell, which goes before its vertical-align in the mail
// apps that know it there. It is riseBaseline when it says nothing about that.
func riseIn(v string) rise {
	switch justifyFactor(v, false) {
	case 0.5:
		return riseMiddle
	case 1:
		return riseBottom
	}
	return riseBaseline
}

// rows are the rows of a table so far.
type rows struct {
	rows       []tableRow
	cells      []tableCell
	open       bool // the next cell goes in the last row
	tableY0    float64
	tableY0By  rates
	group      int
	groupOrder int
	hasHead    bool
	hasFoot    bool
	hasSpan    bool
	rowSpace   tall // the room between the rows
	odd        bool // something in the first row is no cell, or no longer
}

type tableRow struct {
	high      tall
	over      tall // the part of a cell in this row and others that the others leave to this one
	set       bool // it has a height of its own
	group     int
	order     int // -2 top caption, -1 first thead, 0 body, 1 first tfoot, 2 bottom caption
	isCaption bool
	y0        float64 // start of the row relative to tableY0 during the walk
	y0By      rates
}

// higher is the height of the higher one of two boxes.
func higher(a, b tall) tall {
	if b.px > a.px {
		a, b = b, a
	}
	by := a.by.or(b.by)
	by[2] = rate{a.by[2].lo, max(a.by[2].hi, b.by[2].hi-(a.px-b.px))}
	return tall{a.px, by}
}

func (t tall) plus(o tall) tall { return tall{t.px + o.px, t.by.plus(o.by)} }

type tableCell struct {
	inBox
	beside    tall // how high the row is without it
	row, span int
	rise      rise
	from, to  int // its part of walker.marks
	found     *found
	unsure    bool // where it stands in its row is not known for sure
	empty     bool // nothing in it takes room up or down
}

// mark is a piece of text on one line, in a cell.
type mark struct {
	at, label int // where it starts in writer.b, and in the label of the link around it
	link      *link
	y         float64 // the middle of the line
	by        *rates  // how fast that moves with the window, or nil
	cut       bool    // it is cut off
	free      bool    // no end around it cuts it off, also when one cuts off the table it is in
	on        onLine  // its line: see line.go
}

// marked is true when the pieces of text are noted, because they can turn out to be lower.
func (f *flow) marked() bool { return f.pieces || f.on && f.cut.bottom < infinite }

// mark notes the piece of text that is about to be written.
func (w *walker) mark() {
	if !w.flow.marked() || !w.m.pay(1) {
		return
	}
	m := mark{at: len(w.out.b), link: w.link, y: w.flow.piece.px, free: math.IsInf(w.flow.cut.bottom, 1), on: w.flow.pieceOn}
	if m.link != nil {
		m.label = len(m.link.label)
	}
	if by := w.flow.piece.by; by != (rates{}) {
		if n := len(w.marks); n > 0 && w.marks[n-1].by != nil && *w.marks[n-1].by == by {
			m.by = w.marks[n-1].by
		} else {
			m.by = &by
		}
	}
	w.marks = append(w.marks, m)
}

type tablePart uint8

const (
	partNone tablePart = iota
	partTable
	partRows
	partRow
	partCell
	partCaption
)

func partOf(tag, display string) tablePart {
	first := display
	if i := strings.IndexByte(display, ' '); i >= 0 {
		first = display[:i]
	}
	switch {
	case first == "table-cell", first == "" && (tag == "td" || tag == "th"):
		return partCell
	case first == "table-caption", first == "" && tag == "caption":
		return partCaption
	case first == "table", first == "inline-table", first == "" && tag == "table":
		return partTable
	case first == "table-row", first == "" && tag == "tr":
		return partRow
	case strings.HasPrefix(first, "table-") && strings.HasSuffix(first, "-group"),
		first == "" && (tag == "tbody" || tag == "thead" || tag == "tfoot"):
		return partRows
	}
	return partNone
}

// tableScope holds the state of an active table part started by inTable.
type tableScope struct {
	active bool
	kind   tablePart
	n      *html.Node
	c      *computed
	p      place
	outer  *rows
	t      *rows
	cell   tableCell
}

// inTable starts a part of a table, which stands at p, and returns what ends it, with what
// was in it.
func (w *walker) inTable(n *html.Node, c *computed, alts []computed, p *place) tableScope {
	kind := partOf(n.Data, c.own[pDisplay])
	if t := w.rows; t != nil && w.flow.on && (kind == partNone || c.floats() || c.outOfFlow()) && c.boxed(n.Data) {
		// A browser makes a row and a cell around it, or a cell in the row it is in.
		t.odd = t.odd || len(t.rows) == 0 || t.open && len(t.rows) == 1
		t.open = false
	}
	cut := p.before.cut.bottom
	if c.outOfFlow() {
		cut = w.flow.cut.bottom
	}
	if kind == partNone || w.sizing || kind != partTable && (c.floats() || c.outOfFlow()) || !w.reread.sizes && (!p.before.on || w.rows == nil && math.IsInf(cut, 1)) {
		return tableScope{}
	}
	outer := w.rows
	if w.rows == nil || kind == partTable {
		w.rows = &rows{tableY0: w.flow.y, tableY0By: w.flow.yBy}
	}
	t := w.rows
	cell := tableCell{from: len(w.marks), rise: c.rise}
	switch kind {
	case partTable:
		t.tableY0, t.tableY0By = w.flow.y, w.flow.yBy
		if w.cols != nil {
			t.rowSpace = w.cols.rowSpace
		}
	case partCell:
		for i := range alts {
			if alts[i].rise != c.rise {
				cell.rise, cell.unsure = max(cell.rise, alts[i].rise, riseMiddle), true
			}
		}
		if to := riseIn(c.own[pAlignContent]); to != riseBaseline && to != cell.rise {
			cell.rise, cell.unsure = max(cell.rise, to), true
		}
		w.rows, w.flow.pieces = nil, true
	case partCaption:
		w.rows, w.flow.pieces = nil, true
	case partRow:
		_, set := c.size(pHeight)
		t.rows, t.open = append(t.rows, tableRow{
			high:  tall{c.minH, c.heightBy},
			set:   set || c.minH > 0,
			group: t.group,
			order: t.groupOrder,
			y0:    p.y - t.tableY0,
			y0By:  p.yBy.since(t.tableY0By),
		}), true
	case partRows:
		if outer == nil { // a browser makes a table around them
			t.rowSpace = c.rowRoom()
		}
		t.group++
		t.open = false
		first, _, _ := strings.Cut(c.own[pDisplay], " ")
		isHead := first == "table-header-group" || (first == "" && n.Data == "thead")
		isFoot := first == "table-footer-group" || (first == "" && n.Data == "tfoot")
		switch {
		case isHead && !t.hasHead:
			t.groupOrder, t.hasHead = -1, true
		case isFoot && !t.hasFoot:
			t.groupOrder, t.hasFoot = 1, true
		default:
			t.groupOrder = 0
		}
	default:
		t.open = false
	}
	return tableScope{
		active: true,
		kind:   kind,
		n:      n,
		c:      c,
		p:      *p,
		outer:  outer,
		t:      t,
		cell:   cell,
	}
}

func (s *tableScope) end(w *walker, in inBox) {
	if !s.active {
		return
	}
	kind, n, c, p, outer, t, cell := s.kind, s.n, s.c, s.p, s.outer, s.t, s.cell
	var extra tall
	switch kind {
	case partCell:
		if !t.open {
			t.rows, t.open = append(t.rows, tableRow{
				group: t.group,
				order: t.groupOrder,
				y0:    p.y - t.tableY0,
				y0By:  p.yBy.since(t.tableY0By),
			}), true
		}
		cell.row, cell.span = len(t.rows)-1, w.span(n, "rowspan")
		if v, _ := attrOf(n, "rowspan"); cssTrim(v) == "0" && w.m.pay(maxColumns) {
			cell.span = maxColumns
		}
		if cell.span > 1 {
			t.hasSpan = true
			// Defer a spanning cell's height until settle so subsequent rows are not
			// pushed down prematurely by its entire height.
			if p.side && !c.floats() && !c.outOfFlow() && w.flow.on {
				w.flow.low = p.before.low
				w.flow.lineBy, w.flow.lined, w.flow.lineSrc = p.before.lineBy, p.before.lined, p.before.lineSrc
			}
		}
		cell.inBox, cell.to, cell.found = in, len(w.marks), w.reread.boxes[n]
		cell.empty = in.full.px <= c.pad(pPadTop)+c.pad(pPadBottom)+tinyPx
		for i := len(t.cells) - 1; i >= 0 && t.cells[i].to > cell.from; i-- { // some of it was left out
			t.cells[i].to = cell.from
		}
		t.cells = append(t.cells, cell)
	case partCaption:
		order := -2
		if c.captionDown {
			order = 2
		}
		t.rows = append(t.rows, tableRow{
			high:      in.high,
			set:       true,
			group:     -1,
			order:     order,
			isCaption: true,
			y0:        p.y - t.tableY0,
			y0By:      p.yBy.since(t.tableY0By),
		})
		cell.row, cell.span, cell.rise = len(t.rows)-1, 1, riseTop
		cell.inBox, cell.to, cell.found = in, len(w.marks), w.reread.boxes[n]
		for i := len(t.cells) - 1; i >= 0 && t.cells[i].to > cell.from; i-- {
			t.cells[i].to = cell.from
		}
		t.cells = append(t.cells, cell)
		t.open = false
	case partRow:
		if t.open = false; c.maybe != nil {
			t.rows[len(t.rows)-1].high = in.high
		}
	case partRows:
		t.groupOrder = 0
		t.group++
		t.open = false
	default:
		extra, t.open = in.spare, false
	}
	if w.rows = outer; outer == nil || kind == partTable {
		var tbl *html.Node
		if kind == partTable {
			tbl = n
		}
		if c.outOfFlow() { // it has ends of its own, and nothing around it is as high as it is
			around := w.flow
			w.flow.cut.bottom, w.flow.cutBy.bottom = in.end, in.endBy
			w.settle(t, extra, tbl, c, p)
			w.flow = around
		} else {
			w.settle(t, extra, tbl, c, p)
		}
	}
	if outer == nil && !w.flow.marked() {
		w.marks = w.marks[:0] // no cell is left that can move them
	}
}

// captions is how high the captions of the table are.
func (t *rows) captions() (high tall) {
	for i := range t.rows {
		if t.rows[i].isCaption {
			high = high.plus(t.rows[i].high)
		}
	}
	return high
}

// sill is the highest and the lowest place where the letters beside the table c can stand, when
// it stands in a line. They stand where the first line does of the cells in the first row that
// are placed by it. Without such a cell, mail apps take a place from there to the end of the row,
// and when nothing is in the row some take the end of the table, which is then infinite here.
// It is nil when that is not known.
func (t *rows) sill(c *computed, m *matcher) *[2]float64 {
	if t.odd || !m.pay(len(t.rows)+len(t.cells)) {
		return nil
	}
	first, at := -1, t.rowSpace // the first row that is seen, and how far down it starts
	visual, reordered := t.visualOrder()
	for _, i := range visual {
		if !t.rows[i].isCaption {
			first = i
			break
		}
		at = at.plus(t.rows[i].high)
	}
	if first < 0 {
		return nil
	}
	row := &t.rows[first]
	if !reordered {
		at = tall{row.y0, row.y0By}
	}
	high, by, lined, led, empty := row.high, at.by, false, false, true
	for i := range t.cells {
		c := &t.cells[i]
		if c.row != first {
			continue
		}
		if c.unsure {
			return nil
		}
		high = higher(high, c.high)
		lined, led, empty = lined || c.rise == riseBaseline, led || !math.IsInf(c.head, -1), empty && c.empty
	}
	if by = by.plus(high.by); by[0] != (rate{}) || by[1] != (rate{}) || by.unknown() {
		return nil
	}
	if !lined && (c.minH > 0 || c.heightBy != (rates{}) || c.maybe != nil) {
		return nil // the row can be higher, and what is in it lower
	}
	up, down := infinite, high.px
	switch {
	case !led:
		if up, lined = 0, false; empty {
			down = infinite
		}
	case lined:
		up, down = -infinite, 0
	}
	for i := range t.cells {
		switch c := &t.cells[i]; {
		case c.row != first:
		case lined && c.rise != riseBaseline:
		case lined && math.IsInf(c.head, -1): // its end is used
			down = max(down, c.full.px)
		case lined:
			up, down = max(up, c.head), max(down, c.head)
		case math.IsInf(c.head, -1), c.span > 1:
			up = 0
		default:
			up = min(up, c.head)
		}
	}
	top := t.tableY0 + at.px
	return &[2]float64{top + max(0, up) + min(0, by[2].lo), top + max(0, up, down) + max(0, by[2].hi)}
}

// high works out how high the rows of t are, returning whether any spanning cell had an
// unknown height or spanned a row with an unknown height.
func (t *rows) high() (unknownSpan bool) {
	for i := range t.cells {
		c := &t.cells[i]
		if t.rows[c.row].isCaption {
			c.span = 1
			continue
		}
		end := c.row + 1
		for end < len(t.rows) && end-c.row < c.span && t.rows[end].group == t.rows[c.row].group && !t.rows[end].isCaption {
			end++
		}
		c.span = end - c.row
	}
	for from := 0; from < len(t.cells); {
		row, to := &t.rows[t.cells[from].row], from
		for before := row.high; to < len(t.cells) && t.cells[to].row == t.cells[from].row; to++ {
			c := &t.cells[to]
			if c.beside = before; c.span == 1 {
				before = higher(before, c.high)
			}
		}
		for i := to - 1; i >= from; i-- {
			c := &t.cells[i]
			if c.beside = higher(c.beside, row.high); c.span == 1 {
				row.high = higher(row.high, c.high)
			}
		}
		from = to
	}
	// Distribute extra height from a cell spanning multiple rows across those rows when all
	// spanned heights are known. When any height is unknown, keep the conservative rule that
	// places the remainder in the first row.
	for _, c := range t.cells {
		if c.span == 1 {
			continue
		}
		spanned := t.rows[c.row : c.row+c.span]
		var sum tall
		unknown := c.high.by.unknown()
		hasFree := false
		for _, r := range spanned {
			sum = sum.plus(r.high)
			unknown = unknown || r.high.by.unknown()
			hasFree = hasFree || !r.set
		}
		extra := tall{c.high.px - sum.px, c.high.by.minus(sum.by)}
		if extra.px <= 0 && !extra.by.unknown() {
			continue
		}
		if unknown {
			unknownSpan = true
			var under tall
			for _, r := range spanned[1:] {
				under = under.plus(r.high)
			}
			row := &t.rows[c.row]
			row.over = higher(row.over, tall{c.high.px - under.px, c.high.by.minus(under.by)})
			continue
		}
		if extra.px <= 0 {
			continue
		}
		count, weightSum := 0, 0.0
		for _, r := range spanned {
			if !hasFree || !r.set {
				count++
				weightSum += r.high.px
			}
		}
		for i := range spanned {
			r := &spanned[i]
			if hasFree && r.set {
				continue
			}
			eq := extra.px / float64(count)
			prop := eq
			if weightSum > 0 {
				prop = extra.px * r.high.px / weightSum
			}
			add := tall{px: r.high.px + prop, by: r.high.by}
			if eq != prop {
				lo, hi := min(eq, prop), max(eq, prop)
				add.by[2] = add.by[2].plus(rate{lo - prop, hi - prop})
			}
			r.over = higher(r.over, add)
		}
	}
	for i := range t.rows {
		t.rows[i].high = higher(t.rows[i].high, t.rows[i].over)
	}
	return unknownSpan
}

// visualOrder returns the row indices in visual top-to-bottom order (top captions, first
// thead, body rows, first tfoot, bottom captions) and whether that differs from source order.
func (t *rows) visualOrder() (order []int, reordered bool) {
	order = make([]int, len(t.rows))
	for i := range order {
		order[i] = i
	}
	for i := 1; i < len(order); i++ {
		idx := order[i]
		ord := t.rows[idx].order
		j := i - 1
		for j >= 0 && t.rows[order[j]].order > ord {
			order[j+1] = order[j]
			j--
			reordered = true
		}
		order[j+1] = idx
	}
	return order, reordered
}

// settle moves the cells of t to where they stand, now that it is known how high its rows are.
// extra is how much higher than its rows the table is.
func (w *walker) settle(t *rows, extra tall, table *html.Node, tblStyle *computed, p place) {
	if len(t.cells) == 0 || !w.m.pay(len(t.rows)+len(t.cells)) {
		return
	}
	unknownSpan := t.high()
	visual, reordered := t.visualOrder()
	// The rows without a height of their own share what is left, the higher ones more of it.
	// Captions do not take spare height from the table when there are table rows.
	free, hasRows, sum := false, false, 0.0
	for _, r := range t.rows {
		if !r.isCaption {
			hasRows = true
			free = free || !r.set
		}
	}
	part := func(r tableRow) float64 {
		if (r.isCaption && hasRows) || (r.set && free) {
			return 0
		}
		return r.high.px + 1
	}
	for _, r := range t.rows {
		sum += part(r)
	}
	type start struct {
		y     tall
		moved tall    // how much of that comes from extra
		first float64 // the most that a first line in the row takes
	}
	starts := make([]start, len(t.rows)+1)
	ends := make([]start, len(t.rows))
	var cur start
	var exactTotal float64
	var totalBy rates
	nonCaption := 0
	for _, idx := range visual {
		r := t.rows[idx]
		times := 0.0
		if sum > 0 {
			times = part(r) / sum
		}
		more := tall{extra.px * times, extra.by.times(times, times)}
		if !r.isCaption && t.rowSpace != (tall{}) {
			cur.y = cur.y.plus(t.rowSpace)
			exactTotal, totalBy = exactTotal+t.rowSpace.px, totalBy.plus(t.rowSpace.by)
			nonCaption++
		}
		starts[idx] = cur
		next := start{
			y:     tall{cur.y.px + r.high.px + more.px, cur.y.by.plus(r.high.by).plus(more.by)},
			moved: tall{cur.moved.px + more.px, cur.moved.by.plus(more.by)},
		}
		ends[idx] = next
		exactTotal += r.high.px + more.px
		if unknownSpan || r.high.by.unknown() || more.by.unknown() {
			totalBy = totalBy.plus(r.high.by).plus(more.by)
		}
		cur = next
	}
	if nonCaption > 0 {
		cur.y = cur.y.plus(t.rowSpace)
		exactTotal, totalBy = exactTotal+t.rowSpace.px, totalBy.plus(t.rowSpace.by)
	}
	starts[len(t.rows)] = cur

	// If spanning cells had their height deferred during the walk, advance the enclosing flow
	// and cached table height to the true settled height.
	if table != nil && t.hasSpan && !p.side && w.flow.on {
		padY := tblStyle.pad(pPadTop) + tblStyle.pad(pPadBottom)
		padBy := tblStyle.rate(pPadTop, false).plus(tblStyle.rate(pPadBottom, false))
		newHigh := tblStyle.fit(tall{exactTotal + padY, totalBy.plus(padBy)})
		newEnd := p.y + tblStyle.zoomedBy(newHigh.px)
		if newEnd > w.flow.y {
			w.flow.y, w.flow.low = newEnd, max(w.flow.low, newEnd)
		}
		if newHigh.by.unknown() {
			w.flow.yBy = w.flow.yBy.or(p.yBy.plus(newHigh.by))
		}
		if h := w.reread.boxes[table]; h != nil && w.reread.sizes {
			h.high = higher(h.high, newHigh)
		}
	}

	for i := range t.cells {
		c := &t.cells[i]
		if math.IsInf(c.first, -1) { // without a line, its end is used
			c.first = c.full.px
		}
		if c.rise == riseBaseline {
			starts[c.row].first = max(starts[c.row].first, c.first)
		}
	}
	f := &w.flow
	first := len(w.marks) // of those that are cut off
	covers := make([]float64, len(t.rows))
	for _, c := range t.cells {
		if c.found != nil {
			covers[c.row] = max(covers[c.row], c.found.cover)
		}
	}
	// Precompute rows displaced below rows that appeared after them in source order when any of
	// those rows have unknown height.
	var displacedUnknown []bool
	if reordered && f.cut.bottom < infinite {
		displacedUnknown = make([]bool, len(t.rows))
		for pos, idx := range visual {
			for _, prev := range visual[:pos] {
				if prev > idx && t.rows[prev].high.by.unknown() {
					displacedUnknown[idx] = true
					break
				}
			}
		}
	}
	for _, c := range t.cells {
		at, end := &starts[c.row], &ends[c.row+c.span-1]
		if h := c.found; h != nil && w.reread.sizes { // a cell is as high as its rows
			h.high = higher(h.high, tall{end.y.px - at.y.px, end.y.by.since(at.y.by)})
			h.cover = max(h.cover, covers[c.row])
		}
		if c.to = min(c.to, len(w.marks)); c.from >= c.to { // some of it was left out
			continue
		}
		if displacedUnknown != nil && displacedUnknown[c.row] {
			if !w.m.pay(c.to - c.from) {
				return
			}
			for i := c.from; i < c.to; i++ {
				w.marks[i].cut = true
			}
			first = min(first, c.from)
			continue
		}
		rowShift := 0.0
		if reordered || t.hasSpan {
			rowShift = at.y.px - t.rows[c.row].y0
		}
		down, times := at.first-c.first, 0.0
		switch c.rise {
		case riseTop:
			down = 0
		case riseMiddle:
			times = 0.5
		case riseBottom:
			times = 1
		case riseBaseline:
			if c.beside.by.unknown() { // the first line beside it can be anywhere
				times = 1
			}
		}
		downBy := at.moved.by
		if times > 0 {
			left := higher(tall{}, tall{end.y.px - at.y.px - c.full.px, end.y.by.since(at.y.by).minus(c.full.by)})
			if c.span == 1 { // it is as high as its row, unless something beside it is higher
				rest := tall{end.y.px - at.y.px - t.rows[c.row].high.px, end.moved.by.minus(at.moved.by)}
				beside := higher(c.beside, t.rows[c.row].over)
				left = higher(c.spare, tall{beside.px - c.full.px, beside.by.minus(c.full.by)}).plus(rest)
			}
			down = left.px * times
			downBy = downBy.plus(left.by.times(times, times))
		}
		down = rowShift + at.moved.px + max(0, down)
		if down == 0 && downBy == (rates{}) {
			continue
		}
		if !w.m.pay(c.to - c.from) {
			return
		}
		for i := c.from; i < c.to; i++ {
			m, by := &w.marks[i], downBy
			if reordered || t.hasSpan {
				base := t.tableY0By.plus(at.y.by)
				if m.by != nil {
					intra := (*m.by).since(t.tableY0By.plus(t.rows[c.row].y0By))
					by = base.plus(intra).plus(downBy)
				} else {
					by = base.plus(downBy)
				}
			} else if m.by != nil {
				by = by.plus(*m.by)
			}
			if m.y += down; by != (rates{}) {
				m.by = &by
			}
			dip := tblStyle.win.dip(f.cutBy.bottom.size.minus(by.since(f.cutBy.bottom.at)))
			if room := f.cut.bottom - m.y; !m.free && (room <= 0 || (dip > 0 && room < dip)) {
				m.cut, first = true, min(first, i)
				continue
			}
			f.sink(m.y, by)
		}
	}
	if first < len(w.marks) {
		w.takeOut(first)
	}
}

// takeOut takes the text of the marks that are cut off out again. first is the first of them.
func (w *walker) takeOut(first int) {
	b, addrs, said, marks := w.out.b, w.out.addrs, w.out.said, w.marks[first:]
	at := marks[0].at // where what is kept goes
	next := len(addrs)
	for next > 0 && addrs[next-1].start >= at {
		next--
	}
	told := len(said)
	for told > 0 && said[told-1].at >= at {
		told--
	}
	var label []byte
	named := 0 // where what is kept of the label goes
	if w.link != nil {
		label = w.link.label
		named = len(label)
		for i := len(marks) - 1; i >= 0; i-- {
			if marks[i].link == w.link {
				named = marks[i].label
			}
		}
	}
	if !w.m.pay((len(b)-at+len(label)-named)/16 + len(addrs) - next + (len(said)-told)/8 + len(marks)) {
		return
	}
	w.removed = true
	w.cuts++
	w.out.addrs, w.out.said, w.marks = addrs[:next], said[:told], w.marks[:first]
	for i, m := range marks {
		from, end := m.at, len(b)
		if i+1 < len(marks) {
			end = marks[i+1].at
		}
		if m.cut { // the line breaks before it stay
			end = from
			for end < len(b) && b[end] == '\n' {
				end++
			}
			if i+1 < len(marks) {
				end = min(end, marks[i+1].at)
			}
		} else if from < end && (at == 0 || b[at-1] == '\n') && (b[from] == ' ' || b[from] == '\t') {
			from++ // no space at the start of a line
		}
		moved := from - at
		m.at = at
		at += copy(b[at:], b[from:end])
		for ; next < len(addrs) && (i+1 == len(marks) || addrs[next].start < marks[i+1].at); next++ {
			if a := addrs[next]; !m.cut {
				w.out.addrs = append(w.out.addrs, address{a.start - moved, a.end - moved, a.image})
			}
		}
		for ; told < len(said) && (i+1 == len(marks) || said[told].at < marks[i+1].at); told++ {
			if p := said[told]; !m.cut {
				w.out.said = append(w.out.said, piece{max(m.at, p.at-moved), p.n, p.part})
			}
		}
		if m.link != nil && m.link == w.link {
			from, end := m.label, len(label)
			for _, l := range marks[i+1:] {
				if l.link == w.link {
					end = l.label
					break
				}
			}
			if m.label = named; !m.cut {
				named += copy(label[named:], label[from:end])
			}
		}
		if !m.cut {
			w.marks = append(w.marks, m)
		}
	}
	w.out.b = b[:at]
	if label != nil {
		w.link.label = label[:named]
	}
}
