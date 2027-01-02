// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"

	"golang.org/x/net/html"
)

// A border takes room around the padding of an element. This file reads how wide it is on each
// side. computed.pad counts it as a part of the padding on that side.

// lineProps are the width and the style of the border at the side of each padding.
var lineProps = map[prop][2]prop{
	pPadTop: {pLineTop, pDrawTop}, pPadRight: {pLineRight, pDrawRight},
	pPadBottom: {pLineBottom, pDrawBottom}, pPadLeft: {pLineLeft, pDrawLeft},
}

// mayDraw is the style of a border that a browser may draw or not. Such a border is counted,
// and what comes after it can be that much closer: see rimBy.
const mayDraw = "may"

type linePart uint8

const (
	lineAll linePart = iota // the width, the style and the colour
	lineWide
	lineStyle
)

// lineName is what a property sets: a part of the border beside each of these paddings.
type lineName struct {
	sides []prop
	part  linePart
}

// lineNames are the properties that set the width or the style of a border. Another spelling
// is of no property, so a browser drops it.
var lineNames = func() map[string]lineName {
	m := map[string]lineName{}
	add := func(name string, sides ...prop) {
		m[name] = lineName{sides, lineAll}
		m[name+"-width"] = lineName{sides, lineWide}
		m[name+"-style"] = lineName{sides, lineStyle}
	}
	add("border", pPadTop, pPadRight, pPadBottom, pPadLeft)
	add("border-block", pPadTop, pPadBottom)
	add("border-inline", pPadLeft, pPadRight)
	for p, names := range map[prop]string{
		pPadTop:    "border-top border-block-start -webkit-border-before",
		pPadBottom: "border-bottom border-block-end -webkit-border-after",
		pPadLeft:   "border-left border-inline-start -webkit-border-start -moz-border-start",
		pPadRight:  "border-right border-inline-end -webkit-border-end -moz-border-end",
	} {
		for _, name := range strings.Fields(names) {
			add(name, p)
		}
	}
	return m
}()

// lineWidths are the names of a width in px.
var lineWidths = map[string]string{"thin": "1px", "medium": "3px", "thick": "5px"}

// lineWidth reads the width of a border. The result is empty for a value that is not one, and
// quirk is true for a number without a unit.
func lineWidth(w string) (v string, quirk bool) {
	if v, ok := lineWidths[w]; ok {
		return v, false
	}
	l, ok := evalLength(w, lenCtx{16, 100, 16, nil})
	calc := strings.Contains(w, "(")
	switch {
	case !ok || strings.Contains(w, "%") || calc && l.unitless || belowZero(w):
		return "", false
	case strings.Contains(w, "-moz-"), strings.Contains(w, "-webkit-"): // only some browsers read it
		return opaqueValue, false
	case w[0] == '-' && l.v == 0:
		return "0px", false
	case l.unitless && l.v != 0:
		return w + "px", true
	}
	return w, false
}

func isLineStyle(w string) bool { return lineStyles[w] || w == "none" || w == "hidden" }

// lineColour says whether w is a colour in the value of a border. colourOpaque is for one that
// only some browsers may read.
func lineColour(w string) colourKind {
	if globalWords[w] {
		return colourBad
	}
	name, args, fn := strings.Cut(w, "(")
	if !fn {
		if _, kind := parseColour(w); kind != colourBad {
			return min(kind, colourOpaque)
		}
		if strings.HasPrefix(w, "-moz-") || strings.HasPrefix(w, "-webkit-") {
			return colourOpaque
		}
		return colourBad
	}
	args = strings.TrimSuffix(args, ")")
	switch name {
	case "rgb", "rgba", "hsl", "hsla":
	default:
		return colourOpaque
	}
	if strings.ContainsAny(args, "()") {
		return colourOpaque
	}
	list := strings.Contains(args, ",")
	var f []string
	if list {
		f = strings.Split(args, ",")
	} else {
		rest, alpha, has := strings.Cut(args, "/")
		if f = cssWords(rest, ""); has {
			f = append(f, alpha)
		}
		if len(f) != 3 && !has || len(f) != 4 && has {
			return colourOpaque
		}
	}
	if len(f) != 3 && len(f) != 4 {
		return colourOpaque
	}
	parts := 0 // the ones of the first three that are in percent
	for i, v := range f {
		v = cssTrim(v)
		num, pct := strings.CutSuffix(v, "%")
		if i == 0 && name[0] == 'h' {
			num, pct = strings.TrimSuffix(v, "deg"), false
		}
		if _, ok := cssNumber(num); !ok {
			return colourOpaque
		}
		if pct && i < 3 {
			parts++
		}
	}
	// With commas the parts are all of one kind.
	if name[0] == 'h' && parts != 2 || name[0] == 'r' && list && parts != 0 && parts != 3 {
		return colourOpaque
	}
	return colourValue
}

