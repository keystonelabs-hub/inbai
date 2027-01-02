// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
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
	stuck   bool      // a box around it stays in its place from side to side
	letters bool      // the message has letters that go from right to left
	bounded bool      // the html or the body element can keep its direction from the page
	late    bool      // what is in a box that cuts, see cut, can start further on than that box does
	within  bool      // a box around it, or its own, cuts off what is outside it on some side
	lost    bool      // a box around it places what is in it and out of the flow, not the page
	held    bool      // the same for what stays in its place in the window

	high float64 // the height of the box that goes with placed, or infinite when it is not known
	cuts bool    // that box shows nothing above or below it

	// A box around the element that has no width of its own shows nothing outside it. whole is
	// true when what is in the element is as wide as that box, and wide is the last width that
	// a box around that one has, or mailWidth when that is more.
	cut, whole bool
	wide       float64
}

// badDir is the direction of a body element with a dir attribute that has no known value. Some
// browsers then take it as from left to right, and others leave the attribute out.
const badDir = "bad"

var pageFacing = facing{own: leftToRight, flow: leftToRight, placed: leftToRight, page: leftToRight, high: infinite, wide: mailWidth}

// or is f where the element can also have the style of o.
func (f facing) or(o facing) facing {
	return facing{f.own | o.own, f.flow | o.flow, f.placed | o.placed, f.page | o.page, f.turned || o.turned, f.pinned || o.pinned,
		f.stuck || o.stuck, f.letters || o.letters, f.bounded || o.bounded, f.late || o.late, f.within || o.within, f.lost || o.lost, f.held || o.held, min(f.high, o.high), f.cuts || o.cuts, f.cut || o.cut, f.whole || o.whole, min(f.wide, o.wide)}
}

// ordersLetters is true when an HTML text has an element or a sign that says which way letters go.
func ordersLetters(src string) bool {
	return strings.Contains(asciiLower(src), "<bdo") || strings.ContainsFunc(html.UnescapeString(src), func(r rune) bool {
		return r == 0x200E || r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069
	})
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
		// The first letter in it says which. Without one that goes from right to left it is the other way.
		c.rtl = c.facing.letters && (c.rtl || v.set)
		c.facing.own = leftToRight
		if c.facing.letters {
			c.facing.own = eitherWay
		}
	case v.set && v.v == badDir:
		c.facing.own |= leftToRight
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
	c.facing.turned = c.vertical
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
	o.far[pLeft], o.far[pRight] = c.far[pLeftRTL], c.far[pRightRTL]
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
		c.places(tag)
	default:
		for _, p := range []prop{pPosition, pTransform, pTransformMoz, pTranslate, pScale, pRotate, pFilter, pContain, pContentVisibility, pOdd} {
			if v := c.own[p]; v != "" && v != "none" && v != "static" {
				f.placed |= f.own
				c.places(tag)
			}
		}
	}
	pos, rect, path := c.own[pPosition], c.own[pClip], c.own[pClipPath]
	f.pinned = f.pinned || pos == "fixed" || pos == opaqueValue || rect != "" && rect != "auto" || path != "" && path != "none"
	f.stuck = f.stuck || pos == "sticky" && (!c.auto(pLeft) || !c.auto(pRight))
	switch tag {
	case "html":
		f.page, f.placed, f.bounded = f.own, f.own, c.bounds()
	case "body": // the page goes the way it goes, whatever the html element says
		// With a bound, a mail app may take the direction of either element or none, so text
		// has to be in view in each case.
		if f.bounded = f.bounded || c.bounds(); f.bounded {
			f.page |= f.own | leftToRight
		} else {
			f.page = f.own
		}
		f.placed = f.own
	}
	c.cutsAcross(tag)
	f.within = f.within || tag != "body" && tag != "html" && (clipping(c.own[pOverflowX]) || clipping(c.own[pOverflowY]) || c.containsPaint() || c.trimmed())
	f.late = f.cut && (f.late || c.kids != kidsFlow || c.floats() || c.own[pTextIndent] != "" || c.own[pTransform]+c.own[pTransformMoz] != "" || c.own[pTranslate] != "" || (c.own[pRotate] != "" && c.own[pRotate] != "none") ||
		c.unsure(pMarginLeft) || c.unsure(pMarginRight) || c.unsure(pPadLeft) || c.unsure(pPadRight) || c.inset(pMarginLeft, pPadLeft) || c.inset(pMarginRight, pPadRight))
}

