// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "golang.org/x/net/html"

// This file follows the height of an element with a rule that may or may not apply to it, such
// as one in @supports. The element is laid out as its style is without the rule. How far each
// length is from that when the rule does apply counts as a doubt about the place of what comes
// next: see rates. How wide the element is then is not followed.

// leeway is how far, in px, the lengths of an element can be from what its style says.
type leeway struct {
	by         [firstInherited]rate // of margins, paddings and an indent
	minH, maxH rate                 // the least and the greatest that these are, not how far off
	high       rate                 // of the height of an image
	down       rate                 // of an offset from the top
	line       rate                 // of the height of a line
	more       float64              // how much more room it can take where it stands
	gone       bool                 // it can take no room there
	beside     bool                 // the boxes in it can stand beside each other
	below      bool                 // the boxes in it can stand below each other
	moves      bool                 // see computed.moves
	moved      bool                 // see computed.moved
}

var leewayProps = [...]prop{pMarginTop, pMarginBottom, pPadTop, pPadBottom, pMarginLeft, pPadLeft, pTextIndent}

func (r *rate) add(v float64) { r.lo, r.hi = min(r.lo, v), max(r.hi, v) }

func (r rate) plus(o rate) rate { return rateWithin(mostPx, r.lo+o.lo, r.hi+o.hi) }

func newLeeway(c *computed) *leeway {
	return &leeway{minH: rate{c.minH, c.minH}, maxH: rate{c.maxH, c.maxH}}
}

// add notes that n, which has the style c, can have the style alt. high is the height that an
// image has without a style.
func (l *leeway) add(n *html.Node, c, alt *computed, high float64) {
	image := n.Data == "img"
	was, now := c.own[pDisplay], alt.own[pDisplay]
	none := now == "none" || (image && now == "contents")
	flat := none || now == "contents" || (!image && !alt.boxed(n.Data))
	for _, p := range leewayProps {
		v := 0.0
		upright := p == pMarginTop || p == pMarginBottom || p == pPadTop || p == pPadBottom
		if !none && now != "contents" && (!flat || !upright) {
			v = alt.length(p, n.Data)
		}
		if d := v - c.length(p, n.Data); alt.opaque(p) != c.opaque(p) {
			l.by[p].add(-unknownPx)
			l.by[p].add(unknownPx)
		} else {
			l.by[p].add(d)
		}
	}
	if flat {
		l.minH.add(0)
		l.maxH.add(infinite)
	} else {
		l.minH.add(alt.minH)
		l.maxH.add(alt.maxH)
		if alt.heightBy.unknown() && !c.heightBy.unknown() {
			l.maxH.add(infinite)
			l.minH.add(unknownPx)
		}
	}
	if dropTags[n.Data] && !none { // how high it is comes from more than its height: see flow.picture
		for _, p := range [...]prop{pDisplay, pWidth, pMinWidth, pMaxWidth, pHeight, pMinHeight, pMaxHeight} {
			if c.own[p] != alt.own[p] {
				l.gone, l.more = true, unknownPx
			}
		}
	}
	l.down.add(alt.lowered() - c.lowered())
	if image && !none {
		l.high.add(alt.imageHigh(high) - c.imageHigh(high))
	}
	ratio := 1.0
	if c.font > 0 {
		ratio = max(1, alt.font/c.font) // larger letters also take more lines
	}
	l.line.add(alt.lineHeight()*ratio - c.lineHeight())

	stands := func(s *computed, display string) bool { return display != "none" && !s.outOfFlow() && !s.floats() }
	switch in, then := stands(c, was), stands(alt, now); {
	case in && !then, was != "contents" && now == "contents":
		l.gone = true
	case then && !in:
		l.more = unknownPx
	case in && !image && !c.boxed(n.Data) && !flat:
		l.more = max(l.more, alt.minH+alt.length(pPadTop, "")+alt.length(pPadBottom, "")+
			max(0, alt.length(pMarginTop, n.Data))+max(0, alt.length(pMarginBottom, n.Data))+2*alt.lineHeight())
	}
	l.beside = l.beside || (alt.kids != c.kids && c.kids != kidsRow) || (alt.less && !c.less) ||
		alt.own[pGridColumns] != c.own[pGridColumns] || alt.own[pGridFlow] != c.own[pGridFlow]
	l.below = l.below || (c.kids == kidsRow && alt.kids != kidsRow)
	l.moves, l.moved = l.moves || alt.moves(), l.moved || alt.moved()
}

