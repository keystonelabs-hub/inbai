// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// This file estimates where text lands inside a box that clips what overflows it and has
// a known size. Text past the edge of such a box is not seen. The estimate is rough: it
// has no fonts. So it takes letters to be narrow and gives lines some room, and text that
// is near the edge is kept.
//
// A length in such a box can depend on the window. Then text can be cut off only in a
// window between the least and the greatest one of a group, which are the ones a message
// is read in. That takes two lengths that move in different ways, such as the height of
// the box and a padding in it. So the flow also notes how fast each place in it moves when
// the window grows: see rates. When how far text is from an edge that cuts can go both up
// and down, the text must be further from that edge than the distance can dip in between:
// see flow.unsure. Text that is not, is not known to be shown, and is left out.
//
// A font size can depend on the window too, and so can the width of a box. A length in em,
// in rem or in percent then moves with them, and so do the letters: see computed.rateOf.
// How many lines the text takes is not followed that way.
//
// A length can also be one that is not known here, such as var(). It counts as 0, and what
// comes after it is not known to be shown where an edge can cut it off: see unknownRates.

const (
	normalLine = 1.15 // the height of a line, times the font size
	scrollable = 60   // a box that scrolls and is lower than this many px shows only its start
	wrapRoom   = 1.1  // a line takes this many times its width before it wraps
	edgeRoom   = 8    // text may reach this many px past the side of a box
)

var infinite = math.Inf(1)

// edges are where the boxes around some text cut it off.
type edges struct{ top, right, bottom, left float64 }

var noEdges = edges{-infinite, infinite, infinite, -infinite}

// and is what is inside both.
func (e edges) and(o edges) edges {
	return edges{max(e.top, o.top), min(e.right, o.right), min(e.bottom, o.bottom), max(e.left, o.left)}
}

// flow is where the next text goes, in px from the corner of the outermost box that clips
// and has a known size. Outside such a box nothing is measured and on is false.
type flow struct {
	on       bool
	x, y     float64
	line     float64 // the height of what is on the current line
	tie      float64 // how far into the line the last part of it starts that no line can end in
	breaks   bool    // the line can end at breakX, after a picture, before text that does not wrap as well
	breakX   float64
	tied     bool // but it does not do so straight after the picture: see pairs
	groups   bool // the line can end at groupX, before an element that keeps what is in it on one line
	groupX   float64
	glued    bool    // no line ends between that element and the word before it, also not at a space in it
	bound    bool    // the line cannot end before what comes next, when that keeps what is in it on one line
	paired   bool    // nor before a box in there with a width of its own, as there is a picture before it: see pairs
	low      float64 // the lower end of the boxes that stand beside each other on the line
	margin   float64 // a margin above the next text, which goes together with the one after it
	pull     float64 // the same for a margin below 0, which is taken from it
	left     float64 // where a line starts
	width    float64 // the width of a line
	spare    float64 // computed.spare of the box around the text, or 0 when that is not known
	holds    float64 // how much more fits on a line: the box is as wide as its longest line
	slim     float64 // that in the narrowest window
	pulls    float64 // how far margins below 0 pull the boxes around it to the right, where x does not say so
	apart    float64 // the room at the left side of those boxes, which x leaves out too
	end      float64 // where the line ends; for a cell, where its table ends
	page     bool    // only the edge of the page counts: see offpage.go
	whole    bool    // with page: all of the message is laid out, and not only the boxes that are placed on the page
	sided    bool    // with whole: x counts from the left side of the page
	aged     bool    // the message is read the way old pages are read: see aged.go
	push     float64 // where a short line goes: 0 is the start, 0.5 the middle and 1 the end
	boxes    float64 // the same for a box that is not as wide as the line
	grows    bool    // this is a table without a width, so its cells can make it wider
	keeps    bool    // this is a table that is no wider than the room it has: see tableWide
	hug      bool    // the boxes on it are as wide as what is in them
	alone    bool    // the text is all there is in the box around it
	closed   bool    // the text is the last on its line
	one      bool    // the block itself does not wrap (white-space: nowrap or pre)
	odd      bool    // some mail apps do not wrap the block, and others do
	oddCell  bool    // and it is a cell that asks for one line
	rtl      bool    // a box that is too wide for the line sticks out on the left
	loose    bool    // what is in the box can be wider than far says
	vague    bool    // far does not say how wide what is in the box makes it
	tight    bool    // the box around the text can be narrower than it is taken to be
	snug     bool    // the box around the text has the room beside others in a row: see inRow
	longer   float64 // how much longer the line can be: see computed.longer
	oneLiner bool    // see computed.oneLiner
	spreads  bool    // the same
	ran      ran
	further  float64 // how much further to the right the box can start: see inGrid
	spill    float64 // the same, also when the box ends before the edge: for text that is too wide for it
	slides   float64 // how much further to the right all that is here can be: see pushRight
	gives    float64 // how much narrower the box around the text can be, when it stands at givesAt: see ends.go
	givesAt  float64 // where that box stands in its line: 0.5 is the middle and 1 the right side
	drift    float64 // how much further to the right a box of a width that is not known can start
	stop     float64 // where such a box ends at most
	soft     float64 // the part of slides that comes from boxes placed by putAtEnd
	putBy    float64 // how far to the right the boxes around the text are put by putAtEnd
	sharesBy float64 // the part of putBy of boxes that can start further to the left: see spot
	sharesIn edges   // and what cuts off the text around such a box
	slimLeft float64 // the left edge for such a box on a narrow screen, or -infinite
	slimEnd  float64 // the same for the right edge, or infinite
	away     float64 // the same for a box out of the flow that stays where it is read
	bend     bending // for the lines of a box that counts from a box that is put: see ends.go
	allBoxes bool    // boxes also stands for a box that does not stand in a line
	fits     bool    // no line in the box around the text ends because the box is narrow: see ends.go
	endsNear bool    // end is where the box around the text ends in narrow letters, and it can be further
	limit    float64 // where the right side of that box is at most
	limitBy  float64 // the part of slides that does not move limit
	lean     float64 // how much further to the right a rule that may not apply can move what is here
	leans    float64 // the same for a box that stays as wide as it is then
	broad    bool    // a box in the box around the text has a width that is not known
	guess    bool    // how wide the line is comes from a box that can be narrower than it is taken to be
	hazy     bool    // guess is true for more than the room that tables leave around their cells
	less     float64 // how much of the line that room can take
	shared   bool    // a row in the box around the text is taken as it is without inRow
	taken    beside  // the room that floats take from the line
	floats   []float // the boxes that float in the box around the text
	start    float64 // where the first row of a grid starts
	row      bool    // the boxes on it may stand beside each other, as they do in a grid
	stack    bool    // the boxes on it stand below each other and keep their margins apart
	gapX     float64 // the space between boxes beside each other, in a flex box or a grid
	gapY     float64 // the same for boxes below each other
	later    bool    // there is a box before the next one
	rowSeen  float64 // where the row of the last box of a grid starts
	rowShift float64 // how far down the rows of a grid have moved its boxes so far: see walker.inRows
	sign     float64 // where a sign that a style puts before the first of them ends
	high     float64 // the height set for the box around the text, or below 0 when it has none that is known
	highBy   rates   // how fast high moves with the window
	far      float64 // how far to the right the box being read reaches
	farOut   float64 // the same for the ones around it, up to the box that cuts off what is past its side
	hugs     bool    // that box is as wide as what is in it: see computed.asWide
	cut      edges
	col      column // the column that the text stands in: see columns.go

	shaped  bool      // a shape takes something off a box around the text: see shape.go
	muchOff bool      // it takes a lot off
	figure  *figure   // the round and slanted shapes around the text: see figure.go
	strip   *strip    // the elements in the line that have a shape: see strip.go
	cutOff  *cutWords // the words outside those shapes
	moved   point     // how far what is read here is drawn from where it is laid out
	kept    point     // the same, or without the moves that are not certain
	flat    float64   // how far the line here can reach with all the words before it on it

	rowBelow tablePart // the kind of the last row or cell before this in a table that a browser makes, or partNone
	rowRoom  tall      // the room below that row: see flow.rowsEnd

	root *html.Node // the outermost box that cuts something off

	origin origin // the nearest box that positions what is in it
	still  origin // the nearest one that a fixed box goes by too

	// How fast x, y, left, margin, line, the gaps and the edges in cut move with the
	// window. Every length that moves x or y is added to xBy or yBy, so the difference
	// between two values of one of them is the rate of what lies between the two places.
	xBy, yBy, leftBy rates
	breakBy, groupBy rates   // xBy at breakX and at groupX
	startHi          float64 // how many px farther to the right the first line can start than it is taken to
	marginBy, lineBy rates
	gapXBy, gapYBy   rates
	startBy          rates
	cutBy            edgeRates
	// A margin inside a box goes through the top of it when nothing stands above that margin
	// in the box. Then the box starts below the margin. open is true until something is
	// placed in the box, and top is where it starts after that.
	open    bool
	top     float64
	topBy   rates
	lined   bool  // something is on the line, so lineBy is its rate
	lineSrc *byte // the computed.lineSrc of all that is on the line, or nil

	// rough is true after a float and after something that is left out but takes up room. What
	// comes next is then not as near to where it is taken to be as after plain text.
	rough bool
	// hasSide is true when side padding, margin, or border reduced the room inside a cutting
	// box. With a brought font, pairWide/pairWords track whether two words surely fit by
	// widest-letter bounds; if not, lateUnsure makes later lines vertically uncertain.
	hasSide      bool
	lateUnsure   bool
	pairWide     float64
	pairWords    int
	boxH         float64 // height of an inline box on the current line waiting for text baseline alignment
	legendSet    bool    // inside a fieldset waiting for its first in-flow legend child
	legendTop    float64 // fieldset outer top edge (before border-top and padding-top)
	legendRim    float64 // fieldset border-top width
	legendPad    float64 // fieldset padding-top width
	insideMark   float64 // pending list-style-position:inside marker width on an <li> before text or a block child
	insideH      float64 // line height of that marker
	insideBy     rates   // line-height rate of that marker
	insideSrc    *byte   // computed.lineSrc of that marker
	wideCutX     float64 // the same edge as slimCutX on a desktop, which slimmer leaves where it is
	aside        float64 // how much farther to the right the box may stand than it is taken to
	slimCutX     float64 // inner right edge of an enclosing overflow-x clipping box on a narrow screen, or infinite
	slimExtra    float64 // extra height added by narrow-screen wrapping inside a vertically clipping box
	narrowClip   bool    // text visible on desktop is cut off on a narrow screen (keeps text, sets removed)
	grown        float64 // how much further down than cut.bottom that is when the boxes that get higher with what is in them are left out
	held         bool    // the box around the text, or one around it, has a height that is set
	bottomUnsure bool    // bottom edge of the box without explicit height cannot be trusted for placed text
	rowTall      float64 // explicit height or min-height of an enclosing flex/grid container (for alignment)
	rowTop       float64 // top edge of that container's content box
	rowKind      uint8   // rowNone, rowFlexRow, rowFlexCol, rowGrid
	rowItems     string  // container's align-items
	rowJustify   string  // container's justify-content
	rowContent   string  // container's align-content
	bare         float64 // how much of the height of the line only spaces give it
	// Where the line here would be in each font that its text can be in: see along.
	wide         [nFonts]ahead
	fonts        families // the fonts that wide is kept for
	named        string   // the font-family that names them
	ahead        float64  // how far down the lowest of them is, which is part of yBy
	higher       float64  // how many times as high those lines can be as they are taken to be
	wideX, wideY float64  // where the line here was when they were last brought up to date
	wideBy       float64  // and how much lower it could be
	gap          bool     // a space stands before the next word
	split        bool     // a picture stands before the next word, and the line can end after it
	run          float64  // how wide the words before the next one can be that no line ends after

	more float64 // how much further the line can reach than x, because of the letters on it
	// folds is how much higher all that was read can get in a narrower box, where a line ends at
	// every place it can end at, and snaps how much more that is when words are cut in two.
	folds, snaps float64
	turn         bool // the line can end before the next thing on it

	lead   float64 // the space at the start of the inline elements around the next text
	trail  float64 // the same at the end, which the last word needs room for
	part   float64 // how wide the images on the line are whose width is a part of it
	deep   float64 // the middle of the lowest text that is shown in the box being read
	deepBy rates
	pieces bool    // text on another line is another piece of text
	piece  tall    // where the piece of text being shown stands
	first  float64 // where the first line of the box being read ends, or -infinite
	drawn  bool    // a margin below 0 has moved something up in the box being read
	moves  bool    // the box cuts off what sticks out and moves with the first margin in it
	cells  bool    // the last thing on the line is a cell of a table
	under  bool    // the box just read ends above text in it, and cuts off what is below it

	// The end of the boxes around the text that are as high as what is in them, which counts for
	// a box out of the flow, and with ends for one that floats too: see foot.go. cover is how
	// much further down the text can be because of pictures above it of a height that is not
	// known for sure, and reach how far down such a one on the line can end.
	foot   foot
	brim   foot // the end of the box around it, which cuts only what sticks out of a box in it
	ends   bool
	shut   bool // a box around the text is as high as what is in it and cuts off what is below
	inCell bool // inside a table cell (for nested table percent-height caution)
	pairs  bool // no line of the box ends right after a picture, as in a cell of an old page
	cover  float64
	reach  float64
	relY   float64 // vertical offset from position:relative on an inline element
	relYBy rates
	relX   float64 // how far to the right such an element is drawn at least
	relOut float64 // and how far to the left, -infinite when that is not known
	// The box can start further to the right than it is read, and what cuts off its text on the left does
	// not go along with it.
	laterX bool
	// The text in the box can stand out of view in a way that is not worked out, which only adds the
	// warning: an element around it is moved by a length that is not in px, or it goes from right to left,
	// where lack is how much too wide the spaces at the sides of its box are and out how far elements
	// in the line are pulled past the right side.
	doubt     bool
	lack, out float64
	opened    float64 // the part of out that is not of elements that ended in the line
	back      float64 // how far elements in the line are pulled over the text before them: see pullsBack
	base      float64 // how high the pictures are at least that stand on the baseline of the line at baseY
	baseW     float64 // and how wide such a picture is at least that is the first thing on that line
	baseX     float64 // and where the first of them starts
	baseY     float64
	raised    bool // an element around the text does not stand on the baseline of its line

	// What stands on the line: see line.go. strut is how far the letters of the block reach
	// above and below the place where they stand, and how far off that can be. last is where
	// the letters of the last line that ended in the box being read stand, or -infinite.
	// asks is the same with the elements around the text in the line, and apart with those of a
	// part that stands at the top or at the bottom of the line.
	stood   stood
	strut   [3]float64
	asks    [2]lineAsk
	last    float64
	head    float64 // the same for the first line
	lines   *lineLog
	pieceOn onLine // the line of the piece of text being shown
	inBox   onLine // the same for all in the box just read, when it stands in a line
	late    bool   // text in the box being read ends up lower than where it was shown
	mixed   bool   // the words of the box being read are not noted one by one
}

// edgeRate is how fast an edge moves: it lies size from a place where the rate was at.
type edgeRate struct{ at, size rates }

type edgeRates struct {
	top, right, bottom, left edgeRate
	// held is for a right edge that never comes nearer than w px to the place x, which moves
	// as fast as by: the box that clips has a least width.
	held struct {
		x, w float64
		by   rates
	}
}

// since is the rate of what was added to then to get r.
func (r rates) since(then rates) rates {
	for i := range r {
		r[i] = rateWithin(mostOf[i], r[i].lo-then[i].lo, r[i].hi-then[i].hi)
	}
	return r
}

// nearer is the rate of the nearer one of two edges. now is the rate of the place the new
// edge lies size from. An edge that is not there, at infinity, has no rate. end is true for
// the right and the lower edge.
func nearer(win *window, old float64, oldBy edgeRate, edge float64, now, size rates, end bool) edgeRate {
	switch {
	case math.IsInf(edge, 0):
		return oldBy
	case math.IsInf(old, 0):
		return edgeRate{now, size}
	}
	gap, by := edge-old, now.since(oldBy.at).plus(size).minus(oldBy.size)
	if end {
		gap, by = -gap, rates{}.minus(by)
	}
	if win.drift(by) < gap {
		return edgeRate{now, size} // the new edge is the nearer one in every window
	}
	// In another window the old edge can be the nearer one.
	return edgeRate{now, size.or(oldBy.size.minus(now.since(oldBy.at)))}
}

// unsure is true when something can be cut off in a window between the ones a message is
// read in while it is shown in those. x and y are its middle in this window, xBy and yBy
// how fast that moves, and slack is as for edges.off, with slackBy for how fast it moves.
// How far the middle is from an edge that cuts must be more than that distance can dip.
func (f *flow) unsure(win *window, x, y, slack float64, xBy, yBy, slackBy rates) bool {
	if xBy == (rates{}) && yBy == (rates{}) && slackBy == (rates{}) && f.cutBy == (edgeRates{}) {
		return false
	}
	// The distance to an edge at the start is the place less the edge, and to one at the end
	// the edge less the place.
	near := func(room float64, pos rates, e edgeRate, end bool) bool {
		by := pos.since(e.at).minus(e.size)
		if end {
			by = rates{}.minus(by)
		}
		dip := win.dip(by)
		return dip > 0 && room < dip
	}
	return (f.cut.top > -infinite && near(y+slack-f.cut.top, yBy.plus(slackBy), f.cutBy.top, false)) ||
		(f.cut.bottom < infinite && near(f.cut.bottom-y+slack, yBy.minus(slackBy), f.cutBy.bottom, true)) ||
		(f.cut.left > -infinite && near(x-f.cut.left+edgeRoom, xBy, f.cutBy.left, false)) ||
		(f.cut.right < infinite && near(f.cut.right+edgeRoom-x, xBy, f.cutBy.right, true) &&
			(x-f.cutBy.held.x > f.cutBy.held.w || xBy != f.cutBy.held.by))
}

// move takes the lower edge of a box up with the first margin in it, when that margin goes
// through the top of the box.
func (f *flow) move(by float64) {
	if f.moves && by < 0 {
		f.cut.bottom += by
	}
	f.moves = false
}

// firstLine notes where the first line ends, when it is h high.
func (f *flow) firstLine(h float64) {
	if h > 0 && math.IsInf(f.first, -1) {
		f.first = f.y + h
	}
}

// newline ends the current line, if there is something on it.
func (f *flow) newline() {
	if f.insideMark > 0 && f.line == 0 {
		f.settle()
		f.grow(f.insideBy, f.insideSrc)
		f.line = max(f.line, f.insideH)
	}
	f.insideMark = 0
	f.lineBy[2].hi += f.unsaid()
	f.lineBy[2].lo -= f.excess()
	f.lineEnd(f.line)
	f.firstLine(f.line)
	if f.highLine() {
		f.nextColumn()
	}
	if f.lateUnsure {
		f.yBy = f.yBy.plus(unknownMore)
	}
	f.y, f.cells = max(f.y+f.line, f.low), false
	f.cover, f.reach = f.cover+max(0, f.reach-f.y), -infinite
	f.x, f.line, f.xBy, f.taken = f.left, 0, f.leftBy, beside{}
	f.startHi = 0
	f.yBy, f.lineBy, f.lined, f.lineSrc = f.yBy.plus(f.lineBy), rates{}, false, nil
	f.more, f.part, f.boxH, f.bare = 0, 0, 0, 0
	f.tie, f.flat, f.ran = 0, 0, ran{}
	f.fresh()
}

// cutBelow cuts what is below y, the end of a box that gets higher with what is in it.
func (f *flow) cutBelow(y float64) {
	if y < f.cut.bottom {
		f.grown += f.cut.bottom - y
		f.cut.bottom = y
	}
}

// grow makes the line as high as something whose height moves as fast as by. src is the
// computed.lineSrc of text, and nil for anything else.
func (f *flow) grow(by rates, src *byte) {
	switch {
	case !f.lined:
		f.lineBy, f.lineSrc, f.lined = by, src, true
	case by != f.lineBy || src != f.lineSrc:
		f.lineBy, f.lineSrc = f.lineBy.or(by), nil
	}
}

// mid is how fast the middle of something on the line moves down from the top of the
// line, when its height moves as fast as by. Text stands at the bottom of a line.
func (f *flow) mid(by rates, src *byte) rates {
	half := by.times(0.5, 0.5)
	if src != nil && src == f.lineSrc {
		return half // the line is as high as the text
	}
	return f.lineBy.minus(half)
}

func (f *flow) addMargin(m float64, by rates) {
	if f.margin == 0 && f.pull == 0 && f.marginBy == (rates{}) {
		f.marginBy = by
	} else { // the greater one of the two, or their sum
		f.marginBy = f.marginBy.or(by).or(f.marginBy.plus(by))
	}
	f.margin, f.pull = max(f.margin, m), min(f.pull, m)
}

func (f *flow) settle() {
	by := f.margin + f.pull
	if f.y, f.yBy = f.y+by, f.yBy.plus(f.marginBy); f.pull < 0 {
		f.drawn, f.low = true, min(f.low, f.y) // nothing stands above the margin on this line
	}
	f.move(by)
	f.margin, f.pull, f.marginBy = 0, 0, rates{}
	if f.open {
		f.open, f.top, f.topBy = false, f.y, f.yBy
	}
}

// zoomed is for an element that is left out and has a zoom of its own. Everything in it is
// laid out as if it had none, in the room there is for that, and the box is made smaller or
// larger after that.
func (c *computed) zoomed(tag string) {
	z := ratio(c.own[pZoom], 1)
	if c.own[pZoom] == "" || z <= 0 || z == 1 {
		return
	}
	c.zoom = z
	for _, p := range []prop{pMarginTop, pMarginBottom, pMarginLeft, pMarginRight} {
		m := c.margin(p, tag)
		if c.rate(p, false) == (rates{}) && (c.own[p] == "" || !strings.Contains(c.own[p], "%")) {
			c.own[p] = strconv.FormatFloat(m*z, 'f', -1, 64) + "px"
		}
	}
	if _, state := c.px(pWidth, 0); state != lenKnown {
		c.wide = limited(c.wide / z)
	}
}

// scale is what the zoom of a box that is left out makes of 1px in it.
func (c *computed) scale() float64 {
	if c.zoom > 0 {
		return c.zoom
	}
	return 1
}

// zoomedBy is a length inside the box as it is drawn. Zooms in each other can be as large as a
// number can be, and a sum of lengths that are not finite is not a number.
func (c *computed) zoomedBy(v float64) float64 { return limited(v * c.scale()) }

// put places something w wide and h high on the current line and returns its corner. It can
// be as wide as most. by and src are for grow. exact is true for a word in a font whose
// letters are of known widths: w is the least it can be then, and most the most.
func (f *flow) put(w, most, h float64, wraps bool, by rates, src *byte, exact bool) (x, y float64) {
	return f.putRun(w, w, most, h, wraps, by, src, exact)
}

// putRun is put with run giving the least width up to the next break opportunity. In a
// wrapping block beside a float, a no-wrap run that cannot fit moves the line below the float.
func (f *flow) putRun(w, run, most, h float64, wraps bool, by rates, src *byte, exact bool) (x, y float64) {
	if f.cells { // cells without a table around them have a line of their own
		flat, ran := f.flat, f.ran
		f.newline()
		f.flat, f.ran = flat, ran
	}
	first := f.line == 0 // nothing on the line yet, so it cannot wrap here
	folds := !first && (f.turn || src == nil)
	if src != nil && !exact {
		most = max(most, w*wideLetters)
	}
	if first {
		f.fonts, f.ahead = 0, 0
		f.settle()
		in := max(0, f.x-f.from()) // of what is around it in the line
		if f.one && len(f.floats) > 0 {
			if b, next, _ := f.at(f.y, h, false); next < infinite && b.left > 0 && w+in > f.width-b.left-b.right {
				// In a nowrap block, text pushed past the box by a left float stays beside it.
				was := f.taken
				f.taken = b
				f.x, f.xBy = f.x+b.left-was.left, f.xBy.plus(b.leftBy.since(was.leftBy))
				first = false
			}
		}
		if first {
			fitW := w
			if !f.one && run > fitW {
				fitW = run
			}
			if b, next, _ := f.at(f.y, h, false); f.odd && next < infinite && b.left > f.taken.left && fitW+in > f.width-b.left-b.right {
				f.aside = max(f.aside, b.left-f.taken.left) // it can stay beside the box
			}
			f.fit(fitW+in, most+in+f.trail, 0, h, h)
		}
	}
	if wraps && !first && f.x > f.from() && f.x+w > f.from()+f.room(exact) {
		more, live, y := f.more, f.live(), f.y
		if f.snug {
			more += max(0, f.x-f.from()-f.space())
		}
		if f.odd && (f.aside > 0 || f.oddCell && f.cut.right < infinite) {
			f.aside += max(0, f.x-f.from()) // and then this line does not end here
		}
		flat, ran := f.flat, f.ran
		f.newline()
		folds = false
		f.loose, f.more, f.flat, f.ran = true, more, flat, ran
		// The lines in the other fonts are where they were, so nearer to this one.
		if live {
			f.caught(f.y-y, 0)
		}
		y = f.y
		f.fit(w+f.lead, most+f.lead+f.trail, 0, h, h)
		if live {
			f.caught(f.y-y, h)
			f.wideX, f.wideY, f.wideBy = f.x, f.y, f.yBy[2].hi
		} else {
			f.fonts, f.ahead = 0, 0
		}
		f.x += f.lead
	}
	if wraps && f.line > 0 {
		f.tie = max(0, f.x-f.lead-f.from())
	}
	f.lead = 0
	f.insideMark = 0
	f.grow(by, src)
	f.line = max(f.line, h)
	if f.turn = false; folds {
		f.folds += f.line
	}
	x = f.x
	f.x += w
	f.far = max(f.far, f.x)
	f.strip = f.strip.put(f, w, wraps)
	if wraps && !first && !exact {
		// It is on this line or at the start of the next one, so never past the end of a line.
		x = min(x, max(f.from(), f.from()+f.space()-w))
	}
	if !first && f.holds > 0 { // no word goes past the end of a box that is as wide as its lines
		x = min(x, max(f.from(), f.from()+f.space()-f.holds-w))
	}
	return x, f.y + f.line - h
}

