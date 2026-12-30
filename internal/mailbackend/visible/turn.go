// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

// This file is about where a box ends up when it is turned. A turn around a point in the box
// leaves the box where it is. A turn around a point outside it takes the box along a circle, and
// can take it off the page.

// pivots are the points the box turns around, each as far as it is outside the box, to the right
// and down. There are two when the style gives another one under the name -webkit-transform-origin
// or -moz-transform-origin, because mail apps do not agree on which of the two counts. ok is false
// when one of them is not known.
func (c *computed) pivots() (at [][2]float64, ok bool) {
	x, y := c.own[pOriginX], c.own[pOriginY]
	altX, altY := cmp.Or(c.own[pOriginXAlt], x), cmp.Or(c.own[pOriginYAlt], y)
	out, ok := c.pivot(x, y)
	at = append(at, out)
	if altX != x || altY != y {
		alt, known := c.pivot(altX, altY)
		at, ok = append(at, alt), ok && known
	}
	return at, ok
}

// pivot is how far outside the box the point x, y in it is, to the right and down. ok is false
// when that is not known.
//
// How large the box is, is most often not known here. It is taken to be as wide and as high as
// a mail, mailWidth: a length from 0 to that is a point in the box, and so is a percentage from
// 0 to 100. Only what is below 0 or above that counts. So a turn around a point that is outside
// a small box, but closer to it than that, is taken as one that leaves it in its place.
func (c *computed) pivot(x, y string) (at [2]float64, ok bool) {
	for i, a := range [...]string{x, y} {
		if a == "" { // the middle
			continue
		}
		for _, size := range [...]float64{mailWidth, 0} {
			l, ok := evalLength(a, lenCtx{c.font, size, c.rem, c.win})
			if !ok || a == opaqueValue {
				return at, false
			}
			d := c.win.dip(c.rateOf(a, rates{}, true, false))
			for _, out := range [...]float64{min(l.v-d, 0), max(l.v+d-mailWidth, 0)} {
				if math.Abs(out) > math.Abs(at[i]) {
					at[i] = limited(out)
				}
			}
			if !l.pct || !mathPart(a) {
				break
			}
		}
	}
	return at, true
}

// matrix is a transform in the page: a point at x, y is drawn at m[0]*x + m[2]*y + m[4] across
// and m[1]*x + m[3]*y + m[5] down.
type matrix [6]float64

// then is the matrix that draws a point where n does, and that one where m does.
func (m matrix) then(n matrix) (out matrix) {
	for i := range 6 {
		out[i] = m[i%2]*n[i/2*2] + m[2+i%2]*n[i/2*2+1]
		if i > 3 {
			out[i] += m[i]
		}
		out[i] = limited(out[i])
	}
	return out
}

// turnBy is an angle of a transform. ok is false for one that is not known.
func turnBy(a string) (deg float64, ok bool) {
	deg, ok = angle(cssTrim(a))
	return deg, ok && (deg != 0 || !strings.ContainsAny(a, "123456789")) // 0 is also what a very large one is read as
}

// spinOf is a value of the property rotate, written as a function of a transform.
func spinOf(v string) string {
	f := cssWords(v, "")
	if v == "" || v == "none" || v == opaqueValue {
		return v
	}
	if _, _, _, _, ok := parseRotate(f); !ok {
		return opaqueValue
	}
	// The angle stands before the axis or after it.
	last := len(f) - 1
	if f[last] == "x" || f[last] == "y" || f[last] == "z" || !isAngleToken(f[last]) {
		f = append(slices.Clone(f[1:]), f[0])
	}
	switch last {
	case 3:
		return "rotate3d(" + strings.Join(f, ",") + ")"
	case 1:
		return "rotate" + f[0] + "(" + f[1] + ")"
	}
	return "rotate(" + f[0] + ")"
}

// placing is the matrix of a transform with the properties translate, rotate and scale. ok is
// false when it is not known, or when the box is turned out of the page.
func (c *computed) placing(transform string) (m matrix, ok bool) {
	var list []cssFunc
	add := func(v, name string) (ok bool) {
		switch {
		case v == "" || v == "none":
			return true
		case v == opaqueValue:
			return false
		case name != "":
			list = append(list, cssFunc{name, strings.Join(cssWords(v, ""), ",")})
			return true
		}
		funcs, ok := funcList(v)
		list = append(list, funcs...)
		return ok
	}
	m = matrix{0: 1, 3: 1}
	if !add(c.own[pTranslate], "translate") || !add(spinOf(c.own[pRotate]), "") || !add(c.own[pScale], "scale") || !add(transform, "") {
		return m, false
	}
	for _, f := range list {
		n, ok := c.matrixOf(f)
		if !ok {
			return m, false
		}
		m = m.then(n)
	}
	return m, true
}

