// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"hash/maphash"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// A box that cuts off what is outside it has a right side, also when no style gives it a width.
// This file works out how far to the right that side can be. Everything here is counted as at
// least as wide as in any browser, so text past the side is not shown. Where that cannot be
// said the width is infinite, and the box cuts off nothing on the right.

// sideSteps is the work done to find the right sides of such boxes in a message, in steps. When
// there is no more left, the boxes after that are taken to hide text.
const sideSteps = maxSteps / 10

// buttonRoom is how much wider a button is than what is in it, in px.
const buttonRoom = 20

// narrowLetters is how much narrower text can be than in the widest letters, as a part of that.
const narrowLetters = 0.4

// longList is the number that the sign before an item of a list is taken to have.
const longList = 3888

// fit is how wide what is in a box is: least when each line ends as soon as it can, and most
// when none ends before it has to. It can be as much as less narrower than most, because of
// what takes less room than it is wide. low is most with letters as narrow as text places them.
// loss is less when a table in it is as wide as its columns together.
// With share, something in it takes a share of the width that is worked out here. A browser adds
// that later, so what is in the box can go past its side. With parted, a box in it takes some of
// that width and not all, so the lines in that box end before those here.
type fit struct {
	least, most, less, low, loss float64
	share, parted                bool
	pull                         float64 // how much the margins below 0 of what is in a line take off it
}

var unfit = fit{least: infinite, most: infinite, less: infinite, loss: infinite}

// exactly is something that is always px wide.
func exactly(px float64) fit { return fit{least: px, most: px, low: px} }

// below is a and b, one below the other.
func (a fit) below(b fit) fit {
	return fit{max(a.least, b.least), max(a.most, b.most), max(a.less, b.less), max(a.low, b.low), max(a.loss, b.loss), a.share || b.share, a.parted || b.parted, max(a.pull, b.pull)}
}

// beside is a and b, one beside the other.
func (a fit) beside(b fit) fit {
	return fit{a.least + b.least, a.most + b.most, a.less + b.less, a.low + b.low, a.loss + b.loss, a.share || b.share, a.parted || b.parted, a.pull + b.pull}
}

// wider is a with px more.
func (a fit) wider(px float64) fit {
	return fit{a.least + px, a.most + px, a.less, a.low + px, a.loss, a.share, a.parted, a.pull}
}

// fitKey is a box, the room it is read in, and what is worked out for it.
type fitKey struct {
	n    *html.Node
	room float64
	kind fitKind
	bare bool // see sizeNotes
}

// sizeNotes is what is remembered while the box around has the same style.
type sizeNotes struct {
	fits   map[fitKey]fit         // how wide what is in a box is: see fitIn
	tracks map[fitKey][]track     // the columns of the grids and tables: see holding and columnsOf
	order  map[*html.Node]*turns  // see turns and cells
	single map[*html.Node]bool    // see oneWide
	rows   map[*html.Node]*rowSum // the rows of the grids: see inRows
	bare   bool                   // a picture that does not say how wide it is asks for no room
	grows  map[*html.Node]growing
	from   map[fitKey]onceNote // for the ones in fits that workOut noted
}

type fitKind uint8

const (
	fitAll     fitKind = iota // see fitIn
	fitTracks                 // see tracksFit
	fitItem                   // the widest box in a grid, as for tracksFit: see holding
	fitTaken                  // see taken
	fitTied                   // see tiedIn
	fitFirm                   // see firmIn
	fitColumns                // see columnLeast
)

// onceKey is all that the width of what is in a box goes by: the box, its whole style, and what
// of the reading the styles of the elements in it go by.
type onceKey struct {
	fitKey
	depth                           int
	age                             pageAge
	on, floated, pulled, singleView bool
	sheet                           [5]bool // what a style that is read later can still set: see sheet.define
	below                           int     // the same
	gone                            uint64  // see goneIn in walker
	style                           uint64
}

// onceFit is such a width, and what it took to work it out.
type onceFit struct {
	fit
	key             onceKey
	floated, pulled bool       // what it noted about the elements in the box
	steps           int        // the steps, without those for in and for rules
	rules, less     int        // the steps for rules that were matched before, and when the box is read again: see match
	other           int        // the steps that are in none of these, while it is worked out
	columns         []track    // what tableFit noted
	in              []*onceFit // the widths that it goes by
	since           int        // see onceFits
	mixed           bool       // it goes by a width that was noted in another state
	round           int        // when agrees read it last
}

// moves is true when the width says something about the elements after the box.
func (o *onceFit) moves() bool { return o.floated != o.key.floated || o.pulled != o.key.pulled }

// onceFits is the widths that were worked out in a reading. time goes up with each one that is
// noted in sizeNotes, and round with each call of agrees.
type onceFits struct {
	kept        map[onceKey]*onceFit
	now         *onceFit // the one being worked out, or nil
	time, round int
	slab        []onceFit
}

func (all *onceFits) alloc(key onceKey, since int) *onceFit {
	if len(all.slab) == 0 {
		all.slab = make([]onceFit, 64)
	}
	o := &all.slab[0]
	all.slab = all.slab[1:]
	o.key, o.since = key, since
	return o
}

// onceNote is the onceFit that a width in sizeNotes is from, and when it was noted.
type onceNote struct {
	of *onceFit
	at int
}

// matched notes that the rules f were asked for, which took steps.
func (all *onceFits) matched(f *matched, steps int) {
	if o := all.now; o != nil {
		cost := seenCost + len(f.rules) + len(f.inline)
		o.rules, o.less, o.other = o.rules+cost, o.less+cost/againCost, o.other+steps
	}
}

var onceSeed = maphash.MakeSeed()

// onceKey is the key of the box key.n, which has the style c. Two styles that differ have another
// hash. What the hash leaves out is set again for each element before it is read, or not read for a
// width at all.
func (w *walker) onceKey(key fitKey, c *computed, depth int) onceKey {
	of := *c
	of.around, of.out, of.trim, of.strip, of.maybe, of.lineSrc, of.found, of.sizes = nil, nil, nil, nil, nil, nil, nil, nil
	of.leastW, of.leastIn, of.wordsW, of.lineW, of.rightW, of.rightLess, of.rightShare = 0, 0, 0, 0, 0, 0, false
	of.most, of.holds, of.reaches, of.asWide, of.hugs, of.isSnug, of.unshared = 0, 0, extentX{}, false, fit{}, false, false
	of.floatLeft, of.floatRight = false, false
	of.atEnd, of.endsKnown, of.endSure, of.endMore, of.endFits, of.endIn, of.spot, of.spots = fit{}, false, false, 0, false, 0, spot{}, nil
	of.lineLast, of.drifts = false, false
	var h maphash.Hash
	h.SetSeed(onceSeed)
	maphash.WriteComparable(&h, of)
	if c.maybe != nil {
		maphash.WriteComparable(&h, *c.maybe)
	}
	sh := w.sheet
	return onceKey{key, depth, w.age, w.flow.on, w.floated, w.pulled, w.singleView, [5]bool{sh.capitals, sh.spaces, sh.widens, sh.reflows, sh.unread},
		len(sh.below), w.goneIn[key.n], h.Sum64()}
}

// workOut is the width key of a box with the style c, which read works out. One that was worked
// out before takes the steps again that it would take without that, and notes the same, so that a
// mail reaches the limit at the same place.
func (w *walker) workOut(key fitKey, c *computed, depth int, read func() fit) fit {
	all := w.once
	around := all.now
	if f, ok := w.sizes.fits[key]; ok {
		if around != nil {
			if was := w.sizes.from[key]; was.at > around.since {
				// It is from what is being worked out.
			} else if was.of == nil || was.of.moves() || was.of.key != w.onceKey(key, c, depth) {
				around.mixed = true
			} else {
				around.in = append(around.in, was.of)
			}
		}
		return f
	}
	once, left := w.onceKey(key, c, depth), w.m.steps
	all.round++
	o := all.kept[once]
	if o != nil && w.agrees(o) {
		w.notes(o)
	} else {
		o = all.alloc(once, all.time)
		all.now = o
		o.fit = read()
		all.now = around
		o.floated, o.pulled, o.steps = w.floated, w.pulled, left-w.m.steps-o.other
	}
	if w.m.spent || w.m.steps < 0 {
		return unfit
	}
	if w.floated, w.pulled = o.floated, o.pulled; o.mixed {
		w.keep(key, o.fit)
	} else {
		w.note(o)
		all.kept[once] = o
	}
	if around != nil {
		around.in, around.other, around.mixed = append(around.in, o), around.other+left-w.m.steps, around.mixed || o.mixed
	}
	return o.fit
}

// note notes o for the boxes that have the same one around them.
func (w *walker) note(o *onceFit) {
	w.once.time++
	w.keep(o.key.fitKey, o.fit)
	if w.sizes.from == nil {
		w.sizes.from = map[fitKey]onceNote{}
	}
	if w.sizes.from[o.key.fitKey] = (onceNote{o, w.once.time}); o.columns != nil {
		w.sizes.tracks[fitKey{o.key.n, o.key.room, fitColumns, o.key.bare}] = o.columns
	}
}

// agrees is true when o would be worked out with the same widths as before: each one in it is not
// noted now, or is noted in the same state.
func (w *walker) agrees(o *onceFit) bool {
	if o.round == w.once.round {
		return true
	}
	o.round = w.once.round
	for _, in := range o.in {
		if _, ok := w.sizes.fits[in.key.fitKey]; !ok {
			if !w.agrees(in) {
				return false
			}
		} else if was := w.sizes.from[in.key.fitKey].of; was == nil || in.moves() || was != in && was.key != in.key {
			return false
		}
	}
	return true
}

// notes takes the steps for o, and for what is in it and not noted, and notes them.
func (w *walker) notes(o *onceFit) bool {
	for _, in := range o.in {
		if _, ok := w.sizes.fits[in.key.fitKey]; !ok && !w.notes(in) {
			return false
		}
	}
	rules := o.rules
	if w.reread.boxes != nil {
		rules = o.less
	}
	if !w.m.pay(o.steps + rules) {
		return false
	}
	w.note(o)
	return true
}

// extentX is how wide a box can be: outer with its borders, and inner without its padding. A box
// that is as wide as its lines can be less narrower: see fit.
type extentX struct {
	outer, inner, less float64
	by                 widthBy
	set                bool
}

// widthBy is what makes a box as wide as it is.
type widthBy uint8

const (
	byRoom  widthBy = iota // a style, or the room it has
	byLines                // its longest line, so no line in it ends for want of room
	byWord                 // its longest word, so what is said of lines here goes by computed.thin
)

// side gives c, the style of n, a right side where it cuts off what is past it.
func (w *walker) side(n *html.Node, c *computed, depth int) {
	part := partOf(n.Data, c.own[pDisplay])
	// A box that scrolls shows only its start when the row it is in leaves it next to no room.
	scrolls := !c.hard(pOverflowX) && c.scrollBox() && depth > 0 && w.styles[depth-1].kids == kidsRow && c.auto(pWidth) &&
		c.auto(pMinWidth) && c.maybe == nil
	if w.flow.page || !c.hard(pOverflowX) && !scrolls || n.Data == "html" || n.Data == "body" || part == partRows || part == partRow ||
		!c.boxed(n.Data) {
		return
	}
	if _, ok := c.size(pWidth); ok && c.clipW < infinite {
		return
	}
	if w.m.sides <= 0 {
		w.removed = true
		return
	}
	var at extentX
	if !w.widths(depth, func() { at = w.reaches(n, c, depth) }) {
		w.m.sides, w.removed = 0, true
		return
	}
	wide, pads := at.outer, c.pad(pPadLeft)+c.pad(pPadRight)
	if !(wide < c.clipW) {
		return
	}
	if scrolls && (wide-pads >= scrollable || at.by != byRoom) {
		return
	}
	by := rates{}
	if !c.win.still() && c.win.w >= screenWidth {
		by[0].hi = 1 // it can be as much wider as the window is
	}
	c.clipWBy = by
	c.clipW = wide
	_, sized := c.size(pWidth)
	c.asWide = at.by != byRoom || part == partCell && !sized
	if in := max(0, wide-pads) + edgeRoom; in < c.wide {
		if at.by != byRoom {
			c.holds = c.wide - in
		}
		c.wide, c.slim, c.wideBy = in, min(c.slim, in), c.wideBy.or(rates{})
	}
}