// carry starts a new line with what stands on this one from x on, where xBy was by: what comes
// next, which is up to most wide on lines of lh, belongs to it and does not fit here.
func (f *flow) carry(x float64, by rates, most, lh float64) {
	more, flat, ran, live, y := f.more, f.flat, f.ran, f.live(), f.y
	in, inBy := f.x-x, f.xBy.since(by)
	if live { // in a font that puts the end of this line lower, it stands at the foot of it or below it
		for i := range f.wide {
			c := &f.wide[i]
			if c.down == 0 {
				continue
			}
			down := f.line
			if room, _ := f.roomAt(c.down, f.line); c.end+max(0, f.x-f.wideX)+most <= room {
				down = max(0, f.line-lh)
			}
			c.down += down
		}
	}
	f.newline()
	if live {
		f.caught(f.y-y, 0)
	}
	f.loose, f.more, f.flat, f.ran = true, more, flat, ran
	f.x, f.xBy = f.x+max(0, in), f.xBy.plus(inBy)
}

// snap counts the lines that a word with the style c, whose lines are h high, takes when it is cut
// in two at every letter, and at every place where a line can end inside it.
func (f *flow) snap(c *computed, word string, h float64) {
	if c.nowrap {
		return
	}
	if c.breakAny || c.wrapAny {
		f.folds += h * float64(utf8.RuneCountInString(word)-1)
		return
	}
	ends, all := c.lineEnds(word)
	if ends > 0 {
		f.folds += h * float64(ends)
	}
	if c.wrapLong {
		f.snaps += h * float64(all-ends)
	}
}

