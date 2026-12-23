// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// This file estimates where text lands inside a box that clips what overflows it and has
// a known size. Text past the edge of such a box is not seen. The estimate is rough: it
// has no fonts. So it takes letters to be narrow and gives lines some room, and text that
// is near the edge is kept.

const (
	normalLine = 1.15 // the height of a line, times the font size
	scrollable = 60   // a box that scrolls and is lower than this many px shows only its start
	wrapRoom   = 1.1  // a line takes this many times its width before it wraps
	edgeRoom   = 8    // text may reach this many px past the side of a box
)

var infinite = math.Inf(1)

// edges are where the boxes around some text cut it off.
type edges struct{ top, right, bottom, left float64 }

var noEdges = edges{-infinite, infinite, infinite, -infinite}

// flow is where the next text goes, in px from the corner of the outermost box that clips
// and has a known size. Outside such a box nothing is measured and on is false.
type flow struct {
	on     bool
	x, y   float64
	line   float64 // the height of what is on the current line
	low    float64 // the lower end of the boxes that stand beside each other on the line
	margin float64 // a margin above the next text, which goes together with the one after it
	left   float64 // where a line starts
	width  float64 // the width of a line
	end    float64 // where the line ends; for a cell, where its table ends
	push   float64 // where a short line goes: 0 is the start, 0.5 the middle and 1 the end
	grows  bool    // this is a table without a width, so its cells can make it wider
	hug    bool    // the boxes on it are as wide as what is in them
	rtl    bool    // a box that is too wide for the line sticks out on the left
	stack  bool    // the boxes on it stand below each other and keep their margins apart
	gapX   float64 // the space between boxes beside each other, in a flex box or a grid
	gapY   float64 // the same for boxes below each other
	later  bool    // there is a box before the next one
	far    float64 // how far to the right the box being read reaches
	cut    edges
	origin struct { // the nearest box that positions what is in it
		x, y, w float64
		cut     edges
	}
}

// newline ends the current line, if there is something on it.
func (f *flow) newline() {
	f.y = max(f.y+f.line, f.low)
	f.x, f.line = f.left, 0
}

func (f *flow) addMargin(m float64) {
	if m < 0 {
		f.margin += m
	} else {
		f.margin = max(f.margin, m)
	}
}

func (f *flow) settle() {
	f.y += f.margin
	f.margin = 0
}

// put places something w wide and h high on the current line and returns its corner.
func (f *flow) put(w, h float64, wraps bool) (x, y float64) {
	if f.line == 0 {
		f.settle()
	}
	first := f.line == 0 // nothing on the line yet, so it cannot wrap here
	if wraps && !first && f.x > f.left && f.x+w > f.left+f.width*wrapRoom {
		f.newline()
	}
	f.line = max(f.line, h)
	x = f.x
	f.x += w
	f.far = max(f.far, f.x)
	if wraps && !first {
		// It is on this line or at the start of the next one, so never past the end of a line.
		x = min(x, max(f.left, f.left+f.width-w))
	}
	return x, f.y + f.line - h
}

// size reads a length in px. ok is false for a percentage and for a value not known here.
func (c *computed) size(p prop) (v float64, ok bool) {
	v, state := c.px(p, 0)
	other, _ := c.px(p, 100)
	return v, state == lenKnown && v == other
}

func (c *computed) lineHeight() float64 {
	if c.lineTimes > 0 {
		return c.lineTimes * c.font
	}
	return c.linePx
}

// containsPaint is true when the element clips what overflows it without an overflow value.
func (c *computed) containsPaint() bool {
	if c.own[pContentVisibility] == "auto" {
		return true
	}
	for w := range strings.FieldsSeq(c.own[pContain]) {
		if w == "paint" || w == "strict" || w == "content" || w == opaqueValue {
			return true
		}
	}
	return false
}

func (c *computed) containsSize() bool {
	for w := range strings.FieldsSeq(c.own[pContain]) {
		if w == "size" || w == "strict" || w == opaqueValue {
			return true
		}
	}
	return false
}

// boxed is true when a size and a clip have an effect on the element.
func (c *computed) boxed(tag string) bool {
	return layoutOf(tag, c.own[pDisplay]) != layoutInline || c.floats() || c.outOfFlow()
}

func (c *computed) floats() bool { return c.own[pFloat] == "left" || c.own[pFloat] == "right" }

func (c *computed) outOfFlow() bool {
	return c.own[pPosition] == "absolute" || c.own[pPosition] == "fixed"
}

