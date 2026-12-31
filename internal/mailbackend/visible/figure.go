// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
)

// This file reads the shapes that do not fill the smallest box around them: a circle, an ellipse
// and a polygon. A word in an empty corner of that box is not seen.
//
// A polygon counts as showing nothing when it is less than half full, or when its sides cross or
// touch, for then it can have a hole in it.

const (
	// maxPoints is how many points a polygon can have. Each side is compared with every other one.
	maxPoints = 128
	// leastFull is the part of the box around a polygon that it fills at least. A triangle fills half.
	leastFull = 0.49
	// sidesPerStep is how many sides are compared in one step of work.
	sidesPerStep = 16
)

type point struct{ x, y float64 }

// slanted is true for a shape with sides that are not those of a box.
func (s *shape) slanted() bool {
	return s.known && !s.none && (s.name == "polygon" || s.name == "circle" || s.name == "ellipse")
}

// work is what it takes to read the shape in a box, in steps.
func (s *shape) work() int {
	n := len(s.points[0])
	if s.none || s.checked {
		return n
	}
	return n + 4*n*n/sidesPerStep
}

// look checks the form of a polygon whose points are all in one unit, such as percent: it is
// the same in every box.
func (s *shape) look() {
	at := make([]point, len(s.points[0]))
	for i, places := range s.points {
		unit := ""
		for k, v := range places {
			n := numberEnd(v, 0)
			if n == 0 {
				return
			}
			number, _ := readNumber(v[:n])
			if number != 0 {
				if unit != "" && unit != v[n:] {
					return
				}
				unit = v[n:]
			}
			if i == 0 {
				at[k].x = number
			} else {
				at[k].y = number
			}
		}
	}
	s.checked, s.none = true, !full(at)
}

// full is true for a polygon that fills about half of the box around it or more, and whose sides
// meet only where one ends and the next one starts.
func full(at []point) bool {
	at = slices.Compact(slices.Clone(at))
	for len(at) > 1 && at[0] == at[len(at)-1] {
		at = at[:len(at)-1]
	}
	n := len(at)
	if !(partOfBox(at) >= leastFull) {
		return false
	}
	for i, a := range at {
		b, c := at[(i+1)%n], at[(i+2)%n]
		if turn(a, b, c) == 0 && (b.x-a.x)*(c.x-b.x)+(b.y-a.y)*(c.y-b.y) < 0 { // it goes back the way it came
			return false
		}
		for j := i + 2; j < n && j-i < n-1; j++ {
			if meet(a, b, at[j], at[(j+1)%n]) {
				return false
			}
		}
	}
	return true
}

// partOfBox is how much of the box around a polygon it fills. A box without a size counts as empty.
func partOfBox(at []point) float64 {
	area, least, most := 0.0, at[0], at[0]
	for i, a := range at {
		b := at[(i+1)%len(at)]
		area += a.x*b.y - b.x*a.y
		least, most = point{min(least.x, a.x), min(least.y, a.y)}, point{max(most.x, a.x), max(most.y, a.y)}
	}
	if area == 0 {
		return 0
	}
	return math.Abs(area) / 2 / ((most.x - least.x) * (most.y - least.y))
}

// turn is above 0, below 0 or 0 when the way from a to c by b turns to one side, to the other
// or goes straight on.
func turn(a, b, c point) float64 {
	v := (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x)
	if math.Abs(v) <= 1e-9*(math.Abs(b.x-a.x)+math.Abs(b.y-a.y))*(math.Abs(c.x-a.x)+math.Abs(c.y-a.y)) {
		return 0
	}
	return v
}

// meet is true when the lines from a to b and from c to d have a point together.
func meet(a, b, c, d point) bool {
	if max(a.x, b.x) < min(c.x, d.x) || max(c.x, d.x) < min(a.x, b.x) || max(a.y, b.y) < min(c.y, d.y) || max(c.y, d.y) < min(a.y, b.y) {
		return false
	}
	return turn(a, b, c)*turn(a, b, d) <= 0 && turn(c, d, a)*turn(c, d, b) <= 0
}

// corners are the points of a polygon in the box b, from the corner of that box.
func (t *trim) corners(b frame) (at []point, ok bool) {
	c, in := t.of, b.all()
	if t.said.box != "" {
		in = c.boxSides(t.said.box, t.tag, b)
	}
	r := shapeReader{c: c, wide: in.right.minus(in.left), high: in.bottom.minus(in.top), ok: true}
	r.wide.px, r.high.px = max(0, r.wide.px), max(0, r.high.px)
	at = make([]point, len(t.said.points[0]))
	for i := range at {
		at[i] = point{in.left.px + r.place(t.said.points[0][i], r.wide).px, in.top.px + r.place(t.said.points[1][i], r.high).px}
	}
	return at, r.ok
}

// fills is false for a polygon that shows nothing in a box of the size that this one has, or in any
// of the sizes that it is likely to have. h is what is known of that, or nil.
func (t *trim) fills(h *found) bool {
	if !t.said.slanted() || t.said.name != "polygon" || t.said.checked {
		return true
	}
	c := t.of
	wides, highs := []tall{t.wide}, t.highs(h)
	if math.IsInf(t.wide.px, 1) {
		wides = t.widths(h)
	}
	for _, w := range []tall{wides[0], wides[len(wides)-1]} {
		for _, high := range []tall{highs[0], highs[len(highs)-1]} {
			w.px = max(w.px, c.font)
			if at, ok := t.corners(frame{w, high}); ok && full(at) {
				return true
			}
		}
	}
	return false
}

// figure is a shape that a word has to be in to be seen.
type figure struct {
	points []point // of a polygon
	center point   // of a circle or an ellipse
	reach  point   // how far that goes from there to the side and down
	end    float64 // where a line in it ends at most, when what is in the box makes it as wide as it is
	also   *figure // the same shape in a box of another size that this one can have, or nil
	outer  *figure // the one around it
}