// lineEnds is at how many places inside word a line can end at most, and all how many places
// there are between its letters. A line can end after a sign that is not part of a word or a
// number, before a long dash and the like, and at every letter of a script that is written
// without spaces.
func (c *computed) lineEnds(word string) (ends, all int) {
	before, open := rune(-1), false
	for _, r := range word {
		sign := r != '.' && r != ',' && r != '/' && r != '\'' && r != '’' && r != 0xA0 && !unicode.IsLetter(r) && !unicode.IsMark(r) &&
			!unicode.IsDigit(r)
		each := r >= 0x0E00 && unicode.In(r, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
		if before >= 0 {
			if all++; c.lineAny || open || each || sign && r >= utf8.RuneSelf && r != '–' && r != '…' {
				ends++
			}
		}
		before, open = r, sign || each
	}
	return ends, all
}

// reachBox is for a box with computed.lineW. It is on this line or at the start of the next one,
// so it never starts past the place where it would just fit.
func (f *flow) reachBox(c *computed) {
	at := max(f.from(), f.from()+f.space()-c.lineW)
	switch {
	case c.keepsLine || c.lineW <= 0 || c.lineW == infinite || f.line == 0 || f.x <= at:
	case f.x+c.lineW > f.from()+f.space()*wrapRoom:
		f.newline()
	default:
		next := *f
		next.newline()
		f.yBy[2].hi = max(f.yBy[2].hi, next.y+next.yBy[2].hi-f.y)
		f.x = at
	}
}

// size reads a length in px. ok is false for a percentage and for a value not known here.
func (c *computed) size(p prop) (v float64, ok bool) {
	v, state := c.anyPx(p, 0)
	other, _ := c.anyPx(p, 100)
	if noLess[p] {
		return max(v, 0), state == lenKnown && v == other
	}
	return v, state == lenKnown && v == other
}

func (c *computed) lineHeight() float64 {
	if c.lineTimes > 0 {
		return c.lineTimes * c.font
	}
	return c.linePx
}

// containsPaint is true when the element clips what overflows it without an overflow value.
func (c *computed) containsPaint() bool {
	if c.own[pContentVisibility] == "auto" {
		return true
	}
	for w := range strings.FieldsSeq(c.own[pContain]) {
		if w == "paint" || w == "strict" || w == "content" || w == opaqueValue {
			return true
		}
	}
	return false
}

func (c *computed) containsSize() bool {
	for w := range strings.FieldsSeq(c.own[pContain]) {
		if w == "size" || w == "strict" || w == opaqueValue {
			return true
		}
	}
	return false
}

// containsLayout is true for a box that neither margins nor floats go through, by its
// containment. It is false when that is not known.
func (c *computed) containsLayout() bool {
	if v := c.own[pContentVisibility]; v == "auto" || v == "hidden" {
		return true
	}
	for w := range strings.FieldsSeq(c.own[pContain]) {
		if w == "layout" || w == "paint" || w == "strict" || w == "content" {
			return true
		}
	}
	return false
}

// empty is true for a box that is as high as if nothing were in it. high is its height then,
// without its padding, and known is false when that is not known.
func (c *computed) empty(kind layout, table bool) (high float64, known, empty bool) {
	if kind == layoutInline || kind == layoutCell || table {
		return 0, false, false
	}
	if v := c.own[pContain]; v == opaqueValue || (c.own[pContentVisibility] != "hidden" && !c.containsSize()) {
		return 0, false, false
	}
	switch v := c.own[pIntrinsic]; v {
	case "", "none", "initial", "unset", "revert", "revert-layer":
		return 0, true, true
	}
	v, state := c.px(pIntrinsic, 0)
	return max(v, 0), state == lenKnown, true
}

// boxed is true when a size and a clip have an effect on the element.
func (c *computed) boxed(tag string) bool {
	return layoutOf(tag, c.own[pDisplay]) != layoutInline || c.floats() || c.outOfFlow()
}

func (c *computed) floats() bool { return c.own[pFloat] == "left" || c.own[pFloat] == "right" }

func (c *computed) outOfFlow() bool {
	return c.own[pPosition] == "absolute" || c.own[pPosition] == "fixed"
}

// measure works out the size of the box of an element: minH and maxH are the least and the
// most height it has, clipH and clipW its size when it cuts off what is outside it, and
// wide the width of the text in it.
func (c *computed) measure(tag string, item bool) {
	c.capped = c.capped && !c.outOfFlow()
	var from *computed
	if v := c.own[pShape]; v != "" && v != "auto" && !pictures[tag] {
		c.own[pShape] = strings.TrimPrefix(v, "auto ") // only a picture has another shape first
		from = new(computed)
		*from = *c
	}
	c.room, c.roomBy, c.roomSlim, c.sizes, c.reaches, c.holds = c.wide, c.wideBy, c.slim, nil, extentX{}, 0
	c.minH, c.minHBy, c.maxH, c.clipH, c.clipW = 0, 0, infinite, infinite, infinite
	c.extra, c.extraLeft = 0, 0
	c.heightBy, c.clipHBy, c.clipWBy, c.shut, c.trim = rates{}, rates{}, rates{}, shutNone, nil
	c.frame(tag)
	if !c.boxed(tag) {
		return
	}
	kind := layoutOf(tag, c.own[pDisplay])
	first, _, _ := strings.Cut(c.own[pDisplay], " ")
	// The height of a table, a row or a cell, and the width of a cell, is the least it has.
	table := kind == layoutCell || strings.HasPrefix(first, "table") || (first == "" && tableTags[tag])
	padX, padY := c.pad(pPadLeft)+c.pad(pPadRight), c.pad(pPadTop)+c.pad(pPadBottom)
	border := c.own[pBoxSizing] == "border-box" || (c.own[pBoxSizing] == "" && tag == "table")
	box := func(v, pad float64) float64 {
		if border {
			return max(v, pad)
		}
		return v + pad
	}
	// boxBy is the rate of what box returns for a size that moves as fast as r.
	boxBy := func(r, pad rates) rates {
		if border {
			return r.or(pad)
		}
		return r.plus(pad)
	}
	// by adds the rate of one of the sizes of the box, with its padding, to those of the
	// others: the size of the box is one of them in each window.
	by := func(all *sizeRate, r rates, pad1, pad2 prop) {
		all.add(boxBy(r, c.rate(pad1, false).plus(c.rate(pad2, false))))
	}
	// part is the rate of a length that is a part of the width of the box, with every
	// percentage in it.
	part := func(p prop) rates { return c.rateIn(p, c.roomBy, true).plus(c.rimBy(p)) }
	var high, broad sizeRate

	least := c.opaque(pMaxHeight)
	if least || c.opaque(pHeight) || c.opaque(pMinHeight) || sizeWord(c.own[pHeight]) == "stretch" || sizeWord(c.own[pMinHeight]) == "stretch" {
		high.add(unknownMore)
	}
	if v, ok := c.size(pHeight); ok {
		c.minH, c.maxH = box(v, padY), box(v, padY)
		by(&high, c.rate(pHeight, true), pPadTop, pPadBottom)
	}
	if v, known, empty := c.empty(kind, table); empty && c.auto(pHeight) {
		c.minH, c.maxH = v+padY, v+padY
		by(&high, rates{}, pPadTop, pPadBottom)
		if !known {
			high.add(unknownMore)
		}
	}
	if _, set := c.size(pHeight); from != nil && !table && !set && !c.opaque(pHeight) {
		// A box that is not cut off is at least as high as what is in it.
		cut := !c.auto(pMinHeight) || c.containsSize() || c.cuts()
		h, known := c.shaped(from, tag, item)
		if c.minH, c.maxH = h.px, infinite; cut && known {
			c.maxH = c.minH
		}
		if high.add(h.by); !known {
			high.add(unknownMore)
		}
	}
	if v, ok := c.size(pLineClamp); ok && c.clamps && !table && c.auto(pHeight) {
		c.maxH = min(c.maxH, v*c.lineHeight()+padY)
		high.add(c.lineBy().times(v, v).plus(c.rate(pPadTop, false)).plus(c.rate(pPadBottom, false)))
	}
	if v, ok := c.size(pMaxHeight); ok {
		c.maxH = min(c.maxH, box(v, padY))
		if !table || partOf(tag, first) <= partTable || partOf(tag, first) == partCaption { // that of a row or a cell has no effect
			c.minH = min(c.minH, c.maxH)
		}
		by(&high, c.rate(pMaxHeight, true), pPadTop, pPadBottom)
	}
	if least { // the box is at least as high as its padding and its least height
		c.minH, c.maxH = padY, padY
	}
	if v, ok := c.size(pMinHeight); ok {
		c.minH = max(c.minH, box(v, padY))
		c.maxH = max(c.minH, c.maxH)
		by(&high, c.rate(pMinHeight, true), pPadTop, pPadBottom)
	}
	if table {
		c.maxH = infinite
	}
	c.heightBy = high.by
	clipH, clipW := c.maxH, infinite
	if v, ok := c.size(pLineClamp); ok {
		clipH = min(clipH, v*c.lineHeight()+padY)
		high.add(c.lineBy().times(v, v).plus(c.rate(pPadTop, false)).plus(c.rate(pPadBottom, false)))
	}
	wide, wideBy, padBy := c.wide, c.wideBy, part(pPadLeft).plus(part(pPadRight))
	slim := c.slim
	// thin is v, which the property p sets, in the narrowest window.
	thin := func(p prop, v float64) float64 {
		if c.slim < c.wide && strings.Contains(c.own[p], "%") {
			v, _ = c.px(p, c.slim)
		}
		return box(v, padX)
	}
	if !table { // a margin below 0 makes a box without a width wider than the box around it
		wide = max(0, wide-c.pad(pMarginLeft)-c.pad(pMarginRight))
		slim = max(0, slim-c.slimMargin(pMarginLeft)-c.slimMargin(pMarginRight))
		wideBy = wideBy.minus(part(pMarginLeft)).minus(part(pMarginRight))
	}
	if v, state := c.px(pWidth, c.wide); state == lenKnown {
		r := part(pWidth)
		slim = thin(pWidth, v)
		wide, wideBy = box(v, padX), boxBy(r, padBy) // it can be wider than the box around it
		if !table {
			clipW = wide
			by(&broad, r, pPadLeft, pPadRight)
		}
	} else if shape, _ := c.shape(); shape > 0 && from != nil && !table && c.auto(pWidth) {
		// It is as wide as its height says, and its least and greatest height do the same.
		sides := func(p prop) rates { return c.rate(p, true).times(1/shape, 1/shape).plus(padBy) }
		if v, ok := c.size(pHeight); ok {
			wide = box(v/shape, padX)
			slim, clipW, wideBy = wide, wide, sides(pHeight)
			broad.add(wideBy)
		}
		if v, ok := c.size(pMaxHeight); ok && c.auto(pHeight) && box(v/shape, padX) < wide {
			wide = box(v/shape, padX)
			slim, clipW, wideBy = min(slim, wide), wide, wideBy.or(sides(pMaxHeight))
			broad.add(sides(pMaxHeight))
		}
		if v, ok := c.size(pMinHeight); ok && c.auto(pHeight) && box(v/shape, padX) > slim {
			slim = box(v/shape, padX)
			wide, clipW, wideBy = max(wide, slim), max(clipW, slim), wideBy.or(sides(pMinHeight))
			broad.add(sides(pMinHeight))
		}
	}
	own := clipW < infinite
	if v, state := c.px(pMaxWidth, c.wide); state == lenKnown {
		clipW = min(clipW, box(v, padX))
		c.capped = c.capped || clipW <= wide && !strings.ContainsAny(c.own[pMaxWidth], "%(v")
		slim = min(slim, thin(pMaxWidth, v))
		r := part(pMaxWidth)
		wide, wideBy = min(wide, clipW), wideBy.or(boxBy(r, padBy))
		by(&broad, r, pPadLeft, pPadRight)
	}
	was := wide
	if v, state := c.px(pMinWidth, c.wide); state == lenKnown {
		clipW = max(clipW, box(v, padX))
		slim = max(slim, thin(pMinWidth, v))
		r := part(pMinWidth)
		wide, wideBy = max(wide, box(v, padX)), wideBy.or(boxBy(r, padBy))
		by(&broad, r, pPadLeft, pPadRight)
	}
	strange := func(p prop) bool {
		_, state := c.px(p, c.wide)
		return state != lenKnown && !c.auto(p)
	}
	shapeW := tall{px: infinite} // the width of the box when it is known
	switch _, set := c.size(pWidth); {
	case table || item || c.floats() || c.outOfFlow() || !plainKinds[kind] || ownWidth[tag] || c.facing.turned || strange(pWidth) || strange(pMinWidth):
		c.snug = true
	case set:
		c.snug = false
	case !own && !c.snug && !pageTags[tag]: // as wide as the room it is in, without its margins
		shapeW = tall{wide, wideBy}
		if c.fillsRoom() {
			shapeW.by = c.restBy(pMarginLeft, pMarginRight)
			if more := c.desktopRest(shapeW.by); c.rtl { // what is too wide for it sticks out on the left
				c.extraLeft = more
			} else {
				c.extra = more
			}
		}
	}
	if own {
		shapeW = tall{clipW, broad.by}
	}
	c.wide, c.wideBy = max(0, wide-padX), wideBy.minus(padBy)
	if !table && c.fillsRoom() {
		c.wideBy = c.restBy(pMarginLeft, pMarginRight, pPadLeft, pPadRight)
	}
	c.slim = min(c.wide, max(0, slim-padX))
	c.thin = (c.thin && c.fillsRoom()) || strings.Contains(c.own[pWidth]+c.own[pMaxWidth], "min-content") ||
		c.opaque(pWidth) || c.opaque(pMaxWidth)
	c.lengthen(was, wide)
	if kind == layoutCell || item || c.floats() || c.outOfFlow() {
		// How wide it is also depends on what stands beside it and on what is in it.
		c.wideBy = c.wideBy.or(rates{})
	}
	c.clipHBy, c.clipWBy = high.by, broad.by
	// A padding that is not known only makes the box larger than it is taken to be, and with
	// a size of its own that is not known it shows nothing: see hides.
	c.clipHBy[2], c.clipWBy[2] = rate{}, rate{}

	c.shut = c.shuts(tag, first)
	c.trims(tag, shapeW)
	x, y := c.own[pOverflowX], c.own[pOverflowY]
	c.cutsTop = tag != "body" && tag != "html" && (c.hard(pOverflowY) || c.cuts())
	c.cutsLeft = tag != "body" && tag != "html" && (c.hard(pOverflowX) || c.cuts())
	if c.hard(pOverflowY) || ((clipping(x) || clipping(y)) && clipH-c.rims.top-c.rims.bottom < scrollable) {
		c.clipH = clipH
	}
	if c.hard(pOverflowX) {
		c.clipW = clipW
	}
}

// desktopRest is how much wider a box that takes the room it is in, which moves as fast as by,
// is on the desktop than in a window that is less wide. Many a newsletter is wider than a phone
// and stands in such a box, so its shape cuts nothing off in a narrow window that it does not
// cut off on the desktop.
func (c *computed) desktopRest(by rates) float64 {
	if c.win == nil {
		return 0
	}
	less := max(0, screenWidth-c.win.w)
	if !c.win.still() {
		less *= max(0, by[0].hi) // for each px of the window
	}
	return less
}

// plainKinds are the boxes that stand below each other and are as wide as the room they are
// in, but for the ones in ownWidth, which are as wide as what is in them.
var (
	plainKinds = map[layout]bool{layoutBlock: true, layoutPara: true, layoutItem: true}
	ownWidth   = words("legend fieldset dialog")
	pageTags   = words("html body") // the window cuts them, and that can be scrolled
)

// fillsRoom is true for a box without a width, a least or a greatest one.
func (c *computed) fillsRoom() bool {
	return c.auto(pWidth) && c.own[pMaxWidth] == "" && c.own[pMinWidth] == ""
}

// restBy is the rate of what is left of the width of the box around this one without the
// lengths of ps. All percentages are parts of the same width, so they are taken from it
// together.
func (c *computed) restBy(ps ...prop) rates {
	left, rest := 1.0, rates{}
	full := false // the lengths of ps take more than the box around this one has
	for _, p := range ps {
		full = full || c.far[p] && c.pad(p) > 0
	}
	for _, p := range ps {
		full = full && !c.opaque(p) && c.pad(p) >= 0
	}
	if full {
		return rates{}
	}
	for _, p := range ps {
		rest = rest.plus(c.rimBy(p))
		if v := c.own[p]; strings.HasSuffix(v, "%") {
			px, _ := c.px(p, 1)
			left -= px
		} else {
			rest = rest.plus(c.rateIn(p, c.roomBy, true))
		}
	}
	return c.roomBy.times(left, left).minus(rest)
}

// hard is true when what is outside the box on the sides that p is for cannot be scrolled to.
func (c *computed) hard(p prop) bool {
	v := c.own[p]
	return v == "hidden" || v == "clip" || v == opaqueValue || c.containsPaint()
}

// sizeRate is the rate of a size that is one of several lengths.
type sizeRate struct {
	by  rates
	set bool
}

func (s *sizeRate) add(r rates) {
	if !s.set {
		s.by, s.set = r, true
		return
	}
	s.by = s.by.or(r)
}

// noLess are the lengths that are 0 where their value is below it.
var noLess = map[prop]bool{
	pHeight: true, pMaxHeight: true, pMinHeight: true, pWidth: true, pMaxWidth: true, pMinWidth: true,
	pPadTop: true, pPadRight: true, pPadBottom: true, pPadLeft: true, pGapX: true, pGapY: true,
}

// rate is how fast the length of p moves with the window. plain is true for the size of a
// box that clips and for a length that hides text by its value: see slopes.follows.
func (c *computed) rate(p prop, plain bool) rates {
	if c.maybe != nil && c.maybe.by[p] != (rate{}) {
		sure := *c
		sure.maybe = nil
		r := sure.rate(p, plain)
		r[2] = r[2].plus(c.maybe.by[p])
		return r
	}
	if c.remUnknown && c.opaque(p) {
		return c.rateOf(opaqueValue, rates{}, plain, noLess[p])
	}
	return c.rateIn(p, c.wideOf(p), plain).plus(c.rimBy(p))
}

// wideOf is the rate of the width that a percentage in p is a part of.
func (c *computed) wideOf(p prop) rates {
	if p == pTextIndent || p == pGapX || p == pGapY {
		return c.wideBy
	}
	return c.roomBy
}

// rateIn is rate without the border, where box is the rate of what a percentage is a part of.
func (c *computed) rateIn(p prop, box rates, plain bool) rates {
	if c.far[p] {
		return c.rateOf(opaqueValue, box, plain, noLess[p])
	}
	return c.rateOf(c.own[p], box, plain, noLess[p])
}

// rateOf is rate for the value v. box is the rate of what a percentage in it is a part
// of, and floor is true for a length that is never below 0.
func (c *computed) rateOf(v string, box rates, plain, floor bool) rates {
	if c.inCut && inFontUnits(v) {
		return c.rateOfWindow(v, box, plain, floor).plus(rates{2: c.offBy(v)})
	}
	return c.rateOfWindow(v, box, plain, floor)
}

// rateOfWindow is rateOf for a length of which only the size of the window is not known.
func (c *computed) rateOfWindow(v string, box rates, plain, floor bool) rates {
	switch {
	case v == opaqueValue && floor, v == opaqueMore:
		return unknownMore
	case v == opaqueValue:
		return unknownRates
	case v == "" || c.win.still() && !c.fontBy.unknown() && !c.remBy.unknown():
		return rates{}
	}
	if !strings.ContainsAny(v, "(%v") && c.fontBy == (rates{}) && c.remBy == (rates{}) {
		return rates{}
	}
	l, ok := evalSlopes(v, lenCtx{c.font, 100, c.rem, c.win}, true)
	if !ok {
		return rates{}
	}
	r := l.slope.follows(box, c.fontBy, c.remBy, plain)
	if floor && strings.Contains(v, "-") {
		r = r.or(rates{}) // it stops moving where it is 0
	}
	return r
}

// reach is how far the length of p can be, in a window between the ones a message is read
// in, from what it is in those.
func (c *computed) reach(p prop) float64 {
	if c.own[p] == "" {
		return 0
	}
	if c.far[p] {
		return c.win.dip(c.rateOf(c.own[p], c.wideOf(p), true, noLess[p]).plus(c.rimBy(p)))
	}
	return c.win.dip(c.rate(p, true))
}

// opaque is true for a length that is set to a value that is not known here.
func (c *computed) opaque(p prop) bool {
	_, state := c.px(p, 0)
	return state == lenOpaque
}

// unsure is true for a length that is not known here, or not known in a browser: see findFar.
func (c *computed) unsure(p prop) bool { return c.far[p] || c.opaque(p) }

// sized is the rate of a length that size reads.
func (c *computed) sized(p prop) rates {
	if c.opaque(p) {
		return c.rate(p, false)
	}
	if _, ok := c.size(p); !ok {
		return rates{}
	}
	return c.rate(p, false)
}

// lineBy is how fast the height of a line moves with the window.
func (c *computed) lineBy() (by rates) {
	if by = c.linePxBy; c.lineTimes > 0 {
		by = c.fontBy.times(c.lineTimes, c.lineTimes)
	}
	if by[2] = by[2].plus(c.lineOff); c.inCut && !c.lineSaid && (c.typeface.grown() || c.block.grown) {
		by[2].hi = unknownPx
	}
	return by
}

// pad reads a padding, a margin, an indent or an offset to the side. A padding is read with
// the border beside it.
func (c *computed) pad(p prop) float64 {
	v, _ := c.px(p, c.room)
	return v + c.rim(p)
}

// gap reads the space between the boxes in a flex box or a grid. One that is not known
// here is taken as large.
func (c *computed) gap(p prop) float64 {
	v, state := c.px(p, c.wide)
	if state == lenOpaque {
		return farAfter
	}
	return max(v, 0)
}

// offset is how far down an offset from the top or the bottom moves an element.
func (c *computed) offset() float64 {
	if v, ok := c.size(pTop); ok {
		return v
	}
	v, _ := c.size(pBottom)
	return -v
}

// offsetIn returns the vertical offset of a position:relative element given its containing
// block's known height (or high < 0 if unknown). Percent offsets resolve against high; when
// high is unknown inside a cutting box, the returned rate is unknownRates.
func (c *computed) offsetIn(high float64, highBy rates, inCut bool) (float64, rates) {
	if v, ok := c.size(pTop); ok {
		return v, c.rate(pTop, false)
	}
	if strings.Contains(c.own[pTop], "%") {
		if high >= 0 {
			if v, st := c.px(pTop, high); st == lenKnown {
				return v, c.rateIn(pTop, highBy, false)
			}
		} else if inCut {
			return 0, unknownRates
		}
		return 0, rates{}
	}
	if v, ok := c.size(pBottom); ok {
		return -v, rates{}.minus(c.sized(pBottom))
	}
	if strings.Contains(c.own[pBottom], "%") {
		if high >= 0 {
			if v, st := c.px(pBottom, high); st == lenKnown {
				return -v, rates{}.minus(c.rateIn(pBottom, highBy, false))
			}
		} else if inCut {
			return 0, unknownRates
		}
	}
	return 0, rates{}
}

// downwardMove reports whether an in-flow element is shifted downward by at least limit px
// (or by an unresolvable downward percent offset) via relative positioning or translate.
func (c *computed) downwardMove(limit float64) bool {
	if c.outOfFlow() {
		return false
	}
	down := 0.0
	if c.own[pPosition] == "relative" {
		if v, ok := c.size(pTop); ok && v > 0 {
			down += v
		} else if v, ok := c.size(pBottom); ok && v < 0 {
			down -= v
		} else if strings.Contains(c.own[pTop], "%") || strings.Contains(c.own[pBottom], "%") {
			return true
		}
	}
	if c.drawn.by[1] > 0 {
		down += c.drawn.by[1]
	}
	if c.drawnMoz.by[1] > 0 && c.drawnMoz.by[1] > c.drawn.by[1] {
		down += c.drawnMoz.by[1] - c.drawn.by[1]
	}
	return down >= max(limit, 1)
}

const (
	edgeLine = "line"
	edgeMay  = "may" // whether there is a border is not known
)

var lineStyles = words("solid dashed dotted double groove ridge inset outset")

// edgeDecl is what a declaration says about the border above a box and the one below it:
// edgeLine when it draws one, "none" when it may take it away, and empty when it is about
// something else. Only the plain form is read. Anything else counts as no border above and
// as edgeMay below.
func edgeDecl(name, val string) (above, below string) {
	switch name {
	case "border", "border-top", "border-bottom":
	case "border-top-width", "border-top-style", "border-block-start", "border-block-start-width", "border-block-start-style":
		return "none", ""
	case "border-width", "border-style", "border-image", "all", "border-block", "border-block-width", "border-block-style",
		"border-bottom-width", "border-bottom-style", "border-block-end", "border-block-end-width", "border-block-end-style":
	default:
		return "", ""
	}
	above, below = "none", edgeMay
	var width, style, other bool
	for _, w := range cssWords(asciiLower(val), "") {
		l, ok := evalLength(w, lenCtx{16, 100, 16, nil})
		switch {
		case w == "none", ok && l.v == 0 && !strings.Contains(w, "("):
			below = "none"
		case ok && !width && l.v >= 1 && strings.HasSuffix(w, "px"):
			width = true
		case !style && lineStyles[w]:
			style = true
		default:
			_, kind := parseColour(w)
			other = other || kind != colourValue
		}
	}
	short := name == "border" || name == "border-top" || name == "border-bottom"
	switch {
	case !short && (width || style || other):
		below = edgeMay // one value of several can be the one below
	case short && width && style && !other && below != "none":
		above, below = edgeLine, edgeLine
	}
	if name == "border-top" {
		return above, ""
	}
	if strings.HasPrefix(name, "border-bottom") || strings.HasPrefix(name, "border-block-end") {
		return "", below
	}
	return above, below
}

// keepsMargins is true for a box that no margin inside it goes through.
func (c *computed) keepsMargins() bool {
	return c.kids != kidsFlow || c.own[pDisplay] == "flow-root" || c.cuts() || c.containsLayout() || c.root
}

// clipsAcross is true when overflow-x clips or overflow-y forces overflow-x to auto.
func (c *computed) clipsAcross(tag string) bool {
	if tag == "body" || tag == "html" {
		return false
	}
	x, y := c.own[pOverflowX], c.own[pOverflowY]
	return clipping(x) || (clipping(y) && y != "clip") || c.containsPaint()
}

// cuts is true for a box that is not made larger by what is in it.
func (c *computed) cuts() bool {
	cuts := func(v string) bool { return v == "hidden" || v == "auto" || v == "scroll" }
	return cuts(c.own[pOverflowX]) || cuts(c.own[pOverflowY])
}

// auto is true for a height that is not set.
func (c *computed) auto(p prop) bool {
	switch c.own[p] {
	case "", "auto", "initial", "unset", "revert", "revert-layer":
		return true
	}
	return false
}

func (c *computed) grid() bool { return strings.Contains(c.own[pDisplay], "grid") }

// moves is true when what is in the box can stand in another order than in the HTML, or
// can stick out of its start. Then what does not fit is not what comes last.
func (c *computed) moves() bool {
	off := func(p prop) bool {
		v := c.own[p]
		return strings.Contains(v, "end") || strings.Contains(v, "center") || v == lastBaseline || v == opaqueValue
	}
	if off(pAlignContent) {
		return true
	}
	if c.kids == kidsFlow {
		return false
	}
	return off(pAlignItems) || (c.flex() && c.column() && off(pJustify)) ||
		strings.Contains(c.own[pFlexDirection], "reverse") || strings.Contains(c.own[pFlexWrap], "reverse") ||
		c.own[pFlexDirection] == opaqueValue || c.own[pFlexWrap] == opaqueValue
}

const (
	rowNone uint8 = iota
	rowFlexRow
	rowFlexCol
	rowGrid
)

// alignFactor returns how far down in a container's free space an item sits:
// 0 for start/top, 0.5 for center, and 1 for end/bottom or unknown.
func alignFactor(v string) float64 {
	switch {
	case strings.Contains(v, "center"):
		return 0.5
	case strings.Contains(v, "end"), v == lastBaseline, v == opaqueValue:
		return 1
	}
	return 0
}

// lastBaseline puts the last lines of the boxes in a row beside each other, at the bottom of it.
const lastBaseline = "last baseline"

// justifyFactor returns how far down in a flex column or grid's free space an item sits.
func justifyFactor(v string, later bool) float64 {
	switch {
	case strings.Contains(v, "center"):
		return 0.5
	case v == "space-around", v == "space-evenly":
		if later {
			return 1
		}
		return 0.5
	case v == "space-between":
		if later {
			return 1
		}
		return 0
	case strings.Contains(v, "end"), v == opaqueValue:
		return 1
	}
	return 0
}

// alignExtra returns the extra downward shift a child can receive from vertical alignment
// or margin-top:auto inside a container with height parent.rowTall. It returns 0 when the
// container's entire height fits above the bottom clipping edge.
func (f *flow) alignExtra(parent *flow, c *computed, item, stack bool) float64 {
	if parent.rowTall <= 0 {
		return 0
	}
	var fac float64
	if (item || stack) && c.own[pMarginTop] == "auto" {
		if c.own[pMarginBottom] == "auto" {
			fac = 0.5
		} else {
			fac = 1
		}
	}
	switch parent.rowKind {
	case rowFlexRow:
		if item {
			if self := c.own[pAlignSelf]; self != "" && self != "auto" {
				fac = max(fac, alignFactor(self))
			} else {
				fac = max(fac, alignFactor(parent.rowItems))
			}
		}
	case rowFlexCol:
		if stack {
			fac = max(fac, justifyFactor(parent.rowJustify, parent.later))
		}
	case rowGrid:
		if stack {
			if self := c.own[pAlignSelf]; self != "" && self != "auto" {
				fac = max(fac, alignFactor(self))
			} else {
				fac = max(fac, alignFactor(parent.rowItems))
			}
			fac = max(fac, justifyFactor(parent.rowContent, parent.later))
		}
	}
	if fac == 0 {
		return 0
	}
	if parent.rowTall >= unknownPx {
		return unknownPx
	}
	if f.hasRoom(parent) {
		return 0
	}
	childH := max(c.lineHeight(), c.minH)
	free := parent.rowTall - childH
	if free <= 0 {
		return 0
	}
	return free * fac
}

// hasRoom is true when all of the row in, as high as its style makes it, is above where the text is
// cut off.
func (f *flow) hasRoom(in *flow) bool {
	return f.cut.bottom < infinite && !f.yBy.unknown() && !f.cutBy.bottom.size.unknown() &&
		f.cutBy.bottom.size[2].lo == 0 && in.rowTop+f.yBy[2].hi+in.rowTall <= f.cut.bottom
}

// textAlignExtra returns the downward alignment shift for direct text inside a flex or grid
// container with height f.rowTall.
func (f *flow) textAlignExtra(h float64) float64 {
	if f.rowTall <= 0 || f.rowKind == rowNone {
		return 0
	}
	var fac float64
	switch f.rowKind {
	case rowFlexRow:
		fac = alignFactor(f.rowItems)
	case rowFlexCol:
		fac = justifyFactor(f.rowJustify, false)
	case rowGrid:
		fac = max(alignFactor(f.rowItems), justifyFactor(f.rowContent, false))
	}
	if fac == 0 {
		return 0
	}
	if f.rowTall >= unknownPx {
		return unknownPx
	}
	if f.hasRoom(f) {
		return 0
	}
	free := f.rowTall - h
	if free <= 0 {
		return 0
	}
	return free * fac
}

// moved is the same for an element in a flex box or a grid.
func (c *computed) moved() bool {
	if c.own[pMarginTop] == "auto" {
		return true
	}
	for _, p := range []prop{pOrder, pPlace, pAlignSelf} {
		switch c.own[p] {
		case "", "0", "auto", "normal", "stretch", "start", "flex-start", "baseline":
		default:
			return true
		}
	}
	return false
}

// ordered is true when the element itself can stand before or after others than in the HTML.
func (c *computed) ordered() bool {
	order := c.own[pOrder]
	return c.own[pPlace] != "" || (order != "" && order != "0")
}

// piles is true when the boxes in the element can stand below each other.
func (c *computed) piles() bool {
	return c.kids == kidsStack || (c.kids == kidsRow && strings.Contains(c.own[pFlexWrap], "wrap") && !strings.Contains(c.own[pFlexWrap], "nowrap"))
}

// overflows is true when what is read so far can go past the lower edge of what is shown.
func (f *flow) overflows(win *window) bool {
	end, by := f.y+f.line, f.yBy.plus(f.lineBy)
	if f.low > end {
		end = f.low
	}
	dip := win.dip(f.cutBy.bottom.size.minus(by.since(f.cutBy.bottom.at)))
	return end > f.cut.bottom || (dip > 0 && f.cut.bottom-end < dip)
}

func (c *computed) flex() bool { return strings.Contains(c.own[pDisplay], "flex") }

func (c *computed) column() bool { return strings.Contains(c.own[pFlexDirection], "column") }

// push is where the element puts a short line, or a child that is not as wide as it: 0 is
// the left side, 0.5 the middle and 1 the right side.
func (c *computed) push() float64 {
	v, rtl := c.align, c.rtl
	if c.flex() {
		v = c.own[pJustify]
		if c.column() {
			v = c.own[pAlignItems]
		}
		rtl = rtl != strings.Contains(c.own[pFlexDirection], "row-reverse")
	} else if at := c.own[pJustify]; c.grid() && c.own[pGridColumns] == "" && pushOf(at, rtl) > 0 {
		v = at // its one column is as wide as what is in it then
	}
	return pushOf(v, rtl)
}

// wider is true for a box that a style makes wider than the box around it by a share of that box.
func (c *computed) wider() bool {
	for _, p := range []prop{pWidth, pMinWidth} {
		if v, _ := c.anyPx(p, 100); strings.Contains(c.own[p], "%") && v > 100 {
			return true
		}
	}
	return false
}

// textPush is the same for the text in the element alone. In a flex box with columns the text
// is in a box that is as wide as a column, unless the boxes there are as wide as what is in them.
func (c *computed) textPush() float64 {
	if c.flex() && c.column() && stretches(c.own[pAlignItems]) {
		return pushOf(c.align, c.rtl)
	}
	return c.push()
}

func pushOf(v string, rtl bool) float64 {
	switch {
	case strings.Contains(v, "center"), v == "space-around", v == "space-evenly":
		return 0.5
	case strings.Contains(v, "left"):
		return 0
	case strings.Contains(v, "right"), v == opaqueValue, strings.Contains(v, "end") != rtl:
		return 1
	}
	return 0
}

// past is true when the line goes further to the right than what is shown, by more than
// times the width of that.
func (f *flow) past(times float64) bool {
	return f.end > f.cut.right+edgeRoom && f.end-f.left > times*(f.cut.right-f.left)
}

// shrinks is true when a box is as wide as what is in it.
func (c *computed) shrinks(tag string, side bool) bool {
	if _, state := c.px(pWidth, 0); state == lenKnown {
		return false
	}
	first, _, _ := strings.Cut(c.own[pDisplay], " ")
	return side || first == "table" || (first == "" && tag == "table") || (c.own[pWidth] != "" && c.own[pWidth] != "auto")
}

// movesRight is how far to the right of its place a box is drawn, or moved.
func (c *computed) movesRight() float64 {
	by := max(0, c.drawn.by[0], c.drawnMoz.by[0])
	if c.hasOriginAlt {
		by = max(by, c.drawnAlt.by[0])
	}
	return by + c.relRight()
}

// relRight is the part of movesRight that comes from its position.
func (c *computed) relRight() float64 {
	if c.own[pPosition] != "relative" {
		return 0
	}
	v, state := c.px(pLeft, c.room)
	if state != lenKnown {
		v = 0
	}
	return max(0, v, -c.pad(pRight))
}

// atRight is how far to the right a box goes that stands at the right side of a line that is
// shown whole. It matters when the box, or something in it, goes further to the right. fits
// is true when the box is as wide as what is in it.
func (f *flow) atRight(c *computed, tag string, fits bool) float64 {
	ends := c.own[pFloat] == "right" || c.own[pFloat] == "" && c.own[pMarginLeft] == "auto" && c.own[pMarginRight] != "auto"
	share := 1 - f.boxes
	least := partOf(tag, c.own[pDisplay]) == partTable && !c.auto(pMinWidth) && !isZero(c.own[pMinWidth]) // a margin does not make it narrower than this
	if least && c.pad(pMarginLeft) > 0 {
		share = 1
	}
	narrows := !least && c.auto(pWidth) && c.pad(pMarginRight) >= 0 // a margin at the left makes it narrower, it does not move past the room
	if out := c.pad(pMarginLeft)*share - c.pad(pMarginRight)*f.boxes; !ends && !narrows && f.boxes > 0 && out > max(0, f.cut.right-f.end)+edgeRoom {
		f.narrowClip = true // it goes past the room it is aligned in, and how wide it is is not known here
	} else if (fits || !c.auto(pWidth)) && f.canPut(c) {
		return f.putAtEnd(c, tag)
	}
	if !ends && f.boxes == 0 || c.movesRight() <= max(0, f.cut.right-f.end)+edgeRoom && (fits || !ends && !c.nowrap) {
		if !ends && !fits && !f.rtl {
			f.aside += max(0, f.end-f.taken.right-c.outer()-f.x) * f.boxes
		}
		return 0
	}
	push := f.boxes
	if ends {
		push = 1
	}
	room := f.end - f.left - f.taken.right
	if fits {
		by := max(0, f.left+room*push-f.x)
		f.xBy[2].lo -= by // how wide it is is not known
		return by
	}
	// f.x is past what stands before the box.
	by := max(0, f.left+c.pad(pMarginLeft)+room-c.outer()-f.x) * push
	f.xBy[2].lo -= by // the room can be less than it is taken to be
	return by
}

// slimMargin is a margin at the left or right side in the narrowest window.
func (c *computed) slimMargin(p prop) float64 {
	v := c.pad(p)
	if c.slim < c.wide && c.wide > 0 && strings.HasSuffix(c.own[p], "%") {
		v *= c.slim / c.wide
	}
	return v
}

// slimmer keeps count of how much less far to the right a box starts on a narrow screen, where
// the boxes before it are narrower, or it goes to the next line.
func (f *flow) slimmer(c *computed, side bool) {
	if f.slimCutX == infinite || f.slim >= f.width || f.width <= 0 {
		return
	}
	at, left := f.x-f.left, c.pad(pMarginLeft)
	if strings.HasSuffix(c.own[pMarginLeft], "%") {
		left *= f.slim / f.width
	}
	switch room := max(0, f.slim-c.outer()+c.wide-c.slim); {
	case side && (c.floats() || !f.one && !c.nowrap):
		f.slimCutX += max(0, at-left-room)
	case c.own[pMarginLeft] == "auto" && (f.one || !side && at > 0) && at+c.outer() > f.width:
		// It does not go to the next line, and no room is left for the margin.
		if (at+c.outer()-f.width)*f.boxes > 2*edgeRoom {
			f.narrowClip = true // what is before it goes past the left side
		}
	case c.own[pMarginLeft] == "auto":
		f.slimCutX += max(0, at-room)
	case left > 0:
		f.slimCutX += c.pad(pMarginLeft) - left
	}
}

// shift is how far to the right of the last thing on the line a box goes. It matters only
// when the line goes past what is shown, and there it is the most it can be.
func (f *flow) shift(c *computed, tag string, item, side bool) float64 {
	room, cell := f.end-f.left, layoutOf(tag, c.own[pDisplay]) == layoutCell
	if f.rtl && f.canPut(c) && (c.atEnd.most <= room-f.taken.right || f.endsNear) && !f.past(1) && (item || f.stack || c.shrinks(tag, side) || !c.auto(pWidth)) {
		return f.putAtEnd(c, tag)
	}
	if f.rtl && !cell && !c.floats() && c.own[pFloat] != opaqueValue {
		w, state := c.px(pWidth, room)
		least, _ := c.px(pMinWidth, room)
		out, sized := max(0, f.pulls-c.pad(pMarginRight)), state == lenKnown || c.shrinks(tag, side)
		if w = max(w, least); w > room || (sized && out > edgeRoom) {
			out = f.pulls + f.apart - min(0, c.pad(pMarginRight))
			f.pulls, f.apart = 0, 0
			if state == lenKnown && c.own[pMarginLeft] != "auto" && c.own[pMarginRight] != "auto" {
				out -= max(0, c.pad(pMarginLeft)) + max(0, c.pad(pMarginRight)) // the left margin gives way
			}
			return room - w + out
		} else if sized && out > 0 { // small ones in each other add up
			f.pulls, f.apart = out, f.apart+room-w
		}
	}
	if f.stack && f.canPut(c) {
		return f.putAtEnd(c, tag)
	}
	if !f.past(1) {
		if item && f.canPut(c) {
			return f.putAtEnd(c, tag)
		}
		if c.drifts && (item || f.stack || c.shrinks(tag, side)) {
			by, stop := room-f.taken.right, f.end-f.taken.right
			if f.endsNear {
				by, stop = max(by, f.cut.right-f.left), infinite
			}
			if c.endsKnown {
				by, stop = by+c.endMore-c.atEnd.low, stop+c.endMore+c.atEnd.pull
			}
			f.drifts(max(0, by)*c.spot.at, stop)
		}
		if f.page || cell || item {
			return 0
		}
		return f.atRight(c, tag, c.shrinks(tag, side))
	}
	if cell || item {
		// The room left over on the line can go to the boxes before this one.
		if f.x > f.left && f.past(1.25) {
			if cell && c.colX > 0 && c.colSure && !f.rtl {
				return 0 // the widths of the columns say where it is
			}
			return room
		}
		if cell {
			return 0
		}
	}
	w, push := 0.0, f.boxes
	if !c.shrinks(tag, side || f.hug) {
		w = c.wide + c.pad(pPadLeft) + c.pad(pPadRight)
	} else if c.reaches.set && c.reaches.by == byLines {
		w = max(0, c.reaches.inner/wideLetters-c.reaches.less) + c.reaches.outer - c.reaches.inner
	}
	switch auto := c.own[pMarginLeft] == "auto"; {
	case c.own[pFloat] == "right":
		push = 1
	case c.own[pFloat] == "left":
		push = 0
	case auto && c.own[pMarginRight] == "auto":
		push = max(push, 0.5)
	case auto:
		push = 1
	}
	// How far it reaches out of its place in the line. For a box that is not pushed sideways, it is
	// not always known how much of the room is left over.
	var left, right float64
	if sideways := c.sideways(tag); sideways || push == 0 || w > 0 {
		left = max(0, -c.pad(pMarginLeft))
		if sideways && push < 1 { // for a line at the right see pullRight
			right = max(0, -c.pad(pMarginRight))
		}
	}
	spare := max(0, room-w+left+right) * push
	at := f.left + spare - left
	if w == 0 && left > 0 && push < 1 { // it is wider than that by what is in it, so it can start further left
		f.xBy[2].lo -= spare
	}
	return max(0, at-f.x)
}

var tableTags = words("table thead tbody tfoot tr")

// sideways is true when the box stands beside the one before it.
func (c *computed) sideways(tag string) bool {
	kind := layoutOf(tag, c.own[pDisplay])
	return c.floats() || kind == layoutBox || kind == layoutCell
}

// marginBy is how fast the margin that margin returns moves with the window.
func (c *computed) marginBy(p prop, tag string) (by rates) {
	if c.own[p] != "" {
		return c.rate(p, false)
	}
	if c.maybe != nil {
		defer func() { by[2] = by[2].plus(c.maybe.by[p]) }()
	}
	switch tag {
	case "p", "ul", "ol", "dl", "blockquote", "figure", "pre":
		return c.fontBy
	case "h1", "h2", "h3", "h4", "h5", "h6":
		return c.fontBy.times(0.67, 0.67)
	case "hr":
		return c.fontBy.times(0.5, 0.5)
	}
	return rates{}
}

// margin returns a margin above or below an element. Without one in the style it is the
// margin a browser gives the element.
func (c *computed) margin(p prop, tag string) float64 {
	if c.own[p] != "" {
		return c.pad(p)
	}
	switch tag {
	case "p", "ul", "ol", "dl", "blockquote", "figure", "pre":
		return c.font
	case "h1", "h2", "h3", "h4", "h5", "h6":
		return c.font * 0.67
	case "hr":
		return c.font / 2
	}
	return 0
}

// tall is a height and how fast it moves with the window.
type tall struct {
	px float64
	by rates
}

// inBox is what was in a box that has been read.
type inBox struct {
	full, high tall    // how high that is, and how high the box is
	spare      tall    // how much of the box is left
	first      float64 // how far down in the box its first line ends
	head       float64 // and where the letters of that line stand
	end        float64 // where a table that is out of the flow is cut off at the bottom
	endBy      edgeRate
}

// place is where the box of an element starts.
type place struct {
	put      float64 // how far to the right the box is put: see putAtEnd
	putHi    float64 // the same for how much further it can be
	putLo    float64 // and for how much less far, 0 or below it
	boxed    bool
	side     bool // it stands beside the one before it
	isLegend bool // it is the first in-flow legend of a fieldset
	before   flow
	stack    bool // it is in a box that stacks what is in it
	x, y     float64
	xBy      rates // how fast x and y move with the window
	yBy      rates
	inBy     rates   // the same for where the box is drawn, which an offset moves
	holds    bool    // see computed.holdsFloats
	open     bool    // a margin in the box can go through the top of it: see flow.open
	single   bool    // it is a cell of a table with one cell in each row: see walker.single
	columns  bool    // it sets its text in columns
	down     float64 // how far down in its row it is taken to be: see flow.alignExtra
	one      bool    // an element around it keeps what is in it on one line

	captions tall // how high the captions of a table are, which its height does not count

	sill *[2]float64 // the highest and the lowest place where the letters beside a table in a line can stand
}

// noBox is true for an element in a line whose own margins, paddings and borders are not drawn.
func (c *computed) noBox(tag string) bool {
	first, _, _ := strings.Cut(c.own[pDisplay], " ")
	return first == "contents" || tag == "wbr"
}

// sizes is true for the cell c, which is width wide, when its table is as wide as the widest cell.
func (p *place) sizes(f *flow, c *computed, width float64) bool {
	if !p.single || strings.Contains(c.own[pPadLeft]+c.own[pPadRight], "%") { // that is a part of the width that is asked for
		return false
	}
	if _, state := c.px(pWidth, c.room); state == lenKnown {
		if width = c.zoomedBy(c.outer()); f.far-p.x+c.pad(pPadRight) > width {
			return false
		}
	}
	return p.x+width <= p.before.left+p.before.width
}

// shifted is true for an element that is drawn to the side of its place.
func (c *computed) shifted() bool {
	return c.own[pPosition] == "relative" && (!c.auto(pLeft) || !c.auto(pRight))
}

// indentIn is how far in the first line of text with the style c starts for sure.
func (c *computed) indentIn() float64 {
	return max(0, c.indent)
}

// putInLine is how far to the right of its place an element in a line is drawn, below 0 for to the left.
// known is false when its style does not say so in px. rtl is true where the text around it goes from
// right to left.
func (c *computed) putInLine(rtl bool) (px float64, known bool) {
	if c.own[pPosition] != "relative" {
		return 0, true
	}
	if c.facing.turned {
		return 0, false
	}
	p, sign := pLeft, 1.0
	if backward := c.facing.own == rightToLeft && c.facing.flow == rightToLeft; rtl && !backward {
		return 0, c.auto(pLeft) && c.auto(pRight)
	} else if c.auto(pLeft) || backward && !c.auto(pRight) {
		p, sign = pRight, -1
	}
	if c.auto(p) {
		return 0, true
	}
	if raw := c.own[p]; c.opaque(p) || strings.ContainsAny(raw, "%(") || asksWindow(raw) {
		l, ok := evalLength(raw, lenCtx{16, 100, 16, nil})
		return 0, ok && l.v == 0 && !c.opaque(p) && !strings.Contains(raw, "(") // a share of 0 is no length
	}
	v, state := c.px(p, 0)
	if state != lenKnown {
		return 0, false
	}
	return v * sign, true
}

// beside is the space that an element in a line has on one of its sides: a margin and a
// padding.
func (c *computed) beside(tag string, margin, pad prop) (px float64, by rates) {
	if c.noBox(tag) {
		return 0, rates{}
	}
	px, by = c.pad(margin)+c.pad(pad), c.rate(margin, false).plus(c.rate(pad, false))
	switch {
	case px == 0:
	case c.scaled, c.facing.turned: // the lengths are larger or smaller, or go down the page
		by = by.plus(unknownRates)
	case tag == "noscript": // drawn only where no script can run
		by = by.plus(rates{2: {min(-px, 0), max(-px, 0)}})
	}
	return px, by
}

// enter starts the box of an element. item is true when its parent sets its children
// beside each other.
func (f *flow) enter(c *computed, tag string, item bool) place {
	defer f.settleFar()
	inLine := !c.boxed(tag) && !item
	around := f.strip
	if f.strip != nil && !inLine {
		f.shutStrips()
	}
	if f.pastColumn() {
		f.nextColumn()
	}
	p := place{before: *f}
	if c.outOfFlow() { // it is not on the line
		p.before.strip = around
	}
	f.rowBelow = partNone
	if inLine || (!f.on && f.page && !c.opens() && (!f.whole || tag != "body")) || (!f.on && !f.page && c.clipH == infinite && c.clipW == infinite && !c.cutsTop && !c.cutsLeft && c.found == nil && c.trim == nil && !c.lined && !(c.hard(pOverflowX) && c.slim < c.wide) && (!c.clipsAcross(tag) || c.rtl)) {
		if f.on {
			if f.col.many > 0 && f.movesIn(c, tag) {
				f.nextColumn()
				p.before.nextColumn()
			}
			f.clearInner(c, pClearFirst)
			if v := c.own[pVAlign]; v != "" && v != "baseline" || !plainInline(tag) || c.noBox(tag) || c.nudged() {
				f.raised = true
			}
			if c.nowrap && !c.onOneLine && !f.one {
				switch {
				case f.bound: // it goes on after the element before it
					f.glued = true
				case f.gap:
					f.groups, f.groupX, f.groupBy, f.glued = f.line > 0, f.x, f.xBy, false
				default: // the word before it is a part of it
					f.groups = f.line > 0
					f.glued = f.groups && f.from()+f.tie < f.x-tinyPx
					f.groupX, f.groupBy = f.from()+f.tie, f.leftBy.plus(f.taken.leftBy)
				}
			}
			in, by := c.beside(tag, pMarginLeft, pPadLeft)
			if !c.noBox(tag) {
				f.trail += max(0, c.pad(pMarginRight)) + c.pad(pPadRight)
			}
			f.lead += in
			f.flat += in
			f.asksFor(c, tag)
			f.x, f.xBy = f.x+in, f.xBy.plus(by)
			if c.own[pPosition] == "relative" && (c.own[pTop] != "" || c.own[pBottom] != "") {
				dy, dyBy := c.offsetIn(f.high, f.highBy, f.cut != noEdges)
				f.relY, f.relYBy = f.relY+dy, f.relYBy.plus(dyBy)
			}
			if dx, known := c.putInLine(f.rtl); known {
				f.relX, f.relOut = f.relX+max(0, dx), f.relOut-dx
			} else {
				f.relOut, f.doubt = -infinite, true
			}
			if !c.noBox(tag) {
				f.pullsBack(c, 2*edgeRoom)
			}
			if out := max(0, -c.pad(pMarginRight)); !c.noBox(tag) {
				if !f.rtl {
					out *= f.push
				}
				f.out, f.opened = f.out+out, f.opened+out
			}
			if out := -c.pad(pMarginRight); out > 0 && !c.noBox(tag) {
				if f.gives > 0 && f.push > 0 {
					f.drifts(out*f.push, f.end)
					f.stop += out * f.push
				} else if f.drift > 0 {
					f.stop += out
				}
			}
			if pos := c.own[pPosition]; pos != "" && pos != "static" {
				f.origin.line, f.origin.lineX, f.origin.lineAt, f.origin.lineY, f.origin.lineCut = true, f.from()+f.relX, f.x-in+f.relX, f.y, f.cut
				f.origin.lineLeft, f.origin.lineSide = f.left+f.relX, false
				if f.page && f.sided && f.push == 0 && !f.rtl && c.onDesktop() {
					f.origin.lineSide = f.origin.lineCut.left < 0
					f.origin.lineCut.left = max(f.origin.lineCut.left, 0)
				}
			}
		}
		return p
	}
	p.boxed = true
	if !f.on {
		*f = flow{on: true, page: f.page, whole: f.whole, sided: f.whole && tag == "body", aged: f.aged, width: c.wide, slim: c.slim, end: c.wide, high: -1, cut: noEdges, slimCutX: infinite, wideCutX: infinite, slimLeft: -infinite, slimEnd: infinite, deep: -infinite, first: -infinite, reach: -infinite, last: -infinite, lines: f.lines}
		f.origin.cut, f.still.cut = noEdges, noEdges
		f.origin.page, f.origin.left, f.still.page, f.still.left = f.page && c.corner.page, c.corner.left, f.page && c.corner.window, true
	}
	p.side = !c.outOfFlow() && (item || c.sideways(tag))
	p.stack = f.stack && !p.side && !c.outOfFlow()
	above, clips := c.margin(pMarginTop, tag), c.clipH < infinite || c.clipW < infinite || c.cutsTop || c.cutsLeft
	aboveBy := c.marginBy(pMarginTop, tag)
	p.holds = c.holdsFloats(tag, p.side)
	wide, moves := c.wide, false
	flat, before := f.flat, f.ran
	switch {
	case c.outOfFlow():
		f.newline()
		f.settle()
		if c.found != nil {
			f.rest(&p.before, layoutOf(tag, c.own[pDisplay]), item)
		}
		next := *f
		// A picture on the baseline of the line makes the line that high, and a box on it ends below that.
		high := c.lineHeight()
		x := p.before.x + p.before.relX
		if was, at := &p.before, &f.origin; was.base > 0 && was.baseY == was.y && !was.raised && at.line && was.y == at.lineY && at.lineAt <= was.baseX && c.held && c.oneRow(was.baseW, at.lineCut.right-at.lineAt) {
			high = max(high, was.base)
		}
		f.place(c, tag, x, p.before.y, max(f.y, p.before.y+high)+p.before.relY)
		f.away, f.bend = f.putBy, bending{}
		if !c.auto(pLeft) || !c.auto(pRight) {
			f.putBy, f.away, f.sharesBy = p.before.origin.put, 0, p.before.origin.sharesBy
			f.bendIn(c, &p.before.origin)
		}
		at := &p.before.origin
		if c.own[pPosition] == "fixed" {
			at = &p.before.still
		}
		if c.goesRight && c.isSnug && c.hugs.loss < infinite && c.auto(pLeft) && !at.page && !at.loose && !at.less && at.outer == nil && !f.page && f.cut.right < infinite {
			if v, state := c.px(pRight, at.w); state == lenKnown {
				if _, set := c.px(pWidth, at.w); set == lenNone || sizeWord(c.own[pWidth]) == "fit-content" {
					w, _ := c.snugIn(at.w - v)
					around := c.pad(pMarginLeft) + c.pad(pMarginRight) + c.pad(pPadLeft) + c.pad(pPadRight)
					c.endIn = max(tinyPx, w-around)
					if c.endIn > c.wide && c.auto(pWidth) {
						c.wide, wide = c.endIn, max(wide, c.endIn)
					}
					if c.endIn > 0 && c.endIn < c.wide {
						c.spot.over = c.wide - c.endIn
						c.holds += c.wide - c.endIn
						c.wide, c.slim, wide = c.endIn, min(c.slim, c.endIn), min(wide, c.endIn)
					}
					if at.by != nil && f.slimCutX < infinite && c.hugs.most <= at.by.slim {
						d := at.by.wide - at.by.slim
						if vSlim, st := c.px(pRight, at.by.slim); st == lenKnown {
							d -= v - vSlim
						}
						if less := min(max(0, f.x-at.x), d); less > 0 {
							f.slimCutX += less
							f.slimLeft = max(f.slimLeft, f.cut.left) + less
							f.slimEnd = min(f.slimEnd+less, f.slimCutX)
						}
					}
				}
			}
		}
		if at := &p.before.origin; c.endIn == 0 && at.ended && at.outer == nil && c.isSnug && c.own[pPosition] == "absolute" {
			if v, state := c.px(pRight, at.w); state == lenKnown { // it has the room up to its own right side
				pads, word := c.pad(pMarginLeft)+c.pad(pMarginRight)+c.pad(pPadLeft)+c.pad(pPadRight), c.hugs.least
				if word >= c.hugs.most { // and one word is on one line in any font
					word *= wideLetters
				}
				if px := max(at.w-v, word) - pads; px > c.wide {
					c.wide, c.slim, wide = px, max(c.slim, min(px, max(at.w+at.wBy[2].lo-v, word)-pads)), px
				}
			}
		}
		clips = clips || c.clipH < infinite // a part of the height of the box around it
		switch was := &p.before; {
		case !was.col.on:
		case was.col.many > 0 && (c.auto(pTop) && c.auto(pBottom) || c.auto(pLeft) && c.auto(pRight)):
			f.nextColumn() // it stands in one of them
		case !c.auto(pTop):
			f.col = column{}
		case f.col.past, was.cut.bottom < f.cut.bottom: // it stands where the text here is
			here := *f
			here.cut, here.cutBy = was.cut, was.cutBy
			f.within(c.win, &here)
		}
		placed := *f
		f.standsAt(c, tag, item, &p.before, &next)
		if on := &p.before; on.cells && c.auto(pLeft) && c.auto(pRight) && layoutOf(tag, c.own[pDisplay]) == layoutCell {
			// A browser puts it at the start of the row or behind the cells before it.
			behind := placed
			behind.x, behind.xBy = on.x, on.xBy
			f.within(c.win, &behind)
			if !f.page && f.cut != noEdges && math.IsInf(f.cut.right, 1) { // the box that cuts can end where its cells do
				f.cut = edges{infinite, -infinite, -infinite, infinite}
			}
		}
		f.y, f.yBy = f.y+above, f.yBy.plus(aboveBy)
		if p.before.stack && f.origin.gridPad && c.auto(pTop) && c.auto(pBottom) {
			o := placed
			o.y, o.yBy = f.origin.y+above, f.origin.yBy.plus(aboveBy)
			f.within(c.win, &o)
		}
	case p.side:
		if f.cells && !item && !c.floats() && layoutOf(tag, c.own[pDisplay]) != layoutCell {
			f.newline()
		}
		if f.line == 0 {
			f.settle()
		}
		if len(f.floats) > 0 && !item && !c.floats() && layoutOf(tag, c.own[pDisplay]) == layoutBox {
			f.beside(c)
		}
		if v, state := c.px(pWidth, f.width); state == lenKnown && !item && layoutOf(tag, c.own[pDisplay]) == layoutBox &&
			!f.one && f.x > f.left && f.x+v > f.left+f.across()*wrapRoom {
			if !c.stuck {
				f.newline()
				f.flat, f.ran = flat, before
			} else if f.groups && !f.paired && f.groupX > f.from()+tinyPx {
				f.carry(f.groupX, f.groupBy, v, c.lineHeight())
			}
		}
		if c.leastIn > 0 && f.keeps {
			// The table is no wider than its room, so the cell starts where it still fits in there.
			f.x = min(f.x, max(f.left, f.left+f.across()-c.leastIn))
		} else {
			f.reachBox(c)
		}
		if item && f.later {
			f.x, f.xBy = f.x+f.gapX, f.xBy.plus(f.gapXBy)
		}
		p.before.x, p.before.y, p.before.line, p.before.low = f.x, f.y, f.line, f.low
		p.before.margin, p.before.pull, p.before.marginBy = f.margin, f.pull, f.marginBy
		p.before.open, p.before.top, p.before.topBy = f.open, f.top, f.topBy
		p.before.xBy, p.before.yBy, p.before.groups = f.xBy, f.yBy, f.groups
		p.before.lineBy, p.before.lined, p.before.lineSrc = f.lineBy, f.lined, f.lineSrc
		p.before.taken, p.before.moves, p.before.cut.bottom = f.taken, f.moves, f.cut.bottom
		p.before.cover, p.before.reach, p.before.flat, p.before.ran = f.cover, f.reach, f.flat, f.ran
		if c.floats() && !item {
			w, most := c.need()
			f.drop(c, w, most)
			if f.ends {
				f.stopAt(c.win, f.foot)
			}
		}
		f.y, f.yBy = f.y+above, f.yBy.plus(aboveBy)
	default:
		hadLine := f.line > 0 && f.x != f.sign
		f.newline()
		p.before.taken, p.before.cover, p.before.reach = f.taken, f.cover, f.reach
		if p.stack {
			f.settle()
			p.before = *f
			if hadLine {
				f.later = true
			}
			if f.later {
				f.y, f.yBy = f.y+f.gapY, f.yBy.plus(f.gapYBy)
			}
			if c.rowY > 0 {
				// The rows before its own are that high. What that moved the boxes before it
				// down by is not counted once more.
				base := f.y - f.rowShift
				if !f.row && c.rowY == f.rowSeen {
					base = f.y // the box before it is in a row that is not counted
				}
				f.rowSeen = c.rowY
				p.before.rowSeen = f.rowSeen
				f.y = max(base, f.start+c.rowY)
				if by := f.startBy; f.yBy[0] == by[0] && f.yBy[1] == by[1] {
					switch {
					case c.rowSet: // its row starts there, however high the boxes before it are
						f.y, f.yBy[2].hi = f.start+c.rowY, min(f.yBy[2].hi, by[2].hi)
					case c.rowLeast && f.y > base: // or where they end
						f.yBy[2].hi = min(f.yBy[2].hi, max(by[2].hi, f.yBy[2].hi-f.y+base))
					}
				}
				f.rowShift = f.y - base
				p.before.rowShift = f.rowShift
			}
			if f.row = f.row || c.own[pPlace] != ""; f.row {
				// It is not higher up than its row.
				f.yBy[2].lo = min(f.yBy[2].lo, f.startBy[2].lo+f.start+c.rowY-f.y)
			}
		}
		f.addMargin(above, aboveBy)
		p.open = !p.stack && c.pad(pPadTop) <= 0 && c.own[pEdge] != edgeLine && !c.keepsMargins() && tag != "table" && c.zoom == 0
		moves, p.open = p.open && c.clipH < infinite, p.open && !clips
		if len(f.floats) > 0 && !p.stack {
			if side := c.clears(); side != "" {
				f.settle()
				f.clear(side)
			}
			if c.own[pClear] == opaqueValue {
				f.settle()
				f.yBy = f.yBy.plus(unknownMore)
			}
			if p.holds {
				f.settle()
				if b, _, _ := f.at(f.y, 1, true); b.left+b.right > 0 { // it can be beside the floats, or below them
					c.floatLeft, c.floatRight = b.left > 0, b.right > 0
					if c.endSure && !c.holdsEnd(c.spot.at) {
						c.endSure, c.drifts = false, true
					}
				}
				if room := f.avoid(c, tag); room > 0 {
					wide = min(wide, room)
					if _, state := c.px(pWidth, 0); state != lenKnown {
						if wide < c.wide {
							c.wide, c.slim, c.wideBy = wide, max(0, c.slim-c.wide+wide), c.wideBy.or(rates{})
						}
						if c.hard(pOverflowX) && !f.page {
							c.clipW, clips = min(c.clipW, room+c.pad(pPadLeft)+c.pad(pPadRight)), true
						}
					}
				}
			}
		}
		if !p.open {
			f.settle()
		}
	}
	f.open = p.open
	if tag == "legend" && p.before.legendSet && !c.outOfFlow() && !c.floats() {
		p.isLegend = true
		f.y = p.before.legendTop
	}
	if c.colX > 0 && (layoutOf(tag, c.own[pDisplay]) == layoutCell || p.stack && p.before.row) && !p.before.rtl {
		f.x = max(f.x, f.left+c.colX)
		if p.stack && p.before.row {
			if f.left+c.colEnd > f.cut.right+edgeRoom { // else all of it is before the edge
				f.further += c.colMore
			}
			f.spill = c.colMore
			f.cut.left += c.colX // it can start further in: what is before that start is not shown for sure
			if f.x >= f.cut.right {
				f.x += edgeRoom // none of it is before the edge
			}
		}
		if f.slim < f.width {
			f.slimCutX += c.colGap // the columns before it are narrower on a narrow screen, by more than this
		}
	}
	f.x, f.xBy = f.x+c.pad(pMarginLeft), f.xBy.plus(c.rate(pMarginLeft, false))
	if c.maybe != nil {
		if by := c.maybe.by[pMarginLeft].hi + c.maybe.by[pPadLeft].hi; by > 0 && by < unknownPx {
			f.lean += by
		}
	}
	if f.lean > f.leans && f.cut.right < infinite {
		if _, state := c.px(pWidth, 1); state == lenKnown || c.cellLine {
			f.leans = f.lean
		}
	}
	if p.before.rtl && (c.opaque(pMarginRight) || c.far[pMarginRight] && (c.own[pFloat] != "left" || c.pad(pMarginRight) < 0)) {
		f.xBy = f.xBy.plus(unknownRates)
	}
	p.x, p.y, p.xBy, p.yBy = f.x, f.y, f.xBy, f.yBy
	if f.page && !c.outOfFlow() && (p.side && p.before.boxes > 0 || c.own[pMarginLeft] == "auto" || c.own[pFloat] == "right") {
		f.cut.left, f.cutBy.left = -infinite, edgeRate{} // it is moved along by a room that is not known
		f.sided = false
	}
	if p.before.on && !c.outOfFlow() {
		was := f.xBy[2]
		by := f.shift(c, tag, item, p.side)
		f.x += by
		if c.endIn > 0 {
			f.putBy += by
			if c.spot.shares {
				f.sharesBy, f.sharesIn = f.sharesBy+by, p.before.cut
			}
		}
		if c.endIn > 0 && p.side {
			p.put, p.putHi, p.putLo = by, f.xBy[2].hi-was.hi, f.xBy[2].lo-was.lo
		}
		if back := p.before.x - p.before.from(); back > 0 && p.before.rtl && p.before.putBy > 0 && p.side && !c.floats() && layoutOf(tag, c.own[pDisplay]) == layoutBox {
			f.x, p.put = f.x-back, p.put-back // it stands to the left of the text before it
			f.drifts(p.before.end-p.before.from(), p.before.end)
		}
		if c.endIn > c.wide && c.auto(pWidth) { // a margin below 0 makes it wider
			c.wide, wide = c.endIn, max(wide, c.endIn)
		}
		if c.endIn > 0 && c.endIn < c.wide { // what is in it stands at the same side
			c.spot.over = c.wide - c.endIn
			c.wide, c.slim, wide = c.endIn, min(c.slim, c.endIn), min(wide, c.endIn)
		}
		if c.endIn > 0 {
			if less := min(by, (f.width-f.slim)*c.spot.at); less > 0 && f.slimCutX < infinite && c.atEnd.most <= f.slim {
				f.slimCutX += less
				f.slimLeft = max(f.slimLeft, f.cut.left) + less
				f.slimEnd = min(f.slimEnd+less, f.slimCutX)
			}
		} else if thin := f.width - f.slim - c.wide + c.slim; by > 0 && (p.side || c.own[pMarginLeft] != "auto") && !item && c.nowrap && !c.floats() && f.boxes > 0 && !f.past(1) && f.slimCutX < infinite && thin > 0 {
			f.slimCutX += min(by, thin*f.boxes) // the line has less room on a narrow screen
		} else if layoutOf(tag, c.own[pDisplay]) != layoutCell {
			f.slimmer(c, p.side && !item)
		}
		if self := c.own[pAlignSelf]; item || f.hug || p.stack && self != "" { // what does not fit also goes out at the left side
			over, push := c.outer()-f.width, f.boxes
			if item { // boxes in a row get less wide first
				over = c.tooWide
			} else if self != "" && self != "auto" {
				push = pushOf(self, f.rtl)
			}
			f.xBy[2].lo -= max(0, over) * push
		}
		if !f.pushRight(c, tag) && c.endIn == 0 {
			f.pullRight(c, item, p.side, c.shrinks(tag, p.side || f.hug), p.before.spare)
		}
		if c.own[pFloat] == opaqueValue {
			room := f.width - f.taken.right
			if w := c.floatOverhang(tag, room); w > 0 {
				if xR := f.left + room - c.pad(pMarginRight) - w; xR < f.left {
					dx := f.x - xR
					f.cut.left = max(f.cut.left, f.cut.left+dx)
					f.cut.right = min(f.cut.right, f.cut.right+dx)
				}
			}
		}
	}
	relDown := 0.0
	if c.own[pPosition] == "relative" {
		dy, dyBy := c.offsetIn(f.high, f.highBy, f.cut != noEdges)
		relDown = dy
		f.y, f.yBy = f.y+dy, f.yBy.plus(dyBy)
		if v, state := c.px(pLeft, c.room); state == lenKnown {
			f.x, f.xBy = f.x+v, f.xBy.plus(c.rate(pLeft, false))
		} else if r := c.pad(pRight); (!c.rtl && !p.before.rtl) || r <= 0 || r > c.wide-endRoom {
			f.x, f.xBy = f.x-r, f.xBy.minus(c.rate(pRight, false))
		}
	}
	if c.maybe != nil {
		f.yBy[2] = f.yBy[2].plus(c.maybe.down)
	}
	if extra := f.alignExtra(&p.before, c, item, p.stack); extra > 0 {
		if extra >= unknownPx {
			f.yBy = f.yBy.plus(unknownMore)
		} else {
			f.yBy[2].hi += extra
			p.down = extra
		}
	}
	if p.before.on || f.page {
		filled := !p.side && !c.outOfFlow() && layoutOf(tag, c.own[pDisplay]) == layoutBlock
		sure, cut := !p.side && c.plainMove(), noEdges
		end, at, other := infinite, c.drawnBy(c.drawn, c.own[pTransform]), c.drawnBy(c.drawnMoz, c.own[pTransformMoz])
		if other != at {
			moz := *f
			moz.drawnAt(c, other, sure, filled)
			cut, end = moz.cut, moz.foot.y
		}
		if c.hasOriginAlt {
			alt := *f
			alt.drawnAt(c, c.drawnAlt, false, filled)
			cut, end = cut.and(alt.cut), min(end, alt.foot.y)
		}
		f.drawnAt(c, at, sure, filled)
		f.cut, f.foot.y = f.cut.and(cut), min(f.foot.y, end)
		if f.muchOff && !f.page && c.moveUnknown() { // it can be drawn in the part that is taken off
			f.cut = edges{infinite, -infinite, -infinite, infinite}
		}
		least := max(c.lineHeight(), 1)
		if f.foot.set && !c.outOfFlow() && (relDown >= least || max(at.by[1], other.by[1]) >= least || (strings.Contains(c.own[pTop], "%") && f.high < 0)) {
			f.stopAt(c.win, f.foot)
		}
	}
	p.inBy = f.yBy
	ends := math.IsInf(f.cut.bottom, 1) && !f.foot.set
	if clips {
		was, by := f.cut, f.cutBy
		// The box is cut at the inner edges of its borders.
		inTop, inLeft := -infinite, -infinite
		if c.cutsTop || c.clipH < infinite {
			inTop = f.y + c.rims.top
		}
		if c.cutsLeft || c.clipW < infinite {
			inLeft = f.x + c.rims.left
		}
		in := edges{inTop, f.x + c.clipW - c.rims.right, f.y + c.clipH - c.rims.bottom, inLeft}
		if c.hard(pOverflowX) && c.clipW-c.rims.left-c.rims.right <= 0 {
			in.right = -infinite
		}
		if !c.hard(pOverflowX) && c.clipW == infinite && c.rtl {
			in.left = -infinite // a right-to-left scrolling box can be scrolled to its left side
		}
		if low := min(f.cut.bottom+f.grown, in.bottom); low < infinite {
			f.grown = low - min(f.cut.bottom, in.bottom)
		}
		f.cut = edges{max(f.cut.top, in.top), min(f.cut.right, in.right), min(f.cut.bottom, in.bottom), max(f.cut.left, in.left)}
		f.cutBy = edgeRates{
			top:    nearer(c.win, was.top, by.top, in.top, f.yBy.plus(c.rimBy(pPadTop)), rates{}, false),
			right:  nearer(c.win, was.right, by.right, in.right, f.xBy, c.clipWBy.minus(c.rimBy(pPadRight)), true),
			bottom: nearer(c.win, was.bottom, by.bottom, in.bottom, f.yBy, c.clipHBy.minus(c.rimBy(pPadBottom)), true),
			left:   nearer(c.win, was.left, by.left, in.left, f.xBy.plus(c.rimBy(pPadLeft)), rates{}, false),
		}
		switch least := c.least(); {
		case math.IsInf(c.clipW, 1): // the right edge is the one of a box around it
			f.cutBy.held = by.held
		case math.IsInf(was.right, 1) && least > tinyPx:
			f.cutBy.held.x, f.cutBy.held.w, f.cutBy.held.by = f.x, least, f.xBy
		}
	}
	if c.hard(pOverflowX) {
		f.hugs, f.farOut = c.asWide || math.IsInf(c.clipW, 1), -infinite
	} else {
		f.farOut = max(f.farOut, f.far)
	}
	if c.hard(pOverflowX) && c.slim < c.wide {
		edge := f.x + c.pad(pPadLeft) + c.pad(pPadRight) - c.rims.right
		f.slimCutX, f.wideCutX = min(f.slimCutX, edge+c.slim), min(f.wideCutX, edge+c.wide)
	}
	if !c.hard(pOverflowX) && c.clipsAcross(tag) && !c.rtl {
		was, by, none := f.cut, f.cutBy, rates{}
		inLeft := f.x + c.rims.left
		f.cut.left = max(f.cut.left, inLeft)
		f.cutBy.left = nearer(c.win, was.left, by.left, inLeft, f.xBy, none, false)
	}
	if c.shut != shutNone {
		f.held = false
	}
	f.shutAt(c)
	right, rightBy := f.trim(c, p.open)
	uncut := *f
	if (c.maxH < infinite || c.clipH < infinite) && !c.roomy() {
		end := f.brim
		if !f.held && !c.outOfFlow() { // what moves this box down moves the end down as well
			end.by = edgeRate{f.yBy, end.by.size.after(f.yBy.since(end.by.at))}
		}
		f.held = true
		f.stopAt(c.win, end)
	}
	thin, brim := c.thin, f.cut.bottom
	f.columns(c, tag, item, &p)
	if pos, still := c.own[pPosition], c.holdsFixed(); still || pos != "" && pos != "static" {
		at := *f
		at.settle() // the space above the box, which the first text in it adds otherwise
		// A place counts from inside the border of the box, and from outside the space in it.
		room := c.wide + c.pad(pPadLeft) + c.pad(pPadRight) - c.rims.left - c.rims.right
		by := c.wideBy.plus(c.rate(pPadLeft, false)).plus(c.rate(pPadRight, false)).minus(c.rimBy(pPadLeft)).minus(c.rimBy(pPadRight))
		if c.wideUnsure {
			by = by.plus(unknownMore)
		}
		loose, was := f.loosely(c, tag, &p), room+c.spot.over
		if h := c.found; c.trim != nil && h != nil && h.wide.px > 0 && (h.fits || partOf(tag, c.own[pDisplay]) == partTable && c.auto(pWidth)) {
			is := h.wide
			switch v, state := c.px(pMinWidth, c.room); state {
			case lenKnown:
				is = larger(tall{c.boxOf(tag, v, c.pad(pPadLeft)+c.pad(pPadRight)), c.rate(pMinWidth, false)}, is)
			case lenOpaque:
				is.px = infinite
			}
			if inner := is.px - c.rims.left - c.rims.right; inner < room { // a box as wide as what is in it
				room, by, loose = max(0, inner), is.by.minus(c.rimBy(pPadLeft)).minus(c.rimBy(pPadRight)), false
			}
			was = min(was, max(0, is.px-c.rims.left-c.rims.right))
		}
		if c.isSnug {
			px, less := c.snugIn(c.room)
			inner := px - c.pad(pMarginLeft) - c.pad(pMarginRight) - c.rims.left - c.rims.right
			if inner < room {
				room, by, loose = max(0, inner), rates{2: {-less, 0}}, false
			}
			was = min(was, max(0, inner))
		}
		stays := 0.0
		if c.endIn > 0 && c.auto(pWidth) { // its right side stays where it is when it stands there
			if by, loose = (rates{2: {-f.gives, 0}}), false; !c.spot.shares { // in a full line its left side does
				stays = f.gives * f.givesAt
			}
		}
		here := origin{
			at.x + c.rims.left, at.y + c.rims.top, room, at.cut,
			at.xBy.plus(c.rimBy(pPadLeft)), at.yBy.plus(c.rimBy(pPadTop)), by, at.cutBy,
			f.foot, f.cover, infinite, f.cover, rates{}, c.grid() && c.pad(pPadTop) > c.rims.top, nil, f.hugs, ends && c.clipH < infinite, loose, false, false, false, room, 0, 0, 0, 0, noEdges, false, c,
			f.sided && f.push == 0 && f.boxes == 0 && !f.rtl && !at.xBy.unknown(), f.putBy, c.endIn > 0, f.sharesBy, was, stays, false, 0,
		}
		here.cut.right, here.cutBy.right = min(here.cut.right, right), nearer(c.win, here.cut.right, here.cutBy.right, right, rightBy.at, rightBy.size, true)
		if h := c.found; h.known() {
			if p.open {
				here.y = f.y + h.down + c.rims.top
			}
			here.low, here.lowCover = here.y-c.rims.top+h.high.px-c.rims.bottom, f.cover+h.cover
			here.lowBy = at.yBy.plus(h.high.by).minus(c.rimBy(pPadBottom))
		} else if c.minH == c.maxH && c.maxH < infinite {
			here.low = here.y - c.rims.top + c.maxH - c.rims.bottom
			here.lowBy = at.yBy.plus(c.heightBy).minus(c.rimBy(pPadBottom))
		}
		placed, sure := c.surelyPlaced(tag), still && c.surelyHolds(tag, p.side)
		if still {
			is := here
			if !sure {
				was := f.still
				is.outer = &was
			}
			f.still = is
		}
		if !sure && !placed {
			was := f.origin
			here.outer = &was
		}
		f.origin = here
	}
	if in := f.asOneColumn(c, &uncut, brim, thin); in > 0 {
		wide = in
	}
	if tag == "fieldset" {
		f.legendSet, f.legendTop, f.legendRim, f.legendPad = true, f.y, c.rims.top, c.pad(pPadTop)-c.rims.top
	} else {
		f.legendSet = false
	}
	f.x, f.y = f.x+c.pad(pPadLeft), f.y+c.pad(pPadTop)
	f.xBy, f.yBy = f.xBy.plus(c.rate(pPadLeft, false)), f.yBy.plus(c.rate(pPadTop, false))
	f.reach = -infinite
	if of := c.own[pWidth] + c.own[pMaxWidth] + c.own[pBasis]; c.shares() ||
		of != "" && !(of == "100%" && c.own[pWidth] == of && f.holds < 0 && layoutOf(tag, c.own[pDisplay]) == layoutBlock) {
		f.holds = 0 // else it is as wide as the box around it
	} else if f.holds < 0 { // a margin below 0 makes it wider, or moves it when it is in the middle
		f.holds = min(0, f.holds-min(0, c.pad(pMarginRight)))
	}
	f.pulls = max(0, f.pulls-c.pad(pPadRight))
	f.holds += c.holds
	if f.spare = c.spare; f.spare == infinite {
		f.spare = 0
	}
	f.line, f.low, f.left, f.far, f.width, f.leftBy, f.tie = 0, f.y, f.x, f.x, wide, f.xBy, 0
	f.base, f.baseW, f.raised = 0, 0, false
	f.longer, f.oneLiner, f.spreads = c.longer, c.oneLiner, c.spreads
	if p.side || partOf(tag, c.own[pDisplay]) == partTable {
		f.broad = false
	}
	f.taken, f.loose, f.vague, f.more, f.part, f.deep, f.deepBy = beside{}, false, false, 0, 0, -infinite, rates{}
	if kind := layoutOf(tag, c.own[pDisplay]); kind == layoutCell || kind == layoutBox {
		f.first = -infinite
	}
	f.lead, f.trail, f.cells, f.moves, f.gap, f.split, f.breaks = 0, 0, false, moves || (p.open && f.moves), false, false, false
	f.groups, f.glued = false, false
	f.drawn, f.slim, f.flat, f.ran = false, max(0, wide-c.wide+c.slim), c.indent, ran{}
	if f.ends = !p.holds && (f.ends || c.closes()); p.holds {
		f.floats = nil
	}
	// How wide a box in a row or a grid is depends on the ones beside it.
	if narrow := p.side || c.outOfFlow() || p.stack && p.before.row; narrow || p.holds {
		_, state := c.px(pWidth, 0)
		f.tight = state != lenKnown && (narrow || f.tight) && (!f.page || c.auto(pLeft) || c.auto(pRight))
	}
	f.guess, f.hazy = f.guess || f.tight, f.hazy || f.tight
	f.lineStart(c, &p)
	// Beside a float too, the room can be less.
	f.shared = f.shared || p.shares(c, tag) || p.holds && len(p.before.floats) > 0
	f.lineBy, f.lined, f.lineSrc = rates{}, false, nil
	f.high, f.highBy = -1, rates{}
	// A part of a height that is not set is none, and in a grid it is a part of the row.
	if _, set := c.size(pHeight); set && c.minH == c.maxH && !c.heightBy.unknown() && !c.grid() {
		f.high = c.minH - c.pad(pPadTop) - c.pad(pPadBottom)
		f.highBy = c.heightBy.minus(c.rate(pPadTop, false)).minus(c.rate(pPadBottom, false))
		// What is in it can end below it, and where a box without a height ends is known only for
		// one that cuts off what is below.
		f.shared = f.shared || p.before.on && !clips && f.cut.bottom >= infinite && !f.shut
	}
	f.push, f.boxes, f.allBoxes, f.rtl, f.end = c.textPush(), c.push(), c.alignAll, c.rtl, f.left+c.wide
	if c.endIn == 0 && !c.spot.alone && (!c.fillsRoom() || item || p.side || c.floats() || c.outOfFlow() || !plainKinds[layoutOf(tag, c.own[pDisplay])]) {
		f.gives, f.fits = 0, false // it stays as wide as it is
	}
	if f.keeps && f.holds < 0 { // a table in a cell ends where the cell does
		f.end += f.holds
	}
	if c.hard(pOverflowY) && c.maxH < infinite {
		f.slimExtra = 0
	}
	f.hasSide = p.before.hasSide || c.pad(pPadLeft) > 0 || c.pad(pPadRight) > 0 || c.pad(pMarginLeft) > 0 || c.pad(pMarginRight) > 0
	f.lateUnsure, f.pairWide, f.pairWords, f.boxH, f.bare = false, 0, 0, 0, 0
	f.one, f.odd = c.nowrap, c.typeface.odd && !c.nowrap
	p.one, c.onOneLine = c.onOneLine, false
	f.oddCell = f.odd && c.cellLine
	f.hug = f.boxes > 0 && c.flex()
	f.start, f.startBy, f.row, f.sign = f.y, f.yBy, c.manyColumns(), -infinite
	f.stack, f.later, f.gapX, f.gapY, f.gapXBy, f.gapYBy = c.kids == kidsStack, false, 0, 0, rates{}, rates{}
	f.rowShift, f.rowSeen = 0, 0
	f.bottomUnsure = (c.grid() && c.rows() != "" && c.auto(pHeight)) ||
		(c.own[pZoom] != "" && ratio(c.own[pZoom], 1) != 1)
	if c.grid() && c.rows() != "" && c.auto(pHeight) {
		padY := c.pad(pPadTop) + c.pad(pPadBottom)
		set := c.own[pGridRows]
		if c.vertical {
			set = c.rows() // its rows go the other way, and are not looked at more closely
		}
		if rowH, ok := explicitGridRowsH(set, c); ok && rowH > 0 {
			c.minH = max(c.minH, rowH+padY)
		}
		// The other rows are at least so high when they are there.
		if rowH := rowsHigh(c.rows(), c, c.rowsMost); rowH+padY > c.minH && !c.vertical {
			c.minHBy, c.minH = rowH+padY-c.minH, rowH+padY
		}
	}
	f.rowTall, f.rowTop, f.rowKind, f.rowItems, f.rowJustify, f.rowContent = 0, f.y, rowNone, "", "", ""
	if c.flex() || c.grid() || c.own[pAlignContent] != "" {
		padY := c.pad(pPadTop) + c.pad(pPadBottom)
		if c.opaque(pHeight) || c.opaque(pMinHeight) || strings.Contains(c.own[pHeight]+c.own[pMinHeight], "%") {
			f.rowTall = unknownPx
		} else if c.minH > padY {
			f.rowTall = c.minH - padY
		}
		f.rowItems, f.rowJustify, f.rowContent = c.own[pAlignItems], c.own[pJustify], c.own[pAlignContent]
		if strings.Contains(c.own[pFlexWrap], "reverse") {
			switch f.rowContent { // the first line is the lowest one
			case "flex-start", "space-between":
				f.rowContent = "end"
			case "flex-end":
				f.rowContent = ""
			}
		}
		switch {
		case c.grid():
			f.rowKind = rowGrid
		case c.flex() && c.column():
			f.rowKind = rowFlexCol
		case c.flex():
			f.rowKind = rowFlexRow
		}
		if f.rowKind == rowNone && f.rowTall > 0 && layoutOf(tag, c.own[pDisplay]) != layoutCell {
			if fac := justifyFactor(c.own[pAlignContent], false); fac > 0 {
				if f.rowTall >= unknownPx {
					f.yBy = f.yBy.plus(unknownMore)
				} else if !f.hasRoom(f) {
					if free := f.rowTall - c.lineHeight(); free > 0 {
						f.yBy[2].hi += free * fac
					}
				}
			}
		}
	}
	if c.kids != kidsFlow {
		f.gapX, f.gapY, f.gapXBy, f.gapYBy = c.gap(pGapX), c.gap(pGapY), c.rate(pGapX, false), c.rate(pGapY, false)
	}
	if tag == "table" || !tableTags[tag] {
		f.grows = tag == "table" && c.shrinks(tag, false)
	}
	switch partOf(tag, c.own[pDisplay]) {
	case partTable:
		f.keeps = c.lineW <= p.before.across() && c.pad(pMarginRight) >= 0
	case partNone:
		f.keeps = false
	}
	switch {
	case !p.before.on:
	case layoutOf(tag, c.own[pDisplay]) == layoutCell:
		moved := 0.0 // it is as wide as it is in its own place
		if p.before.putBy > 0 && c.own[pPosition] == "relative" {
			if v, state := c.px(pLeft, c.room); state == lenKnown {
				moved = max(0, v)
			} else if v, state := c.px(pRight, c.room); state == lenKnown {
				moved = max(0, -v)
			}
		}
		if _, ok := c.size(pWidth); !ok || p.before.past(1.25) || (p.before.cells && p.before.past(1)) || (f.end > p.before.end && !p.before.grows && c.colX == 0) {
			f.end = p.before.end + moved
			if c.reaches.set {
				f.end = min(f.end, f.left+c.reaches.inner+edgeRoom)
			}
			f.end = max(f.end, f.left+c.leastInner())
		}
		// The line ends no later than the room that such a table has.
		if room := p.before.left + p.before.across() - c.pad(pPadRight) - f.left + moved; f.keeps && !c.nowrap && room > 0 && room < f.across() {
			f.holds = room - f.width
		}
	case c.endIn > 0: // it ends where the room around it does
		f.endsNear, f.limit = false, infinite
		if c.auto(pWidth) && c.auto(pMaxWidth) { // as wide as what is in it
			f.limit, f.limitBy = f.end, f.gives*f.givesAt
		}
	case c.spot.alone && f.gives > 0:
	case c.shrinks(tag, p.side || p.before.hug || c.outOfFlow()):
		if f.endsNear = true; item || c.outOfFlow() {
			f.limit = infinite
		}
		f.limit += c.movesRight() + max(0, -c.pad(pMarginRight))
		f.end = f.left + min(c.wide, max(c.leastInner(), c.rightWide(tag, c.room)-c.pad(pPadLeft)-c.pad(pPadRight)))
	case p.before.inCell && !p.side && !c.outOfFlow() && p.before.end > p.before.left && p.before.end < p.before.left+p.before.width:
		// It is in a cell that is not as wide as it is taken to be.
		if _, ok := c.size(pWidth); !ok && !c.wider() {
			f.end = min(f.end, p.before.end+c.relRight()-c.pad(pPadRight)-c.pad(pMarginRight))
		}
	}
	if kind := partOf(tag, c.own[pDisplay]); kind == partRow || kind == partRows {
		if !c.auto(pWidth) || !c.auto(pMinWidth) || !c.auto(pMaxWidth) { // the table says how wide it is
			f.endsNear, f.limit = true, infinite
		}
	} else if _, ok := c.size(pWidth); ok && kind != partCell {
		f.endsNear = false
	}
	parentEnd := p.before.end
	if p.before.endsNear {
		parentEnd = max(parentEnd, p.before.left+p.before.width)
	}
	if out := max(f.end-parentEnd, c.relRight()+max(0, -c.pad(pMarginRight))); f.drift > 0 && out > 0 {
		f.stop += out
	}
	if c.outOfFlow() && c.auto(pRight) {
		f.stop = infinite // it does not end where the box around it does
	}
	if p.before.gives > 0 && c.endIn == 0 && layoutOf(tag, c.own[pDisplay]) == layoutCell && f.end >= p.before.end-tinyPx && c.movesRight() == 0 {
		f.gives, f.givesAt = p.before.gives, p.before.givesAt // the last cell ends where the table does
	}
	if p.before.on && p.side && !item && !c.floats() && !c.outOfFlow() {
		p.before.pullsBack(c, 3*edgeRoom) // it takes some of the line itself
		f.narrowClip = f.narrowClip || p.before.narrowClip
	}
	f.back = 0
	if !item {
		f.out = 0
	} else if before := p.before.x - p.before.from(); p.before.gives > 0 && !f.rtl {
		// The box around the row is narrower by a margin below 0, and starts further to the right.
		left, right := max(0, -c.pad(pMarginLeft))*p.before.givesAt, max(0, -c.pad(pMarginRight))*p.before.givesAt
		f.out += right
		f.narrowClip = f.narrowClip || before > 0 && left+right > before/2 && f.cut.right < infinite
	}
	f.opened = f.out
	if after := p.before.later || p.before.x > p.before.from(); clips && f.cut.left > p.before.cut.left {
		f.laterX = false
	} else if c.endIn == 0 && !c.colSure {
		f.laterX = f.laterX || c.drifts || (item || layoutOf(tag, c.own[pDisplay]) == layoutCell) && after || p.stack && p.before.row || c.outOfFlow() && c.auto(pLeft) && !c.auto(pRight)
	}
	if f.rtl {
		f.lack = max(0, p.before.lack+c.pad(pMarginLeft)+c.pad(pMarginRight)+c.pad(pPadLeft)+c.pad(pPadRight)-p.before.across())
	}
	if at := &p.before.origin; c.outOfFlow() && !c.auto(pRight) && c.auto(pLeft) && strings.Contains(c.own[pMinWidth], "%") {
		right, _ := c.px(pRight, at.w)
		least, _ := c.px(pMinWidth, at.w)
		f.doubt = f.doubt || at.x+at.w-right-least < p.before.cut.left-edgeRoom // it starts further to the left
	}
	f.clearInner(c, pClearFirst)
	if c.kids == kidsRow { // the text in it starts there, and a box in it does not
		f.x, f.xBy = f.x+min(c.indent, 0), f.xBy.plus(c.indentBy).plus(rates{2: {0, math.Abs(c.indent)}})
		if f.rtl && c.indent < 0 {
			f.x -= f.putBy // it goes past the right side of the box, so how far that is put does not help
		}
	} else {
		f.x, f.xBy = f.x+c.indent, f.xBy.plus(c.indentBy)
		if f.rtl { // it is on the right of the line, and moves the text the other way
			f.xBy = f.xBy.plus(rates{2: {min(0, -c.indent), max(0, -c.indent)}})
			if c.indent < 0 {
				f.x -= f.putBy
			}
		}
	}
	f.startHi = max(0, f.xBy[2].hi-f.leftBy[2].hi)
	if p.before.on && (tag == "ul" || tag == "ol" || tag == "menu" || tag == "dir") &&
		((!f.rtl && c.pad(pPadLeft) > 0 && f.cut.right < infinite && f.cut.right-f.left < edgeRoom) ||
			(f.rtl && c.pad(pPadRight) > 0 && f.cut.left > -infinite && f.left+f.width-f.cut.left < edgeRoom)) {
		f.xBy = f.xBy.plus(unknownMore)
		f.leftBy = f.leftBy.plus(unknownMore)
	}
	if p.before.on {
		if more := c.signRoom(tag); more > 0 {
			f.yBy[2].hi += more
		}
		if markW, markBy, markUnsure := c.signWidth(tag); markUnsure {
			f.xBy = f.xBy.plus(unknownMore)
			f.yBy = f.yBy.plus(unknownMore)
		} else if markW > 0 {
			f.x, f.xBy = f.x+markW, f.xBy.plus(markBy)
			h, _, by := c.line(c.fonts())
			f.insideMark, f.insideH, f.insideBy, f.insideSrc = markW, h, by, c.lineSrc
		}
	}
	return p
}

// loosely is true when how wide the box c is, which starts at p, depends on what is in it or beside it.
func (f *flow) loosely(c *computed, tag string, p *place) bool {
	before := p.before.tight || p.before.guess
	if c.outOfFlow() {
		before = p.before.origin.loose || p.before.origin.line
	}
	if _, state := c.px(pWidth, 0); state == lenKnown {
		return strings.Contains(c.own[pWidth], "%") && before
	}
	switch {
	case !c.auto(pWidth), partOf(tag, c.own[pDisplay]) == partTable, p.side, p.stack && p.before.row:
		return true
	case c.outOfFlow() && (c.auto(pLeft) || c.auto(pRight)):
		return true
	}
	return before
}

// nonCenterOrigin reports whether a standard or prefixed transform-origin is explicitly set
// to a value other than center (50% 50%).
func (c *computed) nonCenterOrigin() bool {
	if c == nil {
		return false
	}
	nonCenter := func(v string) bool { return v != "" && v != "50%" }
	return nonCenter(c.own[pOriginX]) || nonCenter(c.own[pOriginY]) ||
		nonCenter(c.own[pOriginXAlt]) || nonCenter(c.own[pOriginYAlt])
}

// knownOriginPx returns the element-local transform-origin in px when both axes are known
// without depending on an unknown auto height or conflicting vendor-prefixed origin.
func (c *computed) knownOriginPx() (ox, oy float64, ok bool) {
	if c == nil || c.hasOriginAlt {
		return 0, 0, false
	}
	readAxis := func(s string, size float64, sizeOK bool) (float64, bool) {
		if s == "" {
			if !sizeOK {
				return 0, false
			}
			return size * 0.5, true
		}
		l, valid := evalLength(s, lenCtx{c.font, size, c.rem, c.win})
		if !valid || (l.pct && !sizeOK) {
			return 0, false
		}
		return l.v, true
	}
	ownW, wState := c.px(pWidth, c.room)
	wOK := wState == lenKnown && !c.wideBy.unknown()
	if wOK && c.own[pBoxSizing] != "border-box" {
		ownW += c.pad(pPadLeft) + c.pad(pPadRight)
	}
	ownH, hOK := c.size(pHeight)
	if hOK && c.own[pBoxSizing] != "border-box" {
		ownH += c.pad(pPadTop) + c.pad(pPadBottom)
	}
	ox, okX := readAxis(c.own[pOriginX], ownW, wOK)
	oy, okY := readAxis(c.own[pOriginY], ownH, hOK)
	return ox, oy, okX && okY
}

// drawnAt takes the box being read as drawn where d says. Seen from the box, the edges
// around it lie as far the other way. Without sure, where the box stands before the move is
// a guess, and a word must be inside the edges both before and after it. filled is true for a
// box that is as wide as the room it has.
func (f *flow) drawnAt(c *computed, d drawn, sure, filled bool) {
	if f.page && (d.bigTurn || d.pctUnsure || min(d.times[0], d.times[1]) < 0 || max(d.times[0], d.times[1]) > maxScale) {
		f.cut, f.cutBy = noEdges, edgeRates{} // where it is drawn is not known, which says nothing about the page
		return
	}
	if f.cut != noEdges {
		// Non-full turns and mirrors inside a cutting box are uncertain.
		if d.bigTurn || d.times[0] < 0 || d.times[1] < 0 {
			f.cut = edges{infinite, -infinite, -infinite, infinite}
			return
		}
		// Unresolved percent translate inside a cutting box is uncertain, except
		// horizontal -50% centering on a left:50% positioned box.
		if d.pctUnsure {
			centeredHalf := d.hasPctX && d.pctX < 0 && d.pctX >= -50 && c != nil && c.own[pPosition] == "absolute" && c.own[pLeft] == "50%" && (c.own[pTransform] == "" || !strings.Contains(asciiLower(c.own[pTransform]), "translatey"))
			if !centeredHalf {
				f.cut = edges{infinite, -infinite, -infinite, infinite}
				return
			}
		}
		sx, sy := d.times[0], d.times[1]
		if max(sx, sy) > maxScale {
			// For scale > 2 with a known explicit origin, inverse-map the cut box so a
			// short word that clearly still fits from the box's origin is kept.
			ox, oy, ok := c.knownOriginPx()
			if !ok || sx <= 0 || sy <= 0 {
				f.cut = edges{infinite, -infinite, -infinite, infinite}
				return
			}
			left, right := f.cut.left, f.cut.right
			top, bottom := f.cut.top, f.cut.bottom
			if left > -infinite {
				left = f.x + ox + (left-f.x-ox)/sx + edgeRoom
			}
			if right < infinite {
				right = f.x + ox + (right-f.x-ox)/sx - edgeRoom
			}
			if top > -infinite {
				top = f.y + oy + (top-f.y-oy)/sy
			}
			if bottom < infinite {
				bottom = f.y + oy + (bottom-f.y-oy)/sy
			}
			f.cut = edges{top, right, bottom, left}
			if !math.IsInf(f.brim.y, 1) {
				f.brim.y = f.y + oy + (f.brim.y-f.y-oy)/sy
			}
			if !math.IsInf(f.foot.y, 1) {
				f.foot.y = f.y + oy + (f.foot.y-f.y-oy)/sy
			}
			return
		}
		if (sx > 1 || sy > 1) && c.nonCenterOrigin() && !f.page {
			f.cut = edges{infinite, -infinite, -infinite, infinite}
			return
		}
	}
	x, y, was := d.by[0], d.by[1], f.cut
	f.moved = point{f.moved.x + x, f.moved.y + y}
	if sure {
		f.kept = point{f.kept.x + x, f.kept.y + y}
	}
	if sx := d.times[0]; sx > 1 && sx <= maxScale && !f.page && (filled || c.own[pWidth] != "") && !c.nonCenterOrigin() {
		// Drawn larger from its middle, the box goes out on both sides.
		mid := f.x + (c.outer()-c.pad(pMarginLeft)-c.pad(pMarginRight))/2
		was.left, was.right = max(was.left, mid+(was.left-mid)/sx), min(was.right, mid+(was.right-mid)/sx)
		f.cut = was
	}
	f.cut.left, f.cut.right, f.cutBy.held.x = f.cut.left-x, f.cut.right-x, f.cutBy.held.x-x
	f.cut.top, f.cut.bottom = f.cut.top-y, f.cut.bottom-y
	f.foot.y, f.brim.y, f.slimLeft, f.slimEnd = f.foot.y-y, f.brim.y-y, f.slimLeft-x, f.slimEnd-x
	if !sure {
		f.cut, f.foot.y, f.brim.y = f.cut.and(was), min(f.foot.y, f.foot.y+y), min(f.brim.y, f.brim.y+y)
	}
}

// pullsBack counts a margin below 0 at the left of an element in a line that does not stand at the
// left. The line is shorter by it, so what else is in it stands further to the right, and it can go
// past what is shown there. Less than limit px is not enough for that.
func (f *flow) pullsBack(c *computed, limit float64) {
	if f.push == 0 {
		return
	}
	f.back += max(0, -c.pad(pMarginLeft)) * f.push
	f.narrowClip = f.narrowClip || f.back >= limit && f.cut.right < infinite
}

// settleFar takes a place more than farthest from the start of the page as one that is not known:
// lengths that are each less than that can add up to more than a browser counts to.
func (f *flow) settleFar() {
	if math.Abs(f.x) > farthest && !f.xBy.since(f.leftBy).unknown() {
		f.xBy = f.xBy.plus(unknownRates)
	}
	if math.Abs(f.y) > farthest && !f.yBy.unknown() {
		f.yBy = f.yBy.plus(unknownRates)
	}
}

// leave ends the box of an element and goes to where the next one starts. It returns
// what was in the box, if that has a place among the others.
func (f *flow) leave(c *computed, tag string, item bool, p place) (in inBox) {
	defer f.settleFar()
	f.inBox = onLine{}
	f.clearInner(c, pClearLast)
	switch {
	case !p.boxed:
		f.trail = p.before.trail
		f.relY, f.relYBy, f.asks = p.before.relY, p.before.relYBy, p.before.asks
		f.relX, f.relOut, f.doubt, f.raised, f.drift, f.stop = p.before.relX, p.before.relOut, p.before.doubt, p.before.raised, p.before.drift, p.before.stop
		f.opened = p.before.opened
		f.origin.line, f.origin.lineX, f.origin.lineAt, f.origin.lineY, f.origin.lineCut = p.before.origin.line, p.before.origin.lineX, p.before.origin.lineAt, p.before.origin.lineY, p.before.origin.lineCut
		f.origin.lineLeft, f.origin.lineSide = p.before.origin.lineLeft, p.before.origin.lineSide
		if f.on {
			f.span(c, tag, &p.before.stood)
			out, by := c.beside(tag, pMarginRight, pPadRight)
			f.x, f.xBy, f.flat = f.x+out, f.xBy.plus(by), f.flat+out
			f.vague = f.vague || c.shifted()
		}
		return in
	case !p.before.on || c.outOfFlow():
		under, narrowClip := f.endsAbove(c, tag, p), f.narrowClip
		f.closes()
		under = under || f.late
		if p.before.on && partOf(tag, c.own[pDisplay]) == partTable {
			f.finish(c, &p)
			in = c.filled(tall{f.y - p.y + c.pad(pPadBottom), f.yBy.since(p.inBy).plus(c.rate(pPadBottom, false))}, p.captions)
			in.end, in.endBy = f.cut.bottom, f.cutBy.bottom
		}
		*f = p.before
		f.under, f.narrowClip = under, f.narrowClip || narrowClip
		return in
	}
	f.doubt, f.lack, f.out, f.opened, f.laterX = p.before.doubt, p.before.lack, p.before.out, p.before.opened, p.before.laterX
	if f.back = 0; p.side {
		f.back = p.before.back
	}
	if item && f.rtl { // what comes after it is pulled to the right
		p.before.out += max(0, -c.pad(pMarginLeft)) + max(0, -c.pad(pMarginRight))
	}
	f.base, f.baseW, f.raised = 0, 0, p.before.raised // what is in the box says nothing about the line it stands on
	under := !item && !p.stack && f.endsAbove(c, tag, p)
	past := !p.columns && (f.col.past || f.pastColumn())
	farBy := f.xBy.since(p.xBy).or(rates{})                   // of how far the last line reaches into the box
	if c.far[pTextIndent] && f.line == 0 && f.far <= f.left { // there is no line that it moves
		farBy = f.leftBy.since(p.xBy)
	}
	shift := 0.0
	shiftX := 0.0
	if c.own[pPosition] == "relative" {
		shift = c.offset()
		if v, state := c.px(pLeft, c.room); state == lenKnown {
			shiftX = v
		} else {
			shiftX = -c.pad(pRight)
		}
	}
	if c.hasListMarker(tag) && !f.later && f.line == 0 && f.low <= f.y && f.y == p.y+shift+c.pad(pPadTop) {
		h, _, by := c.line(c.fonts())
		f.settle()
		f.grow(by, c.lineSrc)
		f.line = max(f.line, h)
	}
	f.insideMark = 0
	bare := f.bare
	f.finish(c, &p)
	last, late, head := f.last, f.late, f.head
	if p.open && !f.open {
		p.y, p.yBy, p.inBy = p.y+c.zoomedBy(f.top-shift-p.y), p.yBy.plus(f.topBy.since(p.inBy)), f.topBy
	}
	highBy := f.yBy.since(p.inBy).plus(c.rate(pPadBottom, false))
	below, owed, pull := c.margin(pMarginBottom, tag), f.margin, f.pull
	belowBy, owedBy, open := c.marginBy(pMarginBottom, tag), f.marginBy, f.open
	full := tall{f.y - shift - p.y + c.pad(pPadBottom), highBy}
	in = c.filled(full, p.captions)
	high := in.high
	if high.px != full.px && !p.side && !p.stack { // a margin does not go through the end of a box with a height
		owed, pull, owedBy = 0, 0, rates{}
	}
	end := p.y + c.zoomedBy(high.px)
	highBy = high.by
	in.first, in.head = f.first-p.y, head-shift-p.y
	if c.zoom > 0 {
		highBy, owed, pull = highBy.times(c.zoom, c.zoom), c.zoomedBy(owed), c.zoomedBy(pull)
	}
	if c.less && !p.side && (c.minH != c.maxH || c.clamps) {
		highBy = highBy.plus(less(end - p.y))
	}
	endBy := p.yBy.plus(highBy)
	if p.holds && !c.floats() && !p.side {
		if all, _, _ := p.before.at(p.y, high.px, false); all.left+all.right >= p.before.width {
			// It has no room beside them, and can be below them.
			endBy[2].hi = max(endBy[2].hi, p.before.below(end)-p.y)
		}
	}
	width, state := c.px(pWidth, limited(p.before.width/c.scale()))
	wideBy := c.rate(pWidth, false)
	if state != lenKnown {
		width = max(0, f.far-shiftX-p.x+c.pad(pPadRight))
		wideBy = farBy.plus(c.rate(pPadRight, false))
		if item {
			width = max(width, c.leastW)
			wideBy[2].hi += max(0, c.wordsW-width)
		}
	} else if c.leastW > width {
		width = max(width, min(c.leastW, f.far-shiftX-p.x+c.pad(pPadRight)))
	}
	if p.put != 0 && state != lenKnown {
		width = max(0, width-p.put) // what comes next starts where it does without that
		wideBy[2].hi, wideBy[2].lo = wideBy[2].hi-p.putHi, wideBy[2].lo-p.putLo
	}
	width = c.zoomedBy(width)
	if c.opaque(pWidth) || c.opaque(pMinWidth) {
		wideBy = wideBy.plus(unknownMore)
	}
	if c.unsure(pMarginRight) || c.floats() && c.unsure(pMarginLeft) {
		wideBy = wideBy.plus(unknownRates)
	}
	broad := f.broad && (state != lenKnown || layoutOf(tag, c.own[pDisplay]) == layoutCell)
	if broad && p.side {
		wideBy = wideBy.plus(unknownMore)
	}
	if v := c.own[pZoom]; v == opaqueValue && c.zoom > 0 {
		endBy = endBy.plus(unknownRates)
	}
	// A box in a row, one that is a share of the box around it and one that is drawn beside its place.
	vague := state != lenKnown && f.vague || item || layoutOf(tag, c.own[pDisplay]) == layoutCell && !p.sizes(f, c, width) ||
		strings.Contains(c.own[pWidth]+c.own[pMinWidth], "%") || c.shifted()
	floats, loose := f.floats, f.loose || (p.holds && len(f.floats) > 0) || wideBy.unknown()
	rough, drawn, deep, deepBy, first := f.rough, f.drawn, f.deep, f.deepBy, f.first
	narrowClip, slimExtra, bottomUnsure := f.narrowClip, f.slimExtra, f.bottomUnsure
	if p.side && item && below < -min(edgeRoom, c.lineHeight()/2) && !f.page && f.cut != noEdges && (f.hazy || (f.far-f.left)*wideLetters > f.width) {
		narrowClip = true // its text can be lower than it is taken to be, and the row ends above that
	}
	cover := c.covers(f.cover-p.before.cover, high.px) * c.scale()
	rowBelow, rowRoom := f.rowBelow, f.rowRoom
	folds, snaps := f.folds, f.snaps
	*f = p.before
	if more := max(1, c.scale()); more > 1 {
		folds, snaps = p.before.folds+more*(folds-p.before.folds), p.before.snaps+more*(snaps-p.before.snaps)
	}
	f.folds, f.snaps = folds, snaps
	if p.side || c.floats() {
		if f.line > 0 || f.later || c.floats() { // it can stand below what is beside it
			f.folds += max(0, end+below-p.y+c.margin(pMarginTop, tag)) + max(0, f.gapY)
		}
		f.turn = p.side
	}
	if partOf(tag, c.own[pDisplay]) == partRows {
		f.rowBelow, f.rowRoom = rowBelow, rowRoom
	}
	f.vague = f.vague || vague
	f.broad = f.broad || broad || c.widthUnknown()
	f.narrowClip = f.narrowClip || narrowClip
	if c.auto(pHeight) && bottomUnsure {
		f.bottomUnsure = true
	}
	if (!c.hard(pOverflowY) || c.maxH >= infinite) && !p.side {
		f.slimExtra = max(f.slimExtra, slimExtra)
	}
	if p.isLegend {
		legendH := end - p.before.legendTop
		f.y = p.before.legendTop + max(p.before.legendRim, legendH) + p.before.legendPad
		f.low, f.line, f.legendSet = f.y, 0, false
		return in
	}
	if p.side && !c.floats() {
		if cover > 0 {
			f.reach = max(f.reach, end+below+cover)
		}
	} else {
		f.cover += cover
	}
	if past || f.col.on && !c.auto(pBreakAfter) && c.own[pBreakAfter] != breakAvoid {
		f.nextColumn()
	}
	f.loose, f.rough, f.drawn, f.under = f.loose || loose, rough, f.drawn || drawn, under || late
	f.sink(deep, deepBy)
	if cell := layoutOf(tag, c.own[pDisplay]) == layoutCell; (cell || !p.side) && math.IsInf(f.first, -1) {
		f.first = first
	}
	if !p.holds {
		f.floats = floats
	}
	if c.floats() && !item {
		top, w := p.y-c.margin(pMarginTop, tag), width+c.pad(pMarginLeft)+c.pad(pMarginRight)
		most := w * wideLetters
		if loose {
			most = infinite
		}
		if state == lenKnown {
			w = c.outer()
			most = w
		} else {
			w = min(w, f.width)
			most = min(most, f.width)
			if least, _ := c.need(); c.leastInner() > 0 {
				w, most = max(w, least), max(most, least)
			}
		}
		f.floated(c, float{top: top, topBy: p.yBy, bottom: end + below, bottomBy: endBy.plus(belowBy), edBy: wideBy}, w, most)
		if wideBy.unknown() {
			f.grow(unknownMore, nil) // what comes next can be below it
		}
		return in
	}
	f.far = max(f.far, p.x+width)
	f.later = true
	if p.side && item && below < 0 {
		f.drawn = true // the row, and so the box around it, can end above the text in it
	}
	if !p.side {
		if f.open && !open {
			f.open, f.top, f.topBy = false, p.y, p.yBy
		}
		if !open {
			f.move(p.y - f.y)
		}
		f.x, f.y, f.line, f.low, f.margin, f.pull = f.left, end, 0, end, owed, pull
		f.xBy, f.yBy, f.marginBy = f.leftBy, endBy, owedBy
		f.lineBy, f.lined, f.lineSrc = rates{}, false, nil
		if f.fresh(); !math.IsInf(last, -1) {
			f.last = last
			if math.IsInf(f.head, -1) {
				f.head = head
			}
		}
		f.addMargin(below, belowBy)
		return in
	}
	if tag == "marquee" {
		width += max(0, c.pad(pMarginRight))
		if state == lenKnown {
			width += c.pad(pPadLeft) + c.pad(pPadRight)
		}
	}
	if p.one && !item && tag != "marquee" && layoutOf(tag, c.own[pDisplay]) == layoutBox { // what comes next stays beside it
		if _, most := c.px(pMaxWidth, 0); state == lenKnown && most == lenKnown && !c.unsureMost && !strings.Contains(c.own[pMaxWidth], "v") {
			width = min(width, c.zoomedBy(c.wide+c.pad(pPadLeft)+c.pad(pPadRight)))
		}
		if least, state := c.px(pMinWidth, p.before.width); state == lenKnown {
			width = max(width, least)
		}
		width += max(0, c.pad(pMarginRight))
	}
	f.flat += max(0, p.x-f.x) + width + max(0, c.pad(pMarginRight))
	if formControl(tag) && !item {
		if state == lenKnown {
			wideBy = wideBy.plus(farBy)
		}
		if back := c.pad(pMarginRight); back < 0 { // what comes next starts over it, or before it
			width, wideBy = width+back, wideBy.plus(c.rate(pMarginRight, false))
		}
	}
	f.x, f.xBy = p.x+width, p.xBy.plus(wideBy)
	f.tie, f.breaks, f.bound, f.paired = max(0, f.x-f.from()), false, false, false // a line can end after a box
	if f.xBy.since(f.leftBy).unknown() && !item && layoutOf(tag, c.own[pDisplay]) != layoutCell {
		f.grow(unknownMore, nil) // what comes next can be on the line below
	}
	switch {
	case layoutOf(tag, c.own[pDisplay]) == layoutBox:
		wasLine := f.line
		boxH := max(0, end+below-f.y)
		f.line = max(f.line, boxH)
		by := endBy.plus(belowBy).since(f.yBy)
		f.grow(by, nil)
		if !item {
			if c.zoom > 0 || c.scale() != 1 {
				p.sill = nil
			}
			if s := p.sill; s != nil {
				f.begin().hangs = true
				low := end + below - s[1]
				if math.IsInf(low, -1) {
					low = 0
				}
				f.sits(c, tag, end+below-f.y, low, end+below-s[0], deep, true)
			} else {
				f.sits(c, tag, end+below-f.y, end+below-last, end+below-head, deep, false)
			}
			f.bare = max(f.bare, min(bare, max(0, -by[2].lo))) // text on the line around it is no higher up
		}
		extra := 0.0
		if in.first < 0 && !item && !math.IsInf(in.first, -1) {
			// The letters around it stand as high as the ones in it that stick out above it.
			extra = c.lineHeight()/4 - in.first
		}
		if p.sill != nil {
			extra = 0
		} else if va := c.own[pVAlign]; !item && boxH > 0 && va != "top" && va != "bottom" {
			if wasLine > 0 {
				// A baseline in [0, boxH] can make the line at most max(wasLine, boxH+ascent),
				// never boxH above plus boxH below the baseline at once.
				if b := max(0, boxH+0.85*wasLine-f.line); b > extra {
					extra = b
				}
			} else if f.boxH == 0 {
				f.boxH = boxH
			}
		}
		if extra > 0 {
			f.lineBy[2].hi += extra
			f.stood.room += extra
		}
	default:
		f.cells = !item && !c.floats()
		f.low = max(f.low, end+below)
		f.grow(endBy.plus(belowBy).since(f.yBy), nil)
	}
	return in
}

// finish goes to where the box c ends, which started at p.
func (f *flow) finish(c *computed, p *place) {
	f.newline()
	if p.holds {
		f.clear("both")
	}
	if c.own[pEdgeLow] == edgeMay && f.margin+f.pull != 0 && !p.side {
		// With a border the margin stays apart from the one after the box.
		f.yBy = f.yBy.plus(rates{2: {f.pull, f.margin}})
	}
	if c.pad(pPadBottom) > 0 || c.own[pEdgeLow] == edgeLine || p.side || p.stack || (!f.open && c.minH == c.maxH) || c.keepsMargins() || c.clipH < infinite || c.clipW < infinite && c.own[pOverflowX] != "clip" {
		f.settle()
	}
	if f.open && (c.minH > 0 || c.heightBy != rates{}) {
		f.settle() // the margins above and below a box with a height stay apart
	}
}

// filled is the box with something in it that is as high as full says, with its captions.
func (c *computed) filled(full, captions tall) inBox {
	high := c.fit(tall{full.px - captions.px, full.by.minus(captions.by)}).plus(captions)
	in := inBox{full: full, high: high, spare: tall{px: max(0, high.px-full.px)}}
	switch {
	case c.maybe == nil && c.heightBy == (rates{}) && c.maxH >= infinite && full.px-c.win.dip(full.by) >= c.minH: // it is full
	case c.minH > 0 || c.heightBy != (rates{}) || c.maybe != nil:
		in.spare.by = high.by.minus(full.by)
	}
	return in
}

// fit is how high the box is with something in it that is as high as full says.
func (c *computed) fit(full tall) tall {
	high := tall{min(max(full.px, c.minH), c.maxH), full.by}
	switch {
	case c.minH == c.maxH, c.heightBy.unknown():
		high.by = c.heightBy
	case c.minH > 0 || c.maxH < infinite || c.heightBy != rates{}:
		within := func(v float64) float64 { return min(max(full.px+v, c.minH), c.maxH) - high.px }
		high.by[2] = rate{within(high.by[2].lo), within(high.by[2].hi)}
		high.by = high.by.or(c.heightBy)
	}
	if m, by := c.maybe, full.by[2]; m != nil {
		high.by[2].add(min(max(full.px+by.lo, m.minH.lo), m.maxH.lo) - high.px)
		high.by[2].add(min(max(full.px+by.hi, m.minH.hi), m.maxH.hi) - high.px)
	}
	if c.minHBy > 0 {
		high.by[2].add(min(max(full.px+full.by[2].lo, c.minH-c.minHBy), c.maxH) - high.px)
	}
	return high
}

// mayRise notes that the box c, which has just been read and started at p, can have more room
// beside the others in the row than it was given, and then less lines.
func (f *flow) mayRise(p *place, c *computed) {
	was := &p.before // at the end of what is before it in the row
	if more := max(f.y+f.line, f.low) - max(was.y+was.line, was.low, was.y+c.lineHeight()); more > 0 {
		f.lineBy[2].lo -= more
	}
}

// leftOut notes that something is left out since was, if that took up room.
func (f *flow) leftOut(was *flow) {
	f.rough = f.rough || f.y != was.y || f.line != was.line || f.low != was.low || f.margin != was.margin || f.pull != was.pull
}

// sink notes text that is shown with its middle at y.
func (f *flow) sink(y float64, by rates) {
	switch {
	case y > f.deep:
		f.deep, f.deepBy = y, by
	case y == f.deep:
		f.deepBy = f.deepBy.or(by)
	}
}

// endsAbove is true when a box that is as high as what is in it, and cuts off what is below
// it, ends above text in it. A margin below 0 can do that.
func (f *flow) endsAbove(c *computed, tag string, p place) bool {
	if f.page || math.IsInf(f.deep, -1) || !c.hard(pOverflowY) && !c.trimmed() || layoutOf(tag, c.own[pDisplay]) == layoutCell ||
		tableTags[tag] || strings.HasPrefix(c.own[pDisplay], "table") {
		return false
	}
	end := *f
	end.newline()
	end.clear("both")
	end.settle()
	if !end.drawn {
		return false
	}
	dip := c.win.dip(end.yBy.since(f.deepBy))
	if math.IsInf(dip, 1) {
		dip = 0
	}
	low := c.pad(pPadBottom)
	for t := c.trim; t != nil; t = t.next { // when its height is not known, its shape does not cut the text at the end
		low = min(low, max(0, c.pad(pPadBottom)-t.at(c.found).off))
	}
	return f.deep+dip >= max(end.y+low, p.y+c.minH)
}

// slack is how much of the height of text can be cut off above and below its middle.
func (f *flow) slack(c *computed, h float64) float64 {
	if f.rough {
		return -0.35 * min(c.font, h)
	}
	return 0.15 * c.font
}

// br ends a line that is at least h high. by and src are for grow.
func (f *flow) br(c *computed, h float64, by rates, src *byte) {
	f.shutStrips()
	f.insideMark, f.flat, f.ran, f.out, f.back = 0, 0, ran{}, f.opened, 0
	if f.line == 0 {
		f.settle()
	}
	f.grow(by, src)
	held, was := f.line > 0 || f.stood.begun, f.stood
	if f.letters(c, h, 0); f.stood.raised {
		h = max(h, f.stood.up+f.stood.down)
	}
	if held { // beside something else its own letters ask for no room there: see excess
		f.stood.own, f.stood.ownHigh = was.own, was.ownHigh
	}
	more := f.unsaid() - max(0, h-f.line)
	f.line = max(f.line, h)
	f.lineBy[2].hi += max(0, more)
	f.lineBy[2].lo -= f.excess()
	f.lineEnd(f.line)
	f.firstLine(f.line)
	if f.lateUnsure {
		f.yBy = f.yBy.plus(unknownMore)
	}
	f.x, f.y, f.line, f.xBy, f.taken = f.left, f.y+f.line, 0, f.leftBy, beside{}
	f.startHi, f.tie = 0, 0
	f.yBy, f.lineBy, f.lined, f.lineSrc, f.more, f.boxH, f.bare = f.yBy.plus(f.lineBy), rates{}, false, nil, 0, 0, 0
	f.fresh()
}

// off is true when something at x and y, w wide and h high, is cut off. slack is how much
// of its height above and below the middle must be cut off as well.
func (e *edges) off(x, y, w, h, slack float64) bool {
	return y+h/2-slack >= e.bottom || y+h/2+slack <= e.top || x+w/2 > e.right+edgeRoom || x+w/2 < e.left-edgeRoom
}

// follows is true when the place or the size of text with the style c can move with the
// window.
func (f *flow) follows(c *computed) bool {
	return f.on && (f.xBy != (rates{}) || f.yBy != (rates{}) || f.leftBy != (rates{}) || f.lineBy != (rates{}) ||
		f.cutBy != (edgeRates{}) || c.fontBy != (rates{}) || c.spacingBy != (rates{}) || c.wordSpaceBy != (rates{}) || c.lineBy() != (rates{}))
}

// joinsPictures is true for a part of a table whose cell some mail apps make wide enough on an old
// page for a picture and the word after it, as it has no width of its own.
func (c *computed) joinsPictures(part tablePart) bool {
	switch {
	case part == partTable:
		return true
	case c.floats() || c.outOfFlow():
		return false
	case part == partCell:
		return c.noWidth
	}
	return part == partRows || part == partRow
}

// pastPicture is true for a word that starts with r straight after a picture that is as wide
// as its line. The line can end there, so the word is on the next one, however narrow it is. In a
// cell some mail apps keep the two together. Where letters stand on the line as well, how much of
// it is taken is not known.
func (f *flow) pastPicture(c *computed, r rune) bool {
	return f.split && !c.nowrap && !f.one && !f.inCell && f.line > 0 && f.xBy == f.leftBy &&
		math.Abs(f.x-f.from()-f.room(true)) < tinyPx && f.flat <= f.x-f.from()+tinyPx &&
		f.x > f.from()+f.tie-1 && // not pulled back from the end of the picture
		(unicode.IsLetter(r) || unicode.IsDigit(r))
}

// text lays out s and calls emit with each piece of it and whether it can be seen. emit is
// nil for text that is left out.
func (f *flow) text(s string, c *computed, emit func(piece string, shown bool)) {
	// A word in the fonts of the style, when their letters are of known widths, and one in a
	// font that is not known.
	var word, other extent
	if !f.guess { // the widths of the letters say nothing in a line of another width
		word.set = c.fonts()
	}
	h, high, by := c.line(c.fonts())
	high = max(high, f.liftedLine(c, h))
	if c.scaled { // how large the letters are is not worked out
		by, f.xBy = by.plus(unknownMore), f.xBy.plus(unknownMore)
	}
	// The letters and the space between them get wider with the font.
	ws := max(0, c.wordSpace)
	spaceBy, wsBy, slackBy := c.spacingBy.or(rates{}), c.wordSpaceBy.or(rates{}), c.fontBy.times(0.15, 0.15)
	fluid := c.fontBy != (rates{}) || spaceBy != (rates{}) || wsBy != (rates{})
	from, shown, slack := 0, true, f.slack(c, h)
	var top tall  // the middle of the first word of the piece
	var on onLine // and its line
	at := f.left + (f.end-f.left)*f.push
	lead := 0.0 // how far from the left a line in the middle or at the end starts at least
	if f.alone && f.push > 0 && f.line == 0 && !c.indented && !f.guess && !f.tight && len(f.floats) == 0 && f.end >= f.left+f.width {
		lead = max(0, f.width-c.oneLine(s, 0, 0)) * f.push
	}
	bottom := f.cut.bottom
	if !f.held {
		bottom += f.grown
	}
	trackSlimY := emit != nil && bottom < infinite && f.slim < f.width && !c.nowrap
	slimRoom := max(1, f.slim-f.taken.left-f.taken.right)
	slimLineX, slimLines, deskLines := max(0, f.x-f.from()), 1, 1
	slimGap := 0.0
	if f.line > 0 {
		slimGap = c.font / 4
	}
	aim := f.align(s, c, at)
	noteSlim := func(start int, x, y, width float64, piece string, wrapped bool) {
		if emit == nil || !visibleText(piece) {
			return
		}
		mid := max(at-width*(f.push-0.5), f.left+width/2)
		if f.push == 0.5 { // the last word is half of the line to the right of the middle
			mid = max(mid, at+(x-f.from())/2)
		}
		if aim.on {
			mid = min(mid, aim.middle(start, width, c))
		}
		far := x + width/2
		if f.push > 0 {
			far = max(far, mid-edgeRoom)
		}
		if f.away > 0 && x-f.away < f.cut.left-tinyPx || f.bend.on && f.bends(y, h) {
			f.narrowClip = true // it can have less room there, and more lines
		}
		if f.gives > 0 || f.putBy > 0 {
			if f.furthest(x, width, mid, c.nowrap) > min(f.cut.right, f.slimEnd)+edgeRoom {
				f.narrowClip = true
			}
		}
		if c.rtl && !c.keepsOrder(s) { // it can be the last one to the right
			last := f.from() + max(f.flat, width) - width/2
			if f.end > f.left { // the line ends there
				last = min(last, f.end+f.drift-min(width, c.font)/2)
			}
			if last+max(0, f.relX) > f.cut.right+edgeRoom {
				f.narrowClip = true
			}
		}
		if f.drift > 0 && min(far+f.drift, max(f.stop, x+width)-width/2)+max(0, f.relX) > f.cut.right+edgeRoom {
			f.narrowClip = true
		}
		if x+width/2 < f.slimLeft-tinyPx && (f.push == 0 || mid < f.slimLeft) {
			f.narrowClip = true
		}
		if far+f.aside > f.wideCutX || f.aside > 0 && far+f.aside > f.cut.right {
			f.narrowClip = true
		}
		if f.leans > 0 && x+width/2+f.aside+f.leans > f.cut.right+edgeRoom {
			f.narrowClip = true
		}
		if f.longer > 0 && f.push > 0 && far+f.longer*f.push > f.cut.right {
			f.narrowClip = true
		}
		if f.slimCutX < infinite {
			switch {
			case c.nowrap || c.space == spacePre:
				if x+width > f.slimCutX+edgeRoom {
					f.narrowClip = true
				}
			case f.left > f.slimCutX+edgeRoom:
				if x+width/2 > f.slimCutX+edgeRoom {
					f.narrowClip = true
				}
			default:
				if !strings.ContainsRune(piece, '/') && width > slimRoom+edgeRoom {
					f.narrowClip = true
				}
			}
		}
		if trackSlimY {
			if wrapped {
				deskLines++
			}
			if slimLineX > 0 && slimLineX+slimGap+width > slimRoom {
				slimLines++
				slimLineX = 0
			} else if slimLineX > 0 {
				slimLineX += slimGap
			}
			slimLineX += width
			slimGap = c.font / 4
			if slimLines > deskLines {
				extra := float64(slimLines-deskLines) * h
				if y+h/2-slack+f.slimExtra+extra >= bottom {
					f.narrowClip = true
				}
			}
		}
	}
	// see ends a piece before the word at start, which is at x and y, when that word can be
	// seen and the words before it cannot, or the other way round.
	see := func(start int, word string, x, y, width, wide, middle float64, odd bool, xBy rates) {
		over := f.overLine(c, word, width, wide)
		y += f.relY
		midBy := f.yBy.plus(f.mid(by, c.lineSrc)).plus(f.relYBy)
		midBy[2].lo -= f.sunkBy(c, h, y-f.relY)
		if extra := f.textAlignExtra(h); extra > 0 {
			if extra >= unknownPx {
				midBy = midBy.plus(unknownMore)
			} else {
				midBy[2].hi += extra
			}
		}
		if f.page { // a place that is not known says nothing about the page
			xBy, midBy = xBy.known(), midBy.known()
		}
		if x < f.cut.left {
			x, middle = x+lead, middle+lead
		}
		if f.figure != nil && !odd {
			odd = !f.inFigure(f.middleOf(s[start:], x, width, c), y+h/2)
		}
		odd = odd || !f.wordInStrips(start, c.font) || over
		stays := f.gives * min(f.push, f.givesAt) // the right side of a box stays there when the box is narrower
		slides := f.slides - stays
		xBy[2].hi -= stays
		mid := max(at-width*(f.push-0.5), f.left+width/2) // of the last word on a line, or of the line
		far := mid
		if f.push == 0.5 { // the last word is half of the line to the right of the middle
			far = max(far, at+(x-f.from())/2)
		}
		if aim.on {
			far = min(far, aim.middle(start, width, c))
			if f.fits { // as for what stands at the left side of such a box
				far = min(far, at-aim.low*f.push+x-f.from()+width/2)
			}
		}
		if f.push == 0.5 {
			far += f.further / 2
		}
		inView := func(xBy rates) bool {
			pushed := odd && !f.page || f.push > 0 && (far > f.cut.right+edgeRoom || mid < f.cut.left-edgeRoom)
			pushed = pushed || f.push == 0 && f.further > 0 && x+width/2+f.further > f.cut.right+edgeRoom
			if in := c.indentIn(); f.spill > 0 && in+width > max(0, f.width-f.spill)+1 { // it does not fit in the column, so it starts where that does
				pushed = pushed || f.from()+in+width/2+f.spill > f.cut.right+edgeRoom
			}
			if end := x + width; f.relX > 0 { // width can be that of more words
				if f.push > 0 {
					end = max(end, far)
				}
				pushed = pushed || end+f.relX > f.cut.right+edgeRoom
			}
			if end := f.left + f.width; f.doubt || f.rtl && (end-f.lack-width/2 < f.cut.left || f.out > 0 && end+f.out-width/2 > f.cut.right) ||
				!f.rtl && f.out > 0 && f.furthest(x, width, mid, c.nowrap)+f.out > f.cut.right+edgeRoom {
				f.narrowClip = f.narrowClip || emit != nil && (f.cut.left > -infinite || f.cut.right < infinite)
			}
			if f.relOut > 0 && !f.page {
				middle := x + width/2
				if f.push > 0 {
					middle = mid
				}
				if least := middle - f.relOut; f.laterX || least >= f.cut.left-edgeRoom {
					f.narrowClip = f.narrowClip || emit != nil && least+min(0, xBy[2].lo) < f.cut.left-edgeRoom
				} else {
					pushed = true
				}
			}
			unsure := func(less float64) bool {
				xBy[2].hi -= less
				end := x + width/2
				if f.push > 0 {
					end = max(end, far)
				}
				return slides > less && end+slides-less > f.cut.right+edgeRoom || f.unsure(c.win, middle, y+h/2, slack, xBy, midBy, slackBy)
			}
			if less := max(0, f.soft-stays) * softPart; !pushed && unsure(0) {
				if pushed = less == 0 || unsure(less); !pushed && emit != nil {
					f.narrowClip = true // it can go past the edge, and most likely it does not
				}
			}
			footCut := f.foot.set && f.relY >= max(h, 1) && y+h/2-slack >= f.foot.y
			return !pushed && !footCut && !f.besideColumn(y, h) && !f.cut.off(x, y, width, h, slack) &&
				(f.taken.lower == 0 || !f.cut.off(x-f.taken.lower, y, width, h, slack))
		}
		seen := inView(xBy)
		if cut := f.cut; !seen && f.sharesBy > 0 && cut.left == f.sharesIn.left && cut.right == f.sharesIn.right {
			// What stands after the box can keep it further to the left, and the text in view.
			f.cut.right += f.sharesBy
			seen, f.cut = inView(xBy), cut
			f.narrowClip = f.narrowClip || seen && emit != nil
		}
		if seen {
			f.sink(y+h/2-slack, midBy)
		}
		here, line := tall{y + h/2 - slack, midBy}, f.shown(c, seen)
		if top == (tall{}) {
			top, on = here, line
		}
		if seen != shown || ((f.pieces || f.cut.bottom < infinite) && seen && (here != top || line.id != on.id)) {
			f.piece, f.pieceOn = top, on
			emit(s[from:start], shown)
			from, shown, top, on = start, seen, here, line
		}
	}
	gap := 0.0
	if word.set != 0 {
		word.list, gap = c.typeface.list, c.gaps(word.set, &word)
	}
	other.set, other.gap[otherFont], other.whole = 1<<otherFont, c.font/4*wideLetters+ws, c.nowrap
	if c.typeface.mono { // a space is as wide as a letter
		other.gap[otherFont] = max(other.gap[otherFont], monoWidth*c.font+ws)
	}
	// The word here ends at end. Up to past it is not measured again: a sign before past is not
	// in the table, so the rest of the word is measured only from there on.
	end, past, nbsp := 0, 0, false
	joined, joinedTo := 0.0, 0 // how wide the run around a space that joins words is, and where it ends
	more := 0.0                // how much farther to the right a word can be of a line that has to stay beside a float
	if f.one && c.nowrap && len(f.floats) > 0 {
		if least := c.runWidth(s, 0, 0); least > 0 {
			more = max(0, c.oneLine(s, 0, 0)/least-1)
		}
	}
	flatSet, flatGap := families(0), other.gap[otherFont] // for f.flat, where all of the text is on one line
	if f.oneLiner && !c.nowrap && !f.one {
		if flatSet = c.inTable(); flatSet != 0 {
			var e extent
			c.gaps(flatSet, &e)
			flatGap = min(flatGap, e.gapMost())
		}
	}
	turns := !c.nowrap || !f.one // a line can end before the next word
	stays := false               // the text that does not wrap fits beside the picture before it
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		// A space that no line ends at (&nbsp;) is not a break opportunity.
		if unicode.IsSpace(r) && (word.set == 0 || r != 0xA0) {
			if nonCollapsibleSpace(r) {
				if f.cells {
					f.newline()
				}
				lh := h
				if lh == 0 && !c.lineSaid && c.block.font > 0 {
					lh = c.block.font * normalLine
				}
				sw := 0.0
				if r == 0xA0 && word.set == 0 && c.font > 0 {
					sw = c.font/4 + ws
				}
				if f.line == 0 {
					f.settle()
					f.fonts, f.ahead = 0, 0
					f.fit(sw, sw*wideLetters, 0, lh, lh)
				}
				f.grow(by, c.lineSrc)
				if lh > f.line { // how high a line with only such a space is is not worked out
					f.bare += lh - f.line
					f.lineBy[2].lo -= lh - f.line
				}
				if lh > 0 {
					f.letters(c, lh, f.y)
				}
				if lo, hi, ok := spaceWidth(r); ok && c.font > 0 {
					if c.typeface.mono {
						hi = max(hi, monoWidth)
					}
					if word.set == 0 { // as with the letters around it
						hi *= wideLetters
					}
					f.flat += hi*c.font + ws
					breaks := r != 0x2007 && r != 0x202F // a line can end after the others
					if !breaks && !c.nowrap {
						if i >= joinedTo {
							joined, joinedTo = c.joined(s, i, f.x-f.from()-f.tie)
							if joined > f.room(true) && joined <= f.across() && !f.one && !c.cellNowrap { // it fits below the floats
								if f.tie > 0 {
									f.carry(f.from()+f.tie, f.leftBy.plus(f.taken.leftBy), joined*wideLetters, lh)
								}
								f.fit(joined, joined*wideLetters, 0, lh, lh)
							}
						}
						breaks = joined <= f.space() // the line can end before all that it joins
					}
					f.putRun(lo*c.font, lo*c.font, hi*c.font+ws, lh, breaks && !c.nowrap && f.gap, by, c.lineSrc, false)
					f.xBy = f.xBy.plus(c.fontBy.times(lo, hi))
					f.xBy[2].hi += (hi-lo)*c.font + ws
					if room := f.space(); !c.nowrap && room > 0 {
						f.reserve(lo * c.font)
						if f.more += (hi-lo)*c.font + ws; f.x+f.more > f.from()+room {
							f.more = max(0, f.more-room)
							f.yBy[2].hi += lh // it can take one more line
						}
					}
					f.gap, f.lead, nbsp = breaks, 0, !breaks
					i += n
					continue
				}
				f.line = max(f.line, lh)
				if sw > 0 {
					f.flat += sw * wideLetters
					f.x, f.xBy = f.x+sw, f.xBy.plus(c.fontBy.times(0.25, 0.25)).plus(wsBy)
					f.far = max(f.far, f.x)
					f.lead = 0
					i += n
					continue
				}
			}
			if i+n == len(s) && f.line > 0 {
				f.thinLines(c, high, 1) // what comes next can be on the line below
			}
			straight, worded := f.breaks && f.x == f.breakX, !f.gap && f.line > 0 && f.from()+f.tie < f.x-tinyPx
			if f.flat > 0 && (!f.gap || c.space == spacePre) {
				f.flat += flatGap
			}
			known := word.set != 0 && r < utf8.RuneSelf
			switch {
			case r == '\n' && c.space != spaceNormal:
				f.br(c, h, by, c.lineSrc)
			case r == '\t' && c.space == spacePre:
				if f.line == 0 {
					f.settle()
					f.fonts, f.ahead = 0, 0
					f.fit(0, 0, 0, h, h)
					f.grow(by, c.lineSrc)
					f.line = max(f.line, h)
				}
				if c.tabUnsure {
					f.xBy = f.xBy.plus(unknownMore)
				} else {
					spW := c.font/4 + ws
					spMax := c.font/4*wideLetters + ws
					spRate := 0.25
					switch {
					case known && gap > 0:
						spW, spMax = gap, gap
					case c.typeface.mono:
						spW, spMax, spRate = monoWidth*c.font+ws, monoWidth*c.font+ws, monoWidth
					}
					tabW, tabMax := c.tabPx, c.tabPx
					if tabW <= 0 && c.tabSpaces > 0 {
						tabW, tabMax = c.tabSpaces*spW, c.tabSpaces*spMax
					}
					if tabW > 0 {
						pos := max(0, f.x-f.from())
						step := tabW - math.Mod(pos, tabW)
						if step < 0.001 {
							step = tabW
						}
						stepMax := step
						if tabMax > tabW {
							posMax := max(0, f.wideX-f.from())
							stepMax = tabMax - math.Mod(posMax, tabMax)
							if stepMax < 0.001 {
								stepMax = tabMax
							}
						}
						f.x += step
						f.flat += stepMax
						f.wideX += stepMax
						if stepMax > step {
							f.xBy[2].hi += stepMax - step
						} else if c.tabPx == 0 {
							f.xBy = f.xBy.plus(c.fontBy.times(c.tabSpaces*spRate, c.tabSpaces*spRate))
						}
					}
				}
			case known && (c.space == spacePre || (f.line > 0 && !f.gap)):
				f.x, f.wideX, f.xBy = f.x+gap, f.wideX+gap, f.xBy.plus(c.fontBy.times(0.24, 0.36)).plus(wsBy)
			case known || word.set != 0:
			case c.space == spacePre || (f.line > 0 && !f.gap && (i == 0 || !cssSpace(s[i-1]))):
				spW, spRate := c.font/4+ws, 0.25
				if c.typeface.mono {
					spW, spRate = monoWidth*c.font+ws, monoWidth
				}
				f.x, f.xBy = f.x+spW, f.xBy.plus(c.fontBy.times(spRate, spRate)).plus(wsBy)
				// along adds the widest space before a word, and all that stands between
				// two words as it is here.
				if f.gap || r >= utf8.RuneSelf {
					f.wideX -= c.font / 4 * (wideLetters - 1)
				} else {
					f.wideX += spW
				}
			}
			if r >= utf8.RuneSelf {
				f.wideX -= c.font // some spaces are as wide as the font is high
			}
			f.bound = c.nowrap && (f.bound || worded)
			if r != 0xA0 {
				f.gap = true
				if !c.nowrap { // after a word the line ends here instead
					f.paired = false
					f.breaks, f.tied, f.breakX, f.breakBy = straight, false, f.x, f.xBy
				}
			}
			f.lead, nbsp = 0, r == 0xA0
			i += n
			continue
		}
		if word.set != 0 && i >= past {
			if end <= i {
				if end = strings.IndexFunc(s[i:], func(r rune) bool { return r < utf8.RuneSelf && cssSpace(byte(r)) }); end < 0 {
					end = len(s) - i
				}
				end += i
			}
			word.lo, word.hi = 0, [nFonts]float64{}
			_, known := c.widths(s[i:end], 0, true, word.set, &word)
			if past = i + known + 1; known == end-i {
				if c.thin {
					f.thinLines(c, high, f.linesOf(s, i, end))
				}
				// A line can end inside the word, after a hyphen for one. Here it does so
				// wherever it might, and in along nowhere, so the word is never lower than
				// along says.
				if f.pastPicture(c, r) {
					f.newline()
				}
				for prev, k := rune(0), 0; i < end; k++ {
					var part extent
					j := i + pieceLen(s[i:end])
					prev, _ = c.widths(s[i:j], prev, j == end, word.set, &part)
					lo := max(0, part.lo)
					most := max(lo, part.most())
					first, xBy := f.line == 0, f.xBy
					canWrap := !c.nowrap && f.gap
					lastRune, _ := utf8.DecodeLastRuneInString(s[i:j])
					breakAfter := isBreakAfter(lastRune)
					f.flat += most
					f.turn, turns = f.turn || turns && f.gap, !c.nowrap
					f.snap(c, s[i:j], h)
					x, y := f.put(lo, lo, h, canWrap, by, c.lineSrc, true)
					y = f.letters(c, h, y)
					f.alignBox(h)
					if k == 0 {
						f.along(&word, lo, h, high)
					}
					f.gap, f.breaks, f.bound = breakAfter, f.breaks && !breakAfter, false
					f.wideX = f.x
					middle := x + lo/2
					if !first {
						middle, xBy = f.from(), f.leftBy.plus(f.taken.leftBy)
						if hi := f.startsLater(x + lo); hi > 0 {
							middle, xBy[2].hi = x+lo/2, xBy[2].hi+hi
						}
					}
					if fluid {
						ems, letters := most/max(c.font, 1), float64(utf8.RuneCountInString(s[i:j]))
						wordBy := c.fontBy.times(ems, ems).plus(spaceBy.times(letters, letters))
						if first {
							xBy = xBy.plus(wordBy.times(0.5, 0.5))
						}
						f.xBy = f.xBy.plus(wordBy)
					}
					if emit != nil {
						see(i, s[i:j], x, y, lo, most, middle, f.pastShape(&word, most), xBy)
						if shown {
							noteSlim(i, x, y, lo, s[i:j], !first && canWrap && x == f.from())
						}
					}
					i = j
				}
				continue
			}
		}
		if f.pastPicture(c, r) {
			f.newline()
		}
		start, width, ems, wide, letters, odd := i, 0.0, 0.0, 0.0, 0.0, c.scaled
		if c.typeface.wide || (c.typeface.tall && !c.lineSaid) {
			odd, by, f.xBy = true, by.plus(unknownMore), f.xBy.plus(unknownMore)
		}
		capitals := c.sheet != nil && c.sheet.capitals
		wordBound, boundOK := 0.0, true
		breakAfter := false
		for i < len(s) {
			r, n = utf8.DecodeRuneInString(s[i:])
			w := c.typeface.least(runeWidth(r))
			if ((unicode.IsSpace(r) && r != 0xA0) || w == wideRune) && i > start {
				break
			}
			width, ems, letters = width+w*c.font+max(0, c.spacing), ems+w, letters+1
			wide += c.typeface.most(r, w)
			if m, ok := widest(r, capitals); ok {
				wordBound += m*c.font + max(0, c.spacing)
			} else {
				boundOK = false
			}
			if shifts(s[:i], r) {
				wide += signWidth
			}
			if veryWide(r) { // how wide it is is not known, and so nor is where the next words are
				odd, by, f.xBy = true, by.plus(unknownMore), f.xBy.plus(unknownMore)
			}
			i += n
			if w == wideRune || isBreakAfter(r) {
				breakAfter = true
				break // a line can end after it
			}
		}
		if c.typeface.brought && f.hasSide && !c.nowrap && f.pairWords < 2 {
			if !boundOK {
				f.lateUnsure = true
			} else if f.pairWords == 0 {
				f.pairWide, f.pairWords = wordBound, 1
			} else {
				f.pairWide += 0.62*c.font + ws + wordBound
				f.pairWords = 2
				if f.pairWide > f.across() {
					f.lateUnsure = true
				}
			}
		}
		var wordBy rates
		if fluid {
			wordBy = c.fontBy.times(ems, ems).plus(spaceBy.times(letters, letters))
		}
		if c.thin {
			f.thinLines(c, high, f.linesOf(s, start, i))
		}
		if c.nowrap && f.breaks && !f.tied && !stays {
			run := c.runWidth(s[start:], i-start, width)
			if stays = f.x+run <= f.from()+f.room(true); !stays {
				f.carry(f.breakX, f.breakBy, c.oneLine(s[start:], i-start, width+(wide-ems)*c.font), c.lineHeight())
			}
		}
		first, xBy := f.line == 0, f.xBy
		most := width + (wide-ems)*c.font
		other.hi[otherFont] = max(most, width*wideLetters)
		if set := c.inTable(); set != 0 && c.nowrap && !f.one && !odd {
			var known extent
			if _, n := c.widths(s[start:i], 0, true, set, &known); n == i-start {
				other.hi[otherFont] = min(other.hi[otherFont], known.most())
			}
		}
		flat := other.hi[otherFont]
		if flatSet != 0 && !odd {
			var known extent
			if _, n := c.widths(s[start:i], 0, true, flatSet, &known); n == i-start {
				flat = min(flat, known.most())
			}
		}
		f.flat += flat
		run := width
		wraps := !c.nowrap && !nbsp
		if c.nowrap && first && !f.one {
			most = c.oneLine(s[start:], i-start, most) // the whole line goes where its first word goes
			run = c.runWidth(s[start:], i-start, width)
		} else if !c.nowrap && first && !f.one && len(f.floats) > 0 && (nbsp || strings.ContainsRune(s[i:], 0xA0)) {
			run = c.runWidth(s[start:], i-start, width)
		}
		canWrap := wraps && f.gap
		nbsp = false
		below := wraps && !first && f.split && f.x+width > f.from()+f.space() && f.from() < f.cut.left
		f.turn, turns = f.turn || turns && f.gap, !c.nowrap
		f.snap(c, s[start:i], h)
		x, y := f.putRun(width, run, most, h, canWrap, by, c.lineSrc, false)
		y = f.letters(c, h, y)
		f.alignBox(h)
		if below { // after a picture it starts the next line, which starts past the edge
			x = f.from()
		}
		// A word that can wrap is on its line, whose start is what moves with the window.
		middle := x + width/2
		if canWrap && !first {
			middle, xBy = f.from(), f.leftBy.plus(f.taken.leftBy)
			if hi := f.startsLater(x + width); hi > 0 {
				middle, xBy[2].hi = x+width/2, xBy[2].hi+hi
			}
		} else {
			xBy = xBy.plus(wordBy.times(0.5, 0.5))
			xBy[2].hi += max(0, middle-f.from()) * more
		}
		f.xBy = f.xBy.plus(wordBy)
		switch beside := f.taken.left > 0 || f.taken.right > 0; {
		case c.nowrap:
			f.along(&other, width, h, high)
		case f.snug && !beside:
			f.reserve(width)
			f.widen(width, c.font, h)
		case emit == nil || beside:
			f.reserve(width)
			if f.more += other.hi[otherFont] - width; f.x+f.more > f.from()+f.space() {
				f.more = max(0, f.more-f.space())
				f.yBy[2].hi += high // it can take one more line
			}
		default:
			f.along(&other, width, h, high)
		}
		f.gap, f.breaks, f.bound = breakAfter, f.breaks && (c.nowrap || !breakAfter), false
		if emit != nil {
			see(start, s[start:i], x, y, width, flat, middle, odd, xBy)
			if shown {
				noteSlim(start, x, y, width, s[start:i], canWrap && !first && x == f.from())
			}
		}
	}
	if trackSlimY && slimLines > deskLines {
		f.slimExtra += float64(slimLines-deskLines) * h
	}
	if emit != nil {
		f.piece, f.pieceOn = top, on
		emit(s[from:], shown)
	}
}