// measure works out the size of the box of an element: minH and maxH are the least and the
// most height it has, clipH and clipW its size when it cuts off what is outside it, and
// wide the width of the text in it.
func (c *computed) measure(tag string) {
	c.room = c.wide
	c.minH, c.maxH, c.clipH, c.clipW = 0, infinite, infinite, infinite
	if !c.boxed(tag) {
		return
	}
	kind := layoutOf(tag, c.own[pDisplay])
	first, _, _ := strings.Cut(c.own[pDisplay], " ")
	// The height of a table, a row or a cell, and the width of a cell, is the least it has.
	table := kind == layoutCell || strings.HasPrefix(first, "table") || (first == "" && tableTags[tag])
	padX, padY := c.pad(pPadLeft)+c.pad(pPadRight), c.pad(pPadTop)+c.pad(pPadBottom)
	box := func(v, pad float64) float64 {
		if v2 := c.own[pBoxSizing]; v2 == "border-box" || (v2 == "" && tag == "table") {
			return max(v, pad)
		}
		return v + pad
	}

	if v, ok := c.size(pHeight); ok {
		c.minH, c.maxH = box(v, padY), box(v, padY)
	}
	if v, ok := c.size(pMaxHeight); ok {
		c.maxH = min(c.maxH, box(v, padY))
		c.minH = min(c.minH, c.maxH)
	}
	if v, ok := c.size(pMinHeight); ok {
		c.minH = max(c.minH, box(v, padY))
		c.maxH = max(c.minH, c.maxH)
	}
	if table {
		c.maxH = infinite
	}
	clipH, clipW := c.maxH, infinite
	if v, ok := c.size(pLineClamp); ok {
		clipH = min(clipH, v*c.lineHeight()+padY)
	}
	wide := c.wide
	if !table { // a margin below 0 makes a box without a width wider than the box around it
		wide = max(0, wide-c.pad(pMarginLeft)-c.pad(pMarginRight))
	}
	if v, state := c.px(pWidth, c.wide); state == lenKnown {
		wide = box(v, padX) // it can be wider than the box around it
		if !table {
			clipW = wide
		}
	}
	if v, state := c.px(pMaxWidth, c.wide); state == lenKnown {
		clipW = min(clipW, box(v, padX))
		wide = min(wide, clipW)
	}
	if v, state := c.px(pMinWidth, c.wide); state == lenKnown {
		clipW = max(clipW, box(v, padX))
		wide = max(wide, box(v, padX))
	}
	c.wide = max(0, wide-padX)

	hard := func(v string) bool { return v == "hidden" || v == "clip" || v == opaqueValue }
	x, y := c.own[pOverflowX], c.own[pOverflowY]
	if c.containsPaint() || hard(y) || ((clipping(x) || clipping(y)) && clipH < scrollable) {
		c.clipH = clipH
	}
	if c.containsPaint() || hard(x) {
		c.clipW = clipW
	}
}

// pad reads a padding, a margin, an indent or an offset to the side.
func (c *computed) pad(p prop) float64 {
	v, _ := c.px(p, c.room)
	return v
}

// gap reads the space between the boxes in a flex box or a grid. One that is not known
// here is taken as large.
func (c *computed) gap(p prop) float64 {
	v, state := c.px(p, c.wide)
	if state == lenOpaque {
		return farAfter
	}
	return max(v, 0)
}

// up is how far an offset from the bottom moves an element up.
func (c *computed) up() float64 {
	v, _ := c.size(pBottom)
	return v
}

func (c *computed) grid() bool { return strings.Contains(c.own[pDisplay], "grid") }

// moves is true when what is in the box can stand in another order than in the HTML, or
// can stick out of its start. Then what does not fit is not what comes last.
func (c *computed) moves() bool {
	off := func(p prop) bool {
		v := c.own[p]
		return strings.Contains(v, "end") || strings.Contains(v, "center") || v == opaqueValue
	}
	if off(pAlignContent) {
		return true
	}
	if c.kids == kidsFlow {
		return false
	}
	return off(pAlignItems) || (c.flex() && c.column() && off(pJustify)) ||
		strings.Contains(c.own[pFlexDirection], "reverse") || strings.Contains(c.own[pFlexWrap], "reverse") ||
		c.own[pFlexDirection] == opaqueValue || c.own[pFlexWrap] == opaqueValue
}

