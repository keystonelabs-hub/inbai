// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// This file finds the lower end of a box that cuts off what is outside it and is as high as
// what is in it. A box in it that is out of the flow does not make it higher, so the text in
// that one can be below the end. How high the box is, is known only when all of it is read. So
// it is read once more when it has such a box in it: first for the heights, then for the text.

// shut says whether a box that is as high as what is in it cuts off what is below that.
type shut uint8

const (
	shutNone  shut = iota
	shutSoon       // when it is not high: one that scrolls
	shutQuite      // always
)

// shuts is how the box is shut. first is its display.
func (c *computed) shuts(tag, first string) shut {
	x, y := c.own[pOverflowX], c.own[pOverflowY]
	switch part := partOf(tag, first); {
	case part == partRows, part == partRow, c.minH >= c.maxH:
		return shutNone
	case c.hard(pOverflowY):
		return shutQuite
	case clipping(y), clipping(x) && x != "clip":
		return shutSoon
	}
	return shutNone
}

// found is what the reading for the heights found out about a box.
type found struct {
	high  tall    // how high it is, or infinite when that is not known
	wide  tall    // how wide what is in it makes it, or 0 when that is not known
	down  float64 // how far down the margins that go through the top of it move it
	cover float64 // how much higher the pictures in it can be than they are taken to be
	// stretches is true for a box in a row that is as high as the row, when the row says so.
	stretches bool
	// fits is true for a box that is only as wide as what is in it.
	fits bool
	// overflow is true when an in-flow box inside this cutting card overflowed its own height.
	overflow bool
}

var notFound = &found{high: tall{px: infinite}}

// known is true when the height was found.
func (h *found) known() bool { return h != nil && h.high.px < infinite }

// reread is what is known about the readings of the box being read.
type reread struct {
	of       *html.Node          // the box that is read again when that is needed, or nil
	needed   bool                // it is needed
	overflow bool                // an in-flow box overflowed its own height or max-height inside a shut card
	box      *html.Node          // the nearest box around what is being read that is shut, or nil
	spills   map[*html.Node]bool // the shut boxes that such a box is in
	sizes    bool                // this is the reading for the heights
	boxes    map[*html.Node]*found
	shut     bool // a box around what is being read is shut
	loose    bool // that box is not as high as the floats in it
}

// starts is true for a box that is read again with all that is in it when that is needed. How
// high a box in a table or a row is depends on the others in it, so these are read again as a
// whole for a box that is a part of them.
func (r *reread) starts(n *html.Node, c *computed, item bool) bool {
	part := partOf(n.Data, c.own[pDisplay])
	if r.of != nil {
		return r.of != n && (c.closes() || c.asks(n.Data, item)) && !item && part == partNone && !r.shut && r.boxes == nil
	}
	return c.closes() || c.asks(n.Data, item) || c.kids != kidsFlow || part == partTable
}

// stops is true when the rest of the box does not matter, because it is read again.
func (r *reread) stops() bool { return r.needed && r.boxes == nil }

// again reads an element, and once more with the heights of the boxes in it when text in it
// goes by them. The arguments are those of inside.
func (w *walker) again(n *html.Node, c *computed, alts []computed, item, open bool, depth int) {
	kept := w.kept
	w.kept = len(w.out.b)
	defer func() {
		if w.kept != 0 {
			w.kept = kept // else the one around it does not share it either
		}
	}()
	was, box, others := *w, *c, slices.Clone(alts)
	was.reread.of, was.reread.needed = n, false
	var label []byte
	var image bool
	if w.link != nil {
		label, image = w.link.label, w.link.image
	}
	back := func() {
		m := w.m
		*w, *c = was, box
		w.m = m
	}
	outer := w.reread
	defer func() { w.reread = outer }()
	spills := map[*html.Node]bool{}
	was.reread.spills = spills
	w.reread = was.reread
	w.inside(n, c, alts, item, open, depth)
	if !w.reread.needed || w.m.spent {
		return
	}
	overflow := w.reread.overflow
	back()
	boxes := map[*html.Node]*found{}
	w.reread.sizes, w.reread.boxes = true, boxes
	w.out, w.link, w.marks = writer{}, nil, nil
	w.inside(n, c, slices.Clone(others), item, open, depth)
	overflow = overflow || w.reread.overflow
	back()
	if overflow && boxes[n] != nil {
		boxes[n].overflow = true
	}
	for box := range spills {
		if boxes[box] != nil {
			boxes[box].overflow = true
		}
	}
	w.reread.boxes = boxes
	if w.link != nil {
		w.link.label, w.link.image = label, image
	}
	w.inside(n, c, others, item, open, depth)
}