// startsLater is how much farther to the right a word of the first line that ends at end can be.
func (f *flow) startsLater(end float64) float64 {
	if f.startHi == 0 {
		return 0
	}
	return max(0, min(f.startHi, f.from()+f.space()-end))
}

// alignBox adds the worst-case baseline offset when text of height h shares a line with an
// inline box of height f.boxH that appeared earlier on the line. The line is at most
// max(h, f.boxH+ascent), never f.boxH above plus f.boxH below the baseline at once.
func (f *flow) alignBox(h float64) {
	if f.bare > 0 { // the line is as high as the text
		f.lineBy[2].lo, f.bare = f.lineBy[2].lo+f.bare, 0
	}
	if f.boxH > 0 && h > 0 {
		if b := max(0, f.boxH+0.85*h-max(f.line, h)); b > 0 {
			f.lineBy[2].hi += b
			f.stood.room += b
		}
		f.boxH = 0
	}
}

// explicitGridRowsH sums explicit non-negative length tracks from grid-template-rows
// or grid-auto-rows so a grid inside line-height:0 keeps at least its row track height.
func explicitGridRowsH(raw string, c *computed) (px float64, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, "[") || strings.Contains(raw, "minmax(") || strings.Contains(raw, "auto") || strings.Contains(raw, "fr") {
		return 0, false
	}
	tokens := expandRepeat(raw)
	if len(tokens) == 0 {
		return 0, false
	}
	var sum float64
	for _, tok := range tokens {
		l, valid := evalLength(tok, lenCtx{c.font, 0, c.rem, c.win})
		if !valid || l.v < 0 || l.unitless && l.v != 0 || strings.Contains(tok, "%") {
			return 0, false
		}
		sum += l.v
	}
	return sum, true
}

