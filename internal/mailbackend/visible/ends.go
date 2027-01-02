// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// This file places a box that stands at the right side of its line, or in the middle, and is as
// wide as what is in it, when something in it can go further to the right than its place.

// goings says which boxes have something in them that a style can move to the right.
type goings struct {
	in  map[*html.Node]bool
	all bool // there were no steps left to find out
}

// toRight is true for a style that can move the element to the right of its place.
func toRight(d decl) bool {
	switch d.p {
	case pLeft, pRight, pLeftRTL, pRightRTL:
		return d.v != "" && d.v != "auto" && !isZero(d.v)
	case pMarginLeft, pMarginRight:
		return strings.ContainsAny(d.v, "-%(") || d.v == opaqueValue
	case pTransform, pTransformMoz, pTranslate, pScale, pRotate, pOffsetPath:
		return d.v != "" && d.v != "none"
	case pMotion:
		return true
	}
	return false
}

// anyToRight is toRight for a style with list in it. What is in a box that ends at the right side can
// go past that when the box has a width.
func anyToRight(list []decl) bool {
	ends, wide := false, false
	for _, d := range list {
		ends = ends || d.p == pRight || d.p == pRightRTL || d.p == pLeftRTL
		wide = wide || (d.p == pWidth || d.p == pMaxWidth) && d.v != "auto" && sizeWord(d.v) != "fit-content"
	}
	return ends && wide || slices.ContainsFunc(list, toRight)
}

// goesIn is true when something in n can go to the right. It reads the whole part the first time,
// in the steps for side, and counts each rule that can be for an element, in any view.
func (w *walker) goesIn(n *html.Node) bool {
	if w.goes.in == nil {
		w.goes.in = map[*html.Node]bool{}
		top := n
		for top.Parent != nil {
			top = top.Parent
		}
		m := w.m
		m.steps = m.sides
		for el := range top.Descendants() {
			if el.Type != html.ElementNode {
				continue
			}
			if !m.pay(1) {
				w.goes.all = true
				break
			}
			if !w.moving(el, &m) {
				continue
			}
			for up := el.Parent; up != nil && !w.goes.in[up]; up = up.Parent {
				w.goes.in[up] = true
			}
		}
		w.m.sides = max(0, m.steps)
	}
	return w.goes.all || w.goes.in[n]
}

// moving is true when a rule that can be for n, or its style attribute, can move it to the right.
func (w *walker) moving(n *html.Node, m *matcher) (found bool) {
	if w.sheet.toRight {
		w.sheet.each(n, func(list []ruleSel) {
			m.steps -= len(list) / 8
			for _, rs := range list {
				if !found && rs.r.toRight && !m.spent && m.matches(rs.s, n) {
					found = true
				}
			}
		})
	}
	if found {
		return true
	}
	if f := w.seen[n]; f != nil {
		return anyToRight(f.inline)
	}
	style, ok := attrOf(n, "style")
	if !ok || !m.pay(len(style)/64) {
		return false
	}
	return anyToRight(w.sheet.define(parseDecls(stripComments(style), nil)))
}

// stands is where the box c stands in a line with room left: 0 at the left side, 0.5 in the middle
// and 1 at the right side.
func (f *flow) stands(c *computed, tag string) float64 {
	left, right := c.own[pMarginLeft] == "auto", c.own[pMarginRight] == "auto"
	switch float := c.own[pFloat]; {
	case float == "right":
		return 1
	case float != "":
		return 0
	case layoutOf(tag, c.own[pDisplay]) == layoutBox: // such a margin is 0 in a line
		return f.boxes
	case left && right:
		return 0.5
	case left:
		return 1
	case c.sideways(tag), f.allBoxes:
		return f.boxes
	case f.rtl:
		return 1
	}
	return 0 // text-align is for what stands in a line
}

// spot is where a box stands in a flex box or a grid: at is as for stands, ahead is how much room
// what is before it takes, behind is the same for what is after it, and slack is how much less
// that can be. alone is true for the only box in a flex row. column is how wide the column of a grid
// is that it stands in, when that is not as wide as the grid.
type spot struct {
	at, ahead, behind, slack, column float64
	over                             float64 // how much wider the box was taken to be before it was put there
	alone                            bool
	shares                           bool // something can stand after it on its line, so it can start further to the left
}