// spare is widths for what is only read while there is enough left for the boxes that cut off what
// is outside them. It says so when something is not read for that reason.
func (w *walker) spare(depth int, read func()) bool {
	if w.m.sides < sideSteps/2 {
		w.removed = true
		return false
	}
	return w.widths(depth, read)
}

// widths works out with read how wide boxes are, for a box at depth. It is false when there are
// no more steps for that.
func (w *walker) widths(depth int, read func()) bool {
	was := *w
	w.m.steps, w.doubt = w.m.sides, false
	if depth > 0 && w.styles[depth-1].sizes != nil { // it holds for the other boxes in the same one too
		w.sizes = w.styles[depth-1].sizes
	} else {
		w.sizes = &sizeNotes{fits: map[fitKey]fit{}, tracks: map[fitKey][]track{}, order: map[*html.Node]*turns{}, single: map[*html.Node]bool{}, rows: map[*html.Node]*rowSum{}}
		if depth > 0 {
			w.styles[depth-1].sizes = w.sizes
		}
	}
	read()
	spent := w.m.spent || w.m.steps < 0
	was.m.sides = max(0, w.m.steps)
	*w = was
	return !spent
}

// leastWide is how wide cell n, which has the style c, is at least by what is in it. The cell
// after it starts past that, also when a style gives n less.
func (w *walker) leastWide(n *html.Node, c *computed, depth int) (px float64) {
	if _, state := c.px(pWidth, 1); state != lenKnown || !w.flow.on || w.flow.rtl || w.flow.cut.right == infinite || c.floats() || c.outOfFlow() ||
		(w.cols != nil && w.cols.fixed && w.cols.tableSet) || !later(n) {
		return 0
	}
	if w.m.sides < sideSteps/2 {
		return infinite
	}
	room, ok := w.cellRoom(n, c)
	if !ok {
		return infinite
	}
	w.widths(depth, func() { px = w.fitIn(n, c, depth).least })
	return px + c.pad(pPadLeft) + c.pad(pPadRight) + room
}

// cellLeast is how wide cell n is at least by what is in it, in a table that is no wider than its
// room. It is 0 when that is not known, and for the first cell of a row.
func (w *walker) cellLeast(n *html.Node, c *computed, depth int) (px float64) {
	if f := &w.flow; !f.on || !f.keeps || f.rtl || f.x <= f.left || f.cut.right == infinite || c.floats() || c.outOfFlow() || c.shares() ||
		!w.spare(depth, func() { px = w.tiedIn(n, c, depth).least }) || px == infinite {
		return 0
	}
	room, ok := w.cellRoom(n, c)
	if !ok {
		return 0
	}
	return px + c.pad(pPadLeft) + c.pad(pPadRight) + room
}

// beforeMore is true when an element or text comes after n.
func beforeMore(n *html.Node) bool {
	for n = n.NextSibling; n != nil; n = n.NextSibling {
		if n.Type == html.ElementNode || n.Type == html.TextNode && strings.Trim(n.Data, cssSpaces) != "" {
			return true
		}
	}
	return false
}

// slimIn makes the least width of the box c in the row p the one that its flex-basis says, when it
// does not grow.
func (c *computed) slimIn(p *computed, tag string) {
	if grow, known := c.factor(pGrow, 0); !known || grow != 0 || !p.flex() || p.column() || sizeWord(c.own[pBasis]) == "" {
		return
	}
	basis, state := c.px(pBasis, p.wide)
	if state != lenKnown || basis <= 0 {
		return
	}
	pads := c.pad(pPadLeft) + c.pad(pPadRight)
	if least, state := c.px(pMinWidth, p.wide); state == lenKnown {
		basis = max(basis, least)
	}
	c.slim = min(c.slim, max(0, c.boxOf(tag, basis, pads)-pads))
}

// itemWords is how wide the box n in a flex row can be at least by what is in it: the browser
// makes it no narrower, also when the row has no room for it. It is 0 when nothing comes after it.
func (w *walker) itemWords(n *html.Node, c *computed, depth int) (px float64) {
	if f := &w.flow; !f.on || f.cut.right == infinite || c.outOfFlow() || c.scrollBox() || !c.auto(pMinWidth) || !beforeMore(n) || w.m.sides < sideSteps/2 ||
		!w.widths(depth, func() { px = w.fitIn(n, c, depth).least }) || px == infinite {
		return 0
	}
	px += c.pad(pPadLeft) + c.pad(pPadRight)
	if v, state := c.px(pMaxWidth, c.room); state == lenKnown {
		px = min(px, c.boxOf(n.Data, v, c.pad(pPadLeft)+c.pad(pPadRight)))
	}
	return px
}

// lineWide is how wide box n is at least that stands in the middle of a line, with its margins.
// It is 0 when the line does not end for it.
func (w *walker) lineWide(n *html.Node, c *computed, item bool, depth int) float64 {
	f := &w.flow
	if !f.on || f.page || f.one || item || f.line == 0 || f.x <= f.from() || f.cut.right == infinite ||
		layoutOf(n.Data, c.own[pDisplay]) != layoutBox || c.outOfFlow() || c.floats() || isPicture(n) {
		return 0
	}
	if c.stuck || depth > 0 && w.styles[depth-1].nowrap { // it stays on this line
		return 0
	}
	if f.rtl && f.x > f.from()+f.space()+edgeRoom { // what is on the line can move its start out of view
		return 0
	}
	if _, state := c.px(pWidth, f.width); state != lenNone {
		return 0
	}
	var out, in fit
	beside := true
	if !w.spare(depth, func() {
		if beside = !f.rtl || depth > 0 && w.afterBoxes(n, w.styles[depth-1]); beside {
			out, in = w.boxFit(n, c, depth), w.fitIn(n, c, depth)
		}
	}) || !beside || out.loss != 0 {
		return 0
	}
	if in.least > f.space() || c.nowrap && in.most > min(f.space(), out.most) { // the text in it is cut off there too
		return 0
	}
	return out.low
}

// afterBoxes is true when all that comes before n in a box with the style c are a few boxes
// that stand beside each other, as columns do.
func (w *walker) afterBoxes(n *html.Node, c *computed) bool {
	for left := 8; ; left-- {
		switch n = n.PrevSibling; {
		case n == nil:
			return true
		case left == 0:
			return false
		case n.Type == html.TextNode && strings.TrimSpace(n.Data) != "", n.Type == html.ElementNode && isPicture(n):
			return false
		case n.Type == html.ElementNode:
			if in, ok := w.styled(n, c); ok && layoutOf(n.Data, in.own[pDisplay]) != layoutBox {
				return false
			}
		}
	}
}

// tableWide is how wide table n is at least, by what is in it. It is infinite when that is not
// known.
func (w *walker) tableWide(n *html.Node, c *computed, depth int) (px float64) {
	if f := &w.flow; !f.on || f.page || f.rtl || f.cut.right == infinite || w.m.sides < sideSteps/2 ||
		!w.widths(depth, func() { px = w.boxFit(n, c, depth).least }) {
		return infinite
	}
	return px
}

// rightWide is how wide box n is at least with its margins, by what is in it, when it floats at
// the right. It is 0 for any other box, and when that is not known. In narrow letters it can be less
// narrower, and share is true when something in it goes by how wide the box is.
func (w *walker) rightWide(n *html.Node, c *computed, item bool, depth int) (px, less float64, share bool) {
	var in fit
	if f := &w.flow; !f.on || f.page || f.cut.left == -infinite || item || c.own[pFloat] != "right" || c.outOfFlow() || partOf(n.Data, "") == partCell ||
		!w.spare(depth, func() { in = w.boxFit(n, c, depth) }) || in.least == infinite {
		return 0, 0, false
	}
	return in.least, min(in.less, narrowLetters*in.least), in.share
}

// later is true when there is an element after n in the same one.
func later(n *html.Node) bool {
	for n = n.NextSibling; n != nil && n.Type != html.ElementNode; {
		n = n.NextSibling
	}
	return n != nil
}

// pageWide is how wide the page can be. What fits on a desktop is kept on a phone too, so
// it is never less than that.
func (c *computed) pageWide() float64 {
	if c.win == nil {
		return screenWidth
	}
	return max(c.win.w, screenWidth)
}

// inner is how wide what is in n can be, which has a style at depth.
func (w *walker) inner(n *html.Node, c *computed, depth int) (px float64, by widthBy) {
	if n == nil || n.Type != html.ElementNode || depth < 0 {
		return c.pageWide(), byRoom
	}
	at := w.reaches(n, w.styles[depth], depth)
	return at.inner, at.by
}

// reaches is how wide box n with the style c can be.
func (w *walker) reaches(n *html.Node, c *computed, depth int) extentX {
	if c.reaches.set {
		return c.reaches
	}
	at := extentX{outer: infinite, inner: infinite, set: true}
	if !c.boxed(n.Data) || c.own[pDisplay] == "contents" { // what is in it goes by the box around it
		at.inner, at.by = w.inner(n.Parent, c, depth-1)
		at.outer = at.inner
	} else if at = w.outermost(n, c, depth); at.outer < infinite {
		room := 0.0
		if v := c.own[pWidth]; (v == "" || v == "auto") && !c.outOfFlow() && !c.floats() {
			room = at.outer
		}
		at.inner = at.outer
		for _, p := range []prop{pPadLeft, pPadRight} {
			v, _ := c.px(p, room)
			at.inner -= v + c.rim(p)
		}
		at.inner = max(0, at.inner)
	}
	if math.IsNaN(at.outer) || math.IsNaN(at.inner) { // from lengths that are not finite
		at = extentX{outer: infinite, inner: infinite, set: true}
	}
	if !w.m.spent && w.m.steps >= 0 {
		c.reaches = at
	}
	return at
}

// greatest is the greatest that the length of p can be in a room of at most that size.
func (c *computed) greatest(p prop, room float64) (float64, lenState) {
	v, state := c.px(p, 0)
	if state != lenKnown || !strings.Contains(c.own[p], "%") {
		return v, state
	}
	if room == infinite {
		return infinite, lenKnown
	}
	most, _ := c.px(p, room)
	return max(v, most), lenKnown
}

// padsIn is the padding of c on both sides with the borders, in a room of at most that size.
func (c *computed) padsIn(room float64) (px float64) {
	for _, p := range []prop{pPadLeft, pPadRight} {
		v, state := c.greatest(p, room)
		if state == lenOpaque {
			return infinite
		}
		px += v + c.rim(p)
	}
	return px
}

// boxOf is how wide a box is that a style gives the width v.
func (c *computed) boxOf(tag string, v, pads float64) float64 {
	if b := c.own[pBoxSizing]; b == "border-box" || b == "" && tag == "table" {
		return max(v, pads)
	}
	return v + pads
}

// sizeWord is a width that is a word, without the name of a browser before it.
func sizeWord(v string) string {
	v = strings.TrimPrefix(strings.TrimPrefix(v, "-webkit-"), "-moz-")
	switch v {
	case "intrinsic":
		return "max-content"
	case "min-intrinsic":
		return "min-content"
	case "fill-available", "available":
		return "stretch"
	case "auto", "content", "none", "normal":
		return ""
	}
	return v
}

// shares is true for a box with a padding or a margin that is a share of the box around it.
func (c *computed) shares() bool {
	for _, p := range []prop{pPadLeft, pPadRight, pMarginLeft, pMarginRight} {
		if strings.Contains(c.own[p], "%") {
			return true
		}
	}
	return false
}

// partly is true for a box whose width is a share of the box around it.
func (c *computed) partly() bool { return strings.Contains(c.own[pWidth]+c.own[pMinWidth], "%") }

// parted is true for a box whose width is a share of the box around it, and not all of it.
func (c *computed) parted() bool {
	for _, p := range []prop{pWidth, pMinWidth, pMaxWidth} {
		if strings.Contains(c.own[p], "%") && c.own[p] != "100%" {
			return true
		}
	}
	return false
}