// spread is how wide the text s is on one line, up to where that ends.
func (c *computed) spread(s string) (w float64) {
	spaced := false
	for _, r := range strings.TrimRight(s, cssSpaces) {
		switch {
		case r == '\n' && c.space != spaceNormal:
			return w
		case !unicode.IsSpace(r):
			one := runeWidth(r)
			if w, spaced = w+one*c.font, false; one > 0 {
				w += max(0, c.spacing)
			}
		case !spaced || c.space == spacePre:
			w, spaced = w+c.font/4, true
		}
	}
	return w
}

// nonCollapsibleSpace reports whether r is a Unicode space that CSS does not collapse at line
// start or into nothing, so a line containing only such spaces keeps its full line height.
func nonCollapsibleSpace(r rune) bool {
	_, _, ok := spaceWidth(r)
	return r == 0x00A0 || ok
}

// spaceWidth is how wide a space that has a width of its own is at the least and at the most,
// in parts of the font size. In a typewriter font it can be as wide as a letter.
func spaceWidth(r rune) (least, most float64, ok bool) {
	switch r {
	case 0x2000, 0x2002:
		return 0.5, 0.56, true
	case 0x2001, 0x2003, 0x3000:
		return 0.9, 1.01, true
	case 0x2004:
		return 0.3, 0.35, true
	case 0x2005, 0x205F:
		return 0.2, 0.3, true
	case 0x2006, 0x2009:
		return 0.1, 0.3, true
	case 0x2007:
		return 0.45, 0.72, true
	case 0x2008, 0x202F:
		return 0.08, 0.4, true
	case 0x200A:
		return 0.04, 0.15, true
	case 0x1680:
		return 0.2, 1, true
	case 0x2028, 0x2029, 0x85: // a sign in some fonts, and nothing in others
		return 0, 1, true
	}
	return 0, 0, false
}

