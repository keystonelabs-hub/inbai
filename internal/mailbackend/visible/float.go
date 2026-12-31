// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// This file follows the boxes that float beside the text. A float takes room from the lines
// next to it and none from the lines below it. What does not fit beside it goes below it.

const (
	smallRoom   = 48  // px: room for a short word beside a box. With less, text goes below the box.
	maxFloats   = 32  // more floats than this in one box count as one where they meet
	wideLetters = 1.6 // letters can be this many times as wide as runeWidth says
)

// float is a box that floats, with its margins. edge is the side of it next to the text, and
// far is where that side can be when it is not known how wide the box is.
type float struct {
	left           bool
	give           float64 // how much less room it takes in the narrowest window
	image          bool    // text that may not fit beside it is taken to go below it
	top, bottom    float64
	edge, far      float64
	bottomBy, edBy rates // how fast bottom and edge move with the window
	topBy          rates
}

// beside is the room that floats take from a line: from the left and from the right.
type beside struct {
	left, right float64
	lower       float64 // how much farther to the left the rest of the line can be
	leftBy      rates
	image       bool
	give        [2]float64 // how much less that is in the narrowest window
}

// from is where the line starts.
func (f *flow) from() float64 { return f.left + f.taken.left }

// across is the width of the line for what may or may not fit on it.
func (f *flow) across() float64 { return f.width + f.holds }

// space is how wide the line is beside the floats.
func (f *flow) space() float64 {
	w := f.across() - f.taken.left - f.taken.right
	if f.taken.image {
		w /= wideLetters // a line that ends too late would put the text too high
	}
	return w
}

// room is how wide the line is taken to be for a word. Letters of a font that is not known can
// be narrower than they are taken to be, so that is more than the line has.
func (f *flow) room(exact bool) float64 {
	if exact {
		return f.across() - f.taken.left - f.taken.right
	}
	return f.space() * wrapRoom
}

// at is the room that floats take at the place y, and next where the first of them ends.
// When most is true the floats are as wide and as low down as they can be.
func (f *flow) at(y, h float64, most bool) (b beside, next float64, nextBy rates) {
	next = infinite
	for i := range f.floats {
		fl := &f.floats[i]
		bottom, edge := fl.bottom, fl.edge
		if most {
			bottom, edge = bottom+fl.bottomBy[2].hi, fl.far
		}
		if fl.top >= y+max(h, 1) || bottom <= y {
			continue
		}
		switch room := edge - f.left; {
		case !fl.left:
			room = f.width - room
			if room <= 0 {
				continue
			}
			if room > b.right {
				b.right, b.give[1] = room, fl.give
			}
		case room <= 0:
			if by := fl.edBy.since(f.leftBy); by[2].hi > 0 { // how wide it is is not known
				b.leftBy = b.leftBy.or(by)
			}
			continue
		case room > b.left:
			b.left, b.leftBy, b.give[0] = room, fl.edBy.since(f.leftBy), fl.give
		}
		b.image = b.image || fl.image
		if bottom < next {
			next, nextBy = bottom, fl.bottomBy
		}
	}
	return b, next, nextBy
}

// runWidth is the narrowest width of the unbreakable run that s starts, up to its next break
// opportunity. The first word of s ends at n and has width first.
func (c *computed) runWidth(s string, n int, first float64) float64 {
	if c.nowrap {
		if set := c.inTable(); set != 0 {
			var e extent
			line := strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r < utf8.RuneSelf && cssSpace(byte(r)) }), " ")
			if _, known := c.widths(line, 0, true, set, &e); known == len(line) {
				return max(0, e.lo)
			}
		}
	}
	space := c.font / 4
	if c.typeface.mono {
		space = max(space, monoWidth*c.font)
	}
	w, sawSpace := first, false
	for _, r := range s[n:] {
		if r == '\n' && c.space != spaceNormal {
			break
		}
		if unicode.IsSpace(r) {
			if !c.nowrap && r != 0xA0 {
				break
			}
			if c.space == spacePre || !sawSpace {
				w += space
			}
			sawSpace = true
			continue
		}
		sawSpace = false
		rw := c.typeface.least(runeWidth(r))
		w += rw*c.font + max(0, c.spacing)
		if !c.nowrap && rw == wideRune {
			break
		}
	}
	return w
}

