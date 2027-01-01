// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"

	"golang.org/x/net/html"
)

// A line is as high as what stands on it. Its letters stand at one place, and each piece of
// text, picture and box on it reaches some way above that place and some way below it. A
// piece that is raised or lowered reaches further, and so does one in a larger font. The
// line is as high as the furthest reach above and the furthest reach below together.

// standing is how an element is placed on its line.
type standing uint8

const (
	standLine       standing = iota // where the letters around it stand, or raised from there
	standTextTop                    // its top at the top of the letters around it
	standTextBottom                 // its bottom at their bottom
	standMiddle                     // its middle at the middle of their small letters
	standTop                        // at the top of the line
	standBottom                     // at the bottom of the line
	standAny                        // not known
)

// stand is where an element stands on its line: see computed.stands.
type stand struct {
	kind   standing
	raised bool    // it or an element around it in the line is raised or lowered
	out    float64 // how far above the letters of the block those of the element around it stand
	shift  float64 // how far it is raised from there
	// How far the letters of the element around it reach up and down, and half the height
	// of its small letters.
	top, bottom, mid float64

	// The same for the text of the element itself.
	text  standing
	lifts bool
	up    float64
	half  float64 // half of how much further its letters reach up than down
	rough float64 // how far off that can be
	asc   float64 // how far its letters reach up
	desc  float64 // and down
}

// reachesOf is how far the letters of a font of set reach above and below the place where
// they stand, half the difference, and how far off that half can be.
func reachesOf(set families, font float64, weights uint8) (asc, desc, half, rough float64) {
	lo, hi := infinite, -infinite
	n := 0.0
	for _, p := range lineParts {
		if set&(1<<p.of) == 0 || (p.weights != 0 && p.weights&weights == 0) {
			continue
		}
		for _, dots := range [...]float64{1, 2, 1 << 20} {
			round := func(v float64) float64 { return math.Round(v*font*dots/unitsPerEm) / dots }
			up, down := round(p.up), round(p.down)
			if p.grown {
				up += math.Round((up+down)*0.15*dots) / dots
			}
			lo, hi = min(lo, (up-down)/2), max(hi, (up-down)/2)
			asc, desc, n = asc+up, desc+down, n+1
		}
	}
	if set == 0 || n == 0 {
		return 0.95 * font, 0.27 * font, 0.34 * font, 0.08*font + 0.5
	}
	return asc / n, desc / n, (lo + hi) / 2, (hi - lo) / 2
}

// stands works out where the element n stands on its line, from its vertical-align.
func (c *computed) stands(n *html.Node, parent *computed) {
	s := stand{top: parent.stand.asc, bottom: parent.stand.desc, mid: parent.font / 4}
	s.asc, s.desc, s.half, s.rough = reachesOf(c.typeface.set, c.font, c.typeface.weights)
	around := standLine
	if n.Parent != nil && n.Parent.Type == html.ElementNode && !parent.boxed(n.Parent.Data) {
		s.out, s.raised, around = parent.stand.up, parent.stand.lifts, parent.stand.text
		s.rough = max(s.rough, parent.stand.rough)
	}
	v := c.own[pVAlign]
	if v == "" {
		switch n.Data {
		case "sub":
			v = "sub"
		case "sup":
			v = "super"
		}
	}
	h := c.lineHeight()
	switch v {
	case "", "baseline":
	case "sub":
		s.shift = -(parent.font/5 + 1)
	case "super":
		s.shift = parent.font/3 + 1
	case "text-top":
		s.kind = standTextTop
	case "text-bottom":
		s.kind = standTextBottom
	case "middle":
		s.kind = standMiddle
	case "top":
		s.kind = standTop
	case "bottom":
		s.kind = standBottom
	default:
		l, ok := evalLength(v, lenCtx{c.font, h, c.rem, c.win})
		if !ok || (l.unitless && l.v != 0) || c.rateOf(v, c.lineBy(), true, false) != (rates{}) {
			s.kind = standAny
		} else {
			s.shift = l.v
		}
	}
	if s.shift != 0 && (c.fontUnknown || parent.fontUnknown || c.fontBy != (rates{}) || parent.fontBy != (rates{})) {
		s.kind = standAny
	}
	switch {
	case around == standLine:
	case s.kind == standLine && s.shift == 0 && around != standAny: // it stands where the element around it does
		s.kind = around
	default:
		s.kind = standAny
	}
	s.text = standLine
	switch s.kind {
	case standLine:
		s.up, s.lifts = s.out+s.shift, s.raised || s.shift != 0
		s.raised = s.lifts
	case standTextTop:
		s.up, s.lifts, s.raised = s.out+s.top-(h/2+s.half), true, true
	case standTextBottom:
		s.up, s.lifts, s.raised = s.out-s.bottom+(h/2-s.half), true, true
	case standMiddle:
		s.up, s.lifts = s.out+s.mid-s.half, s.raised
	default:
		s.text = s.kind
	}
	if c.boxed(n.Data) { // its text is on lines of its own
		s.text, s.lifts, s.up = standLine, false, 0
	}
	c.stand = s
}