// moved is the same for an element in a flex box or a grid.
func (c *computed) moved() bool {
	for _, p := range []prop{pOrder, pPlace, pAlignSelf} {
		switch c.own[p] {
		case "", "0", "auto", "normal", "stretch", "start", "flex-start", "baseline":
		default:
			return true
		}
	}
	return false
}

func (c *computed) flex() bool { return strings.Contains(c.own[pDisplay], "flex") }

func (c *computed) column() bool { return strings.Contains(c.own[pFlexDirection], "column") }

// push is where the element puts a short line, or a child that is not as wide as it: 0 is
// the left side, 0.5 the middle and 1 the right side.
func (c *computed) push() float64 {
	v, rtl := c.align, c.rtl
	if c.flex() {
		v = c.own[pJustify]
		if c.column() {
			v = c.own[pAlignItems]
		}
		rtl = rtl != strings.Contains(c.own[pFlexDirection], "row-reverse")
	}
	switch {
	case strings.Contains(v, "center"), v == "space-around", v == "space-evenly":
		return 0.5
	case strings.Contains(v, "left"):
		return 0
	case strings.Contains(v, "right"), v == opaqueValue, strings.Contains(v, "end") != rtl:
		return 1
	}
	return 0
}

// past is true when the line goes further to the right than what is shown, by more than
// times the width of that.
func (f *flow) past(times float64) bool {
	return f.end > f.cut.right+edgeRoom && f.end-f.left > times*(f.cut.right-f.left)
}

// shrinks is true when a box is as wide as what is in it.
func (c *computed) shrinks(tag string, side bool) bool {
	if _, state := c.px(pWidth, 0); state == lenKnown {
		return false
	}
	first, _, _ := strings.Cut(c.own[pDisplay], " ")
	return side || first == "table" || (first == "" && tag == "table") || (c.own[pWidth] != "" && c.own[pWidth] != "auto")
}

// shift is how far to the right of the last thing on the line a box goes. It matters only
// when the line goes past what is shown, and there it is the most it can be.
func (f *flow) shift(c *computed, tag string, item, side bool) float64 {
	room, cell := f.end-f.left, layoutOf(tag, c.own[pDisplay]) == layoutCell
	if f.rtl && !cell {
		w, state := c.px(pWidth, room)
		least, _ := c.px(pMinWidth, room)
		out := -min(0, c.pad(pMarginRight))
		if w = max(w, least); w > room || (out > 0 && (state == lenKnown || c.shrinks(tag, side))) {
			return room - w + out
		}
	}
	if !f.past(1) {
		return 0
	}
	if cell || item {
		// The room left over on the line can go to the boxes before this one.
		if f.x > f.left && f.past(1.25) {
			return room
		}
		if cell {
			return 0
		}
	}
	w, push := 0.0, f.push
	if !c.shrinks(tag, side || f.hug) {
		w = c.wide + c.pad(pPadLeft) + c.pad(pPadRight)
	}
	switch auto := c.own[pMarginLeft] == "auto"; {
	case c.own[pFloat] == "right":
		push = 1
	case c.own[pFloat] == "left":
		push = 0
	case auto && c.own[pMarginRight] == "auto":
		push = max(push, 0.5)
	case auto:
		push = 1
	}
	return max(0, f.left+max(0, room-w)*push-f.x)
}

var tableTags = words("table thead tbody tfoot tr")

// sideways is true when the box stands beside the one before it. A float that takes the
// whole width does not.
func (f *flow) sideways(c *computed, tag string) bool {
	if c.floats() {
		v, state := c.px(pWidth, f.width)
		return state != lenKnown || v < f.width*0.9
	}
	kind := layoutOf(tag, c.own[pDisplay])
	return kind == layoutBox || kind == layoutCell
}

// margin returns a margin above or below an element. Without one in the style it is the
// margin a browser gives the element.
func (c *computed) margin(p prop, tag string) float64 {
	if c.own[p] != "" {
		return c.pad(p)
	}
	switch tag {
	case "p", "ul", "ol", "dl", "blockquote", "figure", "pre":
		return c.font
	case "h1", "h2", "h3", "h4", "h5", "h6":
		return c.font * 0.67
	case "hr":
		return c.font / 2
	}
	return 0
}

// place is where the box of an element starts.
type place struct {
	boxed  bool
	side   bool // it stands beside the one before it
	before flow
	stack  bool // it is in a box that stacks what is in it
	x, y   float64
}