// spotMap says where the boxes in a flex box or a grid stand, and how wide they are. With nil it
// says what holds for the boxes that are not in it.
type spotMap map[*html.Node]placed

type placed struct {
	spot
	fit
}

// endly works out c.atEnd, how wide box n is with its margins, when it stands at the right side or
// in the middle and something in it, or the box itself, can go to the right.
func (w *walker) endly(n *html.Node, c *computed, item bool, depth int) {
	f := &w.flow
	c.drifts, c.goesRight, c.floatLeft, c.floatRight = false, false, false, false
	c.atEnd, c.endsKnown, c.endSure, c.endMore, c.endFits, c.endIn, c.spot, c.spots = fit{}, false, false, 0, false, 0, spot{}, nil
	if !f.on || f.page || f.cut.right == infinite || c.own[pDisplay] == "contents" {
		return
	}
	if c.outOfFlow() {
		if c.auto(pLeft) && !c.auto(pRight) {
			c.goesRight = w.goesIn(n) || c.movesRight() > 0 || c.pad(pMarginRight) < 0 || c.opaque(pMarginRight) ||
				strings.ContainsAny(c.own[pMarginRight], "-(") || c.narrowNoWrap() || c.isSnug && !c.auto(pMaxWidth) ||
				c.rtl && c.indent < 0 || sizeWord(c.own[pWidth]) == "min-content"
		}
		return
	}
	if !c.boxed(n.Data) || layoutOf(n.Data, c.own[pDisplay]) == layoutCell ||
		!w.goesIn(n) && c.movesRight() == 0 && c.pad(pMarginRight) >= 0 && !c.narrowNoWrap() {
		return
	}
	in, goes := unfit, true
	if depth > 0 && (item || f.stack) {
		if !w.spare(depth, func() { in, goes = w.standsIn(n, c, depth) }) {
			in, goes, c.spot = unfit, true, spot{at: 1}
		}
	} else if c.spot.at = f.stands(c, n.Data); c.spot.at > 0 {
		if !w.spare(depth, func() { in = w.boxFit(n, c, depth) }) {
			in = unfit
		}
		// From right to left, what comes after the first box of a line stands to the left of it.
		first := f.rtl && !w.eitherSide(n, depth) && c.spot.at == 1 && f.line == 0 && f.x <= f.from() && w.styles[depth-1].boxed(n.Parent.Data)
		if !first && !c.floats() && layoutOf(n.Data, c.own[pDisplay]) == layoutBox && !w.spare(depth, func() { c.spot.shares = w.goesOn(n, depth) }) {
			c.spot.shares = true
		}
	}
	if goes && c.spot.at > 0 && w.eitherSide(n, depth) {
		c.spot.shares = true
	}
	if !goes || c.spot.at == 0 {
		return
	}
	if c.drifts = true; in.most < infinite && in.loss < infinite && !in.share {
		c.atEnd, c.endsKnown, c.drifts = in, true, false
		c.endSure = c.spot.column > 0
		if !c.endSure && !w.spare(depth, func() { c.endSure, c.endMore = w.roomSure(n, depth, c.spot.at) }) {
			c.endSure = false
		}
		if _, sized := c.size(pWidth); sized && in.low < in.least { // a table that what is in it makes wider
			c.endSure = false
		}
		c.drifts = !c.endSure // it stays where it is read
	}
}