// or makes s hold for another style of the element too.
func (s *stand) or(o *stand) {
	if o.kind != s.kind || o.shift != s.shift || o.out != s.out {
		s.kind, s.raised = standAny, true
	}
	if o.text != s.text || o.lifts != s.lifts || (s.lifts && o.up != s.up) {
		s.text, s.lifts = standAny, true
	}
	s.rough = max(s.rough, o.rough)
}

// stood is how far what stands on the current line reaches above and below the place where
// its letters stand.
type stood struct {
	begun    bool
	boxes    bool       // a picture or a box is on it
	raised   bool       // something on it is raised or lowered, so it is as high as up and down together
	hangs    bool       // a table on it can reach far below the letters
	up, down float64    // with what the block itself asks for
	low      float64    // how high the highest thing is that stands at the bottom of the line
	rough    float64    // how far off up and down can be
	more     float64    // how much further up something can reach, when its height is not known
	told     float64    // how much of rough the rate of the line has
	room     float64    // how much the rate of the line has for a box whose baseline is not known
	ends     [2]upDown  // up and down with each box that can stand in two places in the one, and in the other
	end      int        // which of the two is noted now, from 1, or 0 for both
	runs     int        // how many times something raised comes after something that is not
	plain    bool       // the last thing on it is not raised
	text     [3]float64 // how far its text reaches up and down, and how high the highest of it is
	own      upDown     // up and down with only what is on the line, without what the block asks for
	asked    lineAsk    // what the block and the elements around what is on it ask for
	ownHigh  float64    // how high the highest thing is that stands at the top or the bottom of the line

	// For the words that are shown on it: see closes.
	id     uint32
	first  float64 // where the letters stood when the first of them was placed
	before float64 // and what more was
	sunk   float64 // how far down the lowest text reaches in a box at the bottom of the line
	sunkIn float64 // and how high that box is
	win    *window
}

// lineAsk is how far the block or the elements in the line around a piece of text reach above and
// below the place where the letters stand. Each of them asks for that much room on every line
// that has a part of it, also when only smaller text is on the line.
type lineAsk struct {
	upDown
	high float64 // the line height of the highest of them
}

// upDown is how far something reaches above and below the place where the letters stand.
type upDown struct{ up, down float64 }

// lineLog is kept for all the copies of a flow. done are the lines that ended with their
// letters further down than where words on them were taken to stand: see walker.lineEnds.
type lineLog struct {
	n    uint32
	done []doneLine
	aged bool // the message can look otherwise when it is read the way old pages are read
	old  bool // it is an old page, where a table also forgets the letters around it: see aged.go
}

type doneLine struct {
	id     uint32
	base   float64 // where its letters stand, from its top
	high   float64 // how high it is
	more   float64 // how much further down that can be
	bottom float64 // the lower edge of what is shown, and how fast it moves
	by     edgeRate
	win    *window
}

// onLine is the line a piece of text is on and where it was taken to stand there.
type onLine struct {
	id   uint32
	base float64
	kind standing // standBottom for text that stands at the bottom of the line, standTop for text that stays
}

const (
	sameReach = 0.01 // lengths that differ by less are the same
)

// fresh starts a line.
func (f *flow) fresh() {
	f.breaks, f.groups, f.glued, f.bound, f.paired, f.stood = false, false, false, false, false, stood{first: infinite, sunk: -infinite}
	if f.lines != nil {
		f.lines.n++
		f.stood.id = f.lines.n
	}
}