// bounds is true for a style with which an html or a body element does not pass its direction
// on to the page, or may not.
func (c *computed) bounds() bool {
	contain, shown := c.own[pContain], c.own[pContentVisibility]
	return contain != "" && contain != "none" || shown != "" && shown != "visible" || c.own[pOdd] != "" ||
		c.own[pDisplay] == "contents" || c.own[pDisplay] == opaqueValue
}

// inset is true when the margin and the padding on one side move the text in the box far in.
func (c *computed) inset(margin, pad prop) bool {
	m, _ := c.px(margin, mailWidth)
	p, _ := c.px(pad, mailWidth)
	return m+p+c.rim(pad) >= -farBefore
}

// places keeps the height of the element for what it places.
func (c *computed) places(tag string) {
	f := &c.facing
	f.high, f.cuts, f.lost = infinite, false, true
	f.held = f.held || c.holdsFixed() || c.own[pOdd] != ""
	if c.minH == c.maxH && c.maxH < infinite {
		f.high = c.maxH - c.rims.top - c.rims.bottom + c.win.dip(c.heightBy)
	}
	if tag != "body" && tag != "html" {
		x, y := c.own[pOverflowX], c.own[pOverflowY]
		f.cuts = clipping(y) || clipping(x) && x != "clip" || c.containsPaint() || c.trimmed()
	}
}