// figure is the shape in the box that starts at f.x and y, and the ones around it. When the size of
// the box is not known, it is the shape in each of the sizes that it is likely to have. h is what is
// known of that. It is nil when the box is read for the first time, and then there is no figure yet.
func (t *trim) figure(f *flow, y float64, h *found) *figure {
	c := t.of
	if !t.said.slanted() || h == nil && (c.minH < c.maxH || math.IsInf(t.wide.px, 1)) {
		return f.figure
	}
	wides, highs, end := []tall{t.wide}, t.highs(h), infinite
	if math.IsInf(t.wide.px, 1) {
		if h.fits && h.wide.px > 0 {
			wides, end = []tall{h.wide}, f.x+h.wide.px-c.pad(pPadRight)
		} else { // what is in it can also make it wider than the room it has
			wides = append(t.widths(h), tall{px: c.wide + c.pad(pPadLeft) + c.pad(pPadRight)}, tall{px: mailWidth}, tall{px: 2 * mailWidth})
		}
	}
	x := f.x + f.moved.x
	var fig *figure
	add := func(x float64, wide, high tall) bool {
		g := t.drawn(x, y+f.moved.y, frame{wide, high})
		if g != nil {
			g.also, fig = fig, g
		}
		return g != nil
	}
	for _, wide := range wides {
		for _, high := range highs {
			if !add(x, wide, high) {
				return f.figure
			}
			if more := max(c.extra, c.extraLeft); more > 0 {
				left := x
				if c.extraLeft > 0 { // its right side stays where it is
					left -= more
				}
				if !add(left, tall{px: wide.px + more}, high) {
					return f.figure
				}
			}
		}
	}
	f.kept, fig.outer, fig.end = f.moved, f.figure, end
	return fig
}

// highs are the heights that the box can have.
func (t *trim) highs(h *found) []tall {
	c := t.of
	switch {
	case c.minH >= c.maxH:
		return []tall{{px: c.minH}}
	case h.known():
		return []tall{h.high}
	}
	return steps(max(c.minH, c.pad(pPadTop)+c.pad(pPadBottom)+c.lineHeight()), 2*mailWidth)
}

// drawn is the shape in the box b, which starts at x and y, or nil when it is a box too.
func (t *trim) drawn(x, y float64, b frame) *figure {
	if t.said.name != "polygon" {
		s := t.sides(b)
		return &figure{
			center: point{x + (s.left.px+s.right.px)/2, y + (s.top.px+s.bottom.px)/2},
			reach:  point{(s.right.px - s.left.px) / 2, (s.bottom.px - s.top.px) / 2},
		}
	}
	at, ok := t.corners(b)
	if !ok || partOfBox(at) > 0.999 { // it is a box, and its sides say all
		return nil
	}
	for i := range at {
		at[i].x, at[i].y = at[i].x+x, at[i].y+y
	}
	return &figure{points: at}
}

// longLine is how much of the text after a word is looked at for where its line ends, in bytes.
const longLine = 200

// middleOf is where the middle of a word that is wide px wide and stands at x is, with the text
// from there on in s, when its line goes to the middle or the right of the box.
func (f *flow) middleOf(s string, x, wide float64, c *computed) float64 {
	end := min(f.end, f.figure.end)
	return x + wide/2 + f.push*max(0, end-x-c.spread(s[:min(len(s), longLine)]))
}

// nearFigure is how far above or below a shape the middle of a word can be that is still seen.
const nearFigure = 3

// inFigure is true when what is laid out around x and y is drawn in the shapes around it.
func (f *flow) inFigure(x, y float64) bool {
	in := func(by point) bool {
		return f.figure.has(point{x + by.x, y + by.y - nearFigure}) || f.figure.has(point{x + by.x, y + by.y + nearFigure})
	}
	return f.figure == nil || in(f.moved) && (f.kept == f.moved || in(f.kept))
}

// cost is what it takes to look for text of size bytes in the figure, in steps.
func (g *figure) cost(size int) (steps int) {
	for ; g != nil; g = g.outer {
		for o := g; o != nil; o = o.also {
			steps += 1 + size/64*(4+len(g.points)/4)
		}
	}
	return steps
}

// has is true when p is in the figure, and in each one around it.
func (g *figure) has(p point) bool {
	for ; g != nil; g = g.outer {
		o := g
		for o != nil && !o.holds(p) {
			o = o.also
		}
		if o == nil {
			return false
		}
	}
	return true
}

func (g *figure) holds(p point) (in bool) {
	if g.points == nil {
		if g.reach.x <= 0 || g.reach.y <= 0 {
			return false
		}
		return math.Hypot((p.x-g.center.x)/g.reach.x, (p.y-g.center.y)/g.reach.y) <= 1
	}
	for i, a := range g.points {
		b := g.points[(i+1)%len(g.points)]
		if (a.y > p.y) != (b.y > p.y) && p.x < a.x+(p.y-a.y)/(b.y-a.y)*(b.x-a.x) {
			in = !in
		}
	}
	return in
}

// across is how much of the line at y is in the figure.
func (g *figure) across(y float64) (px float64) {
	if g.points == nil {
		off := (y - g.center.y) / g.reach.y
		return 2 * g.reach.x * math.Sqrt(max(0, 1-off*off))
	}
	for i, a := range g.points { // each side ends a part of the line or starts one
		b := g.points[(i+1)%len(g.points)]
		if (a.y > y) != (b.y > y) {
			x := a.x + (y-a.y)/(b.y-a.y)*(b.x-a.x)
			if a.y > b.y {
				x = -x
			}
			px += x
		}
	}
	return math.Abs(px)
}
