// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// This file says how wide a box without a width of its own is beside others, in a flex row or
// in a row of a table. A browser makes it as wide as the text in it, and then narrower until
// the row fits, but never narrower than the longest word in it. So its text wraps in the room
// that is left beside the others.
//
// That room is used only when a browser is sure to make the box that narrow: when all the
// others in the row have a known width, nothing in the row has more than one style or a value
// that is not known, and what is in the box can wrap in that room in the narrowest window
// too. In most other cases the box is taken to be as wide as the row. When it is a border, a
// margin or an aspect-ratio in the box that makes it wider than that room, no text in it is
// sure to be shown.

// inRow is the box in a row that gets the room beside the others, and that room. When shares
// is non-empty, a non-wrapping flex row shares room across multiple items (including anonymous
// text items).
type inRow struct {
	n          *html.Node // nil when there is no such box
	wide, slim float64    // as computed.wide and computed.slim
	wideBy     rates
	firm       bool // the others keep their width
	unsure     bool // the box is wider than the room, and how wide is not known
	shares     map[*html.Node]flexShare
	after      *html.Node // the box after the first one that is as wide as its words in a full row
	more       float64    // how much further along that box can start
}

// flexShare holds the solved inner content width of one item in a flex row.
type flexShare struct {
	wide, slim float64
	isText     bool
}

// lookup returns the solved share for direct flex child n, if any.
func (r *inRow) lookup(n *html.Node) (flexShare, bool) {
	s, ok := r.shares[n]
	return s, ok
}

// lineSlack is how much wider each box can be than its lengths say: a thin border on each
// side.
const lineSlack = 2 * thinBorder

// looseSlack is the part of its width that a box that is as wide as its words can be wider by.
const looseSlack = 0.05

// rowSteps is the work done to find the room of such boxes in a message, in steps. When there is
// no more left, the boxes after that are taken to be as wide as the row.
const rowSteps = maxSteps / 10

// farOff is how far off the place of a row can be, in px, before a box in it is taken to be as
// wide as the row. The text in such a box can have more or less lines than it is taken to have,
// and with knownPx reached nothing below it is kept.
const farOff = knownPx / 2

// give makes the box n as wide as its room.
func (r *inRow) give(n *html.Node, c *computed) {
	if r.n == n {
		if !r.unsure {
			c.wide, c.slim, c.wideBy = r.wide, r.slim, r.wideBy
		}
		return
	}
	if s, ok := r.lookup(n); ok {
		c.wide, c.slim, c.wideBy = s.wide, s.slim, rates{}
	}
}

// roomInRow finds the box in the row n that gets the room beside the others. c and alts are
// the styles of n, and what is in it starts at the place in w.flow.
func (w *walker) roomInRow(n *html.Node, c *computed, alts []computed, depth int) (r inRow) {
	f, cells := &w.flow, partOf(n.Data, c.own[pDisplay]) == partRow
	switch wrap := c.own[pFlexWrap]; {
	case len(alts) > 0 || c.vague || c.maybe != nil || c.odd || f.shared || len(f.floats) > 0 || w.sheet.widens:
		return r
	case cells && (c.own[pDisplay] != "" || !severalCells(n)), w.m.rows <= 0:
		return r
	case f.yBy[2].lo < -farOff || f.yBy[2].hi > farOff:
		return r
	case strings.Contains(wrap, "wrap") && !strings.Contains(wrap, "nowrap"), wrap == opaqueValue,
		c.own[pFlexDirection] == opaqueValue, c.own[pContain] != "", c.own[pContentVisibility] != "":
		return r
	case !f.holdsRow(c) || !w.alone(n) || c.onLine():
		return r
	}
	was := *w
	w.m.steps, w.doubt = w.m.rows, false
	defer func() {
		was.m.rows = w.m.steps
		*w = was
	}()

	left := share{px: c.wide, slim: c.slim, part: 1}
	firm, boxes := true, 0
	var box *html.Node
	in := w.takeStyle()
	defer w.dropStyle()
	own := w.takeStyle()
	defer w.dropStyle()
	fallback := func() inRow {
		if !cells && c.wide > 0 && c.slim == c.wide && !c.wideBy.unknown() {
			return w.shareFlexRow(n, c, depth)
		}
		return inRow{}
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == html.TextNode && strings.Trim(ch.Data, cssSpaces) != "" {
			return fallback() // it stands in a box of its own
		}
		if ch.Type != html.ElementNode {
			continue
		}
		state := w.plainInto(ch, c, in)
		switch {
		case state == boxOdd && in.widened(ch):
			return inRow{n: ch, unsure: true}
		case state == boxOdd || cells && !w.plainCell(ch, in):
			return inRow{}
		case state == boxNone || in.outOfFlow():
			continue
		case in.onLine():
			return inRow{}
		}
		boxes++
		framed := in.unsized(ch) && w.frames(ch, in, depth+1)
		grow, _ := in.factor(pGrow, 0)
		switch shrink, _ := in.factor(pShrink, 1); {
		case in.unsized(ch):
			if box != nil || !in.free() || !cells && !in.fills(grow) {
				return fallback()
			}
			box = ch
			in, own = own, in
		case !cells && grow != 0 || !left.take(in, ch, c):
			return fallback()
		case cells || framed:
			// What is in a cell can make it wider than its width.
			words := inBlock{w: w, fits: in.wide + 3*lineSlack}
			if in.wide <= 0 || !words.read(ch, in, depth+1) || !words.end() {
				return inRow{}
			}
		case shrink != 0:
			firm = false
		}
	}
	if box == nil {
		return fallback()
	}
	if cells {
		between, ok := w.betweenCells(n, boxes)
		if !ok {
			return inRow{}
		}
		left.px, left.slim = left.px-between, left.slim-between
	} else if boxes > 1 && (c.opaque(pGapX) || !left.length(c, pGapX, c, float64(boxes-1))) {
		return inRow{}
	}
	if !left.pads(own, c) || own.nowrap {
		return inRow{}
	}
	r = inRow{n: box, wide: left.px, slim: min(left.slim, left.px), wideBy: c.wideBy.times(left.part, left.part).minus(left.rest), firm: firm}
	words := inBlock{w: w, fits: r.slim - 2*pageMargin - float64(boxes)*lineSlack}
	switch {
	case r.slim > 0 && words.read(box, own, depth+1) && words.end() && !w.sheet.widens:
		return r
	case words.wider:
		return inRow{n: box, unsure: true}
	case r.slim <= 0:
		return fallback()
	}
	return inRow{}
}