// lineDecls adds what a declaration says about the width and the style of a border.
func lineDecls(out []decl, name, val string) []decl {
	if name == "border-collapse" {
		val, important, ok := plainValue(val)
		switch {
		case !ok:
			return out
		case isOpaque(val):
			val = opaqueValue
		case val != "collapse" && val != "separate" && !globalWords[val]:
			return out
		}
		return append(out, decl{p: pCollapse, v: val, important: important})
	}
	if name == "border-spacing" {
		return spreadDecl(out, val)
	}
	line, ok := lineNames[name]
	if !ok {
		return out
	}
	val, important, ok := plainValue(val)
	if !ok {
		return out
	}
	if val == "revert-rule" { // newer than the others, and as uncertain
		val = "revert"
	}
	width, style, quirk, doubt := "", "", false, false
	log := logicalAxis(name)
	some := name[0] == '-' // only some browsers know the name
	add := func(p prop, width, style string, quirk bool) {
		if some {
			style, doubt = mayDraw, true
		}
		if line.part != lineStyle {
			out = append(out, decl{p: lineProps[p][0], v: width, important: important, quirk: quirk, doubt: doubt, log: log})
		}
		if line.part != lineWide {
			out = append(out, decl{p: lineProps[p][1], v: style, important: important, quirk: quirk, log: log})
		}
	}
	f := cssWords(val, "")
	subst := false // what is put in the place of a function decides what the value says
	for _, w := range f {
		if fn, _, ok := strings.Cut(w, "("); ok && isOpaque(w) && !mathFuncs[fn] {
			subst = true
		}
	}
	switch {
	case globalWords[val]:
		width, style = val, val
		switch val {
		case "initial", "unset":
			width, style = lineWidths["medium"], "none"
		case "revert", "revert-layer", "revert-rule":
			width, style = opaqueValue, mayDraw
		}
	case line.part != lineAll && subst:
		width, style = opaqueValue, mayDraw
	case line.part != lineAll: // a value for each side, as in margin
		if len(f) > len(line.sides) {
			return out
		}
		vals := make([]string, len(f))
		for i, w := range f {
			v, bare := lineWidth(w)
			switch {
			case line.part == lineStyle && isLineStyle(w):
				vals[i] = w
			case line.part == lineWide && v != "":
				vals[i], quirk = v, quirk || bare
			case line.part == lineWide && isOpaque(w):
				vals[i] = opaqueValue
			default:
				return out
			}
		}
		for i, p := range line.sides {
			for i >= len(vals) {
				i = max(0, i-2)
			}
			add(p, vals[i], vals[i], quirk)
		}
		return out
	default:
		if width, style, doubt, ok = lineValue(f, subst); !ok {
			return out
		}
	}
	for _, p := range line.sides {
		add(p, width, style, quirk)
	}
	return out
}

// widerLine is the width that counts when either of a and b can be the one of a border: such a
// border may be as wide as that, or less wide. See unsureLines.
func widerLine(a, b string) string {
	if a == b {
		return a
	}
	x, okX := pxValue(a)
	y, okY := pxValue(b)
	switch {
	case !okX || !okY:
		return opaqueValue
	case x > y:
		return a
	}
	return b
}

