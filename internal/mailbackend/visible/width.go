// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// This file says where a box is from side to side, when that can be known. A margin or an
// offset of its own says little about it: one of half the window to the left is off the
// screen in one box, and puts another one, in a box in the middle, right at the edge.
//
// A place is known when a browser would put the box there, but for a few px, in each window
// the message is read in. How it moves between those windows is followed with rates. It is
// not known when it depends on what is in the box or beside it, when the box or one around it
// may have more than one style, or when a property that this package does not read can change
// it. Then the lengths of the box are judged alone, and math with a percentage is tried for a
// box of 100px or 600px and for the one that flow.go works out: see computed.when.
//
// A box in a known place on the screen, and in the boxes that clip it, is not hidden by its
// margins and offsets to the side. When its lengths alone would have hidden it, what is in it
// must not move out of it again: see computed.leaves.

const (
	// A page can start this many px to the right of the window, and be this much narrower
	// than it: that is the margin of the body, and a scroll bar.
	pageMargin = 8
	pageSlack  = 32
	scrollBar  = 16
	// thinBorder is the widest border that is not noted: see oddDecl.
	thinBorder = 1
	// A box can start this many px to the left of what shows it, and must have this many px
	// left to the end of it.
	startRoom = 24
	endRoom   = 40
	// maxLeads is how many nodes before an element are looked at to see if it starts a line.
	maxLeads = 16
	// maxPlainStyle is how long a style attribute can be to be looked at for that.
	maxPlainStyle = 1000
)

// span is where the text of a box is from side to side: wide is its width and at its start,
// in px from the start of the window. slack and err are how far each can be from what a
// browser makes it, and infinite when it is not known. The middle of the box can be known
// better than its start: midErr is the same for that. The rates are for the window.
type span struct {
	wide, slack       float64
	at, err, midErr   float64
	wideBy, by, midBy rates
}

var nowhere = span{slack: infinite, err: infinite, midErr: infinite}

// sight is what a box that clips shows from side to side, in px from the start of the window. err
// is how far that can be from there. cuts is true when nothing can be scrolled to before from.
type sight struct {
	from, to, err float64
	cuts          bool
}

var allShown = sight{from: -infinite, to: infinite}

// off is how far a place can be from where it is taken to be, next to what is shown, when it is
// err off on the page. What the box that clips is off by, a box in it is off by too.
func (s sight) off(err float64) float64 {
	if err < s.err {
		return err + s.err
	}
	return err - s.err
}

// pageSpan is the span of a page in win. known is false when the message is read in one window
// though a page has another width in others.
func pageSpan(win *window, known bool) span {
	s := nowhere
	if known {
		s = span{wide: win.w, slack: pageSlack, err: pageMargin, midErr: scrollBar / 2}
		if !win.still() {
			s.wideBy, s.midBy = rates{{1, 1}}, rates{{0.5, 0.5}}
		}
	}
	return s
}

// vagueUnits are the units whose size in px is only roughly known here.
var vagueUnits = func() map[string]bool {
	m := words("ex ch cap ic lh ric rex rch rcap rlh")
	for unit, bars := range windowUnits {
		if bars {
			m[unit] = true
		}
	}
	return m
}()

// plainTags are the elements a browser lays out as this package does. A table and what it is
// made of are not among them.
var plainTags = words("html body div center p section article aside header footer main nav hgroup address " +
	"h1 h2 h3 h4 h5 h6 ul ol li dl dt dd blockquote figure figcaption pre hr " +
	"a span b strong i em u s strike del ins font small big sub sup code tt kbd samp var cite q dfn abbr " +
	"label mark time bdi bdo")

// oddNames are properties that this package does not read, and that can change how wide a box
// is, or which box one in it is placed in.
var oddNames = words("all animation animation-name aspect-ratio backdrop-filter column-count column-width columns " +
	"container container-type epub-writing-mode field-sizing logical-width margin-trim max-logical-width min-logical-width " +
	"object-view-box offset offset-path padding-end padding-start perspective position-anchor position-area position-try " +
	"position-try-fallbacks rotate scrollbar-gutter transform-style will-change writing-mode")

// oddValues are values of the properties in oddNames that change nothing.
var oddValues = words("auto none normal flat horizontal-tb")

// oddDecl says that a declaration is of a property that is not read here and can change a
// width: "odd" for one in oddNames, and the width of a border that is not thin.
func oddDecl(name, val string) string {
	if rest, ok := strings.CutPrefix(name, "-"); ok {
		_, name, _ = strings.Cut(rest, "-")
	}
	switch {
	case name == "aspect-ratio":
		return shapeOf(val)
	case oddNames[name] && !oddValues[asciiLower(cssTrim(val))]:
		return "odd"
	case oddNames[name] || !strings.HasPrefix(name, "border"):
		return ""
	}
	switch rest, _, _ := strings.Cut(strings.TrimPrefix(name, "border-"), "-"); rest {
	case "border", "width", "left", "right", "inline", "start", "end":
	default:
		return ""
	}
	odd, most := "", 0.0
	for _, w := range cssWords(asciiLower(val), "") {
		l, ok := evalLength(w, lenCtx{16, 100, 16, nil})
		switch {
		case ok && l.v == 0 && !strings.Contains(w, "("):
		case ok && l.v <= thinBorder && strings.HasSuffix(w, "px"):
		case ok && l.v > 0 && strings.HasSuffix(w, "px"):
			if most = max(most, l.v); most == l.v {
				odd = w
			}
		case ok, w == "thick":
			return "odd"
		case strings.Contains(w, "("):
			if _, kind := parseColour(w); kind != colourValue {
				return "odd"
			}
		}
	}
	return odd
}

// shapeOf is the height of a box divided by its width, as a number, or "odd" for a value of
// aspect-ratio that is not read here.
func shapeOf(v string) string {
	if oddValues[asciiLower(cssTrim(v))] {
		return ""
	}
	w, h, two := strings.Cut(cssTrim(v), "/")
	x, ok := cssNumber(cssTrim(w))
	y, ok2 := 1.0, true
	if two {
		y, ok2 = cssNumber(cssTrim(h))
	}
	if shape := y / x; ok && ok2 && shape > 0 && shape < infinite {
		return strconv.FormatFloat(shape, 'g', -1, 64)
	}
	return "odd"
}

// pictures are the elements that are drawn in the shape they have.
var pictures = words("img svg canvas video iframe object embed audio")

// gauges are the elements that a percentage in max-width does not take the room in a column from.
var gauges = words("meter progress")