// goesOn is true when something after box n can stand on the same line, or make that line shorter.
func (w *walker) goesOn(n *html.Node, depth int) bool {
	left := 32
	for ; depth > 0; depth-- {
		in := w.styles[depth-1]
		for s := n.NextSibling; s != nil; s = s.NextSibling {
			if left--; left < 0 || !w.m.pay(1) {
				return true
			}
			switch s.Type {
			case html.CommentNode:
				continue
			case html.ElementNode:
			default:
				if in.space == spaceNormal && strings.Trim(s.Data, cssSpaces) == "" {
					continue
				}
				return true
			}
			c, ok := w.styled(s, in)
			if !ok && !w.m.spent || ok && c.outOfFlow() {
				continue
			}
			return !ok || c.floats() || s.Data != "br" && (!c.boxed(s.Data) || layoutOf(s.Data, c.own[pDisplay]) == layoutBox)
		}
		if _, after := w.addedBoxes(n.Parent, in); after.present {
			return true
		}
		if in.boxed(n.Parent.Data) {
			return false
		}
		if px, known := in.sideOf(pMarginRight, pPadRight); !known || px != 0 {
			return true
		}
		n = n.Parent
	}
	return false
}

// holdsEnd is false when how near to a float the box c ends says where what has the given place at in it
// stands: see spot.
func (c *computed) holdsEnd(at float64) bool { return !c.floatRight && (!c.floatLeft || at == 1) }

// standsIn sets c.spot for box n, which is in a flex box or a grid, and says how wide it is. It is
// false for a box at the left side.
func (w *walker) standsIn(n *html.Node, c *computed, depth int) (fit, bool) {
	in := w.styles[depth-1]
	if n.Parent == nil || in.own[pDisplay] == "contents" || in.own[pOldBox] != "" || c.opaque(pMarginLeft) || c.opaque(pMarginRight) {
		return fit{}, false
	}
	if in.kids == kidsRow {
		if in.spots == nil {
			all := w.standRow(n.Parent, in, depth-1)
			in.spots = &all
		}
		at, ok := (*in.spots)[n]
		if !ok {
			at, ok = (*in.spots)[nil]
		}
		c.spot = at.spot
		return at.fit, ok && at.at > 0
	}
	self, all, known := c.own[pAlignSelf], in.own[pAlignItems], !in.flexWraps() && !in.opaque(pFlexDirection)
	if in.grid() {
		self, all = c.own[pJustifySelf], in.own[pJustifyItems]
		c.spot.at = pushOf(in.own[pJustify], in.rtl)
		var fills bool
		c.spot.column, fills = in.oneColumn()
		known = in.own[pGridColumns] == "" && in.own[pGridAreas] == "" && in.own[pGridFlow] == "" && in.own[pGridAuto] == "" && c.own[pPlace] == "" && c.spot.at == 0 &&
			(c.spot.column > 0 || fills)
	}
	if self == "" || self == "auto" {
		self = all
	}
	switch left, right := c.own[pMarginLeft] == "auto", c.own[pMarginRight] == "auto"; {
	case left && right:
		c.spot.at = max(c.spot.at, 0.5)
	case left:
		c.spot.at = 1
	case right:
	case stretches(self):
		if !c.auto(pWidth) && in.rtl {
			c.spot.at = 1
		}
	default:
		c.spot.at = max(c.spot.at, pushOf(self, in.rtl))
	}
	if c.spot.at == 0 || !known {
		return unfit, true
	}
	if f, ok := w.itemFit(n, c, in, depth-1, fitAll); ok {
		return f, true
	}
	return unfit, true
}

// oneColumn is how wide the only column of a grid is that stands at its left side, when the style
// gives a length. fills is true for a column that is as wide as the grid.
func (c *computed) oneColumn() (px float64, fills bool) {
	track := c.own[pGridTracks]
	switch {
	case track == "" || track == "auto":
		return 0, stretches(c.own[pJustify])
	case track == "1fr" || track == "100%" || strings.HasPrefix(track, "minmax(0"):
		return 0, true
	case c.rtl || strings.Contains(c.own[pJustify], "space-") && !strings.HasSuffix(c.own[pJustify], "space-between"),
		strings.ContainsAny(track, "(%") || asksWindow(track) || isOpaque(track) || c.fontUnknown || c.remUnknown || c.fontBy != (rates{}):
		return 0, false
	}
	if l, ok := evalLength(track, lenCtx{c.font, 0, c.rem, c.win}); ok && !l.unitless {
		return l.v, false
	}
	return 0, false
}