// base is how far below the top of the line its letters stand.
func (s *stood) base() float64 { return max(s.up, s.low-s.down) }

// begin is the line, which starts as high as the block asks for.
func (f *flow) begin() *stood {
	s := &f.stood
	if !s.begun {
		s.begun, s.up, s.down, s.plain = true, f.strut[0], f.strut[1], true
		s.text = [3]float64{f.strut[0], f.strut[1], 0}
		s.own = upDown{-infinite, -infinite}
	}
	a := &f.asks[0]
	s.up, s.down = max(s.up, a.up), max(s.down, a.down)
	s.asked = lineAsk{upDown{max(s.asked.up, a.up), max(s.asked.down, a.down)}, max(s.asked.high, a.high)}
	return s
}

// reaches notes something h high on the line that reaches up above the place of the letters.
func (f *flow) reaches(kind standing, up, h, rough float64, raised bool) {
	s := f.begin()
	f.owns(kind, up, h)
	switch kind {
	case standTop:
	case standBottom:
		s.low = max(s.low, h)
	case standAny:
		s.raised, s.more = true, unknownPx
	default:
		// What reaches as far as the block asks for leaves the line as high as it is. What
		// reaches further, or can, makes it higher by a length that can be a little off.
		same := math.Abs(up-f.strut[0]) <= sameReach && math.Abs(h-up-f.strut[1]) <= sameReach
		if r := max(rough, f.strut[2]); !same && (up+r > f.strut[0] || h-up+r > f.strut[1]) {
			s.rough = max(s.rough, r)
		}
		if raised && s.plain && !f.one {
			if s.runs++; s.runs > 1 {
				// In another font, what is before it can be on the line above. The two lines
				// are then higher together, by no more than what either adds to a line.
				own, both := max(up, f.strut[0]), max(h-up, f.strut[1])
				line := f.strut[0] + f.strut[1]
				f.lineBy[2].hi += max(0, min(own+both-max(h, line), min(s.up, own)+min(s.down, both)-line))
			}
		}
		for i := range s.ends {
			if e := &s.ends[i]; s.end == 0 || s.end == i+1 {
				e.up, e.down = max(e.up, up), max(e.down, h-up)
			}
		}
		s.up, s.down = max(s.up, up), max(s.down, h-up)
		s.raised, s.plain = s.raised || raised, !raised
	}
	f.rises()
}

// rises makes a line with something raised on it as high as all on it reaches.
func (f *flow) rises() {
	s := &f.stood
	if !s.raised || f.line == 0 {
		return
	}
	// The line is taken to be as high as it is at least, and can be higher.
	f.line, f.lineSrc = max(f.line, s.up+s.down-2*s.rough), nil
	rough := 4 * s.rough
	if s.more > 0 || f.lineBy[0] != (rate{}) || f.lineBy[1] != (rate{}) {
		rough = unknownPx
	}
	if rough > s.told {
		f.lineBy[2].hi += rough - s.told
		s.told = rough
	}
}

// unsaid is how much higher the line can be than it is taken to be, when a picture or a box
// stands on it. It stands where the letters would, and the block asks for the room they have
// below that place even when there are none. A mail app that reads the message the way old
// pages are read leaves that room out.
func (f *flow) unsaid() float64 {
	s := &f.stood
	if !s.begun || (f.line == 0 && !s.boxes) || f.cut.bottom >= infinite {
		return 0
	}
	high := 0.0
	for _, e := range s.ends {
		high = max(high, max(e.up, s.asked.up)+max(e.down, s.asked.down))
	}
	return max(0, high-f.line-s.told-s.room)
}

// asksFor notes the element c in the line, which starts here, for the text in it.
func (f *flow) asksFor(c *computed, tag string) {
	st := &c.stand
	if f.aged || c.noBox(tag) || noLetters(tag) {
		return
	}
	a := &f.asks[0]
	if st.text != standLine {
		a = &f.asks[1]
	}
	h := c.lineHeight()
	if set := c.fonts(); !c.lineSaid && set != 0 {
		h = reachOf(set, c.font, c.typeface.weights).lo // the letters ask for more themselves
	}
	up := st.up + h/2 + st.half
	a.up, a.down, a.high = max(a.up, up), max(a.down, h-up), max(a.high, h)
}