// shapeDecl adds what aspect-ratio says about the height of a box: "auto", a number as for
// shapeOf, both of them with a space between them, or "odd" for a value that is not read here.
func shapeDecl(out []decl, val string) []decl {
	v, important, ok := plainValue(val)
	if !ok {
		return out
	}
	v, first := strings.CutPrefix(v, "auto ")
	if !first {
		v, first = strings.CutSuffix(v, " auto")
	}
	shape := shapeOf(v)
	switch v {
	case "auto", "initial", "unset", "revert", "revert-layer", "inherit":
		if first {
			return out
		}
		if shape = "auto"; v == "inherit" {
			shape = v
		}
	default:
		if shape == "odd" && !strings.Contains(v, "(") {
			// Numbers that give no shape are the same as auto, and the rest has no effect.
			for _, part := range strings.SplitN(v, "/", 2) {
				if n, ok := cssNumber(cssTrim(part)); !ok || n < 0 {
					return out
				}
			}
			shape = "auto"
		} else if shape == "" {
			return out
		} else if first && shape != "odd" {
			shape = "auto " + shape
		}
	}
	return append(out, decl{p: pShape, v: shape, important: important})
}

// shape is the height of a box divided by its width when a style says that, or 0. sure is
// false when a style says something that is not read here.
func (c *computed) shape() (v float64, sure bool) {
	s := c.own[pShape]
	if s == "" {
		return 0, true
	}
	v, _ = strconv.ParseFloat(s, 64)
	return v, s != "odd" && !strings.HasPrefix(s, "auto ")
}

// shaped is the height of a box without one of its own, with its padding, when aspect-ratio
// says how high it is. from is the box before it was measured. The height is not known when
// the width comes from what is in the box or beside it.
func (c *computed) shaped(from *computed, tag string, item bool) (h height, ok bool) {
	shape, _ := c.shape()
	_, state := c.px(pWidth, c.room)
	set := state == lenKnown
	if shape == 0 || (!set && !c.auto(pWidth)) || ratio(c.own[pZoom], 1) != 1 || !c.auto(pHeight) {
		return h, false
	}
	if kind := layoutOf(tag, c.own[pDisplay]); !set && (item || c.floats() || c.outOfFlow() || kind == layoutBox || kind == layoutInline) {
		return h, false
	}
	if item && (c.own[pGrow] != "" || c.own[pBasis] != "") {
		return h, false
	}
	for _, p := range []prop{pMinWidth, pMaxWidth} {
		if _, state := c.px(p, c.room); state != lenKnown && c.own[p] != "none" && !c.auto(p) {
			return h, false
		}
	}
	box := *from
	box.own[pShape] = ""
	box.measure(tag, item)
	wide, by := box.wide, box.wideBy
	padBy := c.rate(pPadTop, false).plus(c.rate(pPadBottom, false))
	if c.own[pBoxSizing] == "border-box" {
		wide += c.pad(pPadLeft) + c.pad(pPadRight)
		by = by.plus(c.rate(pPadLeft, false)).plus(c.rate(pPadRight, false))
	}
	h = height{px: wide * shape, by: by.times(shape, shape)}
	if !set || item || box.slim != box.wide {
		// It is a part of the room there is, which can be less than that, and more in a wider window.
		if h.by[2].lo -= h.px; c.win.still() && box.slim < box.wide && !box.capped {
			h.by[2].hi += h.px * (windowWidths[len(windowWidths)-1]/screenWidth - 1)
		}
	}
	if c.own[pBoxSizing] == "border-box" {
		h.px, h.by = max(h.px, c.pad(pPadTop)+c.pad(pPadBottom)), h.by.or(padBy)
	} else {
		h.px, h.by = h.px+c.pad(pPadTop)+c.pad(pPadBottom), h.by.plus(padBy)
	}
	return h, true
}

// shift is the sum of some lengths to the side. pct is the least and the most of what a
// percentage in them is a part of that they add up to, and by the rate of the rest of them.
type shift struct {
	v     float64
	pct   [2]float64
	by    rates
	vague bool // one of them is not known
}

// add adds the length of p, times sign. wide is what a percentage in it is a part of.
func (s *shift) add(c *computed, p prop, sign, wide float64) {
	v := c.own[p]
	if v == "" || v == "0" || v == "auto" {
		return
	}
	px, state := c.px(p, wide)
	s.v += sign * px
	switch unit := strings.TrimLeft(v, "-.0123456789"); {
	case state == lenKnown && unit == "px":
		return
	case state == lenKnown && unit == "%" && wide > 0 && px != 0:
		part := sign * px / wide
		s.pct[0], s.pct[1] = s.pct[0]+part, s.pct[1]+part
		return
	case state == lenOpaque || hasUnit(v, vagueUnits):
		s.vague = true
	}
	r := c.rateOf(v, rates{}, true, noLess[p])
	s.by = s.by.plus(r.times(sign, sign))
	if strings.Contains(v, "%") {
		l, ok := evalSlopes(v, lenCtx{c.font, wide, c.rem, c.win}, true)
		if !ok || l.slope == nil {
			s.vague = s.vague || state == lenKnown
			return
		}
		lo, hi := l.slope[byPct].lo, l.slope[byPct].hi
		if noLess[p] && strings.Contains(v, "(") {
			lo, hi = min(lo, 0), max(hi, 0)
		}
		if sign < 0 {
			lo, hi = -hi, -lo
		}
		s.pct[0], s.pct[1] = s.pct[0]+lo, s.pct[1]+hi
	}
}

// steep is the most that the lengths change when what a percentage is a part of changes by
// 1px. less is taken from the percentages.
func (s *shift) steep(less float64) float64 {
	return max(math.Abs(s.pct[0]-less), math.Abs(s.pct[1]-less))
}

// moved is the start of a box that lies s from the start of in: how fast it moves and how far
// it can be from there.
func (in *span) moved(s *shift, win *window) (by rates, err float64) {
	by, err = in.by.plus(s.by).plus(in.wideBy.times(s.pct[0], s.pct[1])), in.err+s.steep(0)*in.slack
	// Half the width of the box around it less is the place from the middle of that box.
	byMid := in.midBy.plus(s.by).plus(in.wideBy.times(s.pct[0]-0.5, s.pct[1]-0.5))
	if off := in.midErr + s.steep(0.5)*in.slack; off+win.dip(byMid) < err+win.dip(by) {
		return byMid, off
	}
	return by, err
}

// oddly is true when a property that is not read here can change the width of the box. A
// border is read: see border.go.
func (c *computed) oddly() bool {
	return c.own[pOdd] != "" || c.own[pOddShape] != "" || c.own[pOddLine] == "odd"
}

// isOdd is true when there is one, or a border that is not thin.
func (c *computed) isOdd() bool { return c.oddly() || c.own[pOddLine] != "" }

