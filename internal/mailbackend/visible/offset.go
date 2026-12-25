// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"

	"golang.org/x/net/html"
)

// direction is the way the text of an element can go: from left to right, from right to
// left, or both when that is not known.
type direction uint8

const (
	leftToRight direction = 1 << iota
	rightToLeft
	eitherWay = leftToRight | rightToLeft
)

// facing is what the offsets of a positioned box go by. When left and right are both set, the
// direction of the box around it says which of them moves it.
type facing struct {
	own     direction // the one of the element
	flow    direction // the one of the box around what is in the element
	placed  direction // the one of the box that places what is in it and out of the flow
	page    direction // the one of the page, which can be scrolled only that way
	turned  bool      // lines can go from top to bottom here
	pinned  bool      // a box around the element shows nothing outside it, or stays in its place
	letters bool      // the message has letters that go from right to left
}

var pageFacing = facing{own: leftToRight, flow: leftToRight, placed: leftToRight, page: leftToRight}

// or is f where the element can also have the style of o.
func (f facing) or(o facing) facing {
	return facing{f.own | o.own, f.flow | o.flow, f.placed | o.placed, f.page | o.page, f.turned || o.turned, f.pinned || o.pinned, f.letters || o.letters}
}

// lettersRTL is true when an HTML text has a letter or a mark that goes from right to left. It
// looks at all of the source, also at what is not text, so that it never misses one.
func lettersRTL(src string) bool {
	return strings.ContainsFunc(html.UnescapeString(src), func(r rune) bool {
		return r >= 0x590 && r <= 0x8FF || r == 0x200F || r >= 0xFB1D && r <= 0xFDFF || r >= 0xFE70 && r < 0xFEFF ||
			r >= 0x10800 && r <= 0x10FFF || r >= 0x1E800 && r <= 0x1EFFF
	})
}

// face sets the direction of the element, and with that which sides the insets are for that
// follow the text.
func (c *computed) face(tag string, p *props) {
	switch v := p[pDirection]; {
	case v.set && v.v == "auto", !v.set && tag == "bdi":
		// The first letter in it says which.
		c.rtl = c.rtl || v.set
		c.facing.own = leftToRight
		if c.facing.letters {
			c.facing.own = eitherWay
		}
	case v.set && !globalWords[v.v]:
		c.rtl = v.v != "ltr"
		switch v.v {
		case "ltr":
			c.facing.own = leftToRight
		case "rtl":
			c.facing.own = rightToLeft
		default:
			c.facing.own = eitherWay
		}
	case v.set && v.v == "initial":
		c.rtl, c.facing.own = false, leftToRight
	case v.set && strings.HasPrefix(v.v, "revert"):
		c.facing.own = eitherWay
	}
	c.facing.turned = c.facing.turned || p[pTurned].set
	if c.facing.own == rightToLeft {
		c.own[pLeft], c.own[pRight] = c.own[pLeftRTL], c.own[pRightRTL]
	}
	if c.facing.own != eitherWay {
		c.own[pLeftRTL], c.own[pRightRTL] = c.own[pLeft], c.own[pRight]
	}
}

// mirrored is the style with the offsets it has when the text of the element goes from right to
// left. ok is false when they are the same.
func (c *computed) mirrored() (o computed, ok bool) {
	if c.own[pLeft] == c.own[pLeftRTL] && c.own[pRight] == c.own[pRightRTL] {
		return o, false
	}
	o = *c
	o.own[pLeft], o.own[pRight] = c.own[pLeftRTL], c.own[pRightRTL]
	return o, true
}

