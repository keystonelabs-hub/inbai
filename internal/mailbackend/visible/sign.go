// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// This file reads the styles of the sign before a part of a list. In a browser that sign
// stands on the first line of the part, and makes it higher when its letters are larger.

// mostSigns is how many sizes and line heights of such signs are read.
const mostSigns = 8

// signRules is what the ::marker rules of a message say, whatever part of a list they are for.
type signRules struct {
	read  bool    // there is one
	own   bool    // one writes signs of its own
	odd   bool    // one can make them any height
	other bool    // one says which sign it is, or that there is none
	long  bool    // one can make them any width
	wide  float64 // the width of the widest such sign, for letters of 1 px
	sizes []pval
	lines []pval
}

// add notes the rule with the declarations decls, which body holds.
func (s *signRules) add(decls []decl, body string) {
	note := func(to *[]pval, v string) {
		if v := (pval{v: v, set: true}); !slices.Contains(*to, v) {
			*to = append(*to, v)
		}
		s.odd = s.odd || len(*to) > mostSigns
	}
	s.read = true
	for _, d := range decls {
		switch d.p {
		case pFontSize:
			note(&s.sizes, d.v)
		case pLineHeight:
			note(&s.lines, d.v)
		}
	}
	for _, part := range extractContent(body).parts {
		if s.own = true; part.kind == partAttr || part.kind == partUnknown && part.style == "" || part.kind == partText && !plainSign(part.text) {
			s.odd = true
		}
	}
	s.widen(extractContent(body))
}

// widen notes how wide the sign in content is.
func (s *signRules) widen(content addedContent) {
	var em float64
	s.other = s.other || content.kind != addedUnset
	for _, part := range content.parts {
		switch {
		case part.kind == partCounter && (part.style == "" || part.style == "decimal" || part.style == "decimal-leading-zero"):
			em += 4 * 0.75
		case part.kind == partCounter && (part.style == "lower-alpha" || part.style == "upper-alpha" || part.style == "lower-latin" || part.style == "upper-latin"):
			em += 3 * 1.3
		case part.kind != partText || utf8.RuneCountInString(part.text) > maxAddedChars:
			s.long = true
		default:
			for _, r := range part.text {
				w, ok := widest(r, true)
				em, s.long = em+w, s.long || !ok
			}
		}
	}
	s.wide = max(s.wide, em)
}

// signWidth is how much room the sign before c takes on its first line, as insideMarker has
// it, with the styles the message has for such signs.
func (c *computed) signWidth(tag string) (w float64, by rates, unsure bool) {
	w, by, unsure = c.insideMarker(tag)
	if unsure || c.sheet == nil || !c.sheet.signs.read || !c.isListItem(tag) || c.listPos == listPosOutside {
		return w, by, unsure
	}
	s, most := &c.sheet.signs, c.font
	for _, v := range s.sizes {
		px, unknown, _, _ := fontSize("", v, c)
		if unknown {
			return 0, rates{}, true
		}
		most = max(most, px)
	}
	if c.font > 0 {
		w, by = w*most/c.font, by.times(most/c.font, most/c.font)
	}
	if s.own {
		w = max(w, s.wide*most)
	}
	if s.other || len(s.sizes) > 0 { // the rule can be for another list
		by[2].lo -= w
	}
	return w, by, s.long || c.listPos == listPosUnsure
}

// plainSign is true for letters and signs that a usual font has. The fonts for some other
// scripts have much higher lines.
func plainSign(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		return r >= 0x300 && r < 0x2000 || r >= 0x2C00 && r != 0xFE0F && (r < 0x1F000 || r >= 0x1FB00)
	})
}

// signRoom is how much higher the first line of c can be, a part of a list, for the sign
// before it.
func (c *computed) signRoom(tag string) (more float64) {
	if c.sheet == nil || !c.isListItem(tag) {
		return 0
	}
	s, high := &c.sheet.signs, c.lineHeight()
	text, written := strings.CutPrefix(c.listType, "str:")
	own := s.own
	if written && strings.ContainsFunc(text, func(r rune) bool { return r >= 0x80 }) {
		if own = true; !plainSign(text) {
			return unknownPx
		}
	}
	switch {
	case !own && (!s.read || c.listType == "none"):
		return 0
	case s.odd:
		return unknownPx
	}
	// Firefox makes a line with a sign before it a little higher.
	if more = min(c.font, 16) / 8; c.lineSaid {
		more = c.font / 32
	}
	most, base := c.font, more
	sizes := []float64{c.font}
	for _, v := range s.sizes {
		px, unknown, _, _ := fontSize("", v, c)
		if unknown {
			return unknownPx
		}
		sizes, most = append(sizes, px), max(most, px)
	}
	for _, size := range sizes {
		line := high
		if !c.lineSaid {
			line = max(high, size*max(1.3, high/max(c.font, 1)))
		} else if c.lineTimes > 0 {
			line = c.lineTimes * size
		}
		more = max(more, base+c.taller(size, line))
		for _, v := range s.lines {
			switch l, ok := evalLength(v.v, lenCtx{size, size, c.rem, c.win}); {
			case v.v == "normal" || v.v == "initial":
				line = 1.3 * size
			case globalWords[v.v]:
			case !ok:
				return unknownPx
			default:
				line = l.v
			}
			more = max(more, base+c.taller(size, line))
		}
	}
	if own && !c.lineSaid { // it can come from a font with higher lines
		if more += most / 2; len(c.sheet.faces) > 0 {
			return unknownPx
		}
	}
	return more
}

// taller is how much higher a line of c gets with letters of that size in it, which have lines
// of that height. They reach further up or down when they have another size.
func (c *computed) taller(size, line float64) float64 {
	return max(0, line-c.lineHeight()+math.Abs(size-c.font)/2)
}