// known works out where the box is and what is in it. It is called after measure. item is
// true when the parent sets its children beside each other or in a grid, and floated when
// there can be a float beside the box. pulled is true when a box before it may have pulled it
// up. measure has set the width.
func (c *computed) known(n *html.Node, parent *computed, item, floated, pulled bool) {
	tag := n.Data
	in, pos := parent.box, parent.pos
	c.box, c.placed, c.off, c.mixed = nowhere, false, false, false
	rides := (parent.aside || parent.over) && c.rides(n, parent, item)
	c.aside, c.over = parent.aside && rides, parent.over && rides
	fits := rides || !parent.over
	defer func() { c.off = c.off || !fits }()
	c.strays = parent.inClip
	if c.boxed(tag) {
		c.starts = n
	}
	c.odd = c.odd || c.oddly() || c.fontUnknown || c.remUnknown || ratio(c.own[pZoom], 1) != 1 || c.rtl ||
		(!plainTags[tag] && !tableTags[tag] && tag != "td" && tag != "th")
	if v, state := c.px(pTextIndent, 100); state == lenOpaque || v != 0 {
		c.odd = true
	}
	position := c.own[pPosition]
	placing := position != "" && position != "static"
	for _, p := range []prop{pTransform, pTransformMoz, pTranslate, pScale, pRotate, pFilter, pContain, pContentVisibility} {
		placing = placing || (c.own[p] != "" && c.own[p] != "none")
	}
	if position == "absolute" || position == "fixed" {
		c.shows = c.posShows
		c.rightOver = false
	}
	if placing {
		c.pos, c.posShows = nowhere, c.shows
	}
	if parent.mixed || c.odd {
		c.pos = nowhere
		return
	}
	first, _, _ := strings.Cut(c.own[pDisplay], " ")
	kind := layoutOf(tag, c.own[pDisplay])
	switch {
	case position != "" && position != "static" && position != "relative" && position != "absolute",
		c.own[pTransform] != "", c.own[pTransformMoz] != "", c.own[pTranslate] != "", c.own[pScale] != "", (c.own[pRotate] != "" && c.own[pRotate] != "none"), first == "contents",
		item, c.floats(), kind == layoutCell, strings.Contains(first, "table"), first == "" && tableTags[tag]:
		return
	}
	c.up += max(0, -c.pad(pMarginTop))
	switch _, top := c.px(pTop, 0); {
	case position == "relative":
		c.up += max(0, -c.pad(pTop), c.pad(pBottom))
	case position == "absolute" && top == lenNone && c.own[pBottom] != "":
		c.up = infinite // where that is depends on how high the box around it is
	case position == "absolute":
		c.up += max(0, -c.pad(pTop))
	}
	inline := !c.boxed(tag)
	out := position == "absolute"
	if inline && !placing && c.own[pMarginLeft] == "" {
		c.box, c.strays = in, parent.strays // it goes where the text around it goes
		return
	}
	if floated && !out && c.apart() {
		return
	}

	if out {
		in = pos
	}
	if math.IsInf(in.err, 1) {
		return
	}
	var s shift
	slack := infinite
	if !inline {
		slack = c.boxSlack(kind, out, &in)
	}
	pl, pr := c.pad(pPadLeft), c.pad(pPadRight)
	full, fullBy := c.wide+pl+pr, c.wideBy.plus(c.rateIn(pPadLeft, in.wideBy, true)).plus(c.rateIn(pPadRight, in.wideBy, true)).
		plus(c.rimBy(pPadLeft)).plus(c.rimBy(pPadRight))
	set := func(p prop) bool { return c.own[p] != "" && c.own[p] != "auto" }
	switch {
	case out && !set(pLeft) && !set(pRight), out && (c.own[pMarginLeft] == "auto" || c.own[pMarginRight] == "auto"):
		return
	case out && !set(pLeft) && math.IsInf(slack, 1):
		c.fromRight(&in)
		return
	case out && !set(pLeft): // it is placed from the other side
		s = shift{v: in.wide - full, pct: [2]float64{1, 1}, by: rates{}.minus(fullBy)}
		s.add(c, pRight, -1, in.wide)
		s.add(c, pMarginRight, -1, in.wide)
	default:
		s.add(c, pMarginLeft, 1, in.wide)
		if out || (position == "relative" && set(pLeft)) {
			s.add(c, pLeft, 1, in.wide)
		} else if position == "relative" {
			s.add(c, pRight, -1, in.wide)
		}
	}
	s.add(c, pPadLeft, 1, in.wide)
	rim := c.rimBy(pPadLeft)
	s.v, s.by = s.v+c.rims.left, s.by.plus(rim)
	if s.vague || rim.unknown() {
		return
	}
	by, err := in.moved(&s, c.win)
	err += thinBorder
	var free float64 // how much further to the right it can start
	b := span{wide: c.wide, slack: slack, wideBy: c.wideBy}
	half := c.wideBy.times(0.5, 0.5)
	centred := false
	switch room := in.wide - full; {
	case out:
	case kind == layoutBox || inline:
		if inline || math.IsInf(slack, 1) {
			room = in.wide
		}
		if free = max(0, room) + in.slack; !centring(parent.align) && leads(n) {
			free = 0
		}
	case c.own[pMarginLeft] == "auto":
		if c.own[pMarginRight] != "auto" || strings.ContainsAny(c.own[pPadLeft]+c.own[pPadRight], "%(") || math.IsInf(slack, 1) {
			return
		}
		grown := set(pWidth) || set(pMinWidth)
		off := in.slack + slack + c.win.dip(in.wideBy.minus(fullBy))
		if grown && room <= -off { // it sticks out at the end
			break
		}
		s.v += max(0, room/2)
		mid := in.midBy.plus(s.by).plus(in.wideBy.times(s.pct[0], s.pct[1])).minus(half)
		if midErr := in.midErr + s.steep(0)*in.slack + slack/2 + thinBorder; !grown || room >= off {
			by, err, centred = mid, midErr, s.steep(0) == 0
		} else {
			by, err = by.or(mid), max(err, midErr)+off
		}
	case centring(parent.align):
		free = max(0, room) + in.slack + slack
		if !set(pWidth) && !set(pMaxWidth) {
			free = 0
		}
	}
	b.at, b.by, b.err = in.at+s.v, by, err
	even := !out && !set(pMarginLeft) && !set(pMarginRight) && !set(pLeft) && !set(pRight) && !set(pPadLeft) && !set(pPadRight)
	if b.midBy, b.midErr = by.plus(half), err+slack/2; even && (centred || (!set(pWidth) && !set(pMaxWidth) && !set(pMinWidth))) {
		b.midBy, b.midErr = in.midBy, in.midErr+thinBorder // the same as of the box around it
	}

	far := b.at + free + err
	if centring(c.align) {
		far += b.wide
	}
	fits = fits || (far <= c.shows.to-endRoom && parent.own[pColumns] == "")
	c.place(&b, &in, &s, free, parent, pulled)
	if out && set(pLeft) && set(pRight) {
		// There can be too little room for it between the two, and an alignment can move it.
		right, _ := c.px(pRight, in.wide)
		c.placed = c.placed && c.pulled(pRight) == pullNone && (set(pWidth) || in.wide-s.v-right >= endRoom)
	}
	if inline {
		// Its margin and padding move the start of its first line only. A later line, and a
		// box in it, lie where its offset puts them.
		if c.placed && position == "relative" {
			var t shift
			if set(pLeft) {
				t.add(c, pLeft, 1, in.wide)
			} else {
				t.add(c, pRight, -1, in.wide)
			}
			strays, past := c.strays, c.past
			c.placed = false
			b.at = in.at + t.v
			b.by, b.err = in.moved(&t, c.win)
			b.err += thinBorder
			c.place(&b, &in, &t, free, parent, pulled)
			c.strays, c.past = c.strays || strays, c.past || past
		}
		return
	}
	if free > 0 {
		b.at, b.err, b.midErr = b.at+free/2, b.err+free/2, b.midErr+free/2
		b.by, b.midBy = b.by.or(b.by.plus(in.wideBy)), b.midBy.or(b.midBy.plus(in.wideBy))
	}
	c.box = b
	if x, y := c.own[pOverflowX], c.own[pOverflowY]; tag != "body" && tag != "html" &&
		(clipping(x) || clipping(y) && y != "clip" || c.containsPaint() || c.trimmed()) && b.err < infinite {
		from, to := b.at-pl+c.rims.left, b.at-pl+full-c.rims.right+b.slack
		hard := c.hard(pOverflowX) || c.trimmed()
		if !hard { // it can be scrolled to what is past the end
			to = infinite
		}
		cuts := hard || c.cuts() || (c.shows.cuts && from <= c.shows.from)
		c.shows = sight{max(from, c.shows.from), min(to, c.shows.to), max(b.err, c.shows.err), cuts}
	}
	if placing {
		c.posShows = c.shows
		c.pos = b
		c.pos.at, c.pos.wide = b.at-pl+c.rims.left, full-c.rims.left-c.rims.right
		if strings.ContainsAny(c.own[pPadLeft]+c.own[pPadRight], "%(vem") {
			var l, r shift
			l.add(c, pPadLeft, 1, in.wide)
			r.add(c, pPadRight, 1, in.wide)
			if l.vague || r.vague {
				c.pos = nowhere
				return
			}
			c.pos.by, c.pos.wideBy = b.by.minus(l.by.plus(in.wideBy.times(l.pct[0], l.pct[1]))), fullBy
			c.pos.err += l.steep(0) * in.slack
			c.pos.slack += (l.steep(0) + r.steep(0)) * in.slack
			c.pos.midBy, c.pos.midErr = c.pos.by.plus(fullBy.times(0.5, 0.5)), c.pos.err+c.pos.slack/2
		}
	}
}