// boxAgain notes what the box of n means for the text in it, and returns what ends that.
func (w *walker) boxAgain(n *html.Node, c *computed, alts []computed, item bool) (end func()) {
	r := &w.reread
	if r.of == nil {
		return func() {}
	}
	placed, floats := c.outOfFlow(), c.floats() && !item
	downMove := c.downwardMove(c.lineHeight())
	always := placed
	for i := range alts {
		always = always && alts[i].outOfFlow()
		placed, floats = placed || alts[i].outOfFlow(), floats || alts[i].floats() && !item
		downMove = downMove || alts[i].downwardMove(alts[i].lineHeight())
	}
	r.needed = r.needed || !w.blank && !w.sizing && ((placed || downMove) && r.shut || floats && r.loose || c.asks(n.Data, item))
	if r.boxes != nil {
		if c.found = r.boxes[n]; c.found == nil || r.sizes {
			c.found = notFound
		}
	}
	shut, loose, box := r.shut, r.loose, r.box
	r.shut = shut || c.closes()
	if c.shut != shutNone {
		r.box = n
	}
	r.loose = !c.holdsFloats(n.Data, item) && (loose || c.closes())
	cuts := w.cuts
	return func() {
		r.shut, r.loose, r.box = shut, loose, box
		if always && c.found.known() {
			w.cuts = cuts // where the others are does not go by it
		}
	}
}

// adrift is true for a box out of the flow that has no offsets up and down, so it is where the
// order of the ones in the flow around it puts it.
func (c *computed) adrift() bool {
	return c.outOfFlow() && c.found.known() && c.auto(pTop) && c.auto(pBottom)
}

// size notes how high the box of n is, which has just been read and stands at p.
func (w *walker) size(n *html.Node, c *computed, item bool, p place) {
	r := &w.reread
	if r.boxes != nil {
		w.flow.cover += w.tableRoom(n, c)
	}
	if !r.sizes || w.blank || w.sizing || !p.boxed {
		return
	}
	h := w.flow.found(c, &p)
	h.stretches = item && c.auto(pHeight) && stretches(c.own[pAlignSelf])
	h.fits = !item && !p.stack && (c.auto(pWidth) || c.own[pWidth] == "fit-content" || c.own[pWidth] == "max-content") &&
		(c.floats() || c.outOfFlow() && (c.auto(pLeft) || c.auto(pRight)) || layoutOf(n.Data, c.own[pDisplay]) == layoutBox || c.own[pWidth] != "" && !c.auto(pWidth))
	r.boxes[n] = h
	if p.single { // what is in it ends this far before the table does
		w.flow.far += w.afterCell(n, c)
	}
	if (c.kids != kidsRow && !w.flow.row) || !stretches(c.own[pAlignItems]) {
		return
	}
	for ch := n.FirstChild; ch != nil && w.m.pay(1); ch = ch.NextSibling {
		if o := r.boxes[ch]; o != nil && o.stretches {
			o.high = higher(o.high, tall{h.high.px - c.pad(pPadTop) - c.pad(pPadBottom), h.high.by})
			o.cover = max(o.cover, h.cover)
		}
	}
}