// fluid is true for a box whose width, or the room in it or beside it, follows the window, or is
// a part of the grid that is worked out later.
func (c *computed) fluid() bool {
	more := c.own[pGridAuto]
	if strings.ContainsAny(c.own[pGridTracks], "v%") || c.opaque(pGridColumns) || more != "" && more != "auto" {
		return true
	}
	if c.win.still() {
		return false
	}
	for _, p := range []prop{pWidth, pMinWidth, pMaxWidth, pBasis, pPadLeft, pPadRight, pMarginLeft, pMarginRight, pGapX, pTextIndent} {
		if c.rateIn(p, rates{}, false).follow() {
			return true
		}
	}
	return false
}

// strange is true for a box whose width comes from something that is not looked at here.
func (c *computed) strange() bool {
	return c.scaled || c.own[pZoom] != "" && ratio(c.own[pZoom], 1) != 1 || c.vertical || c.oddly()
}

// scrollBox is true for a box that gets a bar where what is in it does not fit, or would without
// a style that takes it away. In a row it can be less wide than the words in it.
func (c *computed) scrollBox() bool {
	for _, p := range []prop{pOverflowX, pOverflowY} {
		if v := c.own[p]; v == "hidden" || v == "auto" || v == "scroll" {
			return true
		}
	}
	return false
}

// outermost is reaches without what is remembered.
func (w *walker) outermost(n *html.Node, c *computed, depth int) (at extentX) {
	at = extentX{outer: infinite, inner: infinite, set: true}
	wide := 0.0
	tag := n.Data
	if c.strange() || pictures[tag] || dropTags[tag] || n.Namespace != "" || tag == "marquee" ||
		tag == "textarea" || tag == "input" || tag == "select" {
		return at
	}
	var row *computed // the flex box or the grid around it
	var rowNode *html.Node
	rowAt := depth - 1
	parent := n.Parent
	if parent != nil && parent.Type == html.ElementNode && rowAt >= 0 && w.styles[rowAt].kids != kidsFlow && !c.outOfFlow() {
		rowNode = parent
		for rowAt > 0 && w.styles[rowAt].own[pDisplay] == "contents" {
			rowNode, rowAt = rowNode.Parent, rowAt-1
		}
		if row = w.styles[rowAt]; row.own[pOldBox] != "" || row.own[pFlexDirection] == opaqueValue {
			return at // boxes in an old kind of flex box can be wider than it
		}
	}
	var room float64 // of the box around it
	var around widthBy
	if c.outOfFlow() {
		room, around = w.placer(n, c, depth)
	} else {
		room, around = w.inner(parent, c, depth-1)
	}
	part := partOf(tag, c.own[pDisplay])
	if part > partTable && !c.outOfFlow() {
		if table, tableAt := w.tableOf(n, depth); table != nil {
			at.outer, at.by = room, around // no part of a table is wider than the table
			if px, ok := w.columnsOf(n, table, w.styles[tableAt], room); ok && part == partCell {
				at.outer, at.by = px, byRoom
			}
			return at
		}
	}
	if part == partRows || part == partRow {
		return at
	}
	pads := c.padsIn(room)
	extra, ok := w.cellRoom(n, c)
	if pads += extra; pads == infinite || !ok {
		return at
	}
	margins, less := 0.0, 0.0
	for _, p := range []prop{pMarginLeft, pMarginRight} {
		if c.opaque(p) {
			return at
		}
		if room < infinite {
			v, _ := c.px(p, room)
			margins += v
		}
	}
	if c.outOfFlow() {
		for _, p := range []prop{pLeft, pRight} {
			if c.opaque(p) {
				return at
			}
			if room < infinite && !c.auto(p) {
				v, _ := c.px(p, room)
				less += v
			}
		}
	}
	free := max(0, room-margins-less) // infinite where room is
	var in fit
	read := false
	// words is how wide the box is by what is in it.
	words := func() fit {
		if !read {
			in, read = w.fitIn(n, c, depth).wider(pads), true
			if tag == "button" {
				in = in.wider(buttonRoom)
			}
		}
		return in
	}
	// snug is a box that is as wide as what is in it, up to the room there is.
	snug := func() float64 {
		f := words()
		return min(f.most, max(free, f.least))
	}

	word := ""
	v, state := c.greatest(pWidth, room)
	switch state {
	case lenOpaque:
		return at
	case lenKnown:
		wide = c.boxOf(tag, v, pads)
	default:
		word = sizeWord(c.own[pWidth])
	}
	shape, sure := c.shape()
	if state != lenKnown && (shape != 0 || !sure) && (!c.auto(pHeight) || c.own[pMinHeight]+c.own[pMaxHeight] != "") {
		return at // it is as wide as its height says
	}
	switch {
	case part == partTable:
		if state != lenKnown {
			wide = snug()
		} else {
			wide = max(wide, words().least)
		}
	case row != nil && row.kids == kidsRow:
		wide = w.rowItem(n, c, row, rowNode, room, free, pads, state == lenKnown, wide, word, words)
	case state == lenKnown && part == partCell:
		wide = max(wide, words().least)
	case state == lenKnown:
	case word == "max-content":
		wide = words().most
	case word == "min-content":
		wide = words().least
	case word == "stretch":
		wide = free
	case word == "fit-content":
		wide = snug()
	case word != "":
		return at
	case c.outOfFlow() && !c.auto(pLeft) && !c.auto(pRight):
		wide = free
	case row != nil:
		wide = w.stackItem(n, c, row, rowNode, rowAt, room, free, words, snug)
	case c.outOfFlow(), c.floats(), c.own[pFloat] == opaqueValue, part == partCell, part == partCaption, tag == "legend",
		tag == "button", tag == "dialog", layoutOf(tag, c.own[pDisplay]) == layoutBox:
		wide = snug()
	default:
		wide = free
	}
	if part != partTable && part != partCell {
		if v, state := c.greatest(pMaxWidth, room); state == lenKnown {
			wide = min(wide, c.boxOf(tag, v, pads))
		}
	}
	switch v, state := c.greatest(pMinWidth, room); state {
	case lenOpaque:
		return at
	case lenKnown:
		wide = max(wide, c.boxOf(tag, v, pads))
	default:
		switch word := sizeWord(c.own[pMinWidth]); word {
		case "":
			if tag == "fieldset" {
				wide = max(wide, words().least)
			}
		case "min-content":
			wide = max(wide, words().least)
		case "max-content", "fit-content":
			wide = max(wide, words().most)
		default:
			return at
		}
	}
	switch {
	case !read || wide < in.least:
	case wide >= in.most:
		if at.by, at.less = byLines, in.less; in.share { // its lines can go past its side
			at.by, at.less = byRoom, 0
			if in.least >= in.most { // and no line in it ends before that
				wide = min(wide, in.low)
			}
		}
	case wide == in.least && word == "min-content":
		at.by = byWord
	}
	at.outer = wide
	return at
}

// rowItem is how wide a box in a flex row can be. room is that of the row and free what the
// margins leave of it.
func (w *walker) rowItem(n *html.Node, c, row *computed, rowNode *html.Node, room, free, pads float64, known bool, wide float64, word string, words func() fit) float64 {
	basis := infinite
	v, state := c.greatest(pBasis, room)
	switch own := sizeWord(c.own[pBasis]); {
	case state == lenOpaque:
	case state == lenKnown:
		basis = c.boxOf(n.Data, v, pads)
	case own == "" && c.own[pBasis] != "content" && known:
		basis = wide
	case own == "" && word == "min-content", own == "min-content":
		basis = words().least
	default:
		basis = words().most
	}
	grow, grows := c.factor(pGrow, 0)
	shrink, shrinks := c.factor(pShrink, 1)
	grows, shrinks = grow > 0 || !grows, shrinks && shrink >= 1
	switch {
	case !grows && !shrinks:
		return basis
	case !shrinks:
		return max(basis, free)
	}
	most := free
	if !row.flexWraps() {
		most = max(0, free-w.taken(n, rowNode, row, room))
	}
	if c.auto(pMinWidth) && !c.scrollBox() {
		most = max(most, words().least)
	}
	if !grows {
		most = min(most, basis)
	}
	return most
}

// stackItem is how wide a box can be in a grid, or in a flex box with one box below the other.
func (w *walker) stackItem(n *html.Node, c, row *computed, rowNode *html.Node, rowAt int, room, free float64, words func() fit, snug func() float64) float64 {
	all, self := row.own[pAlignItems], c.own[pAlignSelf]
	if self == "" || self == "auto" {
		self = all
	}
	if row.flex() {
		if row.flexWraps() {
			return max(free, w.fitIn(rowNode, row, rowAt).least)
		}
		if stretches(self) && c.own[pMarginLeft] != "auto" && c.own[pMarginRight] != "auto" {
			return free
		}
		return snug()
	}
	wide, ok := w.area(n, c, rowNode, row, rowAt, room)
	if wide = max(0, wide-c.margins(wide)); !ok {
		if wide = max(free, w.tracksFit(rowNode, row, rowAt).least); !c.scrollBox() {
			wide = max(wide, words().least)
		}
	}
	if c.own[pMarginLeft] == "auto" || c.own[pMarginRight] == "auto" || !stretches(c.own[pJustifySelf]) {
		return min(words().most, max(wide, words().least))
	}
	return wide
}

// margins is what the margins on both sides take at least in a room of at most that size.
func (c *computed) margins(room float64) (px float64) {
	for _, p := range []prop{pMarginLeft, pMarginRight} {
		v, _ := c.px(p, 0)
		if strings.Contains(c.own[p], "%") && room < infinite {
			most, _ := c.px(p, room)
			v = min(v, most)
		}
		px += v
	}
	return px
}

// tableOf is the table that n, a part of one with a style at depth, is in, and where the style of
// that is. It is nil when there is none.
func (w *walker) tableOf(n *html.Node, depth int) (*html.Node, int) {
	for n, depth = n.Parent, depth-1; n != nil && n.Type == html.ElementNode && depth >= 0; n, depth = n.Parent, depth-1 {
		switch c := w.styles[depth]; partOf(n.Data, c.own[pDisplay]) {
		case partTable:
			return n, depth
		case partRows, partRow:
		default:
			if c.own[pDisplay] != "contents" {
				return nil, 0
			}
		}
	}
	return nil, 0
}

// columnsOf is how wide the columns are that the cell n is in, in a table with the style c that
// has room. ok is false when that goes by what is in them.
func (w *walker) columnsOf(n, table *html.Node, c *computed, room float64) (px float64, ok bool) {
	if _, state := c.px(pWidth, 0); state != lenKnown || c.own[pTableLayout] != "fixed" || room == infinite {
		return 0, false
	}
	key := fitKey{table, room, fitTaken, w.sizes.bare}
	list, ok := w.sizes.tracks[key]
	if !ok {
		cols := w.solveColumns(table, c, room, true)
		for _, px := range cols.widths {
			list = append(list, track{high: px, low: cols.spacing})
		}
		w.sizes.tracks[key] = list
	}
	from, ok := w.cells(table).places[n]
	to := from + w.span(n, "colspan")
	if !ok || to > len(list) {
		return 0, false
	}
	for i, t := range list[from:to] {
		if px += t.high; i > 0 {
			px += t.low
		}
	}
	return px, true
}

// cells is which column each cell of a table starts in.
func (w *walker) cells(table *html.Node) *turns {
	if t := w.sizes.order[table]; t != nil {
		return t
	}
	t := &turns{places: map[*html.Node]int{}}
	w.sizes.order[table] = t
	var taken []int // for how many rows a cell from above is in each column
	rows := func(n *html.Node) {
		for row := n.FirstChild; row != nil; row = row.NextSibling {
			if row.Type != html.ElementNode || row.Data != "tr" {
				continue
			}
			at := 0
			skip := func() {
				for ; at < len(taken) && taken[at] > 0; at++ {
					taken[at]--
				}
			}
			for ch := row.FirstChild; ch != nil && w.m.pay(1); ch = ch.NextSibling {
				if ch.Type != html.ElementNode || ch.Data != "td" && ch.Data != "th" {
					continue
				}
				skip()
				t.places[ch] = at
				down := w.span(ch, "rowspan")
				for range w.span(ch, "colspan") {
					if at == len(taken) {
						taken = append(taken, 0)
					}
					taken[at] = down - 1
					at++
				}
			}
			for ; at < len(taken); at++ {
				taken[at] = max(0, taken[at]-1)
			}
		}
	}
	rows(table)
	for ch := table.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Data == "thead" || ch.Data == "tbody" || ch.Data == "tfoot" {
			taken = nil
			rows(ch)
		}
	}
	return t
}

