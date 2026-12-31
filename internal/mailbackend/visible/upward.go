// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"bytes"
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// This file is about a box with a height of its own that puts what is in it in the middle or at
// the bottom. When that is higher than the box, it also goes out at the top.

// upFactor is how much of what does not fit goes out at the top with the value v of align-items,
// align-content or the like: 0 for nothing, 0.5 for half of it and 1 for all.
func upFactor(v string) float64 {
	switch {
	case strings.HasPrefix(v, "safe"), strings.HasPrefix(v, "space"):
		return 0
	}
	return alignFactor(v)
}

// upFactor is the same for all that is in the element.
func (c *computed) upFactor() float64 {
	turn := func(v string, turned bool) float64 {
		if turned { // what is at the start stands at the bottom
			if v = strings.TrimPrefix(v, "unsafe "); v == "" || v == "normal" || v == "stretch" || v == "start" || v == "flex-start" {
				return 1
			} else if v == "flex-end" {
				return 0
			}
		}
		return upFactor(v)
	}
	switch wrap := strings.Contains(c.own[pFlexWrap], "reverse"); {
	case c.flex() && c.column():
		return turn(c.own[pJustify], strings.Contains(c.own[pFlexDirection], "reverse"))
	case c.flex() && c.flexWraps():
		return turn(c.own[pAlignContent], wrap)
	case c.flex():
		return upFactor(c.own[pAlignItems])
	}
	v := c.own[pAlignContent]
	if !c.grid() && !strings.HasPrefix(v, "unsafe") && v != opaqueValue {
		return 0 // in a box with lines or blocks, all of it goes out at the bottom
	}
	return upFactor(v)
}

// rising is a box while what is in it is read, when that can go out at the top of it.
type rising struct {
	on     bool
	pieces bool // flow.pieces before it
	marked bool // the text around it is noted as well
	first  int  // where the text in it starts in walker.marks
	from   int  // the same for the item that is read
	up     float64
	down   float64 // the same as up for what goes down: see alignFactor
	self   float64 // walker.selfUp before it
	selfD  float64 // and walker.selfDown
	lifts  bool    // and walker.lifts
	room   bool    // the row has room for its own height: see flow.hasRoom
	turn   float64 // the greatest walker.itemTurn that a box in it leads to
	slid   float64 // the greatest walker.slid of the boxes in it
	was    float64 // walker.slid before it
	of     *html.Node
	high   tall
	low    bool    // a box in it can go down to where the text is cut off
	y      float64 // where the item that is read starts
	yBy    float64 // and how much further down that can be
	items  []risen
}

// risen is a box in a row, which goes down when the row gets higher than it is.
type risen struct {
	from, to int // its part of walker.marks
	high     tall
	down     float64 // how much of the room it leaves is above it
	by       float64 // how far down it is already
	late     float64 // how much further down it can start than it is taken to
	safe     bool    // it does not go out at the top
	more     float64 // see walker.itemMore
	turn     float64 // see walker.itemTurn
	slid     float64 // see walker.slid
}

// riseIn is called before what is in the box c is read. each is true for a row, in which each box
// goes up or down by itself.
func (w *walker) riseIn(c *computed, each bool) (r rising) {
	f := &w.flow
	if !f.on {
		return r
	}
	r = rising{pieces: f.pieces, marked: f.marked(), self: w.selfUp, selfD: w.selfDown, lifts: w.lifts, was: w.slid, of: w.item, high: w.itemHigh}
	if r.on = f.cut.top > -infinite && c.maxH < infinite && c.lineHeight() > 0; r.on {
		f.pieces = true
	}
	r.low = each && !f.page && f.cut.bottom < infinite && (c.maxH >= infinite || c.minH < c.maxH) && c.onlyLevel()
	if r.on || r.low {
		r.first, r.from, r.up = len(w.marks), len(w.marks), c.upFactor()
		r.down = alignFactor(c.own[pAlignItems])
	}
	w.lifts = w.lifts || r.on && r.up > 0 || each && alignFactor(c.own[pAlignItems]) > 0
	return r
}

