// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "strings"

// This file follows the boxes that float beside the text. A float takes room from the lines
// next to it and none from the lines below it. What does not fit beside it goes below it.

const (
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
	leftBy      rates
	image       bool
	give        [2]float64 // how much less that is in the narrowest window
}

// from is where the line starts, and space how wide it is.
func (f *flow) from() float64 { return f.left + f.taken.left }

func (f *flow) space() float64 {
	w := f.width - f.taken.left - f.taken.right
	if f.taken.image {
		w /= wideLetters // a line that ends too late would put the text too high
	}
	return w
}

// room is how wide the line is taken to be for a word. Letters of a font that is not known can
// be narrower than they are taken to be, so that is more than the line has.
func (f *flow) room(exact bool) float64 {
	if exact {
		return f.width - f.taken.left - f.taken.right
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
		if next == infinite || w <= f.width-b.left-b.right {
			f.taken = b
			break
		}
		f.y, f.yBy = next, f.yBy.or(nextBy)
	}
	for range len(f.floats) + 1 {
		b, next, _ := f.at(low, high, true)
		if room := b.left + b.right; next == infinite || (most <= f.width-room && w-give <= f.slim-room+b.give[0]+b.give[1]) {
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
	if w < most && most > f.width-f.taken.left-f.taken.right {
		f.x, f.xBy, f.taken = f.x-f.taken.left, f.xBy.since(f.taken.leftBy), beside{}
	}
}

// beside starts a box in the line that is as wide as what is in it, beside the floats.
func (f *flow) beside(c *computed) {
	w, most := c.need()
	if f.line > 0 && f.x > f.from() && f.x+w > f.from()+f.space()*wrapRoom {
		f.newline()
	}
	if f.line == 0 {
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
	return side || c.outOfFlow() || c.keepsMargins() || tag == "table" || tag == "hr" || strings.HasPrefix(c.own[pDisplay], "table") ||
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
		return pads, infinite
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
	if f.line > 0 && x+w > f.left+f.width-f.taken.right {
		f.newline()
	}
	if f.line > 0 && x+most+f.part > f.left+f.width-f.taken.right {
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

// floated notes a floating box, w wide with its margins, which ends at the place fl says. It
// can be as wide as most.
func (f *flow) floated(c *computed, fl float, w, most float64) {
	f.rough = true
	b, next, nextBy := f.at(fl.top, 1, false)
	for ; w < most && next < infinite && w > f.width-b.left-b.right; b, next, nextBy = f.at(fl.top, 1, false) {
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
	if tag == "hr" {
		pads += 2
	}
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

// floatImage places an image that floats and says whether it can be seen. It can have a
// border.
func (f *flow) floatImage(c *computed, w, border float64, wBy rates, h float64, hBy rates, hidden bool) bool {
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
		w, wBy = w*c.zoom, wBy.times(c.zoom, c.zoom)
		c.wide = w
	}
	c.slim = c.wide - give
	if f.line == 0 {
		f.settle()
	}
	at := *f
	at.drop(c, c.outer(), c.outer()+2*border)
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
	wBy[2].hi += 2 * border
	fl.edBy, fl.bottomBy[2].hi = wBy, fl.bottomBy[2].hi+2*border
	f.floated(c, fl, c.outer(), c.outer()+2*border)
	if wBy.unknown() {
		f.grow(unknownMore, nil)
	}
	return seen
}
