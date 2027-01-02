// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	keyBytes = 8 // of the text a unit starts with, to find it in another view
	// A piece of text that is found in another place than the one before it, and that has
	// fewer than shortPiece letters, is scattered. When a page has more than maxScattered of
	// them, none is taken as shown: the words are there, but a person does not read them
	// together.
	maxScattered = 2
	shortPiece   = 32

	nearLines = 3 // how far to look for the line that the other view shows more or less of

	leftOut = "[…]" // stands for the cells left out of a line of a table, or words left out of a line
)

// page is the text of a message part in one view, made to be compared with the same part
// in another view. The address of a link is not on the page, because a person does not
// see it: neither view can use one to vouch for words in the other.
type page struct {
	lines []pageLine
	// units are the pieces of text that stand alone: a line, or a table cell on a line.
	// Text is their letters after each other, in lower case and without white space and
	// lone separators, so that the same words match however they are broken into lines.
	units  []unit
	text   []byte
	images int // links that show only an image
}

// pageLine is a line of the text, or one cell of it when it has more.
type pageLine struct {
	text string
	end  byte // what comes after it: a line break or a tab
	like int  // the line that this one stays or goes with
	lone bool
	gone bool
	// Another view has a cell on this line, next to this one, that is not on the page.
	lostBefore, lostAfter bool
	// This line lost a word to a layout clip in flow.go (so different view widths may clip at
	// different word boundaries while leaving the same visible tail).
	clipped bool
	gap     int // where words that only one of the views shows were left out of text, plus one
}

type unit struct{ start, line int }

// notSeparator is false for what stands between links, which often is hidden on a phone.
func notSeparator(r rune) bool { return r != '|' && !unicode.IsPunct(r) }

// address is where the address of a link is in the text of a writer.
type address struct {
	start, end int
	image      bool // the link shows an image and no text
}

func newPage(out *writer) *page {
	p := &page{}
	off, words := 0, -1
	addrs, clips := out.addrs, out.clips
	for raw := range strings.SplitAfterSeq(string(out.b)+"\n", "\n") {
		for raw := range strings.SplitAfterSeq(raw, "\t") {
			if raw == "" {
				continue
			}
			end := raw[len(raw)-1]
			raw = raw[:len(raw)-1]
			at := len(p.lines)
			line, _ := Clean(raw)
			lineClipped := false
			for len(clips) > 0 && clips[0].start < off+len(raw) {
				if clips[0].end >= off {
					lineClipped = true
				}
				clips = clips[1:]
			}
			p.lines = append(p.lines, pageLine{text: line, end: end, like: at, clipped: lineClipped})
			var shown strings.Builder
			from, images, labels := 0, 0, 0
			for ; len(addrs) > 0 && addrs[0].start < off+len(raw); addrs = addrs[1:] {
				a := addrs[0]
				shown.WriteString(raw[from:a.start-off] + " ")
				from = a.end - off
				if a.image {
					images++
				} else {
					labels++
				}
			}
			shown.WriteString(raw[from:])
			off += len(raw) + 1
			p.images += images
			start := len(p.text)
			text, _ := Clean(shown.String())
			for word := range strings.FieldsSeq(text) {
				if strings.IndexFunc(word, notSeparator) < 0 {
					continue
				}
				for _, r := range word {
					p.text = utf8.AppendRune(p.text, unicode.ToLower(r))
				}
			}
			switch {
			case len(p.text) > start:
				p.units = append(p.units, unit{start, at})
				words = at
			case images > 0:
				p.lines[at].lone = true
			case labels > 0 && words >= 0:
				p.lines[at].like = words // the text of the link is on that line
			}
		}
	}
	return p
}

// end returns the index in text after unit i.
func (p *page) end(i int) int {
	if i+1 < len(p.units) {
		return p.units[i+1].start
	}
	return len(p.text)
}

func (p *page) unit(i int) string { return string(p.text[p.units[i].start:p.end(i)]) }

// key is the text that unit i starts with. ok is false near the end of the page.
func (p *page) key(i int) (k [keyBytes]byte, ok bool) {
	return k, copy(k[:], p.text[p.units[i].start:]) == keyBytes
}

