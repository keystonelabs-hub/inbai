// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "strings"

const (
	stirsInside = 1 << iota // an animation moves what is in the element
	stirsAfter              // and what comes after it
	stirsBack               // which it can also move back
)

// drawnDecls are the properties that move a box and nothing after it.
var drawnDecls = words("transform transform-origin translate scale rotate perspective perspective-origin " +
	"left right top bottom inset")

// paintDecls are the properties that change no place. A name that starts with background or
// outline, or ends in color or radius, changes none either. What clip and clip-path cut off is
// worked out from the steps: see walker.runs.
var paintDecls = words("opacity visibility clip clip-path box-shadow text-shadow text-decoration text-decoration-line text-decoration-style " +
	"fill stroke filter z-index cursor animation-timing-function")

// motionOf says what an animation with the steps in body does to the places in a message.
func motionOf(body string) (stirs uint8) {
	for i := 0; i < len(body); {
		open, block := preludeEnd(body, i, false)
		if !block {
			break
		}
		end := blockEnd(body, open)
		for _, d := range splitTop(body[open+1:end], func(c byte) bool { return c == ';' }) {
			name, _ := ident(strings.TrimLeft(d, cssSpaces+commentMark))
			if rest, ok := strings.CutPrefix(name, "-"); ok && !strings.HasPrefix(rest, "-") {
				_, name, _ = strings.Cut(rest, "-") // the name of a browser
			}
			switch {
			case strings.Trim(d, cssSpaces+commentMark) == "", paintDecls[name],
				strings.HasPrefix(name, "background"), strings.HasPrefix(name, "outline"),
				strings.HasSuffix(name, "color"), strings.HasSuffix(name, "radius"):
			case drawnDecls[name]:
				stirs |= stirsInside
			case strings.HasPrefix(name, "margin"), strings.HasPrefix(name, "--"):
				stirs |= stirsInside | stirsAfter | stirsBack
			default:
				stirs |= stirsInside | stirsAfter
			}
		}
		i = end + 1
	}
	return stirs
}

// animation notes what the @keyframes rule with the name in pre does. Two can have the same
// name, and which of them a mail app uses is not worked out.
func (sh *sheet) animation(pre, body string) {
	sh.keep(motionName(pre), body)
	if stirs := motionOf(body); stirs != 0 {
		if sh.motions == nil {
			sh.motions = map[string]uint8{}
		}
		sh.motions[motionName(pre)] |= stirs
		sh.motion |= stirs
	}
}

// motionName reads the name of an animation, which can be a string.
func motionName(s string) string {
	s = strings.Trim(s, cssSpaces+commentMark)
	if s != "" && (s[0] == '"' || s[0] == '\'') {
		return unquote(strings.Trim(s[:skipString(s, 0)], s[:1]))
	}
	name, _ := cssName(s)
	return name
}

// stirs is what the animations that decls ask for do. An animation that a later rule takes
// away counts too: often that is so in some windows only.
func (w *walker) stirs(decls []decl) (stirs uint8) {
	for _, d := range decls {
		if d.p != pMotion || !w.m.pay(len(d.v)/8) {
			continue
		}
		if isOpaque(d.v) || strings.Contains(d.v, `\`) {
			return w.sheet.motion
		}
		for _, name := range cssWords(d.v, ",") {
			if low := asciiLower(name); low == "inherit" || low == "revert-layer" {
				return w.sheet.motion
			}
			stirs |= w.sheet.motions[motionName(name)]
		}
	}
	return stirs
}

// astray is for a box of a size that is not known. It was read since was, and takes some room or
// none. item is true when it is a part of a flex row, side is true when it stands beside others, and back when a margin can also pull what comes
// next over it.
func (f *flow) astray(was *flow, item, side, back bool) {
	up, left := max(0, f.next()-was.y), max(0, f.x-f.left)
	if back {
		up, left = unknownPx, unknownPx
	}
	f.spread(was, side, rate{-up, unknownPx})
	if !side && len(f.floats) == len(was.floats) {
		return
	}
	f.xBy[2] = f.xBy[2].plus(rate{-left, unknownPx})
	if item { // the lines of the text next to it start beside it
		f.leftBy[2] = f.leftBy[2].plus(unknownMore[2])
	}
	f.grow(unknownMore, nil) // it can be on the line below too
}