// faces works out what the offsets of the elements in this one go by. c.facing is then still
// what its own offsets go by.
func (c *computed) faces(tag string) {
	f := &c.facing
	first, _, _ := strings.Cut(c.own[pDisplay], " ")
	if kind := layoutOf(tag, c.own[pDisplay]); kind != layoutCell && (!c.boxed(tag) || tableTags[tag] || strings.Contains(first, "table")) {
		f.flow |= f.own
	} else {
		f.flow = f.own
	}
	switch c.own[pPosition] {
	case "relative", "absolute", "fixed", "sticky":
		f.placed = f.own
	default:
		for _, p := range []prop{pPosition, pTransform, pTranslate, pScale, pFilter, pContain, pContentVisibility, pOdd} {
			if v := c.own[p]; v != "" && v != "none" && v != "static" {
				f.placed |= f.own
			}
		}
	}
	pos, rect, path := c.own[pPosition], c.own[pClip], c.own[pClipPath]
	f.pinned = f.pinned || pos == "fixed" || pos == opaqueValue || rect != "" && rect != "auto" || path != "" && path != "none"
	switch tag {
	case "html":
		f.page, f.placed = f.own, f.own
	case "body":
		f.page, f.placed = f.page|f.own, f.placed|f.own
	}
}

// idle is true for an offset that does not move the box, because the one on the other side
// does. clips is true when the element, or one around it, clips what overflows it.
func (c *computed) idle(p prop, clips bool) bool {
	pos, f := c.own[pPosition], &c.facing
	if f.turned || pos != "relative" && pos != "absolute" {
		return false
	}
	way, other, size, wins := f.flow, pTop, pHeight, true
	if pos == "absolute" {
		way = f.placed
	}
	switch p {
	case pTop:
		return false
	case pBottom:
		// A part of a height that is not set counts as auto.
		wins = pos == "absolute" || !strings.Contains(c.own[pTop], "%")
	case pRight:
		other, size, wins = pLeft, pWidth, way == leftToRight
	case pLeft:
		other, size, wins = pRight, pWidth, way == rightToLeft
	}
	if pos == "absolute" && c.between(p) {
		return false
	}
	if pos == "absolute" && (clips || p == pLeft) {
		// Without a size of its own the box goes from the one offset to the other.
		if _, state := c.px(size, 0); state != lenKnown {
			return false
		}
	}
	return wins && !c.auto(other)
}

// between is true when the place of the box between its offset p and the one on the other side
// goes by both of them, because of an automatic margin or an alignment.
func (c *computed) between(p prop) bool {
	margins, align := [...]prop{pMarginLeft, pMarginRight}, pJustifySelf
	if p == pBottom {
		margins, align = [...]prop{pMarginTop, pMarginBottom}, pAlignSelf
	}
	for _, m := range margins {
		if v := c.own[m]; v == "auto" || v == opaqueValue {
			return true
		}
	}
	switch c.own[align] {
	case "", "auto", "normal", "stretch", "start":
		return false
	}
	return true
}

// scrolls is true when a box can be scrolled to after its offset p, which is right or bottom,
// has moved it out of the box it is placed in on that side.
func (c *computed) scrolls(p prop, inClip bool) bool {
	pos, f := c.own[pPosition], &c.facing
	return !inClip && !f.turned && !f.pinned && pos != "fixed" && pos != opaqueValue &&
		(p == pBottom || f.page == leftToRight)
}

// movesOff is true when the offset p moves the box so far that its text is not seen. clips is
// true when the element clips what overflows it, and inClip when one around it does.
func (c *computed) movesOff(p prop, clips, inClip bool) bool {
	if c.idle(p, clips || inClip) {
		return false
	}
	pos, least, most := c.own[pPosition], farBefore+0.0, farAfter+0.0
	if p == pRight || p == pBottom {
		// Below 0 these move the box to where left and top do above 0, and the other way round.
		if c.scrolls(p, inClip) {
			least = -farAfter
		}
		if pos == "relative" || pos == opaqueValue {
			most = -farBefore
		}
	}
	if c.when(p, func(v float64) bool { return v <= least || v >= most }, 100) {
		return true
	}
	if pos == "relative" {
		return false
	}
	// An offset of 100% or more puts the box past the far edge of the box it is placed in.
	v, state := c.px(p, 100)
	if fixed, _ := c.px(p, 0); state == lenKnown && fixed >= 0 && v-fixed >= 100 {
		return true
	}
	if p != pRight {
		return false
	}
	// So does one from the right that is as long as that box is wide.
	wide := mailWidth
	if asksWindow(c.own[p]) {
		if wide = desktopWindow.w; c.win != nil {
			wide = c.win.w
		}
	}
	v, state = c.px(p, wide)
	return state == lenKnown && v+c.reach(p) >= wide
}