// leads is true when nothing stands before n on its line.
func leads(n *html.Node) bool {
	for range maxLeads {
		switch prev := n.PrevSibling; {
		case prev != nil && (prev.Type == html.CommentNode || prev.Type == html.TextNode && cssTrim(prev.Data) == ""):
			n = prev
		case prev != nil && prev.Type == html.ElementNode && (tinyImage(prev) || (zeroStyleSize(prev) && prev.FirstChild == nil) || (prev.Data == "span" && prev.FirstChild == nil && !roomy(prev))):
			n = prev
		case prev != nil:
			return prev.Type == html.ElementNode && (prev.Data == "br" || endsLine(prev))
		case n.Parent == nil || n.Parent.Type != html.ElementNode:
			return false
		case layoutOf(n.Parent.Data, "") != layoutInline:
			return true
		default:
			n = n.Parent
		}
	}
	return false
}

// endsLine is true when what follows n starts a line. A style can put two blocks on one line, so it
// is false for a block with a class, or with a display or a float of its own.
func endsLine(n *html.Node) bool {
	if !blockTags[n.Data] && !paraTags[n.Data] {
		return false
	}
	_, class := attrOf(n, "class")
	style, _ := attrOf(n, "style")
	style = asciiLower(style)
	return !class && !strings.Contains(style, "display") && !strings.Contains(style, "float")
}

// rides is true when the lines in the box start no further to the right than those in the box
// around it.
func (c *computed) rides(n *html.Node, parent *computed, item bool) bool {
	tag, kind := n.Data, layoutOf(n.Data, c.own[pDisplay])
	left, state := c.px(pLeft, c.room)
	right, other := c.px(pRight, c.room)
	switch pos := c.own[pPosition]; {
	case pos == "", pos == "static":
	case state == lenNone && other == lenNone: // it stays where it is
	case state == lenOpaque, other == lenOpaque, left > 0, pos != "relative" && pos != "absolute",
		state == lenNone && (pos != "relative" || right < 0):
		return false
	}
	for _, p := range []prop{pTransform, pTransformMoz, pTranslate, pScale, pRotate} {
		if c.own[p] != "" && c.own[p] != "none" {
			return false
		}
	}
	room := float64(thinBorder)
	switch {
	case item && (!first(n) || !parent.flex() || parent.push() != 0 || parent.moves() || c.moved()),
		c.floats() && (!first(n) || c.own[pFloat] != "left"), parent.own[pColumns] != "", !plainTags[tag] && !tableTags[tag] && kind != layoutCell && !unnamed(n),
		centring(c.align) && !centring(parent.align), c.indent > startRoom, c.own[pMarginLeft] == "auto":
		return false
	case kind == layoutCell && !leads(n), kind == layoutBox && pushed(n, parent.starts):
		return false
	case kind == layoutInline:
		room = startRoom
	}
	room -= c.rims.left
	for _, p := range []prop{pMarginLeft, pPadLeft} {
		v, state := c.px(p, c.room)
		if room -= max(v, 0); state == lenOpaque {
			return false
		}
	}
	return room >= 0
}

// unnamed is true for an element with a name that HTML does not have. A browser lays it out as a span.
func unnamed(n *html.Node) bool { return n.DataAtom == 0 && n.Namespace == "" }

// first is true when nothing stands before n in the element around it.
func first(n *html.Node) bool {
	for range maxLeads {
		if n = n.PrevSibling; n == nil {
			return true
		}
		if n.Type != html.CommentNode && (n.Type != html.TextNode || cssTrim(n.Data) != "") {
			return false
		}
	}
	return false
}

// strews is true when text in the box, or some of it, can stand away from the start of it.
func (c *computed) strews() bool {
	return c.own[pColumns] != "" || strings.Contains(c.own[pDisplay], "grid") || (c.flex() && c.push() != 0)
}

// pushed is true when n, a text or a box on a line, can have more than text before it on that
// line. box is the box the line is in.
func pushed(n, box *html.Node) bool {
	for range maxLeads {
		switch prev := n.PrevSibling; {
		case prev == nil && (n.Parent == nil || n.Parent == box):
			return false
		case prev == nil:
			n = n.Parent
		case prev.Type != html.ElementNode:
			n = prev
		case prev.Data == "br" || endsLine(prev):
			return false
		case widens(prev):
			return true
		default:
			n = prev
		}
	}
	return false
}

// widens is true when n can take more room on a line than the text in it.
func widens(n *html.Node) bool {
	left := maxLeads
	for c := range n.Descendants() {
		if left--; left < 0 {
			break
		}
		if c.Type == html.ElementNode && roomy(c) {
			return true
		}
	}
	return roomy(n)
}