// tableRoom is how much higher a table or a cell is because of the room that is in and between cells
// without a style that says so.
func (w *walker) tableRoom(n *html.Node, c *computed) (px float64) {
	if n.Data != "table" && n.Data != "td" && n.Data != "th" {
		return 0
	}
	t := w.table(n)
	if t == nil {
		return 0
	}
	if !c.collapses && (!t.spacing.set || t.spacing.unknown) {
		px = t.spacing.or(2)
	}
	for _, p := range []prop{pPadTop, pPadBottom} {
		if n.Data != "table" && c.own[p] == "" {
			px += t.padding.or(1)
		}
	}
	return px
}

// afterCell is the room to the right of what is in the cell n that no style asks for.
func (w *walker) afterCell(n *html.Node, c *computed) (px float64) {
	t := w.table(n)
	if t == nil {
		return 0
	}
	if !c.collapses && !t.spacing.unknown {
		px = max(0, t.spacing.or(0))
	}
	if c.own[pPadRight] == "" && !t.padding.unknown {
		px += max(0, t.padding.or(1))
	}
	return px
}

// stretches is false for an alignment with which a box is not as high as the row it is in.
func stretches(align string) bool {
	return align == "" || align == "auto" || align == "normal" || align == "stretch"
}

// found is what there is to know about the box c, which stands at p, at the end of it.
func (f flow) found(c *computed, p *place) *found {
	f.clearInner(c, pClearLast)
	wideBy := f.xBy.since(p.xBy).or(rates{}).plus(c.rate(pPadRight, false))
	f.finish(c, p)
	if c.outOfFlow() {
		f.settle()
	}
	shift := 0.0
	if c.own[pPosition] == "relative" {
		shift = c.offset()
	}
	h := &found{}
	from := p.inBy
	switch {
	case !p.open:
	case f.open: // nothing is in it
		f.settle()
		fallthrough
	default:
		h.down, from = f.top-shift-p.y, f.topBy
	}
	h.high = c.fit(tall{f.y - shift - p.y - h.down + c.pad(pPadBottom), f.yBy.since(from).plus(c.rate(pPadBottom, false))})
	if f.bottomUnsure && c.auto(pHeight) {
		h.high.by = h.high.by.plus(unknownRates)
	}
	h.cover = c.covers(f.cover-p.before.cover, h.high.px)
	if !f.loose && !f.vague {
		h.wide = tall{max(0, f.far-p.x+c.pad(pPadRight)), wideBy}
	}
	return h
}

// covers is how much of what the pictures in a box can be higher makes the box higher, which
// is high px high without that.
func (c *computed) covers(more, high float64) float64 {
	return max(0, min(more, c.maxH-high))
}

// imgHeightUnsure is true when an image has no definite height and no explicit width
// (or a variable/percentage height or unknown aspect-ratio) to bound a cutting box's bottom.
func (c *computed) imgHeightUnsure() bool {
	if _, set := c.size(pHeight); set {
		return false
	}
	if c.opaque(pHeight) || strings.Contains(c.own[pHeight], "%") {
		return true
	}
	if _, sure := c.shape(); !sure {
		return true
	}
	_, wSet := c.px(pWidth, c.room)
	return wSet != lenKnown && c.own[pMaxWidth] == ""
}

// cover is how much higher a picture can be than h and by say, which image has worked out. A
// picture that has no height here can be a tall one.
func (c *computed) cover(w, h float64, by rates) float64 {
	if c.imgHeightUnsure() {
		return 0
	}
	most := infinite
	if v, ok := c.size(pMaxHeight); ok {
		most = max(0, v)
	}
	more := by[2].hi - by[2].lo
	if _, set := c.size(pHeight); by.unknown() || !set && h == 0 {
		wide, state := c.px(pWidth, c.room)
		if state != lenKnown {
			wide = c.room
		}
		if w = max(w, wide); c.own[pMaxWidth] != "" {
			if most, state := c.px(pMaxWidth, c.room); state == lenKnown {
				w = min(w, most)
			}
		}
		more = 2 * w
	}
	return max(0, min(more, most-h)) * c.scale()
}

// foot is the lower end of a box that is shut, for what is in it and out of the flow.
type foot struct {
	set   bool
	y     float64
	cover float64 // how much further down the pictures above it can move it: see flow.cover
	by    edgeRate
	least bool // the box can be any amount higher than this
}