// matrixOf is placing for one function of a transform.
func (c *computed) matrixOf(f cssFunc) (m matrix, ok bool) {
	m = matrix{0: 1, 3: 1}
	args := f.list()
	// size is a length, a number or a part of pct.
	size := func(i int, pct, none float64) float64 {
		if i < len(args) {
			if l, ok := evalLength(args[i], lenCtx{c.font, pct, c.rem, c.win}); ok {
				return l.v
			}
		}
		return none
	}
	turned := func(i int) (sin, cos float64, ok bool) {
		if i >= len(args) {
			return 0, 1, true
		}
		deg, ok := turnBy(args[i])
		sin, cos = math.Sincos(math.Mod(deg, 360) * math.Pi / 180)
		return sin, cos, ok
	}
	// Of a move by a part of the box only the lengths beside it count: how large the box is, is
	// not known.
	switch f.name {
	case "translate", "translate3d":
		m[4], m[5] = size(0, 0, 0), size(1, 0, 0)
	case "translatex":
		m[4] = size(0, 0, 0)
	case "translatey":
		m[5] = size(0, 0, 0)
	case "scale", "scale3d":
		m[0] = size(0, 1, 1)
		m[3] = size(1, 1, m[0])
	case "scalex":
		m[0] = size(0, 1, 1)
	case "scaley":
		m[3] = size(0, 1, 1)
	case "skew", "skewx", "skewy":
		by := [2]float64{}
		for i := range by {
			sin, cos, ok := turned(i)
			if !ok {
				return m, false
			}
			by[i] = sin / cos
		}
		if f.name == "skewy" {
			by[0], by[1] = 0, by[0]
		}
		m[2], m[1] = by[0], by[1]
	case "rotate", "rotatez", "rotatex", "rotatey", "rotate3d":
		sin, cos, ok := turned(max(0, len(args)-1))
		out := f.name == "rotatex" || f.name == "rotatey"
		if f.name == "rotate3d" {
			out = size(0, 1, 0) != 0 || size(1, 1, 0) != 0
			if size(2, 1, 0) < 0 {
				sin = -sin
			}
		}
		if out {
			return m, ok && cos == 1 // it is turned out of the page
		}
		return matrix{cos, sin, -sin, cos}, ok
	case "matrix", "matrix3d":
		at := [...]int{0, 1, 2, 3, 4, 5}
		if f.name == "matrix3d" {
			at = [...]int{0, 1, 4, 5, 12, 13}
			for _, i := range [...]int{2, 3, 6, 7, 8, 9, 11} {
				if size(i, 1, 0) != 0 || size(15, 1, 1) != 1 {
					return m, false // it is turned out of the page
				}
			}
		}
		for i, from := range at {
			m[i] = size(from, 1, 0)
		}
	}
	return m, true
}

// turnedAway is true when a turn takes the box out of sight, because it goes around a point far
// outside it. The limits are the ones of a move. When the turn is not known, the box can be as
// far as twice the way to that point, on the other side of it.
func (c *computed) turnedAway() bool {
	points, known := c.pivots()
	if known && !slices.ContainsFunc(points, func(at [2]float64) bool { return at != [2]float64{} }) {
		return false
	}
	for i, p := range [...]prop{pTransform, pTransformMoz} {
		if i > 0 && c.own[p] == c.own[pTransform] {
			break
		}
		m, ok := c.placing(c.own[p])
		if !ok && (!known || slices.ContainsFunc(points, farRound)) {
			return true
		}
		if !ok || max(math.Abs(m[0]-1), math.Abs(m[1]), math.Abs(m[2]), math.Abs(m[3]-1)) < 1e-9 {
			continue // where that point is makes no difference
		}
		if !known {
			return true
		}
		for _, at := range points {
			for i := range at {
				if by := m[4+i] + at[i] - m[i]*at[0] - m[2+i]*at[1]; by <= farMargin || by >= farAfter {
					return true
				}
			}
		}
	}
	return false
}

// farRound is true when a turn around a point that is this far outside the box can take the box
// out of sight.
func farRound(at [2]float64) bool { return 2*math.Hypot(at[0], at[1]) >= -farMargin }

// swings is true when an element that goes from the style c to the style to turns on the way
// there, around a point so far outside it that it can be out of sight. Angles are compared as
// they are written: from 0 to 360 degrees is a full turn.
func (c *computed) swings(to *computed) bool {
	if spins(c.own[pTransform]) == spins(to.own[pTransform]) && spins(c.own[pTransformMoz]) == spins(to.own[pTransformMoz]) &&
		spins(spinOf(c.own[pRotate])) == spins(spinOf(to.own[pRotate])) {
		return false
	}
	a, known := c.pivots()
	b, also := to.pivots()
	return !known || !also || slices.ContainsFunc(append(a, b...), farRound)
}

// spins is the part of a transform that turns a box, or "" when nothing in it does.
func spins(v string) (turns string) {
	if v == "" || v == "none" {
		return ""
	}
	list, ok := funcList(v)
	if !ok || v == opaqueValue {
		return v
	}
	for _, f := range list {
		args := f.list()
		turned := strings.HasPrefix(f.name, "rotate") && slices.ContainsFunc(args[max(0, len(args)-1):], func(a string) bool {
			deg, ok := turnBy(a)
			return !ok || deg != 0
		})
		if f.name == "matrix" && len(args) > 3 {
			b, c := cssTrim(args[1]), cssTrim(args[2])
			turned = !isZero(b) || !isZero(c) || belowZero(args[0]) || belowZero(args[3])
		}
		if turned || f.name == "matrix3d" {
			turns += f.name + "(" + f.args + ")"
		}
	}
	return turns
}