// roomy is true for an element that is not only as wide as the text in it, as far as its tag and
// its style attribute say.
func roomy(n *html.Node) bool {
	if _, class := attrOf(n, "class"); class || !plainTags[n.Data] {
		return !tinyImage(n) && !zeroStyleSize(n)
	}
	style, _ := attrOf(n, "style")
	if len(style) > maxPlainStyle {
		return true
	}
	if zeroStyleSize(n) && n.FirstChild == nil {
		return false
	}
	style = asciiLower(style)
	for _, name := range [...]string{"display", "float", "width", "margin", "padding"} {
		if strings.Contains(style, name) {
			return true
		}
	}
	return false
}

// zeroStyleSize reports whether an element's inline style explicitly sets width or height to 0.
func zeroStyleSize(n *html.Node) bool {
	style, ok := attrOf(n, "style")
	if !ok {
		return false
	}
	for _, d := range parseDecls(stripComments(style), nil) {
		if d.p == pWidth || d.p == pHeight {
			if l, ok := evalLength(d.v, lenCtx{16, 100, 16, nil}); ok && l.v <= 0 && !strings.Contains(d.v, "(") {
				return true
			}
		}
	}
	return false
}

// fromRight sets off for a box that is placed from the right and has no width of its own. Where such
// a box starts is not known, but its text ends where its offset puts it.
func (c *computed) fromRight(in *span) {
	s := shift{v: in.wide - c.rims.right, pct: [2]float64{1, 1}}
	for _, p := range []prop{pRight, pMarginRight, pPadRight} {
		s.add(c, p, -1, in.wide)
	}
	if s.vague {
		return
	}
	_, err := in.moved(&s, c.win)
	end := in.at + s.v
	c.off = end+err <= 0 || end+c.shows.off(err) <= c.shows.from
}

// place sets placed and strays. b is the span of the box, which lies s from the start of in
// and can start free px further to the right.
func (c *computed) place(b, in *span, s *shift, free float64, parent *computed, pulled bool) {
	win := c.win
	if win == nil {
		win = &desktopWindow
	}
	// How far it lies from the start of the box around it, and from the end.
	inBy, inErr := s.by.plus(in.wideBy.times(s.pct[0], s.pct[1])), s.steep(0)*in.slack
	endBy := s.by.plus(in.wideBy.times(s.pct[0]-1, s.pct[1]-1))
	off := b.at - in.at
	inside := off-inErr-win.dip(inBy) >= -thinBorder &&
		in.wide-off-s.steep(1)*in.slack-win.dip(endBy) >= endRoom
	if centring(c.align) { // the text can be at the end of it
		inside = inside && in.wide-off-b.wide-free-s.steep(1)*in.slack-b.slack-win.dip(endBy.plus(b.wideBy)) >= -startRoom
	}
	c.strays = parent.inClip && (parent.strays || !inside)
	c.past = parent.inClip && (parent.past || (centring(c.align) && !inside))
	last := b.at + free // where the text can start at the latest
	if centring(c.align) {
		last += b.wide + b.slack
	}
	for _, p := range []prop{pLeft, pRight, pMarginLeft} {
		if v := c.own[p]; mathPart(v) || asksWindow(v) {
			c.off = c.off || last+b.err <= -endRoom
		}
	}
	moved := parent.aside
	if pos := c.own[pPosition]; pos != "" && pos != "static" && (offsets(c.own[pLeft]) || offsets(c.own[pRight])) {
		c.off = c.off || (in.at < c.shows.to && b.at-c.shows.off(b.err) >= c.shows.to)
		// Where only a little of the box is cut off, what is in it mostly stays in view.
		c.over = b.at+b.wide-b.slack > c.shows.to+max(endRoom, 0.4*b.wide)
		moved = true
	}
	if movedRight := (c.own[pPosition] == "relative" && offsets(c.own[pLeft])) || (offsets(c.own[pMarginLeft]) && !c.auto(pWidth)); movedRight && c.shows.to < infinite && b.at+b.wide-b.slack > c.shows.to+endRoom {
		c.rightOver = true
	}
	out, past := last+b.err <= -endRoom, float64(endRoom)
	if out {
		c.rightOver = false
	}
	if c.shows.cuts && c.own[pPosition] != "fixed" && c.starts != parent.starts {
		// Each word in a block is judged by itself against that edge: see flow. The block as a
		// whole is out of sight only when a good part of it is.
		out, past = out && c.shows.from < -thinBorder, max(endRoom, 0.4*b.wide)
	}
	c.aside = c.aside || (moved && (out || last+c.shows.off(b.err) <= c.shows.from-past))
	if c.strays || pulled || c.up > startRoom || c.spacing < 0 {
		return
	}
	page := rates{}
	if !win.still() {
		page = rates{{1, 1}}
	}
	c.placed = b.at-b.err-win.dip(b.by) >= -startRoom && b.at+b.err < farAfter &&
		(inside || win.w-b.at-b.err-win.dip(page.minus(b.by)) >= endRoom) // else a page can be scrolled to it
	if centring(c.align) {
		c.placed = c.placed && win.w-b.at-b.wide-free-b.err-b.slack-win.dip(page.minus(b.by).minus(b.wideBy)) >= -startRoom
	}
}

// centring is true when lines, or the boxes in an element, do not start where it starts.
func centring(align string) bool {
	return align != "" && align != "left" && align != "start" && align != "justify"
}

// boxSlack is how far the width of the text in a block can be from what it is taken to be. in
// is the box it is placed in, and out is true when it is out of the flow.
func (c *computed) boxSlack(kind layout, out bool, in *span) float64 {
	slackOf := func(p prop) float64 {
		if !strings.Contains(c.own[p], "%") {
			return 0
		}
		if out { // measure has taken it from another box
			return infinite
		}
		var s shift
		if s.add(c, p, 1, in.wide); s.vague || math.IsInf(in.slack, 1) {
			return infinite
		}
		return s.steep(0) * in.slack
	}
	for _, p := range []prop{pWidth, pMaxWidth, pMinWidth, pMarginLeft, pMarginRight, pPadLeft, pPadRight} {
		if c.opaque(p) || hasUnit(c.own[p], vagueUnits) {
			return infinite
		}
	}
	_, state := c.px(pWidth, c.room)
	auto := c.own[pWidth] == "" || c.own[pWidth] == "auto"
	pads := slackOf(pPadLeft) + slackOf(pPadRight)
	var slack float64
	switch {
	case state == lenKnown:
		slack = slackOf(pWidth)
	case !auto || kind == layoutBox || out:
		return infinite // it is as wide as what is in it
	default:
		slack = in.slack + slackOf(pMarginLeft) + slackOf(pMarginRight)
	}
	switch c.own[pBoxSizing] {
	case "", "content-box":
	case "border-box":
		slack += pads
	default:
		return infinite
	}
	if auto {
		slack += pads
	}
	slack += 2 * thinBorder
	wide := c.wide
	for _, p := range []prop{pMaxWidth, pMinWidth} {
		v, state := c.px(p, c.room)
		if state != lenKnown {
			if c.own[p] != "" && c.own[p] != "none" && c.own[p] != "auto" {
				return infinite
			}
			continue
		}
		// The width is this length when it would be past it by more than it can be off.
		if own := slackOf(p); auto && v == wide && c.own[pBoxSizing] != "border-box" &&
			math.Abs(c.room-c.pad(pMarginLeft)-c.pad(pMarginRight)-c.pad(pPadLeft)-c.pad(pPadRight)-v) > slack+own {
			slack = own
		} else {
			slack = max(slack, own+2*thinBorder)
		}
	}
	if clipping(c.own[pOverflowY]) || clipping(c.own[pOverflowX]) {
		slack += scrollBar
	}
	return slack
}