// cutsAcross keeps whether the element cuts what is in it from side to side and has no width.
func (c *computed) cutsAcross(tag string) {
	f := &c.facing
	if !c.boxed(tag) {
		return
	}
	if width, ok := c.size(pWidth); ok && !f.cut {
		f.wide = max(width, mailWidth)
	}
	x, y := c.own[pOverflowX], c.own[pOverflowY]
	switch {
	case tag == "body", tag == "html": // the window cuts it, and that can be scrolled
	case clipping(x), clipping(y) && y != "clip", c.containsPaint(), c.trimmed():
		f.cut, f.whole = true, true
	case !c.auto(pWidth), !c.auto(pMaxWidth), c.floats(), c.outOfFlow(), layoutOf(tag, c.own[pDisplay]) != layoutBlock:
		f.whole = false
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
	if pos == "absolute" && c.pulled(p) != pullNone {
		return false
	}
	if pos == "absolute" && (clips || p == pLeft && f.page != rightToLeft) {
		// Without a size of its own the box goes from the one offset to the other.
		if _, state := c.px(size, 0); state != lenKnown {
			return false
		}
	}
	return wins && !c.auto(other)
}

// pull says how much an offset counts when the one on the other side is set too.
type pull uint8

const (
	pullNone pull = iota
	pullHalf      // the box is in the middle between the two
	pullFull
)

// pulled is how much the offset p moves a box that has a size of its own and an offset on the
// other side, because of an automatic margin or an alignment.
func (c *computed) pulled(p prop) pull {
	near, far, align := pMarginRight, pMarginLeft, pJustifySelf
	switch p {
	case pLeft:
		near, far = far, near
	case pBottom:
		near, far, align = pMarginBottom, pMarginTop, pAlignSelf
	}
	// Where the two offsets leave no room, a box that would start before the box it is placed in
	// starts where that one does. A margin or an alignment has to say otherwise.
	v, state := c.px(p, 0)
	most, _ := c.px(p, farAfter)
	squeezed := state == lenKnown && min(v, most)-c.reach(p) >= 0
	switch n, f := c.own[near], c.own[far]; {
	case n == opaqueValue, f == opaqueValue:
		return pullFull
	case n == "auto" && f == "auto":
		if squeezed && p != pBottom {
			return pullNone
		}
		return pullHalf
	case n == "auto":
		return pullNone
	case f == "auto":
		return pullFull
	}
	word, unsafe := alignOf(c.own[align], align == pJustifySelf)
	switch {
	case word == "", word == "auto", word == "normal", word == "stretch", word == "start",
		squeezed && !unsafe && word != opaqueValue:
		return pullNone
	case word == "center":
		return pullHalf
	}
	return pullFull
}

// alignOf reads the value of align-self or justify-self. The one of place-self has both, the
// first for align-self. unsafe is true when the box can go out of the one it is placed in.
func alignOf(v string, justify bool) (word string, unsafe bool) {
	f := strings.Fields(v)
	for range 2 {
		n := 1
		if len(f) > 1 && (f[0] == "first" || f[0] == "last" || f[0] == "safe" || f[0] == "unsafe") {
			n = 2
		}
		if len(f) < n {
			return word, unsafe
		}
		word, unsafe = f[n-1], f[0] == "unsafe"
		if f = f[n:]; !justify || len(f) == 0 {
			break
		}
	}
	return word, unsafe
}

// scrolls is true when a box can be scrolled to after its offset p has moved it below the box
// it is placed in, or out of it on the side a page can be scrolled to.
func (c *computed) scrolls(p prop, inClip bool) bool {
	pos, f := c.own[pPosition], &c.facing
	return !inClip && !f.turned && !f.pinned && pos != "fixed" && pos != opaqueValue && (p == pBottom || !f.stuck)
}

// movesOff is true when the offset p moves the box so far that its text is not seen. clips is
// true when the element clips what overflows it, and inClip when one around it does.
func (c *computed) movesOff(p prop, clips, inClip bool) bool {
	if c.idle(p, clips || inClip) {
		return false
	}
	switch p {
	case pTop:
		return c.goesOff(p, false, clips, inClip) || c.blockOff(pBlockStart, clips, inClip)
	case pBottom:
		return c.goesOff(p, true, clips, inClip) || c.above(clips) || c.blockOff(pBlockEnd, clips, inClip)
	}
	// A page that goes from left to right cannot be scrolled to what is before its left edge, and
	// one that goes from right to left not to what is after its right edge. In a box that clips,
	// neither side can be scrolled to, but a relative box moves from where its line starts.
	page := c.facing.page
	if inClip && (c.facing.own != rightToLeft || c.own[pPosition] != "relative") {
		page |= leftToRight
	}
	return page&leftToRight != 0 && c.goesOff(p, p == pRight, clips, inClip) ||
		page&rightToLeft != 0 && c.goesOff(p, p == pLeft, clips, inClip) || c.cutOff(p)
}

// blockOff is movesOff for pBlockStart or pBlockEnd in text with lines from top to bottom. There
// they are from the left or from the right, and which is not known here. From the right is off
// sooner.
func (c *computed) blockOff(p prop, clips, inClip bool) bool {
	if !c.facing.turned || c.auto(p) {
		return false
	}
	o := *c
	o.own[pLeft], o.own[pRight] = "", c.own[p]
	return o.goesOff(pRight, true, clips, inClip)
}

// goesOff is movesOff for one offset. back is true when it moves the box, above 0, to the side
// that cannot be scrolled to.
func (c *computed) goesOff(p prop, back, clips, inClip bool) bool {
	pos, least, most := c.own[pPosition], farBefore+0.0, farAfter+0.0
	if back {
		// Below 0 these move the box to where the others do above 0, and the other way round.
		if c.scrolls(p, inClip) {
			least = -farAfter
		}
		// This also leaves out a text that a relative bottom moves up next to a picture that is
		// higher than that. The height of a picture is often not known here, and without it the
		// text can just as well be above the page.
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
	if state != lenKnown {
		return false
	}
	more := 0.0
	if back && p != pBottom {
		more = c.beyond(p, 100) - c.beyond(p, 0)
	}
	if fixed, _ := c.px(p, 0); fixed >= 0 && v-fixed+more >= 100 {
		return true
	}
	// So does one that is as long as that box is wide, on the side that cannot be scrolled to.
	wide, high, asks := mailWidth, infinite, asksWindow(c.own[p])
	if pos == "fixed" { // there it is the window
		high = windowHeights[len(windowHeights)-1]
	}
	if asks {
		win := c.win
		if win == nil {
			win = &desktopWindow
		}
		if wide = win.w; pos == "fixed" || p == pBottom && !c.facing.lost { // an absolute box on the page counts from the first window of it
			high = win.h
		}
	}
	switch {
	case p == pLeft || p == pRight:
		if !back && pos != "fixed" {
			return false
		}
	case back:
		wide = min(high, farAfter)
	default:
		wide = high
	}
	pct := wide
	if math.IsInf(wide, 1) {
		return false
	}
	v, _ = c.px(p, pct)
	return v+c.reach(p)+c.beyond(p, pct) >= wide
}

// beyond is how much further than its offset p the text of a box starts, because of the margin
// and the padding on that side. pct is what a percentage is a part of.
func (c *computed) beyond(p prop, pct float64) (more float64) {
	margin, pad, other, size := pMarginRight, pPadRight, pLeft, pWidth
	switch p {
	case pTop:
		return 0
	case pLeft:
		margin, pad, other = pMarginLeft, pPadLeft, pRight
	case pBottom:
		margin, pad, other, size, pct = pMarginBottom, pPadBottom, pTop, pHeight, c.room
	}
	if _, state := c.px(size, 0); !c.auto(other) && (state != lenKnown || c.pulled(p) == pullHalf) {
		return 0 // the text starts at the other side of the box
	}
	for _, q := range []prop{margin, pad} {
		v, state := c.px(q, pct)
		if state == lenOpaque {
			return farAfter
		}
		more += max(0, v+c.reach(q)) + c.rim(q)
	}
	return more
}

// above is true when the bottom of a box puts it above the box it is placed in, and that one or
// the box itself shows nothing there. Where they do, it is true only when the box is so far up
// that a label next to the box it is placed in would not be there.
func (c *computed) above(clips bool) bool {
	f := &c.facing
	v, state := c.px(pBottom, f.high)
	if c.own[pPosition] != "absolute" || math.IsInf(f.high, 1) || state != lenKnown {
		return false
	}
	v += c.reach(pBottom)
	cuts, far := f.cuts, -farBefore+0.0
	if !c.auto(pTop) {
		_, height := c.px(pHeight, 0)
		switch k := c.pulled(pBottom); {
		case k == pullHalf:
			far = infinite
		case k == pullNone, height != lenKnown && c.own[pMarginTop] == "auto":
			// It goes from the one offset to the other, and its text starts at the top.
			cuts, far = clips, infinite
		}
	}
	v += c.beyond(pBottom, 0)
	return cuts && v >= f.high || v-f.high >= far
}

// cutOff is true when the offset p moves a box that stays in the flow past the end of a box
// around it that shows nothing there. What is known of the place of the box is for one window.
func (c *computed) cutOff(p prop) bool {
	f := &c.facing
	if !f.cut || c.own[pPosition] != "relative" || p != pLeft && p != pRight {
		return false
	}
	wide := f.wide
	if asksWindow(c.own[p]) {
		if wide = desktopWindow.w; c.win != nil {
			wide = c.win.w
		}
	}
	fixed, state := c.px(p, 0)
	if state != lenKnown {
		return false
	}
	v, _ := c.px(p, 100)
	part := v - fixed
	if !(f.whole && fixed >= 0 && part >= 100) && fixed+c.reach(p) < wide {
		return false
	}
	px, pct := c.pullsBack(p)
	if px == 0 && pct == 0 {
		return true
	}
	// Of a text that starts just before the end, most can be out of sight.
	fixed, part = fixed+px-farBefore, part+pct
	return f.whole && fixed+(part-100)/100*mailWidth > 0 || fixed+c.reach(p) > wide
}

func noOpTransform(v string) bool { return v == "" || v == "none" }

func noOpRotate(v string) bool { return v == "" || v == "none" }

func noOpScale(v string) bool {
	if v == "" || v == "none" {
		return true
	}
	words := cssWords(v, "")
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		l, ok := evalLength(w, lenCtx{16, 1, 16, nil})
		if !ok || l.v != 1 {
			return false
		}
	}
	return true
}

// isRightAligned reports whether an element aligns its own content to the right edge.
func (c *computed) isRightAligned() bool {
	return c.align == "right" || c.align == "end" || c.own[pFloat] == "right"
}

// plainPxVal reads a fixed px offset (or 0 without unit). set is false when empty or auto.
func plainPxVal(v string) (px float64, set, ok bool) {
	if v == "" || v == "auto" {
		return 0, false, true
	}
	if !plainPx(v) {
		return 0, true, false
	}
	l, valid := evalLength(v, lenCtx{16, 100, 16, nil})
	return l.v, true, valid && !l.pct
}

// plainPxTranslate reads a fixed-px-only translate/translateX/translateY transform.
// Returns ok=false for any percentage, em/rem, calc, scale, rotate, or matrix.
func (c *computed) plainPxTranslate() (tx, ty float64, ok bool) {
	if !noOpScale(c.own[pScale]) || !noOpRotate(c.own[pRotate]) || c.own[pOdd] != "" {
		return 0, 0, false
	}
	if tr := c.own[pTranslate]; !noOpTransform(tr) {
		words := cssWords(tr, "")
		if len(words) > 3 {
			return 0, 0, false
		}
		for i, w := range words {
			px, _, valid := plainPxVal(w)
			if !valid || (i == 2 && px != 0) {
				return 0, 0, false
			}
			switch i {
			case 0:
				tx += px
			case 1:
				ty += px
			}
		}
	}
	if c.own[pTransform] != c.own[pTransformMoz] && !noOpTransform(c.own[pTransformMoz]) {
		return 0, 0, false
	}
	if tr := c.own[pTransform]; !noOpTransform(tr) {
		list, valid := funcList(tr)
		if !valid {
			return 0, 0, false
		}
		for _, fn := range list {
			args := splitTop(fn.args, isComma)
			if strings.Count(fn.args, ",") != len(args)-1 {
				return 0, 0, false
			}
			switch fn.name {
			case "translatex":
				if len(args) != 1 {
					return 0, 0, false
				}
				px, _, ok1 := plainPxVal(cssTrim(args[0]))
				if !ok1 {
					return 0, 0, false
				}
				tx += px
			case "translatey":
				if len(args) != 1 {
					return 0, 0, false
				}
				px, _, ok1 := plainPxVal(cssTrim(args[0]))
				if !ok1 {
					return 0, 0, false
				}
				ty += px
			case "translate":
				if len(args) < 1 || len(args) > 2 {
					return 0, 0, false
				}
				px, _, ok1 := plainPxVal(cssTrim(args[0]))
				if !ok1 {
					return 0, 0, false
				}
				tx += px
				if len(args) == 2 {
					py, _, ok2 := plainPxVal(cssTrim(args[1]))
					if !ok2 {
						return 0, 0, false
					}
					ty += py
				}
			default:
				return 0, 0, false
			}
		}
	}
	return tx, ty, true
}

// evalNestedPxOffset checks whether an element is either hidden strictly by its own fixed-px
// offset (allowing children to be evaluated by net sum) or pulled back into view from such an
// ancestor using the stricter farBefore (-100px) limit. Returns ok=false for all unclear cases.
func (c *computed) evalNestedPxOffset(tag string, parent *computed, item, clips, inClip, singleView, several bool) (net pxOffset, selfHidden, ok bool) {
	if !singleView || several || clips || inClip || parent.facing.within || c.facing.within ||
		parent.facing.stuck || c.facing.stuck || parent.facing.pinned || c.facing.pinned {
		return net, false, false
	}
	if c.facing.own != leftToRight || c.facing.flow != leftToRight || c.facing.placed != leftToRight ||
		c.facing.page != leftToRight || c.facing.turned || c.rtl || c.facing.letters {
		return net, false, false
	}
	if c.own[pOdd] != "" || c.own[pOddShape] != "" || c.own[pOddLine] != "" {
		return net, false, false
	}
	if c.floats() || layoutOf(tag, c.own[pDisplay]) == layoutCell || tableTags[tag] ||
		strings.Contains(c.own[pDisplay], "table") || item || c.kids != kidsFlow {
		return net, false, false
	}
	if c.own[pLeft] != c.own[pLeftRTL] || c.own[pRight] != c.own[pRightRTL] {
		return net, false, false
	}
	if c.hidesCheck(clips, inClip, true) {
		return net, false, false
	}
	var dx, dy float64
	pos := c.own[pPosition]
	hasPos := pos == "relative" || pos == "absolute"
	if pos != "" && pos != "static" && !hasPos {
		return net, false, false
	}
	if hasPos {
		lv, lSet, lOK := plainPxVal(c.own[pLeft])
		rv, rSet, rOK := plainPxVal(c.own[pRight])
		tv, tSet, tOK := plainPxVal(c.own[pTop])
		bv, bSet, bOK := plainPxVal(c.own[pBottom])
		if !lOK || !rOK || !tOK || !bOK || (lSet && rSet) || (tSet && bSet) {
			return net, false, false
		}
		if lSet {
			dx = lv
		} else if rSet {
			dx = -rv
		}
		if tSet {
			dy = tv
		} else if bSet {
			dy = -bv
		}
	}
	tx, ty, trOK := c.plainPxTranslate()
	if !trOK {
		return net, false, false
	}
	if !parent.netOff.active && (tx != 0 || ty != 0) {
		// Only start nested tracking from a plain fixed-px left/right/top/bottom offset.
		return net, false, false
	}
	if !parent.netOff.active && dx == 0 && dy == 0 {
		return net, false, false
	}
	if !parent.netOff.active && (c.own[pMarginLeft] != "" || c.own[pMarginTop] != "") {
		return net, false, false
	}
	net = pxOffset{x: parent.netOff.x + dx + tx, y: parent.netOff.y + dy + ty, active: true}
	out := net.x <= farBefore || net.x >= farAfter || net.y <= farBefore || net.y >= farAfter
	if !parent.netOff.active && !out {
		return net, false, false
	}
	return net, out, true
}

// pullsBack is how far a margin below 0 moves the text of a box back to where its offset p moves
// it from, in px and in percent. It is 0 when that is not known.
func (c *computed) pullsBack(p prop) (px, pct float64) {
	f, margin, pad, back := &c.facing, pMarginLeft, pPadLeft, leftToRight
	if p == pRight {
		margin, pad, back = pMarginRight, pPadRight, rightToLeft
	}
	// The margin moves the box only on the side its line starts at, and the text only when that
	// starts there too. Without a width of its own the box gets wider by as much.
	switch c.align {
	case "", "start", "justify":
	default:
		return 0, 0
	}
	if f.turned || f.late || f.flow != back || f.own != back || c.floats() || c.own[pJustifySelf] != "" || c.indent > 0 ||
		!noOpTransform(c.own[pTransform]) || !noOpTransform(c.own[pTransformMoz]) || !noOpTransform(c.own[pTranslate]) {
		return 0, 0
	}
	// A turned or mirrored box, one with a wide border, and one that lays its content out in its
	// own way can have the text at the other side.
	if !noOpScale(c.own[pScale]) || !noOpRotate(c.own[pRotate]) || c.own[pOdd] != "" || c.kids != kidsFlow {
		return 0, 0
	}
	for _, q := range []prop{margin, pad} {
		at0, state := c.px(q, 0)
		if state == lenOpaque {
			return 0, 0
		}
		at100, _ := c.px(q, 100)
		px, pct = px+at0+c.reach(q)+c.rim(q), pct+at100-at0
	}
	if px > 0 || pct > 0 {
		return 0, 0
	}
	return px, pct
}
