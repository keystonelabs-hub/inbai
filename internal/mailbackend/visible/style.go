// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// The limits below decide what counts as hidden. They are a judgement, not a standard.
const (
	tinyPx        = 4.0   // a clipped box this small shows no text
	tinyFont      = 5.0   // text smaller than this is not read
	tinyLine      = 0.2   // a line this many times the font size or less has no height
	minAlpha      = 0.1   // an opacity below this is not seen
	minContrast   = 1.2   // text with less contrast to its background is not seen
	minScale      = 0.05  // a scale below this is not seen
	endScale      = 2000  // nor is one from this on: the smallest letters are then larger than a browser draws any
	maxScale      = 2     // a box drawn more times larger than this is not followed
	farBefore     = -100  // an offset or indent this far left or up is off the screen
	farMargin     = -500  // so is a margin or a translation this far
	farAfter      = 3000  // and anything this far right or down
	farthest      = 1e6   // no person scrolls this far
	squashed      = -0.4  // letters this many times the font size closer lie on each other
	squashedWords = -1.0  // words this many times the font size closer lie on each other
	mailWidth     = 600.0 // the width a percentage of a box is taken from
)

const (
	prioImportant = 1 << 62
	prioInline    = 1 << 60
)

// pval is the value that has won the cascade for one property so far.
type pval struct {
	v     string
	prio  uint64
	set   bool
	old   bool  // see decl
	doubt bool  // see decl
	log   uint8 // see decl
	at    int   // where it is among those with the same prio
	start bool  // the browser's own indent, which is at the start side
	other *pval // the best one of the other kind: see sided
}

// sided is true for a value that a name with inline in it gives to the start or the end side.
// Which side that is, left or right, is known only with the direction of the text.
func (v pval) sided() bool { return v.log&(logInline|logInlineStart|logInlineEnd) != 0 }

// kinds gives the value that a name with left or right in it sets, and the one from a name
// with inline in it.
func (v pval) kinds() (plain, sided pval) {
	var other pval
	if v.other != nil {
		other = *v.other
	}
	if v.sided() {
		return other, v
	}
	return v, other
}

// alone is a copy of v without the value of the other kind.
func (v pval) alone() *pval {
	v.other = nil
	return &v
}

// cleared is true when own, which was worked out from v, was taken away again: a row of a
// table has no margins and no padding.
func (v pval) cleared(own string) bool {
	return v.set && own == "" && v.v != "" && !globalWords[v.v]
}

// over is true when v wins over other, which is for the same side by another name.
func (v pval) over(other pval) bool {
	return !other.set || v.prio > other.prio || v.prio == other.prio && v.at >= other.at
}

type props [nProps]pval

// rulePrio orders rules by specificity and then by place in the message.
func rulePrio(rs ruleSel) uint64 { return uint64(rs.s.spec)<<32 | uint64(rs.r.order) }

// lineStyleFor returns the border style property corresponding to a border width property.
func lineStyleFor(p prop) (prop, bool) {
	switch p {
	case pLineTop:
		return pDrawTop, true
	case pLineRight:
		return pDrawRight, true
	case pLineBottom:
		return pDrawBottom, true
	case pLineLeft:
		return pDrawLeft, true
	}
	return 0, false
}