// apart is true for a box that stands beside a float instead of behind it.
func (c *computed) apart() bool {
	return c.kids != kidsFlow || strings.Contains(c.own[pDisplay], "flow-root") || clipping(c.own[pOverflowX]) ||
		clipping(c.own[pOverflowY]) || c.own[pContain] != "" || c.own[pContentVisibility] != "" || c.own[pAlignContent] != ""
}

// real is the length of p when what a percentage in it is a part of is known, and how far it
// can be from that. ok is false when it is not known.
func (c *computed) real(p prop) (v, off float64, ok bool) {
	in := c.around
	if c.outOfFlow() {
		in = c.out
	}
	switch p {
	case pLeft, pRight, pWidth, pMaxWidth, pMinWidth, pMarginLeft, pMarginTop, pPadTop:
	default:
		return 0, 0, false // it is a part of a height, or of the element itself
	}
	if !c.placed || math.IsInf(in.slack, 1) {
		return 0, 0, false
	}
	var s shift
	if s.add(c, p, 1, in.wide); s.vague {
		return 0, 0, false
	}
	return s.v, c.win.dip(s.by.plus(in.wideBy.times(s.pct[0], s.pct[1]))) + s.steep(0)*in.slack, true
}

// offsets is true for an offset that is not zero.
func offsets(v string) bool {
	l, ok := evalLength(v, lenCtx{16, 100, 16, nil})
	return ok && l.v != 0
}

// mathPart is true for math with a percentage.
func mathPart(v string) bool { return strings.Contains(v, "%") && strings.Contains(v, "(") }

// least is the least width of the box, or 0 when it is not known.
func (c *computed) least() float64 {
	if c.own[pMinWidth] == "" {
		return 0
	}
	v, off, _ := c.real(pMinWidth)
	return max(0, v-off)
}

// leaves is true for a box that is moved, and not to a place that is known, for one that
// clips and may be too narrow to show its text, and for one with lines in the middle or at
// the end that can be past the box that clips them.
func (c *computed) leaves(clips bool) bool {
	if c.placed {
		return false
	}
	for _, p := range []prop{pLeft, pTop, pRight, pBottom, pMarginLeft, pMarginTop, pMarginRight, pMarginBottom} {
		v := c.own[p]
		if px, state := c.px(p, c.room); state == lenKnown && (px < -thinBorder || strings.Contains(v, "%") ||
			strings.Contains(v, "(") || ((p == pRight || p == pBottom) && px > thinBorder)) {
			return true
		}
	}
	if c.past {
		return true
	}
	if clips && math.IsInf(c.around.slack, 1) && strings.Contains(c.own[pWidth]+c.own[pMaxWidth], "%") {
		return true
	}
	v, _ := c.px(pTextIndent, 100)
	return v < 0 || (c.own[pTransform] != "" && c.own[pTransform] != "none") ||
		(c.own[pTransformMoz] != "" && c.own[pTransformMoz] != "none") ||
		(c.own[pTranslate] != "" && c.own[pTranslate] != "none") ||
		(c.own[pRotate] != "" && c.own[pRotate] != "none")
}

const (
	capitals = "capitals"
	wider    = "wider"
	reflows  = "reflows"
	spaces   = "spaces"
	hyphened = "hyphened"
	reorders = "reorders"
)

// widerDecl says that a declaration is of a property that is not read here and can make a word
// wider, or put something before or after what is in an element. For one that only turns small
// letters into large ones it is capitals. It ends in reflows when the letters of a known font
// can be of other widths with it, or the lines can break at other places. For one that can keep
// the spaces, in a way that is not read, it is spaces.
func widerDecl(name, val string) string {
	val, _, _ = strings.Cut(asciiLower(val), "!")
	switch val = cssTrim(val); name {
	case "text-transform":
		if val != "none" && val != "normal" && val != "lowercase" {
			return capitals
		}
	case "unicode-bidi":
		if val != "normal" && val != "embed" && val != "isolate" {
			return reorders
		}
	case "white-space", "white-space-collapse":
		if strings.Contains(val, " ") || strings.HasPrefix(val, "preserve") || name == "white-space-collapse" && val != "collapse" {
			return spaces
		}
	case "font-variant", "font-variant-caps":
		if val != "none" && val != "normal" && val != "lowercase" {
			return capitals + " " + reflows
		}
	case "content":
		if strings.Trim(val, `"' `) == "" {
			return wider
		}
		if val != "none" && val != "normal" {
			return wider + " " + reflows
		}
	case "font-size-adjust", "font-stretch", "font-width", "font-variation-settings":
		if val != "normal" && val != "none" && val != "100%" && !isZero(val) {
			return wider + " " + reflows
		}
	case "text-wrap-style":
		if val != "auto" && val != "stable" {
			return reflows // the lines can be made as long as each other
		}
	case "font-feature-settings", "-webkit-font-feature-settings", "font-variant-numeric", "font-variant-ligatures", "font-variant-alternates",
		"font-variant-position", "font-variant-east-asian", "initial-letter":
		if val != "normal" && val != "none" {
			return reflows
		}
	case "font-variant-emoji":
		if val != "normal" && val != "text" {
			return reflows // a sign can be a picture, which is wider
		}
	case "text-emphasis", "text-emphasis-style", "-webkit-text-emphasis", "-webkit-text-emphasis-style":
		if val != "none" {
			return reflows // the marks on the letters can make a line higher
		}
	case "columns", "column-count", "column-width", "-webkit-columns", "-webkit-column-count", "-webkit-column-width",
		"-webkit-logical-width", "-webkit-max-logical-width":
		if val != "auto" && val != "none" && val != "1" { // one column is as wide as the box
			return reflows // the lines are shorter than the box is wide
		}
	case "border-inline-end", "border-inline-end-width", "border-inline-end-style",
		"-webkit-border-end", "-webkit-border-end-width", "-webkit-border-end-style":
		if val != "none" && val != "hidden" && !isZero(val) {
			return wider + " " + reflows // it stands after the last word in the element
		}
	case "word-break", "line-break", "hyphens", "-webkit-hyphens", "-ms-hyphens":
		if val == "auto" && name != "word-break" && name != "line-break" {
			return hyphened + " " + reflows // a line can end inside a word
		}
		if val == "break-all" || val == "anywhere" || val == "auto" && name != "line-break" {
			return reflows
		}
	case "border-spacing":
		if slices.ContainsFunc(cssWords(val, ""), func(v string) bool { return !isZero(v) }) {
			return wider
		}
	case "text-indent":
		if !isZero(val) && !belowZero(val) {
			return wider
		}
	case "list-style", "list-style-position":
		if strings.Contains(val, "inside") {
			return wider
		}
	}
	return ""
}