// shareFlexRow resolves widths for a non-wrapping flex row whose items share the row room
// (including anonymous text items). Each item is grown or shrunk per CSS flex rules, shrinking
// proportionally to base width times flex-shrink and never below its min width. Returns an empty
// inRow when any item's size or share is uncertain or would still overflow the row.
func (w *walker) shareFlexRow(n *html.Node, c *computed, depth int) inRow {
	if c.opaque(pGapX) || strings.Contains(c.own[pGapX], "%") || w.sheet.widens {
		return inRow{}
	}
	gapX := c.gap(pGapX)
	type item struct {
		n        *html.Node
		isText   bool
		loose    bool    // as wide as what is in it, and no less wide in a full row
		words    float64 // inner width of what is in it on one line
		grow     float64
		shrink   float64
		base     float64 // inner flex base size
		minW     float64 // inner minimum content width (or explicit min-width)
		maxW     float64 // inner max-width (infinite if unset)
		padX     float64 // padding + border
		marginX  float64
		size     float64 // solved outer size (excluding margin)
		want     float64 // the same without a min-width and a max-width
		frozen   bool
		minOuter float64
		maxOuter float64
		tight    float64 // for a table that is wider than its width says, that width
	}
	var items []item
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == html.TextNode {
			if strings.Trim(ch.Data, cssSpaces) == "" {
				continue
			}
			minW, maxW, ok := w.measureText(ch.Data, c)
			if !ok {
				return inRow{}
			}
			items = append(items, item{
				n:        ch,
				isText:   true,
				grow:     0,
				shrink:   1,
				base:     maxW,
				words:    maxW,
				minW:     minW,
				maxW:     infinite,
				minOuter: minW,
				maxOuter: infinite,
			})
			continue
		}
		if ch.Type != html.ElementNode {
			continue
		}
		in, state := w.plain(ch, c)
		switch {
		case state == boxNone || in.outOfFlow():
			continue
		case state != boxPlain || in.onLine() || in.nowrap || in.indent > 0 || !in.stays() || in.widened(ch):
			return inRow{}
		}
		if in.opaque(pWidth) || in.opaque(pBasis) || in.opaque(pMinWidth) || in.opaque(pMaxWidth) {
			return inRow{}
		}
		grow, ok1 := in.factor(pGrow, 0)
		shrink, ok2 := in.factor(pShrink, 1)
		if !ok1 || !ok2 || grow < 0 || shrink < 0 {
			return inRow{}
		}
		var padX, marginX float64
		for _, p := range []prop{pPadLeft, pPadRight} {
			v := in.own[p]
			if strings.Contains(v, "%") {
				return inRow{}
			}
			px, st := in.px(p, c.wide)
			if st == lenOpaque || px < 0 {
				return inRow{}
			}
			padX += px + in.rim(p)
		}
		for _, p := range []prop{pMarginLeft, pMarginRight} {
			v := in.own[p]
			if v == "" || v == "auto" {
				continue
			}
			if strings.Contains(v, "%") {
				return inRow{}
			}
			px, st := in.px(p, c.wide)
			if st == lenOpaque {
				return inRow{}
			}
			marginX += px
		}
		m := itemMeasurer{w: w}
		if !m.read(ch, &in, depth+1) {
			return inRow{}
		}
		m.endLine()
		minW, maxW := m.minW, m.maxW
		base, loose := maxW, shrink == 0
		tight := 0.0
		basisRaw := in.own[pBasis]
		if basisRaw == "" || basisRaw == "auto" || basisRaw == "content" {
			basisRaw = in.own[pWidth]
			if basisRaw == "" {
				if attr, ok := attrOf(ch, "width"); ok {
					basisRaw, _ = dimension(attr)
				}
			}
		}
		if basisRaw != "" && basisRaw != "auto" && basisRaw != "content" {
			var px float64
			var st lenState
			if in.own[pBasis] != "" && in.own[pBasis] != "auto" && in.own[pBasis] != "content" {
				px, st = in.px(pBasis, c.wide)
			} else {
				px, st = in.px(pWidth, c.wide)
			}
			if st == lenNone && ch.Data == "img" { // its width is only in the attribute
				l, known := evalLength(basisRaw, lenCtx{in.font, c.wide, in.rem, in.win})
				if px = l.v; known {
					st = lenKnown
				}
			}
			if st != lenKnown || px < 0 {
				return inRow{}
			}
			base, loose = px, false
			if in.own[pBoxSizing] == "border-box" {
				base = max(0, base-padX)
			}
		}
		if in.own[pMinWidth] != "" && in.own[pMinWidth] != "auto" {
			px, st := in.px(pMinWidth, c.wide)
			if st != lenKnown || px < 0 {
				return inRow{}
			}
			if in.own[pBoxSizing] == "border-box" {
				px = max(0, px-padX)
			}
			minW = px
		} else {
			minW = min(minW, maxW)
			if px, st := in.px(pWidth, c.wide); !in.auto(pWidth) && st == lenKnown { // nor less wide than its width says
				if in.own[pBoxSizing] == "border-box" {
					px -= padX
				}
				minW = min(minW, max(0, px))
			}
			if in.cuts() {
				minW = 0
			}
			if ch.Data == "img" { // it is not made less wide than it says
				minW = base
			}
		}
		limitW := infinite
		if in.own[pMaxWidth] != "" && in.own[pMaxWidth] != "none" {
			px, st := in.px(pMaxWidth, c.wide)
			if st != lenKnown || px < 0 {
				return inRow{}
			}
			if in.own[pBoxSizing] == "border-box" {
				px = max(0, px-padX)
			}
			limitW = px
		}
		if in.auto(pMinWidth) {
			minW = min(minW, limitW)
		}
		if ch.Data == "img" {
			minW, base = min(minW, limitW), min(base, limitW)
		}
		if ch.Data == "table" { // it has room for its columns, whatever its width says
			least := infinite
			if !w.spare(depth, func() { least = w.boxFit(ch, &in, depth+1).least }) || least >= infinite {
				return inRow{}
			}
			minW = max(minW, least-marginX-padX)
			if set := min(base, limitW); set < minW { // its columns can be as narrow as its width says
				tight = max(1, set)
			}
			base, limitW = max(base, minW), max(limitW, minW)
		}
		items = append(items, item{
			n:        ch,
			loose:    loose,
			words:    m.maxW,
			grow:     grow,
			shrink:   shrink,
			base:     base,
			minW:     minW,
			maxW:     limitW,
			padX:     padX,
			marginX:  marginX,
			minOuter: minW + padX,
			maxOuter: limitW + padX,
			tight:    tight,
		})
	}
	if len(items) < 2 {
		return inRow{}
	}
	avail := c.wide - gapX*float64(len(items)-1)
	if avail <= 0 {
		return inRow{}
	}
	least := 0.0 // how wide they are before they share what is left, or what is too much
	for i := range items {
		it := &items[i]
		it.size = max(min(it.base+it.padX, it.maxOuter), it.minOuter)
		least += it.size + it.marginX
	}
	growing := least < avail
	for i := range items {
		it := &items[i]
		if growing {
			it.frozen = it.grow == 0 || it.base+it.padX > it.size
		} else {
			it.frozen = it.shrink == 0 || it.base+it.padX < it.size
		}
	}
	// Each box gets its part. When that is too much or too little for some of them, these get what
	// they can have, and the others share again.
	for first := math.NaN(); ; {
		if !w.m.pay(len(items) / 16) {
			return inRow{}
		}
		left, all, parts := avail, 0.0, 0.0
		for i := range items {
			it := &items[i]
			if left -= it.marginX; it.frozen {
				left -= it.size
				continue
			}
			left -= it.base + it.padX
			if growing {
				all, parts = all+it.grow, parts+it.grow
			} else {
				all, parts = all+it.shrink, parts+it.shrink*it.base
			}
		}
		if parts <= 0 {
			break
		}
		if math.IsNaN(first) {
			first = left
		}
		if some := first * all; all < 1 && math.Abs(some) < math.Abs(left) {
			left = some // they do not take all of it
		}
		if growing {
			left = max(0, left)
		} else {
			left = min(0, left)
		}
		off := 0.0
		for i := range items {
			it := &items[i]
			if it.frozen {
				continue
			}
			part := it.grow
			if !growing {
				part = it.shrink * it.base
			}
			it.want = it.base + it.padX + left*part/parts
			it.size = max(min(it.want, it.maxOuter), it.minOuter)
			off += it.size - it.want
		}
		again := false
		for i := range items {
			it := &items[i]
			if !it.frozen && it.size != it.want && (off > 0 == (it.size > it.want) || off == 0) {
				it.frozen, again = true, true
			}
		}
		if !again {
			break
		}
	}
	total := 0.0
	for i := range items {
		total += items[i].size + items[i].marginX
	}
	full := total > avail+edgeRoom
	shares := make(map[*html.Node]flexShare, len(items))
	// How wide the words of a loose box are is not known well enough to say where the boxes after
	// it stand. These get no share, and the one after the first of them can start further along.
	first, last := len(items), -1
	for i, it := range items {
		if full && it.loose {
			first, last = min(first, i), i
		}
	}
	more, r := 0.0, inRow{firm: true}
	for i, it := range items {
		if i <= first && !it.loose {
			more += max(0, min(max(it.base, it.words)+it.padX, c.wide)-it.size)
		}
		if i == first+1 {
			r.after, r.more = it.n, more+items[first].size*looseSlack
		}
		if i > last && last >= 0 || full && it.loose {
			continue
		}
		inner := max(0, it.size-it.padX)
		slim := inner
		if it.tight > 0 {
			slim = min(slim, it.tight)
		}
		shares[it.n] = flexShare{wide: inner, slim: slim, isText: it.isText}
	}
	r.shares = shares
	return r
}