// enter starts the box of an element. item is true when its parent sets its children
// beside each other.
func (f *flow) enter(c *computed, tag string, item bool) place {
	p := place{before: *f}
	if (!c.boxed(tag) && !item) || (!f.on && c.clipH == infinite && c.clipW == infinite) {
		return p
	}
	p.boxed = true
	if !f.on {
		*f = flow{on: true, width: c.wide, end: c.wide, cut: noEdges}
		f.origin.cut = noEdges
	}
	p.side = !c.outOfFlow() && (item || f.sideways(c, tag))
	p.stack = f.stack && !p.side && !c.outOfFlow()
	above, clips := c.margin(pMarginTop, tag), c.clipH < infinite || c.clipW < infinite
	switch {
	case c.outOfFlow():
		f.newline()
		f.settle()
		f.cut = f.origin.cut
		if c.own[pPosition] == "fixed" {
			f.cut = noEdges
		}
		if v, ok := c.size(pTop); ok {
			f.y = f.origin.y + v
		}
		if v, state := c.px(pLeft, f.origin.w); state == lenKnown {
			f.x = f.origin.x + v
		} else if v, state := c.px(pRight, f.origin.w); state == lenKnown {
			w, _ := c.px(pWidth, f.origin.w)
			if x := f.origin.x + f.origin.w - v - w; f.origin.x+f.origin.w > f.cut.right+edgeRoom || x < f.cut.left {
				f.x = x
			}
		}
		f.y += above
	case p.side:
		if f.line == 0 {
			f.settle()
		}
		if v, state := c.px(pWidth, f.width); state == lenKnown && !item && layoutOf(tag, c.own[pDisplay]) == layoutBox &&
			f.x > f.left && f.x+v > f.left+f.width*wrapRoom {
			f.newline()
		}
		if item && f.later {
			f.x += f.gapX
		}
		p.before.x, p.before.y, p.before.line, p.before.low, p.before.margin = f.x, f.y, f.line, f.low, 0
		f.y += above
	default:
		f.newline()
		if p.stack {
			f.settle()
			if f.later {
				f.y += f.gapY
			}
		}
		f.addMargin(above)
		if p.stack || clips || c.pad(pPadTop) > 0 {
			f.settle()
		}
	}
	f.x += c.pad(pMarginLeft)
	p.x, p.y = f.x, f.y
	if p.before.on && !c.outOfFlow() {
		f.x += f.shift(c, tag, item, p.side)
	}
	if c.own[pPosition] == "relative" {
		if v, ok := c.size(pTop); ok {
			f.y += v
		} else {
			f.y -= c.up()
		}
		if v, state := c.px(pLeft, c.room); state == lenKnown {
			f.x += v
		} else {
			f.x -= c.pad(pRight)
		}
	}
	if clips {
		f.cut = edges{
			max(f.cut.top, f.y), min(f.cut.right, f.x+c.clipW),
			min(f.cut.bottom, f.y+c.clipH), max(f.cut.left, f.x),
		}
	}
	if pos := c.own[pPosition]; pos != "" && pos != "static" {
		f.origin.x, f.origin.y, f.origin.w, f.origin.cut = f.x, f.y, c.wide, f.cut
	}
	f.x, f.y = f.x+c.pad(pPadLeft), f.y+c.pad(pPadTop)
	f.line, f.low, f.left, f.far, f.width = 0, f.y, f.x, f.x, c.wide
	f.push, f.rtl, f.end = c.push(), c.rtl, f.left+c.wide
	f.hug = f.push > 0 && c.flex()
	f.stack, f.later, f.gapX, f.gapY = c.kids == kidsStack, false, 0, 0
	if c.kids != kidsFlow {
		f.gapX, f.gapY = c.gap(pGapX), c.gap(pGapY)
	}
	if tag == "table" || !tableTags[tag] {
		f.grows = tag == "table" && c.shrinks(tag, false)
	}
	switch {
	case !p.before.on:
	case layoutOf(tag, c.own[pDisplay]) == layoutCell:
		if _, ok := c.size(pWidth); !ok || p.before.past(1.25) || (f.end > p.before.end && !p.before.grows) {
			f.end = p.before.end
		}
	case c.shrinks(tag, p.side || p.before.hug || c.outOfFlow()):
		f.end = f.left
	}
	indent, _ := c.px(pTextIndent, c.wide)
	f.x += indent
	return p
}