// sameLine is true when unit i and the one after it are cells on one line.
func (p *page) sameLine(i int) bool {
	for at := p.units[i].line; at < p.units[i+1].line; at++ {
		if p.lines[at].end == '\n' {
			return false
		}
	}
	return true
}

// keep drops the lines of p whose words are not all in q, the page in another view. Each
// piece of text in q vouches for one in p. steps pays for the work.
func (p *page) keep(q *page, steps *int) {
	used := make([]bool, len(q.units))
	whole := map[string][]int{}
	starts := map[[keyBytes]byte][]int{}
	for j := range q.units {
		whole[q.unit(j)] = append(whole[q.unit(j)], j)
		if k, ok := q.key(j); ok {
			starts[k] = append(starts[k], j)
		}
	}
	*steps -= len(p.units) + len(q.units) + (len(p.text)+len(q.text))/16

	next := 0 // the unit of q after the last one found
	// match compares p from unit i with q from unit j. The same text can be split into units
	// in another way, so a match ends where a unit ends in both.
	match := func(i, j int) (iEnd, jEnd int) {
		a, b := p.units[i].start, q.units[j].start
		for ii, jj := i, j; ii < len(p.units) && jj < len(q.units) && !used[jj]; {
			n := min(p.end(ii)-a, q.end(jj)-b)
			*steps -= 1 + n/16
			if string(p.text[a:a+n]) != string(q.text[b:b+n]) {
				break
			}
			a, b = a+n, b+n
			pEnd, qEnd := a == p.end(ii), b == q.end(jj)
			if pEnd {
				ii++
			}
			if qEnd {
				jj++
			}
			if pEnd && qEnd {
				iEnd, jEnd = ii, jj
			}
		}
		return iEnd, jEnd
	}
	find := func(i int) (iEnd, j, jEnd int) {
		if next < len(q.units) && !used[next] {
			if iEnd, jEnd = match(i, next); iEnd > 0 {
				return iEnd, next, jEnd
			}
		}
		k, _ := p.key(i)
		for _, list := range [][]int{whole[p.unit(i)], starts[k]} {
			for _, later := range []bool{true, false} {
				for _, j := range list {
					if *steps--; *steps < 0 {
						return 0, 0, 0
					}
					if used[j] || (j >= next) != later {
						continue
					}
					if iEnd, jEnd = match(i, j); iEnd > 0 {
						return iEnd, j, jEnd
					}
				}
			}
		}
		// If both views clipped words off the same line (e.g. a percent offset in a
		// max-width card shrinks on a narrow screen), keep the exact visible tail suffix
		// shared by both views when it matches on a word boundary.
		if p.lines[p.units[i].line].clipped {
			pt := strings.Join(strings.Fields(strings.ToLower(p.lines[p.units[i].line].text)), " ")
			pu := p.unit(i)
			for j := next; j < len(q.units); j++ {
				if *steps--; *steps < 0 {
					return 0, 0, 0
				}
				if used[j] || !q.lines[q.units[j].line].clipped {
					continue
				}
				qu := q.unit(j)
				if len(pu) >= len(qu) || !strings.HasSuffix(qu, pu) {
					continue
				}
				qt := strings.Join(strings.Fields(strings.ToLower(q.lines[q.units[j].line].text)), " ")
				if pt != "" && strings.HasSuffix(qt, " "+pt) {
					return i + 1, j, j + 1
				}
			}
		}
		// If one view left a run of words out of the line and the other did not, keep what both have
		// and say where it was.
		at := &p.lines[p.units[i].line]
		mine := strings.Join(strings.Fields(at.text), " ")
		for j := next; j < min(len(q.units), next+nearLines); j++ {
			other := &q.lines[q.units[j].line]
			if used[j] || !at.clipped && !other.clipped {
				continue
			}
			theirs := strings.Join(strings.Fields(other.text), " ")
			if *steps -= 1 + (len(mine)+len(theirs))/16; *steps < 0 {
				return 0, 0, 0
			}
			if at.gap > 0 && theirs == mine {
				return i + 1, j, j + 1
			}
			short, long := mine, theirs
			if len(short) > len(long) {
				short, long = long, short
			}
			if gap := gapIn(short, long); gap > 0 && (at.gap == 0 || at.gap == gap && short == mine) {
				at.text, at.gap = short, gap
				return i + 1, j, j + 1
			}
		}
		return 0, 0, 0
	}
	drop := func(from, to int) {
		for i := from; i < to; i++ {
			p.lines[p.units[i].line].gone = true
		}
	}
	var runs, found []run
	for i := 0; i < len(p.units) && *steps >= 0; {
		iEnd, j, jEnd := find(i)
		if iEnd == 0 {
			drop(i, i+1)
			i++
			continue
		}
		found = append(found, run{i, iEnd, j, jEnd})
		if j == next && len(runs) > 0 {
			last := &runs[len(runs)-1]
			last.iEnd, last.jEnd = iEnd, jEnd
		} else {
			runs = append(runs, run{i, iEnd, j, jEnd})
		}
		for ; j < jEnd; j++ {
			used[j] = true
		}
		i, next = iEnd, jEnd
	}
	for _, r := range found {
		if j := r.j - 1; j >= 0 && !used[j] && q.sameLine(j) {
			p.lines[p.units[r.i].line].lostBefore = true
		}
		if j := r.jEnd; j < len(q.units) && !used[j] && q.sameLine(j-1) {
			p.lines[p.units[r.iEnd-1].line].lostAfter = true
		}
	}
	if lost := scattered(runs, q); len(lost) > maxScattered {
		for _, r := range lost {
			drop(r.i, r.iEnd)
		}
	}
	images := q.images
	for i := range p.lines {
		if p.lines[i].lone {
			images--
			p.lines[i].gone = p.lines[i].gone || images < 0
		}
	}
}

