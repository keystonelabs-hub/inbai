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
		c.longer, c.oneLiner = infinite, false
	case set:
		c.longer, c.oneLiner = 0, false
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
		c.longer, c.oneLiner = infinite, false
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
	least, limit := 0.0, false
	switch part {
	case partRows, partRow, partCaption:
		return
	case partTable:
		if limit = item && c.auto(pWidth) && c.auto(pBasis) && c.keepsWidth(w.styles[max(0, depth-1)], item); n.Data == "table" && !limit { // its cells see to themselves
			return
		}
	case partCell:
		if table, at := w.tableOf(n, depth); table != nil && at < depth {
			around, wide := c.longer, w.styles[at].own[pWidth]
			c.longer = 0
			if _, state := c.px(pWidth, c.room); state == lenNone && (wide == "" || wide == "auto" || strings.HasSuffix(wide, "%")) {
				defer func() { c.longer = max(c.longer, around) }()
			}
			if w.spare(at, func() { least = w.columnLeast(n, c, table, at) }) {
				c.longer = max(0, least-c.wide)
				c.spreads = strings.HasSuffix(c.own[pWidth], "%") && w.styles[at].auto(pWidth)
			}
			return
		}
	default:
		in := w.styles[max(0, depth-1)]
		if limit = depth > 0 && c.keepsWidth(in, item); !limit && !item && depth > 0 && in != nil && in.grid() && !in.manyColumns() && !c.outOfFlow() {
			if t := tracksOf(in, 0, false); len(t) > 0 && !t[0].holds && !t[0].words {
				return // its width does not go by what is in it
			}
			if at := depth - 1; w.spare(at, func() { least = w.fitIn(n.Parent, in, at).least }) && least < infinite {
				least -= c.pad(pMarginLeft) + c.pad(pMarginRight) + c.pad(pPadLeft) + c.pad(pPadRight)
				c.longer = max(c.longer, least-c.wide)
			}
			return
		}
		switch {
		case limit:
		case item && c.scrollBox():
			return
		case item, c.floats(), c.outOfFlow(), layoutOf(n.Data, c.own[pDisplay]) == layoutBox, sizeWord(c.own[pWidth]) == "fit-content":
		default:
			return
		}
	}
	if _, state := c.px(pWidth, c.room); state != lenNone && part == partNone && !item {
		return
	}
	most := infinite
	if v, state := c.px(pMaxWidth, c.room); state == lenKnown {
		if v <= c.wide {
			return
		}
		most = v
	}
	if !w.spare(depth, func() {
		in := w.fitIn(n, c, depth)
		if least = in.least; limit {
			least = min(in.most, most)
		}
	}) || least <= c.wide {
		return
	}
	switch {
	case limit && most == infinite:
		c.longer, c.oneLiner = infinite, true
	case least < infinite:
		c.longer = max(c.longer, least-c.wide)
	}
}

// over is how much wider than the row n, with the style c, the boxes in it are together, when that
// goes out at the left side too. In a row that wraps it is that for the box ch in it alone.
func (w *walker) over(n *html.Node, c *computed, ch *html.Node, depth int) (px float64) {
	if f := &w.flow; !f.on || f.page || f.cut.right == infinite || c.kids != kidsRow || c.push() <= 0 {
		return 0
	}
	if !w.spare(depth, func() {
		if c.flexWraps() {
			px, _ = w.firm(ch, c, depth)
		} else {
			px = w.firmIn(n, c, depth)
		}
	}) {
		return 0
	}
	return max(0, px-c.wide)
}

// firmIn is how wide the boxes in the row n are together when each is as narrow as it gets.
func (w *walker) firmIn(n *html.Node, c *computed, depth int) (sum float64) {
	key := fitKey{n, c.wide, fitFirm, w.sizes.bare}
	if f, ok := w.sizes.fits[key]; ok {
		return f.least
	}
	items := 0
	before, after := w.addedBoxes(n, c)
	for _, b := range []addedBox{before, after} {
		if b.unsure || b.part {
			sum += unknownPx
		} else if b.present {
			sum += b.w
			items++
		}
	}
	for ch := n.FirstChild; ch != nil && !w.m.spent; ch = ch.NextSibling {
		if px, there := w.firm(ch, c, depth); there {
			sum += px
			items++
		}
	}
	sum += c.gap(pGapX) * float64(max(0, items-1))
	w.keep(key, fit{least: sum})
	return sum
}

// firm is how wide ch, a box or a text in a row with the style c, is at least there, with its
// margins. there is false when it takes up no room.
func (w *walker) firm(ch *html.Node, c *computed, depth int) (px float64, there bool) {
	if ch.Type == html.TextNode {
		if strings.Trim(ch.Data, cssSpaces) == "" {
			return 0, false
		}
		l := lineFit{w: w}
		l.text(ch.Data, c)
		if l.end(); l.lost {
			return 0, true
		}
		return l.all.least, true
	}
	if ch.Type != html.ElementNode {
		return 0, false
	}
	in := w.takeStyle()
	defer w.dropStyle()
	if !w.styledInto(ch, c, in) {
		return 0, false
	}
	// length is what a style says, for a room that is known.
	pads := in.padsIn(c.wide)
	length := func(p prop) (float64, bool) {
		v, state := in.px(p, c.wide)
		return in.boxOf(ch.Data, v, pads), state == lenKnown && in.own[p] != ""
	}
	sides := in.margin(pMarginLeft, ch.Data) + in.margin(pMarginRight, ch.Data)
	wide, set := length(pWidth)
	least, most := pads, wide
	if isPicture(ch) || ch.Data == "table" || !set {
		f := w.boxFit(ch, in, depth+1)
		if least, most = f.least-sides, max(f.most-sides, wide); f.least >= infinite {
			least = pads
		}
	} else if f := w.fitIn(ch, in, depth+1); f.least < infinite {
		least = min(f.least+pads, wide)
	}
	if v, ok := length(pBasis); ok {
		most = v
	}
	if in.scrollBox() || !in.auto(pMinWidth) {
		least = pads
	}
	if by, known := in.factor(pShrink, 1); !known || by < 1 {
		least = max(least, min(most, unknownPx))
	}
	if v, ok := length(pMaxWidth); ok {
		least = min(least, v)
	}
	if v, ok := length(pMinWidth); ok {
		least = max(least, v)
	}
	return max(0, least+sides), true
}

// keepsWidth is true for a box in in that is as wide as what is in it is on one line, also when there
// is less room: by its style, or as an item of a flex row that gets no narrower, or by its column.
func (c *computed) keepsWidth(in *computed, item bool) bool {
	switch {
	case sizeWord(c.own[pWidth]) == "max-content":
		return true
	case in == nil:
		return false
	case item && in.kids == kidsRow:
		by, known := c.factor(pShrink, 1)
		return !known || by < 1
	}
	return in.grid() && sizeWord(in.own[pGridTracks]) == "max-content" && !c.outOfFlow()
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
	switch {
	case f.oneLiner && f.longer == infinite:
		// The word starts before the edge, or, when it is short, its middle is close to it.
		return from+f.flat-wide+px/2 > f.cut.right+min(edgeRoom, px/2)-1
	case f.longer == infinite:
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