// below is where the floats that start above the place y end.
func (f *flow) below(y float64) float64 {
	end := f.y
	for i := range f.floats {
		if f.floats[i].top < y {
			end = max(end, f.floats[i].bottom)
		}
	}
	return end
}

// fit moves an empty line down until something w wide and h high has room in it beside the
// floats, and starts the line there. It can be as wide as most and as high as high, and is
// give narrower in the narrowest window: the line can be as low as where it has room then.
func (f *flow) fit(w, most, give, h, high float64) {
	if len(f.floats) == 0 {
		return
	}
	from, up, low, was := f.y, f.y+f.yBy[2].lo, f.y+f.yBy[2].hi, f.taken
	f.taken = beside{}
	for range len(f.floats) + 1 {
		b, next, nextBy := f.at(f.y, h, false)
		if next == infinite || w <= f.across()-b.left-b.right {
			f.taken = b
			break
		}
		f.y, f.yBy = next, f.yBy.or(nextBy)
	}
	for range len(f.floats) + 1 {
		b, next, _ := f.at(low, high, true)
		if room := b.left + b.right; next == infinite || (most <= f.across()-room && w-give <= f.slim+f.holds-room+b.give[0]+b.give[1]) {
			break
		}
		low = next
	}
	if up < from {
		f.yBy[2].lo = min(f.yBy[2].lo, up-f.y)
	}
	if f.tight { // what has less room than this goes below them
		low = max(low, f.below(infinite))
	}
	f.yBy[2].hi = max(low-f.y, 0)
	f.x, f.xBy = f.x+f.taken.left-was.left, f.xBy.plus(f.taken.leftBy.since(was.leftBy))
}

// fitBox is fit for a box. One that may not fit beside the floats is there only when all that
// is in it has room, so then nothing in it goes past the side.
func (f *flow) fitBox(c *computed, w, most, high float64) {
	f.fit(w, most, c.give(), 1, high)
	if w < most && most > f.across()-f.taken.left-f.taken.right {
		f.x, f.xBy, f.taken = f.x-f.taken.left, f.xBy.since(f.taken.leftBy), beside{}
	}
}

// beside starts a box in the line that is as wide as what is in it, beside the floats.
func (f *flow) beside(c *computed) {
	if f.line > 0 && f.one {
		return
	}
	w, most := c.need()
	if f.line > 0 && f.x > f.from() && f.x+w > f.from()+f.space()*wrapRoom {
		f.newline()
	}
	if f.line == 0 {
		if b, next, _ := f.at(f.y, 1, false); f.one && next < infinite && w > f.width-b.left-b.right {
			f.aside += b.left // no line can end before it, so it can stay beside the box
		}
		f.fitBox(c, w, most, 1)
	} else if f.x+most > f.from()+f.space() {
		next := *f
		next.newline()
		next.fit(w, most, c.give(), 1, 1)
		f.yBy[2].hi = max(f.yBy[2].hi, next.y+next.yBy[2].hi-f.y)
	}
}

// clear moves an empty line down below the floats on one side, or on both.
func (f *flow) clear(side string) {
	for i := range f.floats {
		fl := &f.floats[i]
		if side != "both" && (side == "left") != fl.left {
			continue
		}
		high, low := max(f.y+f.yBy[2].lo, fl.bottom+fl.bottomBy[2].lo), max(f.y+f.yBy[2].hi, fl.bottom+fl.bottomBy[2].hi)
		if fl.bottom > f.y {
			f.y, f.yBy = fl.bottom, f.yBy.or(fl.bottomBy)
		}
		f.yBy[2] = rate{high - f.y, low - f.y}
	}
}

// clearInner moves what comes next below the floats when a box from ::before or ::after, as p
// says, can do that. Whether the box is there is not read.
func (f *flow) clearInner(c *computed, p prop) {
	if c.own[p] == "" || len(f.floats) == 0 || !f.on {
		return
	}
	f.newline()
	f.settle()
	from := f.y + f.yBy[2].lo
	f.clear("both")
	f.yBy[2].lo = min(f.yBy[2].lo, from-f.y)
}