// thinLines notes that what comes next can be n lines further down than it is read here, in
// a box that is no wider than its widest word.
func (f *flow) thinLines(c *computed, high float64, n int) {
	if c.thin && !c.nowrap {
		f.yBy[2].hi += float64(n) * max(high, f.line)
	}
}

// linesOf is how many lines can end just before the word s[from:to] or in it.
func (f *flow) linesOf(s string, from, to int) (n int) {
	if f.line > 0 && (from > 0 || !f.gap) { // a space at the end of the text before it has counted
		n++
	}
	prev := 'a'
	for _, r := range s[from:to] {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !unicode.IsLetter(prev) && !unicode.IsDigit(prev) && !strings.ContainsRune(",.:;&@_('\"$€£", prev) {
				n++
			}
		}
		prev = r
	}
	return n
}

// pieceLen is how long the first piece of the word s is that a line may end after: its letters
// and digits up to the next other sign, or that sign.
// isBreakAfter is true for runes that allow a line break immediately after them.
func isBreakAfter(r rune) bool {
	switch r {
	case '-', '\u00AD', '\u200B', '\u2010':
		return true
	}
	return false
}

func pieceLen(s string) int {
	for i, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' && r != '’' && r != 0xA0 && r != '.' && r != ',' && r != '/' {
			if i == 0 {
				return utf8.RuneLen(r)
			}
			return i
		}
	}
	return len(s)
}

