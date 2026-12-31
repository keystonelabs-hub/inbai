// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// This file reads what clip-path shows of an element in a line, such as a link. A browser takes
// the shape to be in the part of the element on its first line, and shows nothing of the lines
// after that one. How wide that part is goes with the text in it. A word that may be on a later
// line, or outside the shape, is left out.

// textBox is how high the box of a line of text is, times the font size.
const textBox = 1.15

// strip is what is shown of an element in a line, and how far the text in it has come.
type strip struct {
	trim  *trim
	outer *strip // the one around it

	aside bool // its text does not go on to the right in the order that it is written in
	one   bool // no line ends in the element itself
	late  bool // there is something on the line before it, and no space after that

	long, full float64 // how wide the text in it is at least and at most on one line, or 0 when that is not known

	flat, x, y float64 // flow.flat, x and y where it starts, and then where its first word does
	start      float64 // how much of the line is full before it, at the most
	set        bool    // its first word is placed
	shut       bool    // what is read now can be below its first line

	// Where the last word is, from the start of the text in the strip: its middle and its end,
	// with letters as narrow and as wide as they can be.
	least, most wordSpot
}

// wordSpot is where the middle and the end of a word are.
type wordSpot struct{ mid, end float64 }

// strips notes what clip-path shows of an element that is a part of a line.
func (c *computed) strips(tag string) {
	c.strip = nil
	v := c.own[pClipPath]
	if v == "" || v == "none" || v == opaqueValue || globalWords[v] || c.boxed(tag) || c.noBox(tag) || pictures[tag] || tag == "br" {
		return
	}
	of := *c
	of.trim = nil
	of.minH = c.pad(pPadTop) + c.pad(pPadBottom) + textBox*c.font
	of.maxH, of.heightBy = of.minH, rates{}
	c.strip = &trim{shape: v, said: c.sheet.shapeOf(v), tag: tag, of: &of, wide: tall{px: infinite}}
	c.strip.first = c.strip.at(nil)
}

// unread is true for an element whose shape cannot be looked at where it stands: a part of a line
// that is a box in another style of it, or one in a line that is not followed.
func (c *computed) unread(tag string, item, on bool) bool {
	in := !item && !c.boxed(tag)
	return c.strip != nil && (!in || !on || c.strip.said.none) || c.trim != nil && in
}

// strip starts the element n in a line, which has a shape. at is where that line was before.
func (w *walker) strip(n *html.Node, c *computed, at *flow, depth int) {
	f := &w.flow
	s := &strip{trim: c.strip, outer: f.strip, one: c.nowrap, late: at.line > 0 && !at.gap, flat: f.flat, y: f.y}
	s.aside = c.rtl || c.facing.letters || c.spacing < 0 || c.sheet.widens || c.scaled || c.facing.turned
	if !s.aside {
		if s.long, s.full = w.long(n, c, depth); !s.one && !f.fitsLine(f.flat+s.full) {
			s.long, s.full = 0, 0
		}
	}
	s.aside = s.aside || c.align == "justify" && s.full == 0
	f.strip = s
}

// long is how wide what is in the element n is at least and at most when all of it is on one line,
// or 0 when that is not known.
func (w *walker) long(n *html.Node, c *computed, depth int) (least, most float64) {
	if w.sheet.missed || breaksInside(n, c) {
		return 0, 0
	}
	in := unfit
	if ok := w.widths(depth, func() { in = w.fitIn(n, c, depth) }); !ok || in == unfit || in.less != 0 || in.share {
		return 0, 0
	}
	return in.low, in.most
}

// breaksInside is true for an element that can have more than one line, whatever room it has.
func breaksInside(n *html.Node, c *computed) bool {
	for ch := range n.Descendants() {
		if ch.Type == html.ElementNode && (ch.Data == "br" || layoutOf(ch.Data, "") != layoutInline) ||
			ch.Type == html.TextNode && c.space != spaceNormal && strings.Contains(ch.Data, "\n") {
			return true
		}
	}
	return false
}

// leave is the strip around s.
func (s *strip) leave() *strip {
	if s == nil {
		return nil
	}
	return s.outer
}

// fitsLine is true when the line has room for something that ends at end.
func (f *flow) fitsLine(end float64) bool { return end+f.less <= f.space() && !f.hazy && !f.tight }