// shutAt sets the lower end of the box c, which starts at f.y.
func (f *flow) shutAt(c *computed) {
	h := c.found
	if c.shut == shutNone || !h.known() {
		return
	}
	if h.overflow && c.shut == shutQuite && !h.high.by.unknown() && h.high.px > 0 {
		at := foot{true, f.y + h.down + h.high.px - c.rims.bottom, f.cover + h.cover, edgeRate{f.yBy, h.high.by.minus(c.rimBy(pPadBottom))}, false}
		if !f.brim.set || at.y+at.cover < f.brim.y+f.brim.cover {
			f.brim = at
		}
	}
	px, by := h.high.px, h.high.by
	least := math.IsInf(c.win.dip(by), 1)
	if least { // then only its least height is sure
		px, by = c.minH, rates{}
	}
	if c.shut == shutSoon && px+h.cover-c.rims.top-c.rims.bottom >= scrollable {
		return
	}
	at := foot{true, f.y + h.down + px - c.rims.bottom, f.cover + h.cover, edgeRate{f.yBy, by.minus(c.rimBy(pPadBottom))}, least}
	if h.high.by == (rates{}) && px+h.cover-c.rims.top-c.rims.bottom <= 0 {
		at.y = -infinite // there is no room in it at all, so no half of a line shows either
	}
	if inner := px + h.cover - c.rims.top - c.rims.bottom; !least && inner+max(by[2].hi, c.win.dip(rates{}.minus(by))) <= tinyPx {
		f.cut.bottom, at.y = -infinite, -infinite // nor is there room for a line in the flow
	}
	if !f.foot.set || at.y+at.cover < f.foot.y+f.foot.cover {
		f.foot = at
	}
}

// roomy is true for a box that can be so high that what is in it never reaches that height.
func (c *computed) roomy() bool {
	h := c.found
	return c.shut != shutNone && c.minH < c.maxH && h.known() && !h.high.by.unknown() &&
		h.high.px+h.cover+max(h.high.by[2].hi, c.win.dip(rates{}.minus(h.high.by)))+c.lineHeight() < min(c.maxH, c.clipH)
}

// noRoom is true in a box that has no room for a line.
func (f *flow) noRoom() bool { return f.on && math.IsInf(f.cut.bottom, -1) }

// stopAt also cuts what is read next at the end e.
func (f *flow) stopAt(win *window, e foot) {
	if !e.set {
		return
	}
	y := e.y + e.cover - f.cover
	f.cutBy.bottom = nearer(win, f.cut.bottom, f.cutBy.bottom, y, e.by.at, e.by.size, true)
	f.cutBelow(y)
}

// rest goes to where a box out of the flow is that has no offsets, up and down: beside what is
// on the line before it, or at the start of the row or the column it is in.
func (f *flow) rest(before *flow, kind layout, item bool) {
	switch {
	case f.stack:
		f.y, f.yBy, f.cover = f.start, f.startBy, before.cover
	case item && max(before.line, before.low-before.y) > 0, before.line > 0 && (kind == layoutInline || kind == layoutBox):
		f.y, f.yBy, f.cover = before.y, before.yBy, before.cover
	}
}