// measureText returns conservative (minW, maxW) content widths for plain text s.
func (w *walker) measureText(s string, c *computed) (minW, maxW float64, ok bool) {
	m := itemMeasurer{w: w}
	if !m.text(s, c) {
		return 0, 0, false
	}
	m.endLine()
	return m.minW, m.maxW, true
}

// itemMeasurer estimates the min-content and max-content widths of a flex item.
type itemMeasurer struct {
	w    *walker
	minW float64
	maxW float64
	line float64
	word float64
	pads float64
}

func (m *itemMeasurer) endWord() {
	m.minW = max(m.minW, m.pads+m.word)
	m.word = 0
}

func (m *itemMeasurer) endLine() {
	m.endWord()
	m.maxW = max(m.maxW, m.pads+m.line)
	m.line = 0
}

func (m *itemMeasurer) read(n *html.Node, c *computed, depth int) bool {
	before, after := m.w.addedBoxes(n, c)
	if depth > maxDepth || !m.added(before) {
		return false
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		switch ch.Type {
		case html.TextNode:
			if !m.w.m.pay(len(ch.Data)/16) || !m.text(ch.Data, c) {
				return false
			}
		case html.ElementNode:
			in, state := m.w.plain(ch, c)
			if state == boxNone {
				continue
			}
			if state != boxPlain || in.outOfFlow() {
				if in.outOfFlow() {
					continue
				}
				return false
			}
			if ch.Data == "br" {
				m.endLine()
				continue
			}
			if ch.Data == "img" {
				wide, known := in.size(pWidth)
				if !known {
					if v, ok := attrOf(ch, "width"); ok {
						d, _ := dimension(v)
						l, ok2 := evalLength(d, lenCtx{})
						if ok2 && l.v >= 0 {
							wide, known = l.v, true
						}
					}
				}
				if !known {
					return false
				}
				var side float64
				for _, p := range []prop{pPadLeft, pPadRight, pMarginLeft, pMarginRight} {
					v, st := in.px(p, 0)
					if st == lenOpaque || v < 0 || strings.Contains(in.own[p], "%") {
						return false
					}
					side += v + in.rim(p)
				}
				m.word += wide + side
				m.line += wide + side
				continue
			}
			var side float64
			for _, p := range []prop{pPadLeft, pPadRight, pMarginLeft, pMarginRight} {
				v, st := in.px(p, 0)
				if st == lenOpaque || v < 0 || strings.Contains(in.own[p], "%") {
					return false
				}
				side += v + in.rim(p)
			}
			if wpx, ok := in.size(pWidth); ok {
				wpx += side
				kind := layoutOf(ch.Data, in.own[pDisplay])
				if kind != layoutInline && kind != layoutBox {
					m.endLine()
					m.minW = max(m.minW, m.pads+wpx)
					m.maxW = max(m.maxW, m.pads+wpx)
				} else {
					m.word += wpx
					m.line += wpx
				}
				continue
			}
			kind := layoutOf(ch.Data, in.own[pDisplay])
			if kind != layoutInline && kind != layoutBox {
				m.endLine()
			}
			prevPads := m.pads
			m.pads += side
			ok := m.read(ch, &in, depth+1)
			if kind != layoutInline && kind != layoutBox {
				m.endLine()
			}
			m.pads = prevPads
			if !ok {
				return false
			}
		}
	}
	return m.added(after)
}