// mergeAlt joins possible values of a doubtful background property, keeping up to four.
func mergeAlt(a, b string) string {
	parts := strings.Split(a, "|")
	for _, p := range strings.Split(b, "|") {
		if !slices.Contains(parts, p) && len(parts) < 4 {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "|")
}

// apply lets decls win over what p has when they come later or weigh more. The
// declarations that are valid only as a quirk are used when quirks is true. When the one that
// wins may be dropped, the others count too: see widerLine.
func (p *props) apply(decls []decl, prio uint64, quirks bool) {
	for i, d := range decls {
		if d.quirk && !quirks {
			continue
		}
		pr := prio
		if d.important {
			pr |= prioImportant
		}
		cur := &p[d.p]
		// A browser that knows the plain name leaves the old ones out, in whatever rule they are.
		if !cur.set || cur.old && !d.old || (cur.old == d.old || cur.v == "visible") && pr >= cur.prio {
			if d.doubt {
				if d.p == pBgColour || d.p == pBgImage {
					prev := ""
					if cur.set {
						prev = cur.v
					}
					d.v = mergeAlt(prev, d.v)
				} else if cur.set {
					d.v = widerLine(cur.v, d.v)
				} else if style, isLine := lineStyleFor(d.p); isLine && p[style].set {
					if s := p[style].v; s != "" && s != "none" && s != "hidden" && s != mayDraw {
						// A doubtful zero border over an explicit drawn style may fall back to medium (3px).
						d.v = widerLine(d.v, lineWidths["medium"])
					}
				}
			}
			won := pval{v: d.v, prio: pr, set: true, old: d.old, doubt: d.doubt, log: d.log, at: i, other: cur.other}
			if cur.set && cur.sided() != won.sided() {
				won.other = cur.alone()
			}
			*cur = won
			continue
		}
		if beaten := (pval{v: d.v, prio: pr, set: true, log: d.log, at: i}); beaten.sided() != cur.sided() &&
			(cur.other == nil || beaten.over(*cur.other)) {
			cur.other = beaten.alone()
		}
		if cur.doubt {
			if d.p == pBgColour || d.p == pBgImage {
				cur.v = mergeAlt(cur.v, d.v)
			} else {
				cur.v = widerLine(cur.v, d.v)
			}
		}
	}
}

// mathParts counts the numbers after the first one in the sums and the products of v, and in
// its lists for min(), max() and clamp().
func mathParts(v string) int {
	parts := strings.Count(v, "*") + strings.Count(v, "/") + strings.Count(v, " + ") + strings.Count(v, " - ")
	if strings.Contains(v, "min(") || strings.Contains(v, "max(") || strings.Contains(v, "clamp(") {
		parts += strings.Count(v, ",")
	}
	return parts
}

// cost is the work of reading the values in p, for an element in one with the style parent.
// A function is worked out many times over, and each part of the math in it is as much work
// as reading several letters more.
func (p *props) cost(parent *computed) int {
	words, funcs := len(parent.align), 0
	for i := range p {
		v := p[i].v
		if v == "" {
			continue
		}
		pr := prop(i)
		switch pr {
		case pLeftRTL:
			if v == p[pLeft].v {
				continue
			}
		case pRightRTL:
			if v == p[pRight].v {
				continue
			}
		case pBlockStart:
			if v == p[pTop].v {
				continue
			}
		case pBlockEnd:
			if v == p[pBottom].v {
				continue
			}
		case pTransformMoz:
			if v == p[pTransform].v {
				continue
			}
		case pOpacityWebkit:
			if v == p[pOpacity].v {
				continue
			}
		case pTallX:
			if v == p[pOverflowX].v {
				continue
			}
		case pTallY:
			if v == p[pOverflowY].v {
				continue
			}
		}
		if v == "inherit" && pr < firstInherited {
			v = parent.own[pr]
		}
		if strings.Contains(v, "(") {
			funcs += len(v) + 8*mathParts(v)
		} else {
			words += len(v)
		}
	}
	return funcs/4 + words/32
}

const (
	spaceNormal  uint8 = iota
	spacePre           // spaces and line breaks are kept
	spacePreLine       // line breaks are kept
)

// pxOffset is a net fixed-px offset carried from ancestor boxes hidden only by
// their own fixed-px left/right/top/bottom offset.
type pxOffset struct {
	x, y   float64
	active bool
}

// computed is the style of one element as far as this package reads it.
type computed struct {
	own [firstInherited]string // the properties that are not inherited; "" is the initial value
	far [firstInherited]bool   // the lengths that are more than a browser may count to: see findFar

	font         float64 // font size in px
	fontUnknown  bool    // the font size comes from a value that is not known here
	lineTiny     bool    // lines have next to no height
	invisible    bool    // visibility is hidden
	collapsed    bool    // visibility is collapse
	colour       rgba
	colourHidden bool // the colour comes from a value that is not known here
	fill         rgba // -webkit-text-fill-color, which wins over colour
	fillSet      bool
	fillHidden   bool
	link         rgba // the colour of a link without its own colour
	bg           rgba // the nearest background colour under the text
	bgKnown      bool
	bgAlt        string // extra background colours a browser may paint ("|"-separated hex specs)
	sway         sway   // how light the text and what is under it can be in an animation
	inClip       bool   // this element or one around it clips what overflows
	inCut        bool   // the same, as far as its overflow says
	leans        uint8  // which of the sizes it takes over depend on a font that comes with the message
	rootBrought  bool   // the html element has such a font
	space        uint8
	rem          float64 // the font size of the html element in px
	remUnknown   bool
	masked       bool // the letters are drawn as dots
	typeface     typeface
	sheet        *sheet  // the styles of the message: what they say of all letters can change as they are read
	alpha        float64 // the opacity of this element times that of all around it
	behind       behind  // what is seen through it when alpha is less than 1
	alphaWebkit  float64 // alpha in a mail app that also reads -webkit-opacity
	behindWebkit behind  // behind in such a mail app
	spacing      float64 // letter spacing in px
	wordSpace    float64 // word spacing in px
	breakAny     bool    // a line can end inside a word, so that a word asks for no room: see word-break
	wrapAny      bool    // the same by overflow-wrap
	wrapLong     bool    // the same for a word that is wider than the box, which it asks room for
	lineAny      bool    // a line can end after every letter, and a word still asks for its room: see line-break
	tabSpaces    float64 // tab-size in number of spaces (when tabPx == 0)
	tabPx        float64 // tab-size in px (when > 0)
	tabUnsure    bool    // tab-size is var(), invalid, or uses an unresolvable unit
	win          *window // the window the message is read in, or nil for the desktop
	scheme       theme   // the color-scheme
	dark         bool    // it makes this element dark
	quirk        bool    // this is the style in a mail app that reads the message as an old page
	aged         bool    // the lines in this reading are as low as in old pages: see aged.go
	forgets      bool    // and a table does not take over the letters around it

	// The fields below are for flow.go.
	lineTimes, linePx float64 // the height of a line: times the font size, or in px when that is 0
	lineSaid          bool    // the style gives that height, so the font does not: see computed.line
	block             strut   // the letters of the block the text is in
	scaled            bool    // a zoom makes it or an element around it larger or smaller than its lengths say
	nowrap            bool    // lines end only at a line break
	onOneLine         bool    // the same for an element around it in the same block, whether or not it does so for its own text
	cellNowrap        bool    // it is in a table cell with the nowrap attribute, and no style between them says where lines end
	noWidth           bool    // it is a table cell without a width of its own
	stuck             bool    // no line ends between it and what is before it: see walker.staysOn
	asColumn          bool    // a style makes it a column of a table
	unsureMost        bool    // its greatest width is a part of a room that is not known: see walker.roomSure
	begun             bool    // it starts with something that a style adds
	cellLine          bool    // its cell asks for one line, and a mail app can follow that when the cell has a width too
	drawn, drawnMoz   drawn   // where a transform draws it, and where it does with pTransformMoz
	drawnAlt          drawn   // alternative drawn position from prefixed transform-origin
	hasOriginAlt      bool    // true when drawnAlt differs from drawn
	thin              bool    // the box around the text is no wider than its widest word
	spreads           bool    // a table cell that takes a share of a table with no width of its own, so it can be longer still
	longer            float64 // how much longer than wide a line in it can be, in px: see longer.go
	tooWide           float64 // how much wider than their row the boxes in it are when each is as narrow as it gets: see over
	oneLiner          bool    // longer is infinite because it is as wide as all of its text on one line
	unshared          bool    // a box in a row, when it is not known how much of the room in it is for the box
	leaned            bool    // its room or its most width goes by a font that comes with the message
	keepsLines        bool    // more of its lines stand in one column together than usual
	snug              bool    // how wide the nearest box is depends on what is in it or beside it
	extra             float64 // how much further to the right its shape cuts than in this window: see desktopRest
	extraLeft         float64 // the same on the left, where its lines go from right to left
	ownBy             rates   // how much the width can differ that ownWidth gives it
	ways              uint8   // the other ways it may treat spaces and lines: see computed.way
	rtl               bool    // lines go from right to left
	facing            facing  // which way the offsets go: see offset.go
	corner            corner  // whether its own count from the corner of the page
	kids              kids    // how the elements in it are laid out
	wide              float64 // the width of the text in the nearest box, in px
	slim              float64 // how narrow that is in the narrowest window, when the message is read in one
	room              float64 // the same for the box around this one: what a percentage is a part of
	roomSlim          float64 // slim for the box around this one
	capped            bool    // a greatest width in px keeps it from growing with the window, or one around it does
	spare             float64 // how far to the right of it the box that cuts it ends: see spareRoom
	align             string  // where lines go: text-align
	alignAll          bool    // it is for the boxes in the element as well
	lastLine          bool    // the last line can go to another place than the others: text-align-last
	minH, maxH        float64 // the height of the box, in px
	rowsMost          int     // how many sizes in grid-auto-rows count, 0 for all of them
	minHBy            float64 // how much of minH is for rows of a grid that may not be there
	clipH, clipW      float64 // the size of the box when it clips, or infinite
	cutsTop, cutsLeft bool    // the box cuts off what moves above its top or left edge
	shut              shut    // it cuts off what is below the end of what is in it: see foot.go
	found             *found  // what an earlier reading found out about the box, or nil
	trim              *trim   // what clip-path and clip show of it: see shape.go
	strip             *trim   // the same for an element in a line: see strip.go
	lined             bool    // where its lines end has to be known: see sheet.findLines

	// How fast the height of the box, its size when it clips and the height of a line in
	// px move with the window: see rates. lineSrc is set when the height of a line bends
	// as the window grows. Two styles with the same one have lines of the same height in
	// every window.
	heightBy, clipHBy, clipWBy, linePxBy rates
	lineSrc                              *byte
	lineOff                              rate // how far the height of a line can be from that: see leeway

	// The same for font, rem, spacing, wide and room. A length in em, in rem or in percent
	// moves with them: see computed.rateOf.
	fontBy, remBy, spacingBy, wordSpaceBy rates
	wideBy, roomBy                        rates
	faced                                 bool // a form field with a font that a style names

	// Where the box is, and the one around it, from side to side. pos is the box that places
	// what is in this one and out of the flow, and out the one that places this element when
	// it is. See width.go.
	box, pos              span
	around, out           *span
	up                    float64       // how far it and the boxes around it are moved up
	parentShiftX          float64       // plain horizontal offset inherited from ancestors
	shiftX                float64       // parentShiftX plus this element's plain horizontal offset
	netOff                pxOffset      // net fixed-px offset from ancestors hidden only by fixed-px offset
	hideSelfOffset        bool          // hidden strictly by net fixed-px offset; children still checked
	rightOver             bool          // shifted past the right edge of a cutting box; right-aligned children clipped
	odd                   bool          // something not read here can move it, or one around it
	mixed                 bool          // it may have more than one style
	vague                 bool          // it or one around it may
	stirs                 uint8         // what its animations do to the places in and after it: see motionOf
	astir                 bool          // it is in an element with one that moves what is in it, or is one
	root                  bool          // neither margins nor floats go through it, whatever its display says
	zoom                  float64       // how much larger the box is than its lengths say, or 0: see zoomed
	less                  bool          // it can be less high than what is in it, one below the other
	most                  float64       // how wide the text in it can be on one line, or 0 when that is not known
	clamps                bool          // it shows no more lines than line-clamp says
	indent                float64       // how far to the right the first line in it starts, in px
	indentBy              rates         // how that changes as the window grows
	indentPart            string        // the indent when a part of the room is in it, which each box works out for itself
	asWide                bool          // how wide a box that cuts off its text is goes by what is in it: see flow.hugs
	rowY                  float64       // its row in a grid starts at least this far below the first: see inRows
	rowSet                bool          // and at most that far
	rowLeast              bool          // or as far as what is in the first row is high
	indented              bool          // the first line starts at another place, here or in a box around it
	shows                 sight         // what the boxes that clip it show of it
	posShows              sight         // the same for the box that places what is in it and out of the flow
	strays                bool          // it is not known to be in the boxes that clip it
	aside                 bool          // lines in it start off the page, or outside what clips it, because of an offset
	over                  bool          // an offset has put it where the end of it is past the end of what clips it
	past                  bool          // the end of it is not, and lines in it do not start at the start
	placed                bool          // its place is known, and on the screen
	off                   bool          // its place is known to be off the screen in some window
	kept                  bool          // it or one around it is shown only because of that
	rims                  rims          // how wide its borders are: see border.go
	lineDoubt             [4]bool       // whether each side's border width may not be drawn (inherited via border-*-width: inherit)
	cellGap               spread        // the room between the cells of a table: see spacing.go
	collapses             bool          // the borders of the cells in this table are drawn as one
	vertical              bool          // writing-mode has vertical lines
	ends                  [2][2]bool    // where a cell stands in such a table
	lines                 [2][2]float64 // how wide the borders are that such a table has itself
	tableHidden           [2][2]bool    // whether a collapsed table has border-style: hidden on each side
	stand                 stand         // where it stands on its line: see line.go
	rise                  rise          // where what is in a cell of a table stands in a row that is higher
	captionDown           bool          // caption-side: bottom or block-end
	listPos               uint8         // list-style-position: outside, inside, or unsure
	listType              string        // list-style-type: "" (default disc), "none", keyword, "str:...", or opaqueValue
	listNum               int           // item ordinal inside an <ol>/<ul>
	colMore               float64       // how much further to the right it can start: see inGrid
	colEnd                float64       // how far from the start of the grid it ends at most then
	colX                  float64       // how far from the first column a cell starts, as far as that is known
	colGap                float64       // the room before the first column in it
	colSure               bool          // colX is so in every browser
	leastW                float64       // how wide a table cell or a box in a row is at least: see leastWide and needs
	leastIn               float64       // see cellLeast
	wordsW                float64       // see itemWords
	lineW                 float64       // see lineWide, and tableWide for a table
	rightW                float64       // see rightWide
	rightLess             float64       // the same
	rightShare            bool          // the same
	hugs                  fit           // how wide a box with a position of its own is that is as wide as what is in it, with its margins
	isSnug                bool          // that is known
	atEnd                 fit           // the same for a box that stands at the right side of its line, or in the middle: see ends.go
	endsKnown             bool          // that is known
	endSure               bool          // and so is the room it stands in: see roomSure
	endMore               float64       // how much wider that is by what is in a table than it is read
	floatLeft, floatRight bool          // it starts beside a float
	drifts                bool          // it is not, and the box or something in it can go to the right
	endFits               bool          // and it is no wider than the room
	endIn                 float64       // how wide such a box is without what is around what is in it
	lineLast              bool          // it is in a line, which ends after it, and nothing at its right side takes it further
	spot                  spot          // where it stands
	spots                 *spotMap      // the same for the boxes in it
	fitted                bool          // atLeast is worked out: see walker.originFit
	atLeast               float64       // how wide it is at least inside its border, when it is as wide as what is in it
	atLeastIs             widthIs       // and what is known of that
	endsLine              bool          // it is out of the flow, and the last thing in a box on a line with a position
	held                  bool          // it is out of the flow in a box on a line, and a line can end right after it or after that box
	rowWide               float64       // it counts from the lower side of a box on a line and is one run of text: how wide that is at most
	setWide               bool          // a style says something about its width
	setHigh               bool          // and about its height
	lineWord              float64       // it is out of the flow and the first thing in such a box: how wide the word after it is at least
	keepsLine             bool          // a table that does not go to the next line, also when it does not fit on this one
	wideUnsure            bool          // a table cell whose table may be wider than its written width
	maybe                 *leeway       // what a rule that may or may not apply can change, or nil

	starts  *html.Node // the box that the lines in it are in
	sizes   *sizeNotes // what is worked out for the boxes in it, by side
	reaches extentX    // how wide the box can be, when that is worked out: see side.go
	holds   float64    // how much wider than wide a line can get in it: see flow.holds
}

// theme is a color-scheme, and whether the view being read has a dark page for it.
type theme struct {
	dark, light bool // the themes it allows
	on          bool // the mail app follows color-scheme
	asked       bool // the person asked for a dark theme
}

func (t theme) isDark() bool { return t.on && t.dark && (t.asked || !t.light) }

// kids says how a box lays out the elements in it.
type kids uint8

const (
	listPosOutside uint8 = iota
	listPosInside
	listPosUnsure
)

const (
	kidsFlow  kids = iota // as text and blocks
	kidsRow               // beside each other, as a flex box does
	kidsStack             // below each other, as a grid or a flex column does
)

var rootStyle = computed{font: 16, colour: black, link: linkBlue, bg: white, bgKnown: true, rem: 16, alpha: 1, alphaWebkit: 1, tabSpaces: 8, facing: pageFacing,
	lineTimes: normalLine, wide: screenWidth, shows: allShown, posShows: allShown, maxH: infinite, clipH: infinite, clipW: infinite,
	typeface: typeface{set: sansFonts | serifFonts, list: "-", weights: weightRegular},
	block:    strut{sansFonts | serifFonts, "-", 16, 0, false}}

// sameText is true when two styles hide and show the same text below them.
func (c *computed) sameText(o *computed) bool {
	a, b := *c, *o
	a.own, b.own = [firstInherited]string{}, [firstInherited]string{}
	for _, s := range []*computed{&a, &b} {
		s.quirk, s.nowrap, s.onOneLine, s.cellNowrap, s.thin, s.keepsLines, s.leaned, s.ways, s.rtl, s.align, s.alignAll, s.kids = false, false, false, false, false, false, false, 0, false, "", false, kidsFlow
		s.lineTimes, s.linePx, s.room, s.wide, s.minH, s.maxH, s.clipH, s.clipW = 0, 0, 0, 0, 0, 0, 0, 0
		s.cutsTop, s.cutsLeft, s.snug, s.extra, s.extraLeft = false, false, false, 0, 0
		s.heightBy, s.clipHBy, s.clipWBy, s.linePxBy, s.lineSrc, s.trim, s.strip, s.lined = rates{}, rates{}, rates{}, rates{}, nil, nil, nil, false
		s.wideBy, s.roomBy, s.drawn, s.drawnMoz, s.drawnAlt, s.hasOriginAlt, s.shut = rates{}, rates{}, drawn{}, drawn{}, drawn{}, false, shutNone
		s.box, s.around, s.pos, s.out, s.up, s.indent, s.maybe, s.lineOff, s.rise, s.captionDown, s.wideUnsure, s.colX, s.colMore, s.colEnd, s.colGap, s.colSure, s.leastW, s.leastIn, s.wordsW, s.lineW, s.keepsLine, s.indented, s.indentBy, s.indentPart, s.asWide, s.rowY, s.rowSet, s.rowLeast = span{}, nil, span{}, nil, 0, 0, nil, rate{}, 0, false, false, 0, 0, 0, 0, false, 0, 0, 0, 0, false, false, rates{}, "", false, 0, false, false
		s.listPos, s.listType, s.listNum = 0, "", 0
		s.corner, s.cellGap = corner{}, spread{}
		s.stand = stand{kind: s.stand.kind, shift: s.stand.shift}
		s.facing, s.typeface, s.sheet, s.block, s.lineSaid = facing{}, typeface{}, nil, strut{}, false
		s.vague, s.capped, s.rims, s.lineDoubt, s.lines, s.ends, s.tableHidden, s.collapses, s.roomSlim, s.spare = false, false, rims{}, [4]bool{}, [2][2]float64{}, [2][2]bool{}, [2][2]bool{}, false, 0, 0
		s.shows, s.posShows = sight{}, sight{}
		s.sizes, s.reaches, s.holds, s.sway, s.longer, s.tooWide, s.oneLiner, s.spreads, s.unshared = nil, extentX{}, 0, sway{}, 0, 0, false, false, false
		s.odd, s.mixed, s.root, s.less, s.clamps, s.strays, s.past, s.placed, s.off = false, false, false, false, false, false, false, false, false
	}
	return a == b
}

// indents works out where the first line in the element starts, by the value that is set or that
// it takes from the box around it.
func (c *computed) indents(tag string, set pval) {
	switch v := c.own[pTextIndent]; {
	case v != "" && strings.Contains(v, "%"):
		c.indentPart = v
	case v != "":
		c.indentPart = ""
	case tag == "table", formControl(tag), set.set && (set.v == "" || set.v == "initial"):
		c.indent, c.indentBy, c.indentPart, c.indented = 0, rates{}, "", false
		return
	case c.indentPart == "":
		return
	}
	of := c
	if c.own[pTextIndent] == "" {
		around := *c
		around.own[pTextIndent] = c.indentPart
		of = &around
	}
	v, state := of.px(pTextIndent, c.wide)
	c.indent, c.indentBy = v, of.rate(pTextIndent, false)
	if c.snug && c.indentPart != "" { // a part of a width that depends on what is in it
		c.indent, c.indentBy = min(v, 0), c.indentBy.plus(rates{2: {0, math.Abs(v)}})
	}
	c.indented = v != 0 || state != lenKnown || c.indentBy != (rates{})
}

// opacity is how much of the element is seen in the mail app that shows the least of it.
func (c *computed) opacity() float64 { return min(c.alpha, c.alphaWebkit) }

// textHidden says whether a person cannot see text with this style. A font size or a
// letter spacing that goes both up and down as the window grows can hide the text only in
// a window between the ones a message is read in: see window.dip.
func textHidden(c *computed) bool {
	if c.invisible || c.masked || c.fontUnknown || c.font-c.win.dip(c.fontBy) < tinyFont {
		return true
	}
	if c.spacing-c.win.dip(c.spacingBy.minus(c.fontBy.times(squashed, squashed))) <= squashed*c.font {
		return true
	}
	if c.wordSpace-c.win.dip(c.wordSpaceBy.minus(c.fontBy.times(squashedWords, squashedWords))) <= squashedWords*c.font {
		return true
	}
	colour, hidden := c.colour, c.colourHidden
	if c.fillSet {
		colour, hidden = c.fill, c.fillHidden
	}
	colour.a *= c.opacity()
	if hidden || colour.a < minAlpha {
		return true
	}
	if c.bgKnown && c.hiddenOn(c.bg) {
		return true
	}
	if c.bgAlt != "" {
		for _, alt := range strings.Split(c.bgAlt, "|") {
			if bg, kind := parseColour(alt); kind == colourValue && c.hiddenOn(bg) {
				return true
			}
		}
	}
	return false
}

// hiddenOn is true when the text cannot be read on this background.
func (c *computed) hiddenOn(bg rgba) bool {
	ink := c.colour
	if c.fillSet {
		ink = c.fill
	}
	if c.behind.hides(ink, bg, c.sway, c.alpha) ||
		(c.alphaWebkit != c.alpha || c.behindWebkit != c.behind) && c.behindWebkit.hides(ink, bg, c.sway, c.alphaWebkit) {
		return true
	}
	ink.a *= c.opacity()
	sway := c.sway
	if sway.solid > 0 {
		full := ink
		full.a = min(1, full.a*(1+sway.solid))
		l := luminance(over(full, bg))
		sway.text = sway.text.join(glow{l, l, true})
	}
	return sway.hides(over(ink, bg), bg)
}

var uaFontSize = map[string]string{
	"h1": "2em", "h2": "1.5em", "h3": "1.17em", "h5": "0.83em", "h6": "0.67em",
	"small": "smaller", "sub": "smaller", "sup": "smaller", "big": "larger",
	"button": fieldFont, "input": fieldFont, "select": fieldFont, "textarea": fieldFont,
}

var preTags = words("pre textarea listing xmp plaintext")

func hexString(c rgba) string {
	const digits = "0123456789abcdef"
	out := []byte{'#'}
	for _, v := range []float64{c.r, c.g, c.b} {
		out = append(out, digits[int(v)>>4&15], digits[int(v)&15])
	}
	return string(out)
}

// maxDigits is how many digits of an HTML width or height are kept as they are written.
const maxDigits = 40

// alignAll stands behind a value of text-align that comes from an align attribute.
const alignAll = " all"

// dimension reads an HTML width or height attribute as a CSS length. It is read for many of the
// elements below it, so a number with more than maxDigits is written again in fewer.
func dimension(s string) (string, bool) {
	s = strings.TrimLeft(s, " \t\n\f\r")
	digits := func(i int) int {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i
	}
	number := digits(0)
	if number == 0 {
		return "", false
	}
	end := number
	if end < len(s) && s[end] == '.' { // it can be the last character of a number here
		if end = digits(end + 1); end > number+1 {
			number = end
		}
	}
	size := s[:number]
	if number > maxDigits {
		v, _ := readNumber(size)
		size = strconv.FormatFloat(v, 'f', -1, 64)
	}
	if end < len(s) && s[end] == '%' {
		return size + "%", true
	}
	return size + "px", true
}

var fontSizes = [...]string{"10px", "13px", "16px", "18px", "24px", "32px", "48px"}

// hints sets the style that HTML attributes and the element itself ask for. Any CSS rule
// wins over it.
func (w *walker) hints(n *html.Node, p *props) {
	set := func(pr prop, v string) { p[pr] = pval{v: v, set: true} }
	colour := func(pr prop, attr string) {
		if v, ok := attrOf(n, attr); ok {
			if c, ok := legacyColour(v); ok {
				set(pr, hexString(c))
			}
		}
	}
	if v, style := w.lineHint(n); v != "" {
		for _, line := range lineProps {
			set(line[0], v)
			set(line[1], style)
		}
	}
	if v, ok := attrOf(n, "hidden"); ok && strings.EqualFold(v, "until-found") {
		set(pContentVisibility, "hidden")
	} else if ok || n.Namespace == "" && unshownTags[n.Data] {
		set(pDisplay, "none")
	}
	if _, ok := attrOf(n, "popover"); ok {
		set(pDisplay, "none")
		set(pPosition, "fixed")
	}
	if v, ok := attrOf(n, "dir"); ok {
		switch strings.ToLower(v) {
		case "ltr":
			set(pDirection, "ltr")
		case "rtl":
			set(pDirection, "rtl")
		case "auto": // the text in it says which
			set(pDirection, "auto")
		default:
			if n.Data == "body" {
				set(pDirection, badDir)
			}
		}
	}
	if v, ok := attrOf(n, "align"); ok {
		v = strings.ToLower(v)
		if v == "middle" {
			v = "center"
		}
		switch {
		case v != "left" && v != "right" && v != "center" && v != "justify":
		case n.Data == "img" && v != "center" && v != "justify":
			set(pFloat, v)
		case n.Data != "table":
			set(pTextAlign, v+alignAll)
		case v == "center":
			set(pMarginLeft, "auto")
			set(pMarginRight, "auto")
		case v != "justify":
			set(pFloat, v)
		}
	}
	switch n.Data {
	case "img":
		for i, attr := range [...]string{"hspace", "vspace"} {
			if v, ok := attrOf(n, attr); ok {
				if d, ok := dimension(v); ok {
					set([...]prop{pMarginLeft, pMarginTop}[i], d)
					set([...]prop{pMarginRight, pMarginBottom}[i], d)
				}
			}
		}
	case "br":
		if v, ok := attrOf(n, "clear"); ok {
			switch v = strings.ToLower(v); v {
			case "left", "right":
				set(pClear, v)
			case "all", "both":
				set(pClear, "both")
			}
		}
	case "dialog":
		if _, open := attrOf(n, "open"); !open {
			set(pDisplay, "none")
		}
		set(pPosition, "absolute")
	case "center":
		set(pTextAlign, "center"+alignAll)
	case "nobr":
		set(pWhiteSpace, "nowrap")
	case "font":
		colour(pColour, "color")
		if v, ok := attrOf(n, "face"); ok {
			// It is read as a font-family. With an escape or a comment the names are not worked out.
			if v = asciiLower(strings.Join(cssFields(v), " ")); strings.ContainsAny(v, `\/`) {
				set(pFontFamily, opaqueValue)
			} else if validFontFamily(v) {
				set(pFontFamily, v)
			}
		}
		if v, ok := attrOf(n, "size"); ok {
			v = strings.Trim(v, " \t\n\f\r")
			relative := v != "" && (v[0] == '+' || v[0] == '-')
			end := 0
			if relative {
				end = 1
			}
			for end < len(v) && end < 6 && v[end] >= '0' && v[end] <= '9' {
				end++
			}
			if size, err := strconv.Atoi(v[:end]); err == nil {
				if relative {
					size += 3
				}
				set(pFontSize, fontSizes[max(1, min(7, size))-1])
			}
		}
	case "body":
		colour(pColour, "text")
		colour(pBgColour, "bgcolor")
		if v, ok := attrOf(n, "background"); ok && v != "" {
			set(pBgImage, bgPicture)
		}
	case "table", "thead", "tbody", "tfoot", "tr", "td", "th":
		colour(pBgColour, "bgcolor")
		if v, ok := attrOf(n, "background"); ok && v != "" {
			set(pBgImage, bgPicture)
		}
		if v, ok := attrOf(n, "valign"); ok {
			if v = strings.ToLower(v); plainWords["vertical-align"][v] {
				set(pVAlign, v)
			}
		}
		if t := w.table(n); n.Data == "table" && t != nil && t.spacing.set && !t.spacing.unknown {
			room := strconv.FormatFloat(t.spacing.px, 'f', -1, 64) + "px"
			set(pSpreadX, room)
			set(pSpreadY, room)
		}
		if v, ok := attrOf(n, "height"); ok {
			if d, ok := dimension(v); ok {
				set(pHeight, d)
			}
		}
		if v, ok := attrOf(n, "width"); ok && n.Data != "tr" {
			if d, ok := dimension(v); ok {
				set(pWidth, d)
			}
		}
		if n.Data == "td" || n.Data == "th" { // at the sides it is counted with the width of the table
			if t := w.table(n); t != nil && (!t.padding.set || !t.padding.unknown) {
				pad := strconv.FormatFloat(t.padding.or(1), 'f', -1, 64) + "px"
				set(pPadTop, pad)
				set(pPadBottom, pad)
			}
		}
	case "col", "colgroup":
		if v, ok := attrOf(n, "width"); ok {
			if d, ok := dimension(v); ok {
				set(pWidth, d)
			}
		}
	case "marquee":
		set(pDisplay, "inline-block")
		set(pWidth, "100%")
		for i, attr := range [...]string{"width", "height"} {
			if v, ok := attrOf(n, attr); ok {
				if d, ok := dimension(v); ok {
					set([...]prop{pWidth, pHeight}[i], d)
				}
			}
		}
	case "ul", "menu", "dir":
		set(pPadLeft, "40px")
		p[pPadLeft].start = true
		set(pListStyleType, "disc")
	case "ol":
		set(pPadLeft, "40px")
		p[pPadLeft].start = true
		set(pListStyleType, "decimal")
	case "blockquote", "figure":
		set(pMarginLeft, "40px")
		set(pMarginRight, "40px")
	case "dd":
		set(pMarginLeft, "40px")
		p[pMarginLeft].start = true
	case "mark":
		set(pColour, "#000000")
		set(pBgColour, "#ffff00")
	case "button":
		set(pColour, "buttontext")
		set(pBgColour, "buttonface")
	case "input", "select", "textarea":
		set(pColour, "fieldtext")
		set(pBgColour, "field")
		if kind, _ := attrOf(n, "type"); n.Data == "input" && strings.EqualFold(cssTrim(kind), "image") {
			for i, attr := range [...]string{"width", "height"} {
				if v, ok := attrOf(n, attr); ok {
					if d, ok := dimension(v); ok {
						set([...]prop{pWidth, pHeight}[i], d)
					}
				}
			}
		}
	}
}

// resolve works out the style of n from the values that won the cascade and the style of
// its parent. hide is true when n and everything in it is not shown.
func resolve(n *html.Node, p *props, parent *computed, floated, pulled bool) (c computed, hide bool) {
	c = *parent
	c.colX, c.colGap, c.colMore, c.colEnd = 0, 0, 0, 0
	if c.forgets && n.Data == "table" {
		p.startAgain()
	}
	for pr := range firstInherited {
		v := p[pr].v
		switch {
		case !p[pr].set:
			v = ""
		case v == "inherit":
			v = parent.own[pr]
		case globalWords[v]:
			v = ""
		}
		if v == "" && p[pr].set && p[pr].v != "revert-layer" && (pr == pWidth || pr == pHeight &&
			(n.Data == "video" || n.Data == "iframe" || n.Data == "object" || n.Data == "svg")) {
			v = "auto" // not the one of an attribute
		}
		c.own[pr] = v
	}
	c.setWide, c.setHigh = p[pWidth].set, p[pHeight].set
	if v := p[pPosition]; v.set && c.own[pPosition] == "" && !strings.HasPrefix(v.v, "revert") {
		c.own[pPosition] = "static" // not the same as no position for an element a browser places
	}
	for i, line := range [...]prop{pLineTop, pLineRight, pLineBottom, pLineLeft} {
		if p[line].v == "inherit" {
			c.lineDoubt[i] = parent.lineDoubt[i]
		} else {
			c.lineDoubt[i] = p[line].doubt
		}
	}
	p.unsureLines(&c)

	if kind, _ := attrOf(n, "type"); n.Data == "input" && strings.EqualFold(kind, "hidden") {
		c.own[pDisplay] = "none" // no style changes that
	}
	rawDisplay := c.own[pDisplay]
	c.blockify(n.Data, parent)
	switch v := p[pCaptionSide]; {
	case !v.set, v.v == "inherit", v.v == "revert", v.v == "revert-layer":
	case globalWords[v.v], v.v == "top", v.v == "block-start":
		c.captionDown = false
	case v.v == "bottom", v.v == "block-end":
		c.captionDown = true
	}
	switch v := p[pListStylePosition]; {
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
	case v.v == "inside":
		c.listPos = listPosInside
	case v.v == "outside", v.v == "initial":
		c.listPos = listPosOutside
	case v.v == opaqueValue:
		c.listPos = listPosUnsure
	}
	switch v := p[pListStyleType]; {
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
	case v.v == "initial":
		c.listType = "disc"
	default:
		c.listType = v.v
	}

	switch part := partOf(n.Data, c.own[pDisplay]); {
	case part == partRow, part == partRows,
		n.Data == "col", n.Data == "colgroup",
		rawDisplay == "table-column", rawDisplay == "table-column-group":
		for _, pr := range []prop{pPadTop, pPadRight, pPadBottom, pPadLeft, pMarginTop, pMarginRight, pMarginBottom, pMarginLeft} {
			c.own[pr] = ""
		}
	case part == partTable && c.own[pCollapse] == "collapse":
		for _, pr := range []prop{pPadTop, pPadRight, pPadBottom, pPadLeft} {
			c.own[pr] = ""
		}
	}
	c.inCut = c.inCut || clipping(c.own[pOverflowX]) || clipping(c.own[pOverflowY]) || c.containsPaint()
	from := parent
	if c.inCut && c.leans != 0 {
		c.forget()
		known := *parent
		known.forget()
		from = &known
	}
	c.zoom, c.maybe, c.rise = 0, nil, riseOf(n.Data, c.own[pVAlign], parent)

	root := n.Data == "html" && n.Parent != nil && n.Parent.Type == html.DocumentNode
	switch v := p[pScheme]; {
	case !v.set || globalWords[v.v], root && v.v == "normal": // the root has the one of the message
	default:
		c.scheme.dark, c.scheme.light = schemes(v.v)
	}
	if c.dark = c.scheme.isDark(); c.dark && root {
		c.colour, c.bg = white, darkPage
	}

	var ownFont bool
	size := c.inherited(pFontSize, p[pFontSize], leansFont)
	c.font, c.fontUnknown, c.fontBy, ownFont = fontSize(n.Data, size, from)
	if size.set && c.inCut {
		c.fontBy = c.fontBy.plus(rates{2: from.offBy(size.v)})
	}
	if formControl(n.Data) && p.fieldFont() {
		c.font, c.fontUnknown, c.fontBy = 13.34, false, rates{2: {11 - 13.34, 0}}
	}
	c.typeface.read(n.Data, p)
	c.faced = formControl(n.Data) && p[pFontFamily].set && p[pFontFamily].v != "initial" && !strings.HasPrefix(p[pFontFamily].v, "revert")
	if v := p[pFontFamily]; v.set && (!globalWords[v.v] || v.v == "initial") && c.sheet != nil {
		if v.v == "initial" {
			c.typeface.brought, c.typeface.wide, c.typeface.tall = false, false, false
		} else {
			c.typeface.brought, c.typeface.wide, c.typeface.tall = c.sheet.faceFlags(v.v)
		}
	}
	if root {
		c.rem, c.remUnknown, c.remBy = c.font, c.fontUnknown, c.fontBy
		c.mark(leansRoot, c.leans&leansFont != 0)
		c.rootBrought = c.typeface.brought
	}

	switch v := c.inherited(pLetterSpacing, p[pLetterSpacing], leansSpacing); {
	case formControl(n.Data) && (!v.set || strings.HasPrefix(v.v, "revert")): // it does not take the one around it
		c.spacing, c.spacingBy = 0, rates{}
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
	case v.v == opaqueValue:
		c.spacing, c.spacingBy = math.Inf(-1), rates{}
	default:
		c.spacing, c.spacingBy = 0, rates{}
		if l, ok := evalLength(v.v, lenCtx{c.font, c.font, c.rem, c.win}); ok {
			c.spacing, c.spacingBy = l.v, c.rateOf(v.v, c.fontBy, true, false)
		}
	}

	c.spaceCells(n.Data, p)
	switch v := c.inherited(pWordSpacing, p[pWordSpacing], leansWords); {
	case formControl(n.Data) && (!v.set || strings.HasPrefix(v.v, "revert")): // it does not take the one around it
		c.wordSpace, c.wordSpaceBy = 0, rates{}
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer":
	case v.v == opaqueValue:
		c.wordSpace, c.wordSpaceBy = math.Inf(-1), rates{}
	case v.v == "normal", v.v == "initial":
		c.wordSpace, c.wordSpaceBy = 0, rates{}
	default:
		c.wordSpace, c.wordSpaceBy = 0, rates{}
		if strings.Contains(v.v, "%") {
			c.wordSpace, c.wordSpaceBy = math.Inf(-1), rates{}
		} else if l, ok := evalLength(v.v, lenCtx{c.font, c.font, c.rem, c.win}); ok {
			c.wordSpace, c.wordSpaceBy = l.v, c.rateOf(v.v, c.fontBy, true, false)
		} else {
			c.wordSpace, c.wordSpaceBy = math.Inf(-1), rates{}
		}
	}

	switch v := p[pWordBreak]; {
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
	default:
		c.breakAny = v.v == "break-all" || v.v == "break-word"
	}
	switch v := p[pOverflowWrap]; {
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
	default:
		c.wrapAny, c.wrapLong = v.v == "anywhere", v.v == "break-word"
	}
	switch v := p[pLineBreak]; {
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
	default:
		c.lineAny = v.v == "anywhere"
	}

	switch v := p[pTabSize]; {
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
	case v.v == "initial":
		c.tabSpaces, c.tabPx, c.tabUnsure = 8, 0, false
	case v.v == opaqueValue:
		c.tabSpaces, c.tabPx, c.tabUnsure = 0, 0, true
	default:
		if l, ok := evalLength(v.v, lenCtx{c.font, c.font, c.rem, c.win}); ok && l.v >= 0 && !l.pct {
			if l.unitless {
				c.tabSpaces, c.tabPx, c.tabUnsure = l.v, 0, false
			} else {
				unsure := hasUnit(v.v, vagueUnits) ||
					(c.fontUnknown && strings.Contains(v.v, "em") && !strings.Contains(v.v, "rem")) ||
					(c.remUnknown && strings.Contains(v.v, "rem"))
				c.tabSpaces, c.tabPx, c.tabUnsure = 0, l.v, unsure
			}
		} else {
			c.tabSpaces, c.tabPx, c.tabUnsure = 0, 0, true
		}
	}

	switch v := p[pSecurity]; {
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
	default:
		c.masked = v.v != "none" && v.v != "initial"
	}
	if layoutOf(n.Data, c.own[pDisplay]) != layoutInline || c.floats() || c.outOfFlow() {
		if c.block = c.strut(); c.fontUnknown {
			c.block.set = 0
		}
	}

	share := func(p prop) float64 { return math.Max(0, math.Min(1, ratio(c.own[p], 1))) }
	c.alpha, c.behind = through(parent, parent.alpha, parent.behind, share(pOpacity))
	c.alphaWebkit, c.behindWebkit = through(parent, parent.alphaWebkit, parent.behindWebkit, share(pOpacityWebkit))

	switch v := c.inherited(pLineHeight, p[pLineHeight], leansLine); {
	case formControl(n.Data) && (!v.set || strings.HasPrefix(v.v, "revert")): // it does not take the one around it
		c.lineTiny, c.lineTimes, c.linePx, c.linePxBy, c.lineOff = false, normalLine, 0, rates{}, rate{}
		c.lineSaid, c.lineSrc = false, c.lineBy().source()
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
		if ownFont && c.lineTimes > 0 { // the line is as high as this font asks
			c.lineSrc = c.lineBy().source()
		}
	case v.v == opaqueValue:
		c.lineTiny, c.lineTimes, c.linePx, c.linePxBy, c.lineSrc, c.lineOff = true, 0, 0, unknownMore, nil, rate{}
		c.lineSaid = true
	default:
		c.lineTiny, c.lineTimes, c.linePx, c.linePxBy, c.lineSrc, c.lineOff = false, normalLine, 0, rates{}, nil, rate{}
		l, ok := evalLength(v.v, lenCtx{c.font, c.font, c.rem, c.win})
		if c.lineSaid = ok; ok {
			l.v = max(l.v, 0) // math can give less
			if c.lineTimes = 0; l.unitless {
				c.lineTimes = l.v
			} else {
				c.linePx, c.linePxBy = l.v, c.rateOf(v.v, c.fontBy, true, true)
			}
			c.lineTiny = (l.unitless && l.v <= tinyLine) || (!l.unitless && l.v-c.win.dip(c.linePxBy) <= tinyPx)
		}
		c.lineSrc = c.lineBy().source()
	}

	switch v := p[pVisibility]; {
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
	default:
		c.collapsed = v.v == "collapse" || v.v == opaqueValue
		c.invisible = v.v == "hidden" || v.v == "collapse" || v.v == opaqueValue
	}

	if n.Data == "body" {
		if v, ok := attrOf(n, "link"); ok {
			if col, ok := legacyColour(v); ok {
				c.link = col
			}
		}
	}
	switch v := p[pColour]; {
	case !v.set, v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
		if _, href := attrOf(n, "href"); href && n.Data == "a" {
			c.colour, c.colourHidden = parent.link, false
			if c.dark && c.colour == linkBlue {
				c.colour, _ = c.parse("linktext")
			}
		}
	case v.v == "inherit", v.v == "unset", v.v == "currentcolor":
	case v.v == "initial":
		c.colour, _ = c.parse("canvastext")
		c.colourHidden = false
	case v.v == opaqueValue:
		c.colourHidden = true
	default:
		if col, kind := c.parse(v.v); kind == colourValue {
			c.colour, c.colourHidden = col, false
		}
	}

	switch v := p[pFill]; {
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
	case v.v == "initial", v.v == "currentcolor":
		c.fillSet, c.fillHidden = false, false
	case v.v == opaqueValue:
		c.fillSet, c.fillHidden = true, true
	default:
		if col, kind := c.parse(v.v); kind == colourValue {
			c.fill, c.fillSet, c.fillHidden = col, true, false
		}
	}

	// An element with a colour of its own does not take the one an animation around it sets.
	if c.fillSet && p[pFill].set && !follows[p[pFill].v] ||
		!c.fillSet && (c.colour != parent.colour || p[pColour].set && !follows[p[pColour].v]) {
		c.sway.text = glow{}
	}

	was := c.ways | c.way()
	c.onOneLine = c.onOneLine || c.nowrap || c.cellNowrap
	switch v := p[pWhiteSpace]; {
	case v.set && (v.v == "pre" || v.v == "pre-wrap" || v.v == "break-spaces"):
		c.space = spacePre
	case v.set && v.v == "pre-line":
		c.space = spacePreLine
	case v.set && (v.v == "normal" || v.v == "nowrap" || v.v == "initial"):
		c.space = spaceNormal
	case !v.set && preTags[n.Data]:
		c.space = spacePre
	}

	if v := p[pWhiteSpace]; v.set && !globalWords[v.v] {
		c.nowrap, c.cellLine = v.v == "nowrap" || v.v == "pre", false
		c.ways = otherWays(was, v.v)
	} else if v.set && v.v == "initial" {
		c.nowrap, c.ways, c.cellLine = false, 0, false
	} else if !v.set && preTags[n.Data] && n.Data != "textarea" {
		c.nowrap, c.ways = true, 0
	}
	if v := p[pTextWrap]; v.set && !globalWords[v.v] {
		was, opaque := c.ways|c.way(), v.v == opaqueMore || v.v == opaqueLine || v.v == opaqueSpace || v.v == opaqueValue
		c.ways = lineWays(was, opaque || v.v != "nowrap", v.v == "nowrap" || v.v == opaqueLine || v.v == opaqueValue)
		if opaque {
			c.ways |= was
		}
		c.nowrap = v.v == "nowrap"
		c.typeface.odd = v.v != "nowrap" && v.v != "wrap" // the lines can be made as long as each other
	} else if v.set && v.v == "initial" {
		c.nowrap, c.ways, c.typeface.odd = false, 0, false
	}
	c.keepsLines = c.keepsLines || p[pKeepLines].set
	if _, ok := attrOf(n, "nowrap"); ok && (n.Data == "td" || n.Data == "th") {
		c.typeface.odd = true // on one line in some mail apps, and in others only when the cell has no width
		c.cellNowrap = true
		c.cellLine = !p[pWhiteSpace].set && !p[pTextWrap].set
	}
	for _, v := range []pval{p[pWhiteSpace], p[pTextWrap]} {
		switch v.v {
		case "normal", "pre-wrap", "pre-line", "break-spaces", "wrap", "initial":
			c.cellNowrap = c.cellNowrap && !v.set
		}
	}

	switch v := p[pLastLine]; {
	case !v.set, v.v == "inherit", v.v == "unset":
	default:
		c.lastLine = v.v != "auto" && v.v != "initial"
	}
	switch v := p[pTextAlign]; {
	case v.set && !globalWords[v.v]:
		c.align, c.alignAll = strings.CutSuffix(v.v, alignAll)
		c.alignAll = c.alignAll || strings.HasPrefix(v.v, "-")
	case v.set && v.v == "initial":
		c.align, c.alignAll = "", false
	case !v.set && n.Data == "th" && c.align == "":
		c.align = "center"
	}
	switch v := p[pTurned]; {
	case !v.set, v.v == "inherit", v.v == "unset", v.v == "revert", v.v == "revert-layer", v.v == "revert-rule":
	case v.v == "horizontal-tb", v.v == "initial":
		c.vertical = false
	default:
		c.vertical = true
	}
	c.face(n.Data, p)
	c.stands(n, parent)
	if c.facing.turned && (c.own[pTallX] != c.own[pOverflowX] || c.own[pTallY] != c.own[pOverflowY]) {
		v := hardest(c.own[pTallX], c.own[pTallY], c.own[pOverflowX], c.own[pOverflowY])
		c.own[pOverflowX], c.own[pOverflowY] = v, v
	}
	c.resolveFloat(parent.facing.own)
	c.applyLogical(p)
	c.settle()
	c.findFar(n.Data)

	base, ground := c.sway.ground, glow{} // of what is around it, and of each way it can be painted
	paintBg := func(under rgba, underKnown bool, colSpec, imgSpec string) (rgba, bool, bool) {
		bg, known, opaque := under, underKnown, false
		light := base
		paint := func(col rgba) {
			switch {
			case col.a >= 1:
				bg, known, opaque, light = col, true, true, glow{}
			case col.a > 0 && known:
				bg, light = over(col, bg), light.under(col)
			}
		}
		switch colSpec {
		case "", "transparent":
		case opaqueValue:
			known = false
		case "currentcolor":
			if c.colourHidden {
				known = false
			} else {
				paint(c.colour)
				light = light.join(c.sway.text)
			}
		default:
			if col, kind := c.parse(colSpec); kind == colourValue {
				paint(col)
			}
		}
		switch {
		case imgSpec == bgGradient || imgSpec == opaqueValue:
			known, opaque = false, false
		case strings.HasPrefix(imgSpec, bgFlat):
			if col, kind := c.parse(imgSpec[len(bgFlat):]); kind == colourValue {
				paint(col)
			} else {
				known, opaque = false, false
			}
		}
		if known {
			ground = ground.join(light)
		}
		return bg, known, opaque
	}
	bgCol, bgImg := c.own[pBgColour], c.own[pBgImage]
	if !strings.Contains(bgCol, "|") && !strings.Contains(bgImg, "|") {
		var opaque bool
		c.bg, c.bgKnown, opaque = paintBg(c.bg, c.bgKnown, bgCol, bgImg)
		if opaque {
			c.bgAlt = ""
		}
	} else {
		colSpecs := strings.Split(bgCol, "|")
		imgSpecs := strings.Split(bgImg, "|")
		baseBg, baseKnown := c.bg, c.bgKnown
		var alts []string
		addAlt := func(col rgba) {
			s := hexString(col)
			if !slices.Contains(alts, s) && len(alts) < 4 {
				alts = append(alts, s)
			}
		}
		firstSet := false
		for _, cs := range colSpecs {
			for _, is := range imgSpecs {
				bg, known, _ := paintBg(baseBg, baseKnown, cs, is)
				if known {
					if !firstSet {
						c.bg, c.bgKnown, firstSet = bg, true, true
					} else if bg != c.bg {
						addAlt(bg)
					}
				}
			}
		}
		if !firstSet {
			c.bgKnown = false
		}
		if parent.bgAlt != "" {
			for _, prev := range strings.Split(parent.bgAlt, "|") {
				if pcol, kind := parseColour(prev); kind == colourValue {
					for _, cs := range colSpecs {
						for _, is := range imgSpecs {
							if bg, known, _ := paintBg(pcol, true, cs, is); known && (!firstSet || bg != c.bg) {
								addAlt(bg)
							}
						}
					}
				}
			}
		}
		c.bgAlt = strings.Join(alts, "|")
	}
	c.sway.ground = ground

	c.root = n.Data == "fieldset" || c.own[pColumns] != ""
	clamps := c.own[pOldBox] != "" && strings.HasSuffix(c.own[pOrient], "l") && c.own[pLineClamp] != ""
	c.clamps = clamps && onlyText(n)
	c.less = c.own[pColumns] != "" || (clamps && !c.clamps)
	if c.ends = ([2][2]bool{}); c.collapses && (n.Data == "td" || n.Data == "th") {
		c.ends = endsOf(n)
	}
	c.highIn(parent, n)
	c.measure(n.Data, parent.kids != kidsFlow)
	c.strips(n.Data)
	c.indents(n.Data, p[pTextIndent])
	c.parentShiftX, c.shiftX = parent.shiftX, parent.shiftX
	c.hideSelfOffset = false
	c.rightOver = parent.rightOver
	c.around, c.out = &parent.box, &parent.pos
	c.known(n, parent, parent.kids != kidsFlow, floated, pulled)
	if n.Data == "body" && (wideMargin(n, "marginwidth") || wideMargin(n, "leftmargin")) {
		c.box, c.pos = nowhere, nowhere
	}
	clips := clipping(c.own[pOverflowX]) || clipping(c.own[pOverflowY]) || c.containsPaint() || c.trimmed()
	hide = c.pulledOut(n.Data, parent) || c.hides(clips, parent.inClip) || c.pushedOut(n.Data) || c.cutAway(n.Data)
	if !c.rightOver && parent.facing.cut && !c.outOfFlow() {
		pos := c.own[pPosition]
		shiftR := 0.0
		if pos == "relative" {
			if lv, st := c.px(pLeft, c.room); st == lenKnown {
				shiftR += lv
			}
		}
		if ml, st := c.px(pMarginLeft, c.room); st == lenKnown {
			shiftR += ml
		}
		if shiftR > 0 {
			if c.auto(pWidth) {
				if pos == "relative" && shiftR >= endRoom {
					c.rightOver = true
				}
			} else if w, st := c.px(pWidth, c.room); st == lenKnown && shiftR+w > c.room+endRoom {
				c.rightOver = true
			}
		}
	}
	c.shiftX = c.nextShiftX()
	c.spare = c.spareRoom(n.Data, parent)
	c.inClip = parent.inClip || clips
	c.corner = corner{!c.facing.lost, !c.facing.held, c.facing.page&leftToRight != 0}
	c.faces(n.Data)
	return c, hide
}

// resolveFloat turns inline-start and inline-end into left or right for the containing
// block's direction. When the direction is not known, pFloat stays opaqueValue so cutting
// boxes keep only text visible both ways.
func (c *computed) resolveFloat(dir direction) {
	switch c.own[pFloat] {
	case "inline-start":
		switch dir {
		case leftToRight:
			c.own[pFloat] = "left"
		case rightToLeft:
			c.own[pFloat] = "right"
		default:
			c.own[pFloat] = opaqueValue
		}
	case "inline-end":
		switch dir {
		case leftToRight:
			c.own[pFloat] = "right"
		case rightToLeft:
			c.own[pFloat] = "left"
		default:
			c.own[pFloat] = opaqueValue
		}
	}
}

// wideMargin is true when the attribute gives the page a margin of its own.
func wideMargin(n *html.Node, attr string) bool {
	v, ok := attrOf(n, attr)
	return ok && strings.Trim(v, " \t\n\f\r") != "0"
}

func clipping(v string) bool { return v != "" && v != "visible" }

// applyLogical resolves logical block/inline properties against the element's writing mode and direction.
func (c *computed) applyLogical(p *props) {
	if c.vertical {
		for pr := range firstInherited {
			if p[pr].log == 0 || !p[pr].set {
				continue
			}
			switch pr {
			case pDrawTop, pDrawRight, pDrawBottom, pDrawLeft:
				c.own[pr] = mayDraw
			default:
				c.own[pr] = opaqueValue
			}
		}
		return
	}
	swap := func(a, b prop) {
		if !p[a].sided() && !p[b].sided() && p[a].other == nil && p[b].other == nil {
			return
		}
		if c.facing.own == eitherWay {
			if p[a].log&(logInlineStart|logInlineEnd) != 0 {
				c.own[a] = opaqueValue
			}
			if p[b].log&(logInlineStart|logInlineEnd) != 0 {
				c.own[b] = opaqueValue
			}
			return
		}
		if c.facing.own != rightToLeft {
			return
		}
		plainA, startA := p[a].kinds()
		plainB, endB := p[b].kinds()
		if plainA.start {
			if !startA.set {
				startA = plainA
			}
			plainA = pval{}
		}
		ownA, ownB := c.own[a], c.own[b]
		if p[a].cleared(ownA) || p[b].cleared(ownB) {
			return
		}
		pick := func(plain, sided pval, hereSided bool, own string, thereSided bool, theirs string) string {
			v, won, other := plain, !hereSided, own
			if !plain.set || sided.set && !plain.over(sided) {
				v, won, other = sided, thereSided, theirs
			}
			switch {
			case !v.set:
				return ""
			case won:
				return other
			case v.v == "inherit":
				return opaqueValue
			case globalWords[v.v]:
				return ""
			}
			return v.v
		}
		c.own[a] = pick(plainA, endB, p[a].sided(), ownA, p[b].sided(), ownB)
		c.own[b] = pick(plainB, startA, p[b].sided(), ownB, p[a].sided(), ownA)
	}
	swap(pPadLeft, pPadRight)
	swap(pMarginLeft, pMarginRight)
	swap(pLineLeft, pLineRight)
	swap(pDrawLeft, pDrawRight)
}

// fontSize works out the font size of an element in px. by is how fast it moves with the
// window, and own is true when the element has a size of its own.
func fontSize(tag string, v pval, parent *computed) (px float64, unknown bool, by rates, own bool) {
	s := v.v
	if !v.set || s == "revert" || s == "revert-layer" || s == "revert-rule" {
		s = uaFontSize[tag]
	}
	switch s {
	case "", "inherit", "unset", "math":
		return parent.font, parent.fontUnknown, parent.fontBy, false
	case "initial":
		return 16, false, rates{}, true
	case opaqueValue:
		return 0, true, unknownMore, true
	case "smaller":
		return parent.font / 1.2, parent.fontUnknown, parent.fontBy.times(1/1.2, 1/1.2), true
	case "larger":
		return parent.font * 1.2, parent.fontUnknown, parent.fontBy.times(1.2, 1.2), true
	}
	if px, ok := fontSizeWords[s]; ok {
		return px, false, rates{}, true
	}
	moves := !parent.win.still() || parent.fontBy.unknown() || parent.remBy.unknown()
	size, ok := evalSlopes(s, lenCtx{parent.font, parent.font, parent.rem, parent.win}, moves)
	if !ok {
		return parent.font, parent.fontUnknown, parent.fontBy, false
	}
	// A size in em or percent depends on the parent's size, and is as unknown as that is.
	// A size in rem is as unknown as the size of the html element.
	other, _ := evalLength(s, lenCtx{parent.font + 1, parent.font + 1, parent.rem, parent.win})
	root, _ := evalLength(s, lenCtx{parent.font, parent.font, parent.rem + 1, parent.win})
	unknown = (other.v != size.v && parent.fontUnknown) || (root.v != size.v && parent.remUnknown)
	if moves {
		by = size.slope.follows(parent.fontBy, parent.fontBy, parent.remBy, true)
		if strings.Contains(s, "-") {
			by = by.or(rates{}) // it stops moving where it is 0
		}
	}
	return math.Max(0, size.v), unknown, by, true
}

// fieldFont reports whether p gives a form field a size that goes by its font, and no font size.
// Browsers do not let a field have the font size of what is around it.
func (p *props) fieldFont() bool {
	if v := p[pFontSize]; v.set && v.v != "revert" && v.v != "revert-layer" && v.v != "revert-rule" {
		return false
	}
	for _, pr := range [...]prop{pHeight, pMinHeight, pMaxHeight, pWidth, pMinWidth, pMaxWidth,
		pMarginTop, pMarginRight, pMarginBottom, pMarginLeft, pPadTop, pPadRight, pPadBottom, pPadLeft} {
		v := strings.ReplaceAll(p[pr].v, "rem", "")
		for _, unit := range [...]string{"em", "ex", "ch", "cap", "ic", "lh"} {
			if strings.Contains(v, unit) {
				return true
			}
		}
	}
	return false
}

// blockify works out how the box lays out what is in it, and makes a box of an element
// that stands in a flex box or a grid.
func (c *computed) blockify(tag string, parent *computed) {
	if old := c.own[pOldBox]; (old == oldBox || old == oldInline) && !c.oldColumn() { // it knows none of the names that a flex box got later
		c.own[pDisplay] = "flex"
		if old == oldInline {
			c.own[pDisplay] = "inline-flex"
		}
		for _, p := range []prop{pFlexDirection, pFlexWrap, pJustify, pAlignItems, pAlignContent} {
			c.own[p] = ""
		}
	}
	display := c.own[pDisplay]
	if display == "table-column" || display == "table-column-group" {
		switch c.own[pFloat] {
		case "left", "right", "inline-start", "inline-end":
			display = "block"
		default:
			switch {
			case parent.kids != kidsFlow, c.outOfFlow(), tag == "html":
				display = "block"
			case tag == "dialog" && c.own[pPosition] == "": // a browser places an open one
				display = "block"
			case tag == "button", tag == "fieldset", tag == "legend": // these are always a box
			default:
				c.asColumn = true
				display = "none" // a column of a table says how wide it is, and nothing in it is drawn
			}
		}
		c.own[pDisplay] = display
	}
	switch {
	case parent.kids == kidsFlow || tag == "br" || tag == "img" || display == "contents" || display == "none" || c.outOfFlow():
	case display == "table-cell" || display == "table-row" || display == "table-row-group" ||
		display == "table-header-group" || display == "table-footer-group" || display == "table-caption" ||
		display == "" && (tag == "td" || tag == "th" || tag == "tr"):
		c.own[pDisplay] = "block"
		if parent.kids == kidsRow {
			c.own[pDisplay] = "inline-block"
		}
		c.own[pFloat] = ""
	case display == "" || display == "inline" || display == "inline-block":
		if layoutOf(tag, display) == layoutInline || display == "inline-block" {
			c.own[pDisplay] = "block"
			if parent.kids == kidsRow {
				c.own[pDisplay] = "inline-block"
			}
		}
		c.own[pFloat] = ""
	default:
		if parent.kids == kidsStack {
			c.own[pDisplay] = strings.TrimPrefix(display, "inline-")
		}
		c.own[pFloat] = ""
	}
	switch {
	case c.flex() && !c.column():
		c.kids = kidsRow
	case c.flex() || c.grid():
		c.kids = kidsStack
	case display != "contents":
		c.kids = kidsFlow
	}
}

type lenState uint8

const (
	lenNone   lenState = iota // not set, or a word such as auto
	lenKnown                  // a length
	lenOpaque                 // a value that is not known here
)

// px reads a length. pct is what a percentage is a part of. One that cannot be below 0
// is 0 where math gives less.
func (c *computed) px(p prop, pct float64) (float64, lenState) {
	v, state := c.anyPx(p, pct)
	if noLess[p] {
		v = max(v, 0)
	}
	return v, state
}

// anyPx is px without that.
func (c *computed) anyPx(p prop, pct float64) (float64, lenState) {
	v := c.own[p]
	switch v {
	case "":
		return 0, lenNone
	case opaqueValue, opaqueMore:
		return 0, lenOpaque
	}
	l, ok := evalLength(v, lenCtx{c.font, pct, c.rem, c.win})
	if !ok {
		return 0, lenNone
	}
	if c.remUnknown {
		if other, _ := evalLength(v, lenCtx{c.font, pct, c.rem + 1, c.win}); other.v != l.v {
			return 0, lenOpaque
		}
	}
	return l.v, lenKnown
}

// movers has the lengths that say where a box or the text in it stands, the margins first.
var movers = [...]prop{pMarginTop, pMarginRight, pMarginBottom, pMarginLeft, pPadTop, pPadRight, pPadBottom, pPadLeft,
	pTop, pRight, pBottom, pLeft, pLeftRTL, pRightRTL, pTextIndent, pGapX, pGapY}

// findFar notes the lengths that move the box by more than farthest. A browser has a greatest
// length, and each has its own, so how far off such a length can be is not known: see
// computed.rateIn. The length itself stays what the style says, for all that asks how large it
// is. A size is no part of this, as a larger box only shows more of what is in it, and
// flow.settleFar looks at what stands after it.
func (c *computed) findFar(tag string) {
	c.far = [firstInherited]bool{}
	list := movers[:]
	if layoutOf(tag, c.own[pDisplay]) == layoutCell && !c.floats() && !c.outOfFlow() {
		list = list[4:] // a cell of a table has no margins
	}
	// Lines as high as a number can be take back a margin that is as far up, in every browser.
	back := max(c.lineTimes, c.linePx) >= mostNumber && c.own[pHeight] == "" && c.own[pMinHeight] == ""
	for _, p := range list {
		v, state := c.anyPx(p, max(c.wide, mailWidth))
		c.far[p] = state == lenKnown && math.Abs(v) > farthest && !(back && p == pMarginTop && v <= -mostNumber)
	}
}

// when is true for a value that is not known, and for a length that test is true for. A
// percentage is one of pct. Math with a percentage is also worked out for the width of the
// box around the element, and only for it when the window is in it too.
func (c *computed) when(p prop, test func(v float64) bool, pct float64) bool {
	s := c.own[p]
	math := mathPart(s)
	if math && asksWindow(s) {
		pct = c.room
	}
	// The length can be further from what it is here in a window between the ones a
	// message is read in.
	either := func(v float64) bool {
		if test(v) {
			return true
		}
		d := c.reach(p)
		return d > 0 && (test(v-d) || test(v+d))
	}
	v, state := c.px(p, pct)
	if state == lenOpaque || (state == lenKnown && either(v)) {
		return true
	}
	if !math || state != lenKnown {
		return false
	}
	v, state = c.px(p, c.room)
	return state == lenKnown && either(v)
}

// ratio reads an opacity or a zoom: a number, or a percentage of 1.
func ratio(v string, unset float64) float64 {
	switch v {
	case "", "normal":
		return unset
	}
	l, ok := evalLength(v, lenCtx{16, 1, 16, nil})
	if !ok {
		return 0
	}
	return l.v
}

// hides says whether the properties that are not inherited hide the element and all in it.
// clips is true when the element clips what overflows it, and inClip when one around it does.
func (c *computed) hides(clips, inClip bool) bool {
	return c.hidesCheck(clips, inClip, false)
}

func (c *computed) hidesCheck(clips, inClip, skipOffset bool) bool {
	own := &c.own
	if !skipOffset && (c.off || (c.kept && c.leaves(clips))) {
		return true
	}
	if v := own[pDisplay]; v == "none" || v == opaqueValue {
		return true
	}
	if v := own[pContentVisibility]; v == "hidden" || v == opaqueValue {
		return true
	}
	if v := own[pBlend]; v != "" && v != "normal" {
		return true
	}
	if v := own[pMask]; v != "" && v != "none" {
		return true
	}
	if c.opacity() < minAlpha || ratio(own[pZoom], 1) < minAlpha || filterHides(own[pFilter]) {
		return true
	}

	tiny := func(p prop) bool {
		return c.when(p, func(v float64) bool { return v <= tinyPx }, mailWidth)
	}
	flat := tiny(pHeight) || tiny(pMaxHeight)
	if _, height := c.px(pHeight, 0); height == lenNone && c.containsSize() {
		flat = true // the box is as high as if it were empty
	}
	narrow := func(p prop) bool {
		if !tiny(p) {
			return false
		}
		if v, off, ok := c.real(p); !ok || !mathPart(own[p]) || max(v-off, c.least()) < endRoom {
			return true
		}
		c.kept = true
		return false
	}
	if c.own[pShape] != "" && c.heightBy.unknown() && c.cuts() && c.hard(pOverflowY) {
		return true // it is not known how much of it is shown
	}
	if clips && (flat || narrow(pWidth) || narrow(pMaxWidth) || c.lineTiny) {
		return true
	}
	// A box with no height shows its text only where nothing around it clips.
	if flat && inClip {
		return true
	}

	pos := own[pPosition]
	out := pos == "absolute" || pos == "fixed" || pos == opaqueValue
	if !skipOffset && (out || pos == "relative") {
		for _, p := range []prop{pLeft, pTop, pRight, pBottom} {
			far := c.movesOff(p, clips, inClip)
			if far && (!c.placed || p == pTop || p == pBottom || c.cutOff(p)) {
				return true
			}
			c.kept = c.kept || far
		}
		if o, ok := c.mirrored(); ok && (o.movesOff(pLeft, clips, inClip) || o.movesOff(pRight, clips, inClip)) {
			return true
		}
	}

	// Extreme line-height pushes text far down even without a clipping box.
	if !c.lineTiny && (c.linePx-c.win.dip(c.linePxBy) >= farAfter || c.lineTimes*c.font >= farAfter) {
		return true
	}
	// An indent of -100% is as far off as one of -100px. One of 100% is off only when the
	// box clips it, while an extreme percentage pushes text off-screen even without clipping.
	if c.when(pTextIndent, func(v float64) bool { return v <= farBefore }, 100) {
		return true
	}
	if c.when(pTextIndent, func(v float64) bool { return v >= farAfter }, mailWidth) {
		return true
	}
	if v, state := c.px(pTextIndent, farAfter); state == lenKnown && v+c.reach(pTextIndent) >= farAfter && (clips || inClip) {
		return true
	}
	if c.far[pTextIndent] && !out && !c.floats() { // a part of a width that is far more than a small one
		return true
	}
	for _, p := range []prop{pMarginLeft, pMarginTop} {
		if c.when(p, func(v float64) bool { return v <= farMargin || v >= farAfter }, mailWidth) {
			if !c.placed {
				return true
			}
			if v, off, ok := c.real(p); p == pMarginTop && (!ok || !mathPart(own[p]) || v-off < -startRoom || v+off >= farAfter) {
				return true
			}
			c.kept = true
		}
	}
	if !c.placed && own[pLeft] == "" && own[pRight] == "" &&
		(own[pTransform] == "" || own[pTransform] == "none") &&
		(own[pTranslate] == "" || own[pTranslate] == "none") &&
		!mathPart(own[pMarginLeft]) && !asksWindow(own[pMarginLeft]) {
		baseX := c.parentShiftX
		if w, ok := c.size(pWidth); ok {
			if c.when(pMarginLeft, func(v float64) bool { return v+baseX <= farBefore || (w > 0 && v+w+baseX <= 0) }, mailWidth) {
				return true
			}
		} else if !inClip && c.when(pMarginLeft, func(v float64) bool { return v+baseX <= farBefore }, mailWidth) {
			return true
		}
	}
	if c.when(pPadTop, func(v float64) bool { return v >= farAfter }, mailWidth) {
		return true
	}
	if (c.opaque(pPadLeft) || c.far[pPadLeft] && out) && (clips || inClip) {
		return true
	}
	if v := own[pOffsetPath]; v != "" && v != "none" {
		return true // it is not known where on the path the box is drawn
	}
	if skipOffset && c.plainMove() && !c.drawn.turned {
		return false
	}
	return c.transformHides() || c.turnedAway()
}

// cutAway is true for an element whose clip-path or clip shows nothing of it, as far as that is
// known without its place: see computed.trims for the rest.
func (c *computed) cutAway(tag string) bool {
	path, rect := c.own[pClipPath], c.own[pClip]
	if pos := c.own[pPosition]; pos != "absolute" && pos != "fixed" && pos != opaqueValue {
		rect = "" // clip is only for a box out of the flow
	}
	if pictures[tag] {
		return clipPathHides(path) || clipRectHides(rect)
	}
	return path == opaqueValue || globalWords[path] || rect == opaqueValue
}

// pushedOut is true for a box whose padding and borders move its text so far away that
// nobody scrolls to it.
func (c *computed) pushedOut(tag string) bool {
	near := pPadLeft
	if c.rtl {
		near = pPadRight
	}
	return c.boxed(tag) && (c.pad(near) >= farthest || c.pad(pPadTop) >= farthest)
}

// filterHides reads a filter. A filter that can blank text counts as hiding it.
func filterHides(v string) bool {
	switch v {
	case "", "none":
		return false
	case opaqueValue:
		return true
	}
	if at := strings.Index(v, "opacity="); at >= 0 { // the old alpha(opacity=0)
		end := at + len("opacity=")
		for end < len(v) && ((v[end] >= '0' && v[end] <= '9') || v[end] == '.') {
			end++
		}
		n, ok := readNumber(v[at+len("opacity=") : end])
		return !ok || n < minAlpha*100
	}
	if strings.HasPrefix(v, "progid:") {
		return false
	}
	list, ok := funcList(v)
	if !ok {
		return true
	}
	for _, f := range list {
		amount := ratio(cssTrim(f.args), 1)
		switch f.name {
		case "opacity":
			if amount < minAlpha {
				return true
			}
		case "brightness", "contrast":
			if amount < 0.5 || amount > 1.5 {
				return true
			}
		case "invert":
			if amount > 0.2 {
				return true
			}
		case "blur":
			if l, ok := evalLength(cssTrim(f.args), lenCtx{16, 16, 16, nil}); cssTrim(f.args) != "" && (!ok || l.v > 1) {
				return true
			}
		case "url", "alpha":
			return true
		}
	}
	return false
}

// clipRectHides reads the old clip: rect(top right bottom left).
func clipRectHides(v string) bool {
	if v == opaqueValue {
		return true
	}
	list, ok := funcList(v)
	if !ok || len(list) != 1 || list[0].name != "rect" {
		return false
	}
	side := cssWords(list[0].args, ",")
	if len(side) != 4 {
		return false
	}
	var px [4]float64
	var known [4]bool
	for i, s := range side {
		l, ok := evalLength(s, lenCtx{16, 100, 16, nil})
		px[i], known[i] = l.v, ok
	}
	return (known[0] && known[2] && px[2]-px[0] <= 1) || (known[1] && known[3] && px[1]-px[3] <= 1)
}

// clipPathHides reads a clip-path. A shape this package cannot work out counts as hiding.
func clipPathHides(v string) bool {
	switch v {
	case "", "none":
		return false
	case opaqueValue:
		return true
	}
	for _, w := range cssWords(v, "") {
		if boxWords[w] {
			continue
		}
		list, ok := funcList(w)
		if !ok || len(list) != 1 {
			return true
		}
		if shapeHides(list[0]) {
			return true
		}
	}
	return false
}

func shapeHides(f cssFunc) bool {
	var nums []float64
	for _, a := range cssWords(f.args, ",") {
		if a == "round" || a == "at" {
			break
		}
		if l, ok := evalLength(a, lenCtx{16, 100, 16, nil}); ok {
			nums = append(nums, l.v)
		} else if f.name != "polygon" || (a != "nonzero" && a != "evenodd") {
			nums = append(nums, math.NaN())
		}
	}
	known := func(v ...float64) bool {
		for _, x := range v {
			if math.IsNaN(x) {
				return false
			}
		}
		return true
	}
	switch f.name {
	case "inset":
		if len(nums) < 1 || len(nums) > 4 || !known(nums...) {
			return len(nums) > 0
		}
		// The sides are top, right, bottom and left. A missing side copies its opposite.
		side := [4]float64{nums[0], nums[0], nums[0], nums[0]}
		if len(nums) > 1 {
			side[1], side[3] = nums[1], nums[1]
		}
		if len(nums) > 2 {
			side[2] = nums[2]
		}
		if len(nums) > 3 {
			side[3] = nums[3]
		}
		return side[0]+side[2] >= 100 || side[1]+side[3] >= 100
	case "circle":
		return len(nums) > 0 && nums[0] <= 1
	case "ellipse":
		return len(nums) > 1 && (nums[0] <= 1 || nums[1] <= 1)
	case "rect":
		return len(nums) == 4 && ((known(nums[0], nums[2]) && nums[2]-nums[0] <= 1) || (known(nums[1], nums[3]) && nums[1]-nums[3] <= 1))
	case "xywh":
		return len(nums) == 4 && (nums[2] <= 1 || nums[3] <= 1)
	case "polygon":
		if len(nums) < 6 || len(nums)%2 != 0 || !known(nums...) {
			return true
		}
		area := 0.0
		for i := 0; i < len(nums); i += 2 {
			j := (i + 2) % len(nums)
			area += nums[i]*nums[j+1] - nums[j]*nums[i+1]
		}
		return math.Abs(area)/2 < 1
	}
	return true // path() and url() are not worked out
}

// drawn is where a transform draws a box: how many px further to the right and further down,
// how many times wider and higher, and whether it is turned. A move by a part of the box is
// not worked out, and nor is one after a turn.
type drawn struct {
	by, times [2]float64
	turned    bool
	bigTurn   bool // non-trivial turn (>= 5deg, not a full 360deg turn) or turn paired with a large move
	pctUnsure bool // a percent translate could not be resolved against the box's own size
	pctX      float64
	hasPctX   bool
}

func (d *drawn) move(axis int, by float64) {
	if !d.turned {
		d.by[axis] = limited(d.by[axis] + by*d.times[axis])
	}
}

// nearer moves the box towards who sees it from as far away as eye, which draws it larger. It
// is false for a box that is not in front of them. An eye of 0 is no perspective at all.
func (c *computed) nearer(eye float64, by string) bool {
	l, ok := evalLength(by, lenCtx{c.font, 0, c.rem, c.win})
	if !ok || eye == 0 {
		return true
	}
	if l.v >= eye {
		return false
	}
	for i := range c.drawn.times {
		c.drawn.times[i] = limited(c.drawn.times[i] * eye / (eye - l.v))
	}
	return true
}

// plainMove is true for a box that a browser draws exactly where drawn says: it only moves,
// by lengths that need no working out. For any other value a browser may use another one, or
// none when it is not valid.
func (c *computed) plainMove() bool {
	if c.own[pOdd] != "" || (c.own[pScale] != "" && c.own[pScale] != "none") || (c.own[pRotate] != "" && c.own[pRotate] != "none") {
		return false // offset-path and non-none rotate are among the odd ones
	}
	if v := c.own[pTranslate]; v != "" && v != "none" && !c.plainLengths(cssWords(v, ""), 3) {
		return false
	}
	for _, p := range []prop{pTransform, pTransformMoz} {
		if v := c.own[p]; v != "" && v != "none" && !plainFuncs(v, c.plainStep) {
			return false
		}
	}
	return true
}

// plainStep is true for a function of a transform that only moves a box, by such lengths.
func (c *computed) plainStep(f cssFunc) bool {
	most, known := plainMoves[f.name]
	args := splitTop(f.args, isComma)
	return known && strings.Count(f.args, ",") == len(args)-1 && (most < 3 || len(args) == 3) && c.plainLengths(args, most)
}

// plainMoves are the functions of a transform that only move, and how many lengths they take.
var plainMoves = map[string]int{"translate": 2, "translatex": 1, "translatey": 1, "translate3d": 3}

// plainLengths is true for one to most lengths, each a number with a unit or 0. A third one
// is 0: a move towards the viewer draws a box larger in some.
func (c *computed) plainLengths(list []string, most int) bool {
	for i, v := range list {
		v = cssTrim(v)
		l, ok := evalLength(v, lenCtx{16, 100, 16, nil})
		switch unit := strings.TrimLeft(v, "+-.0123456789"); {
		case !ok || i >= most:
			return false
		case l.v == 0 && unit == "":
		case i == 2:
			return false
		case unit == "em" && c.fontUnknown, unit == "rem" && c.remUnknown, !plainUnits[unit]:
			return false
		}
	}
	return len(list) > 0
}

var plainUnits = words("px pt pc in cm mm q em rem %")

// transformHides reads transform, scale and translate. When mail apps do not agree on the
// transform, one that hides the box is enough.
func (c *computed) transformHides() bool {
	hides := c.transformedAway(c.own[pTransform])
	c.drawnMoz = c.drawn
	if v := c.own[pTransformMoz]; !hides && v != c.own[pTransform] {
		hides = c.transformedAway(v)
		c.drawn, c.drawnMoz = c.drawnMoz, c.drawn
	}
	if !hides {
		hides = c.originHides()
	}
	return hides
}

// originHides checks whether a standard or vendor-prefixed transform-origin shifts a scaled
// box off-screen (or past the clipping edges). Pure translations do not depend on the origin.
func (c *computed) originHides() bool {
	c.hasOriginAlt = false
	sx, sy := c.drawn.times[0], c.drawn.times[1]
	scaled := sx != 1 || sy != 1
	if !scaled && !c.drawn.turned {
		return false
	}
	oxStd, oyStd := c.own[pOriginX], c.own[pOriginY]
	oxAlt, oyAlt := c.own[pOriginXAlt], c.own[pOriginYAlt]
	if oxStd == "" && oyStd == "" && oxAlt == "" && oyAlt == "" {
		// Even with the default center origin (50% 50%), an extreme scale pushes a box far off-screen.
		if !c.drawn.turned && max(math.Abs(sx), math.Abs(sy)) >= 5 {
			if max(math.Abs(sx), math.Abs(sy)) >= 20 {
				return true
			}
			if ox := c.wide * 0.5; math.Abs(ox*(1-sx)) >= -farMargin || (sx >= 5 && c.wide >= 50) {
				return true
			}
			if c.minH > 0 && c.minH == c.maxH && sy >= 5 && c.minH*0.5*(sy-1) >= -farMargin {
				return true
			}
		}
		return false
	}
	if oxStd == opaqueValue || oyStd == opaqueValue || oxAlt == opaqueValue || oyAlt == opaqueValue {
		return true
	}
	shift := func(oxStr, oyStr string) (dx, dy float64, off bool) {
		if oxStr == "" {
			oxStr = "50%"
		}
		if oyStr == "" {
			oyStr = "50%"
		}
		ox := c.wide * 0.5
		if l, ok := evalLength(oxStr, lenCtx{c.font, c.wide, c.rem, c.win}); ok {
			ox = l.v
		}
		oy := 0.0
		if l, ok := evalLength(oyStr, lenCtx{c.font, max(c.minH, 0), c.rem, c.win}); ok && !l.pct {
			oy = l.v
		}
		if !c.drawn.turned {
			dx = limited(ox * (1 - sx))
			dy = limited(oy * (1 - sy))
			if dx <= farMargin || dx >= farAfter || dy <= farMargin || dy >= farAfter {
				return dx, dy, true
			}
		}
		return dx, dy, false
	}
	if oxStd != "" || oyStd != "" {
		dx, dy, off := shift(oxStd, oyStd)
		if off {
			return true
		}
		c.drawn.by[0] = limited(c.drawn.by[0] + dx)
		c.drawn.by[1] = limited(c.drawn.by[1] + dy)
	}
	if oxAlt != "" || oyAlt != "" {
		ax, ay := oxAlt, oyAlt
		if ax == "" {
			ax = oxStd
		}
		if ay == "" {
			ay = oyStd
		}
		dx, dy, off := shift(ax, ay)
		if off {
			return true
		}
		alt := c.drawn
		if oxStd != "" || oyStd != "" {
			sdx, sdy, _ := shift(oxStd, oyStd)
			alt.by[0] = limited(alt.by[0] - sdx + dx)
			alt.by[1] = limited(alt.by[1] - sdy + dy)
		} else {
			alt.by[0] = limited(alt.by[0] + dx)
			alt.by[1] = limited(alt.by[1] + dy)
		}
		c.drawnAlt, c.hasOriginAlt = alt, alt != c.drawn
	}
	return false
}

// transformedAway is true when a box with this transform is not seen. It sets c.drawn.
func (c *computed) transformedAway(transform string) bool {
	c.drawn = drawn{times: [2]float64{1, 1}}
	ownW, hasOwnW := c.px(pWidth, c.room)
	if hasOwnW == lenKnown && c.own[pBoxSizing] != "border-box" {
		ownW += c.pad(pPadLeft) + c.pad(pPadRight)
	}
	ownH, hasOwnH := c.size(pHeight)
	if hasOwnH && c.own[pBoxSizing] != "border-box" {
		ownH += c.pad(pPadTop) + c.pad(pPadBottom)
	}
	baseX := c.parentShiftX
	if ml, ok := c.size(pMarginLeft); ok && ml > 0 {
		baseX += ml
	}
	if pos := c.own[pPosition]; pos == "relative" || pos == "absolute" {
		if lv, ok := c.size(pLeft); ok {
			baseX += lv
		} else if rv, ok := c.size(pRight); ok {
			baseX -= rv
		}
	}
	far := func(args []string, axis int) bool {
		for i, a := range args {
			if i > 1 {
				break // a move towards or away from the viewer
			}
			for _, pct := range []float64{mailWidth, c.wide} {
				l, ok := evalLength(a, lenCtx{c.font, pct, c.rem, c.win})
				d := c.win.dip(c.rateOf(a, c.wideBy, true, false))
				if ok && !l.pct {
					c.drawn.move(axis+i, l.v)
					if c.drawn.turned && math.Abs(l.v) > edgeRoom {
						c.drawn.bigTurn = true
					}
				} else if ok && l.pct && l.v != 0 && pct == mailWidth {
					switch axis + i {
					case 0:
						if hasOwnW == lenKnown && !c.wideBy.unknown() {
							resolved, _ := evalLength(a, lenCtx{c.font, ownW, c.rem, c.win})
							c.drawn.move(0, resolved.v)
						} else if pl, _ := evalLength(a, lenCtx{c.font, 100, c.rem, c.win}); pl.v != 0 {
							c.drawn.pctX, c.drawn.hasPctX = pl.v, true
							c.drawn.pctUnsure = true
						}
					case 1:
						if hasOwnH && !c.heightBy.unknown() {
							resolved, _ := evalLength(a, lenCtx{c.font, ownH, c.rem, c.win})
							c.drawn.move(1, resolved.v)
						} else if !c.outOfFlow() {
							c.drawn.pctUnsure = true
						}
					}
				}
				if ok && (l.v-d <= farMargin || l.v+d >= farAfter) {
					return true
				}
				if ok && !l.pct && axis+i == 0 && !c.drawn.turned && l.v < 0 {
					net := baseX + c.drawn.by[0]
					if net-d <= farBefore || (hasOwnW == lenKnown && ownW > 0 && net+ownW+d <= 0) {
						return true
					}
				}
				if !l.pct || !strings.Contains(a, "(") {
					break
				}
			}
		}
		return false
	}
	small := func(args []string, axis int) bool {
		if len(args) == 1 && axis == 0 { // it is for both
			args = append(args, args[0])
		}
		for i, a := range args {
			if i > 1 {
				break
			}
			l, ok := evalLength(a, lenCtx{16, 1, 16, nil})
			if ok && math.Abs(l.v) < minScale {
				return true
			}
			if ok {
				c.drawn.times[axis+i] = limited(c.drawn.times[axis+i] * l.v)
			}
		}
		return false
	}
	switch v := c.own[pTranslate]; {
	case v == opaqueValue:
		return true
	case v != "" && v != "none" && far(cssWords(v, ""), 0):
		return true
	}
	// Track cumulative 3D rotation via a 3x3 matrix so combined turns like
	// rotateY(45deg) rotateY(45deg) and rotate property vectors are caught as edge-on.
	rot := rot3Identity()
	hasRot := false
	isFullTurn := func(deg float64) bool {
		rem := math.Mod(deg, 360)
		return math.Abs(rem) < 0.01 || math.Abs(math.Abs(rem)-360) < 0.01
	}
	isSmallTurn := func(deg float64) bool {
		rem := math.Abs(math.Mod(deg, 360))
		return rem < 5 || rem > 355
	}
	applyRot := func(rx, ry, rz, deg float64) bool {
		if isFullTurn(deg) {
			return false
		}
		c.drawn.turned = true
		if !isSmallTurn(deg) {
			c.drawn.bigTurn = true
		}
		hasRot = true
		rot = rot3Mul(rot, rot3AxisAngle(rx, ry, rz, deg*math.Pi/180))
		nz := rot[2][2]
		if math.Abs(nz) < minScale {
			return true
		}
		if nz < 0 && c.own[pBackface] == "hidden" {
			return true
		}
		return false
	}
	switch v := c.own[pRotate]; {
	case v == opaqueValue:
		return true
	case v != "" && v != "none":
		rx, ry, rz, deg, ok := parseRotate(cssWords(v, ""))
		if !ok {
			return true
		}
		if applyRot(rx, ry, rz, deg) {
			return true
		}
	}
	switch v := c.own[pScale]; {
	case v == opaqueValue:
		return true
	case v != "" && v != "none" && small(cssWords(v, ""), 0):
		return true
	}
	large := func(times ...float64) bool {
		return slices.ContainsFunc(times, func(v float64) bool { return math.Abs(v) >= endScale })
	}
	switch transform {
	case "", "none":
		return large(c.drawn.times[:]...)
	case opaqueValue:
		return true
	}
	list, ok := funcList(transform)
	if !ok {
		return true
	}
	edgeOn := func(a string) bool {
		deg, ok := angle(cssTrim(a))
		return ok && math.Abs(math.Cos(deg*math.Pi/180)) < minScale
	}
	// The back of a box that is turned round shows nothing when only the front is drawn.
	back := func(a string) bool {
		deg, ok := angle(cssTrim(a))
		return ok && math.Cos(deg*math.Pi/180) < 0 && c.own[pBackface] == "hidden"
	}
	eye := 0.0 // how far away the box is seen from, as perspective() before it has it
	for _, f := range list {
		args := f.list()
		if strings.HasPrefix(f.name, "skew") {
			c.drawn.turned = c.drawn.turned || slices.ContainsFunc(args, func(a string) bool {
				deg, ok := angle(cssTrim(a))
				return ok && !isFullTurn(deg)
			})
			c.drawn.bigTurn = c.drawn.bigTurn || slices.ContainsFunc(args, func(a string) bool {
				deg, ok := angle(cssTrim(a))
				return ok && !isSmallTurn(deg)
			})
		}
		switch f.name {
		case "scale", "scale3d":
			if small(args, 0) {
				return true
			}
		case "scalex":
			if len(args) == 1 && small([]string{args[0], "1"}, 0) {
				return true
			}
		case "scaley":
			if small(args[:min(1, len(args))], 1) {
				return true
			}
		case "translate", "translate3d":
			if far(args, 0) {
				return true
			}
			if len(args) == 3 && !c.nearer(eye, args[2]) {
				return true
			}
		case "translatez":
			if len(args) == 1 && !c.nearer(eye, args[0]) {
				return true
			}
		case "perspective":
			if len(args) == 1 {
				if l, ok := evalLength(args[0], lenCtx{c.font, 0, c.rem, c.win}); ok {
					eye = max(l.v, 1)
				}
			}
		case "translatex", "translatey":
			if far(args[:min(1, len(args))], int(f.name[len(f.name)-1]-'x')) {
				return true
			}
		case "rotate", "rotatez":
			if len(args) == 1 {
				if deg, ok := angle(cssTrim(args[0])); ok && applyRot(0, 0, 1, deg) {
					return true
				}
			}
		case "rotatex":
			if len(args) == 1 {
				if edgeOn(args[0]) || back(args[0]) {
					return true
				}
				if deg, ok := angle(cssTrim(args[0])); ok && applyRot(1, 0, 0, deg) {
					return true
				}
			}
		case "rotatey":
			if len(args) == 1 {
				if edgeOn(args[0]) || back(args[0]) {
					return true
				}
				if deg, ok := angle(cssTrim(args[0])); ok && applyRot(0, 1, 0, deg) {
					return true
				}
			}
		case "skew", "skewx", "skewy":
			for _, a := range args {
				if edgeOn(a) {
					return true
				}
			}
		case "rotate3d":
			if len(args) == 4 {
				rx, ok1 := cssNumber(cssTrim(args[0]))
				ry, ok2 := cssNumber(cssTrim(args[1]))
				rz, ok3 := cssNumber(cssTrim(args[2]))
				deg, ok4 := angle(cssTrim(args[3]))
				if cssTrim(args[2]) == "0" && (edgeOn(args[3]) || back(args[3])) {
					return true
				}
				if ok1 && ok2 && ok3 && ok4 && applyRot(rx, ry, rz, deg) {
					return true
				}
			}
		case "matrix", "matrix3d":
			var m []float64
			for _, a := range args {
				n, ok := cssNumber(a)
				if !ok || math.Abs(n) == mostNumber {
					return true
				}
				m = append(m, n)
			}
			// a, b, c and d scale and turn the box. x and y move it.
			at := [6]int{0, 1, 2, 3, 4, 5}
			if f.name == "matrix3d" {
				at = [6]int{0, 1, 4, 5, 12, 13}
			}
			if (f.name == "matrix" && len(m) != 6) || (f.name == "matrix3d" && len(m) != 16) {
				return true
			}
			det := m[at[0]]*m[at[3]] - m[at[1]]*m[at[2]]
			if math.Abs(det) < minScale*minScale || large(m[at[0]], m[at[1]], m[at[2]], m[at[3]]) {
				return true
			}
			for _, move := range []float64{m[at[4]], m[at[5]]} {
				if move <= farMargin || move >= farAfter {
					return true
				}
			}
			if m[at[4]] < 0 && baseX+c.drawn.by[0]+m[at[4]] <= farBefore {
				return true
			}
			for i, scale := range []float64{m[at[0]], m[at[3]]} {
				c.drawn.move(i, m[at[4+i]])
				c.drawn.times[i] = limited(c.drawn.times[i] * scale)
			}
			c.drawn.turned = c.drawn.turned || m[at[1]] != 0 || m[at[2]] != 0
			c.drawn.bigTurn = c.drawn.bigTurn || math.Abs(m[at[1]]) >= 0.08 || math.Abs(m[at[2]]) >= 0.08
		}
	}
	if hasRot && math.Abs(rot[2][2]) < minScale {
		return true
	}
	return large(c.drawn.times[:]...)
}

type rot3 [3][3]float64

func rot3Identity() rot3 { return rot3{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}} }