// next is called before a child is read.
func (r *rising) next(w *walker, each bool) {
	if (r.on || r.low) && each {
		r.from, r.y, r.yBy, w.selfUp, w.item = len(w.marks), w.flow.y, w.flow.yBy[2].hi, -1, nil
		r.room, w.slid = w.flow.hasRoom(&w.flow), 0
	}
}

// read is called after the child ch of the row c is read.
func (r *rising) read(w *walker, ch *html.Node, c *computed, each bool) {
	if !r.on && !r.low || !each {
		return
	}
	up, down := r.up, r.down
	if w.selfUp >= 0 {
		up, down = w.selfUp, w.selfDown
	}
	high, more, turn := w.itemHigh, w.itemMore, w.itemTurn
	if w.item != ch {
		high, more, turn = w.flow.filled(), 0, 0
	}
	r.turn, r.slid = max(r.turn, down, turn), max(r.slid, w.slid)
	if r.on {
		w.goUp(ch, c, r.from, high, up)
	}
	if r.low && (ch.Type == html.ElementNode || ch.Type == html.TextNode && strings.Trim(ch.Data, cssSpaces) != "") {
		by := w.itemDown
		if w.item != ch { // it stands beside the boxes before it
			high.px, by = min(high.px, w.flow.y-r.y+c.lineHeight()), 0
			if tall := w.flow.rowTall; tall < unknownPx && !r.room {
				by = max(0, tall-high.px) * down
			}
		}
		r.items = append(r.items, risen{r.from, len(w.marks), high, down, by, r.yBy + by, up == 0, more, turn, w.slid})
	}
}

