// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"strings"

	"golang.org/x/net/html"
)

// This file finds the line that a box stands on in a flex row that wraps. A box that does not fit
// beside the ones before it goes to the next line as a whole.
//
// How wide a box is can be unsure, as its text can be in a font that is not known here. So the
// row is filled two times: with each box as narrow as it can be in the widest room, and with each
// as wide as it can be in the narrowest. A box is on no earlier line than the first says, and on
// no later one than the second. It is read where the first says, and the place of the second is
// how much further down it can be.

// wrapped is a flex row that wraps while the boxes in it are read.
type wrapped struct {
	boxes map[*html.Node]lineSpan
	line  int     // the line that is read now when the boxes are narrow
	top   float64 // where it starts
	topBy rates
	from  float64 // where the first line starts
	last  struct {
		line      int     // the same when they are wide
		top, high float64 // where that line starts, and how high it is
	}
	was   *wasLine // what was on the line before the box that is read now
	extra float64  // how much further down that box can be

	gapUnsure bool // the room between the lines is a part of a height that is not known
}

// wasLine is how high what stands on a line is.
type wasLine struct{ line, low float64 }

// lineSpan is where a box in such a row can stand.
type lineSpan struct {
	first, last int     // the lines it can be on
	low         float64 // how wide it is at least
	ahead       float64 // how wide what stands before it on its line can be
	starts      bool    // it can be the first one on its line
	unsure      bool    // the line of it, or of one before it that can be on the same line, is not known
}

// wrapSlack is how much more than the room the boxes on a line can take: parts of a px.
const wrapSlack = 0.05

// lineUp says on which lines the boxes in the row n can stand. It is nil when n is no row that
// wraps. before is how wide what a style adds before them is, or below 0 when that is not known.
func (w *walker) lineUp(n *html.Node, c *computed, alts []computed, depth int, before float64) *wrapped {
	if !w.flow.on || c.kids != kidsRow {
		return nil
	}
	may := c.flexWraps()
	for i := range alts {
		may = may || alts[i].flexWraps()
	}
	if !may {
		return nil
	}
	sure := c.flexWraps() && c.own[pFlexWrap] != opaqueValue && len(alts) == 0 && c.own[pFlexDirection] != opaqueValue
	type item struct {
		n        *html.Node
		low, top float64
		broken   bool // there is a line break in it
	}
	var items []item
	tight := 0.0 // how wide the widest table is when it is as narrow as it gets
	if before != 0 {
		if before < 0 {
			items = append(items, item{top: infinite})
		} else {
			items = append(items, item{low: before, top: before})
		}
	}
	known := w.widths(depth, func() {
		inText := false
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			switch {
			case ch.Type == html.TextNode && (inText || strings.Trim(ch.Data, cssSpaces) != ""):
				l := lineFit{w: w}
				if l.text(ch.Data, c); l.lost {
					l.all = unfit
				}
				l.end()
				if inText { // it goes on after a line break or a comment
					was := &items[len(items)-1]
					was.low, was.top = max(was.low, l.all.low), was.top+l.all.most
				} else {
					items = append(items, item{n: ch, low: l.all.low, top: l.all.most})
				}
				inText = true
			case ch.Type == html.ElementNode && ch.Data == "br" && inText:
				items[len(items)-1].broken = true
			case ch.Type != html.ElementNode:
			default:
				in, own, hide := w.style(ch, c, nil)
				if in.own[pDisplay] == "none" || in.outOfFlow() || w.gone[ch] {
					continue
				}
				inText = ch.Data == "br"
				it := item{n: ch, top: infinite, broken: inText}
				if !inText && len(own) == 0 && !hide && in.maybe == nil && in.own[pDisplay] != "contents" {
					it.low, it.top = w.itemWide(ch, &in, c, depth)
					if ch.Data == "table" {
						px, _ := w.firm(ch, c, depth)
						tight = max(tight, px)
					}
				}
				items = append(items, it)
			}
		}
	})
	if tight > c.wide+wrapSlack { // how far the lines of such a table go is not followed
		return nil
	}
	r := &wrapped{boxes: make(map[*html.Node]lineSpan, len(items)), top: w.flow.y, topBy: w.flow.yBy, from: w.flow.y}
	r.last.top = r.top
	r.gapUnsure = strings.Contains(c.own[pGapY], "%") && c.maxH >= infinite
	gap := c.gap(pGapX)
	wide, slim := c.wide+max(0, c.holds)+wrapSlack, min(c.slim, c.wide)+wrapSlack
	if w.flow.guess {
		slim = 0
	}
	if c.wideUnsure || c.opaque(pWidth) || c.opaque(pMinWidth) {
		wide, slim = infinite, 0
	}
	var lines [2]int
	var used [2]float64
	var some [2]bool
	prev, late, ahead, unsure := 0, 0, 0.0, false
	for i, it := range items {
		if !known {
			it.low, it.top = 0, infinite
		}
		for k, px := range [2]float64{it.low, it.top} {
			room := wide
			if k == 1 {
				room = slim
			}
			if some[k] && used[k]+gap+px > room {
				lines[k]++
				used[k], some[k] = 0, false
			}
			if some[k] {
				used[k] += gap
			}
			used[k] += px
			some[k] = true
		}
		s := lineSpan{first: lines[0], last: lines[1], low: it.low, starts: i == 0 || lines[1] > prev}
		if !sure {
			s.first = 0
		}
		if i > 0 && s.first > late { // nothing before it can be on its line
			ahead, unsure = 0, false
		}
		if unsure = unsure || s.first != s.last; i > 0 {
			s.ahead = ahead
		}
		s.unsure = unsure
		unsure = unsure || it.broken
		ahead += it.top + gap
		prev, late = s.first, s.last
		r.boxes[it.n] = s
	}
	return r
}