// leave ends the box of an element and goes to where the next one starts.
func (f *flow) leave(c *computed, tag string, p place) {
	switch {
	case !p.boxed:
		return
	case !p.before.on || c.outOfFlow():
		*f = p.before
		return
	}
	f.newline()
	if c.pad(pPadBottom) > 0 || p.side || p.stack {
		f.settle()
	}
	shift := 0.0
	if c.own[pPosition] == "relative" {
		if v, ok := c.size(pTop); ok {
			shift = v
		} else {
			shift = -c.up()
		}
	}
	below, owed := c.margin(pMarginBottom, tag), f.margin
	end := p.y + min(max(f.y-shift-p.y+c.pad(pPadBottom), c.minH), c.maxH)
	width, state := c.px(pWidth, p.before.width)
	if state != lenKnown {
		width = f.far - p.x + c.pad(pPadRight)
	}
	*f = p.before
	f.far = max(f.far, p.x+width)
	f.later = true
	if !p.side {
		f.x, f.y, f.line, f.low, f.margin = f.left, end, 0, end, owed
		f.addMargin(below)
		return
	}
	f.x = p.x + width
	switch {
	case c.floats():
	case layoutOf(tag, c.own[pDisplay]) == layoutBox:
		f.line = max(f.line, end+below-f.y)
	default:
		f.low = max(f.low, end+below)
	}
}

// br ends a line that is at least h high.
func (f *flow) br(h float64) {
	if f.line == 0 {
		f.settle()
	}
	f.x, f.y, f.line = f.left, f.y+max(f.line, h), 0
}

// off is true when something at x and y, w wide and h high, is cut off. slack is how much
// of its height above and below the middle must be cut off as well.
func (e *edges) off(x, y, w, h, slack float64) bool {
	return y+h/2-slack >= e.bottom || y+h/2+slack <= e.top || x+w/2 > e.right+edgeRoom || x+w/2 < e.left-edgeRoom
}

// text lays out s and calls emit with each piece of it and whether it can be seen.
func (f *flow) text(s string, c *computed, emit func(piece string, shown bool)) {
	h := c.lineHeight()
	from, shown := 0, true
	at := f.left + (f.end-f.left)*f.push
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			switch {
			case r == '\n' && c.space != spaceNormal:
				f.br(h)
			case c.space == spacePre || (f.line > 0 && i > 0 && !cssSpace(s[i-1])):
				f.x += c.font / 4
			}
			i += n
			continue
		}
		start, width := i, 0.0
		for i < len(s) {
			r, n = utf8.DecodeRuneInString(s[i:])
			w := runeWidth(r)
			if unicode.IsSpace(r) || (w == wideRune && i > start) {
				break
			}
			width += w*c.font + max(0, c.spacing)
			i += n
			if w == wideRune {
				break // a line can end after it
			}
		}
		x, y := f.put(width, h, !c.nowrap)
		mid := max(at-width*(f.push-0.5), f.left+width/2) // of the last word on a line, or of the line
		pushed := f.push > 0 && (mid > f.cut.right+edgeRoom || mid < f.cut.left-edgeRoom)
		if seen := !pushed && !f.cut.off(x, y, width, h, c.font*0.15); seen != shown {
			emit(s[from:start], shown)
			from, shown = start, seen
		}
	}
	emit(s[from:], shown)
}

const wideRune = 0.95

// runeWidth is about the width of a character in a narrow font, times the font size.
func runeWidth(r rune) float64 {
	switch {
	case strings.ContainsRune("iljftrI.,:;'!|()[]", r):
		return 0.22
	case r < 0x300 && unicode.IsUpper(r):
		return 0.6
	case r < 0x300:
		return 0.45
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	case (r >= 0x1100 && r <= 0x115F) || (r >= 0x2E80 && r <= 0xD7A3) || (r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFF00 && r <= 0xFF60) || (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x20000 && r <= 0x3FFFF):
		return wideRune
	}
	return 0.4
}

// image places an image and says whether it can be seen.
func (f *flow) image(n *html.Node, c *computed) bool {
	size := func(p prop, attr string) float64 {
		v, ok := c.size(p)
		if s, has := attrOf(n, attr); has && !ok {
			if d, valid := dimension(s); valid {
				l, _ := evalLength(d, lenCtx{})
				return l.v
			}
		}
		return v
	}
	w, h := size(pWidth, "width"), size(pHeight, "height")
	block := layoutOf("img", c.own[pDisplay]) == layoutBlock
	if block {
		f.newline()
	}
	x, y := f.put(w, h, true)
	if block {
		f.newline()
	}
	return !f.cut.off(x, y, w, h, 0)
}