func rot3Mul(a, b rot3) rot3 {
	var out rot3
	for i := range 3 {
		for j := range 3 {
			out[i][j] = a[i][0]*b[0][j] + a[i][1]*b[1][j] + a[i][2]*b[2][j]
		}
	}
	return out
}

func rot3AxisAngle(x, y, z, rad float64) rot3 {
	norm := math.Sqrt(x*x + y*y + z*z)
	if norm == 0 {
		return rot3Identity()
	}
	x, y, z = x/norm, y/norm, z/norm
	c, s := math.Cos(rad), math.Sin(rad)
	t := 1 - c
	return rot3{
		{t*x*x + c, t*x*y - s*z, t*x*z + s*y},
		{t*x*y + s*z, t*y*y + c, t*y*z - s*x},
		{t*x*z - s*y, t*y*z + s*x, t*z*z + c},
	}
}

func isAngleToken(s string) bool {
	if s == "" {
		return false
	}
	for _, suf := range []string{"deg", "grad", "rad", "turn"} {
		if num, ok := strings.CutSuffix(s, suf); ok {
			_, ok = cssNumber(num)
			return ok
		}
	}
	if strings.Trim(s, "+-.0") == "" {
		return true
	}
	if strings.HasPrefix(s, "calc(") {
		_, ok := angle(s)
		return ok
	}
	return false
}