// itemWide is how wide the box ch with the style in can be in the row c when nothing makes it
// narrower or wider to fill a line.
func (w *walker) itemWide(ch *html.Node, in, c *computed, depth int) (low, high float64) {
	pads, margins := 0.0, 0.0
	for _, p := range []prop{pPadLeft, pPadRight} {
		v, state := in.px(p, c.wide)
		if state == lenOpaque {
			return 0, infinite
		}
		pads += v + in.rim(p)
	}
	for _, p := range []prop{pMarginLeft, pMarginRight} {
		v, state := in.px(p, c.wide)
		if state == lenOpaque {
			return 0, infinite
		}
		margins += v
	}
	length := func(p prop) (float64, bool) {
		v, state := in.px(p, c.wide)
		return in.boxOf(ch.Data, v, pads), state == lenKnown && in.own[p] != ""
	}
	v, known := length(pBasis)
	basis := known
	if !known && sizeWord(in.own[pBasis]) == "" && in.own[pBasis] != "content" {
		v, known = length(pWidth)
	}
	if known && !basis && partOf(ch.Data, in.own[pDisplay]) != partTable {
		low, high = v, v
	} else {
		f, ok := w.itemFit(ch, in, c, depth, fitAll)
		if !ok {
			f = unfit
		}
		low, high = max(pads, f.low-margins), max(pads, f.most-margins)
		if known { // but it is no narrower than the longest word in it
			low, high = v, max(v, f.least-margins)
			if in.scrollBox() || !in.auto(pMinWidth) {
				high = v
			}
		}
	}
	if most, ok := length(pMaxWidth); ok {
		low, high = min(low, most), min(high, most)
	}
	if least, ok := length(pMinWidth); ok {
		low, high = max(low, least), max(high, least)
	} else if !in.auto(pMinWidth) {
		high = infinite
	}
	return max(0, low+margins), max(0, high+margins)
}

// lineBox goes to the line that the box n stands on, before it is read.
func (f *flow) lineBox(r *wrapped, n *html.Node, c *computed) {
	if r == nil {
		return
	}
	s, ok := r.boxes[n]
	if !ok {
		return
	}
	if s.first > r.line {
		f.newline()
		f.y, f.yBy = f.y+f.gapY, f.yBy.plus(f.gapYBy)
		f.low, f.later = f.y, false
		r.line, r.top, r.topBy = s.first, f.y, f.yBy
	}
	if f.y > r.top { // the one before it has more lines
		end := max(f.low, f.y+f.line)
		f.newline()
		f.y, f.yBy, f.low = r.top, r.topBy, end
	}
	if s.last > r.last.line {
		r.last.top, r.last.high, r.last.line = r.last.top+r.last.high+f.gapY, 0, s.last
	}
	if n.Type == html.TextNode && s.last > 0 && c.indent != 0 { // each text starts a block of its own
		f.x, f.xBy = f.x+min(c.indent, 0), f.xBy.plus(c.indentBy).plus(rates{2: {0, math.Abs(c.indent)}})
	}
	r.was = &wasLine{f.line, f.low}
	if n.Type == html.ElementNode {
		f.line, f.low = 0, min(f.low, f.y)
	}
	r.extra = min(unknownPx, max(0, r.last.top-r.top)+f.spareLines(r))
	if r.gapUnsure && s.last > 0 { // it can also be lower than the end of the boxes around it
		r.extra = unknownPx
		f.xBy[2].hi += unknownPx
	}
	f.yBy[2].hi += r.extra
	if s.unsure {
		// The boxes before it on the line can have moved it as well.
		by := f.xBy.since(f.leftBy)[2]
		if s.starts {
			f.xBy[2].lo -= max(0, f.x-f.left+by.lo)
		}
		if end := f.left + f.width; f.cut.right < end {
			f.xBy[2].hi += max(0, min(f.left+s.ahead, end-s.low)-f.x-by.hi)
		}
	}
}

// spareLines is how much further down than where the one before it ends a line can start, in a row
// that is higher than its lines.
func (f *flow) spareLines(r *wrapped) float64 {
	free := f.rowTall - (r.last.top - r.from)
	if f.rowTall <= 0 || free <= 0 {
		return 0
	}
	k, part, v := float64(r.last.line), 0.0, f.rowContent
	switch {
	case v == "" || v == "normal" || strings.Contains(v, "stretch"):
		part = k / (k + 1)
	case strings.Contains(v, "between"):
		part = min(k, 1)
	case strings.Contains(v, "around"), strings.Contains(v, "evenly"):
		part = (k + 1) / (k + 2)
	default:
		part = alignFactor(v)
	}
	return free * part
}

// boxRead notes how high the box n is, which has just been read.
func (f *flow) boxRead(r *wrapped, n *html.Node, c *computed) {
	if r == nil {
		return
	}
	high := max(f.y+f.line, f.low) - r.top
	if r.was == nil && n.Type != html.TextNode && n.Data != "br" {
		return
	}
	if n.Type == html.TextNode && f.y == r.top {
		high = min(high, c.lineHeight())
	}
	if !math.IsInf(high, 0) {
		r.last.high = max(r.last.high, high)
	}
	if r.was == nil {
		return
	}
	f.yBy[2].hi -= r.extra
	if n.Type == html.ElementNode {
		f.line, f.low = max(f.line, r.was.line), max(f.low, r.was.low)
	}
	r.was, r.extra = nil, 0
}

// linesEnd goes to the end of the row, which can be as far down as its last line can end.
func (f *flow) linesEnd(r *wrapped) {
	if r == nil {
		return
	}
	if more := r.last.top + r.last.high - max(f.y+f.line, f.low); more > 0 {
		f.lineBy[2].hi += more
	}
}
