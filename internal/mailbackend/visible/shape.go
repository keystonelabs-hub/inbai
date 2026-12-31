// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// This file reads which part of a box clip-path and clip show. Both cut off everything that is
// drawn in the box, also a box in it that is out of the flow and counts its place from another
// one. Neither has a say in where anything stands, so the box is laid out as if it had none.
//
// A shape with round or slanted sides counts as the smallest box around it. When the size of the
// box is known, figure.go also looks at whether a word is in the shape itself.

// sides are where a shape in a box ends, from the corner of the box.
type sides struct{ top, right, bottom, left tall }

// shapeGrows is true for a shape with a side that is not at one of the box and moves with its size.
func shapeGrows(v string) bool {
	if strings.Contains(v, "circle(") || strings.Contains(v, "ellipse(") || strings.Contains(v, "calc(") || strings.Contains(v, "polygon(") {
		return true
	}
	for i := range len(v) {
		if v[i] != '%' {
			continue
		}
		from := 1 + strings.LastIndexFunc(v[:i], func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
		if part := v[from:i]; part != "0" && part != "100" {
			return true
		}
	}
	return false
}

// frame is the box that a shape is in: the outer edges of its borders.
type frame struct{ wide, high tall }

// all are the sides of the box itself.
func (b frame) all() sides { return sides{right: b.wide, bottom: b.high} }

// shape is what a clip-path, or the rect() of a clip, says.
type shape struct {
	box     string      // the box it is in, such as padding-box, or ""
	name    string      // inset, circle and so on, or "" for the box itself
	args    []string    // what is between the brackets
	ends    [2][]string // of a polygon: how far its outermost points are to the right and down
	points  [2][]string // the same for all its points
	checked bool        // its points are in one unit, so its form was looked at when it was read
	known   bool        // it is worked out here
	none    bool        // it counts as showing nothing
	much    bool        // it takes a lot off a side
}

// maxSums is how many places of a polygon can be math.
const maxSums = 16

// shapeOf reads the value v of a clip-path or a clip. A long one is read once in a message.
func (sh *sheet) shapeOf(v string) *shape {
	if sh == nil {
		return readShape(v)
	}
	s := sh.shapes[v]
	if s == nil {
		s = readShape(v)
		sh.shapes[v] = s
	}
	return s
}

func readShape(v string) *shape {
	s := &shape{known: true}
	for _, w := range cssWords(v, "") {
		list, ok := funcList(w)
		switch {
		case boxWords[w] && s.box == "":
			s.box = w
			continue
		case !ok || len(list) != 1 || s.name != "":
			return &shape{}
		}
		switch s.name = list[0].name; s.name {
		case "polygon":
		case "shape", "path", "url": // what they draw is not worked out
			s.none = true
			continue
		default:
			s.args = cssWords(list[0].args, "")
			continue
		}
		points, ok := commaList(list[0].args)
		if !ok {
			return &shape{}
		}
		for i, p := range points {
			at := cssWords(p, "")
			if i == 0 && (fillWords[at[0]] || at[0] == "round") {
				s.none = at[0] == "evenodd" // which parts are filled then is not worked out
				continue
			}
			if len(at) != 2 {
				return &shape{}
			}
			s.points[0], s.points[1] = append(s.points[0], at[0]), append(s.points[1], at[1])
		}
		for i, places := range s.points {
			var sums int
			s.ends[i], sums = outermost(places)
			s.known, s.none = s.known && len(places) > 0, s.none || sums > maxSums || len(places) > maxPoints
		}
		if !s.none {
			s.look()
		}
	}
	s.much = !s.none && (clipPathHides(v) || clipRectHides(v))
	return s
}

// outermost are the places that can be the least or the greatest one: two for each unit, and
// all that are math. sums is how many of those there are.
func outermost(places []string) (out []string, sums int) {
	type ends struct {
		least, most float64
		at          [2]string
	}
	units, seen := map[string]*ends{}, map[string]bool{}
	for _, v := range places {
		n := numberEnd(v, 0)
		if n == 0 {
			if !seen[v] {
				seen[v], sums, out = true, sums+1, append(out, v)
			}
			continue
		}
		number, _ := readNumber(v[:n])
		switch e := units[v[n:]]; {
		case e == nil:
			units[v[n:]] = &ends{number, number, [2]string{v, v}}
		case number < e.least:
			e.least, e.at[0] = number, v
		case number > e.most:
			e.most, e.at[1] = number, v
		}
	}
	for _, unit := range slices.Sorted(maps.Keys(units)) {
		out = append(out, units[unit].at[:]...)
	}
	return out, sums
}

// shapeSides is where a shape of the element ends in the box b. known is false for a shape that
// is not worked out here.
func (c *computed) shapeSides(shape *shape, tag string, b frame) (s sides, known bool) {
	at := b.all()
	if shape.box != "" {
		at = c.boxSides(shape.box, tag, b)
	}
	if !shape.known || shape.name == "" {
		return at, shape.known
	}
	in := shapeReader{c: c, wide: at.right.minus(at.left), high: at.bottom.minus(at.top), ok: true}
	in.wide.px, in.high.px = max(0, in.wide.px), max(0, in.high.px)
	if s = in.read(shape); !in.ok {
		return s, false
	}
	s.top, s.bottom = s.top.plus(at.top), s.bottom.plus(at.top)
	s.left, s.right = s.left.plus(at.left), s.right.plus(at.left)
	return s, true
}

// boxSides are the sides of the box that a word such as padding-box names.
func (c *computed) boxSides(word, tag string, b frame) sides {
	inside := func(rim func(p prop) tall) sides {
		return sides{rim(pPadTop), b.wide.minus(rim(pPadRight)), b.high.minus(rim(pPadBottom)), rim(pPadLeft)}
	}
	switch word {
	case "padding-box":
		return inside(func(p prop) tall { return tall{c.rim(p), c.rimBy(p)} })
	case "content-box", "fill-box":
		return inside(func(p prop) tall { return tall{c.pad(p), c.rate(p, false)} })
	case "margin-box":
		above, below := tall{c.margin(pMarginTop, tag), c.marginBy(pMarginTop, tag)}, tall{c.margin(pMarginBottom, tag), c.marginBy(pMarginBottom, tag)}
		left, right := tall{c.pad(pMarginLeft), c.rate(pMarginLeft, false)}, tall{c.pad(pMarginRight), c.rate(pMarginRight, false)}
		return sides{tall{}.minus(above), b.wide.plus(right), b.high.plus(below), tall{}.minus(left)}
	}
	return b.all()
}

func (t tall) half() tall { return tall{t.px / 2, t.by.times(0.5, 0.5)} }

func (t tall) minus(o tall) tall { return tall{t.px - o.px, t.by.minus(o.by)} }

// shapeReader reads the arguments of a shape in a box that is wide and high. ok is false after
// one that is not worked out.
type shapeReader struct {
	c          *computed
	wide, high tall
	ok         bool
}

// length is the length v. all is what a percentage in it is a part of.
func (r *shapeReader) length(v string, all tall) tall {
	l, ok := evalLength(v, lenCtx{r.c.font, all.px, r.c.rem, r.c.win})
	r.ok = r.ok && ok
	return tall{l.v, r.c.rateOf(v, all.by, true, false)}
}

// fromEnd is the length v from the end of all.
func (r *shapeReader) fromEnd(v string, all tall) tall {
	if part, ok := strings.CutSuffix(v, "%"); ok {
		if p, err := strconv.ParseFloat(part, 64); err == nil { // it moves with all, also when how is not known
			return tall{all.px * (1 - p/100), all.by.times(1-p/100, 1-p/100)}
		}
	}
	return all.minus(r.length(v, all))
}

func (r *shapeReader) read(f *shape) (s sides) {
	if f.name == "polygon" {
		return r.polygon(f.ends)
	}
	args := f.args[:wordAt(f.args, "round")] // round corners take nothing off a side
	switch n := len(args); {
	case f.name == "inset" && n >= 1 && n <= 4:
		// The sides are top, right, bottom and left. A missing one copies its opposite.
		v := [4]string{args[0], args[0], args[0], args[0]}
		copy(v[:], args)
		if n == 2 {
			v[2] = v[0]
		}
		if n > 1 && n < 4 {
			v[3] = v[1]
		}
		return sides{r.length(v[0], r.high), r.fromEnd(v[1], r.wide), r.fromEnd(v[2], r.high), r.length(v[3], r.wide)}
	case f.name == "rect" && n == 4:
		s = sides{right: r.wide, bottom: r.high}
		for i, side := range [...]*tall{&s.top, &s.right, &s.bottom, &s.left} {
			if all := [...]tall{r.high, r.wide}[i%2]; args[i] != "auto" {
				*side = r.length(args[i], all)
			}
		}
		return s
	case f.name == "xywh" && n == 4:
		s.left, s.top = r.length(args[0], r.wide), r.length(args[1], r.high)
		s.right, s.bottom = s.left.plus(r.length(args[2], r.wide)), s.top.plus(r.length(args[3], r.high))
		return s
	case f.name == "circle", f.name == "ellipse":
		return r.round(f.name == "circle", args)
	}
	r.ok = false
	return s
}

// wordAt is where word stands in list, or the length of the list.
func wordAt(list []string, word string) int {
	if i := slices.Index(list, word); i >= 0 {
		return i
	}
	return len(list)
}

// polygon is the box around the points of the shape.
func (r *shapeReader) polygon(ends [2][]string) (s sides) {
	end := func(i int, all tall, way float64) (at tall) {
		for n, v := range ends[i] {
			// The one that ends the shape in this window is in it in every other window too, so the
			// shape never ends before it.
			if p := r.place(v, all); n == 0 || (p.px-at.px)*way > 0 {
				at = p
			}
		}
		return at
	}
	return sides{end(1, r.high, -1), end(0, r.wide, 1), end(1, r.high, 1), end(0, r.wide, -1)}
}

// place is the length v for a point. It moves with all, also when how is not known.
func (r *shapeReader) place(v string, all tall) tall {
	l, ok := evalSlopes(v, lenCtx{r.c.font, all.px, r.c.rem, r.c.win}, true)
	r.ok = r.ok && ok
	return tall{l.v, l.slope.follows(all.by, r.c.fontBy, r.c.remBy, true)}
}

// end is the greatest of the places, or the least one when way is -1. One that is the greatest
// only in another window has a say in how fast it moves.
func (w *window) end(places []tall, way float64) tall {
	at := places[0]
	for _, p := range places[1:] {
		if (p.px-at.px)*way > 0 {
			at = p
		}
	}
	by := at.by
	for _, p := range places {
		if p.by != at.by && (at.px-p.px)*way <= w.drift(at.by.minus(p.by).times(way, way)) {
			by = by.or(p.by)
		}
	}
	return tall{at.px, by}
}

// round is the box around a circle or an ellipse.
func (r *shapeReader) round(circle bool, args []string) sides {
	i := wordAt(args, "at")
	size, place := args[:i], args[min(i+1, len(args)):]
	x, y := r.center(place)
	// How far each side of the box is from the middle.
	far := func(t tall) tall {
		if t.px < 0 {
			return tall{}.minus(t)
		}
		return t
	}
	// after is how far it is from at to the end of all.
	after := func(at, all tall) tall {
		if at == all.half() {
			return at // both halves move in the same way
		}
		return all.minus(at)
	}
	toX, toY := []tall{far(x), far(after(x, r.wide))}, []tall{far(y), far(after(y, r.high))}
	radius := func(i int, all tall, to []tall) tall {
		switch {
		case i >= len(size), size[i] == "closest-side":
			return r.c.win.end(to, -1)
		case size[i] == "farthest-side":
			return r.c.win.end(to, 1)
		}
		return r.length(size[i], all)
	}
	var across, down tall
	if circle {
		// A percentage is a part of the length of the diagonal, divided by the square root of 2.
		part := math.Sqrt2 / 2
		w, h, win := r.wide, r.high, r.c.win
		// slope is how fast it grows with the side a, at the least, when b is the other side.
		slope := func(a, b tall) float64 {
			a.px, b.px = max(0, a.px-win.dip(a.by)), b.px+win.drift(b.by)
			if math.IsInf(b.px, 1) || a.px <= 0 {
				return 0
			}
			return part * a.px / math.Hypot(a.px, b.px)
		}
		diagonal := tall{math.Hypot(w.px, h.px) * part, w.by.times(slope(w, h), part).plus(h.by.times(slope(h, w), part))}
		across = radius(0, diagonal, append(toX, toY...))
		down = across
	} else {
		across, down = radius(0, r.wide, toX), radius(1, r.high, toY)
	}
	from := func(at, to tall) tall {
		if to == at {
			return tall{} // it starts at the side of the box, however large that is
		}
		return at.minus(to)
	}
	return sides{from(y, down), x.plus(across), y.plus(down), from(x, across)}
}

// center reads where the middle of a circle is: a place from side to side and one up and down,
// each a length, a word or a word with a length from that side.
func (r *shapeReader) center(args []string) (x, y tall) {
	x, y = r.wide.half(), r.high.half()
	if len(args) == 2 && (args[0] == "top" || args[0] == "bottom" || args[1] == "left" || args[1] == "right") {
		args = []string{args[1], args[0]}
	}
	next := 0 // the place that a length without a word is for
	for i := 0; i < len(args); i++ {
		word, after := args[i], ""
		if len(args) > 2 && i+1 < len(args) && !atWords[args[i+1]] {
			after = args[i+1]
			i++
		}
		to, all, end := &x, r.wide, false
		switch word {
		case "left", "right":
			end = word == "right"
		case "top", "bottom":
			to, all, end = &y, r.high, word == "bottom"
		default:
			if next > 0 {
				to, all = &y, r.high
			}
		}
		next++
		switch {
		case word == "center":
			continue
		case !atWords[word]:
			*to = r.length(word, all)
		case after != "" && end:
			*to = r.fromEnd(after, all)
		case after != "":
			*to = r.length(after, all)
		case end:
			*to = all
		default:
			*to = tall{}
		}
	}
	return x, y
}

// trim is what clip-path or clip shows of a box.
type trim struct {
	shape string
	said  *shape // the same, read
	tag   string
	clip  bool      // it is the rect() of a clip
	of    *computed // the style that says so
	wide  tall      // the width of the box, or infinite when that is not known
	next  *trim     // what another style of the same element says
	first trimmed   // where it cuts when how high the box is has not been found out
}

// trimmed is where a box is cut by a trim, from its corner.
type trimmed struct {
	sides
	most float64 // where its lower end is when the box has its greatest height
	far  tall    // where its right side is when the box has its greatest width, or infinite
	off  float64 // how much it takes off at the lower end, at the most
	tail bool    // it shows what is in the box down to the lower end, however high the box is
	wide bool    // the same for the right side
	box  bool    // it shows nothing outside the box
	head bool    // it takes nothing off above
	much bool    // it takes a lot off two opposite sides together
}

// maxTrims is how many shapes one box can have, in its different styles. With more it shows
// nothing.
const maxTrims = 8

// trims notes what clip-path and clip show of the box. wide is its width.
func (c *computed) trims(tag string, wide tall) {
	path, rect := c.own[pClipPath], c.own[pClip]
	if pos := c.own[pPosition]; pos != "absolute" && pos != "fixed" && pos != opaqueValue {
		rect = "" // clip is only for a box out of the flow
	}
	if pictures[tag] {
		return // its text is not where the shape says
	}
	for i, v := range [...]string{path, rect} {
		if v == "" || v == "none" || v == "auto" || v == opaqueValue || globalWords[v] {
			continue
		}
		of := *c
		of.trim = nil
		t := &trim{shape: v, said: c.sheet.shapeOf(v), tag: tag, clip: i == 1, of: &of, wide: wide, next: c.trim}
		if t.first = t.at(nil); layoutOf(tag, c.own[pDisplay]) == layoutCell || tableTags[tag] {
			t.first.box = false // it can be wider than it says
		}
		c.trim = t
	}
}

// or is both t and what o says, for two styles of one element.
func (t *trim) or(o *trim) *trim {
	for ; o != nil; o = o.next {
		n, same := 0, false
		for has := t; has != nil; has = has.next {
			n++
			same = same || has.shape == o.shape && has.clip == o.clip && has.first == o.first && has.wide == o.wide
		}
		if same {
			continue
		}
		also := *o
		if also.next = t; n >= maxTrims {
			also.shape, also.said, also.next = "", &shape{none: true}, nil
		}
		t = &also
	}
	return t
}

// trimmed is true for a box that shows nothing outside it because of its clip-path or clip.
func (c *computed) trimmed() bool {
	for t := c.trim; t != nil; t = t.next {
		if t.first.box {
			return true
		}
	}
	return false
}

// closes is true for a box that can cut off what is below the end of what is in it, or that shows
// only a part of itself: a box in it can count its place from the lower end.
func (c *computed) closes() bool {
	return c.shut != shutNone || c.trim != nil
}

// asks is true for a box whose shape goes by how high it is, or that margins in it can move.
func (c *computed) asks(tag string, item bool) bool {
	if c.trim == nil {
		return false
	}
	if !item && !c.outOfFlow() && c.pad(pPadTop) <= 0 && c.own[pEdge] != edgeLine && !c.keepsMargins() {
		return true
	}
	for t := c.trim; t != nil; t = t.next {
		if c.minH < c.maxH && (!t.first.head || !t.first.tail || t.said.slanted()) {
			return true
		}
		if math.IsInf(t.wide.px, 1) && (!t.first.wide || t.first.left.px > 0) {
			return true
		}
	}
	return false
}

// sides is where the shape ends in the box b. One that is not worked out shows nothing.
func (t *trim) sides(b frame) sides {
	s, known := t.of.shapeSides(t.said, t.tag, b)
	switch {
	case !known:
		return sides{bottom: tall{px: -infinite}}
	case t.clip:
		s.right.px, s.left.px = rectEnds(s.right.px, s.left.px)
		s.bottom.px, s.top.px = rectEnds(s.bottom.px, s.top.px)
	}
	return s
}

// farthestRect is how far away a side of the rect() of a clip can be, and how far from the other.
const farthestRect = 1 << 25

// rectEnds are the two ends of such a rect() as a browser has them.
func rectEnds(end, start float64) (float64, float64) {
	end, start = max(-farthestRect, min(end, farthestRect)), max(-farthestRect, min(start, farthestRect))
	return start + min(end-start, farthestRect), start
}

// at is where the shape cuts the box. h is what is known of its height, or nil. When a size is
// not known, a side is the nearest one that it can be.
func (t *trim) at(h *found) (is trimmed) {
	c := t.of
	wides, highs := []tall{t.wide}, []tall{{c.minH, c.heightBy}}
	// What may be taken off at the right and below without cutting into what is in the box.
	spareX, spareY := 0.0, 0.0
	if math.IsInf(t.wide.px, 1) {
		wides, spareX = t.widths(h), max(0, c.pad(pPadRight))+sliver
	}
	most := min(c.maxH, unknownPx)
	switch {
	case c.minH >= c.maxH:
	case h.known() && !math.IsInf(c.win.dip(h.high.by), 1):
		highs[0] = h.high
		if more := min(h.cover, unknownPx) + h.high.by[2].hi; more > 0 {
			highs = append(highs, tall{h.high.px + more, h.high.by})
			spareY = max(0, c.pad(pPadBottom)) + sliver
		}
	default:
		highs, spareY = steps(max(c.minH, c.pad(pPadTop)+c.pad(pPadBottom)), min(most, 4*mailWidth)), max(0, c.pad(pPadBottom))+sliver
	}
	is = trimmed{most: infinite, tail: true, wide: true, box: true, head: true}
	for i, w := range wides {
		at := func(high tall) (s sides) {
			s = t.sides(frame{w, high})
			// A box whose size is not known has room for what is in it.
			if s.right.px-s.left.px <= tinyPx && (len(wides) == 1 || w.px > tinyPx && c.outOfFlow()) ||
				s.bottom.px-s.top.px <= tinyPx && (c.minH >= c.maxH || high.px > tinyPx) {
				s.bottom.px = -infinite // nothing of a line shows
			}
			const near = 0.5
			is.tail, is.wide = is.tail && s.bottom.px >= high.px-near-spareY, is.wide && s.right.px >= w.px-near-spareX
			is.head = is.head && s.top.px <= near
			is.box = is.box && s.top.px >= -edgeRoom && s.left.px >= -edgeRoom && s.right.px <= w.px+edgeRoom && s.bottom.px <= high.px+edgeRoom
			return s
		}
		for j, high := range highs {
			s := at(high)
			is.much = is.much || t.much(frame{w, high})
			if i+j == 0 {
				is.sides, is.off = s, max(0, high.px-s.bottom.px)
				continue
			}
			is.top, is.left = larger(is.top, s.top), larger(is.left, s.left)
			is.right, is.bottom = smaller(is.right, s.right), smaller(is.bottom, s.bottom)
			is.off = max(is.off, high.px-s.bottom.px)
		}
		if is.far.px < w.px && math.IsInf(t.wide.px, 1) {
			is.far = at(highs[0]).right
		}
		if c.minH < c.maxH {
			is.most = min(is.most, at(tall{px: most}).bottom.px)
		}
	}
	if wide := t.wide.px + max(0, c.extra, c.extraLeft); wide > t.wide.px && !math.IsInf(wide, 1) {
		is.much = is.much || t.much(frame{tall{wide, t.wide.by}, highs[0]})
	}
	if math.IsInf(t.wide.px, 1) || c.extra+c.extraLeft <= 0 {
		return is
	}
	// One of its sides is where it is on the desktop: see desktopRest.
	at := func(w float64) sides { return t.sides(frame{tall{w, t.wide.by}, highs[0]}) }
	now, desk := at(t.wide.px), at(t.wide.px+c.extra+c.extraLeft)
	slower := func(more float64) (by rates) { // it moves that much less with the window
		if per := more / (screenWidth - c.win.w); !c.win.still() {
			by = rates{{per, per}}
		}
		return by
	}
	if c.extra > 0 {
		more := max(0, desk.right.px-now.right.px)
		is.right = tall{is.right.px + more, is.right.by.minus(slower(more))}
	} else { // the left side, which is that far from the right side
		more := max(0, c.extraLeft-desk.left.px+now.left.px)
		is.left = tall{is.left.px - more, is.left.by.plus(slower(more))}
	}
	return is
}

// muchPx is how much a shape takes off when there is room for a few words in that part.
const muchPx = 100

// much is true when the shape takes a lot off two opposite sides of the box b together, or off a
// line in it that is not near its upper or lower end.
func (t *trim) much(b frame) bool {
	s := t.sides(b)
	off := func(start, end, size float64) float64 { return max(0, start) + max(0, size-end) }
	if max(off(s.left.px, s.right.px, b.wide.px), off(s.top.px, s.bottom.px, b.high.px)) >= muchPx {
		return true
	}
	if !t.said.slanted() || b.wide.px < muchPx {
		return false
	}
	g := t.drawn(0, 0, b)
	for _, part := range [...]float64{0.25, 0.5, 0.75} {
		if g != nil && b.wide.px-g.across(b.high.px*part) >= muchPx {
			return true
		}
	}
	return false
}

// sliver is how much can be cut off at the end of a line while every word on it still shows.
const sliver = 2

// widths are some of the widths that the box can have, when it has none of its own. h is what
// is known of it.
func (t *trim) widths(h *found) []tall {
	c := t.of
	pads := c.pad(pPadLeft) + c.pad(pPadRight)
	room := tall{c.wide + pads, c.wideBy.plus(c.rate(pPadLeft, false)).plus(c.rate(pPadRight, false))}
	least := tall{px: max(c.least(), pads)}
	if v, state := c.px(pMinWidth, c.room); state == lenKnown {
		least = larger(least, tall{c.boxOf(t.tag, v, pads), c.rate(pMinWidth, false)})
	}
	first, _, _ := strings.Cut(c.own[pDisplay], " ")
	whole := first == "table" || first == "inline-table" || first == "" && t.tag == "table"
	if _, state := c.px(pWidth, c.room); whole && state == lenKnown { // a table is never less wide than it says
		if least = larger(least, room); h != nil && h.wide.px <= least.px {
			h = nil // what is in it does not make it wider
		}
	}
	if h == nil || h.wide.px <= 0 || math.IsInf(c.win.dip(h.wide.by), 1) {
		return steps(least.px, max(room.px, least.px))
	}
	is := []tall{larger(least, h.wide)}
	if !whole && !h.fits { // it can be as wide as what is around it lets it, or a part of that
		is = append(is, larger(least, smaller(is[0], room)), larger(is[0], room))
	}
	return is
}

func larger(a, b tall) tall {
	if b.px > a.px {
		return b
	}
	return a
}

func smaller(a, b tall) tall {
	if b.px < a.px {
		return b
	}
	return a
}

// steps are some of the sizes from least to most.
func steps(least, most float64) (all []tall) {
	least = max(least, tinyPx)
	const n = 4
	for i := range n {
		all = append(all, tall{px: least * math.Pow(max(most/least, 1), float64(i)/(n-1))})
	}
	return all
}

// trim cuts what is read next, and all that is in the box c wherever it stands, at the shapes of
// the box, which starts at f.x and f.y. open is true when margins in the box go through its top.
func (f *flow) trim(c *computed, open bool) (right float64, rightBy edgeRate) {
	right = infinite
	for t := c.trim; t != nil; t = t.next {
		is := t.at(c.found)
		down, cover := 0.0, 0.0
		if c.found.known() {
			if cover = c.found.cover; open {
				down = c.found.down
			}
		}
		if t.said.none || !t.fills(c.found) {
			is.bottom.px, is.tail = -infinite, false
		}
		f.figure = t.figure(f, f.y+down, c.found)
		in := edges{f.y + down + is.top.px, f.x + is.right.px, f.y + down + is.bottom.px, f.x + is.left.px}
		by := edgeRates{
			top: edgeRate{f.yBy, is.top.by}, right: edgeRate{f.xBy, is.right.by},
			bottom: edgeRate{f.yBy, is.bottom.by}, left: edgeRate{f.xBy, is.left.by},
		}
		end := foot{}
		if t.of.minH < t.of.maxH {
			if is.tail && c.found.known() { // the text in it can only be below its end when it is out of the flow
				end = foot{true, in.bottom, f.cover + cover, by.bottom, false}
			}
			if is.tail && math.IsInf(t.of.maxH, 1) {
				in.bottom = infinite
			} else if is.tail {
				in.bottom = f.y + down + is.most
			}
		}
		if is.wide && math.IsInf(t.wide.px, 1) {
			in.right = infinite
		}
		// What is in a box as wide as that can be taken to stand further to the right than it does.
		placed, placedBy := in, by
		if in.right == infinite && c.found != nil && c.found.wide.px > 0 {
			placed.right, placedBy.right.size = f.x+is.far.px+edgeRoom, is.far.by
			right, rightBy = min(right, placed.right), nearer(c.win, right, rightBy, placed.right, placedBy.right.at, placedBy.right.size, true)
		}
		f.shaped, f.muchOff = true, f.muchOff || t.said.much || is.much
		if placed.right < f.cut.right {
			f.cutBy.held.w = 0
			if least := c.least(); is.wide && math.IsInf(f.cut.right, 1) && least > tinyPx {
				f.cutBy.held.x, f.cutBy.held.w, f.cutBy.held.by = f.x, least, f.xBy
			}
		}
		f.cut, f.cutBy = narrowed(c.win, f.cut, f.cutBy, in, by)
		f.foot = f.foot.or(end)
		f.origin.narrow(c.win, placed, placedBy, end)
		f.still.narrow(c.win, placed, placedBy, end)
	}
	return right, rightBy
}

// pastShape is true for the last word on the line, or a part of it that is wide px wide, when its
// middle is past the right side of a shape in every font that it can be in. The word is taken to
// stand as far to the left as it can, and each word before it can add to that.
func (f *flow) pastShape(word *extent, wide float64) bool {
	if !f.shaped || f.cut.right >= infinite || f.push > 0 || !f.live() || f.fonts != word.set {
		return false
	}
	for i, c := range f.wide {
		if f.fonts&(1<<i) != 0 && f.from()+c.end-word.hi[i]+wide/2 <= f.cut.right+edgeRoom {
			return false
		}
	}
	return true
}

// trimmedMuch is true in a box or an element with a shape that takes a lot off it. Not every style
// that can move text into the part that is taken off is worked out, so the flag is set for such
// text, also when it is kept.
func (f *flow) trimmedMuch() bool {
	for s := f.strip; s != nil; s = s.outer {
		for t := s.trim; t != nil; t = t.next {
			if t.said.much || t.first.much {
				return true
			}
		}
	}
	return f.muchOff
}

// moveUnknown is true for a box that is not drawn where drawn says, or only by about how much.
func (c *computed) moveUnknown() bool {
	byPart := func(p prop) bool { return strings.Contains(c.own[p], "%") } // see drawn
	return !c.plainMove() || byPart(pTranslate) || byPart(pTransform) || byPart(pTransformMoz)
}

// narrowed are the edges was cut at those of in too.
func narrowed(win *window, was edges, wasBy edgeRates, in edges, by edgeRates) (edges, edgeRates) {
	near := func(old float64, oldBy edgeRate, edge float64, now edgeRate, end bool) edgeRate {
		return nearer(win, old, oldBy, edge, now.at, now.size, end)
	}
	wasBy.top = near(was.top, wasBy.top, in.top, by.top, false)
	wasBy.right = near(was.right, wasBy.right, in.right, by.right, true)
	wasBy.bottom = near(was.bottom, wasBy.bottom, in.bottom, by.bottom, true)
	wasBy.left = near(was.left, wasBy.left, in.left, by.left, false)
	return was.and(in), wasBy
}

// narrow cuts the boxes that count their place from o at the edges in too, wherever it stands.
func (o *origin) narrow(win *window, in edges, by edgeRates, end foot) {
	for n := 0; o != nil && n < maxOrigins; n++ {
		if o.whole() { // how far this box is from its corner, and where it ends, is not known
			o.xBy, o.yBy, o.lowBy = o.xBy.or(unknownRates), o.yBy.or(unknownRates), o.lowBy.or(unknownRates)
		}
		o.cut, o.cutBy = narrowed(win, o.cut, o.cutBy, in, by)
		o.foot = o.foot.or(end)
		if o.outer != nil { // the boxes around this one still go by it as it was
			was := *o.outer
			o.outer = &was
		}
		o = o.outer
	}
}

// or is the nearer one of two ends.
func (e foot) or(o foot) foot {
	if !e.set || o.set && o.y+o.cover < e.y+e.cover {
		return o
	}
	return e
}

// hardest is the one of the values of overflow that cuts off the most.
func hardest(values ...string) (worst string) {
	rank := func(v string) int {
		switch v {
		case "", "visible":
			return 0
		case "hidden", opaqueValue:
			return 3
		case "clip":
			return 2
		}
		return 1
	}
	for _, v := range values {
		if rank(v) > rank(worst) {
			worst = v
		}
	}
	return worst
}