// excess is how much lower the line can be than it is taken to be. A mail app that reads the
// message the way old pages are read counts only what is on the line, not the room that the
// block asks for.
func (f *flow) excess() float64 {
	if !f.aged || f.cut.top <= -infinite {
		return 0
	}
	return f.over()
}

// over is how much higher the line is than what is on it.
func (f *flow) over() float64 {
	s := &f.stood
	if !s.begun || f.line == 0 {
		return 0
	}
	return max(0, f.line-max(0, s.ownHigh, s.own.up+s.own.down)-f.bare)
}

// sunkBy is how much further up text of c can stand than y in such a mail app. Its line is h high.
func (f *flow) sunkBy(c *computed, h, y float64) float64 {
	switch {
	case !f.aged || !f.stood.begun || f.cut.top <= -infinite:
		return 0
	case c.stand.text == standBottom: // it moves with the lower end of the line
		return max(0, min(f.excess(), y-f.y))
	case c.stand.text != standLine:
		return 0
	}
	low := c.leastHigh(h)
	own := c.stand.up + low/2 + c.stand.half
	return max(0, y+(h-low)/2-f.y-max(0, f.stood.own.up-own))
}

// owns notes something h high for excess. It reaches up above the place of the letters.
func (f *flow) owns(kind standing, up, h float64) {
	s := &f.stood
	switch {
	case h <= 0, kind == standAny:
	case kind == standTop, kind == standBottom:
		s.ownHigh = max(s.ownHigh, h)
	default:
		s.own.up, s.own.down = max(s.own.up, up), max(s.own.down, h-up)
	}
}

// leastHigh is how high text of c, which is h high, can be in such a mail app. There a table does
// not take over the line height that is said outside it, so the font says how high its lines
// are, and letters without a size take up no room.
func (c *computed) leastHigh(h float64) float64 {
	switch {
	case c.lineSaid:
		return h
	case c.font == 0:
		return 0
	case c.typeface.set == 0:
		return h
	}
	return min(h, reachOf(c.typeface.set, c.font, c.typeface.weights).lo)
}

// lowerThanBlock is true for text of c, which is h high, when a line with only that text on it is
// lower there than the lines of the block.
func (c *computed) lowerThanBlock(h float64) bool {
	if b := &c.block; b.set != 0 {
		h = min(h, reachOf(b.set, b.font, b.weights).lo)
	}
	return c.leastHigh(h) < h-sameReach
}

// liftedLine is how high a line is with only text of c on it, which is h high.
func (f *flow) liftedLine(c *computed, h float64) float64 {
	st := &c.stand
	if !st.lifts || st.text != standLine {
		return h
	}
	own := c.raisedHigh(h)
	up := st.up + own/2 + st.half
	return max(h, max(up, f.strut[0])+max(own-up, f.strut[1]))
}

// raisedHigh is how high raised text of c is by itself, on a line that is h high with it. A
// height that the style leaves to the font is that of its own letters, which can be smaller
// than those of the block.
func (c *computed) raisedHigh(h float64) float64 {
	if st := &c.stand; !st.lifts || st.text != standLine || c.lineSaid || c.typeface.set == 0 {
		return h
	}
	return min(h, reachOf(c.typeface.set, c.font, c.typeface.weights).hi)
}

// letters notes text of c on the line, which is h high and was put at y, and returns where
// it stands.
func (f *flow) letters(c *computed, h, y float64) float64 {
	st := &c.stand
	h = c.raisedHigh(h)
	up := st.up + h/2 + st.half
	lifts := st.lifts
	s, in := f.begin(), &f.asks[1]
	asks := max(h, f.line)+sameReach < s.asked.high // the line is not as high yet as is asked for
	if st.text == standLine && (c.lineSaid && c.font != c.block.font || asks) {
		// With a line height of its own, or "normal", text can leave the line higher than the
		// text itself asks for: the block asks for its own height on each of its lines, and
		// letters of another size can reach further up or down than those of the block.
		t := &s.text
		t[0], t[1], t[2] = max(t[0], up, s.asked.up), max(t[1], h-up, s.asked.down), max(t[2], h)
		lifts = lifts || t[0]+t[1] > max(t[2], f.line)+sameReach
	}
	part, below := h, up // how high the part of the line is that it is in, and where its letters stand in that
	if st.text == standTop || st.text == standBottom {
		if in.high > h+sameReach {
			part, below = in.up+in.down, in.up
			f.line, f.lineSrc = max(f.line, part), nil
			s.raised = true
		}
		if line := max(part, f.line, s.asked.high); part+sameReach < line {
			s.raised = true // the line is as high as something else on it, or as the block asks for
		}
	}
	own, high := s.own, s.ownHigh
	f.reaches(st.text, up, part, st.rough, lifts)
	low := h
	if f.aged {
		low = c.leastHigh(h)
	} else if f.lines != nil && c.lowerThanBlock(h) {
		f.lines.aged = true
	}
	if low < part {
		s.own, s.ownHigh = own, high
		f.owns(st.text, up-(h-low)/2, low)
	}
	switch {
	case !s.raised && (!s.hangs || st.text != standLine):
		return y
	case st.text == standLine:
		return f.y + s.base() - up
	case st.text == standTop:
		return f.y + below - up
	case st.text == standBottom:
		return f.y + f.line - part + below - up
	}
	return y
}