// added adds a box from ::before or ::after, and is false when its size is not known.
func (m *itemMeasurer) added(ab addedBox) bool {
	switch {
	case !ab.present:
	case ab.unsure || ab.part || ab.said != "":
		return false
	case ab.block:
		m.endLine()
		m.minW, m.maxW = max(m.minW, m.pads+ab.w), max(m.maxW, m.pads+ab.w)
	default:
		m.word, m.line = m.word+ab.w, m.line+ab.w
	}
	return true
}

func (m *itemMeasurer) text(s string, c *computed) bool {
	if c.typeface.wide {
		return false
	}
	extra, ws, set, prev, sign := max(0, c.spacing), max(0, c.wordSpace), c.fonts(), rune(0), false
	for _, r := range s {
		after := sign
		sign = false
		if r < 0x80 && cssSpace(byte(r)) {
			if prev = 0; !c.nowrap && c.space != spacePre {
				m.endWord()
				if m.line > 0 {
					var sp float64
					if set != 0 {
						var e extent
						if _, known := c.widths(" ", 0, false, set, &e); known > 0 {
							sp = e.most() + ws
						} else {
							sp = 0.28*c.font + ws
						}
					} else {
						sp = 0.62*c.font + ws
					}
					m.line += sp
				}
				continue
			}
			r = ' '
		}
		if set != 0 {
			var e extent
			if _, known := c.widths(string(r), prev, false, set, &e); known > 0 {
				adv := e.most() - min(0, c.spacing)
				m.word += adv
				m.line += adv
				prev = r
				continue
			}
		}
		if prev = 0; r == 0xFE0F && after {
			continue
		}
		most, ok := widest(r, m.w.sheet.capitals)
		if !ok {
			return false
		}
		add := extra
		if r == ' ' || r == 0xA0 {
			add += ws
		}
		adv := most*c.font + add
		m.word += adv
		m.line += adv
		sign = most == signWidth
	}
	return true
}