// goDown takes out the text of the boxes in the row c that go down past where it is cut off.
func (r *rising) goDown(w *walker, c *computed) {
	f, first, row := &w.flow, len(w.marks), w.flow.filled()
	least := c.minH - c.pad(pPadTop) - c.pad(pPadBottom)
	row = higher(row, tall{px: least})
	highest, most, next := 0, least, least // the highest box, how high it is and how high the next one is
	for i, it := range r.items {
		switch high := it.high.px + it.high.by[2].hi; {
		case high > most:
			highest, most, next = i, high, most
		default:
			next = max(next, high)
		}
	}
	for i, it := range r.items {
		if it.down <= 0 && it.turn <= 0 || it.from == it.to {
			continue
		}
		others := most // more lines in the box itself leave it less room, not more
		if i == highest {
			others = next
		}
		free := tall{row.px - it.high.px, row.by.since(it.high.by)}
		free.by[2].hi = max(0, others-row.px)
		free = higher(tall{}, free)
		slip := it.more * (1 - it.down) // the lines in it can be further down in it
		if it.safe {
			slip = max(slip, min(it.more, it.high.px+it.high.by[2].hi-row.px))
		}
		room, down := free.px+free.by[2].hi, it.down
		if down <= 0 { // it gets as high as the row
			slip, free, down = it.turn*room, tall{}, it.turn
		}
		if free == (tall{}) && slip <= 0 || !w.m.pay(it.to-it.from) {
			continue
		}
		moves := free.by.times(it.down, it.down).plus(rates{2: {0, min(slip, unknownPx)}})
		r.slid = max(r.slid, it.slid+moves[2].hi)
		moved := max(0, free.px*it.down-it.by)
		for i := it.from; i < min(it.to, len(w.marks)); i++ {
			m, by, was := &w.marks[i], moves, rates{}
			if m.by != nil {
				was = *m.by
				by = by.plus(was)
				// Another line in the box takes the text down and leaves the box less room above it.
				by[2].hi -= down * max(0, min(room, m.by[2].hi-it.late-it.slid, it.high.by[2].hi))
			}
			if moved == 0 && by == was {
				continue
			}
			if m.y += moved; by != (rates{}) {
				m.by = &by
			}
			dip := c.win.dip(f.cutBy.bottom.size.minus(by.since(f.cutBy.bottom.at)))
			if left := f.cut.bottom - m.y; !m.free && (left <= 0 || dip > 0 && left < dip) {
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

// end is called after all that is in the box n is read.
func (r *rising) end(w *walker, n *html.Node, c *computed, each bool) {
	if !w.flow.on {
		return
	}
	if r.on && !each {
		w.goUp(n, c, r.from, w.flow.filled(), r.up)
	}
	if len(r.items) > 0 {
		r.goDown(w, c)
	}
	if w.flow.pieces = r.pieces; r.on && !r.marked {
		w.marks = w.marks[:min(len(w.marks), r.first)]
	}
	w.selfUp, w.selfDown, w.lifts, w.item, w.itemHigh = r.self, r.selfD, r.lifts, r.of, r.high
	w.slid = max(r.was, r.slid, w.slid)
}

// stretched is true for a box in the row p that is as high as the row.
func (c *computed) stretched(p *computed) bool {
	align := c.own[pAlignSelf]
	if align == "" || align == "auto" {
		align = p.own[pAlignItems]
	}
	return p.kids == kidsRow && stretches(align) && c.auto(pHeight)
}

// drops is how far what is in the box c goes down at most when the box gets 1px higher. For a row,
// the boxes in it can say it too: see rising.turn.
func (c *computed) drops() float64 {
	content := c.own[pAlignContent]
	switch {
	case c.flex() && c.column():
		return justifyFactor(c.own[pJustify], true)
	case c.flex() && !c.flexWraps():
		return alignFactor(c.own[pAlignItems])
	case (c.flex() || c.grid()) && (content == "" || content == "normal" || content == "stretch"):
		return 1 // each line gets a part of it
	}
	return max(alignFactor(c.own[pAlignItems]), justifyFactor(content, true))
}

// squeezed is how much higher a box in a row, which is taken to be that high, can be: its words do
// not all fit on one line when the others in the row, or in a row around it, leave it too little
// room, and it is not known how much that is.
func (w *walker) squeezed(n *html.Node, c *computed, depth int, high tall) (more float64) {
	if depth == 0 || w.styles[depth-1].kids != kidsRow || pictures[n.Data] {
		return 0
	}
	more = unknownPx
	if !w.widths(depth, func() {
		in := w.fitIn(n, c, depth)
		if in != unfit && in.least >= in.most {
			more = 0
			return
		}
		var path []*html.Node // the boxes from n up to the outermost one whose room is not known
		top := 0
		for at, box, d := n, c, depth; d > 0; d-- {
			if path = append(path, at); box.unshared {
				top = len(path)
			}
			if _, set := box.size(pWidth); set {
				break
			}
			at, box = at.Parent, w.styles[d-1]
		}
		if top == 0 {
			more = 0
			return
		}
		room := w.styles[depth-top].slim
		for i := top - 1; i >= 0 && room > 0; i-- {
			box := c
			if i > 0 {
				box = w.styles[depth-i]
			}
			room = w.leastRoom(path[i], box, depth-i, room)
		}
		if c.kids == kidsRow {
			room -= in.least // the boxes in it do not all get less narrow alike
		}
		switch {
		case in.most <= room+tinyPx:
			more = 0
		case room > 0 && in != unfit && !high.by.unknown():
			// Two lines together are wider than the room, or the second one is the last. And each
			// line but the last one is wider than the room without the widest word.
			lines := math.Floor(2 * in.most / room)
			if left := room - in.least; left > 0 {
				lines = min(lines, math.Floor(in.most/left), max(1, c.slim/left))
			}
			more = (high.px + high.by[2].hi) * lines
		}
	}) {
		return unknownPx
	}
	return more
}

// leastRoom is how much room at least is in the box n at depth, when room is that in the box
// around it. It is 0 when that is not known.
func (w *walker) leastRoom(n *html.Node, c *computed, depth int, room float64) float64 {
	row, sides := w.styles[depth-1], max(0, c.margin(pMarginLeft, n.Data))+max(0, c.margin(pMarginRight, n.Data))
	pads := c.padsIn(room) + sides
	if row.kids != kidsRow || row.flexWraps() {
		if row.slim > 0 {
			return min(room-pads, c.slim*room/row.slim)
		}
		return room - pads
	}
	all := w.fitIn(n.Parent, row, depth-1)
	own, ok := w.itemFit(n, c, row, depth-1, fitAll)
	if !ok || own == unfit {
		if in := w.fitIn(n, c, depth); c.auto(pMinWidth) && !c.scrollBox() && in != unfit {
			return min(in.least, c.slim) // its widest word
		}
		return 0
	}
	shrink, _ := c.factor(pShrink, 1)
	grow, _ := c.factor(pGrow, 0)
	basis, based := c.size(pBasis)
	based = based && c.own[pBasis] != ""
	least := room - (all.most - own.most) - pads // the others are as wide as they get
	switch {
	case shrink == 0:
		least = own.most - pads
	case all == unfit:
		least = 0
	case based && grow > 0:
		if g := w.growers(n.Parent, row, depth-1); g.grow > grow {
			least = (least+pads+g.fit.most-own.most-(g.fit.least-own.least))*grow/max(1, g.grow) - pads
		}
	case !based && shrink == 1: // they all get less wide alike, until the widest word fills them
		least = max(least, (own.most-pads)*(room-pads-(all.least-own.least))/max(1, all.most))
	}
	if px, set := c.size(pMinWidth); set {
		least = max(least, c.boxOf(n.Data, px, pads-sides)-pads+sides)
	} else if c.auto(pMinWidth) && !c.scrollBox() {
		least = max(least, own.least-pads)
	}
	if based && grow <= 0 {
		least = min(least, c.boxOf(n.Data, basis, pads-sides)-pads+sides)
	}
	return min(least, own.most-pads)
}

// growing is the boxes in a row that share what is left of its room.
type growing struct {
	fit  fit
	grow float64
}

func (w *walker) growers(n *html.Node, c *computed, depth int) (g growing) {
	if g, ok := w.sizes.grows[n]; ok {
		return g
	}
	for ch := n.FirstChild; ch != nil && !w.m.spent; ch = ch.NextSibling {
		if ch.Type != html.ElementNode {
			continue
		}
		if in, ok := w.styled(ch, c); ok {
			if grow, known := in.factor(pGrow, 0); grow > 0 || !known {
				f, ok := w.itemFit(ch, &in, c, depth, fitAll)
				if !ok || !known {
					f = unfit
				}
				g.fit, g.grow = g.fit.beside(f), g.grow+max(0, grow)
			}
		}
	}
	if w.sizes.grows == nil {
		w.sizes.grows = map[*html.Node]growing{}
	}
	w.sizes.grows[n] = g
	return g
}

// filled is how high what is in the box being read is so far.
func (f *flow) filled() tall {
	end, by := f.y+f.line, f.yBy.plus(f.lineBy)
	if f.low > end {
		end = f.low
	}
	return tall{end - f.start, by.since(f.startBy)}
}

// goUp takes out the text from the mark from on that goes out at the top of the box c, and of one
// that cuts it off. That text is in n and high high, and the part up of what does not fit goes
// up.
func (w *walker) goUp(n *html.Node, c *computed, from int, high tall, up float64) {
	f := &w.flow
	over := high.px - max(0, c.maxH-c.pad(pPadTop)-c.pad(pPadBottom))
	if by := high.by[2].hi; up <= 0 || over+by <= 0 && over+c.win.dip(rates{}.minus(high.by)) <= 0 {
		return
	}
	spare := min(0, over) // it is as high as the box before it is higher
	over = max(0, over)
	cut := func(y float64, by rates) bool {
		// What makes the box higher above the text moves the text down first.
		above := by.since(f.startBy)
		below := high.by.since(above)
		below[2].hi = max(0, below[2].hi+spare)
		by = f.startBy.plus(above.times(1-up, 1-up)).minus(below.times(up, up))
		room, dip := y-over*up-f.cut.top, c.win.dip(by.since(f.cutBy.top.at).minus(f.cutBy.top.size))
		return room <= 0 || dip > 0 && room < dip
	}
	if f.page { // there is no text to take out in this reading
		if over > 0 && cut(f.start+c.lineHeight()/2, f.startBy) {
			w.allOff(n)
		}
		return
	}
	first := len(w.marks)
	for i := from; i < len(w.marks) && w.m.pay(1); i++ {
		m := &w.marks[i]
		by := rates{}
		if m.by != nil {
			by = *m.by
		}
		end := len(w.out.b)
		if i+1 < len(w.marks) {
			end = w.marks[i+1].at
		}
		if cut(m.y, by) && (m.link != nil || len(bytes.TrimSpace(w.out.b[m.at:end])) > 0) {
			m.cut, first = true, min(first, i)
		}
	}
	if first < len(w.marks) {
		w.takeOut(first)
	}
}

// onlyLevel is true for a row that puts the boxes in it up or down, and no box in another place
// than the one before it.
func (c *computed) onlyLevel() bool {
	if !c.flex() || c.column() || c.flexWraps() {
		return false
	}
	for _, p := range []prop{pAlignItems, pFlexDirection, pFlexWrap} {
		if v := c.own[p]; v == lastBaseline || v == opaqueValue {
			return false
		}
	}
	return !strings.Contains(c.own[pFlexDirection], "reverse")
}

// highIn sets the height of the box n with the style c in the box p, where p says it: in a
// column that is flex-basis and flex-grow, and a box in a row is as high as the row.
func (c *computed) highIn(p *computed, n *html.Node) {
	switch {
	case c.outOfFlow(), pictures[n.Data], c.opaque(pHeight):
		return
	case p.flex() && p.column():
	case p.flex() && !p.flexWraps(), p.grid() && p.auto(pGridRows) && p.auto(pAlignContent) && onlyBox(n):
		lies := c.flex() || c.grid() || c.own[pAlignContent] != "" // where it ends says where the text is
		if lies && c.auto(pHeight) && c.auto(pAlignSelf) && (p.auto(pAlignItems) || p.own[pAlignItems] == "stretch") {
			c.stretchIn(p)
		}
		return
	default:
		return
	}
	shrink, known := c.factor(pShrink, 1)
	basis, ok := c.size(pBasis)
	free := p.minH == 0 && p.maxH >= infinite && !p.cuts() // the column is as high as what is in it
	if ok && known && (shrink == 0 || free) {
		high, set := c.size(pHeight)
		most, capped := c.size(pMaxHeight)
		switch {
		case c.cuts(), set && high <= basis, capped && most <= basis && c.auto(pMinHeight):
			c.own[pHeight] = c.own[pBasis]
		case set && c.auto(pMinHeight):
			// It is as high as what is in it, from the one to the other.
			if c.own[pMaxHeight] == "" || c.own[pMaxHeight] == "none" {
				c.own[pMaxHeight] = c.own[pHeight]
			}
			c.own[pHeight], c.own[pMinHeight] = "", c.own[pBasis]
		case c.auto(pHeight) && c.auto(pMinHeight):
			c.own[pMinHeight] = c.own[pBasis]
		}
	}
	if grow, known := c.factor(pGrow, 0); known && grow >= 1 && onlyBox(n) {
		c.stretchIn(p)
	}
}

// stretchIn makes the box c as high as the box p around it, when that has a height.
func (c *computed) stretchIn(p *computed) {
	if p.minH != p.maxH || p.heightBy != (rates{}) {
		return
	}
	if p.kids == kidsRow && !c.auto(pBasis) && c.own[pBoxSizing] != "border-box" && c.padsIn(knownPx) > 0 {
		return // its padding comes on top of its width
	}
	for _, v := range []prop{pWidth, pMinWidth, pMaxWidth, pMinHeight, pMaxHeight} {
		if c.own[v] != "" && c.own[pBoxSizing] != "border-box" {
			return
		}
	}
	all := p.minH - p.pad(pPadTop) - p.pad(pPadBottom)
	for _, v := range []prop{pMarginTop, pMarginBottom} {
		px, ok := c.size(v)
		if all -= px; !ok && c.own[v] != "" {
			return
		}
	}
	if high, set := c.size(pHeight); all > 0 && (!set || high < all) {
		px := strconv.FormatFloat(all, 'f', -1, 64) + "px"
		if c.own[pBoxSizing] = "border-box"; set || c.cuts() || p.flex() && !p.column() { // in a row it gets no higher
			c.own[pHeight] = px
		} else {
			c.own[pMinHeight] = px
		}
	}
}

// onlyBox is true when nothing stands beside n in the box around it.
func onlyBox(n *html.Node) bool {
	for ch := n.Parent.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch != n && (ch.Type == html.ElementNode || ch.Type == html.TextNode && strings.Trim(ch.Data, cssSpaces) != "") {
			return false
		}
	}
	return true
}