// placer is how wide the box is that n goes by, which is out of the flow.
func (w *walker) placer(n *html.Node, c *computed, depth int) (wide float64, by widthBy) {
	fixed := c.own[pPosition] == "fixed"
	for n, depth = n.Parent, depth-1; n != nil && n.Type == html.ElementNode && depth >= 0; n, depth = n.Parent, depth-1 {
		in := w.styles[depth]
		pos := in.own[pPosition]
		placed := !fixed && pos != "" && pos != "static"
		if !placed && !in.holdsFixed() {
			continue
		}
		if !in.boxed(n.Data) {
			return infinite, byRoom
		}
		at := w.reaches(n, in, depth)
		if wide = max(wide, at.outer); placed && pos != opaqueValue {
			return wide, at.by
		}
	}
	return max(wide, c.pageWide()), byRoom
}

// snugly works out c.hugs for a box with a position, and how wide the box is at least that it
// counts from.
func (w *walker) snugly(n *html.Node, c *computed, item bool, depth int) {
	f := &w.flow
	c.hugs, c.isSnug, c.fitted, c.atLeast, c.atLeastIs, c.endsLine, c.lineWord, c.rowWide, c.held = fit{}, false, false, 0, widthLeast, false, 0, 0, false
	if !f.on || c.own[pPosition] == "" || c.own[pPosition] == "static" {
		return
	}
	fromRight := c.endsAt()
	if f.page && (!f.whole || !fromRight) || !f.page && f.cut.right == infinite {
		return
	}
	run := c.outOfFlow() && w.oneRun(n, c)
	// The new places are only for a box that nothing of its own moves.
	still := !c.rtl && !f.col.on
	for _, p := range []prop{pTransform, pTransformMoz, pTranslate, pScale, pRotate, pOdd, pZoom, pMarginLeft, pMarginRight, pMarginTop, pMarginBottom} {
		still = still && c.own[p] == ""
	}
	if run && still && f.origin.line && !c.auto(pBottom) && c.auto(pTop) {
		var in fit
		if w.spare(depth, func() { in = w.boxFit(n, c, depth) }) && in.most < infinite && !in.share {
			c.rowWide = max(in.most, tinyPx)
		}
	}
	if fromRight {
		w.originFit(n, depth)
	}
	still = still && c.auto(pBottom)
	if item {
		return
	}
	c.endsLine = c.outOfFlow() && f.origin.line && depth > 0 && w.lastOnLine(n, w.styles[depth-1])
	if c.outOfFlow() && f.origin.line && depth > 0 && !f.col.on {
		c.held = w.lineEndsAfter(n, w.styles[depth-1], c.endsLine, depth)
	}
	if fromRight && !c.endsLine && run && still && f.origin.line && depth > 0 && !f.rtl {
		c.lineWord = w.wordAfter(n, w.styles[depth-1], depth)
	}
	if _, ok := c.size(pMinWidth); !ok && !c.auto(pMinWidth) {
		return
	}
	if word := sizeWord(c.own[pWidth]); word != "" && (word != "max-content" && (word != "fit-content" || !f.origin.ended) || !c.outOfFlow() || !c.auto(pMaxWidth)) {
		return
	}
	if c.outOfFlow() && !c.auto(pLeft) || !c.outOfFlow() && !c.floats() && layoutOf(n.Data, c.own[pDisplay]) != layoutBox {
		return
	}
	var in fit
	if w.spare(depth, func() { in = w.boxFit(n, c, depth) }) && in.most < infinite && !in.share {
		c.hugs, c.isSnug = in, true
	}
}

// originFit works out origin.least for the box that n counts from, when that box is as wide as
// what is in it. Where it is not sure which box n counts from, nothing changes.
func (w *walker) originFit(n *html.Node, depth int) {
	at := &w.flow.origin
	by := at.by
	if by == nil || at.outer != nil {
		return
	}
	d, m := depth-1, n.Parent
	for d >= 0 && m != nil && w.styles[d] != by {
		d, m = d-1, m.Parent
	}
	if d < 0 || m == nil {
		return
	}
	if !by.fitted {
		by.fitted, by.atLeast = true, infinite
		if at.loose || d > 0 && !by.outOfFlow() && w.styles[d-1].kids != kidsFlow &&
			(by.auto(pWidth) || w.styles[d-1].grid() && strings.Contains(by.own[pWidth], "%")) {
			by.atLeast, by.atLeastIs = w.originWide(m, by, d, at.w)
		}
	}
	switch by.atLeastIs {
	case widthKnown:
		at.w = by.atLeast
	case widthUnsure:
		at.less, at.canBe = true, by.atLeast
		return
	}
	at.least = min(at.w, by.atLeast)
}

// widthIs is what is known of a width.
type widthIs uint8

const (
	widthLeast  widthIs = iota // the box is that wide at least, and about that wide
	widthKnown                 // it is just that wide
	widthUnsure                // it can be that wide, and it can be much wider
)

// originWide is how wide box n is at least inside its border when it is as wide as what is in it
// and has room px at most. It is as wide as its text on one line when there is room for that. A
// cell and a box in a flex row can get less room than that, and are as wide as their longest word.
// For what cannot be measured it is infinite.
func (w *walker) originWide(n *html.Node, c *computed, depth int, room float64) (px float64, is widthIs) {
	shared, parted, all, snug := partOf(n.Data, c.own[pDisplay]) == partCell, false, false, false
	wide := 0.0 // how wide the row is at least
	if depth > 0 && !c.outOfFlow() {
		if in := w.styles[depth-1]; in.kids != kidsFlow {
			self := func(p, all prop) bool { // the box is not made as wide as its row or column
				v := c.own[p]
				if stretches(v) {
					v = in.own[all]
				}
				return !stretches(v) && v != opaqueValue && c.auto(pWidth)
			}
			auto := c.own[pMarginLeft] == "auto" || c.own[pMarginRight] == "auto"
			grow, known := c.factor(pGrow, 0)
			fills := in.auto(pWidth) && in.auto(pMaxWidth) && !in.floats() && !in.outOfFlow() && !strings.HasPrefix(in.own[pDisplay], "inline") &&
				(depth < 2 || w.styles[depth-2].kids == kidsFlow) // the row is as wide as the box around it
			if _, state := in.px(pWidth, 0); fills || state == lenKnown {
				wide = in.wide
			}
			switch {
			case in.flex() && in.column():
				if !self(pAlignSelf, pAlignItems) {
					return infinite, widthLeast
				}
			case in.flex():
				shared, parted = true, !known || grow != 0 || !c.auto(pWidth) || !c.auto(pBasis)
			case in.own[pGridColumns] != "" || in.own[pGridAreas] != "" || in.own[pGridFlow] != "" || in.own[pGridAuto] != "" || c.own[pPlace] != "":
				shared, parted, snug = true, true, self(pJustifySelf, pJustifyItems) || auto && c.auto(pWidth)
			case !self(pJustifySelf, pJustifyItems):
				if track := in.own[pGridTracks]; track != "" && !strings.Contains(track, "fr") && !strings.Contains(track, "auto") && !auto {
					shared, parted = true, true // one column of a length of its own
					break
				}
				if in.own[pGridTracks] != "" || fills && stretches(in.own[pJustify]) || !c.auto(pWidth) {
					return infinite, widthLeast
				}
				all = true // it is as wide as the widest box in its column
			}
		}
	}
	var in fit
	known := w.spare(depth, func() {
		if in = w.boxFit(n, c, depth); all {
			in = w.itemsFit(n.Parent, w.styles[depth-1], depth-1, fitItem)
		}
	}) && in.most < infinite && !in.share
	around := c.pad(pMarginLeft) + c.pad(pMarginRight) + c.rims.left + c.rims.right
	switch {
	case !known && (all || shared && w.styles[depth-1].flex()):
		return 0, widthUnsure
	case !known && !parted:
		return infinite, widthLeast
	case all:
		return max(0, in.lineIn(room+around)-around), widthUnsure
	case !shared:
		return max(0, in.lineIn(room+around)-around), widthLeast
	case !parted:
		return max(0, in.least-around), widthLeast
	case !known:
		in = fit{}
	}
	is = widthUnsure
	w.spare(depth, func() { px, is = w.shareWide(n, c, in, depth, wide) })
	switch {
	case snug:
		px, is = max(in.lineIn(px), in.least), widthUnsure
	case w.styles[depth-1].flex() && c.auto(pMinWidth) && !c.scrollBox(), partOf(n.Data, c.own[pDisplay]) == partTable:
		px = max(px, in.least)
	}
	return max(0, px-around), is
}

// lastOnLine is true when box n is the last thing in its parent, which is a box on a line with a
// position, so that this box ends where n stands.
func (w *walker) lastOnLine(n *html.Node, in *computed) bool {
	if pos := in.own[pPosition]; pos == "" || pos == "static" || in.boxed(n.Parent.Data) || in.rtl {
		return false
	}
	for s, left := n.NextSibling, 8; s != nil; s, left = s.NextSibling, left-1 {
		if left == 0 || s.Type != html.CommentNode && (s.Type != html.TextNode || strings.TrimSpace(s.Data) != "") {
			return false
		}
	}
	_, after := w.addedBoxes(n.Parent, in)
	return !after.present
}

// lineEndsAfter is true when a line can end right after box n, which is in a box on a line with
// the style in, so that what stands before n stays where it is. With last, n is the last thing in
// that box, and the line can end after the box.
func (w *walker) lineEndsAfter(n *html.Node, in *computed, last bool, depth int) bool {
	for up := 0; up < 2; up++ {
		if in.space != spaceNormal {
			return false
		}
		s := n.NextSibling
		for left := 8; s != nil && s.Type == html.CommentNode; s, left = s.NextSibling, left-1 {
			if left == 0 {
				return false
			}
		}
		switch {
		case s == nil:
		case s.Type == html.TextNode:
			return s.Data != "" && strings.IndexByte(" \t\n\r\f", s.Data[0]) >= 0
		default:
			return s.Type == html.ElementNode && s.Data == "br" && s.Namespace == ""
		}
		if !last || depth < 2 || n.Parent == nil || n.Parent.Parent == nil {
			return false
		}
		if _, after := w.addedBoxes(n.Parent, in); after.present {
			return false
		}
		n, in, depth = n.Parent, w.styles[depth-2], depth-1
		if up == 0 && in.boxed(n.Parent.Data) && n.NextSibling == nil {
			return true
		}
	}
	return false
}

