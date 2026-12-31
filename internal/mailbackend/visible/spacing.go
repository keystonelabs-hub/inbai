// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"

	"golang.org/x/net/html"
)

// spread is the room between the cells of a table, and between those and its edges: what
// border-spacing says, or else the cellspacing attribute.
type spread struct {
	across, down tall
	said         bool // a style or the attribute says it
	joins        bool // the borders beside each other are one, so there is no such room
	mayJoin      bool // they can be one
}

// spreadDecl adds what border-spacing says. A value is opaque when it is not certain what a
// browser makes of it.
func spreadDecl(out []decl, val string) []decl {
	v, important, ok := plainValue(val)
	if !ok {
		return out
	}
	add := func(across, down string, quirk bool) []decl {
		return append(out, decl{p: pSpreadX, v: across, important: important, quirk: quirk}, decl{p: pSpreadY, v: down, important: important, quirk: quirk})
	}
	switch {
	case isOpaque(v):
		return add(opaqueValue, opaqueValue, false)
	case globalWords[v]:
		return add(v, v, false)
	}
	f, quirk := cssWords(v, ""), false
	if len(f) == 0 || len(f) > 2 {
		return out
	}
	for i, one := range f {
		l, ok := evalLength(one, lenCtx{16, 100, 16, nil})
		switch math := strings.Contains(one, "("); {
		case math && (!ok || l.unitless), inFontUnits(one):
			f[i] = opaqueValue
		case !math && l.unitless && l.v > 0:
			f[i], quirk = one+"px", true
		case !math && (!validLength(one) || belowZero(one)) || strings.Contains(one, "%"):
			return out
		}
	}
	return add(f[0], f[len(f)-1], quirk)
}

// spaceCells works out the room between the cells of the table that n is, or is in. One that is not
// known, such as var(), counts as 0 and can be any number of px more.
func (c *computed) spaceCells(tag string, p *props) {
	around, table := c.cellGap, tag == "table"
	if table {
		c.cellGap = spread{across: tall{px: 2}, down: tall{px: 2}}
	}
	for i, to := range [...]*tall{&c.cellGap.across, &c.cellGap.down} {
		v := p[[...]prop{pSpreadX, pSpreadY}[i]]
		switch {
		case !v.set, strings.HasPrefix(v.v, "revert-"), v.v == "revert" && !table:
			continue
		case v.v == "inherit", v.v == "unset":
			*to = [...]tall{around.across, around.down}[i]
		case v.v == "revert": // what a browser uses without a style and without cellspacing
			*to = tall{px: 2}
		default:
			*to = tall{}
			if l, ok := evalLength(v.v, lenCtx{c.font, c.font, c.rem, c.win}); ok {
				*to = tall{max(0, l.v), c.rateOf(v.v, c.fontBy, true, true)}
			} else if v.v != "initial" {
				to.by = unknownMore
			}
		}
		c.cellGap.said = true
	}
	switch v := p[pCollapse]; {
	case v.v == "inherit", v.v == "unset":
	case !v.set, strings.HasPrefix(v.v, "revert"):
		if table {
			c.cellGap.joins, c.cellGap.mayJoin = false, false
		}
	default:
		c.cellGap.joins, c.cellGap.mayJoin = v.v == "collapse", v.v == opaqueValue
	}
}

// rowRoom is the room above and below the rows of a table with this style.
func (c *computed) rowRoom() tall {
	switch s := &c.cellGap; {
	case s.joins:
		return tall{}
	case s.mayJoin:
		return lowerOf(tall{}, s.down)
	default:
		return s.down
	}
}

// lowerOf is the height of the lower one of two boxes, which can also be as high as the other one.
func lowerOf(a, b tall) tall {
	if b.px < a.px {
		a, b = b, a
	}
	by := a.by.or(b.by)
	by[2] = rate{min(a.by[2].lo, b.by[2].lo+b.px-a.px), max(a.by[2].hi, b.by[2].hi+b.px-a.px)}
	return tall{a.px, by}
}

// or is the room in one of two tables.
func (s spread) or(o spread) spread {
	return spread{lowerOf(s.across, o.across), lowerOf(s.down, o.down), s.said || o.said, s.joins && o.joins, s.mayJoin || o.mayJoin || s.joins != o.joins}
}

// ownTable is true for a row or a cell without a table around it. A browser makes one for it
// and for the rows and cells beside it.
func (w *walker) ownTable(n *html.Node, part tablePart, depth int) bool {
	if depth == 0 || n.Parent == nil || n.Parent.Type != html.ElementNode {
		return false
	}
	c := w.styles[depth-1]
	switch in := partOf(n.Parent.Data, c.own[pDisplay]); {
	case !c.boxed(n.Parent.Data), in == partTable:
		return false
	case c.floats(), c.outOfFlow(): // it is a block then
		return true
	case part == partCell:
		return in != partRow
	case in == partRows && part == partRow:
		return w.ownTable(n.Parent, in, depth-1)
	}
	return true
}

// roundTable is the style that the table which a browser makes for row or cell n takes its room
// between the rows from: that of the box around the table.
func (w *walker) roundTable(n *html.Node, depth int) *computed {
	c := w.styles[depth-1]
	if in := partOf(n.Parent.Data, c.own[pDisplay]); in == partRows && depth > 1 && !c.floats() && !c.outOfFlow() {
		return w.styles[depth-2]
	}
	return c
}

// oddRow is true for an element between the rows of a table that is no row. A browser makes one
// for it and for the others beside it.
func (w *walker) oddRow(n *html.Node, c *computed, part tablePart, depth int) bool {
	if depth == 0 || n.Parent == nil || w.cols.rowSpace == (tall{}) || n.Data == "form" || n.Data == "col" || n.Data == "colgroup" ||
		part != partNone && !c.floats() && !c.outOfFlow() {
		return false
	}
	in := w.styles[depth-1]
	kind := partOf(n.Parent.Data, in.own[pDisplay])
	return (kind == partRows || kind == partTable) && !in.floats() && !in.outOfFlow()
}

// looseRow adds the room above a row, or the first of some cells, in such a table.
func (f *flow) looseRow(c *computed, part tablePart) {
	room := c.rowRoom()
	if room == (tall{}) || part == partCell && f.rowBelow == partCell {
		return
	}
	f.newline()
	f.roomFor(room)
	f.rowBelow, f.rowRoom = part, room
}

// rowsEnd adds the room below the last row of such a table.
func (f *flow) rowsEnd() {
	if f.rowBelow != partNone && f.on {
		f.newline()
		f.roomFor(f.rowRoom)
	}
	f.rowBelow = partNone
}

// roomFor adds the room above or below a row.
func (f *flow) roomFor(room tall) {
	f.settle()
	f.y, f.yBy = f.y+room.px, f.yBy.plus(room.by)
	f.low = max(f.low, f.y)
}