// frames is true when there is only a picture with a known width in the box n without a width,
// and gives c, the style of n, that width.
func (w *walker) frames(n *html.Node, c *computed, depth int) bool {
	parent := *c
	for ; depth <= maxDepth; depth++ {
		var only *html.Node
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			switch {
			case ch.Type == html.CommentNode, ch.Type == html.TextNode && strings.Trim(ch.Data, cssSpaces) == "":
			case only != nil || ch.Type != html.ElementNode:
				return false
			default:
				only = ch
			}
		}
		if only == nil {
			return false
		}
		in, state := w.plain(only, &parent)
		if state != boxPlain || in.outOfFlow() || in.own[pMinWidth] != "" || in.own[pMaxWidth] != "" {
			return false
		}
		if only.Data == "img" {
			width := in.own[pWidth]
			if v, set := attrOf(only, "width"); set && width == "" {
				width, _ = dimension(v)
			}
			in.own[pWidth] = width
			v, known := in.size(pWidth)
			if !known || v <= 0 {
				return false
			}
			side, still := 0.0, !strings.ContainsAny(width, "(v")
			for _, p := range []prop{pPadLeft, pPadRight, pMarginLeft, pMarginRight} {
				if strings.Contains(in.own[p], "%") {
					return false
				}
				side += in.pad(p)
				still = still && in.rate(p, false) == rates{}
			}
			if side != 0 {
				if !still || in.own[pBoxSizing] == "border-box" {
					return false
				}
				width = strconv.FormatFloat(v+side, 'f', -1, 64) + "px"
			}
			c.own[pWidth] = width
			return true
		}
		if in.own[pWidth] != "" {
			return false
		}
		n, parent = only, in
	}
	return false
}

// shares is true when how wide the box c at p is can depend on what is beside it or in it.
// For the cells of a table see walker.alone.
func (p *place) shares(c *computed, tag string) bool {
	part := partOf(tag, c.own[pDisplay])
	if part == partCell && (tag == "td" || tag == "th") {
		return c.floats()
	}
	for _, v := range []prop{pWidth, pMinWidth, pMaxWidth} {
		if _, state := c.px(v, 0); state != lenKnown && c.own[v] != "" && c.own[v] != "auto" && c.own[v] != "none" {
			return true
		}
	}
	return p.side || c.outOfFlow() || c.grid() || part != partNone && !tableTags[tag]
}

// alone is true when no table around the row n can be made wider by something else in it.
func (w *walker) alone(n *html.Node) bool {
	other := func(n *html.Node, next func(*html.Node) *html.Node) bool {
		for n = next(n); n != nil; n = next(n) {
			if n.Type == html.ElementNode || n.Type == html.TextNode && strings.Trim(n.Data, cssSpaces) != "" {
				return true
			}
		}
		return false
	}
	alone := true
	for ; n != nil && n != w.flow.root; n = n.Parent {
		if n.Data == "table" && !alone {
			return false
		}
		alone = alone && !other(n, func(n *html.Node) *html.Node { return n.PrevSibling }) &&
			!other(n, func(n *html.Node) *html.Node { return n.NextSibling })
	}
	return true
}

// severalCells is true when there is more than one element in the row n. In most messages the
// tables around the text have only one cell in a row, and that is as wide as the row.
func severalCells(n *html.Node) bool {
	count := 0
	for ch := n.FirstChild; ch != nil && count < 2; ch = ch.NextSibling {
		if ch.Type == html.ElementNode {
			count++
		}
	}
	return count > 1
}

// plainCell is true for a cell in one row and one column that a style does not make something
// else.
func (w *walker) plainCell(n *html.Node, c *computed) bool {
	_, nowrap := attrOf(n, "nowrap")
	return (n.Data == "td" || n.Data == "th") && !nowrap && c.rise != riseBaseline && c.own[pDisplay] == "" && !c.outOfFlow() &&
		w.span(n, "colspan") == 1 && w.span(n, "rowspan") == 1 && !strings.Contains(c.own[pWidth], "(") &&
		(!strings.Contains(c.own[pWidth], "%") || c.pad(pPadLeft)+c.pad(pPadRight) == 0)
}

// betweenCells is how much room there is between the cells of the table n, or the one around
// it, in a row with that many of them, and what is in them.
// ok is false when that is more than a browser takes for a table that does not say it.
func (w *walker) betweenCells(n *html.Node, cells int) (px float64, ok bool) {
	t := w.table(n)
	if t == nil {
		return 0, false
	}
	ok = true
	size := func(h sizeHint, usual float64) float64 {
		ok = ok && (!h.set || !h.unknown && h.px >= 0)
		return h.or(usual)
	}
	px = size(t.spacing, 2)*float64(cells+1) + size(t.padding, 1)*float64(2*cells) + size(t.border, 0)
	return px, ok
}

