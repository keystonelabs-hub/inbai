// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"

	"golang.org/x/net/html"
)

// A box can be wider than it is taken to be here: when its width is not known, and when a word or
// a box in it does not fit. Then its lines are longer, and what is taken to start a line stands
// at the end of the one before. computed.longer is how much longer they can be.

// lengthen works that out from the styles of the element, which is wide px wide, and was px
// before its least width.
func (c *computed) lengthen(was, wide float64) {
	switch _, set := c.size(pWidth); {
	case c.opaque(pWidth):
		c.longer = infinite
	case set:
		c.longer = 0
	}
	if v, state := c.px(pMaxWidth, c.room); state == lenKnown && !strings.Contains(c.own[pMaxWidth], "%") {
		pads := c.pad(pPadLeft) + c.pad(pPadRight)
		if c.own[pBoxSizing] == "border-box" {
			pads = 0
		}
		c.longer = min(c.longer, max(0, v+pads-was))
	}
	if wide > was {
		c.longer = max(0, c.longer-(wide-was))
	}
	if c.opaque(pMinWidth) || sizeWord(c.own[pMinWidth]) == "max-content" {
		c.longer = infinite
	}
	if c.own[pColumns] != "" && c.own[pColumns] != oneColumn || c.vertical {
		c.longer = 0 // see thin
	}
}

// lengthens adds what is in n, which has the style c, to c.longer. A box that is as wide as what is
// in it is no less wide than its longest word, and so are the columns of a table.
func (w *walker) lengthens(n *html.Node, c *computed, item bool, depth int) {
	f := &w.flow
	if !f.on || f.page || f.cut.right == infinite || c.nowrap || c.longer == infinite || !c.boxed(n.Data) {
		return
	}
	part := partOf(n.Data, c.own[pDisplay])
	least := 0.0
	switch part {
	case partRows, partRow, partCaption:
		return
	case partTable:
		if n.Data == "table" { // its cells see to themselves
			return
		}
	case partCell:
		if table, at := w.tableOf(n, depth); table != nil && at < depth {
			c.longer = 0
			if w.spare(at, func() { least = w.columnLeast(n, c, table, at) }) {
				c.longer = max(0, least-c.wide)
				c.spreads = strings.HasSuffix(c.own[pWidth], "%") && w.styles[at].auto(pWidth)
			}
			return
		}
	default:
		if in := w.styles[max(0, depth-1)]; !item && depth > 0 && in != nil && in.grid() && !in.manyColumns() && !c.outOfFlow() {
			if t := tracksOf(in, 0); len(t) > 0 && !t[0].holds && !t[0].words {
				return // its width does not go by what is in it
			}
			if at := depth - 1; w.spare(at, func() { least = w.fitIn(n.Parent, in, at).least }) && least < infinite {
				least -= c.pad(pMarginLeft) + c.pad(pMarginRight) + c.pad(pPadLeft) + c.pad(pPadRight)
				c.longer = max(c.longer, least-c.wide)
			}
			return
		}
		switch {
		case item && c.scrollBox():
			return
		case item, c.floats(), c.outOfFlow(), layoutOf(n.Data, c.own[pDisplay]) == layoutBox, sizeWord(c.own[pWidth]) == "fit-content", sizeWord(c.own[pWidth]) == "max-content":
		default:
			return
		}
	}
	if _, state := c.px(pWidth, c.room); state != lenNone && part == partNone && !item {
		return
	}
	if v, state := c.px(pMaxWidth, c.room); state == lenKnown && v <= c.wide {
		return
	}
	if w.spare(depth, func() { least = w.fitIn(n, c, depth).least }) && least > c.wide && least < infinite {
		c.longer = max(c.longer, least-c.wide)
	}
}

// columnLeast is how wide the text in cell n is at least by the words in its columns.
func (w *walker) columnLeast(n *html.Node, c *computed, table *html.Node, at int) (px float64) {
	in := w.styles[at]
	if in == nil {
		return 0
	}
	if _, state := in.px(pWidth, 0); state == lenKnown && in.own[pTableLayout] == "fixed" {
		return 0
	}
	from, ok := w.cells(table).places[n]
	if !ok {
		return 0
	}
	read := func() {
		key := fitKey{table, in.wide, fitColumns, w.sizes.bare}
		list, ok := w.sizes.tracks[key]
		if !ok {
			w.tableFit(table, in, at)
			if list = w.sizes.tracks[key]; list == nil {
				w.sizes.tracks[key] = []track{}
			}
		}
		px = 0
		if to := from + w.span(n, "colspan"); to <= len(list) {
			for _, t := range list[from:to] {
				px += t.high
			}
		}
	}
	if read(); px >= infinite {
		w.sizes.bare = true
		read()
		w.sizes.bare = false
	}
	room, _ := w.cellRoom(n, c)
	return px - c.pad(pPadLeft) - c.pad(pPadRight) - room
}

// ran is where the text has come to on lines that are longer than they are taken to be, for some of
// the lengths they can have.
type ran struct {
	flat float64 // flow.flat after the last word
	at   [8]float64
}

// partEnd is where a line can end in a word in every browser, after a sign such as the one before the
// last part of a long address.
func partEnd(word string) int {
	for i := 1; i+1 < len(word); i++ {
		next := word[i+1]
		letter, digit := next|0x20 >= 'a' && next|0x20 <= 'z', next >= '0' && next <= '9'
		if word[i] == '?' && (letter || digit) || word[i] == '-' && word[i-1] != '-' && letter {
			return i + 1
		}
	}
	return len(word)
}

// overLine is true when a word that is px wide, or wide in the widest letters, the last one of the
// line so far, can stand past the right edge once the line is as long as it can be. It is asked for
// each word.
func (f *flow) overLine(c *computed, word string, px, wide float64) bool {
	if f.longer <= 0 || c.nowrap {
		return false
	}
	from, edge := f.from(), f.cut.right+edgeRoom
	least, most := max(f.width, edge-from), f.width+f.longer
	if from+most <= edge {
		return false
	}
	if f.longer == infinite {
		return from+f.flat > edge
	}
	more, over, thin := max(0, f.flat-f.ran.flat), false, 1.0
	if wide > 0 {
		thin = min(1, px/wide)
	}
	f.ran.flat = f.flat
	for word != "" {
		part, end := wide, partEnd(word)
		if end < len(word) {
			part = min(wide, c.oneLine(word[:end], 0, 0))
			more -= wide - part
		}
		for i := range f.ran.at {
			at := &f.ran.at[i]
			if *at > 0 && *at+more > least+(most-least)*float64(i)/float64(len(f.ran.at)-1) {
				*at = 0
			}
			*at += more
			over = over || from+*at-part*(1-thin/2) > edge
		}
		word, wide = word[end:], wide-part
		more = wide
	}
	return over && from+f.flat > edge
}

// widthUnknown is true for a box when it is not known how wide it is with its margins.
func (c *computed) widthUnknown() bool {
	for _, p := range []prop{pWidth, pMinWidth, pMarginLeft, pMarginRight, pPadLeft, pPadRight} {
		if c.opaque(p) {
			return true
		}
	}
	return false
}

// leastInner is how wide the box is at least by its min-width, without its padding.
func (c *computed) leastInner() float64 {
	least, state := c.px(pMinWidth, c.room)
	if state != lenKnown {
		return 0
	}
	if c.own[pBoxSizing] == "border-box" {
		least -= c.pad(pPadLeft) + c.pad(pPadRight)
	}
	return max(0, least)
}
