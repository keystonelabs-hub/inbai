// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

// This file reads text whose white-space or text-wrap is set through var(). Which value it
// has is not known here, only which ones it can have. The text is laid out in each of those
// ways, and what is cut off in one of them is left out.

// nWays is how many ways there are: three to treat spaces, with lines that wrap or do not.
const nWays = 6

// way is the way in which c treats spaces and lines, as one bit of computed.ways.
func (c *computed) way() uint8 {
	at := 2 * c.space
	if c.nowrap {
		at++
	}
	return 1 << at
}

// otherWays returns the ways an element may have besides its own when its white-space has the
// value v. from holds the ways it has without it, which are also those it has when the
// variable in v has no valid value.
func otherWays(from uint8, v string) uint8 {
	from |= 1 << (2 * spaceNormal)
	switch v {
	case opaqueMore:
		return from
	case opaqueLine:
		return lineWays(from, true, true)
	case opaqueSpace:
		return from | 1<<(2*spacePre)
	case opaqueValue:
		return lineWays(from|1<<(2*spacePre), true, true)
	}
	return 0
}

// lineWays returns the ways in from with lines that wrap, that do not, or both.
func lineWays(from uint8, wrap, nowrap bool) (ways uint8) {
	const wraps = 1 | 1<<2 | 1<<4
	from = (from | from>>1) & wraps
	if wrap {
		ways = from
	}
	if nowrap {
		ways |= from << 1
	}
	return ways
}

// anyWay is text for a style that may treat spaces and lines in more than one way.
func (f *flow) anyWay(s string, c *computed, emit func(piece string, shown bool)) {
	ways := c.ways &^ c.way()
	if ways == 0 {
		f.text(s, c, emit)
		return
	}
	cut, others := make([]bool, len(s)), make([]flow, 0, nWays)
	for i := range uint8(nWays) {
		if ways&(1<<i) == 0 {
			continue
		}
		g, as, at := *f, *c, 0
		g.lines, g.mixed = nil, true
		as.space, as.nowrap = i/2, i%2 == 1
		var note func(string, bool)
		if emit != nil {
			note = func(piece string, shown bool) {
				for range len(piece) {
					cut[at] = cut[at] || !shown
					at++
				}
			}
		}
		g.text(s, &as, note)
		f.late = f.late || g.late
		others = append(others, g)
	}
	at := 0
	var show func(string, bool)
	if emit != nil {
		show = func(piece string, shown bool) {
			from := 0
			for i := 1; i <= len(piece); i++ {
				if i == len(piece) || cut[at+i] != cut[at+from] {
					emit(piece[from:i], shown && !cut[at+from])
					from = i
				}
			}
			at += len(piece)
		}
	}
	f.mixed = true
	f.text(s, c, show)
	// What comes next stands somewhere between where it does after each of them.
	for i := range others {
		g := &others[i]
		dx, dy := g.x-f.x, g.y-f.y
		f.xBy = f.xBy.or(g.xBy.plus(rates{2: {dx, dx}}))
		f.yBy = f.yBy.or(g.yBy.plus(rates{2: {dy, dy}}))
	}
}