// holdsRow is true when the row c lies inside the edges that cut off what is to the side of
// it, in every window.
func (f *flow) holdsRow(c *computed) bool {
	if f.cut.right >= infinite || f.cut.left > f.left+knownPx {
		return false
	}
	room := f.cut.right - f.left - c.wide
	by := f.cutBy.right.at.plus(f.cutBy.right.size).minus(f.leftBy.plus(c.wideBy))
	return room > -knownPx && c.win.dip(by) <= room+edgeRoom
}

// share is what is left of the width of a row.
type share struct {
	px, slim float64
	part     float64 // the part of the row that is left when only the percentages are taken
	rest     rates   // how fast the other lengths that are taken move
}

// length takes the length of p of in, times the number of them, from what is left. row is
// what a percentage is a part of. It is false for a length below 0 or not known.
func (s *share) length(in *computed, p prop, row *computed, times float64) bool {
	v := in.own[p]
	s.line(in, p, times)
	if v == "" || v == "auto" || v == "normal" {
		return true
	}
	px, state := in.px(p, row.wide)
	if state != lenKnown || px < 0 {
		return false
	}
	thin := px
	if strings.Contains(v, "%") {
		if thin, state = in.px(p, row.slim); state != lenKnown || strings.Contains(v, "(") {
			return false
		}
		part, _ := in.px(p, 1)
		s.part -= part * times
	} else {
		s.rest = s.rest.plus(in.rateIn(p, rates{}, true).times(times, times))
	}
	s.px, s.slim = s.px-px*times, s.slim-thin*times
	return true
}

// line takes the border beside the padding p.
func (s *share) line(in *computed, p prop, times float64) {
	if px := in.rim(p) * times; px != 0 {
		s.px, s.slim, s.rest = s.px-px, s.slim-px, s.rest.plus(in.rimBy(p).times(times, times))
	}
}

// pads takes the paddings and the margins to the side of a box.
func (s *share) pads(in, row *computed) bool {
	for _, p := range []prop{pPadLeft, pPadRight, pMarginLeft, pMarginRight} {
		if !s.length(in, p, row, 1) {
			return false
		}
	}
	return true
}

// take takes a box with a width.
func (s *share) take(in *computed, n *html.Node, row *computed) bool {
	if in.own[pWidth] == "" {
		v, _ := attrOf(n, "width")
		in.own[pWidth], _ = dimension(v)
	}
	switch basis := in.own[pBasis]; {
	case basis != "" && basis != "auto" && basis != in.own[pWidth]:
		return false
	case in.opaque(pWidth) || in.opaque(pMinWidth) || in.opaque(pMaxWidth) || !s.pads(in, row):
		return false
	}
	for _, p := range []prop{pPadLeft, pPadRight} {
		if strings.Contains(in.own[p], "%") {
			return false
		}
	}
	if _, state := in.px(pWidth, row.wide); state != lenKnown {
		return false
	}
	in.wide, in.wideBy, in.slim = row.wide, row.wideBy, row.slim
	in.own[pMarginLeft], in.own[pMarginRight], in.own[pDisplay] = "", "", "block"
	in.measure("div", false)
	s.px, s.slim, s.rest = s.px-in.wide, s.slim-in.wide, s.rest.plus(in.wideBy)
	return true
}

// unsized is true for a box in a row that has no width of its own.
func (c *computed) unsized(n *html.Node) bool {
	return n.Data != "img" && (c.own[pWidth] == "" || c.own[pWidth] == "auto")
}

// widened is true for a box that can get its width from its height and an aspect-ratio. In a
// cell of a table an aspect-ratio has no effect.
func (c *computed) widened(n *html.Node) bool {
	shape, sure := c.shape()
	return (shape != 0 || !sure) && c.unsized(n) && n.Data != "td" && n.Data != "th" &&
		c.own[pHeight]+c.own[pMinHeight]+c.own[pMaxHeight] != ""
}

// fills is true for a box without a width that takes the room it can get, down to that of the
// longest word in it. grow is its flex-grow.
func (c *computed) fills(grow float64) bool {
	if shrink, ok := c.factor(pShrink, 1); !ok || shrink < 1 {
		return false
	}
	switch c.own[pBasis] {
	case "", "auto", "content":
	case "0", "0px", "0%":
		if grow < 1 {
			return false
		}
	default:
		return false
	}
	return true
}

// free is true for a box that nothing keeps from being as wide as its room.
func (c *computed) free() bool {
	return c.own[pMinWidth] == "" && c.own[pMaxWidth] == "" && c.stays()
}

// stays is true for a box that nothing moves, and whose width comes from what is in it.
func (c *computed) stays() bool {
	for _, p := range []prop{pContain, pContentVisibility, pColumns, pLeft, pRight, pTransform, pTransformMoz, pTranslate} {
		if c.own[p] != "" {
			return false
		}
	}
	return true
}