// flexDecl reads flex, flex-grow, flex-shrink or flex-basis, and returns the values of the
// last three. One that is not understood is not known.
func flexDecl(name string, f []string) (v [3]string) {
	var factors []string
	basis := ""
	for _, w := range f {
		switch l, ok := evalLength(w, lenCtx{16, 100, 16, nil}); {
		case ok && l.unitless && l.v >= 0 && !strings.Contains(w, "(") && len(factors) < 2 && name != "flex-basis":
			factors = append(factors, w)
		case basis == "" && (w == "content" || sizeWords[w] || validLength(w) && !belowZero(w)):
			basis = w
		default:
			return [3]string{opaqueValue, opaqueValue, opaqueValue}
		}
	}
	switch {
	case name != "flex":
		if len(factors)+min(len(basis), 1) != 1 || (basis == "") == (name == "flex-basis") {
			return [3]string{opaqueValue, opaqueValue, opaqueValue}
		}
		v[2] = basis
		if name == "flex-basis" {
			return v
		}
		return [3]string{factors[0], factors[0], ""}
	case len(factors) == 0 && basis == "none":
		return [3]string{"0", "0", "auto"}
	case len(f) == 1 && basis != "":
		return [3]string{"1", "1", basis}
	case basis == "":
		basis = "0px"
	}
	v = [3]string{"1", "1", basis}
	copy(v[:2], factors)
	return v
}

// containerCtx describes a flex row or grid container for deriving width bounds on cutting
// items inside it.
type containerCtx struct {
	parent    *html.Node
	style     *computed
	grid      bool
	room      float64
	roomKnown bool
	gapX      float64
	wraps     bool
	tracks    []float64 // solved grid column widths (nil if unsolved)
	colIdx    int
	items     []flexItemInfo
	itemsRead bool
}

type flexItemInfo struct {
	n        *html.Node
	basis    float64
	hasBasis bool
	grow     float64
	shrink   float64
	margins  float64
	clips    bool
}

// newContainerCtx builds a containerCtx for a flex row or grid container.
func newContainerCtx(n *html.Node, c *computed) *containerCtx {
	if c.kids != kidsRow && !c.grid() {
		return nil
	}
	roomKnown := c.wide > 0 && !c.wideBy.unknown()
	if c.own[pWidth] == "" && c.own[pMaxWidth] == "" && c.room <= 0 {
		roomKnown = false
	}
	wrap := c.own[pFlexWrap]
	wraps := strings.Contains(wrap, "wrap") && !strings.Contains(wrap, "nowrap")
	ctx := &containerCtx{
		parent:    n,
		style:     c,
		grid:      c.grid(),
		room:      c.wide,
		roomKnown: roomKnown,
		gapX:      c.gap(pGapX),
		wraps:     wraps,
	}
	if ctx.grid && roomKnown && c.own[pGridTracks] != "" {
		ctx.tracks = parseGridTracks(c.own[pGridTracks], c)
	}
	return ctx
}

// parseGridTracks solves simple grid-template-columns lists containing px, %, or fr tracks
// (including repeat(N, track)). Returns nil for unsupported syntax or unknown widths.
func parseGridTracks(raw string, c *computed) []float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, "[") || strings.Contains(raw, "minmax(") || strings.Contains(raw, "auto") {
		return nil
	}
	tokens := expandRepeat(raw)
	if len(tokens) == 0 || len(tokens) > maxColumns {
		return nil
	}
	type track struct {
		px float64
		fr float64
	}
	tracks := make([]track, len(tokens))
	fixedSum, frSum := 0.0, 0.0
	for i, tok := range tokens {
		if f, ok := strings.CutSuffix(tok, "fr"); ok {
			v, valid := cssNumber(f)
			if !valid || v < 0 {
				return nil
			}
			tracks[i].fr = v
			frSum += v
			continue
		}
		l, ok := evalLength(tok, lenCtx{c.font, c.wide, c.rem, c.win})
		if !ok || l.v < 0 {
			return nil
		}
		tracks[i].px = l.v
		fixedSum += l.v
	}
	out := make([]float64, len(tracks))
	gapTotal := c.gap(pGapX) * float64(max(0, len(tracks)-1))
	avail := max(0, c.wide-gapTotal-fixedSum)
	for i, t := range tracks {
		if t.fr > 0 && frSum > 0 {
			out[i] = avail * t.fr / frSum
		} else {
			out[i] = t.px
		}
	}
	return out
}

// expandRepeat expands simple repeat(N, track...) tokens into a flat token slice.
func expandRepeat(raw string) []string {
	var out []string
	for s := strings.TrimSpace(raw); s != ""; {
		if strings.HasPrefix(s, "repeat(") {
			end := strings.IndexByte(s, ')')
			if end < 0 {
				return nil
			}
			inner := s[len("repeat("):end]
			cntStr, rest, ok := strings.Cut(inner, ",")
			if !ok {
				return nil
			}
			cnt, ok := wholeNumber(cssTrim(cntStr))
			if !ok || cnt <= 0 || cnt > maxColumns {
				return nil
			}
			n := int(cnt)
			parts := cssWords(cssTrim(rest), "")
			if len(parts) == 0 || len(out)+n*len(parts) > maxColumns {
				return nil
			}
			for range n {
				out = append(out, parts...)
			}
			s = strings.TrimSpace(s[end+1:])
			continue
		}
		sp := strings.IndexAny(s, cssSpaces)
		if sp < 0 {
			out = append(out, s)
			break
		}
		out = append(out, s[:sp])
		s = strings.TrimSpace(s[sp:])
	}
	return out
}