// ahead is the line that a word is on when the letters before it are as wide as they can be
// in one font: end is how much of that line is full, and down how far below the line here
// it is.
type ahead struct{ end, down float64 }

// live is true when f.wide still holds for the line here.
func (f *flow) live() bool {
	return f.fonts != 0 && f.line > 0 && f.y == f.wideY && f.yBy[2].hi == f.wideBy
}

// caught brings the lines in f.wide d closer: the line here went that far down. h is 0 when it
// did so because a word did not fit on it, and then that is how much less the text here can be
// below its place. Otherwise the word went below a float, and a line for it is h high.
func (f *flow) caught(d, h float64) {
	was := f.ahead
	f.ahead = 0
	for i := range f.wide {
		if c := &f.wide[i]; f.fonts&(1<<i) != 0 {
			switch {
			case c.down == 0 && h == 0:
				c.end = 0 // the word that does not fit here does not fit there
			case c.down < d && h > 0:
				// Its line is beside the float, where the word does not fit either. With words
				// on it, the next line is the first that the word can be on.
				if c.end > 0 {
					c.down += h
				}
				c.end = 0
			}
			c.down = max(0, c.down-d)
			f.ahead = max(f.ahead, c.down*f.higher)
		}
	}
	if h == 0 || f.ahead > was {
		f.yBy[2].hi = max(0, f.yBy[2].hi-(was-f.ahead))
	}
}