// shutStrips notes that what comes next is not in the first line of the elements around it.
func (f *flow) shutStrips() { f.strip = f.strip.end() }

func (s *strip) end() *strip {
	if s == nil {
		return nil
	}
	at := *s
	at.shut, at.outer = true, s.outer.end()
	return &at
}

// put notes that a word, or a picture, w wide has just been put on the line. wraps is true when
// it can be on a line after the one of the word before it.
func (s *strip) put(f *flow, w float64, wraps bool) *strip {
	if s == nil {
		return nil
	}
	at := *s
	at.outer = s.outer.put(f, w, wraps)
	if at.one = s.one && !wraps; !s.set {
		at.set, at.x, at.y, at.start = true, f.x-w, f.y, s.flat
		if s.late && f.gap && (f.y != s.y || !f.fitsLine(f.flat)) { // the space in it can be on the line before
			at.shut = true
		}
		if f.y != s.y {
			at.start = f.x - w - f.from()
		}
	} else if f.y != s.y || !at.one && !f.fitsLine(s.start+f.flat-s.flat) {
		at.shut = true
	}
	at.least, at.most = wordSpot{f.x - at.x - w/2, f.x - at.x}, wordSpot{f.flat - s.flat - w/2, f.flat - s.flat}
	return &at
}

// inStrips is true when the word that was put last is in the shapes of the elements around it.
// font is its size, or 0 for a picture.
func (f *flow) inStrips(font float64) bool {
	for s := f.strip; s != nil; s = s.outer {
		if s.shut || !s.set {
			return false
		}
		for t := s.trim; t != nil; t = t.next {
			if !s.shows(t, font, f.space()) {
				return false
			}
		}
	}
	return true
}

// cutWords holds the words that are outside the shape of an element in a line in one of the windows
// that a message is read in. Such a word is left out in all of them: what is on a line goes with
// the window, and the rest of the line is the same in each.
type cutWords struct {
	n     *html.Node // the text being read
	late  []cutWord  // the words found in this reading
	words map[cutWord]bool
}

// cutWord is where a word starts in a text.
type cutWord struct {
	n  *html.Node
	at int
}

// add notes the words in late, and returns whether one of them is new.
func (p *cutWords) add(late []cutWord) (grown bool) {
	for _, at := range late {
		grown = grown || !p.words[at]
		p.words[at] = true
	}
	return grown
}

// wordInStrips is inStrips for the word at start in the text that is being read.
func (f *flow) wordInStrips(start int, font float64) bool {
	if f.strip == nil {
		return true
	}
	p := f.cutOff
	if p != nil && p.words[cutWord{p.n, start}] {
		return false
	}
	ok := f.inStrips(font)
	if !ok && p != nil {
		p.late = append(p.late, cutWord{p.n, start})
	}
	return ok
}

// shows is true when the word is in the shape t. room is how wide a line is.
func (s *strip) shows(t *trim, font, room float64) bool {
	c := t.of
	if t.said.none {
		return false
	}
	if font == 0 {
		font = c.font
	}
	// The letters stand on one line, whatever their size is.
	mid, near := c.pad(pPadTop)+0.93*c.font-0.355*font, 0.25*font
	left := c.pad(pPadLeft)
	pads := left + c.pad(pPadRight)
	for i, at := range [...]wordSpot{s.least, s.most} {
		wides := []float64{at.end, max(at.end, room)}
		if s.full > 0 {
			if wides = wides[:1]; i == 0 {
				wides[0] = max(at.end, s.long)
			} else {
				wides[0] = max(at.end, s.full)
			}
		}
		for _, w := range wides {
			b := frame{tall{px: w + pads}, tall{px: c.minH}}
			is := t.sides(b)
			if t.said.slanted() && !t.squares(b, &is, mid) {
				return false
			}
			const edge = 0.5
			top, right := is.top.px+c.win.drift(is.top.by), is.right.px-c.win.dip(is.right.by)
			bottom, start := is.bottom.px-c.win.dip(is.bottom.by), is.left.px+c.win.drift(is.left.by)
			cutsX := start > edge || right < b.wide.px-edge
			if mid-near < top && top > edge || mid+near > bottom && bottom < b.high.px-edge {
				return false
			}
			if x := left + at.mid; cutsX && (s.aside || x < start || x > right) {
				return false
			}
		}
	}
	return true
}