// box notes a picture or a box on the line with the style c. It is h high, and the letters
// in it stand base above its lower end. more is how much higher it can be.
func (f *flow) box(c *computed, h, base, more float64) (up float64) {
	st := &c.stand
	switch st.kind {
	case standLine:
		up = st.out + st.shift + h - base
	case standTextTop:
		up = st.out + st.top
	case standTextBottom:
		up = h - st.bottom + st.out
	case standMiddle:
		up = st.out + st.mid + h/2
	}
	f.reaches(st.kind, up, h, st.rough, st.raised)
	f.stood.boxes = true
	if st.kind != standTop && more > 0 {
		f.stood.more = max(f.stood.more, more)
	}
	return up
}

// noLetters is true for an element in a line that has no letters of its own.
func noLetters(tag string) bool {
	switch tag {
	case "img", "br", "wbr", "svg", "video", "audio", "canvas", "iframe", "object", "embed":
		return true
	}
	return false
}

// span notes an element in the line that ends here: it reaches as far as its own font and
// line height say, also when nothing is in it. was is the line it started on.
func (f *flow) span(c *computed, tag string, was *stood) {
	st := &c.stand
	if !f.on || (!st.lifts && st.text != standAny) {
		return
	}
	switch tag {
	case "input", "select", "textarea": // how high a field is, is not known
		f.box(c, 0, 0, unknownPx)
		return
	}
	if noLetters(tag) {
		return
	}
	if was.id != f.stood.id && f.line == 0 && !f.stood.begun {
		return // a line ended in it, and nothing of it is on this one
	}
	own, high := f.begin().own, f.stood.ownHigh
	f.letters(c, c.lineHeight(), 0)
	f.stood.own, f.stood.ownHigh = own, high // nothing is in it, or that is noted already
}

// shown is the line that a word with the style c is on. seen is true when it is shown.
func (f *flow) shown(c *computed, seen bool) onLine {
	s := &f.stood
	on := onLine{id: s.id, base: s.base()}
	switch c.stand.text {
	case standTop:
		on.kind = standTop
		return on
	case standBottom:
		if on.kind, on.base = standBottom, f.line; seen {
			s.first, s.win = -infinite, c.win // it goes down with the lower end of the line
		}
		return on
	}
	if seen && math.IsInf(s.first, 1) {
		s.first, s.before, s.win = on.base, s.more, c.win
	}
	return on
}

// strutTiny is true in a block whose own lines have next to no height.
func (f *flow) strutTiny() bool { return !f.on || f.strut[0]+f.strut[1] <= tinyPx }

// lineStart starts the lines of the box c, which was entered at p.
func (f *flow) lineStart(c *computed, p *place) {
	if !c.outOfFlow() {
		p.before.stood, p.before.last, p.before.head = f.stood, f.last, f.head
	}
	p.before.late = f.late
	h, _, _ := c.line(c.fonts())
	f.strut = [3]float64{h/2 + c.stand.half, h/2 - c.stand.half, c.stand.rough}
	if f.aged { // only what is on a line counts
		h, f.strut = 0, [3]float64{2: c.stand.rough}
	}
	f.asks = [2]lineAsk{{upDown{f.strut[0], f.strut[1]}, h}}
	f.last, f.head, f.late, f.mixed, f.inBox = -infinite, -infinite, false, false, onLine{}
	f.fresh()
}