// onLine is true for a box in a row, or a row, that can put its first line beside the last one
// of another box, or beside the lower end of a picture.
func (c *computed) onLine() bool {
	for _, p := range []prop{pAlignItems, pAlignSelf} {
		if v := c.own[p]; v == opaqueValue || strings.Contains(v, "baseline") {
			return true
		}
	}
	return false
}

// factor reads flex-grow or flex-shrink. initial is its value when it is not set.
func (c *computed) factor(p prop, initial float64) (v float64, ok bool) {
	if c.own[p] == "" {
		return initial, true
	}
	l, ok := evalLength(c.own[p], lenCtx{})
	if !ok {
		return -1, false // not known
	}
	return l.v, true
}

type boxState uint8

const (
	boxPlain boxState = iota
	boxNone           // it is not there
	boxOdd            // how wide it is can depend on something that is not looked at here
)

// plain works out the style of n for this file.
func (w *walker) plain(n *html.Node, parent *computed) (c computed, state boxState) {
	state = w.plainInto(n, parent, &c)
	return c, state
}

func (w *walker) plainInto(n *html.Node, parent, dst *computed) boxState {
	if w.m.spent || !w.m.read(n) {
		*dst = computed{}
		return boxOdd
	}
	_, hidden := attrOf(n, "hidden")
	_, popover := attrOf(n, "popover")
	skip := n.Namespace == "" && skipTags[n.Data]
	if n.Namespace != "" || !skip && (dropTags[n.Data] || hidden || popover || w.gone[n]) {
		*dst = computed{}
		return boxOdd
	}
	alts, _ := w.styleInto(n, parent, nil, dst)
	odd := dst.odd
	if n.Data == "img" || n.Data == "br" || skip { // these are not among the plain ones
		odd = dst.oddly() || dst.own[pZoom] != "" || dst.rtl
	}
	if len(alts) > 0 || dst.vague || dst.maybe != nil || odd {
		return boxOdd
	}
	switch dst.own[pDisplay] {
	case "none":
		return boxNone
	case "", "block", "inline", "inline-block":
	default:
		return boxOdd
	}
	if skip || dst.floats() || dst.opaque(pLeft) || dst.opaque(pRight) || dst.own[pFloat] == opaqueValue || dst.own[pPosition] == opaqueValue {
		return boxOdd
	}
	return boxPlain
}

// inBlock adds up how wide the longest thing in a box is that no line can end in. Where that
// is not sure, it is taken as wider than it can be.
type inBlock struct {
	w    *walker
	fits float64 // the room there is
	most float64 // the longest one before this one
	run  float64 // the one being read
	pads float64 // the paddings of the boxes around it

	// wider is true when the box did not fit because of a border, a margin or an aspect-ratio.
	wider bool
}

// end ends the one being read, and is false when it does not fit.
func (b *inBlock) end() bool {
	b.most, b.run = max(b.most, b.pads+b.run), 0
	return b.most <= b.fits
}

// read reads what is in n, which has the style c. It is false when that does not fit, or when
// how wide it is is not known.
func (b *inBlock) read(n *html.Node, c *computed, depth int) bool {
	if before, after := b.w.addedBoxes(n, c); depth > maxDepth || before.present || after.present {
		return false
	}
	in := b.w.takeStyle()
	defer b.w.dropStyle()
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		switch ch.Type {
		case html.TextNode:
			if !b.w.m.pay(len(ch.Data)/16) || !b.text(ch.Data, c) {
				return false
			}
		case html.ElementNode:
			state := b.w.plainInto(ch, c, in)
			if state == boxNone {
				continue
			}
			if state == boxOdd {
				b.wider = b.wider || in.widened(ch)
				return false
			}
			if !b.box(ch, in, depth) {
				return false
			}
		}
	}
	return true
}

// box reads an element in the box.
func (b *inBlock) box(n *html.Node, c *computed, depth int) bool {
	if n.Data == "br" {
		return b.end()
	}
	if c.outOfFlow() {
		return true // out-of-flow descendants do not widen their cell
	}
	if n.Data == "q" || c.own[pPosition] != "" && c.own[pPosition] != "static" && c.own[pPosition] != "relative" {
		return false
	}
	if c.own[pMinWidth] != "" || !c.stays() {
		return false
	}
	var side [2]float64
	for i, p := range []prop{pPadLeft, pMarginLeft, pPadRight, pMarginRight} {
		v, state := c.px(p, 0)
		if state == lenOpaque || v < 0 || strings.Contains(c.own[p], "%") {
			return false
		}
		side[i/2] += v + c.rim(p)
	}
	pads := lineSlack + side[0] + side[1]
	switch partOf(n.Data, c.own[pDisplay]) {
	case partTable: // only one with a single column
		b.w.inColumns(n, false, nil)
		between, ok := b.w.betweenCells(n, 1)
		if !ok || b.w.columns > 1 {
			return false
		}
		pads += between
	case partCell:
		if !b.w.plainCell(n, c) {
			return false
		}
	}
	if c.own[pWidth] == "" {
		v, _ := attrOf(n, "width")
		c.own[pWidth], _ = dimension(v)
	}
	wide, known := c.size(pWidth)
	if v := c.own[pWidth]; !known && (n.Data == "img" || v != "" && v != "auto" && v != "100%") {
		return false
	}
	if n.Data == "img" {
		b.run += wide + pads
		b.wider = b.wider || wide <= b.fits && wide+pads > b.fits+lineSlack
		return true
	}
	kind := layoutOf(n.Data, c.own[pDisplay])
	if kind == layoutInline {
		b.run += side[0] + lineSlack
		if !b.read(n, c, depth+1) {
			return false
		}
		b.run += side[1]
		return true
	}
	in := inBlock{w: b.w, fits: b.fits, most: wide + pads, pads: pads}
	if kind != layoutBox && !b.end() || !in.read(n, c, depth+1) || !in.end() {
		b.wider = b.wider || in.wider
		return false
	}
	b.run += in.most
	return kind == layoutBox || b.end()
}