// parseRotate parses the CSS rotate property tokens into (x, y, z, deg, ok).
func parseRotate(f []string) (rx, ry, rz, deg float64, ok bool) {
	switch len(f) {
	case 1:
		if f[0] == "none" {
			return 0, 0, 1, 0, true
		}
		if !isAngleToken(f[0]) {
			return 0, 0, 0, 0, false
		}
		deg, ok = angle(f[0])
		return 0, 0, 1, deg, ok
	case 2:
		axis, ang := f[0], f[1]
		if axis != "x" && axis != "y" && axis != "z" {
			axis, ang = f[1], f[0]
		}
		if !isAngleToken(ang) {
			return 0, 0, 0, 0, false
		}
		deg, ok = angle(ang)
		if !ok {
			return 0, 0, 0, 0, false
		}
		switch axis {
		case "x":
			return 1, 0, 0, deg, true
		case "y":
			return 0, 1, 0, deg, true
		case "z":
			return 0, 0, 1, deg, true
		}
	case 4:
		ang := f[3]
		xs := f[:3]
		if !isAngleToken(ang) && isAngleToken(f[0]) {
			ang = f[0]
			xs = f[1:]
		}
		if !isAngleToken(ang) {
			return 0, 0, 0, 0, false
		}
		deg, ok = angle(ang)
		if !ok {
			return 0, 0, 0, 0, false
		}
		var axis [3]float64
		for i, x := range xs {
			if !isShare(x) || strings.Contains(x, "%") {
				return 0, 0, 0, 0, false
			}
			l, _ := evalLength(x, lenCtx{16, 1, 16, nil})
			axis[i] = l.v
		}
		return axis[0], axis[1], axis[2], deg, true
	}
	return 0, 0, 0, 0, false
}