// pxValue reads a length in absolute units (px, pt, pc, in, cm, mm, q) or 0.
// Relative units such as em and rem return false (unknown).
func pxValue(v string) (float64, bool) {
	if n, ok := cssNumber(v); ok {
		return n, n == 0
	}
	end := numberEnd(v, 0)
	if end == 0 {
		return 0, false
	}
	n, ok := readNumber(v[:end])
	if !ok || n < 0 {
		return 0, false
	}
	scale, known := units[v[end:]]
	return limited(n * scale), known
}

// unsureLines makes a border whose width may come from another declaration one that may be
// drawn, so that anything from 0 to that width counts.
func (p *props) unsureLines(c *computed) {
	for i, line := range [...][2]prop{{pLineTop, pDrawTop}, {pLineRight, pDrawRight}, {pLineBottom, pDrawBottom}, {pLineLeft, pDrawLeft}} {
		if !p[line[0]].doubt && !c.lineDoubt[i] {
			continue
		}
		switch c.own[line[1]] {
		case "", "none", "hidden", mayDraw:
		default: // without a width it is a medium one
			c.own[line[0]], c.own[line[1]] = widerLine(c.own[line[0]], lineWidths["medium"]), mayDraw
		}
	}
}

// lineValue reads the parts of a value that sets a whole border: at most one width, one style
// and one colour. subst is true when one of them is a function that anything can take the
// place of. A part that is not given is set too: a border without a style is not drawn.
// doubt is true for a value that a browser may drop, and then an earlier one holds.
func lineValue(f []string, subst bool) (width, style string, doubt, ok bool) {
	colours, unsure, bad := 0, false, false
	for _, w := range f {
		v, bare := lineWidth(w)
		fn, _, _ := strings.Cut(w, "(")
		switch {
		case isLineStyle(w) && style == "":
			style = w
		case v != "" && !bare && width == "":
			width, unsure = v, unsure || v == opaqueValue
		case isOpaque(w) && (mathFuncs[fn] || !strings.Contains(w, "(")) && width == "":
			width = opaqueValue // also a length in a unit that is not worked out here
		case isOpaque(w) && !mathFuncs[fn]:
		default:
			kind := lineColour(w)
			colours++
			bad = bad || kind == colourBad || colours > 1
			unsure = unsure || kind == colourOpaque
		}
	}
	switch {
	case bad && !subst:
		return "", "", false, false
	case unsure && !bad && !subst && width != opaqueValue:
		if width == "" {
			width = lineWidths["medium"]
		}
		return width, mayDraw, true, true
	case bad, unsure:
		return opaqueValue, mayDraw, false, true
	case subst && width == "":
		width = opaqueValue
	case width == "":
		width = lineWidths["medium"]
	}
	switch {
	case style == "none", style == "hidden":
	case subst: // without a value it says nothing, and no border is drawn
		style = mayDraw
	case style == "":
		style = "none"
	}
	return width, style, false, true
}

// resetDecls adds what "all" resets. It resets every property this package tracks except
// direction (and unicode-bidi, which is not tracked).
func resetDecls(out []decl, val string) (all []decl) {
	before := len(out)
	defer func() {
		for i := range all[before:] {
			all[before+i].reset = true
		}
	}()
	val, important, ok := plainValue(val)
	if !ok || !globalWords[val] && !isOpaque(val) {
		return out
	}
	if !globalWords[val] {
		val = opaqueValue
	}
	if val == opaqueValue {
		for _, p := range []prop{pMarginTop, pMarginRight, pMarginBottom, pMarginLeft, pPadTop, pPadRight, pPadBottom, pPadLeft} {
			out = append(out, decl{p: p, v: val, important: important})
		}
		if important {
			return lineDecls(out, "border", "revert !important")
		}
		return lineDecls(out, "border", "revert")
	}
	for pr := range nProps {
		switch pr {
		case pDirection, pOdd, pOddLine, pOddShape, pMotion, pPace,
			pLineTop, pLineRight, pLineBottom, pLineLeft,
			pDrawTop, pDrawRight, pDrawBottom, pDrawLeft:
			continue
		}
		v := val
		if pr >= firstInherited && (val == "unset" || val == "inherit") {
			v = "inherit"
		}
		out = append(out, decl{p: pr, v: v, important: important})
	}
	lineVal := val
	if important {
		lineVal += " !important"
	}
	return lineDecls(out, "border", lineVal)
}

