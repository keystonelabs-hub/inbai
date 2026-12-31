// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"strconv"
	"strings"
)

// This file is about the units that are a part of the letters or the line of a font: ex, ch, cap
// and lh, and rex, rch, rcap and rlh for the font of the html element. How large they are differs
// from font to font, and which font a person has is not known. In a box that cuts off its text, a
// length in one of them counts as one that can be as short and as long as the fonts of mail apps
// make it: see rates. A font that comes with the message can have units of any size, so there such
// a length is not known. The same goes for one that the box takes over from around it. Ordinary mail
// sets the room in a box and its most width in such a font, so there the text stays, with the note
// that some of it may be hidden.

// fontUnit is one of the units: its name, its least size, the one it is taken to have and its greatest, in em,
// and whether it is for a line and for the font of the html element.
type fontUnit struct {
	name               string
	least, usual, most float64
	line, root         bool
}

var fontUnits = map[string]fontUnit{
	"ch":  {"ch", 0.25, 0.5, 1.25, false, false},
	"ex":  {"ex", 0.2, 0.5, 0.85, false, false},
	"lh":  {"lh", 0.9, 1.2, 3.5, true, false},
	"rch": {"rch", 0.25, 0.5, 1.25, false, true},
	"rex": {"rex", 0.2, 0.5, 0.85, false, true},
	"rlh": {"rlh", 0.9, 1.2, 3.5, true, true},
}

// inFontUnits is true when a length in v is in one of the units.
func inFontUnits(v string) bool {
	return strings.ContainsAny(v, "xh") && fontUnitsIn(v, func(float64, fontUnit) string { return "" }) != v
}

// fontUnitsIn is v with each length in one of the units as what in makes of it.
func fontUnitsIn(v string, in func(n float64, u fontUnit) string) string {
	var b strings.Builder
	done, found := 0, false
	for i := 0; i < len(v); {
		if i > 0 && nameChar(v[i-1]) && v[i-1] != '-' || v[i] != '.' && (v[i] < '0' || v[i] > '9') {
			i++
			continue
		}
		end := max(numberEnd(v, i), i+1)
		from := end
		for end < len(v) && v[end] >= 'a' && v[end] <= 'z' {
			end++
		}
		if u, ok := fontUnits[v[from:end]]; ok {
			if n, ok := readNumber(v[i:from]); ok {
				found = true
				b.WriteString(v[done:i])
				b.WriteString(in(n, u))
				done = end
			}
		}
		i = end
	}
	if !found {
		return v
	}
	return b.String() + v[done:]
}

// as is n of the unit.
func (u fontUnit) as(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) + u.name }

// ems is n times size em, or rem.
func (u fontUnit) ems(n, size float64) string {
	unit := "em"
	if u.root {
		unit = "rem"
	}
	return strconv.FormatFloat(n*size, 'f', -1, 64) + unit
}

// offBy is how much shorter and longer the length v can be than it is taken to be, for the fonts
// that mail apps have.
func (c *computed) offBy(v string) (r rate) {
	if !inFontUnits(v) {
		return r
	}
	px := func(only string, size func(fontUnit) float64) float64 {
		l, _ := evalLength(fontUnitsIn(v, func(n float64, u fontUnit) string {
			if u.name == only {
				return u.ems(n, size(u))
			}
			return u.ems(n, u.usual)
		}), lenCtx{c.font, 100, c.rem, c.win})
		return l.v
	}
	usual := px("", nil)
	for _, unit := range [...]string{"ch", "ex", "lh", "rch", "rex", "rlh"} {
		a := px(unit, func(u fontUnit) float64 { return u.least }) - usual
		b := px(unit, func(u fontUnit) float64 { return u.most }) - usual
		r.lo, r.hi = r.lo+min(a, b, 0), r.hi+max(a, b, 0)
	}
	return r
}

// What an element takes over from the one around it can depend on the size of a unit in a font that
// comes with the message. These say so. In a box that cuts off its text, such a size is not known.
const (
	leansFont uint8 = 1 << iota
	leansRoot       // the size of the letters of the html element
	leansLine
	leansSpacing
	leansWords
	leansIndent
)

