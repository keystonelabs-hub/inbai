// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Without a doctype, a browser reads a message the way old pages are read. A table then does not
// take over the size and the weight of the letters around it, nor how high their lines are and
// where they go. And a line is only as high as what is on it, not as high as the block asks for.
// Another mail app puts the same message in a page of its own that has a doctype. So a message
// that has none, and a box that cuts off what is in it, is read in both ways, and only the text
// that is seen in both is kept.
//
// The doctypes that many mails still have, those of HTML 4.01 and XHTML 1.0 for pages on their
// way to the new rules, are in between: a line is as low as in an old page, and a table takes over
// what is around it as in a new one. The second reading of such a message changes only the lines.

// startAgain gives a table the letters and lines of the page, where no style of its own says them.
func (p *props) startAgain() {
	for _, pr := range [...]prop{pFontSize, pFontWeight, pFontStyle, pLineHeight, pWhiteSpace, pTextAlign} {
		if v := &p[pr]; !v.set || strings.HasPrefix(v.v, "revert") {
			v.v, v.set = "initial", true
		}
	}
}

// piece is a part of a text node that is in the text, from at on.
type piece struct {
	at int
	n  *html.Node
	part
}

// say notes a piece of text that is about to be written.
func (w *writer) say(p piece) {
	if w.keeps {
		w.said = append(w.said, p)
	}
}

// unseenIn is what w has in its text and old does not, together with what is in off.
func (w *walker) unseenIn(old *walker, off offPage) (all offPage, more bool) {
	if !w.m.pay((len(w.out.said) + len(old.out.said)) / 4) {
		return off, false
	}
	seen := map[*html.Node][]part{}
	for _, p := range old.out.said {
		seen[p.n] = append(seen[p.n], p.part)
	}
	all = offPage{}
	add := func(n *html.Node, from, to int) {
		if from < to && visibleText(n.Data[from:to]) {
			all[n], more = append(all[n], part{from, to}), true
		}
	}
	for _, p := range w.out.said {
		in, from := seen[p.n], p.from
		for len(in) > 0 && in[0].to <= from {
			in = in[1:]
		}
		for ; len(in) > 0 && in[0].from < p.to; in = in[1:] {
			add(p.n, from, in[0].from)
			from = max(from, in[0].to)
			if from >= p.to {
				break
			}
		}
		seen[p.n] = in
		add(p.n, from, p.to)
	}
	cut := map[*html.Node]bool{}
	for _, n := range w.unseen {
		cut[n] = true
	}
	for _, n := range old.unseen {
		if !cut[n] {
			all[n], more = nil, true
		}
	}
	if !more {
		return off, false
	}
	for n, parts := range off {
		all[n] = append(all[n], parts...)
		slices.SortFunc(all[n], func(a, b part) int { return a.from - b.from })
	}
	return all, true
}