// standRow is where the boxes in the flex row n, which has the style c, stand. It leaves out what it
// does not know.
func (w *walker) standRow(n *html.Node, c *computed, depth int) spotMap {
	type one struct {
		n           *html.Node
		fit         fit
		left, right bool // these margins are auto
		grows       bool
	}
	var row []one
	reversed := strings.Contains(c.own[pFlexDirection], "row-reverse")
	before, after := w.addedBoxes(n, c)
	if before.unsure || before.part || before.said != "" || after.unsure || after.part || after.said != "" || after.first ||
		c.opaque(pFlexDirection) || c.opaque(pJustify) || c.opaque(pGapX) {
		return spotMap{}
	}
	if before.present {
		row = append(row, one{fit: exactly(before.w)})
	}
	several := true // where more than one box stands is known
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		switch ch.Type {
		case html.TextNode:
			if strings.Trim(ch.Data, cssSpaces) == "" {
				continue
			}
			l := lineFit{w: w}
			l.text(ch.Data, c)
			if l.end(); l.lost {
				l.all = unfit
			}
			row = append(row, one{fit: l.all})
		case html.ElementNode:
			in, ok := w.styled(ch, c)
			if !ok {
				if w.m.spent {
					return spotMap{}
				}
				continue
			}
			f, ok := w.itemFit(ch, &in, c, depth, fitAll)
			if !ok {
				f = unfit
			}
			grow, known := in.factor(pGrow, 0)
			several = several && known && (in.own[pOrder] == "" || in.own[pOrder] == "0") && !in.opaque(pMarginLeft) && !in.opaque(pMarginRight)
			row = append(row, one{ch, f, in.own[pMarginLeft] == "auto", in.own[pMarginRight] == "auto", grow != 0})
		}
	}
	if after.present {
		row = append(row, one{fit: exactly(after.w)})
	}
	if c.rtl != reversed {
		slices.Reverse(row)
	}
	for i := range row {
		row[i].fit.loss = max(row[i].fit.loss, row[i].fit.most-row[i].fit.low)
	}
	gap, autos, grown := c.gap(pGapX), 0.0, false
	sum := fit{most: gap * float64(max(0, len(row)-1))}
	for _, o := range row {
		sum = sum.beside(o.fit)
		sum.share = sum.share || o.fit.share
		for _, auto := range []bool{o.left, o.right} {
			if auto {
				autos++
			}
		}
	}
	at, justify := spotMap{}, c.own[pJustify]
	if len(row) > 1 && (!several || sum.most >= infinite || sum.loss >= infinite || sum.share) {
		if autos > 0 || pushOf(justify, c.rtl != reversed) > 0 || strings.HasPrefix(justify, "space-") {
			at[nil] = placed{spot{at: 1}, unfit}
		}
		return at
	}
	last := float64(len(row) - 1)
	var ahead, seen float64
	lessAfter := sum.loss
	for i, o := range row {
		if o.left {
			seen++
		}
		s := spot{ahead: ahead, behind: sum.most - ahead - o.fit.most, slack: lessAfter - o.fit.loss}
		switch i := float64(i); {
		case grown: // the boxes before it take the room that is left over
			s.at = 1
		case autos > 0:
			s.at = seen / autos
		case justify == "space-between":
			if last > 0 {
				s.at = i / last
			} else if c.rtl != reversed {
				s.at = 1
			}
		case justify == "space-around":
			s.at = (i + 0.5) / (last + 1)
		case justify == "space-evenly":
			s.at = (i + 1) / (last + 2)
		case reversed && (strings.Contains(justify, "left") || strings.Contains(justify, "right") || justify == "start" || justify == "end"):
			continue
		default:
			s.at = pushOf(justify, c.rtl != reversed)
		}
		if grown = grown || o.grows; o.n != nil && !o.grows {
			if len(row) == 1 {
				s.ahead, s.behind, s.slack, s.alone = 0, 0, 0, true
			}
			at[o.n] = placed{s, o.fit}
		}
		if o.right {
			seen++
		}
		ahead, lessAfter = ahead+o.fit.most+gap, lessAfter-o.fit.loss
	}
	return at
}

// canPut is true when putAtEnd can place the box c.
func (f *flow) canPut(c *computed) bool {
	return c.endsKnown && c.endSure && !f.page && (!f.endsNear || !strings.Contains(c.own[pWidth]+c.own[pMinWidth], "%"))
}

