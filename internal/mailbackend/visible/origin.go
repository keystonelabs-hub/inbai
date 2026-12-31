// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
	"strings"
)

// origin is where a box stands that positions what is in it, and the edges around it.
type origin struct {
	x, y, w       float64
	cut           edges
	xBy, yBy, wBy rates
	cutBy         edgeRates
	foot          foot
	cover         float64 // see flow.cover
	low, lowCover float64 // where the box ends, or infinite, and cover there
	lowBy         rates
	gridPad       bool    // a grid with padding-top that positions what is in it: evaluate static top at both padding and content edge
	outer         *origin // the one that counts in a browser that does not go by this box, or nil
	hugs          bool    // see flow.hugs
	ends          bool    // the lower edge of cut is the end of the box itself, and no other box ends near it
	loose         bool    // how wide it is depends on what is in it, and w is only the most
	line          bool    // a box on a line stands in it, which counts instead and is not known here
	page, left    bool    // it is the page or the window, and nobody can scroll to what is before its left side
}

// whole is true for the page itself, which stands around the outermost box that cuts something off.
func (o *origin) whole() bool { return o.w == 0 && o.low == 0 }

// maxOrigins is how many places one box is looked at from. With more it is not shown.
const maxOrigins = 8

// place puts a box where its offsets say. When it is not certain which box they count
// from, a word must be inside the edges from each of the ones it can be.
func (f *flow) place(c *computed, tag string) {
	at := &f.origin
	if c.own[pPosition] == "fixed" {
		at = &f.still
	}
	if at.page {
		f.onPage(c, tag, at)
		return
	}
	from, outer := *f, at.outer
	f.placeFrom(c, tag, at)
	for n := 1; outer != nil; n, outer = n+1, outer.outer {
		if n == maxOrigins {
			f.cut = edges{infinite, -infinite, -infinite, infinite}
			return
		}
		o := from
		o.placeFrom(c, tag, outer)
		f.within(c.win, &o)
	}
}

// placeFrom puts a box where its offsets say when they count from at.
func (f *flow) placeFrom(c *computed, tag string, at *origin) {
	f.cut, f.cutBy = at.cut, at.cutBy
	f.stand(c, tag, at)
	if v, state := c.px(pLeft, at.w); state == lenKnown {
		f.x, f.xBy = at.x+v, at.xBy.plus(c.rateIn(pLeft, at.wBy, false))
	} else if v, state := c.px(pRight, at.w); state == lenKnown {
		w, set := c.px(pWidth, at.w)
		var beside rates
		if set == lenKnown { // the end is that of its margin, and the width that of what is in it
			w = c.boxOf(tag, w, c.pad(pPadLeft)+c.pad(pPadRight)) + c.pad(pMarginLeft) + c.pad(pMarginRight)
			beside = c.rate(pMarginLeft, false).plus(c.rate(pMarginRight, false))
			if b := c.own[pBoxSizing]; b != "border-box" && (b != "" || tag != "table") {
				beside = beside.plus(c.rate(pPadLeft, false)).plus(c.rate(pPadRight, false))
			}
		}
		x := at.x + at.w - v - w
		// Without a width all of its text is before the place it ends at.
		if set == lenNone && c.own[pMaxWidth] == "" && x-c.pad(pMarginRight)+c.movedBack() <= f.cut.left {
			f.cut = edges{infinite, -infinite, -infinite, infinite}
			return
		}
		if at.wBy.unknown() && f.cut.right < infinite {
			f.cut = edges{infinite, -infinite, -infinite, infinite}
			return
		}
		less := 0.0
		if set == lenNone && c.isSnug {
			w, less = c.snugIn(at.w - v)
			x = at.x + at.w - v - w
		}
		if end := at.x + at.w - v; end > f.cut.right+edgeRoom || x < f.cut.left || at.whole() && f.cut != noEdges {
			f.x = x
			by := func(p prop) rates { return c.rateIn(p, at.wBy, false) }
			f.xBy = at.xBy.plus(at.wBy).minus(by(pRight)).minus(by(pWidth)).minus(beside).plus(rates{2: {0, less}})
			f.slides += less
		}
	}
}

// movedBack is how far to the right a transform of the box itself is sure to draw it.
func (c *computed) movedBack() float64 {
	if !c.plainMove() {
		return 0
	}
	return max(0, min(c.drawn.by[0], c.drawnMoz.by[0]))
}