// float adds a box w wide and h high that floats.
func (f *flow) float(fl float) {
	n := len(f.floats)
	if n < maxFloats {
		f.floats = append(f.floats[:n:n], fl)
		return
	}
	list := append([]float(nil), f.floats...)
	for i := range list {
		if o := &list[i]; o.left == fl.left {
			if (fl.far > o.far) == fl.left {
				o.far = fl.far
			}
			if (fl.edge > o.edge) == fl.left {
				o.edge = fl.edge
			}
			o.give = min(o.give, fl.give)
			o.edBy, o.bottomBy = o.edBy.or(fl.edBy), o.bottomBy.or(fl.bottomBy)
			o.top, o.bottom, o.image = min(o.top, fl.top), max(o.bottom, fl.bottom), o.image || fl.image
			f.floats = list
			return
		}
	}
	f.floats = append(list, fl) // the first one on this side
}

// holdsFloats is true for a box that floats around it do not reach into, and that is as
// high as the floats in it.
func (c *computed) holdsFloats(tag string, side bool) bool {
	return side || c.outOfFlow() || c.keepsMargins() || tag == "button" || tag == "table" || tag == "hr" || strings.HasPrefix(c.own[pDisplay], "table") ||
		c.containsLayout()
}

// clears is the side of the floats the element goes below, or empty.
func (c *computed) clears() string {
	switch v := c.own[pClear]; v {
	case "left", "right", "both":
		return v
	case "inline-start":
		if c.rtl {
			return "right"
		}
		return "left"
	case "inline-end":
		if c.rtl {
			return "left"
		}
		return "right"
	}
	return ""
}

// outer is how wide the box is with its margins, when its width is set.
func (c *computed) outer() float64 {
	return c.wide + c.pad(pPadLeft) + c.pad(pPadRight) + c.pad(pMarginLeft) + c.pad(pMarginRight)
}

// give is how much narrower a box with a width is in the narrowest window.
func (c *computed) give() float64 {
	if _, state := c.px(pWidth, 0); state == lenKnown {
		return c.wide - c.slim
	}
	return 0
}

// need is how wide a box is, with its margins, and how wide it can be.
func (c *computed) need() (w, most float64) {
	if _, state := c.px(pWidth, 0); state == lenKnown {
		return c.outer(), c.outer()
	}
	pads := c.pad(pPadLeft) + c.pad(pPadRight) + c.pad(pMarginLeft) + c.pad(pMarginRight)
	if c.most == 0 || c.own[pMinWidth] != "" {
		return pads + c.leastInner(), infinite
	}
	return pads, max(pads, c.most+c.pad(pMarginLeft)+c.pad(pMarginRight))
}

// crowded is true for a box as wide as what is in it that may have no room on the line it
// starts on, or beside the floats there.
func (f *flow) crowded(c *computed, tag string) bool {
	if _, state := c.px(pWidth, 0); state == lenKnown || c.outOfFlow() {
		return false
	}
	switch b, _, _ := f.at(f.y, infinite, true); {
	case c.floats():
		return f.line > 0 || b.left > 0 || b.right > 0
	default:
		return (b.left > 0 || b.right > 0) && (layoutOf(tag, c.own[pDisplay]) == layoutBox || c.shrinks(tag, false))
	}
}

// drop goes to the first place, from this line on, where a floating box w wide fits. It can
// be as wide as most.
func (f *flow) drop(c *computed, w, most float64) {
	x := f.x
	if f.line > 0 && x+w > f.left+f.across()-f.taken.right {
		f.newline()
	}
	if f.line > 0 && x+most+f.part > f.left+f.across()-f.taken.right {
		f.yBy[2].hi += f.line
	}
	f.line, f.low, f.taken = 0, f.y, beside{}
	for i := range f.floats { // a float is never above one before it
		if fl := &f.floats[i]; fl.top > f.y {
			f.y, f.yBy = fl.top, f.yBy.or(fl.topBy)
		}
	}
	if side := c.clears(); side != "" {
		f.clear(side)
	}
	if c.own[pClear] == opaqueValue {
		f.yBy = f.yBy.plus(unknownMore)
	}
	f.x, f.xBy = f.left, f.leftBy
	tight := f.tight
	f.tight = false
	f.fitBox(c, w, most, 1)
	f.tight = tight // only what comes after the floats is taken to be below them
	if c.own[pFloat] == "right" && f.x == f.left {
		f.x = x
	}
}