// length reads a length that takes room, in px.
func (c *computed) length(p prop, tag string) float64 {
	if p == pMarginTop || p == pMarginBottom {
		return c.margin(p, tag)
	}
	return c.pad(p)
}

// lowered is how far an offset moves the element down.
func (c *computed) lowered() float64 {
	switch pos := c.own[pPosition]; {
	case pos == "relative", c.outOfFlow():
		return c.offset()
	}
	return 0
}

// attrHeight is the height that image n has without a style, in px.
func attrHeight(n *html.Node) float64 {
	if n.Data != "img" {
		return 0
	}
	s, _ := attrOf(n, "height")
	d, _ := dimension(s)
	l, _ := evalLength(d, lenCtx{})
	return l.v
}

// imageHigh is how high an image is without its padding. attr is its attrHeight.
func (c *computed) imageHigh(attr float64) float64 {
	h, ok := c.size(pHeight)
	if !ok && c.own[pHeight] == "" {
		h = attr
	}
	none := flow{high: -1}
	h, _ = none.imageHeight(c, h, rates{}, true)
	return h
}

// widen gives c the leeway l.
func (c *computed) widen(l *leeway) {
	c.maybe = l
	if l.line != (rate{}) {
		c.lineOff.add(l.line.lo) // that of a style around it is one of these
		c.lineOff.add(l.line.hi)
		c.lineSrc = new(byte)
	}
}

// next is where a block after what is read so far would start.
func (f *flow) next() float64 { return max(f.y+f.line, f.low) + f.margin + f.pull }

// spread adds a doubt to the place of what comes after the box that was just read. side is true
// for a box that stands beside others, and was is where the flow was before the box.
func (f *flow) spread(was *flow, side bool, by rate) {
	switch {
	case len(f.floats) > len(was.floats):
		fl := &f.floats[len(f.floats)-1]
		fl.bottomBy[2] = fl.bottomBy[2].plus(by)
	case side:
		f.lineBy[2], f.lineSrc = f.lineBy[2].plus(by), nil
	default:
		f.yBy[2] = f.yBy[2].plus(by)
	}
}

// without is for a box that may not take the room it has taken since was.
func (f *flow) without(was *flow, side bool) {
	took := f.next() - was.y
	if n := len(f.floats); n > len(was.floats) {
		took = f.floats[n-1].bottom - f.floats[n-1].top
	}
	f.spread(was, side, rate{min(0, -took), max(0, -took)})
}

// fills is for a box that is taken to be empty since was. In whole it has all that is in it.
func (f *flow) fills(whole, was *flow, side bool) {
	more := whole.next() - f.next()
	if n := len(f.floats); n > len(was.floats) && n == len(whole.floats) {
		more = whole.floats[n-1].bottom - f.floats[n-1].bottom
	}
	f.spread(was, side, rate{0, max(0, more)})
}

// may adds what is not known about the room that an element with style c takes, in one with
// style parent. was is where the flow was before it.
func (f *flow) may(was *flow, c, parent *computed, tag string, item bool) {
	side := c.own[pDisplay] != "none" && !c.outOfFlow() && (item || f.sideways(c, tag) || !c.boxed(tag))
	if m := c.maybe; m != nil {
		if m.gone {
			f.without(was, side)
		}
		if m.more > 0 {
			f.spread(was, side, rate{0, m.more})
		}
	}
	if m := parent.maybe; m != nil {
		if m.beside {
			f.without(was, side)
		}
		if m.below {
			f.spread(was, side, rate{0, unknownPx})
		}
	}
}
