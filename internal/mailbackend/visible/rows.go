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

// rows are the rows of a table so far.
type rows struct {
	rows  []tableRow
	cells []tableCell
	open  bool // the next cell goes in the last row
}

type tableRow struct {
	high tall
	over tall // the part of a cell in this row and others that the others leave to this one
	set  bool // it has a height of its own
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
}

// mark is a piece of text on one line, in a cell.
type mark struct {
	at, label int // where it starts in writer.b, and in the label of the link around it
	link      *link
	y         float64 // the middle of the line
	by        *rates  // how fast that moves with the window, or nil
	cut       bool    // it is cut off
}

// mark notes the piece of text that is about to be written.
func (w *walker) mark() {
	if !w.flow.pieces || !w.m.pay(1) {
		return
	}
	m := mark{at: len(w.out.b), link: w.link, y: w.flow.piece.px}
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
)

func partOf(tag, display string) tablePart {
	first, _, _ := strings.Cut(display, " ")
	switch {
	case layoutOf(tag, display) == layoutCell:
		return partCell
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

// inTable starts a part of a table, which stands at p, and returns what ends it, with what
// was in it.
func (w *walker) inTable(n *html.Node, c *computed, alts []computed, p place) (leave func(in inBox)) {
	kind := partOf(n.Data, c.own[pDisplay])
	if kind == partNone || w.sizing || c.floats() || c.outOfFlow() || !w.reread.sizes && (!p.before.on || w.rows == nil && math.IsInf(p.before.cut.bottom, 1)) {
		return func(inBox) {}
	}
	outer := w.rows
	if w.rows == nil || kind == partTable {
		w.rows = &rows{}
	}
	t := w.rows
	cell := tableCell{from: len(w.marks), rise: c.rise}
	switch kind {
	case partCell:
		for i := range alts {
			if alts[i].rise != c.rise {
				cell.rise = max(cell.rise, alts[i].rise, riseMiddle)
			}
		}
		w.rows, w.flow.pieces = nil, true
	case partRow:
		_, set := c.size(pHeight)
		t.rows, t.open = append(t.rows, tableRow{high: tall{c.minH, c.heightBy}, set: set || c.minH > 0}), true
	default:
		t.open = false
	}
	return func(in inBox) {
		var extra tall
		switch kind {
		case partCell:
			if !t.open {
				t.rows, t.open = append(t.rows, tableRow{}), true
			}
			cell.row, cell.span = len(t.rows)-1, w.span(n, "rowspan")
			if v, _ := attrOf(n, "rowspan"); cssTrim(v) == "0" && w.m.pay(maxColumns) {
				cell.span = maxColumns
			}
			cell.inBox, cell.to, cell.found = in, len(w.marks), w.reread.boxes[n]
			for i := len(t.cells) - 1; i >= 0 && t.cells[i].to > cell.from; i-- { // some of it was left out
				t.cells[i].to = cell.from
			}
			t.cells = append(t.cells, cell)
		case partRow:
			if t.open = false; c.maybe != nil {
				t.rows[len(t.rows)-1].high = in.high
			}
		default:
			extra, t.open = in.spare, false
		}
		if w.rows = outer; outer == nil || kind == partTable {
			w.settle(t, extra, c.win)
		}
		if outer == nil && !w.flow.pieces {
			w.marks = w.marks[:0] // no cell is left that can move them
		}
	}
}

// high works out how high the rows of t are.
func (t *rows) high() {
	for i := range t.cells {
		t.cells[i].span = min(t.cells[i].span, len(t.rows)-t.cells[i].row)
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
	// What is left of a cell in more than one row is taken to be in the first, so that the
	// other rows are not above where they stand.
	for _, c := range t.cells {
		if c.span == 1 {
			continue
		}
		var under tall
		for _, r := range t.rows[c.row+1 : c.row+c.span] {
			under = under.plus(r.high)
		}
		row := &t.rows[c.row]
		row.over = higher(row.over, tall{c.high.px - under.px, c.high.by.minus(under.by)})
	}
	for i := range t.rows {
		t.rows[i].high = higher(t.rows[i].high, t.rows[i].over)
	}
}

// settle moves the cells of t to where they stand, now that it is known how high its rows are.
// extra is how much higher than its rows the table is.
func (w *walker) settle(t *rows, extra tall, win *window) {
	if len(t.cells) == 0 || !w.m.pay(len(t.rows)+len(t.cells)) {
		return
	}
	t.high()
	// The rows without a height of their own share what is left, the higher ones more of it.
	free, sum := false, 0.0
	for _, r := range t.rows {
		free = free || !r.set
	}
	part := func(r tableRow) float64 {
		if r.set && free {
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
	for i, r := range t.rows {
		at, times := starts[i], part(r)/sum
		more := tall{extra.px * times, extra.by.times(times, times)}
		starts[i+1] = start{
			y:     tall{at.y.px + r.high.px + more.px, at.y.by.plus(r.high.by).plus(more.by)},
			moved: tall{at.moved.px + more.px, at.moved.by.plus(more.by)},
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
	for _, c := range t.cells {
		if h := c.found; h != nil && w.reread.sizes { // a cell is as high as its rows
			at, end := &starts[c.row], &starts[c.row+c.span]
			h.high = higher(h.high, tall{end.y.px - at.y.px, end.y.by.since(at.y.by)})
			h.cover = max(h.cover, covers[c.row])
		}
		if c.to = min(c.to, len(w.marks)); c.from >= c.to { // some of it was left out
			continue
		}
		at, end := &starts[c.row], &starts[c.row+c.span]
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
		down = at.moved.px + max(0, down)
		if down == 0 && downBy == (rates{}) {
			continue
		}
		if !w.m.pay(c.to - c.from) {
			return
		}
		for i := c.from; i < c.to; i++ {
			m, by := &w.marks[i], downBy
			if m.by != nil {
				by = by.plus(*m.by)
			}
			if m.y += down; by != (rates{}) {
				m.by = &by
			}
			dip := win.dip(f.cutBy.bottom.size.minus(by.since(f.cutBy.bottom.at)))
			if room := f.cut.bottom - m.y; room <= 0 || (dip > 0 && room < dip) {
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
	b, addrs, marks := w.out.b, w.out.addrs, w.marks[first:]
	at := marks[0].at // where what is kept goes
	next := len(addrs)
	for next > 0 && addrs[next-1].start >= at {
		next--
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
	if !w.m.pay((len(b)-at+len(label)-named)/16 + len(addrs) - next + len(marks)) {
		return
	}
	w.removed = true
	w.cuts++
	w.out.addrs, w.marks = addrs[:next], w.marks[:first]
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