// floatOverhang returns the outer border-box width implied by a float's width, max-width,
// and min-width inside a container of width room.
func (c *computed) floatOverhang(tag string, room float64) float64 {
	pads := c.pad(pPadLeft) + c.pad(pPadRight)
	border := c.own[pBoxSizing] == "border-box" || (c.own[pBoxSizing] == "" && tag == "table")
	box := func(v float64) float64 {
		if border {
			return max(v, pads)
		}
		return v + pads
	}
	w := 0.0
	if v, state := c.px(pWidth, room); state == lenKnown {
		w = box(v)
	}
	if v, state := c.px(pMaxWidth, room); state == lenKnown {
		w = min(w, box(v))
	}
	if v, state := c.px(pMinWidth, room); state == lenKnown {
		w = max(w, box(v))
	}
	return w
}

// rightWide is how wide the box is at least by what is in it, without its margins. Only a table is
// wider than its own width.
func (c *computed) rightWide(tag string, room float64) float64 {
	w := c.rightW - c.pad(pMarginLeft) - c.pad(pMarginRight)
	if c.rightW <= 0 || partOf(tag, c.own[pDisplay]) == partTable {
		return max(0, w)
	}
	if !c.auto(pWidth) {
		return 0
	}
	if v, state := c.px(pMaxWidth, room); state == lenKnown {
		if c.own[pBoxSizing] != "border-box" {
			v += c.pad(pPadLeft) + c.pad(pPadRight)
		}
		w = min(w, v)
	}
	return max(0, w)
}

// pushRight shifts a right-floated box left when its width (or min-width) exceeds the room
// beside it, so overhanging first words are clipped on the left. It returns true when it
// already positioned the box (including margin-right).
func (f *flow) pushRight(c *computed, tag string) bool {
	if c.own[pFloat] != "right" {
		return false
	}
	room := f.width - f.taken.right
	mr := c.pad(pMarginRight)
	w := c.floatOverhang(tag, room)
	if c.opaque(pWidth) || c.opaque(pMinWidth) { // it can start further to the left
		f.xBy[2].lo -= c.longer
	}
	if by := c.rightWide(tag, room) - w; by > 0 { // what is in it can be wider
		if w += by; !c.rightShare && (partOf(tag, c.own[pDisplay]) == partTable || !c.opaque(pMaxWidth)) {
			by = min(by, c.rightLess)
		}
		if c.auto(pWidth) {
			by = max(0, min(by, w+mr-room)) // as far as it hangs out
		}
		f.xBy[2].hi, f.slides = f.xBy[2].hi+by, f.slides+by
	}
	if w <= 0 {
		return false
	}
	if c.unsure(pMarginRight) {
		f.xBy = f.xBy.plus(unknownMore)
	}
	leftEdge := f.left + room - mr - w
	if leftEdge >= f.left {
		return false
	}
	switch { // the box around it can be longer, and then it hangs out less
	case f.longer == infinite, f.longer > 0 && f.spreads:
		f.xBy = f.xBy.plus(unknownMore)
	case f.longer > 0:
		by := min(f.left-leftEdge, f.longer)
		f.xBy[2].hi, f.slides = f.xBy[2].hi+by, f.slides+by
	}
	f.x = leftEdge
	return true
}

// pullRight moves a box that stands at the right end of its room as far to the right as a
// margin below 0 on that side pulls it. line is true when others can stand after it on the
// line, and fits when it is as wide as what is in it. The box that cuts it ends spare past its room.
func (f *flow) pullRight(c *computed, line, side, fits bool, spare float64) {
	out, ends := -c.pad(pMarginRight), c.own[pMarginLeft] == "auto" && (line || !side)
	if c.own[pFloat] == "right" {
		ends = true
	} else if f.boxes == 1 && side { // the line stands at the right side
		ends = ends || out > edgeRoom
	}
	switch {
	case f.rtl || !ends:
		return
	case c.unsure(pMarginRight):
		f.xBy = f.xBy.plus(unknownMore)
		return
	case out <= 0:
		return
	}
	more := f.left + f.width - f.taken.right + out - f.x
	if fits {
		if out-c.pad(pPadRight)-max(0, spare) > 2*edgeRoom { // it is not known where it starts
			f.xBy[2].hi += max(0, more)
		}
		return
	}
	more -= c.wide + c.pad(pPadLeft) + c.pad(pPadRight)
	gone := f.x+more >= f.cut.right // nothing of it is in the box around it
	switch {
	case more <= 0:
	case line || c.own[pFloat] == "" && side: // what comes after it can keep it further to the left
		if f.xBy[2].hi += more; gone {
			f.xBy[2].hi += 2 * edgeRoom
		}
	default:
		if f.x += more; gone {
			f.x += edgeRoom
		}
		f.xBy = f.leftBy.plus(c.roomBy).minus(c.wideBy)
		for _, p := range []prop{pPadLeft, pPadRight, pMarginRight} {
			f.xBy = f.xBy.minus(c.rate(p, false))
		}
	}
}