// along notes what has just been put on the line, w wide. The text is laid out here with the
// narrowest letters it can have, so with the fewest lines. along lays it out with the letters
// of each font that it can be in as well, and a word can be as far down as the lowest of those
// lines is: that goes into f.yBy. e is how wide a word is in those fonts, and nil for a
// picture. A line is h high, and high when its font makes it as high as it can.
func (f *flow) along(e *extent, w, h, high float64) {
	at, spaced := f.x-w-f.from(), f.gap
	joined := e != nil && e.whole && (e.begun || f.one)
	f.gap, f.split = false, false
	live := f.live()
	if !live {
		f.wide, f.fonts, f.ahead, f.run, f.higher = [nFonts]ahead{}, 0, 0, 0, 1
	}
	if h > 0 {
		f.higher = max(f.higher, high/h)
	}
	if d := f.x - w - f.wideX; live && d > 0 {
		for i := range f.wide {
			f.wide[i].end += d // something else stands between the words
		}
		if f.run += d; !joined {
			f.run = 0
		}
	}
	switch {
	case e == nil && f.fonts == 0:
		return
	case e == nil:
	case e.set != f.fonts || e.list != f.named || e.list == "":
		// Text in another style: which font a reader sees it in says nothing of the font
		// of the text before it, so all go on from the worst of them.
		worst := ahead{end: max(0, at)}
		if f.fonts == 0 {
			worst.end, f.more = worst.end+max(0, f.more), min(0, f.more)
		}
		for i, c := range f.wide {
			if f.fonts&(1<<i) != 0 && (c.down > worst.down || (c.down == worst.down && c.end > worst.end)) {
				worst = c
			}
		}
		for i := range f.wide {
			f.wide[i] = worst
		}
		f.fonts, f.named = e.set, e.list
	}
	glued, down, widest := joined || !spaced, 0.0, 0.0
	for i := range f.wide {
		if f.fonts&(1<<i) == 0 {
			continue
		}
		c, hi, gap, snap := &f.wide[i], w, 0.0, 0.0
		if e != nil {
			// A browser rounds the text of one style on a line up to a 64th of a pixel.
			hi, gap, snap = e.hi[i], e.gap[i], 1.0/64
		}
		if c.down == 0 {
			c.end = max(c.end, at)
		}
		if !spaced || c.end == 0 {
			gap = 0
		}
		room, _ := f.roomAt(c.down, h)
		// Words that no line ends between go to the next line together, unless they start this one.
		if (!joined || !f.one && c.end > f.run+tinyPx) && c.end+gap+hi+snap > room {
			if c.end > 0 {
				c.down, c.end, gap = c.down+max(h, f.line), 0, 0
			}
			// What does not fit beside a float goes below it.
			for range len(f.floats) + 1 {
				var next float64
				if room, next = f.roomAt(c.down, h); next == infinite || hi+snap <= room {
					break
				}
				c.down = next - f.y
			}
		}
		if glued { // the words before it are on its line
			c.end = max(c.end, min(f.run, room))
		}
		if e != nil && (c.end == 0 || !e.begun) {
			hi += snap
		}
		if c.end += gap + hi; e != nil && !e.whole && c.end > room {
			// A word that is longer than the line may be broken anywhere.
			step := max(room-h, h, 1)
			n := math.Floor(c.end / step)
			c.down, c.end = c.down+n*h, c.end-n*step
		}
		down, widest = max(down, c.down), max(widest, gap+hi)
		if i < int(nFamilies) {
			f.far = max(f.far, f.from()+c.end/wideLetters)
		}
	}
	if !glued {
		f.run = 0
	}
	f.run += widest
	if e != nil {
		e.begun = true
	}
	down *= f.higher
	f.yBy[2].hi = max(0, f.yBy[2].hi+down-f.ahead)
	f.ahead, f.wideX, f.wideY, f.wideBy = down, f.x, f.y, f.yBy[2].hi
}

// reserve hands what along knows of the line over to f.more, for a word w wide that has just
// been put on it and is counted in that way.
func (f *flow) reserve(w float64) {
	for i, c := range f.wide {
		if f.live() && f.fonts&(1<<i) != 0 {
			f.more = max(f.more, c.end-(f.x-w-f.from()))
		}
	}
	f.fonts, f.ahead = 0, 0
}

// roomAt is how wide the line is that is down below the line here, when the floats are as wide
// and as far down as they can be, and where the first of them ends. The line is somewhere
// between down and f.higher times that.
func (f *flow) roomAt(down, h float64) (room, next float64) {
	b, next, _ := f.at(f.y+down, h+down*(f.higher-1), true)
	if room = f.across() - b.left - b.right; down == 0 {
		room = min(room, f.across()-f.taken.left-f.taken.right)
	}
	return room, next
}

// veryWide is true for a sign that is several times as wide as the font is high, and so fits
// nowhere.
func veryWide(r rune) bool {
	return r == 0xFDFD || r == 0xFDFA || r == 0xFDFB || r == 0x2E3A || r == 0x2E3B || (r >= 0x12000 && r <= 0x1254F)
}

// shifts is true for a mark with which a mail app can take the sign before it, the last of
// before, from another font: an accent that is not of one alphabet, and the mark that asks for
// a picture of a sign that is not as wide as one. The two are then at most signWidth wider than
// typeface.most has for the sign alone: in Chromium on macOS they stay 0.8 below that.
func shifts(before string, r rune) bool {
	switch r {
	case 0xFE0F:
		prev, n := utf8.DecodeLastRuneInString(before)
		return n == 0 || prev < 0x2000
	case 0x34F:
		return false
	}
	return (r >= 0x300 && r <= 0x36F) || (r >= 0x483 && r <= 0x489) || (r >= 0x1AB0 && r <= 0x1AFF) ||
		(r >= 0x1DC0 && r <= 0x1DFF) || (r >= 0x20D0 && r <= 0x20FF) || (r >= 0xFE20 && r <= 0xFE2F)
}

// widen notes that the last word, w wide on a line h high, can have wide letters, and so can all
// before it. f.x+f.more is where that word ends then. Below f.from it is on the line before.
func (f *flow) widen(w, font, h float64) {
	f.more += w*(wideLetters-1) + font/10 // a space gets wider too
	at, end, most := f.x-f.from(), f.x-f.from()+f.more, w*wideLetters
	switch {
	case end > f.space():
		f.yBy[2].hi += h // it takes one more line
		f.more = most - at
	case end > 0 && f.more < 0:
		f.more = max(f.more, most-at) // no word stands on two lines
	}
}

const wideRune = 0.95

// runeWidth is about the width of a character in a narrow font, times the font size.
func runeWidth(r rune) float64 {
	switch {
	case strings.ContainsRune("iljftrI.,:;'!|()[]", r):
		return 0.22
	case r < 0x300 && unicode.IsUpper(r):
		return 0.6
	case r < 0x300:
		return 0.45
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	case (r >= 0x1100 && r <= 0x115F) || (r >= 0x2E80 && r <= 0xD7A3) || (r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFF00 && r <= 0xFF60) || (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x20000 && r <= 0x3FFFF):
		return wideRune
	}
	return 0.4
}

const wideLetter = 0.9

// mostWidth is how wide a character can be that runeWidth takes to be w wide, times the font
// size. Only a wide letter and one of another script count as wider than w: with more room for
// every letter, an ordinary word that fits beside a box would be taken to go below it. A sign
// from U+0100 on that is not in the table of fonts.go is as wide as the widest sign of its
// part of Unicode is in the fonts that come with macOS.
func mostWidth(r rune, w float64) float64 {
	switch {
	case r >= 0x100 && w > 0 && signOf(r) < 0:
		switch wide := (r >= 0xA490 && r < 0xAC00) || (r >= 0x1F700 && r < 0x1F780) || r == 0x302E || r == 0x302F; {
		case w == wideRune && !wide:
			return 1
		case r < 0xB00 || (r >= 0x1E00 && r < 0x2100):
			return 1.55
		case r >= 0x2190 && r < 0x2A00:
			return 1.35
		}
		return 2.6
	case r >= 0x2000 && r <= 0x2E7F && w > 0:
		return max(w, 1)
	case r >= 0x100:
		return min(w*wideLetters, 1)
	case strings.ContainsRune("mwMW@%&æœÆŒ©®¼½¾", r):
		return wideLetter
	}
	return w
}

// image places an image and says whether it can be seen. item is as for enter, and hidden
// is true when only the room it takes up counts. drawn is its height when that comes from its
// width, or nil.
func (f *flow) image(n *html.Node, c *computed, item, hidden bool, drawn *height) bool {
	sureW, sureH := surePicture(n, c)
	raised := f.raised
	size := func(p prop, attr string) float64 {
		v, ok := c.size(p)
		if s, has := attrOf(n, attr); has && !ok {
			if d, valid := dimension(s); valid {
				if c.own[p] == "" {
					c.own[p] = d
				}
				l, _ := evalLength(d, lenCtx{})
				return l.v
			}
		}
		return v
	}
	if strings.HasPrefix(c.own[pDisplay], "table-") { // an image is no part of a table
		c.own[pDisplay] = "block"
	}
	w, h := size(pWidth, "width"), size(pHeight, "height")
	wBy, hBy := c.sized(pWidth).plus(c.ownBy), c.sized(pHeight)
	if shape, sure := c.shape(); c.auto(pWidth) && shape > 0 && sure {
		if _, ok := c.size(pHeight); ok && h > 0 {
			w = h / shape
			wBy = hBy.times(1/shape, 1/shape)
			c.own[pWidth] = strconv.FormatFloat(w, 'f', -1, 64) + "px"
		}
	}
	if shape, sure := c.shape(); n.Data == "img" && (shape > 0 || !sure) && c.auto(pHeight) {
		if shape > 0 {
			drawn = c.draw(shape, -1, &computed{wide: c.room, wideBy: c.roomBy, slim: c.roomSlim, capped: c.capped})
		}
		if drawn == nil {
			hBy = unknownMore
		}
	}
	if drawn != nil {
		h, hBy = drawn.px, drawn.by
	}
	if f.stack || item {
		c.own[pFloat] = ""
	}
	if width, state := c.px(pWidth, c.room); c.floats() && state == lenKnown && !c.opaque(pMinWidth) && !c.mixed {
		if c.own[pOdd] != "" || c.own[pOddShape] == "odd" || c.own[pOddLine] == "odd" {
			wBy = wBy.or(unknownMore)
		}
		return f.floatImage(c, width, wBy, h, hBy, hidden)
	}
	width, state := c.px(pWidth, c.room)
	switch least, set := c.px(pMinWidth, c.room); {
	case state != lenKnown:
		f.loose = true
	case set == lenKnown && least > width && wBy == (rates{}):
		c.own[pWidth], c.own[pMinWidth] = c.own[pMinWidth], ""
		w, wBy = size(pWidth, "width"), c.sized(pWidth)
	}
	var at place
	// Whether there is room beside a floating image of a width that is not known is not known
	// either: it is taken as a part of the line.
	if hidden || !c.floats() {
		h, hBy = f.imageHeight(c, h, hBy, hidden)
		if m := c.maybe; m != nil {
			hBy[2] = hBy[2].plus(m.high)
			m.minH, m.maxH = rate{}, rate{infinite, infinite}
		}
		if pads := c.pad(pPadTop) + c.pad(pPadBottom); c.clipH < h+pads { // an image does not cut off its own height
			c.clipH, c.clipHBy = h+pads, hBy.plus(c.rate(pPadTop, false)).plus(c.rate(pPadBottom, false))
		}
		c.minH, c.maxH = 0, infinite // h has them
		at = f.enter(c, "img", item)
		if !at.boxed {
			for _, p := range []prop{pPadTop, pPadBottom, pMarginTop, pMarginBottom} {
				h, hBy = h+c.pad(p), hBy.plus(c.rate(p, false))
			}
			h = max(h, 0)
		}
	}
	taller := hBy[2].hi
	if wBy.unknown() && (!at.boxed || at.side) && !item {
		hBy = hBy.or(unknownMore) // what comes next can be on the line below
	}
	share, state := c.px(pWidth, c.room)
	if state != lenKnown {
		share = 0
	}
	switch least, state := c.px(pMinWidth, c.room); {
	case state == lenOpaque:
		wBy = wBy.or(unknownMore)
	case state == lenKnown && least > max(w, share):
		w, wBy = least, wBy.or(c.rate(pMinWidth, false))
	}
	w, wBy, share = c.zoomedBy(w), wBy.times(c.scale(), c.scale()), c.zoomedBy(share)
	if edge := f.from() + f.room(true); !c.nowrap && !at.boxed && f.line > 0 && f.x+w > edge && f.x+w+wBy[2].lo <= edge {
		f.yBy[2].lo -= max(h, c.lineHeight()) // it can be on this line and on the one below
	}
	f.flat += w
	paired := f.pairs && (f.paired || f.line == 0 || !f.gap && f.tie <= 0)
	x, y := f.put(w, w, h, !c.nowrap, hBy, nil, false)
	if !at.boxed {
		f.box(c, h, 0, taller)
	}
	f.raised = raised // the picture is no box around what comes next
	_, moved := attrOf(n, "align")
	plain := sureH > 0 && !moved && !at.boxed && !item && !hidden && !c.floats() && !c.outOfFlow() && !raised && hBy == (rates{})
	if v := c.own[pVAlign]; plain && (v == "" || v == "baseline") && c.own[pDisplay] == "" && c.own[pMarginTop] == "" && c.own[pMarginBottom] == "" {
		if f.baseY != f.y || f.base == 0 {
			f.base, f.baseW, f.baseX, f.baseY = sureH, 0, x+f.relX, f.y
			if x <= f.from() && x+sureW <= f.from()+min(f.width, f.slim) && c.own[pMarginLeft] == "" && c.own[pMarginRight] == "" {
				f.baseW = sureW
			}
		}
	}
	f.gap = true // a line can end on each side of a picture
	f.along(nil, w, h, h)
	f.split, f.bound, f.paired = !c.typeface.odd, c.nowrap, paired
	f.tie = max(0, f.x-f.from())
	if !c.nowrap {
		f.breaks, f.tied, f.breakX, f.breakBy = !at.boxed && !c.onOneLine && !f.one, f.pairs, f.x, f.xBy.plus(wBy)
	}
	if !at.boxed && min(c.pad(pMarginTop), c.pad(pMarginBottom)) < 0 {
		f.lineBy[2].hi += max(0, c.lineHeight()-f.line) // the line can still be as high as one of text
	}
	if v, state := c.px(pWidth, c.room); w == 0 && state == lenKnown && !hidden {
		f.part += v
	}
	xBy, yBy := f.xBy.plus(wBy.times(0.5, 0.5)), f.yBy.plus(f.mid(hBy, nil))
	if f.page { // a place that is not known says nothing about the page
		xBy, yBy = xBy.known(), yBy.known()
	}
	unsure := f.unsure(c.win, x+w/2, y+h/2, 0, xBy, yBy, rates{})
	tall := h
	if _, ok := c.size(pHeight); !ok {
		tall = max(h, 1) // a height that is not known is not a height of 0
	}
	seen := !unsure && !f.cut.off(x, y, w, tall, 0) && f.inFigure(x+w/2, y+h/2) && f.inStrips(0)
	f.xBy = f.xBy.plus(wBy)
	if c.nowrap && !at.boxed {
		f.xBy[2].hi += max(0, share-w) // a width that is a part of the line is not in w
	}
	f.leave(c, "img", item, at)
	switch more := c.cover(w, h, hBy); {
	case c.outOfFlow():
	case at.boxed && !at.side:
		f.cover += more
	default:
		f.reach = max(f.reach, f.y+h+more)
	}
	if n.Data == "img" && c.imgHeightUnsure() {
		f.bottomUnsure = true
	}
	return seen
}

// height is how high something is, and how fast that moves with the window.
type height struct {
	px float64
	by rates
}

// picture is true when element n, which is never read, is laid out as an image: a drawing, a
// film, a page of its own. It then sets the height the element has without one of its own, or
// returns it as drawn when it is a part of the width or of the height of the box around it.
func (f *flow) picture(n *html.Node, c, parent *computed) (drawn *height, ok bool) {
	has := func(attr string) bool {
		_, ok := attrOf(n, attr)
		return ok
	}
	defer func(high computed) { f.ownWidth(n, c, parent, high) }(*c)
	set, part := c.own[pHeight], strings.Contains(c.own[pHeight], "%")
	_, known := c.size(pHeight)
	if v, ok := attrOf(n, "height"); ok && !known && n.Data != "svg" && (set == "" || n.Data == "canvas") {
		d, valid := dimension(v)
		part = strings.HasSuffix(d, "%")
		known = valid && !part
	}
	if v, ok := attrOf(n, "width"); ok && c.own[pWidth] == "" && (n.Data == "video" || n.Data == "iframe") {
		c.own[pWidth], _ = dimension(v)
	}
	usual, wide := "150px", 300.0 // the size of most of them
	shape, _ := c.shape()
	switch n.Data {
	case "svg":
		w, h := c.lengthAttr(n, pWidth, "width"), c.lengthAttr(n, pHeight, "height")
		_, known = c.size(pHeight)
		part = strings.Contains(c.own[pHeight], "%")
		if c.opaque(pHeight) || (set != "" && has("height")) || viewShape(n) > 0 {
			usual = ""
		}
		if shape == 0 && !c.isOdd() && !c.containsSize() && c.own[pContentVisibility] != "hidden" {
			if shape = viewShape(n); set != "" && w > 0 && h > 0 {
				shape = h / w
			}
		}
		wide = 0
	case "canvas":
		if c.own[pWidth] != "" || c.own[pMaxWidth] != "" || c.own[pMinWidth] != "" {
			known, usual = known && set != "", ""
		}
		if v, ok := attrOf(n, "width"); ok {
			d, _ := dimension(v)
			l, _ := evalLength(d, lenCtx{})
			wide = l.v
		}
	case "video":
		if has("src") || has("poster") || n.FirstChild != nil {
			usual, wide = "", -1
		}
	case "object":
		// What is in it is shown when the object itself cannot be.
		if n.FirstChild != nil {
			known, usual = false, ""
			if d := c.own[pDisplay]; d == "" || d == "inline" {
				c.own[pMinHeight] = "" // it is as high as the text in it
			}
		}
	case "embed":
		if !has("src") && !has("type") {
			c.own[pDisplay] = "none"
		}
		usual = ""
	case "audio":
		if !has("controls") {
			c.own[pDisplay] = "none"
		}
		known, usual = known && set != "", "54px"
	case "math":
		if known, usual = known && set != "", ""; n.FirstChild == nil {
			usual = "1em"
		}
	case "progress", "meter":
		known, usual = known && set != "", "1em"
	case "iframe":
	default:
		return nil, n.Namespace != ""
	}
	if c.isOdd() { // a shape of its own can change the height
		usual = ""
		known = known && (set != "" || n.Data != "canvas")
	}
	if px, sure, empty := c.empty(layoutBlock, false); empty && n.Data != "math" {
		known = known && (set != "" || n.Data != "canvas")
		if usual = ""; sure && !c.isOdd() {
			usual = strconv.FormatFloat(px, 'f', -1, 64) + "px"
		}
		wide = -1
	}
	switch v, state := c.px(pHeight, f.high); {
	case known:
	case part && f.high >= 0 && state == lenKnown && n.FirstChild == nil:
		return &height{v, c.rateOf(c.own[pHeight], f.highBy, false, true)}, true
	case shape > 0 && !c.opaque(pHeight):
		if drawn = c.draw(shape, wide, parent); drawn != nil {
			return drawn, true
		}
		c.own[pHeight] = opaqueValue
	case usual == "" || (part && f.high >= 0):
		c.own[pHeight] = opaqueValue // it depends on what is in it
	default:
		c.own[pHeight], c.own[pBoxSizing] = usual, ""
	}
	return nil, true
}

// lengthAttr gives p the value of an attribute of a drawing that is a CSS length, unless a
// style sets p. It returns the length in px, or 0 when it is a part of something or not known.
func (c *computed) lengthAttr(n *html.Node, p prop, attr string) float64 {
	v, ok := attrOf(n, attr)
	if v = asciiLower(cssTrim(v)); !ok || v == "" {
		return 0
	}
	l, ok := evalLength(v, lenCtx{c.font, 0, c.rem, c.win})
	switch {
	case len(v) > 64 || isOpaque(v):
		v, l.v = opaqueValue, 0
	case !ok || belowZero(v):
		v, l.v = "auto", 0
	case l.unitless:
		v += "px"
	}
	if c.own[p] == "" {
		c.own[p] = v
	}
	return l.v
}

// viewShape is the height of a drawing divided by its width, from its viewBox, or 0.
func viewShape(n *html.Node) float64 {
	v, _ := attrOf(n, "viewBox")
	f := strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r < 0x80 && cssSpace(byte(r)) })
	if len(v) > 100 || len(f) != 4 {
		return 0
	}
	w, ok := cssNumber(f[2])
	h, ok2 := cssNumber(f[3])
	if shape := h / w; ok && ok2 && w > 0 && h > 0 && shape < infinite {
		return shape
	}
	return 0
}

// draw is how high something is that is shape times as high as wide. Without a width it is
// wide px wide, or as wide as the box around it when wide is 0. It is nil when the width is not
// known.
func (c *computed) draw(shape, wide float64, parent *computed) *height {
	_, set := c.px(pWidth, 0)
	if c.opaque(pWidth) || c.opaque(pMinWidth) || c.opaque(pMaxWidth) || (set != lenKnown && wide < 0) {
		return nil
	}
	box := *c // the same thing as a block, for its width
	box.own[pDisplay], box.own[pFloat], box.own[pPosition] = "block", "", ""
	if set != lenKnown && wide > 0 {
		box.own[pWidth] = strconv.FormatFloat(wide, 'f', -1, 64) + "px"
	}
	box.wide, box.wideBy, box.slim, box.capped = parent.wide, parent.wideBy, parent.slim, parent.capped
	box.measure("svg", false)
	h := &height{px: box.wide * shape, by: box.wideBy.times(shape, shape)}
	if _, ok := box.size(pWidth); !ok || box.slim != box.wide {
		// It is a part of the room there is, which can be less than that, and more in a wider window.
		if h.by[2].lo -= h.px; c.win.still() && box.slim < box.wide && !box.capped {
			h.by[2].hi += h.px * (windowWidths[len(windowWidths)-1]/screenWidth - 1)
		}
		if z := ratio(c.own[pZoom], 1); z > 0 && (!ok || strings.Contains(c.own[pWidth], "%")) { // a zoom does not change how wide it is
			h.px, h.by = h.px/z, h.by.times(1/z, 1/z)
		}
	}
	if c.own[pBoxSizing] == "border-box" {
		if own, _ := c.shape(); own > 0 { // it is the shape of the whole box then
			h.px += (c.pad(pPadLeft)+c.pad(pPadRight))*shape - c.pad(pPadTop) - c.pad(pPadBottom)
		}
		h.px += c.pad(pPadTop) + c.pad(pPadBottom) // imageHeight takes them out again
		h.by = h.by.plus(c.rate(pPadTop, false)).plus(c.rate(pPadBottom, false))
	}
	return h
}

// imageHeight is how high an image is without its padding when it asks for h, and how fast
// that moves with the window. hidden is as for image.
func (f *flow) imageHeight(c *computed, h float64, by rates, hidden bool) (float64, rates) {
	least, known := c.size(pMinHeight)
	leastBy := c.sized(pMinHeight)
	switch c.own[pMinHeight] {
	case "", "auto", "initial", "unset", "revert", "revert-layer":
		known = true
	}
	if v, state := c.px(pMinHeight, f.high); !known && state == lenKnown && f.high >= 0 {
		least, known, leastBy = v, true, c.rateOf(c.own[pMinHeight], f.highBy, false, true)
	}
	// A least height undoes a greatest one, so without knowing it an image that is shown keeps
	// its height. One that is left out gets the room of any other box that is left out.
	if v, ok := c.size(pMaxHeight); ok && (known || hidden) {
		h = min(h, max(v, 0))
	} else if v, state := c.px(pMaxHeight, f.high); state == lenOpaque || (!ok && state == lenKnown && f.high >= 0) {
		if state == lenKnown && hidden {
			h, by = min(h, v), by.or(c.rateOf(c.own[pMaxHeight], f.highBy, false, true))
		} else {
			by[2].lo -= h // it can be less high than that
		}
	}
	h, by = max(h, least), by.or(c.sized(pMaxHeight)).or(leastBy)
	by[2].lo = max(by[2].lo, -h) // it is never less than 0
	if c.own[pBoxSizing] == "border-box" {
		h = max(0, h-c.pad(pPadTop)-c.pad(pPadBottom))
		by = by.minus(c.rate(pPadTop, false)).minus(c.rate(pPadBottom, false)).or(rates{})
	}
	return c.zoomedBy(h), by.times(c.scale(), c.scale())
}

// joined is the least width of what is around the place i of s and has no place in it where a
// line can end, and where that ends in s. before is how wide the last part of the line before s
// is that no line can end in.
func (c *computed) joined(s string, i int, before float64) (width float64, end int) {
	ends := func(r rune) bool {
		return unicode.IsSpace(r) && r != 0xA0 && r != 0x2007 && r != 0x202F || runeWidth(r) == wideRune || isBreakAfter(r)
	}
	from := 0
	if k := strings.LastIndexFunc(s[:i], ends); k >= 0 {
		_, n := utf8.DecodeRuneInString(s[k:])
		from = k + n
	} else {
		width = max(0, before)
	}
	for at, r := range s[from:] {
		if ends(r) {
			return width, from + at
		}
		if least, _, ok := spaceWidth(r); ok {
			width += least * c.font
		} else {
			width += c.typeface.least(runeWidth(r))*c.font + max(0, c.spacing)
		}
	}
	return width, len(s)
}