func validRotate(f []string) bool {
	_, _, _, _, ok := parseRotate(f)
	return ok
}

// nextShiftX returns the plain horizontal offset passed down to child elements.
func (c *computed) nextShiftX() float64 {
	x := c.parentShiftX
	if ml, ok := c.size(pMarginLeft); ok {
		x += ml
	}
	if pos := c.own[pPosition]; pos == "relative" || pos == "absolute" {
		if lv, ok := c.size(pLeft); ok {
			x += lv
		} else if rv, ok := c.size(pRight); ok {
			x -= rv
		}
	}
	if !c.drawn.turned {
		x += c.drawn.by[0]
	}
	return x
}

// zeroSized reports whether an element is explicitly sized to 0 width or 0 height.
func (c *computed) zeroSized() bool {
	if w, ok := c.size(pWidth); ok && w <= 0 {
		return true
	}
	if h, ok := c.size(pHeight); ok && h <= 0 {
		return true
	}
	return false
}

// oldBox is the value of pOldBox for the kind of flex box that line-clamp works in.
const oldBox = "box"

// oldInline is the same for one that stands in a line.
const oldInline = "inline-box"

// oldMixed is the same for one of the two with a text, or something in a line, in it. All
// that is next to each other in a line there makes one part, so it is not read as a row.
const oldMixed = "mixed-box"