// sits notes a box that stands in a line and is h high. Its last line has its letters base
// above the lower end of the box, and deep is where the lowest text is that is shown in it.
// With told, the letters around it stand between base and head.
func (f *flow) sits(c *computed, tag string, h, base, head, deep float64, told bool) {
	var up float64
	plain := c.kids == kidsFlow && c.scale() == 1
	switch tag {
	case "table", "button", "input", "select", "textarea", "fieldset":
		plain = false
	}
	if d := c.own[pDisplay]; d != "inline-block" && (d != "" || tag != "img") {
		plain = false
	}
	flows := func(v string) bool { return v == "" || v == "visible" }
	low, high, ok := base, head, told
	if !told {
		low, high, ok = c.lettersIn(tag, h, base, head)
	}
	switch lines := !math.IsInf(base, 1) && base >= 0 && base <= h; {
	case !plain && ok && lines && flows(c.own[pOverflowX]) && flows(c.own[pOverflowY]) && !c.containsPaint() && !c.containsSize():
		up = f.between(c, h, low, high)
	case !plain || c.containsPaint() || c.containsSize() || c.own[pOverflowX] == "clip" || c.own[pOverflowY] == "clip":
		up = f.between(c, h, 0, h)
	case lines && flows(c.own[pOverflowX]) && flows(c.own[pOverflowY]):
		up = f.box(c, h, base, 0)
	default: // without a line in it, or when it cuts off, its lower end stands where the letters do
		up = f.box(c, h, 0, 0)
	}
	f.inLine(c, up, h, deep)
}

// between notes a box that stands anywhere between two places, and returns where the higher is.
func (f *flow) between(c *computed, h, low, high float64) (up float64) {
	f.stood.end = 1
	f.box(c, h, low, 0)
	f.stood.end = 2
	up = f.box(c, h, high, 0)
	f.stood.end = 0
	return up
}

// lettersIn reads how far above the lower end of a button, a row or a table in a line its
// letters stand, at least and at most. Such a box is h high, with its last letters base above
// its lower end and its first ones head above it. With one line in it, that is where they
// stand. Else it can be any of its lines, but never the space around them. ok is false when
// it can be anywhere.
func (c *computed) lettersIn(tag string, h, base, head float64) (low, high float64, ok bool) {
	switch tag {
	case "input", "select", "textarea", "fieldset":
		return 0, 0, false
	}
	if c.scale() != 1 || c.own[pMaxHeight] != "" && c.own[pMaxHeight] != "none" {
		return 0, 0, false // its letters can stand outside it
	}
	low, high = max(0, c.pad(pPadBottom)), h-max(0, c.pad(pPadTop))
	sized := false
	for _, p := range []prop{pHeight, pMinHeight} {
		sized = sized || c.own[p] != "" && c.own[p] != "auto"
	}
	if !sized && high-low < 1.5*c.lineHeight() {
		return base, max(base, min(head, high)), true
	}
	return low, high, low <= base && base <= high
}

// inLine notes a box with text in it that is shown, the lowest at deep, which stands on the
// line with up of its height above the place of the letters. h is its height.
func (f *flow) inLine(c *computed, up, h, deep float64) {
	s := &f.stood
	f.inBox = onLine{id: s.id, base: up, kind: c.stand.kind}
	if math.IsInf(deep, -1) {
		return
	}
	switch c.stand.kind {
	case standTop:
	case standBottom:
		if deep > s.sunk {
			s.sunk, s.sunkIn = deep, h
		}
	default:
		if math.IsInf(s.first, 1) || up < s.first {
			s.first, s.before, s.win = min(s.first, up), 0, c.win
		}
	}
}