// stand puts a box where its offsets say, up and down, when they count from at, and cuts it at
// the end of the boxes around at.
func (f *flow) stand(c *computed, tag string, at *origin) {
	e, h, own := at.foot, at.low-at.y, c.found
	margins := c.margin(pMarginTop, tag) + c.margin(pMarginBottom, tag)
	highBy := at.lowBy.since(at.yBy)
	v, state := c.px(pTop, h)
	below, stateBelow := c.px(pBottom, h)
	_, px := c.size(pTop)
	atTop := px || h < infinite && state == lenKnown
	atBottom := h < infinite && stateBelow == lenKnown
	if atTop && atBottom && own.known() && c.auto(pHeight) { // it goes from the one to the other
		tallest := *own
		tallest.high = tall{max(0, h-v-below-margins), highBy}
		tallest.cover = max(own.cover, at.lowCover-at.cover)
		tallest.high.px = min(max(tallest.high.px, c.minH), c.maxH)
		c.found = &tallest
	}
	switch {
	case px:
		f.y, f.yBy, f.cover = at.y+v, at.yBy.plus(c.rate(pTop, false)), at.cover
	case atTop:
		more, _ := c.px(pTop, h+100)
		part := (more - v) / 100
		by := highBy.times(part, part)
		f.y, f.yBy, f.cover = at.y+v, at.yBy.plus(by), at.cover+part*(at.lowCover-at.cover)
		e.by = edgeRate{f.yBy, e.by.at.plus(e.by.size).after(at.lowBy).plus(highBy.times(1-part, 1-part))}
	case atBottom && own.known():
		f.y = at.low - below - own.high.px - margins
		f.yBy = at.lowBy.minus(own.high.by).minus(c.rateIn(pBottom, highBy, false)).
			minus(c.marginBy(pMarginTop, tag)).minus(c.marginBy(pMarginBottom, tag))
		f.cover = at.lowCover
		e.by = edgeRate{at.lowBy, e.by.at.plus(e.by.size).after(at.lowBy)}
		if more := own.high.by[2].hi; more > 0 && more < unknownPx {
			// More lines in it move its start up and not its end down.
			up := rates{2: {more, more}}
			e.by.size, f.cutBy.bottom.size = e.by.size.plus(up), f.cutBy.bottom.size.plus(up)
		}
	case atBottom && !own.known() && c.auto(pTop) && below < 0:
		ownH := c.lineHeight()
		if v, ok := c.size(pHeight); ok {
			ownH = v
		}
		f.y = at.low - below - ownH - margins
		f.yBy = at.lowBy.minus(c.rateIn(pBottom, highBy, false)).
			minus(c.marginBy(pMarginTop, tag)).minus(c.marginBy(pMarginBottom, tag))
		f.cover = at.lowCover
		e.by = edgeRate{at.lowBy, e.by.at.plus(e.by.size).after(at.lowBy)}
	default:
		if at.whole() && at.cut != noEdges && stateBelow != lenNone { // where the page ends is not known
			f.yBy = at.lowBy
		}
		if strings.Contains(c.own[pTop], "%") && h >= infinite && (f.cut.top > -infinite || f.cut.bottom < infinite || at.foot.set) {
			f.yBy = f.yBy.plus(unknownRates)
		}
		e.by = edgeRate{f.yBy, e.by.at.plus(e.by.size).after(f.yBy)}
	}
	if own.known() {
		f.cut.top -= max(0, f.cover-at.cover)
	}
	f.stopAt(c.win, e)
	f.foot, f.ends = foot{}, false
}

// after is since for a place further down in the same flow, which has the doubt of the first.
func (r rates) after(then rates) rates {
	r = r.since(then)
	for i, v := range r {
		r[i] = rate{min(v.lo, v.hi), max(v.lo, v.hi)}
	}
	return r
}

// drawnBy is d with the parts of its own height by which a transform moves the box. It is known
// only for a box that is out of the flow.
func (c *computed) drawnBy(d drawn, transform string) drawn {
	if !c.outOfFlow() || !c.found.known() || d.turned {
		return d
	}
	move := func(v string) {
		if v = cssTrim(v); strings.HasSuffix(v, "%") && plainNumber(strings.TrimSuffix(v, "%")) {
			l, _ := evalLength(v, lenCtx{c.font, c.found.high.px, c.rem, c.win})
			d.by[1] += l.v * d.times[1]
		}
	}
	if list := cssWords(c.own[pTranslate], ""); len(list) > 1 {
		move(list[1])
	}
	list, _ := funcList(transform)
	for _, fn := range list {
		switch args := fn.list(); {
		case fn.name == "translatey" && len(args) > 0:
			move(args[0])
		case strings.HasPrefix(fn.name, "translate") && fn.name != "translatex" && fn.name != "translatez" && len(args) > 1:
			move(args[1])
		}
	}
	return d
}
