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
	gridPad       bool      // a grid with padding-top that positions what is in it: evaluate static top at both padding and content edge
	outer         *origin   // the one that counts in a browser that does not go by this box, or nil
	hugs          bool      // see flow.hugs
	ends          bool      // the lower edge of cut is the end of the box itself, and no other box ends near it
	loose         bool      // how wide it is depends on what is in it, and w is only the most
	line          bool      // a box on a line stands in it, which counts instead and is not known here
	page, left    bool      // it is the page or the window, and nobody can scroll to what is before its left side
	least         float64   // with loose: how wide it is at least
	lineX, lineAt float64   // with line: where the line starts that the box on it stands in, and that box
	lineLeft      float64   // and where a line starts that has nothing beside it
	lineY         float64   // and how far down that line is
	lineCut       edges     // and what cuts that line off
	lineSide      bool      // and the left side of the page is what cuts it off
	by            *computed // the style of the box, when there is one
	sided         bool      // see flow.sided
	put           float64   // see flow.putBy
	ended         bool      // it is a box that putAtEnd put
	sharesBy      float64   // see flow.sharesBy
	was           float64   // how wide it was taken to be before that
	stays         float64   // how much of what the box can be narrower does not move its right side
	less          bool      // it can be less wide than w, and then it is canBe wide at least
	canBe         float64
}

// whole is true for the page itself, which stands around the outermost box that cuts something off.
func (o *origin) whole() bool { return o.w == 0 && o.low == 0 }

// maxOrigins is how many places one box is looked at from. With more it is not shown.
const maxOrigins = 8