// readFlexItems inspects direct children of a flex row without mutating walker layout state.
func (w *walker) readFlexItems(ctx *containerCtx) {
	if ctx.itemsRead {
		return
	}
	ctx.itemsRead = true
	for ch := ctx.parent.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type != html.ElementNode || !w.m.pay(1) {
			continue
		}
		var p props
		w.hints(ch, &p)
		f := w.match(ch)
		unsure := false
		for _, rs := range f.rules {
			state := w.state[rs.r.cond]
			if state == no {
				continue
			}
			if rs.r.unsure || rs.loose || state == maybe || rs.r.part != w.part {
				unsure = true
				break
			}
			p.apply(rs.r.decls, rulePrio(rs.ruleSel), false)
		}
		p.apply(f.inline, prioInline, false)
		if p[pDisplay].v == "none" || p[pPosition].v == "absolute" || p[pPosition].v == "fixed" {
			continue
		}
		info := flexItemInfo{n: ch, grow: 0, shrink: 1}
		if unsure {
			ctx.items = append(ctx.items, info)
			continue
		}
		if gv := p[pGrow]; gv.set && gv.v != "" {
			if l, ok := evalLength(gv.v, lenCtx{}); ok {
				info.grow = l.v
			} else {
				info.grow = -1
			}
		}
		if sv := p[pShrink]; sv.set && sv.v != "" {
			if l, ok := evalLength(sv.v, lenCtx{}); ok {
				info.shrink = l.v
			} else {
				info.shrink = -1
			}
		}
		info.clips = clipping(p[pOverflowX].v) && p[pOverflowX].v != "visible"
		for _, mp := range [2]prop{pMarginLeft, pMarginRight} {
			if mv := p[mp]; mv.set && mv.v != "" && mv.v != "auto" {
				if l, ok := evalLength(mv.v, lenCtx{ctx.style.font, ctx.room, ctx.style.rem, ctx.style.win}); ok {
					info.margins += l.v
				}
			}
		}
		// Derive outer width from flex-basis, else width.
		bv := p[pBasis]
		if !bv.set || bv.v == "" || bv.v == "auto" || bv.v == "content" {
			bv = p[pWidth]
		}
		if bv.set && bv.v != "" && bv.v != "auto" && bv.v != "content" && !globalWords[bv.v] && bv.v != opaqueValue && bv.v != opaqueMore {
			if l, ok := evalLength(bv.v, lenCtx{ctx.style.font, ctx.room, ctx.style.rem, ctx.style.win}); ok && l.v >= 0 {
				wpx := l.v
				if p[pBoxSizing].v != "border-box" {
					for _, pp := range [2]prop{pPadLeft, pPadRight} {
						if pv := p[pp]; pv.set && pv.v != "" {
							if pl, ok2 := evalLength(pv.v, lenCtx{ctx.style.font, ctx.room, ctx.style.rem, ctx.style.win}); ok2 {
								wpx += max(0, pl.v)
							}
						}
					}
				}
				info.basis, info.hasBasis = wpx, true
			}
		}
		ctx.items = append(ctx.items, info)
	}
}

// deriveItemWidth clamps c.clipW and c.wide for a cutting box that is a flex item or grid
// cell whose width comes from its container.
func (w *walker) deriveItemWidth(n *html.Node, c *computed) {
	ctx := w.container
	if ctx == nil || c.outOfFlow() {
		return
	}
	if ctx.grid {
		if ctx.tracks != nil && ctx.roomKnown && c.own[pPlace] == "" {
			trackW := ctx.tracks[ctx.colIdx%len(ctx.tracks)]
			ctx.colIdx++
			if c.hard(pOverflowX) {
				clampBoxWidth(c, trackW, trackW)
			}
			return
		}
		if c.own[pPlace] == "" {
			ctx.colIdx++
		}
		return
	}
	if ctx.wraps || !c.hard(pOverflowX) {
		return
	}
	w.readFlexItems(ctx)
	selfIdx := -1
	for i := range ctx.items {
		if ctx.items[i].n == n {
			selfIdx = i
			break
		}
	}
	if selfIdx < 0 {
		return
	}
	self := ctx.items[selfIdx]
	if self.grow < 0 || self.shrink < 0 {
		return
	}
	// Fixed basis without grow applies even when container width is not fixed.
	if self.grow == 0 && self.shrink == 0 && self.hasBasis {
		hi := self.basis
		if mw, st := c.px(pMinWidth, ctx.room); st == lenKnown {
			hi = max(hi, mw)
		}
		clampBoxWidth(c, hi, hi)
		return
	}
	if !ctx.roomKnown {
		return
	}
	gaps := ctx.gapX * float64(max(0, len(ctx.items)-1))
	otherKnown, allOthersKnown, totalOtherGrow := 0.0, true, 0.0
	allZeroBasis := true
	allOthersClip := true
	for i, s := range ctx.items {
		if i == selfIdx {
			continue
		}
		if s.grow < 0 {
			allOthersKnown = false
			continue
		}
		totalOtherGrow += s.grow
		if s.hasBasis {
			otherKnown += s.basis + s.margins
			if s.basis != 0 {
				allZeroBasis = false
			}
		} else {
			allOthersKnown = false
		}
		if !s.clips {
			allOthersClip = false
		}
	}
	leftover := max(0, ctx.room-gaps-otherKnown-self.margins)
	ownW, hasOwnW := 0.0, false
	if v, st := c.px(pWidth, ctx.room); st == lenKnown {
		ownW, hasOwnW = v, true
		if c.own[pBoxSizing] != "border-box" {
			ownW += c.pad(pPadLeft) + c.pad(pPadRight)
		}
	}
	var lo, hi float64
	ok := false
	switch {
	case self.grow == 0 && self.hasBasis:
		hi = self.basis
		if self.shrink > 0 {
			hi = min(hi, ctx.room)
			if allOthersKnown && totalOtherGrow == 0 {
				hi = min(hi, leftover)
			}
		}
		if mw, st := c.px(pMinWidth, ctx.room); st == lenKnown {
			hi = max(hi, mw)
		}
		lo, ok = hi, true
	case self.grow > 0 && totalOtherGrow == 0 && allOthersKnown:
		// Lone growing item fills the remaining room.
		bw := leftover
		if self.hasBasis {
			bw = max(self.basis, leftover)
		}
		lo, hi, ok = bw, bw, true
	case self.grow > 0 && totalOtherGrow > 0 && allOthersKnown && allZeroBasis && allOthersClip && self.hasBasis && self.basis == 0:
		// Growing items all starting from 0 basis with overflow:hidden share the row room.
		avail := max(0, ctx.room-gaps-self.margins-otherKnown)
		share := avail * self.grow / (self.grow + totalOtherGrow)
		lo, hi, ok = share, share, true
	case self.grow > 0 && hasOwnW && allOthersKnown:
		// Growing item with explicit width next to known items/gaps.
		rem := max(0, ctx.room-gaps-otherKnown-self.margins-ownW)
		lo, hi, ok = ownW, ownW+rem, true
	case self.grow > 0 && hasOwnW:
		lo, hi, ok = ownW, max(ownW, ctx.room), true
	case self.grow > 0:
		hi, lo, ok = leftover, 0, true
		if self.hasBasis {
			lo = min(self.basis, leftover)
		}
	}
	if !ok {
		return
	}
	clampBoxWidth(c, lo, hi)
}

// clampBoxWidth applies derived [lo, hi] border-box width bounds to a cutting box.
func clampBoxWidth(c *computed, lo, hi float64) {
	padX := c.pad(pPadLeft) + c.pad(pPadRight)
	if hi < c.clipW {
		c.clipW = hi
	}
	target := lo
	if lo < hi && lo == 0 {
		target = hi
	}
	if target < c.clipW {
		c.clipW = target
	}
	if inner := max(0, target-padX); inner < c.wide || (c.own[pWidth] == "" && target > 0) {
		c.wide = inner
		c.slim = min(c.slim, inner)
	}
}