// within also keeps what is read next inside the edges of o, which is the same box in
// another place. Seen from here they lie as far away as the two places do.
func (f *flow) within(win *window, o *flow) {
	x, y, xBy, yBy := f.x-o.x, f.y-o.y, f.xBy.minus(o.xBy), f.yBy.minus(o.yBy)
	was, by := f.cut, f.cutBy
	f.cut = edges{
		max(was.top, o.cut.top+y), min(was.right, o.cut.right+x),
		min(was.bottom, o.cut.bottom+y), max(was.left, o.cut.left+x),
	}
	near := func(old float64, oldBy edgeRate, edge float64, now edgeRate, move rates, end bool) edgeRate {
		return nearer(win, old, oldBy, edge, now.at.plus(move), now.size, end)
	}
	f.cutBy = edgeRates{
		top:    near(was.top, by.top, o.cut.top+y, o.cutBy.top, yBy, false),
		right:  near(was.right, by.right, o.cut.right+x, o.cutBy.right, xBy, true),
		bottom: near(was.bottom, by.bottom, o.cut.bottom+y, o.cutBy.bottom, yBy, true),
		left:   near(was.left, by.left, o.cut.left+x, o.cutBy.left, xBy, false),
	}
	if f.cut.right == was.right {
		f.cutBy.held = by.held
	}
}

// holdsFixed is true for a box with a transform, a filter or a layout of its own, also one
// that changes nothing. What is in it goes by that box, even when it is fixed.
func (c *computed) holdsFixed() bool {
	return c.containsLayout() || slices.ContainsFunc([]prop{pTransform, pTransformMoz, pTranslate, pScale, pRotate, pFilter}, func(p prop) bool {
		return c.own[p] != "" && c.own[p] != "none"
	})
}

// surelyPlaced is true for a box with a position that every browser takes, and that stands
// where flow says. A browser draws the legend of a fieldset in the border above it.
func (c *computed) surelyPlaced(tag string) bool {
	switch c.own[pPosition] {
	case "relative", "sticky":
		return tag != "legend"
	}
	return c.outOfFlow()
}

// surelyHolds is true when holdsFixed is by a value that every browser takes, for a box that
// stands where flow says: a plain block, which no part of a table and no legend is. side is
// true for a box beside the one before it.
func (c *computed) surelyHolds(tag string, side bool) bool {
	d := c.own[pDisplay]
	if side || (d != "" && !blockDisplays[d]) || tableTags[tag] || tag == "legend" || c.containsPaint() {
		return false
	}
	numbers := func(v string) bool {
		list := cssWords(v, "")
		return len(list) <= 3 && !slices.ContainsFunc(list, func(n string) bool { return !plainNumber(n) })
	}
	if v := c.own[pRotate]; v != "" && v != "none" {
		if rx, ry, rz, deg, ok := parseRotate(cssWords(v, "")); ok && rx == 0 && ry == 0 && rz != 0 && deg == 0 {
			return true
		}
		return false
	}
	if v := c.own[pTranslate]; v != "" && v != "none" && c.plainLengths(cssWords(v, ""), 3) {
		return true
	}
	if v := c.own[pScale]; v != "" && v != "none" && numbers(v) {
		return true
	}
	if v := c.own[pTransform]; v == c.own[pTransformMoz] && !strings.HasSuffix(v, oldTransform) && plainFuncs(v, func(f cssFunc) bool {
		return c.plainStep(f) || transformArgs[f.name].fit(f.args)
	}) {
		return true
	}
	if plainFuncs(c.own[pFilter], func(f cssFunc) bool { return filterArgs[f.name].fit(f.args) }) {
		return true
	}
	words := strings.Fields(c.own[pContain])
	slices.Sort(words)
	return slices.Contains(words, "layout") && len(slices.Compact(slices.Clone(words))) == len(words) &&
		!slices.ContainsFunc(words, func(w string) bool { return w != "layout" && w != "size" && w != "style" })
}

var blockDisplays = words("block flow-root flex grid list-item")

// oldTransform ends the value of a transform that only older browsers know. It turns
// nothing, and with it the value is not a plain move.
const oldTransform = " rotate(0deg)"

func plainFuncs(v string, plain func(cssFunc) bool) bool {
	list, ok := funcList(v)
	return ok && !slices.ContainsFunc(list, func(f cssFunc) bool { return !plain(f) })
}

// argForm is what a function takes: from least to most arguments with a comma between them.
type argForm struct {
	least, most int
	plain       func(string) bool
}