// oneRun is true for box n when what is in it is text alone, in which nothing sets the end of a line.
func (w *walker) oneRun(n *html.Node, c *computed) bool {
	text := func(n *html.Node, c *computed) bool {
		if before, after := w.addedBoxes(n, c); before.present || after.present {
			return false
		}
		return c.space == spaceNormal && c.indent == 0 && c.indentPart == "" && !c.indented
	}
	plain := func(s string) bool {
		return !strings.ContainsFunc(s, func(r rune) bool {
			return r < ' ' && r != '\t' && r != '\n' && r != '\r' && r != '\f' || r == 0x85 || r == 0x2028 || r == 0x2029
		})
	}
	if !text(n, c) {
		return false
	}
	left := 16
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if left--; left == 0 {
			return false
		}
		switch ch.Type {
		case html.CommentNode:
		case html.TextNode:
			if !plain(ch.Data) {
				return false
			}
		case html.ElementNode:
			if !plainInline(ch.Data) || ch.Data == "a" {
				return false
			}
			in, ok := w.styled(ch, c)
			if !ok || in.own[pDisplay] != "" || in.floats() || in.own[pPosition] != "" && in.own[pPosition] != "static" || !text(ch, &in) {
				return false
			}
			for t := ch.FirstChild; t != nil; t = t.NextSibling {
				if left--; left == 0 || t.Type != html.TextNode || !plain(t.Data) {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

// wordAfter is how wide what comes after box n is at least, when that is all there is in the parent
// of n and it is sure to be on one line: a box on a line with a position that n is the first thing
// in. That box ends after it. It is one word that fits on the line. It is 0 when nothing is sure,
// and for a picture, which can make the line higher than the box.
func (w *walker) wordAfter(n *html.Node, in *computed, depth int) float64 {
	f := &w.flow
	if pos := in.own[pPosition]; pos == "" || pos == "static" || in.boxed(n.Parent.Data) || in.noBox(n.Parent.Data) || in.rtl || f.rtl {
		return 0
	}
	if sh := in.sheet; sh != nil && (sh.reflows || sh.hyphened) || in.nudged() || in.maybe != nil {
		return 0
	}
	if in.fontBy != (rates{}) || in.spacingBy != (rates{}) || in.wordSpaceBy != (rates{}) {
		return 0
	}
	blank := func(s *html.Node) bool {
		return s.Type == html.CommentNode || s.Type == html.TextNode && strings.Trim(s.Data, " \t\n\r\f") == ""
	}
	for s, left := n.PrevSibling, 8; s != nil; s, left = s.PrevSibling, left-1 {
		if left == 0 || !blank(s) {
			return 0
		}
	}
	s := n.NextSibling
	for left := 8; s != nil && s.Type == html.CommentNode; s, left = s.NextSibling, left-1 {
		if left == 0 {
			return 0
		}
	}
	if before, after := w.addedBoxes(n.Parent, in); s == nil || before.present || after.present {
		return 0
	}
	for t, left := s.NextSibling, 8; t != nil; t, left = t.NextSibling, left-1 {
		if left == 0 || !blank(t) {
			return 0
		}
	}
	// What is wider than the line has room for can go past its end.
	room := min(f.width, f.slim) - max(0, f.x-f.from())
	if s.Type != html.TextNode || in.space != spaceNormal || in.breakAny || in.wrapAny || in.wrapLong || in.lineAny || in.fontUnknown || in.spacing < 0 || in.wordSpace < 0 {
		return 0
	}
	text := strings.Trim(s.Data, " \t\n\r\f")
	end := 0
	for end < len(text) && (text[end]|0x20 >= 'a' && text[end]|0x20 <= 'z' || text[end] >= '0' && text[end] <= '9') {
		end++
	}
	plain := !strings.ContainsFunc(text, func(r rune) bool {
		return r < ' ' && r != '\t' && r != '\n' && r != '\r' && r != '\f' || r >= 0x7F && r < 0xC0 || r >= 0x250
	})
	if text == "" || !plain || end < len(text) {
		return 0
	}
	l := lineFit{w: w}
	l.text(text, in)
	if l.lost || l.line > room {
		return 0
	}
	return max(0, in.lowest(text))
}

// nudged is true for an element on a line that a style of its own can move or make larger.
func (c *computed) nudged() bool {
	for _, p := range []prop{pZoom, pMarginLeft, pMarginRight, pLeft, pRight, pTop, pBottom, pTransform, pTransformMoz, pTranslate, pScale, pRotate, pOdd} {
		if c.own[p] != "" {
			return true
		}
	}
	return false
}

// plainInline is true for an element that only marks text on a line and stands on the baseline.
func plainInline(tag string) bool {
	switch tag {
	case "a", "b", "strong", "i", "em", "u", "span", "font", "small":
		return true
	}
	return false
}

// surePicture is the width and the height that picture n has at least, each 0 when it is not sure.
// Only a plain length of its own counts, or its attribute when no style sets that side.
func surePicture(n *html.Node, c *computed) (wide, high float64) {
	if n.Data != "img" || n.Namespace != "" || c.maybe != nil || c.zoom != 0 {
		return 0, 0
	}
	// A picture that does not load is drawn as its text, without the size.
	if alt, _ := attrOf(n, "alt"); alt != "" {
		return 0, 0
	}
	for _, p := range []prop{pZoom, pMaxWidth, pMaxHeight, pMinWidth, pMinHeight, pShape, pOddShape, pOdd, pContain, pContentVisibility} {
		if c.own[p] != "" {
			return 0, 0
		}
	}
	side := func(p prop, attr string, set bool) float64 {
		v := c.own[p]
		if v == "" && set {
			return 0
		}
		if v == "" {
			s, _ := attrOf(n, attr)
			if s == "" || len(s) > 5 || strings.Trim(s, "0123456789") != "" {
				return 0
			}
			px, _ := strconv.ParseFloat(s, 64)
			return px
		}
		num := strings.TrimSuffix(strings.TrimSuffix(v, "px"), "em")
		if num == v || num == "" || strings.Trim(num, "0123456789.") != "" || c.sized(p) != (rates{}) {
			return 0
		}
		if px, state := c.px(p, 0); state == lenKnown {
			return px
		}
		return 0
	}
	return side(pWidth, "width", c.setWide), side(pHeight, "height", c.setHigh)
}

// staysOn tells of box n, in a block or an element that keeps its text on one line, that no line
// ends between it and what is before it. With marked, a style puts something there, and the line can
// end before that.
func (w *walker) staysOn(n *html.Node, c *computed, depth int) (stays, marked bool) {
	// A box of no known width goes to the line below a picture.
	if _, sized := c.size(pWidth); !sized || strings.Contains(c.own[pMaxWidth], "%") {
		w.flow.paired = false
	}
	if w.flow.one || w.flow.paired && w.flow.line > 0 {
		return true, false
	}
	for ; c.onOneLine && depth > 0; n, depth = n.Parent, depth-1 {
		in := w.styles[depth-1]
		before := w.follows(n, in, depth)
		if !w.m.pay(1) || (in.nowrap || in.cellNowrap) && before {
			return true, false
		}
		marked = marked || in.begun
		if before && in.onOneLine { // the line can end in there
			return false, marked
		}
		if before || layoutOf(n.Parent.Data, in.own[pDisplay]) != layoutInline {
			break
		}
	}
	if w.flow.bound && w.flow.line > 0 {
		return true, false
	}
	return false, marked
}

// maxNear is how many nodes are looked at before a box, or around it, to see how it stands there.
const maxNear = 32

// follows is true when something in the element around n, which has the style c, is on the line
// before n. A space is when the line can end at it in there.
func (w *walker) follows(n *html.Node, c *computed, depth int) bool {
	left := maxNear
	for ch := n.PrevSibling; ch != nil; ch = ch.PrevSibling {
		if !w.emptyOn(ch, c, depth, c.nowrap || c.cellNowrap, &left) {
			return true
		}
	}
	return false
}

// emptyOn is true when ch, in an element with the style c, takes no room on a line, or only that of
// a space. one is true in an element on one line, and left is how many more nodes it can look at.
func (w *walker) emptyOn(ch *html.Node, c *computed, depth int, one bool, left *int) bool {
	if *left--; *left < 0 || !w.m.pay(1) {
		return false
	}
	switch {
	case ch.Type == html.TextNode:
		return ch.Data == "" || c.space == spaceNormal && (c.nowrap && !w.flow.glued || !c.nowrap && one) &&
			strings.Trim(strings.Replace(ch.Data, "\u00a0", "", 1), cssSpaces) == ""
	case ch.Type != html.ElementNode:
		return true
	case ch.Data == "br" || ch.Data == "wbr" || isPicture(ch) || isField(ch.Data) || depth >= maxDepth:
		return false
	}
	in, ok := w.styled(ch, c)
	if !ok || in.floats() {
		return !w.m.spent
	}
	start, known := in.sideOf(pMarginLeft, pPadLeft)
	end, also := in.sideOf(pMarginRight, pPadRight)
	before, after := w.addedBoxes(ch, &in)
	if in.boxed(ch.Data) || !known || !also || start != 0 || end != 0 || before.present || after.present {
		return false
	}
	for ch = ch.FirstChild; ch != nil; ch = ch.NextSibling {
		if !w.emptyOn(ch, &in, depth+1, one, left) {
			return false
		}
	}
	return true
}

// roomSure is true when the room that a percentage of box n is a part of is known: the boxes
// around it are plain blocks, up to one with a width of its own. For a box that stands at, see spot,
// that can also be a box that putAtEnd put, and more is how much wider than it is read a table is by
// what is in it.
func (w *walker) roomSure(n *html.Node, depth int, at float64) (sure bool, more float64) {
	room := w.flow.end - w.flow.left // at least, and how much there is in the box that is looked at
	for range maxNear {
		if depth == 0 {
			return true, 0
		}
		if !w.m.pay(1) {
			return false, 0
		}
		n = n.Parent
		c, item := w.styles[depth-1], depth > 1 && w.styles[depth-2].kids != kidsFlow
		for _, p := range []prop{pMarginLeft, pMarginRight, pPadLeft, pPadRight} {
			room += max(0, c.pad(p))
		}
		if at > 0 && (c.endIn > 0 || item && c.spot.alone && w.styles[depth-2].hugsOne(c)) {
			return true, 0
		}
		depth--
		as := layoutOf(n.Data, c.own[pDisplay])
		if at > 0 && as == layoutCell && !c.strange() {
			table, up := w.tableOf(n, depth)
			if table == nil || !w.oneWide(table, w.styles[up]) {
				return false, 0
			}
			if wide := w.boxFit(table, w.styles[up], up).least; wide > room+tinyPx {
				return false, min(wide, unknownPx) - room
			}
			if in := w.styles[up]; in.endIn > 0 {
				return true, 0
			} else if _, state := in.px(pWidth, 0); state != lenKnown || in.strange() || !in.auto(pMinWidth) || !in.auto(pMaxWidth) ||
				in.floats() || in.outOfFlow() || up > 0 && w.styles[up-1].kids != kidsFlow {
				return false, 0
			} else if _, ok := in.size(pWidth); ok {
				return true, 0
			} else if !in.holdsEnd(at) {
				return false, 0
			}
			n, depth = table, up
			continue
		}
		if as == layoutInline && !item && !c.floats() && !c.outOfFlow() {
			continue
		}
		if c.strange() || item || partOf(n.Data, c.own[pDisplay]) != partNone || c.opaque(pMinWidth) || c.opaque(pMaxWidth) ||
			n.Data == "fieldset" || n.Data == "legend" { // as wide as what is in it
			return false, 0
		}
		if _, ok := c.size(pWidth); ok && !strings.Contains(c.own[pMinWidth]+c.own[pMaxWidth], "%") {
			return true, 0
		}
		if at > 0 && !c.holdsEnd(at) {
			return false, 0
		}
		if _, state := c.px(pWidth, 0); state == lenKnown {
			continue
		}
		if !c.auto(pWidth) || c.floats() || c.outOfFlow() || as == layoutBox {
			return false, 0
		}
	}
	return false, 0
}

// oneWide is true for a table with the style c that surely has one column, which is as wide as it.
func (w *walker) oneWide(table *html.Node, c *computed) bool {
	one, ok := w.sizes.single[table]
	if ok || table.Data != "table" || c.own[pDisplay] != "" && c.own[pDisplay] != "table" {
		return one
	}
	var rows func(n *html.Node, c *computed) bool
	rows = func(n *html.Node, c *computed) bool {
		in := w.takeStyle()
		defer w.dropStyle()
		for ch := range n.ChildNodes() {
			switch {
			case ch.Type != html.ElementNode || ch.Data == "caption":
				continue
			case !partTags[ch.Data]:
				return false
			}
			there := w.styledInto(ch, c, in)
			if d := in.own[pDisplay]; w.m.spent || there && d != "" && !strings.HasPrefix(d, "table-row") || in.outOfFlow() || in.floats() {
				return false
			}
			if ch.Data != "tr" {
				if n != table || !rows(ch, in) {
					return false
				}
				continue
			}
			cells := 0
			for cell := range ch.ChildNodes() {
				if cell.Type != html.ElementNode {
					continue
				}
				if v, _ := attrOf(cell, "rowspan"); v != "" && v != "1" {
					return false // it can be beside the cells of the next rows
				}
				cells += w.span(cell, "colspan")
			}
			if cells > 1 {
				return false
			}
		}
		return true
	}
	one = !w.sheet.hasAdded && rows(table, c)
	if !w.m.spent {
		w.sizes.single[table] = one
	}
	return one
}

// partTags are the parts of a table that have cells in them.
var partTags = words("tr tbody thead tfoot")

// hugsOne is true for a row that putAtEnd put and that is as wide as the only box in it, which has the
// style in.
func (c *computed) hugsOne(in *computed) bool {
	return c.endIn > 0 && c.auto(pWidth) && c.auto(pMinWidth) && c.auto(pMaxWidth) && in.auto(pWidth) && in.auto(pMaxWidth)
}

// drawnOff is true for a box that a style can draw at another place than its own.
func (c *computed) drawnOff() bool {
	if c.shifted() {
		return true
	}
	for _, p := range []prop{pTransform, pTransformMoz, pTranslate, pScale, pRotate} {
		if !noOpTransform(c.own[p]) {
			return true
		}
	}
	return false
}

// shrinkInline makes box n as wide as what can be in it, with some room for wider letters, or as
// wide as what is left of the line when that is more. n is a box in a line without a width of its
// own. Any other box stays as it is, and so does one whose content has no known width, and one that
// is inside the right edge with all the width of the line.
func (w *walker) shrinkInline(n *html.Node, c *computed, item bool, depth int) {
	f := &w.flow
	if !f.on || f.page || f.x+c.outer() <= f.cut.right+1 || item || c.outOfFlow() || c.floats() || c.own[pFloat] == opaqueValue ||
		!c.auto(pWidth) || c.opaque(pMinWidth) || c.opaque(pMaxWidth) ||
		layoutOf(n.Data, c.own[pDisplay]) != layoutBox || isPicture(n) || isField(n.Data) ||
		f.rtl && c.pad(pMarginRight) < 0 { // it starts past the line, so where its lines start counts
		return
	}
	if c.drawnOff() { // where it ends then is not where its place ends
		return
	}
	var in fit
	if !w.spare(depth, func() { in = w.fitIn(n, c, depth) }) || in.most == infinite || in.share || in.parted {
		return
	}
	px, pads := in.most*wrapRoom+1, c.outer()-c.wide
	rest := f.from() + f.space() - f.x - pads // what is left of the line for it
	switch fits := f.x+in.low+pads <= f.from()+f.space()*wrapRoom; {
	case f.cut.bottom < infinite:
		if c.stuck && f.x+in.most+pads > f.from()+f.space() { // the line can end before both, and they are lower then
			return
		}
	case c.stuck:
	case fits: // it ends where the line does at most, or starts the next one
		px = min(px, in.low)
	default:
		px = min(px, max(in.least, f.space()-pads))
	}
	px = max(px, rest) // the line, or a box around it, can put it further to the right
	if least, state := c.px(pMinWidth, c.room); state == lenKnown {
		px = max(px, least)
	}
	if px >= c.wide {
		return
	}
	// A line in it can still get as long as the line it is in.
	c.holds, c.wide, c.slim = c.holds+c.wide-px, px, min(c.slim, px)
	if c.lineW > 0 && c.lineW < infinite { // for a table it was the least width
		c.lineW = max(c.lineW, min(in.low+pads, f.space()))
	}
}

// snugIn is how wide the box c.hugs is about is in this room, and how much narrower it can be.
func (c *computed) snugIn(room float64) (px, less float64) {
	px = min(c.hugs.most, max(room, c.hugs.least))
	return px, min(px, max(0, px-c.hugs.low, c.hugs.less-(c.hugs.most-px)))
}

// fitIn is how wide what is in n is, without the padding of n.
func (w *walker) fitIn(n *html.Node, c *computed, depth int) fit {
	return w.workOut(fitKey{n, c.wide, fitAll, w.sizes.bare}, c, depth, func() fit {
		switch {
		case depth >= maxDepth || c.strange() || c.own[pColumns] != "" || w.sheet.widens || !w.m.pay(1):
			return unfit
		case partOf(n.Data, c.own[pDisplay]) == partTable:
			return w.tableFit(n, c, depth)
		case c.kids != kidsFlow && c.own[pDisplay] != "contents":
			return w.itemsFit(n, c, depth, fitAll)
		}
		return w.linesFit(n, c, depth, w.age == oldAge)
	})
}

// tiedIn is fitIn for cell n when no line ends at a picture in it, as the text after a picture is
// placed.
func (w *walker) tiedIn(n *html.Node, c *computed, depth int) fit {
	f := w.fitIn(n, c, depth)
	if w.age == oldAge || f == unfit || c.kids != kidsFlow {
		return f
	}
	return w.workOut(fitKey{n, c.wide, fitTied, w.sizes.bare}, c, depth, func() fit { return w.linesFit(n, c, depth, true) })
}

// linesFit is fitIn for a box with lines and other boxes in it. With tied, no line ends at a
// picture in a cell with no width.
func (w *walker) linesFit(n *html.Node, c *computed, depth int, tied bool) fit {
	l := lineFit{w: w}
	if partOf(n.Data, c.own[pDisplay]) == partCell {
		_, known := c.size(pWidth)
		l.cell = tied && !known && !c.partly()
	}
	l.read(n, c, depth)
	if l.end(); l.lost {
		return unfit
	}
	f := fit{l.all.least, l.all.most + l.floats, l.less, l.all.low + l.lowFloats, l.loss, l.all.share, l.all.parted, l.all.pull}
	if _, one := attrOf(n, "nowrap"); one && partOf(n.Data, c.own[pDisplay]) == partCell {
		if _, ok := c.size(pWidth); !ok {
			f.least = f.most
		}
	}
	return f
}

// lineFit adds up how wide the lines in a box are.
type lineFit struct {
	w      *walker
	all    fit     // the widest before this one
	word   float64 // what no line can end in
	line   float64 // the line it is in
	low    float64 // the same for fit.low
	floats float64 // the boxes that stand beside it
	lost   bool    // how wide it is is not known
	less   float64 // see fit
	loss   float64 // the same
	parts  int     // how many things are on the line
	part   bool    // the width of one of them is a share of the box
	cell   bool    // a cell with no width in which no line ends at a picture

	lowFloats float64 // floats for fit.low
}

// gap is where a line can end.
func (l *lineFit) gap() { l.all.least, l.word = max(l.all.least, l.word), 0 }

// end is where a line ends.
func (l *lineFit) end() {
	l.gap()
	l.all.most, l.line = max(l.all.most, l.line), 0
	l.all.low, l.low = max(l.all.low, l.low), 0
	l.all.share = l.all.share || l.part && l.parts > 1
	l.part, l.parts = false, 0
}

// add adds something of px that no line can end in, and low is that for fit.low.
func (l *lineFit) add(px, low float64) {
	if l.word, l.line, l.low = l.word+px, l.line+px, l.low+low; px != 0 {
		l.parts++
	}
}

// box adds a box that no line can end beside.
func (l *lineFit) box(f fit) {
	l.word, l.line, l.less, l.loss = l.word+f.least, l.line+f.most, l.less+f.less, l.loss+f.loss
	l.low, l.parts, l.all.share = l.low+f.low, l.parts+1, l.all.share || f.share
	l.all.parted, l.all.pull = l.all.parted || f.parted, l.all.pull+f.pull
}

func (l *lineFit) added(b addedBox) {
	switch {
	case !b.present:
	case b.unsure, b.part, b.said != "":
		l.lost = true
	case b.block:
		l.end()
		l.add(b.w, b.w)
		l.end()
	default:
		l.add(b.w, b.w)
	}
}

// read reads what is in n, which has the style c.
func (l *lineFit) read(n *html.Node, c *computed, depth int) {
	w := l.w
	before, after := w.addedBoxes(n, c)
	if c.isListItem(n.Data) && c.listPos != listPosOutside {
		of := *c
		of.listNum = longList
		px, _, unsure := of.signWidth(n.Data)
		l.add(px, px)
		l.lost = l.lost || unsure
	}
	if c.indentBy.unknown() {
		l.lost = true
	}
	if min(c.spacing, c.wordSpace) < 0 {
		l.less, l.loss = infinite, infinite
	}
	if c.boxed(n.Data) {
		l.add(c.indent, c.indent)
		l.all.share = l.all.share || strings.Contains(c.own[pTextIndent], "%")
	}
	l.added(before)
	for ch := n.FirstChild; ch != nil && !l.lost && !w.m.spent; ch = ch.NextSibling {
		switch ch.Type {
		case html.TextNode:
			l.text(ch.Data, c)
		case html.ElementNode:
			l.element(ch, c, depth+1)
		}
	}
	l.added(after)
}

// text reads text with the style c.
func (l *lineFit) text(s string, c *computed) {
	if !l.w.m.pay(1+len(s)/8) || c.fontUnknown {
		l.lost = true
		return
	}
	l.all.parted = l.all.parted || c.fontBy.plus(c.spacingBy).plus(c.wordSpaceBy).follow()
	space := func(r rune) bool { return r < 0x80 && cssSpace(byte(r)) }
	wide := max(c.typeface.most(' ', runeWidth(' ')), wideLetters*runeWidth(' '))*c.font + max(0, c.spacing) + max(0, c.wordSpace)
	low := min(wide, c.font/4+max(0, c.spacing)+max(0, c.wordSpace))
	if c.typeface.mono {
		low = wide
	}
	for s != "" {
		end := strings.IndexFunc(s, space)
		if end < 0 {
			end = len(s)
		}
		if end > 0 {
			for word := s[:end]; word != ""; {
				at := len(word)
				if !c.nowrap {
					if c.breakAny || c.wrapAny {
						_, at = utf8.DecodeRuneInString(word)
					} else {
						at = pieceEnd(word)
					}
				}
				l.add(c.oneLine(word[:at], 0, 0), c.lowest(word[:at]))
				if word = word[at:]; word != "" {
					l.gap()
				}
			}
		}
		if end == len(s) {
			return
		}
		px, thin := wide, low
		switch {
		case s[end] == '\n' && c.space != spaceNormal:
			l.end()
			px, thin = 0, 0
		case s[end] == '\t' && c.space != spaceNormal:
			px, thin = max(c.tabPx, c.tabSpaces*wide), c.tabPx
			l.lost = l.lost || c.tabUnsure
		}
		if l.line, l.low = l.line+px, l.low+thin; c.nowrap {
			l.word += px
		} else {
			l.gap()
		}
		s = s[end+1:]
		if c.space == spaceNormal {
			s = strings.TrimLeftFunc(s, space)
		}
	}
}

// pieceEnd is where a line can end in a word: where partEnd says, or beside signs as wide as they
// are high, such as the ones of Japanese. No line ends at some of those, so two are taken
// together. It is one pass that stops at the first of the two.
func pieceEnd(word string) int {
	wide := 0
	for i, r := range word {
		if runeWidth(r) == wideRune {
			if wide++; wide > 2 {
				return i
			}
		}
		if i > 0 && i+1 < len(word) && (r == '?' || r == '-') {
			next := word[i+1]
			letter, digit := next|0x20 >= 'a' && next|0x20 <= 'z', next >= '0' && next <= '9'
			if r == '?' && (letter || digit) || r == '-' && word[i-1] != '-' && letter {
				return i + 1
			}
		}
	}
	return len(word)
}

// lowest is how wide a word with the style c is in narrow letters.
func (c *computed) lowest(s string) (px float64) {
	for _, r := range s {
		px += c.typeface.least(runeWidth(r))*c.font + max(0, c.spacing)
	}
	return px
}

// styled is the style of ch, which is in a box with the style c. ok is false when it takes up no
// room in it.
func (w *walker) styled(ch *html.Node, c *computed) (in computed, ok bool) {
	ok = w.styledInto(ch, c, &in)
	return in, ok
}

func (w *walker) styledInto(ch *html.Node, c, dst *computed) bool {
	if !w.m.read(ch) || !w.m.pay(1) || w.gone[ch] {
		*dst = computed{}
		return false
	}
	if _, open := attrOf(ch, "open"); ch.Data == "dialog" && !open {
		*dst = computed{}
		return false
	}
	w.styleInto(ch, c, nil, dst)
	return dst.own[pDisplay] != "none" && !dst.outOfFlow()
}

// element reads ch, which is in a box with the style c.
func (l *lineFit) element(ch *html.Node, c *computed, depth int) {
	w := l.w
	switch ch.Data {
	case "br":
		l.end()
		return
	case "wbr":
		l.gap()
		return
	}
	in := w.takeStyle()
	defer w.dropStyle()
	if !w.styledInto(ch, c, in) {
		return
	}
	kind := layoutOf(ch.Data, in.own[pDisplay])
	part := partOf(ch.Data, in.own[pDisplay])
	switch {
	case in.floats() || in.own[pFloat] == opaqueValue:
		f := w.boxFit(ch, in, depth)
		l.all.least, l.floats, l.less = max(l.all.least, f.least), l.floats+max(0, f.most), l.less+f.less
		l.lowFloats, l.loss, l.all.share = l.lowFloats+max(0, f.low), l.loss+f.loss, l.all.share || f.share
		l.all.parted, l.all.pull = l.all.parted || f.parted, l.all.pull+f.pull
	case isPicture(ch):
		f := w.boxFit(ch, in, depth)
		if kind != layoutInline && kind != layoutBox {
			l.end()
			defer l.end()
		}
		glued := c.nowrap || l.cell // a line can end on each side of a picture
		if !glued {
			l.gap()
		}
		l.box(f)
		if !glued {
			l.gap()
		}
		l.part = l.part || in.partly() || hasShare(ch)
	case part == partRow, part == partRows:
		l.lost = true
	case part == partCell:
		l.box(w.boxFit(ch, in, depth))
	case kind == layoutInline:
		if in.oddly() || depth >= maxDepth {
			l.lost = true
			return
		}
		left, ok := in.sideOf(pMarginLeft, pPadLeft)
		right, also := in.sideOf(pMarginRight, pPadRight)
		l.lost, l.all.share = l.lost || !ok || !also, l.all.share || in.shares()
		l.all.parted, l.all.pull = l.all.parted || in.fluid(), l.all.pull-min(0, in.pad(pMarginLeft))-min(0, in.pad(pMarginRight))
		l.add(left, left)
		l.read(ch, in, depth)
		l.add(right, right)
	case kind == layoutBox && c.nowrap:
		l.box(w.boxFit(ch, in, depth))
		l.part = l.part || in.partly()
	case kind == layoutBox:
		f := w.boxFit(ch, in, depth)
		l.gap()
		l.box(f)
		l.gap()
		l.part = l.part || in.partly()
	default:
		f := w.boxFit(ch, in, depth)
		l.end()
		l.all, l.less, l.loss = l.all.below(f), l.less+f.less, l.loss+f.loss
	}
}

// hasShare is true for an element with a width attribute that is a share of the box around it.
func hasShare(n *html.Node) bool {
	v, _ := attrOf(n, "width")
	return strings.Contains(v, "%")
}

// isPicture is true for an element that shows something of its own.
func isPicture(n *html.Node) bool {
	return n.Namespace != "" || n.Data == "img" || dropTags[n.Data] || pictures[n.Data]
}

// cellRoom is the room at the sides of cell n that its table gives it, and no style. ok is false
// when that is not known.
func (w *walker) cellRoom(n *html.Node, c *computed) (px float64, ok bool) {
	if n.Data != "td" && n.Data != "th" {
		return 0, true
	}
	t := w.table(n)
	for _, p := range []prop{pPadLeft, pPadRight} {
		if c.own[p] == "" && t != nil {
			if t.padding.set && t.padding.unknown {
				return 0, false
			}
			px += t.padding.or(1)
		}
	}
	return px, true
}

// sideOf is how much room the margin and the padding on one side take.
func (c *computed) sideOf(margin, pad prop) (px float64, ok bool) {
	if c.opaque(margin) || c.opaque(pad) {
		return 0, false
	}
	out, _ := c.px(margin, 0)
	in, _ := c.px(pad, 0)
	return out + in + c.rim(pad), true
}

// boxFit is how wide box n is, with its margins, by what is in it.
func (w *walker) boxFit(n *html.Node, c *computed, depth int) fit {
	left, ok := c.sideOf(pMarginLeft, pPadLeft)
	right, also := c.sideOf(pMarginRight, pPadRight)
	if !ok || !also || c.strange() {
		return unfit
	}
	pads := 0.0
	for _, p := range []prop{pPadLeft, pPadRight} {
		v, _ := c.px(p, 0)
		pads += v + c.rim(p)
	}
	margins := left + right - pads
	room, ok := w.cellRoom(n, c)
	if !ok {
		return unfit
	}
	pads += room
	part := partOf(n.Data, c.own[pDisplay])
	wide, known := c.size(pWidth)
	word := sizeWord(c.own[pWidth])
	if known {
		word = ""
	}
	if c.opaque(pWidth) || c.opaque(pMinWidth) {
		return unfit
	}
	if shape, sure := c.shape(); !known && (shape != 0 || !sure) && (!c.auto(pHeight) || c.own[pMinHeight]+c.own[pMaxHeight] != "") {
		return unfit
	}
	var f fit
	switch {
	case isPicture(n):
		f = w.pictureFit(n, c).wider(pads)
	case isField(n.Data):
		f = w.fieldFit(n, c).wider(pads)
	case known && part != partTable && part != partCell:
	default:
		if f = w.fitIn(n, c, depth).wider(pads); n.Data == "button" {
			f = f.wider(buttonRoom)
			f.low -= buttonRoom // its edges can be set to nothing
		}
	}
	switch wide = c.boxOf(n.Data, wide, pads); {
	case known && part == partTable && c.own[pTableLayout] != "fixed":
		f = exactly(max(wide, f.least))
		f.low = wide
	case known && part == partCell:
		f.least, f.most, f.low = max(f.least, wide), max(f.most, wide), wide // its lines end there
	case known:
		f = exactly(wide)
	case word == "min-content":
		f.most, f.low = f.least, min(f.low, f.least)
	case word == "max-content":
		f.least = f.most
	case part == partCell && strings.Contains(c.own[pWidth], "%"):
		f.most = infinite
	}
	if v, ok := c.size(pMaxWidth); ok && c.own[pMaxWidth] != "" && part != partTable && part != partCell {
		v = c.boxOf(n.Data, v, pads)
		f.least, f.most, f.low = min(f.least, v), min(f.most, v), min(f.low, v)
	}
	if isPicture(n) && !gauges[n.Data] && strings.Contains(c.own[pMaxWidth], "%") { // it asks its column for no room
		f.least = pads
	}
	if v, ok := c.size(pMinWidth); ok && c.own[pMinWidth] != "" {
		v = c.boxOf(n.Data, v, pads)
		f.least, f.most, f.low = max(f.least, v), max(f.most, v), max(f.low, v)
	} else if word := sizeWord(c.own[pMinWidth]); !ok && word != "" && !strings.Contains(word, "%") {
		return unfit
	}
	if strings.Contains(c.own[pMaxWidth], "%") {
		f.less, f.loss = infinite, infinite
	}
	out := margins
	if c.own[pBoxSizing] != "border-box" && part != partTable {
		out += pads
	}
	f.share = f.share || c.shares() || c.partly() && out > 0
	f.parted = f.parted || c.parted() || c.fluid()
	if _, set := attrPx(n, "width"); set && n.Data == "hr" {
		f.parted = true // its width is not read here
	}
	return f.wider(margins)
}

// pictureFit is how wide a picture is that has no width in px.
func (w *walker) pictureFit(n *html.Node, c *computed) fit {
	if strings.Contains(c.own[pWidth], "%") {
		return fit{most: infinite, less: infinite, loss: infinite}
	}
	if !c.auto(pWidth) {
		return unfit
	}
	if v, ok := attrOf(n, "width"); ok {
		if px, ok := attrPx(n, "width"); ok {
			return exactly(px)
		}
		if d, _ := dimension(v); strings.HasSuffix(d, "%") {
			return fit{most: infinite, less: infinite, loss: infinite}
		}
	}
	_, high := attrOf(n, "height")
	switch n.Data {
	case "canvas", "iframe", "object", "embed", "audio":
		return exactly(300)
	case "video":
		if !high && c.auto(pHeight) {
			return exactly(300)
		}
	}
	if w.sizes.bare {
		return fit{most: infinite, less: infinite, loss: infinite}
	}
	return unfit
}

// isField is true for the fields of a form that a browser gives a width of their own.
func isField(tag string) bool {
	switch tag {
	case "input", "select", "textarea", "meter", "progress":
		return true
	}
	return false
}

// fieldFit is how wide a field is that has no width in px, in one browser or another.
func (w *walker) fieldFit(n *html.Node, c *computed) fit {
	if strings.Contains(c.own[pWidth], "%") {
		return fit{most: infinite, less: infinite, loss: infinite}
	}
	if !c.auto(pWidth) || c.fontUnknown || c.opaque(pAppearance) {
		return unfit
	}
	between := func(low, most float64) fit {
		return fit{least: most, most: most, less: most - low, low: low, loss: most - low}
	}
	letters := func(count int) fit {
		most := 0.7
		if c.typeface.wide || c.typeface.brought {
			most = 1.1
		}
		return between(float64(count)*0.45*c.font, float64(count)*most*c.font+24+float64(count)*max(0, c.spacing))
	}
	count := func(name string) int {
		if v, ok := attrOf(n, name); ok {
			if i, err := strconv.Atoi(cssTrim(v)); err == nil && i > 0 {
				return min(i, 1000)
			}
		}
		return 20
	}
	switch n.Data {
	case "meter":
		return exactly(5 * c.font)
	case "progress":
		return exactly(10 * c.font)
	case "textarea":
		return letters(count("cols"))
	case "select":
		l := lineFit{w: w}
		l.options(n, c, 0)
		if l.lost {
			return unfit
		}
		return between(l.all.low, l.all.most+44)
	}
	typ, _ := attrOf(n, "type")
	switch strings.ToLower(cssTrim(typ)) {
	case "hidden":
		return fit{}
	case "checkbox", "radio":
		return between(13, 24)
	case "range", "color", "file", "date", "datetime-local", "time", "month", "week":
		return between(40, 270)
	case "image":
		return w.pictureFit(n, c)
	case "submit", "button", "reset":
		l := lineFit{w: w}
		if text, ok := attrOf(n, "value"); ok {
			l.add(c.oneLine(text, 0, 0), c.lowest(text))
		} else {
			l.add(100, 40)
		}
		l.end()
		return between(l.all.low, l.all.most+buttonRoom)
	}
	return letters(count("size"))
}

// options reads the texts of a list to choose from. It is as wide as the widest of them.
func (l *lineFit) options(n *html.Node, c *computed, depth int) {
	for ch := n.FirstChild; ch != nil && !l.lost; ch = ch.NextSibling {
		if !l.w.m.pay(1) || depth > 2 {
			l.lost = true
			return
		}
		if ch.Type == html.ElementNode {
			l.options(ch, c, depth+1)
			continue
		}
		if text := cssTrim(ch.Data); ch.Type == html.TextNode && text != "" {
			l.w.m.pay(len(text) / 8)
			l.add(c.oneLine(text, 0, 0), c.lowest(text))
			l.end()
		}
	}
	if label, ok := attrOf(n, "label"); ok {
		l.add(c.oneLine(label, 0, 0), c.lowest(label))
		l.end()
	}
}

// tracksFit is how wide what is in a grid is, when the columns only have to be as wide as the
// boxes in them cannot be less than.
func (w *walker) tracksFit(n *html.Node, c *computed, depth int) fit {
	key := fitKey{n, c.wide, fitTracks, w.sizes.bare}
	f, ok := w.sizes.fits[key]
	if !ok {
		if f = w.fitIn(n, c, depth); f.least < infinite {
			f = w.itemsFit(n, c, depth, fitTracks)
			w.keep(key, f)
		}
	}
	return f
}

// itemsFit is fitIn for a flex box or a grid, or the other kinds that go by the boxes in it.
func (w *walker) itemsFit(n *html.Node, c *computed, depth int, kind fitKind) fit {
	px, others, parts, count := 0.0, 1.0, 1.0, 1
	inRow := c.kids == kidsRow || c.grid() && c.own[pGridFlow] != ""
	if kind == fitItem {
	} else if c.grid() && !inRow && c.own[pGridTracks] != "" {
		if !w.m.pay(1 + len(c.own[pGridTracks])/8) {
			return unfit
		}
		if px, others, parts, count = trackRoom(tracksOf(c, 0, false)); count == 0 || !w.m.pay(count) {
			return unfit
		}
	} else if c.grid() && c.own[pGridColumns] == severalColumns || c.own[pOldBox] != "" || c.own[pFlexDirection] == opaqueValue {
		return unfit
	}
	gap := c.gap(pGapX)
	var sum, most fit
	items := 0
	add := func(f fit) {
		if items++; items > 1 {
			sum = sum.wider(gap)
		}
		sum, most = sum.beside(f), most.below(f)
	}
	before, after := w.addedBoxes(n, c)
	for _, b := range []addedBox{before, after} {
		if b.unsure || b.part || b.said != "" {
			return unfit
		}
		if b.present {
			add(exactly(b.w))
		}
	}
	in := w.takeStyle()
	defer w.dropStyle()
	for ch := n.FirstChild; ch != nil && !w.m.spent; ch = ch.NextSibling {
		switch ch.Type {
		case html.TextNode:
			if strings.Trim(ch.Data, cssSpaces) == "" {
				continue
			}
			l := lineFit{w: w}
			l.text(ch.Data, c)
			if l.end(); l.lost {
				return unfit
			}
			add(l.all)
		case html.ElementNode:
			if !w.styledInto(ch, c, in) {
				continue
			}
			if c.grid() && !inRow {
				if _, _, _, ok := placeOf(in, count); !ok {
					return unfit // it can add columns
				}
			}
			f, ok := w.itemFit(ch, in, c, depth, kind)
			if !ok {
				return unfit
			}
			add(f)
		}
	}
	switch {
	case kind == fitItem:
		return most
	case inRow && c.kids == kidsRow && c.flexWraps():
		sum.least = most.least
		return sum
	case inRow:
		return sum
	}
	more := px + gap*float64(count-1)
	if others == 0 { // the boxes in it make no column wider
		return fit{more, more, infinite, more, infinite, most.share, most.parted, most.pull}
	}
	return fit{more + others*most.least, more + parts*most.most, infinite, more + others*most.low, infinite, most.share, most.parted, most.pull}
}

// itemFit is boxFit for ch, a box with the style in, in a flex box or a grid with the style c
// at depth. ok is false when that is not known.
func (w *walker) itemFit(ch *html.Node, in, c *computed, depth int, kind fitKind) (f fit, ok bool) {
	if in.own[pDisplay] == "contents" {
		return unfit, false
	}
	f = w.boxFit(ch, in, depth+1)
	if least, ok := in.size(pMinWidth); kind != fitAll && in.auto(pWidth) && (ok && !in.auto(pMinWidth) || in.scrollBox() && in.auto(pMinWidth)) {
		f.least = min(f.least, in.boxOf(ch.Data, max(0, least), in.padsIn(0)))
	}
	if c.kids == kidsRow {
		f.share = f.share || in.partly() || strings.Contains(in.own[pBasis], "%")
		if v, ok := in.size(pBasis); ok && in.own[pBasis] != "" {
			v = in.boxOf(ch.Data, v, in.padsIn(0))
			f = f.below(fit{most: v, less: infinite, loss: infinite})
		} else if in.opaque(pBasis) {
			return f, false
		}
		if s, ok := in.factor(pShrink, 1); !ok || s < 1 {
			f.least = f.most
		}
	}
	f.least, f.most, f.low = max(0, f.least), max(0, f.most), max(0, f.low)
	return f, true
}

// trackRoom adds up the columns of a grid that is as wide as what is in it, and counts them.
// px is how wide those with a width are together. The others are as many times as wide as the
// widest box in them: that many at least, and at most parts, as a column of 5fr can be five
// times as wide as one of 1fr.
func trackRoom(list []track) (px, others, parts float64, count int) {
	fr, all := 0.0, 0.0
	for _, t := range list {
		px += t.high
		if t.fr {
			fr++
			all += t.part
		} else if t.holds || t.rest || t.words || t.share {
			others++
		}
	}
	return px, others + fr, others + max(fr, all), len(list)
}

// tableFit is fitIn for a table.
func (w *walker) tableFit(n *html.Node, c *computed, depth int) fit {
	if before, after := w.addedBoxes(n, c); before.present || after.present || before.unsure || after.unsure {
		return unfit
	}
	_, state := c.px(pWidth, 0)
	fixed := state == lenKnown && c.own[pTableLayout] == "fixed"
	t := columnFit{w: w}
	// cell is a table with all that is in it in one cell.
	cell := func() fit {
		if t.lost {
			return unfit
		}
		f := w.linesFit(n, c, depth, w.age == oldAge)
		if fixed {
			f.least = 0
		}
		return f
	}
	in := w.takeStyle()
	defer w.dropStyle()
	at := w.takeStyle()
	defer w.dropStyle()
	parts, cells := false, false
	for ch := n.FirstChild; ch != nil && !w.m.spent; ch = ch.NextSibling {
		if ch.Type == html.TextNode && strings.Trim(ch.Data, cssSpaces) != "" {
			return cell()
		}
		if ch.Type != html.ElementNode {
			continue
		}
		if ch.Data == "colgroup" || ch.Data == "col" {
			t.columns(ch, c)
			continue
		}
		if !w.styledInto(ch, c, in) {
			t.lost = t.lost || in.asColumn
			continue
		}
		part := partOf(ch.Data, in.own[pDisplay])
		if parts, cells = parts || part != partCell, cells || part == partCell; parts && cells {
			return cell()
		}
		switch part {
		case partCell:
		case partCaption:
			t.caption = max(t.caption, w.boxFit(ch, in, depth+1).least)
		case partRow:
			t.row(ch, in, depth+1)
		case partRows:
			for r := ch.FirstChild; r != nil && !w.m.spent; r = r.NextSibling {
				if r.Type != html.ElementNode {
					continue
				}
				if !w.styledInto(r, in, at) {
					continue
				}
				if partOf(r.Data, at.own[pDisplay]) != partRow {
					return unfit
				}
				t.row(r, at, depth+2)
			}
		default:
			return cell()
		}
	}
	if cells {
		t.row(n, c, depth)
	}
	if t.lost {
		return unfit
	}
	if !fixed {
		list := make([]track, len(t.cols))
		for i, col := range t.cols {
			list[i] = track{high: col.least, firm: t.px[i], held: t.words[i], rest: t.joined}
		}
		w.sizes.tracks[fitKey{n, c.wide, fitColumns, w.sizes.bare}] = list
		if now := w.once.now; now != nil {
			now.columns = list
		}
	}
	between := 0.0
	if n.Data == "table" && !c.collapses {
		if hints := w.table(n); hints.spacing.set && hints.spacing.unknown || c.cellGap.across.by != (rates{}) {
			return unfit
		}
		between = c.cellGap.across.px
	}
	var all, px fit
	for i, col := range t.cols {
		if t.px[i] > 0 {
			col.low = min(col.low, t.px[i])
		}
		all = all.beside(col)
		px.least += t.px[i]
	}
	if fixed {
		all.least = px.least
	}
	all = all.wider(between * float64(len(t.cols)+1))
	if v, state := c.px(pMaxWidth, 0); state == lenKnown {
		all.low = min(all.low, v)
	}
	return all.below(fit{least: t.caption, most: t.caption, less: infinite})
}

// columnFit adds up how wide the columns of a table are.
type columnFit struct {
	w       *walker
	cols    []fit
	px      []float64 // the width that a style gives them
	words   []float64 // how wide they are at least without that width
	taken   []int     // for how many rows a cell from above is in them
	caption float64
	lost    bool
	joined  bool // a cell is in more than one column
}

// grow makes sure that there are n columns.
func (t *columnFit) grow(n int) {
	for len(t.cols) < min(n, maxColumns) {
		t.cols, t.px, t.words, t.taken = append(t.cols, fit{}), append(t.px, 0), append(t.words, 0), append(t.taken, 0)
	}
}

// columns reads the columns that n is for.
func (t *columnFit) columns(n *html.Node, c *computed) {
	at := 0
	read := func(col *html.Node, px float64, f fit) (float64, fit) {
		own, _, known := t.w.colWidth(col, c, 0, false)
		in, ok := t.w.styled(col, c)
		if t.lost = t.lost || !known || in.opaque(pMinWidth); own > 0 || !in.auto(pWidth) {
			px, f = own, exactly(own)
		}
		f.parted = f.parted || ok && (in.parted() || in.fluid())
		return px, f
	}
	add := func(col *html.Node, px float64, f fit) {
		for range t.w.span(col, "span") {
			if t.grow(at + 1); at < len(t.cols) {
				t.cols[at], t.px[at] = t.cols[at].below(f), max(t.px[at], px)
			}
			at++
		}
	}
	px, f := read(n, 0, exactly(0))
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == html.ElementNode && ch.Data == "col" && t.w.m.pay(1) {
			px, f := read(ch, px, f) // a column without a width has that of its group
			add(ch, px, f)
		}
	}
	if at == 0 {
		add(n, px, f)
	}
}

// row reads a row, which has the style c.
func (t *columnFit) row(n *html.Node, c *computed, depth int) {
	at := 0
	skip := func() {
		for at < len(t.taken) && t.taken[at] > 0 {
			t.taken[at]--
			at++
		}
	}
	in := t.w.takeStyle()
	defer t.w.dropStyle()
	for ch := n.FirstChild; ch != nil && !t.w.m.spent; ch = ch.NextSibling {
		if ch.Type == html.TextNode && strings.Trim(ch.Data, cssSpaces) != "" {
			t.lost = true
		}
		if ch.Type != html.ElementNode {
			continue
		}
		if !t.w.styledInto(ch, c, in) {
			continue
		}
		if partOf(ch.Data, in.own[pDisplay]) != partCell || in.floats() {
			t.lost = true
			return
		}
		skip()
		span, down := t.w.span(ch, "colspan"), t.w.span(ch, "rowspan")
		if t.grow(at + span); at >= len(t.cols) {
			t.lost = true
			return
		}
		end := min(at+span, len(t.cols))
		t.joined = t.joined || span > 1
		f := t.w.boxFit(ch, in, depth+1)
		has, px := fit{}, 0.0
		for i := at; i < end; i++ {
			has, px = has.beside(t.cols[i]), px+t.px[i]
			t.taken[i] = max(t.taken[i], down-1)
		}
		last := &t.cols[end-1]
		if f.least > has.least {
			last.least = f.least - (has.least - last.least)
		}
		if f.most > has.most {
			last.most = f.most - (has.most - last.most)
		}
		if f.low > has.low {
			last.low = f.low - (has.low - last.low)
		}
		last.share, last.loss = last.share || f.share, max(last.loss, f.loss)
		last.parted, last.pull = last.parted || f.parted, max(last.pull, f.pull)
		words := f.least
		if v, ok := in.size(pWidth); ok {
			room, _ := t.w.cellRoom(ch, in)
			if v = in.boxOf(ch.Data, v, in.padsIn(0)+room); v > px {
				t.px[end-1] += v - px
			}
			if in.own[pMinWidth] == "" { // a table with too little room makes the cell less wide than that
				words = min(words, t.w.fitIn(ch, in, depth+1).least+in.padsIn(0)+room)
			}
		}
		t.words[end-1] = max(t.words[end-1], words)
		at = end
	}
	for skip(); at < len(t.taken); skip() {
		at++
	}
}