// spareRoom works out how far the room in the box ends from the right edge of the nearest box
// that cuts off what is outside it, or infinite when that is not known. It is called after
// measure.
func (c *computed) spareRoom(tag string, parent *computed) float64 {
	set := func(p prop) bool { return strings.ContainsAny(c.own[p], "%(v") || c.opaque(p) }
	kind := layoutOf(tag, c.own[pDisplay])
	switch {
	case c.hard(pOverflowX) && c.boxed(tag):
		if set(pPadRight) {
			return infinite
		}
		return c.pad(pPadRight) - c.rims.right
	case !c.boxed(tag):
		return parent.spare
	case !c.fillsRoom() || c.floats() || c.outOfFlow() || c.rtl || parent.kids != kidsFlow,
		(kind != layoutBlock && kind != layoutPara) || tableTags[tag] || strings.Contains(c.own[pDisplay], "table"),
		set(pPadRight), set(pMarginRight), c.own[pPosition] == "relative", c.own[pTransform]+c.own[pTransformMoz] != "", c.own[pTranslate] != "":
		return infinite
	}
	return parent.spare + c.pad(pMarginRight) + c.pad(pPadRight)
}

// pulledOut is true for a box at the right end of its room that a margin below 0 pulls out of
// the box that cuts it, also when that box has no width of its own.
func (c *computed) pulledOut(tag string, parent *computed) bool {
	if !(-c.pad(pMarginRight) > parent.spare) || c.rtl || c.outOfFlow() || parent.kids != kidsFlow || !c.boxed(tag) ||
		(c.own[pPosition] == "relative" && c.own[pLeft]+c.own[pRight] != "") {
		return false
	}
	_, state := c.px(pWidth, c.room)
	if c.own[pFloat] != "right" && (c.floats() || c.own[pMarginLeft] != "auto" || state != lenKnown) {
		return false
	}
	for _, room := range []float64{c.roomSlim, c.room, 4 * c.room} {
		out, _ := c.px(pMarginRight, room)
		out = -out - parent.spare - c.pad(pPadRight)
		if state != lenKnown { // it is not known where it starts
			if out <= 2*edgeRoom {
				return false
			}
			continue
		}
		w, _ := c.px(pWidth, room)
		least, _ := c.px(pMinWidth, room)
		if out < max(w, least)+c.pad(pPadLeft) {
			return false
		}
	}
	return true
}

// floated notes a floating box, w wide with its margins, which ends at the place fl says. It
// can be as wide as most.
func (f *flow) floated(c *computed, fl float, w, most float64) {
	f.rough = true
	b, next, nextBy := f.at(fl.top, 1, false)
	for ; w < most && next < infinite && w > f.across()-b.left-b.right; b, next, nextBy = f.at(fl.top, 1, false) {
		fl.bottom, fl.bottomBy = fl.bottom+next-fl.top, fl.bottomBy.or(nextBy)
		fl.top = next
	}
	all, _, _ := f.at(fl.top, 1, true)
	fl.left, fl.give = c.own[pFloat] == "left", c.give()+b.give[1]
	if fl.left {
		fl.give = c.give() + b.give[0]
	}
	if fl.edge, fl.far = f.left+b.left+w, f.left+all.left+most; !fl.left {
		fl.edge, fl.far = f.left+f.width-b.right-w, f.left+f.width-all.right-most
	}
	fl.edBy = f.leftBy.plus(b.leftBy).plus(fl.edBy)
	f.far = max(f.far, f.left+b.left+b.right+w) // a box as wide as what is in it has room for its floats
	f.float(fl)
	if f.line > 0 { // what is on the line makes room for it
		b, _, _ := f.at(f.y, 1, false)
		f.x, f.xBy = f.x+b.left-f.taken.left, f.xBy.plus(b.leftBy.since(f.taken.leftBy))
		f.taken = b
	}
}

