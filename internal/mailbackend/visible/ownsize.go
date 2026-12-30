// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// canvasLength reads the width or height attribute of a canvas. Browsers read a whole number there:
// it can have a sign, it has no unit, and one that is too large is no number.
func canvasLength(s string) (float64, bool) {
	s = strings.TrimLeft(s, " \t\n\f\r")
	minus := strings.HasPrefix(s, "-")
	if minus || strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	v, err := strconv.ParseInt(s[:end], 10, 32)
	if err != nil || minus && v != 0 {
		return 0, false
	}
	return float64(v), true
}

// attrPx is the length in px that the width or height attribute of n gives it, when it has one.
func attrPx(n *html.Node, attr string) (float64, bool) {
	v, ok := attrOf(n, attr)
	if n.Data == "canvas" || !ok {
		return canvasLength(v)
	}
	if n.Data == "svg" { // a length of a style
		l, ok := evalLength(asciiLower(cssTrim(v)), lenCtx{})
		return l.v, ok && !strings.Contains(v, "%") && !belowZero(v)
	}
	d, ok := dimension(v)
	if !ok || strings.HasSuffix(d, "%") {
		return 0, false
	}
	l, _ := evalLength(d, lenCtx{})
	return l.v, true
}

// between is a length that is not the same in every browser, or not known.
type between struct{ lo, hi float64 }

// with is s, but has v in it too.
func (s between) with(v float64) between { return between{min(s.lo, v), max(s.hi, v)} }

// limited is s with the limits of least and most, which are a min and a max size.
func (c *computed) limited(s between, least, most prop, whole float64) between {
	if v, state := c.px(most, whole); state == lenOpaque {
		s.lo = 0
	} else if state == lenKnown && whole >= 0 {
		s = between{min(s.lo, v), min(s.hi, v)}
	}
	if v, state := c.px(least, whole); state == lenOpaque {
		s.hi = unknownPx
	} else if state == lenKnown && whole >= 0 {
		s = between{max(s.lo, v), max(s.hi, v)}
	}
	return s
}

// ownWidth gives element n, for which picture is true, the width it has without one of its own:
// that comes from its height, its shape or its kind. high is the height a style gives it.
func (f *flow) ownWidth(n *html.Node, c, parent *computed, high computed) {
	if !c.auto(pWidth) || c.own[pDisplay] == "none" || parent.kids == kidsStack {
		return
	}
	wide, sized := attrPx(n, "width")
	tall, set := attrPx(n, "height")
	usual := 0.0 // how high it is without a height of its own, when its width goes with that
	switch n.Data {
	case "canvas":
		if !sized {
			wide = 300
		}
		if usual = tall; !set {
			usual = 150
		}
	case "video":
		if usual = 150; !sized {
			wide = 300
		}
	case "svg":
		if !sized {
			wide = 300
		}
		if set && high.own[pHeight] == "" && viewShape(n) > 0 {
			usual = tall // its height attribute is a height of its own
		}
	case "object", "embed":
		if v, ok := attrOf(n, "width"); ok {
			if _, ok = dimension(v); ok {
				return
			}
		}
		wide = 300
	case "iframe", "audio":
		wide = 300
	default:
		return
	}
	// Its height, without its padding.
	h, hBy, known := between{usual, usual}, rates{}, usual > 0
	v, state := high.px(pHeight, f.high)
	if part := strings.Contains(high.own[pHeight], "%"); part && f.high < 0 {
		state = lenNone
	} else if part {
		hBy = high.rateOf(high.own[pHeight], f.highBy, false, true)
	} else {
		hBy = high.rate(pHeight, false)
	}
	switch {
	case high.opaque(pHeight):
		h, hBy, known = between{0, unknownPx}, rates{}, true
	case state == lenKnown:
		h, known = between{v, v}, true
	case set && n.Data == "video" && high.own[pHeight] == "":
		h = between{tall, tall}
	}
	styled := h != between{usual, usual}
	h = c.limited(h, pMinHeight, pMaxHeight, f.high)
	pads := 0.0
	if c.own[pBoxSizing] == "border-box" {
		pads = c.pad(pPadLeft) + c.pad(pPadRight)
		less := c.pad(pPadTop) + c.pad(pPadBottom)
		h.lo = max(0, h.lo-less)
	}
	w, times := between{wide, wide}, 0.0
	goes := func(shape float64) { // with its height
		if times = max(times, shape); !known {
			return
		}
		by := between{h.lo * shape, h.hi * shape}
		if by.hi >= unknownPx {
			by.hi = unknownPx
		}
		w = by
	}
	shape, sure := c.shape()
	switch own := viewShape(n); {
	case shape > 0:
		first := w
		if goes(1 / shape); !sure || n.Data != "canvas" {
			w = w.with(first.lo)
		}
	case n.Data == "canvas":
		if usual > 0 {
			goes(wide / usual)
		} else if styled {
			w = between{0, unknownPx}
		}
	case n.Data == "video":
		first := w
		if goes(2); !sized {
			w = w.with(first.lo) // in some browsers it does not go with the height
		} else if first = w; set && tall > 0 {
			goes(wide / tall)
			w = w.with(first.lo).with(first.hi)
		}
		if _, src := attrOf(n, "src"); src || n.FirstChild != nil {
			w.lo = 0
		} else if _, poster := attrOf(n, "poster"); poster {
			w.lo = 0
		}
	case n.Data == "object" && n.FirstChild != nil:
		w = between{0, unknownPx} // what is in it can show instead
	case n.Data == "object", n.Data == "embed":
		w.lo = 0 // some browsers show nothing
	case n.Data != "svg":
	case own > 0 && !known:
		c.ownBy = rates{2: {0, max(0, c.room)}} // it is as wide as the room there is, or less
		return
	case own > 0:
		first := w
		if goes(1 / own); sized {
			w = w.with(first.lo)
		}
	case sized && set && tall > 0:
		goes(wide / tall)
		w = w.with(wide)
	}
	if !sure {
		w = between{0, unknownPx}
	}
	if w = c.limited(w, pMinWidth, pMaxWidth, c.room); c.oddly() || c.containsSize() || c.own[pContentVisibility] != "" {
		w.lo = 0
	}
	if pads > 0 {
		w.hi += pads
	}
	if times > 0 {
		c.ownBy = hBy.times(times, times)
	}
	at := w.hi
	if at >= unknownPx {
		at = max(w.lo, min(wide, at))
		w.hi = at + unknownPx
	}
	c.own[pWidth] = strconv.FormatFloat(at, 'f', -1, 64) + "px"
	c.ownBy = c.ownBy.plus(rates{2: {w.lo - at, w.hi - at}}).or(c.sized(pMaxWidth)).or(c.sized(pMinWidth))
}