// onlyBlocks is true when each thing in n surely starts a line of its own.
func (w *walker) onlyBlocks(n *html.Node) bool {
	for ch := range n.ChildNodes() {
		switch ch.Type {
		case html.TextNode:
			if strings.Trim(ch.Data, cssSpaces) != "" {
				return false
			}
		case html.ElementNode:
			if kind := layoutOf(ch.Data, ""); ch.Namespace != "" || kind != layoutBlock && kind != layoutPara || !w.m.pay(1) {
				return false
			}
			f, shows := w.match(ch), func(d decl) bool { return d.p == pDisplay || d.p == pOldBox || d.p == pOdd }
			if w.m.spent || slices.ContainsFunc(f.inline, shows) ||
				slices.ContainsFunc(f.rules, func(m matchedRule) bool { return slices.ContainsFunc(m.r.decls, shows) }) {
				return false
			}
		}
	}
	return true
}

// oldColumn is true for such a flex box that puts what is in it below each other.
func (c *computed) oldColumn() bool {
	return strings.HasPrefix(c.own[pOrient], "vertical") || c.own[pOrient] == "block-axis" || c.own[pOrient] == opaqueValue
}

// onlyText is true for a short element with nothing in it but text and line breaks, so that
// all its lines have the same height.
func onlyText(n *html.Node) bool {
	left := 64
	for ch := range n.ChildNodes() {
		if left--; left < 0 || ch.Type == html.ElementNode && ch.Data != "br" {
			return false
		}
	}
	return true
}