// avoid starts a box that does not let floats into it beside them, or below them when it
// has no room there. It returns the width that is left for what is in the box, or 0 when
// no float is beside it.
func (f *flow) avoid(c *computed, tag string) float64 {
	pads := c.pad(pPadLeft) + c.pad(pPadRight)
	w, most := pads, pads
	if _, state := c.px(pWidth, 0); state == lenKnown {
		w, most = w+c.wide, most+c.wide
	} else if c.shrinks(tag, false) {
		_, most = c.need() // how wide a table is depends on what is in it
	} else if pads <= 0 {
		w, most = -infinite, -infinite // it has room anywhere
	}
	f.fitBox(c, w, most, infinite)
	room := f.taken
	if two, _, _ := f.at(f.y, 2*c.lineHeight(), false); w < 0 { // a float can start beside the second line
		if two.left+two.right < f.width {
			room = two
			f.x, f.xBy = f.x+two.left-f.taken.left, f.xBy.plus(two.leftBy.since(f.taken.leftBy))
		} else { // then the box can be below them
			f.yBy[2].hi = max(f.yBy[2].hi, f.below(f.y+2*c.lineHeight())-f.y)
		}
	}
	if f.taken = (beside{}); room.left == 0 && room.right == 0 {
		return 0
	}
	f.x -= max(0, min(room.left, c.pad(pMarginLeft))) // the margin is below the float
	return max(1, f.width-room.left-room.right-pads)
}

// floatImage places an image that floats and says whether it can be seen.
func (f *flow) floatImage(c *computed, w float64, wBy rates, h float64, hBy rates, hidden bool) bool {
	h, hBy = f.imageHeight(c, h, hBy, hidden)
	if c.maybe != nil {
		hBy[2] = hBy[2].plus(c.maybe.high)
	}
	for _, p := range []prop{pMaxWidth, pMinWidth} {
		if v, state := c.px(p, c.room); state != lenKnown {
			continue
		} else if p == pMaxWidth {
			w = min(w, v)
		} else {
			w = max(w, v)
		}
		wBy = wBy.or(c.rate(p, true))
	}
	c.wide, c.slim = w, w
	if strings.Contains(c.own[pWidth], "%") {
		v, _ := c.px(pWidth, f.slim)
		c.slim = min(v, w)
	}
	give := w - c.slim
	if c.own[pBoxSizing] == "border-box" {
		c.wide -= c.pad(pPadLeft) + c.pad(pPadRight)
	}
	if c.zoom > 0 {
		w, wBy = c.zoomedBy(w), wBy.times(c.zoom, c.zoom)
		c.wide = w
	}
	c.slim = c.wide - give
	if f.line == 0 {
		f.settle()
	}
	at := *f
	at.drop(c, c.outer(), c.outer())
	at.pullRight(c, false, true, false, 0)
	fl := float{image: true, top: at.y, topBy: at.yBy, bottom: at.y + h, edBy: wBy, bottomBy: at.yBy.plus(hBy)}
	for _, p := range []prop{pPadTop, pPadBottom, pMarginTop, pMarginBottom} {
		fl.bottom, fl.bottomBy = fl.bottom+c.pad(p), fl.bottomBy.plus(c.rate(p, false))
	}
	x, y := at.x+c.pad(pMarginLeft)+c.pad(pPadLeft), at.y+c.pad(pMarginTop)+c.pad(pPadTop)
	tall := h
	if _, ok := c.size(pHeight); !ok {
		tall = max(h, 1) // a height that is not known is not a height of 0
	}
	seen := !f.unsure(c.win, x+w/2, y+h/2, 0, at.xBy.plus(wBy.times(0.5, 0.5)), at.yBy.plus(hBy.times(0.5, 0.5)), rates{}) &&
		!f.cut.off(x, y, w, tall, 0)
	fl.edBy = wBy
	f.folds += max(0, fl.bottom-fl.top)
	f.floated(c, fl, c.outer(), c.outer())
	f.cover += c.cover(w, h, hBy)
	if wBy.unknown() {
		f.grow(unknownMore, nil)
	}
	if least := w + wBy[2].lo; c.own[pFloat] == "left" && least < w && w > f.width-smallRoom && least < f.width {
		more := rates{2: {0, least}} // text can stand beside it, or below it
		f.xBy, f.leftBy = f.xBy.plus(more), f.leftBy.plus(more)
	}
	return seen
}
