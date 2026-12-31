// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"strconv"
	"strings"
)

// This file is about boxes that set text in columns. When such a box has a height, the text
// that does not fit in a column goes on in the next one, beside it, and there can be more
// columns than the box has room for. flow lays the text out as if it all stood in the first
// column, so what is below the end of that column is not known to be shown. When a style says how
// many columns there are, and only plain lines stand in them, the columns count as one that is as
// high as all of them together. A letter, a picture or a font that makes one line a little higher
// moves text to the next column, so the text in them is kept with a warning.

// oneColumn is the value of pColumns when there is one column, as wide as the box.
const oneColumn = "one"

// What a style can say about the end of a column before, in or after a box.
const (
	breakColumn = "column" // the next column starts here
	breakAvoid  = "avoid"  // no column ends here
)

// column is the first column of the box around the text, when it sets text in columns.
type column struct {
	on    bool
	past  bool // what is read now stands in a later column
	top   tall
	end   float64 // or infinite when the box has no height of its own
	many  int     // how many columns count as this one, or 0
	line  float64 // how high each line in them is
	room  float64 // how high one of them is
	boxes bool    // there are paragraphs in them
	font  float64 // how large the letters in them are
	face  string  // and in which font
}

// columnCount is how many columns the value v of pColumns stands for, or 0 when that is not known.
func columnCount(v string) int {
	if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 20 {
		return n
	}
	return 0
}

// nextColumn notes that what comes next is not in the first column.
func (f *flow) nextColumn() {
	f.col.past = true
	f.cut, f.cutBy = edges{infinite, -infinite, -infinite, infinite}, edgeRates{}
}

// pastColumn is true when what has been read goes on below the end of the first column.
func (f *flow) pastColumn() bool { return f.col.on && (f.y+f.line > f.col.end || f.highLine()) }

// highLine is true when several columns count as one and the line is higher than the others. How
// much room is left at the end of a column is not known then.
func (f *flow) highLine() bool { return f.col.many > 0 && f.line > f.col.line+0.5 }

// columns starts the box c, which stands at p, in the column around it, and sets its text in
// columns when its style says so.
func (f *flow) columns(c *computed, tag string, item bool, p *place) {
	if f.cut == noEdges || f.page {
		f.col = column{}
		return
	}
	if f.col.many > 0 && !f.plainIn(c, tag, &p.before) {
		f.nextColumn()
		p.before.nextColumn()
	}
	switch top := f.col.top; {
	case !f.col.on:
	case !c.auto(pBreakBefore) && c.own[pBreakBefore] != breakAvoid && f.y > top.px:
		f.nextColumn()
		p.before.nextColumn()
	case f.col.end >= infinite:
	case c.drawnAside(f), c.unsplit(tag) && f.y > top.px && (c.maxH >= infinite || c.heightBy != rates{} ||
		f.yBy.since(top.by) != rates{} || f.y+c.maxH > f.col.end || c.joinsNext()):
		// It can stand in the next column as a whole.
		f.cut, f.cutBy = edges{infinite, -infinite, -infinite, infinite}, edgeRates{}
	}
	if c.auto(pColumns) {
		return
	}
	p.columns = true
	f.col = column{on: true, top: tall{f.y + c.pad(pPadTop), f.yBy.plus(c.rate(pPadTop, false))}, end: infinite}
	between := c.outOfFlow() && !c.auto(pTop) && !c.auto(pBottom)
	high, most := !c.auto(pHeight), !c.auto(pMaxHeight) && c.own[pMaxHeight] != "none"
	if !high && !most && c.auto(pColumnHeight) && !between && !item && !p.stack {
		return
	}
	_, highKnown := c.size(pHeight)
	_, mostKnown := c.size(pMaxHeight)
	if c.maxH >= infinite || c.heightBy.unknown() || high && !highKnown || most && !mostKnown || !c.auto(pColumnHeight) ||
		between || item || p.stack {
		f.nextColumn()
		return
	}
	line := c.lineHeight()
	f.col.end = f.y + c.maxH - c.pad(pPadBottom)
	if f.col.end-f.col.top.px < line {
		f.nextColumn()
		return
	}
	// The last line of a column can move to the next one, to stand together with the line after it.
	bottom := max(f.col.end-1.5*line, f.col.top.px+0.75*line)
	f.cutBy.bottom = nearer(c.win, f.cut.bottom, f.cutBy.bottom, bottom, f.yBy, c.heightBy, true)
	f.cut.bottom = min(f.cut.bottom, bottom)
	if c.own[pColumns] == oneColumn {
		return
	}
	c.thin = true // how wide a column is is not worked out, but see asOneColumn
}