// severalColumns is the value of pColumns and pGridColumns when boxes or lines can stand
// beside each other in columns.
const severalColumns = "several"

func (c *computed) isListItem(tag string) bool {
	return layoutOf(tag, c.own[pDisplay]) == layoutItem
}

func (c *computed) hasListMarker(tag string) bool {
	return c.isListItem(tag) && c.listType != "none"
}

// insideMarker returns the conservative width of a list-style-position: inside marker at
// the start of a list item's first line. unsure is true when the marker width cannot be
// bounded safely (var(), @counter-style, long or unmeasurable string markers, or unknown
// counter styles).
func (c *computed) insideMarker(tag string) (w float64, by rates, unsure bool) {
	if !c.hasListMarker(tag) || c.listPos == listPosOutside {
		return 0, rates{}, false
	}
	if c.listPos == listPosUnsure {
		return 0, rates{}, true
	}
	if c.sheet != nil && c.sheet.counterStyle {
		return 0, rates{}, true
	}
	lt := c.listType
	if lt == "" || listBulletWords[lt] {
		return 1.4 * c.font, c.fontBy.times(1.4, 1.4), false
	}
	if listDecimalWords[lt] {
		digits := intChars(c.listNum)
		if lt == "decimal-leading-zero" && digits < 2 {
			digits = 2
		}
		em := float64(digits)*0.75 + 0.95
		return em * c.font, c.fontBy.times(em, em), false
	}
	if listAlphaWords[lt] {
		n := max(1, c.listNum)
		letters := 0
		for n > 0 {
			letters++
			n = (n - 1) / 26
		}
		em := float64(letters)*0.95 + 0.95
		return em * c.font, c.fontBy.times(em, em), false
	}
	if listRomanWords[lt] {
		n := c.listNum
		if n <= 0 || n > 3999 {
			return 0, rates{}, true
		}
		chars := max(3, intChars(n)*2+2)
		em := float64(chars)*0.9 + 0.9
		return em * c.font, c.fontBy.times(em, em), false
	}
	if s, ok := strings.CutPrefix(lt, "str:"); ok {
		if s == "" {
			return 0, rates{}, false
		}
		if utf8.RuneCountInString(s) > 4 {
			return 0, rates{}, true
		}
		caps := c.sheet != nil && c.sheet.capitals
		em := 0.0
		for _, r := range s {
			m, good := widest(r, caps)
			if !good {
				return 0, rates{}, true
			}
			em += m
		}
		return em * c.font, c.fontBy.times(em, em), false
	}
	return 0, rates{}, true
}

func intChars(n int) int {
	chars := 1
	if n < 0 {
		chars++
		u := uint64(-(n + 1)) + 1
		for u >= 10 {
			chars++
			u /= 10
		}
		return chars
	}
	for n >= 10 {
		chars++
		n /= 10
	}
	return chars
}

func parseListInt(s string) (int, error) {
	s = strings.TrimLeft(s, " \t\n\f\r")
	end := 0
	if end < len(s) && (s[end] == '+' || s[end] == '-') {
		end++
	}
	start := end
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == start {
		return 0, strconv.ErrSyntax
	}
	return strconv.Atoi(s[:end])
}

func countListItems(ol *html.Node) int {
	count := 0
	visited := 0
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for ch := n.FirstChild; ch != nil && visited < 10000; ch = ch.NextSibling {
			visited++
			if ch.Type != html.ElementNode {
				continue
			}
			switch ch.Data {
			case "li":
				count++
			case "ol", "ul", "menu", "dir":
			default:
				walk(ch)
			}
		}
	}
	walk(ol)
	return count
}