// closes looks at a line that ends. Where a word on it was taken to stand before something
// higher came after it, the line is noted for walker.lineEnds, which looks at the word
// again. Where no word can be found again, all of the box is left out.
func (f *flow) closes() {
	s := &f.stood
	if f.lines != nil && (f.over() > 0 || f.bare > 0) {
		f.lines.aged = true
	}
	if !s.begun || f.cut.bottom >= infinite {
		return
	}
	base, more := s.base(), s.more
	fluid := f.lineBy[0] != (rate{}) || f.lineBy[1] != (rate{})
	if !math.IsInf(s.sunk, -1) && f.line-s.sunkIn > sameReach && (fluid || f.cutBy != (edgeRates{}) || s.sunk+f.line-s.sunkIn >= f.cut.bottom) {
		f.late = true
	}
	if grew := base - f.strut[0]; f.mixed && !math.IsInf(f.deep, -1) && (grew > sameReach || more > 0) &&
		(fluid || f.cutBy != (edgeRates{}) || f.deep+grew+more >= f.cut.bottom) {
		f.late = true
	}
	if f.lines == nil || math.IsInf(s.first, 1) || (base-s.first <= sameReach && more <= s.before) {
		return
	}
	if more <= s.before {
		more = 0
	}
	if fluid {
		more = unknownPx
	}
	f.lines.done = append(f.lines.done, doneLine{id: s.id, base: base, high: f.line, more: more, bottom: f.cut.bottom, by: f.cutBy.bottom, win: s.win})
	s.first, s.before = base, s.more
}

// lineEnd ends a line that is h high.
func (f *flow) lineEnd(h float64) {
	f.closes()
	if s := &f.stood; s.begun && h > 0 {
		if s.raised {
			f.last = f.y + s.base()
		} else {
			f.last = f.y + h - s.down
		}
		if math.IsInf(f.head, -1) {
			f.head = f.last
		}
	}
}

// lineEnds looks again at the words on lines that ended with their letters further down than
// the words were taken to stand, and takes out the ones that are cut off there. from is where
// the marks of the box that was just left start, or below 0.
func (w *walker) lineEnds(from int) {
	f := &w.flow
	if l := f.lines; l != nil && len(l.done) > 0 {
		done := l.done
		l.done = l.done[:0]
		if !w.blank && !w.sizing {
			w.movedDown(done, from >= 0)
		}
	}
	if from < 0 || !f.on || from >= len(w.marks) {
		return
	}
	// What is in a box in a line moves with the line.
	if on := f.inBox; on.id != 0 && w.m.pay(len(w.marks)-from) {
		for i := from; i < len(w.marks); i++ {
			w.marks[i].on = on
		}
	}
}

func (w *walker) movedDown(done []doneLine, left bool) {
	first := len(w.marks) // of those that are cut off
	for _, d := range done {
		for i := len(w.marks) - 1; i >= 0 && (w.marks[i].on.id == 0 || w.marks[i].on.id >= d.id); i-- {
			m := &w.marks[i]
			if !w.m.pay(1) {
				w.flow.late = true
				return
			}
			if m.on.id != d.id || m.cut {
				continue
			}
			if m.at < w.kept {
				if !w.apart() {
					w.flow.late = true
					return
				}
				m = &w.marks[i]
			}
			down := 0.0
			switch m.on.kind {
			case standTop:
				continue
			case standBottom:
				down = d.high - m.on.base
				m.on.base = d.high
			default:
				down = d.base - m.on.base
				m.on.base = d.base
			}
			if down <= sameReach && d.more == 0 {
				continue
			}
			m.y += max(0, down)
			var by rates
			if m.by != nil {
				by = *m.by
			}
			dip := d.win.dip(d.by.size.minus(by.since(d.by.at)))
			if room := d.bottom - m.y - d.more; room <= 0 || (dip > 0 && room < dip) {
				m.cut, first = true, min(first, i)
			}
		}
	}
	switch {
	case first == len(w.marks):
	case w.marks[first].at < w.since: // an element that is still read has its place in the text after it
		for i := first; i < len(w.marks); i++ {
			w.marks[i].cut = false
		}
		if w.flow.late = true; left {
			w.flow.late, w.flow.under = false, true
		}
	default:
		w.takeOut(first)
	}
}

// apart gives w its own copy of what was written, when that is needed again as it was.
func (w *walker) apart() bool {
	if !w.m.pay(len(w.out.b)/1024 + len(w.marks)/16 + 1) {
		return false
	}
	w.kept = 0
	w.out.b, w.out.addrs, w.marks = slices.Clone(w.out.b), slices.Clone(w.out.addrs), slices.Clone(w.marks)
	w.out.said = slices.Clone(w.out.said)
	if w.link != nil {
		w.link.label = slices.Clone(w.link.label)
	}
	return true
}