func (a argForm) fit(args string) bool {
	list := splitTop(args, isComma)
	if cssTrim(args) == "" {
		return a.least == 0 && a.plain != nil
	}
	return len(list) >= a.least && len(list) <= a.most && strings.Count(args, ",") == len(list)-1 &&
		!slices.ContainsFunc(list, func(v string) bool { return !a.plain(cssTrim(v)) })
}

var (
	transformArgs = map[string]argForm{
		"scale": {1, 2, plainNumber}, "scalex": {1, 1, plainNumber}, "scaley": {1, 1, plainNumber}, "scalez": {1, 1, plainNumber},
		"scale3d": {3, 3, plainNumber}, "matrix": {6, 6, plainNumber}, "matrix3d": {16, 16, plainNumber},
		"rotate": {1, 1, plainAngle}, "rotatex": {1, 1, plainAngle}, "rotatey": {1, 1, plainAngle}, "rotatez": {1, 1, plainAngle},
		"skew": {1, 2, plainAngle}, "skewx": {1, 1, plainAngle}, "skewy": {1, 1, plainAngle},
		"translatez": {1, 1, plainPx}, "perspective": {1, 1, plainAmountPx},
	}
	filterArgs = map[string]argForm{
		"blur": {0, 1, plainAmountPx}, "hue-rotate": {0, 1, plainAngle},
		"brightness": {0, 1, plainAmount}, "contrast": {0, 1, plainAmount}, "grayscale": {0, 1, plainAmount}, "invert": {0, 1, plainAmount},
		"opacity": {0, 1, plainAmount}, "saturate": {0, 1, plainAmount}, "sepia": {0, 1, plainAmount},
	}
)

// plainNumber is true for digits with at most a sign and a point.
func plainNumber(v string) bool {
	n, ok := cssNumber(v)
	return ok && math.Abs(n) < mostNumber && !strings.ContainsAny(v, "eE")
}

func plainAngle(v string) bool {
	number, _ := strings.CutSuffix(v, "deg")
	return plainNumber(number) && (number != v || strings.Trim(v, "+-.0") == "")
}

func plainPx(v string) bool {
	number, _ := strings.CutSuffix(v, "px")
	return plainNumber(number) && (number != v || strings.Trim(v, "+-.0") == "")
}

func plainAmountPx(v string) bool { return plainPx(v) && !belowZero(v) }

func plainAmount(v string) bool { return plainNumber(strings.TrimSuffix(v, "%")) && !belowZero(v) }

// standsAt keeps the text of a box out of the flow, which f has just placed, inside the edges from
// each place where the box can be when it goes by what is before it. on is the line there, and next
// is where the line after it starts. A browser puts text on the line, and a block below it.
func (f *flow) standsAt(c *computed, tag string, item bool, on, next *flow) {
	upright, along := c.auto(pTop) && c.auto(pBottom), c.auto(pLeft) && c.auto(pRight)
	if !on.on || !upright && !along {
		return
	}
	kind := layoutOf(tag, c.own[pDisplay])
	at, below := *next, *next
	switch inLine := kind == layoutInline || kind == layoutBox || kind == layoutCell; {
	case on.stack || item: // it is alone in the row or the column
		at.y, at.yBy, at.cover = on.start, on.startBy, on.cover
	case on.line > 0:
		at.y, at.yBy, at.cover = on.y, on.yBy, on.cover
		if inLine {
			at.x, at.xBy = on.x, on.xBy
		}
	case inLine:
		if at.x, at.xBy = on.x, on.xBy; len(at.floats) > 0 {
			at.fit(0, 0, 0, 1, 1)
		}
	}
	if !on.stack && !item && kind != layoutBlock && on.push > 0 && !on.rtl {
		at.x += max(0, on.end-at.x) * on.push
	}
	if along && f.origin.hugs && c.own[pPosition] == "absolute" && at.x > on.left {
		// The box that cuts is taken to be as wide as it can be. Of that room, this much is not
		// for the words before the text here.
		rest := f.cut.right - on.left - on.flat
		if math.IsInf(rest, 1) {
			rest = 0
		}
		f.cut.right = min(f.cut.right, max(on.x+max(0, rest), on.far, on.farOut))
	}
	placed := *f
	for _, to := range []*flow{&at, &below} {
		here := placed
		if upright {
			here.y, here.yBy, here.cover = to.y, to.yBy, to.cover
		}
		if along {
			here.x, here.xBy = to.x, to.xBy
		}
		if here.x != f.x || here.y != f.y || here.xBy != f.xBy || here.yBy != f.yBy {
			f.within(c.win, &here)
		}
	}
}