// putAtEnd is how far to the right a box goes that is as wide as c.atEnd says. It makes the room in
// the box as narrow as that.
func (f *flow) putAtEnd(c *computed, tag string) float64 {
	push := c.spot.at
	c.shareOf(tag, f.end-f.left)
	room := f.end - f.left - f.taken.right
	if c.spot.column > 0 {
		room = c.spot.column
	}
	px := min(c.atEnd.most, max(room, c.atEnd.least))
	others := c.spot.ahead + c.spot.behind
	if f.endsNear { // it is as wide as what is in it, and can be wider than that
		room = max(room, c.atEnd.most+others)
		px = c.atEnd.most
		f.drifts(max(0, f.cut.right-f.left-px)*push, infinite)
	}
	less := min(px, max(0, px-c.atEnd.low, c.atEnd.loss-(c.atEnd.most-px)))
	if others > 0 && others+c.atEnd.most > room { // the line can end before it
		f.drifts(max(0, room)*push, f.end-f.taken.right)
		return 0
	}
	around := c.pad(pMarginLeft) + c.pad(pMarginRight) + c.pad(pPadLeft) + c.pad(pPadRight)
	c.endIn, c.endFits = max(tinyPx, px-around), c.atEnd.most <= room
	if c.atEnd.pull > 0 { // the words in it can go past its side by that much
		f.drifts((less+c.spot.slack)*push+px+c.atEnd.pull, f.left+room+c.atEnd.pull)
		less, c.spot.slack = 0, 0
	}
	narrower := f.gives * (push - f.givesAt) // the box around it
	by := (less+c.spot.slack)*push - f.gives*min(push, f.givesAt)
	f.xBy[2].hi, f.slides, f.soft, f.gives, f.givesAt = f.xBy[2].hi+by, f.slides+by, f.soft+by, less, push
	f.fits = (f.fits || !f.hazy && !f.tight) && c.atEnd.most <= room && !c.atEnd.parted && (c.kids == kidsFlow || c.kids == kidsRow)
	put := max(0, f.left+(room-px-others)*push+c.spot.ahead+c.pad(pMarginLeft)-f.x)
	if f.taken.right > 0 || c.spot.shares {
		f.xBy[2].lo -= put // the room can be less than it is taken to be
	} else if narrower > 0 {
		f.xBy[2].lo -= min(put, narrower)
	}
	return put
}

// shareOf puts the widths that are a share of the room into c.atEnd.
func (c *computed) shareOf(tag string, room float64) {
	px := func(p prop) (float64, bool) {
		v, state := c.px(p, room)
		return c.boxOf(tag, v, c.padsIn(0)) + c.pad(pMarginLeft) + c.pad(pMarginRight), strings.Contains(c.own[p], "%") && state == lenKnown
	}
	if v, ok := px(pWidth); ok {
		c.atEnd = exactly(v)
	}
	if v, ok := px(pMinWidth); ok {
		c.atEnd.least, c.atEnd.most, c.atEnd.low = max(c.atEnd.least, v), max(c.atEnd.most, v), max(c.atEnd.low, v)
	}
}

// drifts is for a box that can start up to by further to the right and ends at most at stop.
func (f *flow) drifts(by, stop float64) {
	if f.drift == 0 {
		f.stop = stop
	}
	f.drift += by
}

// furthest is how far to the right the middle of a word at x can be, which is width wide, in a box
// that is placed by putAtEnd. mid is the same for a line that does not start at the left side. No
// word goes past the right side of the box, and the longest line ends there.
func (f *flow) furthest(x, width, mid float64, nowrap bool) float64 {
	own := f.gives * f.givesAt
	if f.push > 0 {
		return mid + max(0, f.slides-f.gives*min(f.push, f.givesAt)) + max(0, f.relX)
	}
	at := max(f.from()+(x-f.from()+width/2)*lowLetters, f.from()+f.flat-width/2-own) + max(own, f.slides)
	if end, stays := f.end, own; f.limit < infinite || !nowrap && !f.endsNear {
		if f.endsNear {
			end, stays = f.limit, f.limitBy
		}
		at = min(at, max(end, x+width)-width/2+max(0, f.slides-stays))
	}
	return at + max(0, f.relX)
}