// asOneColumn makes the columns of the box c, which has just started, count as one, when a style
// says how many there are and it is known how wide they are and how high. was is the flow before
// it, brim is where the box around it ends, and thin is what c.thin was before. It returns how wide a column is, or 0.
func (f *flow) asOneColumn(c *computed, was *flow, brim float64, thin bool) float64 {
	n := columnCount(c.own[pColumns])
	if n < 2 || !f.col.on || f.col.past || f.col.end >= infinite {
		return 0
	}
	gap, state := c.px(pGapX, c.wide)
	by := c.rate(pGapX, false)
	switch {
	case c.auto(pGapX), c.own[pGapX] == "normal":
		gap, by = c.font, c.fontBy
	case state != lenKnown:
		return 0
	}
	line, room, all := c.lineHeight(), f.col.end-f.col.top.px, float64(n)
	wide := (c.wide - (all-1)*gap) / all
	if c.own[pColumnWide] != "" || c.rtl || c.vertical || c.wideUnsure || thin || wide < smallRoom || line < 1 || by.unknown() || c.wideBy.unknown() ||
		c.fontUnknown || c.kids != kidsFlow || !c.lineSaid && c.typeface.set == 0 || c.lineTiny || c.linePxBy != (rates{}) || c.heightBy != (rates{}) {
		return 0
	}
	end := f.col.end
	if h := c.found; h.known() && c.minH != c.maxH {
		end = min(end, f.y-c.pad(pPadTop)+h.down+h.high.px-c.pad(pPadBottom))
	}
	if brim < end-tinyPx {
		return 0
	}
	if old := was.cut.bottom; old < infinite { // all of the box must be above the edge that cuts
		by := f.yBy.since(was.cutBy.bottom.at).minus(was.cutBy.bottom.size)
		if c.win.drift(rates{}.minus(by)) > old-end+tinyPx {
			return 0
		}
	}
	f.col.many, f.col.line, f.col.room = n, line, room
	f.col.font, f.col.face = c.font, c.typeface.list
	if c.lineSaid {
		f.col.end = f.col.top.px + all*line*math.Floor((room+0.0001)/line)
	} else {
		f.col.end = f.col.top.px + all*room - (all-1)*line
	}
	f.cut.bottom, f.cutBy.bottom = f.col.end-1.5*line, edgeRate{at: f.yBy}
	// A word that stands out of the last column can be cut off where one in the first is not.
	part := (all - 1) / all
	f.cut.right -= part * (c.wide + gap)
	f.cutBy.right.size = f.cutBy.right.size.minus(c.wideBy.plus(by).times(part, part))
	f.slimCutX, f.wideCutX = f.slimCutX-part*(c.slim+gap), f.wideCutX-part*(c.wide+gap)
	c.wide, c.slim, c.wideBy = wide, max(0, (c.slim-(all-1)*gap)/all), c.wideBy.minus(by.times(all-1, all-1)).times(1/all, 1/all)
	c.thin = thin
	return wide
}

// plainIn is true when the box c, in columns that count as one, has only lines as high as the
// others, so that at most three of them go to the next column before a column is full.
func (f *flow) plainIn(c *computed, tag string, before *flow) bool {
	line, kind := c.lineHeight(), layoutOf(tag, c.own[pDisplay])
	if kind != layoutBlock && kind != layoutPara && kind != layoutItem || partOf(tag, c.own[pDisplay]) != partNone || c.kids != kidsFlow || c.outOfFlow() || c.floats() ||
		c.drawnAside(f) || c.unsplit(tag) || c.maxH < infinite || c.minH > 0 || !c.auto(pColumns) || math.Abs(line-f.col.line) > 0.5 || f.otherFont(c) || f.highLine() {
		return false
	}
	if !f.col.boxes {
		all := float64(f.col.many)
		for _, in := range []*flow{f, before} {
			in.col.boxes = true
			in.col.end = min(in.col.end, in.col.top.px+all*in.col.room-3*(all-1)*in.col.line)
			in.cut.bottom = min(in.cut.bottom, in.col.end-1.5*in.col.line)
		}
	}
	return true
}

// movesIn is true when the words of c, which is part of a line in columns that count as one, are
// drawn to the side of their place, or far from the word before them. How far they are from the
// edge that cuts depends on their column then.
func (f *flow) movesIn(c *computed, tag string) bool {
	if c.noBox(tag) {
		return false
	}
	left, _ := c.beside(tag, pMarginLeft, pPadLeft)
	right, _ := c.beside(tag, pMarginRight, pPadRight)
	return f.otherFont(c) || math.Abs(c.lineHeight()-f.col.line) > 0.01 || math.Abs(left)+math.Abs(right) > smallRoom || c.drawnAside(f) ||
		c.own[pPosition] == "relative" && (!c.auto(pLeft) || !c.auto(pRight))
}

// otherFont is true when the letters of c are not those of the columns that count as one, so
// that a line with them can be higher than the others.
func (f *flow) otherFont(c *computed) bool {
	return c.font != f.col.font || c.typeface.list != f.col.face || c.vertical
}

// besideColumn is true when a line at y, h high, can stand in the next column because it is
// higher than the other lines.
func (f *flow) besideColumn(y, h float64) bool {
	return f.col.on && y > f.col.top.px && y+2*h > f.col.end
}

// drawnAside is true for a box that is not drawn where it stands.
func (c *computed) drawnAside(f *flow) bool {
	if c.own[pPosition] == "relative" {
		if by, rate := c.offsetIn(f.high, f.highBy, true); by != 0 || rate != (rates{}) {
			return true
		}
	}
	return c.drawn != drawn{times: [2]float64{1, 1}}
}

// joinsNext is true for a box that can go to the next column together with the box after it.
func (c *computed) joinsNext() bool {
	return c.own[pBreakAfter] == breakAvoid || c.own[pBreakAfter] == opaqueValue
}

// unsplit is true for a box that stands in one column as a whole, or that keeps some of its
// lines together, or goes together with the box after it.
func (c *computed) unsplit(tag string) bool {
	return clipping(c.own[pOverflowX]) || clipping(c.own[pOverflowY]) || c.containsPaint() || c.containsSize() || c.keepsLines ||
		layoutOf(tag, c.own[pDisplay]) == layoutBox || !c.auto(pBreakInside) || c.joinsNext()
}

// breakDecl is what the value of a property says about the end of a column, where name is a
// property such as break-before. The name with column in it uses the value always.
func breakDecl(name, val string) string {
	switch {
	case strings.HasPrefix(val, breakAvoid) && val != "avoid-page" && val != "avoid-region":
		return breakAvoid
	case val == breakColumn, val == "always" && strings.Contains(name, "column"):
		return breakColumn
	}
	return ""
}
