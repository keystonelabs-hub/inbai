// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Text in the middle or at the end of its box stands at another place than the letters are
// counted from. Only the last word of a line can stand at the very end of the box. When the
// words are on one line, those before the last stand as much further to the left as the words
// after them are wide.

// narrower is how many times its width a word in a font that is not known takes at least.
const narrower = 0.8

// aligned is a line of text that goes to the middle or the end of its box.
type aligned struct {
	on           bool
	s            string // the part of the text that is not passed yet
	size         int    // how long the text is
	push         float64
	at, least    float64 // the middle or the end of the line, and what middle is at least
	before, last float64 // how wide the words before the one here are at most, and that one at least
	here         float64 // how wide the one here is at most, with the space after it
	after, long  float64 // how wide the words after them are at least, and all of them at most
	set          families
	split        bool    // the word here can be in more than one part
	gap, wideGap float64 // the space between two words, at least and at most
	low          float64 // how wide all the words are in narrow letters: see putAtEnd
}

// ends is true when text n with the style c is the last on its line: a line ends after it, or
// its box does.
func (w *walker) ends(n *html.Node, c *computed) bool {
	next := n.NextSibling
	if next == nil {
		return c.lineLast || n.Parent != nil && layoutOf(n.Parent.Data, c.own[pDisplay]) != layoutInline
	}
	if next.Type != html.ElementNode || next.Data != "br" {
		return false
	}
	br, ok := w.styled(next, c)
	return ok && br.own[pDisplay] == "" && !br.outOfFlow() && !br.floats()
}

// align sets up the line of the text s, which starts where a line starts and goes to at.
func (f *flow) align(s string, c *computed, at float64) (l aligned) {
	if f.push == 0 || f.line != 0 || f.x > f.from() || len(f.floats) > 0 || f.longer > 0 || f.figure != nil ||
		c.indented || c.scaled || c.space != spaceNormal || c.spacing < 0 || c.wordSpace < 0 ||
		c.facing.own != leftToRight && (!f.fits || !c.keepsOrder(s)) || c.facing.own == leftToRight && (f.rtl || c.rtl) ||
		c.facing.letters || c.facing.turned || at+max(0, f.relX) <= min(f.cut.right, f.wideCutX) {
		return l
	}
	l = aligned{on: true, s: s, size: len(s), push: f.push, at: at, set: c.inTable()}
	l.gap, l.wideGap = c.font/5, c.font/4*wideLetters+c.wordSpace
	if c.typeface.mono {
		l.wideGap = max(l.wideGap, monoWidth*c.font+c.wordSpace)
	}
	if l.set != 0 {
		var e extent
		l.gap = c.gaps(l.set, &e)
		l.wideGap = slices.Max(e.gap[:])
	}
	last := 0.0
	for word := range strings.FieldsFuncSeq(s, isCSSSpace) {
		lo, hi := l.word(word, c)
		l.low += c.lowest(word) + c.font/4
		l.after, l.long, last = l.after+lo+l.gap, l.long+hi+l.wideGap, lo+l.gap
	}
	// In a box that is narrower than it is taken to be, the words are on more lines, and no line
	// is longer than all of them.
	if (f.tight || f.hazy) && !f.fits || l.long > f.width {
		l.least = f.from() + l.long
	}
	if !f.closed && !isCSSSpace(rune(s[len(s)-1])) { // what comes next can take the last word to the line below
		l.after -= last
	}
	return l
}

// keepsOrder is true for text in a box that goes from right to left when its words still follow each
// other from left to right.
func (c *computed) keepsOrder(s string) bool {
	if !c.rtl || c.facing.own != rightToLeft || c.sheet == nil || c.sheet.reorders {
		return false
	}
	s = strings.TrimFunc(s, isCSSSpace)
	letter := func(b byte) bool { return b|0x20 >= 'a' && b|0x20 <= 'z' }
	return s != "" && letter(s[0]) && letter(s[len(s)-1]) && !strings.ContainsFunc(s, func(r rune) bool { return r >= 0x80 })
}

func isCSSSpace(r rune) bool { return r < 0x80 && cssSpace(byte(r)) }

// word is how wide a word is at least and at most.
func (l *aligned) word(s string, c *computed) (lo, hi float64) {
	if l.set != 0 {
		var e extent
		if _, known := c.widths(s, 0, true, l.set, &e); known == len(s) {
			return max(0, e.lo), max(0, e.most())
		}
	}
	for _, r := range s {
		lo += c.typeface.least(runeWidth(r)) * c.font * narrower
	}
	return lo, c.oneLine(s, 0, 0)
}

// middle is how far to the right the middle of the word at start can be, or of a part of a word,
// which is width wide. Words are asked for in their order.
func (l *aligned) middle(start int, width float64, c *computed) float64 {
	for l.s != "" && l.size-len(l.s) <= start {
		l.s = strings.TrimLeftFunc(l.s, isCSSSpace)
		if l.size-len(l.s) > start {
			break
		}
		end := strings.IndexFunc(l.s, isCSSSpace)
		if end < 0 {
			end = len(l.s)
		}
		split := pieceLen(l.s[:end]) < end || strings.ContainsFunc(l.s[:end], func(r rune) bool { return runeWidth(r) == wideRune })
		lo, hi := l.word(l.s[:end], c)
		l.before, l.here, l.last, l.after, l.s = l.before+l.here, hi+l.wideGap, lo, l.after-lo-l.gap, l.s[end:]
		l.split = split
	}
	mid := l.at + l.before*(1-l.push) + l.last*(0.5-l.push) - max(0, l.after)*l.push
	if l.split { // it can be the last part
		mid += max(0, l.here-width) / 2
	}
	return max(mid, l.least)
}