// plainValue is a value in small letters without what makes it important. ok is false when it
// is not valid.
func plainValue(val string) (v string, important, ok bool) {
	if bang := strings.LastIndexByte(val, '!'); bang >= 0 {
		if asciiLower(cssTrim(unescape(val[bang+1:]))) != "important" {
			return "", false, false
		}
		important, val = true, val[:bang]
	}
	v = asciiLower(strings.Join(cssFields(unescape(val)), " "))
	return v, important, v != "" && !notValid(v)
}

// tableHints is what a table asks for with attributes, for itself and for its cells.
type tableHints struct {
	line, lineStyle          string // see lineHint
	spacing, padding, border sizeHint
}

// sizeHint is a size in an attribute.
type sizeHint struct {
	set     bool
	px      float64
	unknown bool // it is no number, or a share of something
}

// or is the size, or usual without the attribute.
func (h sizeHint) or(usual float64) float64 {
	if h.set {
		return h.px
	}
	return usual
}

var bareTableHints = &tableHints{
	spacing: sizeHint{unknown: true},
	padding: sizeHint{unknown: true},
	border:  sizeHint{unknown: true},
}

// table returns the hints of n, or of the table around it, and nil when there is none. They
// are read once, because every cell asks for them and an attribute can be long.
func (w *walker) table(n *html.Node) *tableHints {
	for n != nil && n.Data != "table" {
		n = parentElement(n)
	}
	if n == nil {
		return nil
	}
	if len(n.Attr) == 0 {
		return bareTableHints
	}
	if t := w.tables[n]; t != nil {
		return t
	}
	size := func(name string) sizeHint {
		v, set := attrOf(n, name)
		if !set {
			return sizeHint{unknown: true}
		}
		d, _ := dimension(v)
		l, known := evalLength(d, lenCtx{})
		return sizeHint{set, l.v, !known || strings.Contains(d, "%")}
	}
	t := &tableHints{spacing: size("cellspacing"), padding: size("cellpadding"), border: size("border")}
	t.line, t.lineStyle = w.lineHint(n)
	if *t == *bareTableHints {
		w.tables[n] = bareTableHints
		return bareTableHints
	}
	w.tables[n] = t
	return t
}

// lineHint is the width and the style of the borders that a browser draws around n without a
// style, or empty when it draws none.
func (w *walker) lineHint(n *html.Node) (width, style string) {
	v, has := attrOf(n, "border")
	d, ok := dimension(v)
	d = strings.Replace(d, "%", "px", 1)
	switch n.Data {
	case "hr":
		return "1px", "solid"
	case "fieldset":
		return "2px", "solid"
	case "iframe":
		if v, _ := attrOf(n, "frameborder"); v != "0" && !strings.EqualFold(v, "no") {
			return "2px", "solid"
		}
	case "img":
		if ok {
			return d, "solid"
		}
	case "table":
		if has && !ok {
			d = "1px"
		}
		// These say which of the borders are drawn, and draw some without a width too.
		_, frame := attrOf(n, "frame")
		_, rules := attrOf(n, "rules")
		if frame || rules {
			if !has {
				d = lineWidths["medium"]
			}
			return d, mayDraw
		}
		if has {
			return d, "solid"
		}
	case "td", "th":
		if t := w.table(n); t != nil && t.line != "" && t.line != "0px" {
			return "1px", t.lineStyle
		}
	}
	return "", ""
}