// place puts a box where its offsets say. When it is not certain which box they count
// from, a word must be inside the edges from each of the ones it can be.
func (f *flow) place(c *computed, tag string, x, y, low float64) {
	at := &f.origin
	if c.own[pPosition] == "fixed" {
		at = &f.still
	}
	if at == &f.origin && at.line && (!f.onLine(c, tag, at, x, y) || !c.belowTop(tag, low, at.lineCut.top)) {
		f.allOut()
		return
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

// allOut leaves out all that is read next. On the page that is what stands before its left side,
// which is found word by word: see walker.find.
func (f *flow) allOut() {
	if f.page {
		f.cut.left = infinite
		return
	}
	f.cut = edges{infinite, -infinite, -infinite, infinite}
}

// onLine is false when a box that counts from the right side of a box on a line can start before
// the left edge around that line. The box on the line ends where its line starts, or after that.
// When nothing comes after the placed box in it, or the placed box stands on its first line, at y,
// it ends at x or after that.
func (f *flow) onLine(c *computed, tag string, at *origin, x, y float64) bool {
	if v, state := c.px(pLeft, 0); state == lenKnown {
		// The box on the line starts where its line does, or after that.
		by := c.pad(pMarginLeft)
		if strings.Contains(c.own[pMarginLeft], "%") { // of a width that is not known, and at least 0
			if by, state = c.px(pMarginLeft, 0); state != lenKnown || at.lineAt+v+by < at.lineCut.left {
				return false
			}
		}
		return strings.Contains(c.own[pLeft], "%") || c.moves() || at.lineX+v+by < at.lineCut.right
	}
	if at.lineCut.left == -infinite {
		return true
	}
	v, state := c.px(pRight, 0)
	if state != lenKnown {
		return state == lenNone
	}
	if strings.Contains(c.own[pRight], "%") {
		return false
	}
	w, set := c.px(pWidth, 0)
	if set == lenKnown {
		if strings.Contains(c.own[pWidth], "%") {
			return false
		}
		w = c.boxOf(tag, w, c.pad(pPadLeft)+c.pad(pPadRight)) + c.pad(pMarginLeft) + c.pad(pMarginRight)
	}
	end, from := at.lineX-v, at.lineX-v
	if c.endsLine || y == at.lineY {
		end, from = x-v, at.lineAt
	}
	if c.startsIn(tag, end, w, set, from, at.lineCut.left) {
		return true
	}
	// The first word in the box on the line is on its first line, which starts no further left than
	// this. Its own text stays on one line when that word is as wide as all of it.
	if c.lineWord == 0 || set != lenNone || c.breaks(set, c.lineWord-v) {
		return false
	}
	start := min(at.lineAt, at.lineX, at.lineLeft)
	if at.lineSide { // in a small window the line can start at the side of the page
		start = min(start, 0)
	}
	end = start + c.lineWord - v
	return c.startsIn(tag, end, w, set, min(from, end), at.lineCut.left)
}

// belowTop is false when a box that counts from the lower side of a box on a line has its first
// line above top. low is where the line ends that the box stands on.
func (c *computed) belowTop(tag string, low, top float64) bool {
	if !c.auto(pTop) || top == -infinite || strings.Contains(c.own[pBottom], "%") || c.pad(pPadTop) != 0 || c.pad(pPadBottom) != 0 {
		return true
	}
	v, state := c.px(pBottom, 0)
	if state != lenKnown || !c.plainMove() {
		return true
	}
	end := low - v - c.margin(pMarginBottom, tag) + max(c.drawn.by[1], c.drawnMoz.by[1])
	if c.auto(pHeight) {
		return end-c.lineHeight()/2 >= top
	}
	h, ok := c.size(pHeight)
	return !ok || end-h+c.lineHeight()/2 >= top
}

// placeFrom puts a box where its offsets say when they count from at.
func (f *flow) placeFrom(c *computed, tag string, at *origin) {
	f.cut, f.cutBy = at.cut, at.cutBy
	f.stand(c, tag, at)
	if v, state := c.px(pLeft, at.w); state == lenKnown {
		f.x, f.xBy = at.x+v, at.xBy.plus(c.rateIn(pLeft, at.wBy, false))
		// A margin that is a share of a box that is as wide as what is in it is less in a narrower box.
		if at.least < at.w && strings.Contains(c.own[pMarginLeft], "%") {
			left := f.cut.left
			if f.page && at.sided && c.onDesktop() {
				left = max(left, 0)
			}
			in, _ := c.px(pLeft, at.least)
			if by, state := c.px(pMarginLeft, at.least); left > -infinite && (state != lenKnown || at.x+in+by < left) {
				f.allOut()
				return
			}
		}
	} else if v, state := c.px(pRight, at.w); state == lenKnown {
		paged := f.page && at.sided && c.onDesktop()
		alone := paged && f.cut.left == -infinite
		if paged { // nobody can scroll to what is before the left side of the page
			f.cutBy.left = nearer(c.win, f.cut.left, f.cutBy.left, 0, rates{}, rates{}, false)
			f.cut.left = max(f.cut.left, 0)
		}
		w, set := c.px(pWidth, at.w)
		var beside rates
		held := false // its least width is a length, and it is that wide
		if set == lenKnown && (at.ended || at.put > 0) && at.by != nil && at.by.auto(pWidth) && !strings.Contains(c.own[pMinWidth], "%") {
			if least, state := c.px(pMinWidth, at.w); state == lenKnown && least > w {
				w, held = least, true
			}
		}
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
			f.allOut()
			return
		}
		// A box that is as wide as what is in it can end before the place that its most width gives.
		// The widths are measured roughly, so less than a letter before the edge is not counted.
		least := at.least
		if at.ended && at.by.auto(pWidth) {
			if at.put > 0 && (!c.startKnown(set) || c.isSnug && c.shares()) {
				// Where it starts is not known well enough to go by where that box was put.
				if start := at.x - at.put; !c.keptAt(tag, start, at.was, least, v, w, set, f.cut.left) {
					f.allOut()
					return
				}
			}
			// The right side of such a box moves less than the box can be narrower.
			least = max(least, at.w+at.wBy[2].lo+at.stays)
		}
		if least < at.w && f.cut.left > -infinite && !c.startsIn(tag, at.x+least-v, w, set, at.x, f.cut.left-c.font/4) {
			f.allOut()
			return
		}
		if at.less && at.canBe < at.w && f.cut.left > -infinite {
			part, in := w, at.canBe
			if set == lenKnown && strings.Contains(c.own[pWidth], "%") {
				part = w * in / at.w
			}
			if v, _ := c.px(pRight, in); !c.startsIn(tag, at.x+in-v, part, set, at.x, f.cut.left-c.font/4) {
				f.narrowClip = true
			}
		}
		if at.wBy.unknown() && f.cut.right < infinite {
			f.cut = edges{infinite, -infinite, -infinite, infinite}
			return
		}
		less, snug := 0.0, c.isSnug && (set == lenNone || sizeWord(c.own[pWidth]) == "fit-content")
		if snug {
			w, less = c.snugIn(at.w - v)
			x = at.x + at.w - v - w
		}
		f.slides, f.soft = f.slides-at.stays, max(0, f.soft-at.stays)
		// What is in a box with a width, or one without a width that moves right, can go past its right side.
		sure := set == lenKnown && (held || c.auto(pMinWidth)) && x > f.x
		snugEnd := snug && c.goesRight && c.hugs.loss < infinite && !at.loose && !at.less && !f.page && f.cut.right < infinite
		if snugEnd {
			margins := c.pad(pMarginLeft) + c.pad(pMarginRight)
			less = min(max(0, w-margins), max(0, w-c.hugs.low, c.hugs.loss-(c.hugs.most-w)))
		}
		if end := at.x + at.w - v; paged || sure || snugEnd || at.sharesBy > 0 && (snug || set == lenKnown) || end > f.cut.right+edgeRoom || x < f.cut.left || at.whole() && f.cut != noEdges {
			f.x = x
			by := func(p prop) rates { return c.rateIn(p, at.wBy, false) }
			f.xBy = at.xBy.plus(at.wBy).minus(by(pRight)).minus(by(pWidth)).minus(beside).plus(rates{2: {at.stays, less - at.stays}})
			f.slides += less
			if snugEnd {
				f.soft += less
				f.gives, f.givesAt = less, 1
			}
			if alone { // a length of a size that is not sure says nothing about the page
				f.xBy[2].lo = max(f.xBy[2].lo, 0)
			}
		} else {
			f.xBy[2].hi = max(0, f.xBy[2].hi-at.stays) // it ends before the edge
			if at.sharesBy > 0 {
				// Where it starts is not known, as its width is not.
				f.narrowClip = f.narrowClip || f.cut.left > -infinite
			}
			if snug && at.ended && x < f.x {
				// It is wider than the box it counts from.
				f.x = x
			}
			if c.goesRight && set != lenKnown && !f.page && f.cut.right < infinite {
				right := end - c.pad(pMarginRight)
				stop := right
				if c.opaque(pMarginRight) || c.narrowNoWrap() {
					stop = infinite
					if c.opaque(pMarginRight) {
						right = infinite
					}
				}
				f.drifts(max(0, right-f.x), stop)
			}
		}
	}
}

// breaks is true when the text of a box without a width can go on to a second line, in a box that
// is room wide at least.
func (c *computed) breaks(set lenState, room float64) bool {
	return set == lenNone && (c.own[pMaxWidth] != "" || c.hugs.most > c.hugs.least && room < c.hugs.most)
}

// oneRow is true when the box surely has one line that ends before the edge, which is far from
// where it counts from: see computed.rowWide. Without nowrap it must be the last thing in a box on
// a line that is room wide at least.
func (c *computed) oneRow(room, far float64) bool {
	v, state := c.px(pLeft, 0)
	if c.rowWide == 0 || state != lenKnown || v < 0 || strings.Contains(c.own[pLeft], "%") {
		return false
	}
	if !c.auto(pRight) || !c.auto(pWidth) || c.own[pMaxWidth] != "" {
		return false
	}
	sides := c.rims.left + c.rims.right + c.pad(pPadLeft) + c.pad(pPadRight)
	return v+c.rowWide+sides <= far && (c.nowrap || c.endsLine && v+c.rowWide+sides <= room)
}

// startKnown is true when it is known how far before its end a box starts at most. set says whether
// it has a width.
func (c *computed) startKnown(set lenState) bool {
	_, state := c.px(pMinWidth, 0)
	if state == lenKnown && strings.Contains(c.own[pMinWidth], "%") || state != lenKnown && !c.auto(pMinWidth) {
		return false
	}
	return set == lenKnown || set == lenNone && c.isSnug
}

// keptAt is false when a box that ends v before the right side of the box it counts from can start
// before left. That box starts at x, and is wide at most and least at least.
func (c *computed) keptAt(tag string, x, wide, least, v, w float64, set lenState, left float64) bool {
	if set == lenNone && c.own[pMaxWidth] == "" && x+wide-v-c.pad(pMarginRight)+c.movedBack() <= left {
		return false
	}
	if set == lenKnown && x+wide-v-w < left {
		return false
	}
	return least >= wide || left == -infinite || c.startsIn(tag, x+least-v, w, set, x, left-c.font/4)
}

// startsIn is true when a box that ends at end, or after it, surely starts at left or after it.
// The box it counts from starts at x. w is the width of the box when set says that it has one.
func (c *computed) startsIn(tag string, end, w float64, set lenState, x, left float64) bool {
	switch least, state := c.px(pMinWidth, 0); {
	case !c.startKnown(set):
		return false
	case set == lenKnown:
		if state == lenKnown {
			w = max(w, c.boxOf(tag, least, c.pad(pPadLeft)+c.pad(pPadRight))+c.pad(pMarginLeft)+c.pad(pMarginRight))
		}
		return end-w >= left
	case c.nowrap || !c.auto(pWidth):
		return end-c.hugs.most >= left
	}
	return min(x, end-c.hugs.least) >= left // its lines end where the other box starts
}

// onDesktop is true in a window that is not that of a phone, where a wide box can start before the
// left side of the page.
func (c *computed) onDesktop() bool { return c.win == nil || c.win.w >= screenWidth }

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
	if along && f.origin.hugs && c.own[pPosition] == "absolute" && at.x > on.left && !f.whole {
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