// gapIn returns where long has one run of words that short does not have, plus one, or 0 when that is
// not the only thing it has more.
func gapIn(short, long string) int {
	if short == "" || len(short) >= len(long) {
		return 0
	}
	at := 0 // where the first word starts that is not the same
	for i := 0; i < len(short) && short[i] == long[i]; i++ {
		if short[i] == ' ' {
			at = i + 1
		}
	}
	if strings.HasPrefix(long, short+" ") {
		return len(short) + 1
	}
	if rest := short[at:]; !strings.HasSuffix(long, " "+rest) {
		return 0
	}
	return at + 1
}

// run is text that stands together in two views: units i to iEnd of the page, and j to jEnd
// of the other one.
type run struct{ i, iEnd, j, jEnd int }

// scattered returns the short runs that q has in another place. Two runs next to each other
// that only changed places are not among them: a phone often shows a picture's text below
// it and a desktop above it.
func scattered(runs []run, q *page) (out []run) {
	next := 0
	for k := 0; k < len(runs); k++ {
		r := runs[k]
		switch {
		case r.j == next:
		case k+1 < len(runs) && runs[k+1].j == next && runs[k+1].jEnd == r.j:
			k++
		// The letters are counted in q. In the page itself, text that q does not have can
		// stand inside the run.
		case q.end(r.jEnd-1)-q.units[r.j].start < shortPiece:
			out = append(out, r)
		}
		next = r.jEnd
	}
	return out
}

// result returns the lines that are left. dropped is true when one is not. A line of a
// table that lost a cell says where, so that what is left does not read as a sentence.
func (p *page) result() (text string, dropped bool) {
	var b strings.Builder
	var row []string // the cells of the line so far
	words := false   // one of them has text
	mark := func() {
		dropped = true
		if len(row) == 0 || row[len(row)-1] != leftOut {
			row = append(row, leftOut)
		}
	}
	for _, l := range p.lines {
		if l.gap > 0 {
			dropped = true
			l.text = strings.TrimSpace(strings.TrimSpace(l.text[:l.gap-1]) + " " + leftOut + " " + l.text[l.gap-1:])
		}
		if p.lines[l.like].gone {
			mark()
		} else {
			if l.lostBefore {
				mark()
			}
			row, words = append(row, l.text), words || l.text != ""
			if l.lostAfter {
				mark()
			}
		}
		if l.end == '\n' {
			if words {
				b.WriteString(strings.Join(row, "\t"))
			}
			b.WriteByte('\n')
			row, words = row[:0], false
		}
	}
	return tidy(b.String()), dropped
}