// frame works out how wide the borders of the element are. The parts between a table and its
// cells have none, unless the borders beside each other are drawn as one. Then the cells on
// the two sides of such a border share it.
func (c *computed) frame(tag string) {
	part := partOf(tag, c.own[pDisplay])
	if part == partTable {
		c.collapses = c.own[pCollapse] == "collapse"
	}
	width := func(p prop) float64 {
		line := lineProps[p]
		switch style := c.own[line[1]]; {
		case style == "", style == "none", style == "hidden", !c.collapses && (part == partRow || part == partRows):
			return 0
		case c.own[line[0]] == "":
			return 3 // medium
		}
		v, _ := c.anyPx(line[0], 0) // one that is not known is taken as 0: see rimBy
		return max(v, 0)
	}
	// shared is the part of the borders at two sides that the box has, when the ones beside it
	// have the rest.
	shared := func(v [2]float64) [2]float64 {
		if v[0]+v[1] == 0 {
			return v
		}
		share := max(v[0], v[1]) / (v[0] + v[1])
		return [2]float64{v[0] * share, v[1] * share}
	}
	c.rims = rims{}
	for i, s := range [2][2]prop{{pPadTop, pPadBottom}, {pPadLeft, pPadRight}} {
		full := [2]float64{width(s[0]), width(s[1])}
		v := full
		if part != partNone && c.collapses {
			v = shared(full)
		}
		switch {
		case part == partTable:
			c.lines[i] = full
			if c.collapses {
				c.tableHidden[i] = [2]bool{
					c.own[lineProps[s[0]][1]] == "hidden",
					c.own[lineProps[s[1]][1]] == "hidden",
				}
			} else {
				c.tableHidden[i] = [2]bool{}
			}
		case part == partCell && c.collapses:
			has := shared(c.lines[i])
			for k, end := range c.ends[i] {
				if end {
					if c.tableHidden[i][k] {
						// In border-collapse: collapse, table border-style: hidden wins over cell borders.
						v[k] = 0
					} else {
						// The wider of the two is drawn, and the table has a part of its own.
						v[k] = max(full[k], c.lines[i][k]) - has[k]
					}
				}
			}
		}
		if i == 0 {
			c.rims.top, c.rims.bottom = v[0], v[1]
		} else {
			c.rims.left, c.rims.right = v[0], v[1]
		}
	}
}

// endsOf says at which edges of its table a cell stands: the top and the bottom, and the left
// and the right.
func endsOf(cell *html.Node) (e [2][2]bool) {
	last := func(n *html.Node, next func(*html.Node) *html.Node) bool {
		n = next(n)
		for range 50 { // there can be spaces and comments between them
			if n == nil {
				return true
			}
			switch n.Data {
			case "td", "th", "tr", "thead", "tbody", "tfoot":
				return false
			}
			n = next(n)
		}
		return false
	}
	before := func(n *html.Node) *html.Node { return n.PrevSibling }
	after := func(n *html.Node) *html.Node { return n.NextSibling }
	e = [2][2]bool{{true, true}, {last(cell, before), last(cell, after)}}
	n := cell.Parent
	for range 2 { // its row, and the rows that are together
		if n == nil || n.Data == "table" {
			break
		}
		e[0] = [2]bool{e[0][0] && last(n, before), e[0][1] && last(n, after)}
		n = n.Parent
	}
	return e
}

// rims is how wide the borders of an element are, in px.
type rims struct{ top, right, bottom, left float64 }

// rim is how wide the border beside the padding p is, and 0 for a length that is no padding.
func (c *computed) rim(p prop) float64 {
	switch p {
	case pPadTop:
		return c.rims.top
	case pPadRight:
		return c.rims.right
	case pPadBottom:
		return c.rims.bottom
	case pPadLeft:
		return c.rims.left
	}
	return 0
}

// rimBy is how fast that moves with the window.
func (c *computed) rimBy(p prop) rates {
	line, ok := lineProps[p]
	if !ok {
		return rates{}
	}
	style, by := c.own[line[1]], rates{}
	if style == "" || style == "none" || style == "hidden" {
		return by
	}
	if v := c.own[line[0]]; v != "" {
		by = c.rateOf(v, rates{}, false, true)
	}
	if style == mayDraw {
		by = by.plus(less(c.rim(p)))
	}
	return by
}