// leansOn is true when how large the length v is, of an element with the style c, depends on a font
// that comes with the message.
func (c *computed) leansOn(v string) bool {
	if c.leans&leansFont != 0 && (strings.Contains(v, "%") || strings.Contains(strings.ReplaceAll(v, "rem", ""), "em")) ||
		c.leans&leansRoot != 0 && strings.Contains(v, "rem") {
		return true
	}
	if !strings.ContainsAny(v, "xh") {
		return false
	}
	leans := false
	fontUnitsIn(v, func(_ float64, u fontUnit) string {
		brought, said, size, line := c.typeface.brought, c.lineSaid, c.leans&leansFont, c.leans&leansLine
		if u.root {
			brought, said, size, line = c.rootBrought, false, c.leans&leansRoot, 0
		}
		if u.line && said {
			leans = leans || line != 0
		} else {
			leans = leans || brought || size != 0
		}
		return ""
	})
	return leans
}

// settled is the value v of a property of the element, with its line height for lh when a style
// sets that, and as a value that is not known for one that leans on a font of the message in a box
// that cuts off its text.
func (c *computed) settled(p prop, v string) string {
	if !inFontUnits(v) && c.leans == 0 {
		return v
	}
	if c.inCut && c.leansOn(v) {
		switch p {
		case pMarginTop, pMarginRight, pMarginBottom, pMarginLeft:
			if !strings.ContainsAny(v, "-(") {
				return opaqueMore
			}
		}
		return opaqueValue
	}
	if !c.lineSaid || c.linePxBy != (rates{}) || c.lineTiny && c.lineHeight() == 0 {
		return v
	}
	return fontUnitsIn(v, func(n float64, u fontUnit) string {
		switch {
		case !u.line, u.root:
			return u.as(n)
		case c.lineTimes > 0:
			return u.ems(n, c.lineTimes)
		}
		return strconv.FormatFloat(n*c.linePx, 'f', -1, 64) + "px"
	})
}

// settle does that for the properties that are not inherited. The room in a box and its most width
// are read as in the fonts of mail apps also when the font comes with the message, and c.leaned says so.
func (c *computed) settle() {
	c.leaned = false
	for i, v := range c.own {
		if v == "" || !inFontUnits(v) {
			continue
		}
		switch p := prop(i); p {
		case pPadTop, pPadRight, pPadBottom, pPadLeft, pMaxWidth:
			if c.inCut && c.leans == 0 && !c.rootBrought && c.typeface.brought && c.leansOn(v) {
				c.leaned, c.typeface.brought = true, false
				c.own[i] = c.settled(p, v)
				c.typeface.brought = true
				continue
			}
		}
		c.own[i] = c.settled(prop(i), v)
	}
	if v := c.own[pTextIndent]; v != "" {
		c.mark(leansIndent, !c.inCut && c.leansOn(v))
	}
}

// inherited is the value of a property that is inherited, as settled makes it. When the element
// has one of its own, it also notes in c.leans whether that leans on a font of the message.
func (c *computed) inherited(p prop, v pval, kind uint8) pval {
	if v.set && !globalWords[v.v] {
		set := v.v
		v.v = c.settled(p, set)
		c.mark(kind, !c.inCut && c.leansOn(set))
	} else if v.v == "initial" {
		c.mark(kind, false)
	}
	return v
}

// mark notes in c.leans whether the size of kind depends on a font that comes with the message.
func (c *computed) mark(kind uint8, on bool) {
	if c.leans &^= kind; on {
		c.leans |= kind
	}
}

// forget makes the sizes unknown that depend on a font that comes with the message.
func (c *computed) forget() {
	if c.leans&leansFont != 0 {
		c.font, c.fontUnknown, c.fontBy = 0, true, unknownMore
	}
	if c.leans&leansRoot != 0 {
		c.rem, c.remUnknown, c.remBy = 0, true, unknownMore
	}
	if c.leans&leansLine != 0 {
		c.lineTiny, c.lineTimes, c.linePx, c.linePxBy, c.lineSrc, c.lineOff = true, 0, 0, unknownMore, nil, rate{}
		c.lineSaid = true
	}
	if c.leans&leansSpacing != 0 {
		c.spacing, c.spacingBy = math.Inf(-1), rates{}
	}
	if c.leans&leansWords != 0 {
		c.wordSpace, c.wordSpaceBy = math.Inf(-1), rates{}
	}
	if c.leans&leansIndent != 0 {
		c.indent, c.indentBy, c.indentPart, c.indented = 0, unknownRates, "", true
	}
	c.leans = 0
}