// lowLetters is how many times wider a word is in the letters that lowest counts than in the flow.
const lowLetters = 1.3

// softPart is the part of f.soft that leaves words out. The rest only sets the warning: a browser
// seldom has letters as narrow as the narrowest that are counted here.
const softPart = 0.5

// bending is about the lines in a box that counts its place from a box that putAtEnd put: it can have
// less room than the line it is read on.
type bending struct {
	on, up       bool    // up is for a box that ends where it is put
	room         float64 // the least it can have
	top, y       float64 // where the first line in it is, and this one
	words, lines int     // how many words are read on this line, and how many more lines it can be
	before       int     // how many more lines the ones before it can be
}

// bendIn is for the box c, which counts from at.
func (f *flow) bendIn(c *computed, at *origin) {
	if c.nowrap || !c.auto(pWidth) && !strings.Contains(c.own[pWidth], "fit-content") {
		return
	}
	pads := c.pad(pMarginLeft) + c.pad(pMarginRight) + c.pad(pPadLeft) + c.pad(pPadRight)
	room := min(at.w, at.least) - pads
	for _, p := range []prop{pLeft, pRight} {
		if v, state := c.px(p, at.w); state == lenKnown {
			room -= v
		}
	}
	if at.put <= 0 && (at.less || !c.isSnug || !c.outOfFlow() || c.auto(pRight) || c.hugs.low-pads <= room) {
		return // all of it can be on one line
	}
	f.bend = bending{on: true, up: c.auto(pTop) && !c.auto(pBottom), room: room, top: f.y, y: f.y}
}

// bends is true when the word at y, or one before it, can be past the edge because there are more
// lines than are read.
func (f *flow) bends(y, h float64) bool {
	b := &f.bend
	if y != b.y {
		b.before, b.words, b.lines, b.y = b.before+b.lines, 0, 0, y
	}
	if b.words > 0 && f.flat > b.room {
		b.lines = max(b.lines, min(b.words, int(2*f.flat/max(b.room, 1))+1))
	}
	b.words++
	more := float64(b.before+b.lines) * h
	if b.up {
		return more > 0 && b.top+h/2-more < f.cut.top
	}
	return more > 0 && y+h/2+more > f.cut.bottom
}

// partOfLine is true for an element that is a part of its line.
func (c *computed) partOfLine(tag string) bool {
	return layoutOf(tag, c.own[pDisplay]) == layoutInline && !c.boxed(tag) && !c.outOfFlow() && !c.opaque(pMarginRight)
}

// onlyAcross is true for a flex column that puts the boxes in it to one side, and in no other way in
// another place than where they are read.
func (c *computed) onlyAcross() bool {
	if !c.flex() || !c.column() || c.flexWraps() || c.own[pAlignItems] == lastBaseline || c.own[pAlignItems] == opaqueValue {
		return false
	}
	of := *c
	of.own[pAlignItems] = ""
	return !of.moves()
}

// narrowNoWrap is true for a box with a width whose text does not wrap, so that the text can go past the
// right side of the box.
func (c *computed) narrowNoWrap() bool {
	return c.nowrap && !c.rtl && (!c.auto(pWidth) || c.own[pMaxWidth] != "")
}

// eitherSide is true when the text around the box is read from right to left, but it is not sure
// that it goes that way. The box can then stand at the left side.
func (w *walker) eitherSide(n *html.Node, depth int) bool {
	if !w.flow.rtl || depth == 0 {
		return false
	}
	// The block around it says where its lines start, and an element in the line does not.
	for left := 32; depth > 0 && left > 0; depth, left = depth-1, left-1 {
		in := w.styles[depth-1]
		if in.facing.own != rightToLeft || in.sheet == nil || in.sheet.reorders {
			return true
		}
		if n = n.Parent; n == nil || in.boxed(n.Data) && in.own[pDisplay] != "contents" {
			return false
		}
	}
	return true
}