// text reads text in the box. A letter of a font in the table is as wide as in the widest of
// the fonts the text can be in.
func (b *inBlock) text(s string, c *computed) bool {
	if c.typeface.wide {
		return false
	}
	extra, ws, set, prev, sign := max(0, c.spacing), max(0, c.wordSpace), c.fonts(), rune(0), false
	for _, r := range s {
		after := sign // a sign that is counted as wide as a picture of it
		if sign = false; r < 0x80 && cssSpace(byte(r)) {
			if prev = 0; !c.nowrap && c.space != spacePre {
				if !b.end() {
					return false
				}
				continue
			}
			r = ' '
		}
		if set != 0 {
			var e extent
			if _, known := c.widths(string(r), prev, false, set, &e); known > 0 {
				if prev == 0 {
					b.run += 1.0 / 64 // a browser rounds a word up
				}
				b.run, prev = b.run+e.most()-min(0, c.spacing), r
				continue
			}
		}
		if prev = 0; r == 0xFE0F && after {
			continue // it asks for the sign as a picture
		}
		most, ok := widest(r, b.w.sheet.capitals)
		if !ok {
			return false
		}
		add := extra
		if r == ' ' || r == 0xA0 {
			add += ws
		}
		b.run, sign = b.run+most*c.font+add, most == signWidth
	}
	return b.pads+b.run <= b.fits
}

const signWidth = 1.8

// widest is how wide a character is at most in the common fonts, times the font size. ok is
// false for one that is not known here. capitals is true when a style can turn small letters
// into large ones.
func widest(r rune, capitals bool) (em float64, ok bool) {
	switch {
	case r == ' ':
		return 0.62, true
	case r < ' ', r == 0x7F:
		return 0, false
	case takesNoRoom(r):
		return 0, true
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf): // many take room without a font for them
		return 0, false
	case strings.ContainsRune("mMwW@%&", r):
		return 1.3, true
	case r < 0x80 && unicode.IsDigit(r), r < 0x80 && unicode.IsLower(r) && !capitals:
		return 0.75, true
	case r < 0x80:
		return 0.9, true
	case r < 0x250: // Latin letters with a mark, and two letters in one
		return 1.3, true
	case r >= 0x370 && r < 0x530: // Greek and Cyrillic
		return 1.3, true
	case (r >= 0x05D0 && r <= 0x05EA) || (r >= 0x05F0 && r <= 0x05F4) ||
		r == 0x05BE || r == 0x05C0 || r == 0x05C3 || r == 0x05C6:
		// Hebrew letters and punctuation. Measured via macOS CoreText across Arial,
		// Arial Hebrew, Times New Roman, Tahoma, Courier New, Lucida Grande, and
		// .SFHebrew-Regular (widest: 0.854em U+05E9 in Tahoma-Bold).
		return 0.95, true
	case (r >= 0x0620 && r <= 0x064A) || (r >= 0x0660 && r <= 0x0669) ||
		(r >= 0x066E && r <= 0x066F) || (r >= 0x0671 && r <= 0x06D5) ||
		(r >= 0x06F0 && r <= 0x06F9) || r == 0x060C || r == 0x061B || r == 0x061F:
		// Arabic letters, digits, and punctuation. Measured via macOS CoreText across
		// Arial, Times New Roman, Tahoma, Courier New, Geeza Pro, Damascus, and
		// .SFArabic-Regular including isolated, contextual, and presentation forms
		// (widest: 1.421em isolated / 1.486em U+FEBA in Tahoma-Bold).
		return 1.55, true
	case r >= 0x1E00 && r < 0x2000:
		return 1.3, true
	case r >= 0x2000 && r < 0x2070, r >= 0x20A0 && r < 0x20D0, r >= 0x2100 && r < 0x2800:
		return signWidth, true // punctuation, money, arrows and signs
	case runeWidth(r) == wideRune:
		return signWidth, true
	}
	return 0, false
}

// takesNoRoom reports whether r has no width in any font and leaves the letters beside it as
// they are: the soft hyphen, and marks for joining and direction. An accent that stands on the
// letter before it is not one, nor is the mark that asks for a letter as a picture: with them
// a mail app can take that letter from another font.
func takesNoRoom(r rune) bool {
	switch {
	case r == 0xAD, r == 0xFEFF, r == 0x34F, r >= 0x200B && r <= 0x200F,
		r >= 0x202A && r <= 0x202E, r >= 0x2060 && r <= 0x2064, r >= 0xFE00 && r <= 0xFE0E:
		return true
	}
	return false
}
