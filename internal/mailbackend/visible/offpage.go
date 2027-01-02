// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// This file finds the text that a position puts above the page, or before its left side. Nobody
// can scroll to that. A message with a box that is placed on the page is read one more time for
// it. In that reading no box cuts anything off, and only the edge of the page counts. What is
// found is then left out of the text on top of all that is left out without it, so the page
// never makes a message show more than it does without this.
//
// A message with a box that counts from the right side of another box is read in that way as a
// whole: see flow.whole. There the left side of the page counts for such a box too.

// corner says what the offsets of an element count from.
type corner struct {
	page   bool // the page, for an absolute box
	window bool // the window, for a fixed one
	left   bool // the page cannot be scrolled to what is before its left side
}

// opens is true for a box that is placed on the page or in the window.
func (c *computed) opens() bool {
	switch c.own[pPosition] {
	case "absolute":
		return c.corner.page && (!c.auto(pTop) || !c.auto(pLeft))
	case "fixed":
		return c.corner.window && (!c.auto(pTop) || !c.auto(pLeft))
	}
	return false
}

// endsAt is true for a box with a place that depends on how wide the box is that it counts from:
// one that is placed from the right side, or with a margin that is a share of the width.
func (c *computed) endsAt() bool {
	return c.own[pPosition] == "absolute" && (c.auto(pLeft) && !c.auto(pRight) || strings.Contains(c.own[pMarginLeft], "%"))
}

// uncut is the style without what it cuts off.
func (c *computed) uncut() {
	c.clipH, c.clipW, c.clipHBy, c.clipWBy = infinite, infinite, rates{}, rates{}
	c.shut, c.trim, c.strip, c.cutsTop, c.cutsLeft = shutNone, nil, nil, false, false
}

// onPage puts a box where its offsets say on the page or in the window. Nobody can scroll to what
// is above it or before its left side. Where the box has no such offset, it stands where the flow
// has it, and how far that is from the corner is not known.
func (f *flow) onPage(c *computed, tag string, at *origin) {
	f.cut, f.cutBy = at.cut, at.cutBy
	f.stand(c, tag, at)
	win := c.win
	if win == nil {
		win = &desktopWindow
	}
	if v, state := c.px(pTop, win.h); state == lenKnown {
		f.y, f.yBy = at.y+v, at.yBy.plus(c.rateIn(pTop, rates{1: {1, 1}}, false))
		f.cutBy.top = nearer(c.win, f.cut.top, f.cutBy.top, at.y, at.yBy, rates{}, false)
		f.cut.top = max(f.cut.top, at.y)
	}
	if v, state := c.px(pLeft, win.w); state == lenKnown {
		f.x, f.xBy = at.x+v, at.xBy.plus(c.rateIn(pLeft, rates{{1, 1}}, false))
		if at.left && win.w >= screenWidth { // on a phone, a wide box can start before it: that is not a way to hide text
			f.cutBy.left = nearer(c.win, f.cut.left, f.cutBy.left, at.x, at.xBy, rates{}, false)
			f.cut.left = max(f.cut.left, at.x)
		}
	}
}

// known is r without what is not known of it.
func (r rates) known() rates {
	if r[2].lo < -knownPx || r[2].hi > knownPx {
		r[2] = rate{}
	}
	return r
}

// part is a part of a text node, from one byte to another. For an image it is empty.
type part struct{ from, to int }

// offPage is what stands outside the page, in the order in which it is read.
type offPage map[*html.Node][]part

// join adds what more has to p, and returns whether that changed p. The parts of a text stay in
// order and apart. The lists in p are not changed, only replaced, so a reading can go on with one.
func (p offPage) join(more offPage) (grew bool) {
	for n, parts := range more {
		had, ok := p[n]
		if !ok {
			p[n], grew = parts, true
			continue
		}
		all := make([]part, 0, len(had)+len(parts))
		for len(had) > 0 || len(parts) > 0 {
			from := &had
			if len(had) == 0 || len(parts) > 0 && parts[0].from < had[0].from {
				from = &parts
			}
			next := (*from)[0]
			*from = (*from)[1:]
			if last := len(all) - 1; last >= 0 && next.from <= all[last].to {
				all[last].to = max(all[last].to, next.to)
			} else {
				all = append(all, next)
			}
		}
		if !slices.Equal(all, p[n]) {
			p[n], grew = all, true
		}
	}
	return grew
}

// find is flow.text's emit for the reading that looks for what is outside the page.
func (w *walker) find(n *html.Node) func(string, bool) {
	at := 0
	return func(s string, shown bool) {
		if !shown && visibleText(s) {
			w.cuts++
			w.off[n] = append(w.off[n], part{at, at + len(s)})
		}
		at += len(s)
	}
}

// without is emit without the parts that are outside the page.
func without(off []part, emit func(string, bool)) func(string, bool) {
	at := 0
	return func(s string, shown bool) {
		for s != "" {
			for len(off) > 0 && off[0].to <= at {
				off = off[1:]
			}
			end, in := at+len(s), true
			if len(off) > 0 && off[0].from <= at {
				end, in = min(end, off[0].to), false
			} else if len(off) > 0 {
				end = min(end, off[0].from)
			}
			emit(s[:end-at], shown && in)
			s, at = s[end-at:], end
		}
	}
}

// allOff is for a box of which some is outside the page, and it is not known what.
func (w *walker) allOff(n *html.Node) {
	for t := range n.Descendants() {
		if !w.m.pay(1) {
			return
		}
		if t.Type == html.TextNode && visibleText(t.Data) {
			w.cuts++
			w.off[t] = []part{{0, len(t.Data)}}
		}
	}
}