// squares is true when a round shape in the box b is about as wide as is says where a line stands
// that has its middle at mid, and when a polygon is a box. It makes is as wide as it is there.
func (t *trim) squares(b frame, is *sides, mid float64) bool {
	if t.said.name == "polygon" {
		at, ok := t.corners(b)
		return ok && partOfBox(at) > 0.999
	}
	y, down := (is.top.px+is.bottom.px)/2, (is.bottom.px-is.top.px)/2
	off := math.Abs(mid-y) / down
	if !(off < 1) {
		return false
	}
	less := (is.right.px - is.left.px) / 2 * (1 - math.Sqrt(1-off*off))
	is.left.px, is.right.px = is.left.px+less, is.right.px-less
	return true
}

// inPlace notes what the element in a line with the style c, which has just been started, does to
// the place of what is in it, when it is not where the text goes on.
func (f *flow) inPlace(c *computed, tag string) {
	if f.strip == nil {
		return
	}
	v := c.own[pVAlign]
	down, downBy := c.offsetIn(-1, rates{}, true)
	if tag == "wbr" || v != "" && v != "baseline" || c.own[pPosition] == "relative" && (c.shifted() || down != 0 || downBy != (rates{})) ||
		min(c.pad(pMarginLeft), c.pad(pMarginRight)) < 0 || c.unsure(pMarginLeft) || c.unsure(pMarginRight) {
		f.shutStrips()
	}
}

// cost is what it takes to look for size bytes of text in the shapes, in steps.
func (s *strip) cost(size int) (steps int) {
	for ; s != nil; s = s.outer {
		for t := s.trim; t != nil; t = t.next {
			steps += 1 + size/8*(1+len(t.shape)/16)
		}
	}
	return steps
}

// shapesLines is true for the style of an element that can be a part of a line and has a shape.
func shapesLines(decls []decl) bool {
	shaped := false
	for _, d := range decls {
		switch d.p {
		case pClipPath:
			shaped = d.v != "none"
		case pDisplay:
			if layoutOf("span", d.v) != layoutInline {
				return false
			}
		case pFloat:
			if d.v == "left" || d.v == "right" {
				return false
			}
		case pPosition:
			if d.v == "absolute" || d.v == "fixed" {
				return false
			}
		}
	}
	return shaped
}

// findLines notes each box in doc with an element in its lines that can have a shape, for those
// lines have to be followed. It returns whether there is one.
func (sh *sheet) findLines(doc *html.Node, m *matcher) (found bool) {
	moving := false // an animation gives an element a shape
	for _, steps := range sh.steps {
		moving = moving || slices.ContainsFunc(steps, func(s step) bool { return shapesLines(s.r.decls) })
	}
	shaped := map[*rule]bool{}
	for _, r := range sh.inUse {
		if shapesLines(r.decls) || moving && r.moves {
			shaped[r] = true
		}
	}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.Namespace != "" || layoutOf(n.Data, "") != layoutInline || pictures[n.Data] {
			continue
		}
		is := false
		if style, ok := attrOf(n, "style"); ok && (moving || mayAsk(style)) {
			decls := sh.define(parseDecls(stripComments(style), nil))
			is = shapesLines(decls) || moving && slices.ContainsFunc(decls, func(d decl) bool { return d.p == pMotion })
		}
		if len(shaped) > 0 && !is {
			sh.each(n, func(list []ruleSel) {
				if m.pay(1 + len(list)/8) {
					is = is || slices.ContainsFunc(list, func(rs ruleSel) bool { return shaped[rs.r] })
				}
			})
		}
		if !is {
			continue
		}
		box := n.Parent
		for box != nil && layoutOf(box.Data, "") == layoutInline && m.pay(1) {
			box = box.Parent
		}
		if box == nil {
			continue
		}
		if found = true; sh.lines == nil {
			sh.lines = map[*html.Node]bool{}
		}
		sh.lines[box] = true
		for up := box; up != nil && m.pay(1); up = up.Parent { // how wide a cell is goes with the tables around it
			if up.Data == "table" {
				box = up
			}
		}
		sh.lines[box] = true
	}
	return found
}
