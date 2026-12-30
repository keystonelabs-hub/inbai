// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
	"strings"
)

// funcForm is what a function of a transform or a filter takes: one letter for each argument,
// which stand with commas between them, and how many of them it needs. See validArg.
type funcForm struct {
	least int
	args  string
}

var (
	transformForms = map[string]funcForm{
		"scale": {1, "ss"}, "scalex": {1, "s"}, "scaley": {1, "s"}, "scalez": {1, "s"}, "scale3d": {3, "sss"},
		"translate": {1, "pp"}, "translatex": {1, "p"}, "translatey": {1, "p"}, "translatez": {1, "l"}, "translate3d": {3, "ppl"},
		"rotate": {1, "a"}, "rotatex": {1, "a"}, "rotatey": {1, "a"}, "rotatez": {1, "a"}, "rotate3d": {4, "nnna"},
		"skew": {1, "aa"}, "skewx": {1, "a"}, "skewy": {1, "a"},
		"matrix": {6, "nnnnnn"}, "matrix3d": {16, "nnnnnnnnnnnnnnnn"}, "perspective": {1, "o"},
	}
	filterForms = map[string]funcForm{
		"brightness": {0, "S"}, "contrast": {0, "S"}, "grayscale": {0, "S"}, "invert": {0, "S"},
		"opacity": {0, "S"}, "saturate": {0, "S"}, "sepia": {0, "S"}, "blur": {0, "L"}, "hue-rotate": {0, "a"},
	}
)

// validArg is true for an argument of the kind a letter in a funcForm stands for: n is a
// number, s a number or a percentage, l a length, p a length or a percentage, a an angle and o
// a length or none. In S, L and o it is not below 0.
func validArg(kind byte, v string) bool {
	l, ok := evalLength(v, lenCtx{16, 100, 16, nil})
	switch kind {
	case 'n':
		return ok && l.unitless
	case 's':
		return isShare(v)
	case 'S':
		return isShare(v) && !belowZero(v)
	case 'p':
		return validLength(v)
	case 'l':
		return validLength(v) && !l.pct
	case 'L':
		return validLength(v) && !l.pct && !belowZero(v)
	case 'o':
		return v == "none" || validLength(v) && !l.pct && !belowZero(v)
	case 'a':
		n, zero := cssNumber(v)
		return zero && n == 0 || validAngle(v)
	}
	return false
}

// isShare is true for a number or a percentage. Math with a length beside the percentage is
// none: its result does not grow as much as what the percentage is a part of.
func isShare(v string) bool {
	if _, ok := cssNumber(strings.TrimSuffix(v, "%")); ok {
		return true
	}
	const many = 1e6
	one, ok := evalLength(v, lenCtx{16, 1, 16, nil})
	if !ok || !one.pct {
		return ok && one.unitless
	}
	more, ok := evalLength(v, lenCtx{16, many, 16, nil})
	return ok && math.Abs(more.v-one.v*many) <= math.Abs(more.v)/many
}

// commaList splits the arguments of a function. ok is false when there is nothing before or
// after a comma.
func commaList(args string) (list []string, ok bool) {
	if cssTrim(args) == "" {
		return nil, true
	}
	commas := 0
	list = splitTop(args, func(c byte) bool {
		if c == ',' {
			commas++
		}
		return c == ','
	})
	for i := range list {
		list[i] = cssTrim(list[i])
	}
	return list, len(list) == commas+1 && !slices.Contains(list, "")
}

// validFuncs is true when v is a list of functions that a browser takes in a transform or in a
// filter.
func validFuncs(v string, transform bool) bool {
	list, ok := funcList(v)
	return ok && !slices.ContainsFunc(list, func(f cssFunc) bool {
		forms := filterForms
		if transform {
			forms = transformForms
		} else if f.name == "url" {
			return false
		} else if f.name == "drop-shadow" {
			return !validShadow(f.args)
		}
		form, known := forms[f.name]
		args, ok := commaList(f.args)
		if !known || !ok || len(args) < form.least || len(args) > len(form.args) {
			return true
		}
		for i, a := range args {
			if !validArg(form.args[i], a) {
				return true
			}
		}
		return false
	})
}

// validShadow is true for two or three lengths, with at most a colour before or after them.
func validShadow(args string) bool {
	var lengths, colours int
	last := false // the word before this one is a length
	for _, w := range cssWords(args, "") {
		if !validArg('l', w) {
			if _, kind := parseColour(w); kind == colourBad {
				return false
			}
			colours++
			last = false
			continue
		}
		if lengths++; lengths > 1 && !last || lengths == 3 && belowZero(w) {
			return false
		}
		last = true
	}
	return colours <= 1 && (lengths == 2 || lengths == 3)
}

// validClipPath is true for a shape, a box it goes by, or one of each.
func validClipPath(f []string) bool {
	shapes, boxes := 0, 0
	for _, w := range f {
		list, ok := funcList(w)
		switch {
		case boxWords[w] && w != "text":
			boxes++
		case ok && len(list) == 1 && validShape(list[0]):
			shapes++
		default:
			return false
		}
	}
	return shapes <= 1 && boxes <= 1 && len(f) > 0
}

var (
	atWords     = words("left right top bottom center")
	radiusWords = words("closest-side farthest-side")
	fillWords   = words("nonzero evenodd")
)

// validShape reads the arguments of a shape in a clip-path.
func validShape(f cssFunc) bool {
	all := func(list []string, kind byte, or map[string]bool) bool {
		return !slices.ContainsFunc(list, func(v string) bool { return !or[v] && !validArg(kind, v) })
	}
	commas, ok := commaList(f.args)
	if !ok {
		return false
	}
	switch f.name {
	case "url", "shape": // what is in a shape() is not read
		return true
	case "path":
		if len(commas) > 1 && fillWords[commas[0]] {
			commas = commas[1:]
		}
		return len(commas) == 1 && (commas[0][0] == '"' || commas[0][0] == '\'')
	case "polygon":
		// Before the points: how the shape is filled, how round its corners are, or both.
		if len(commas) > 1 {
			first := cssWords(commas[0], "")
			if fillWords[first[0]] {
				first = first[1:]
			}
			if len(first) == 0 || len(first) == 2 && first[0] == "round" && validArg('l', first[1]) && !belowZero(first[1]) {
				commas = commas[1:]
			}
		}
		return len(commas) > 0 && !slices.ContainsFunc(commas, func(v string) bool {
			point := cssWords(v, "")
			return len(point) != 2 || !all(point, 'p', nil)
		})
	}
	if len(commas) > 1 {
		return false
	}
	args := cssWords(f.args, "")
	split := func(word string) (after []string, ok bool) {
		at := slices.Index(args, word)
		if at < 0 {
			return nil, true
		}
		args, after = args[:at], args[at+1:]
		return after, len(after) > 0
	}
	switch f.name {
	case "circle", "ellipse":
		at, ok := split("at")
		number := len(args) == 0 || f.name == "circle" && len(args) == 1 || f.name == "ellipse" && len(args) == 2
		return ok && number && all(at, 'p', atWords) && validCenter(at) &&
			!slices.ContainsFunc(args, func(v string) bool { return !radiusWords[v] && (!validLength(v) || belowZero(v)) })
	case "inset", "rect", "xywh":
		round, ok := split("round")
		corner := cssWords(strings.Join(round, " "), "/")
		if !ok || len(corner) > 8 || !all(corner, 'p', nil) || slices.ContainsFunc(corner, belowZero) {
			return false
		}
		switch f.name {
		case "inset":
			return len(args) >= 1 && len(args) <= 4 && all(args, 'p', nil)
		case "rect":
			return len(args) == 4 && all(args, 'p', autoWord)
		}
		return len(args) == 4 && all(args, 'p', nil) && !slices.ContainsFunc(args[2:], belowZero)
	}
	return false
}

// validCenter is true for no place, for one or two values, and for a length from each of two sides.
func validCenter(at []string) bool {
	const across, down = "left right", "top bottom"
	is := func(v, sides string) bool { return atWords[v] && v != "center" && strings.Contains(sides, v) }
	switch len(at) {
	case 0, 1:
		return true
	case 2:
		a, b := at[0], at[1]
		return !is(a, down) && !is(b, across) || (is(a, down) || a == "center") && (is(b, across) || b == "center")
	case 4:
		a, b := at[0], at[2]
		return !atWords[at[1]] && !atWords[at[3]] && (is(a, across) && is(b, down) || is(a, down) && is(b, across))
	}
	return false
}

var autoWord = words("auto")

// validDisplay is true for one word, or for how a box stands outside, how it lays out what is
// in it, and list-item, in any order.
func validDisplay(f []string) bool {
	if len(f) == 1 {
		return displayWords[f[0]]
	}
	outside, inside, item, flows := 0, 0, 0, true
	for _, w := range f {
		switch w {
		case "block", "inline":
			outside++
		case "list-item":
			item++
		case "flow", "flow-root":
			inside++
		case "table", "flex", "grid", "ruby", "math":
			inside, flows = inside+1, false
		default:
			return false
		}
	}
	return outside <= 1 && inside <= 1 && item <= 1 && (item == 0 || flows) && len(f) > 0
}

var (
	sideWords   = words("left right top bottom")
	radialWords = words("circle ellipse closest-side closest-corner farthest-side farthest-corner")
	// colourSpaceWords are valid CSS Color 4 interpolation colour spaces / hue methods.
	colourSpaceWords = words("in srgb srgb-linear display-p3 a98-rgb prophoto-rgb rec2020 lab oklch oklab xyz xyz-d50 xyz-d65 hsl hwb lch shorter longer increasing decreasing hue")
)

// validGradient validates a gradient function's arguments. doubt is true for browser-divergent
// prefixed gradients whose support differs across mail apps.
func validGradient(name, inside string) (ok, doubt bool) {
	inside = cssTrim(inside)
	if inside == "" || strings.ContainsAny(inside, "[]{}\"'") {
		return false, false
	}
	if strings.HasPrefix(name, "-moz-") {
		// Legacy Mozilla gradient syntax: check it has comma-separated parts without brackets/quotes.
		args, ok := commaList(inside)
		return ok && len(args) >= 2, true
	}
	if name == "-webkit-gradient" {
		args, ok := commaList(inside)
		if !ok || len(args) < 3 {
			return false, false
		}
		return args[0] == "linear" || args[0] == "radial", true
	}
	prefixed := strings.HasPrefix(name, "-webkit-")
	args, ok := commaList(inside)
	if !ok || len(args) < 2 {
		return false, false
	}
	start := 0
	base := strings.TrimPrefix(strings.TrimPrefix(name, "-webkit-"), "repeating-")
	if first := cssWords(args[0], ""); !isStopColour(first[0]) {
		switch base {
		case "linear-gradient":
			if !validLinearPrelude(first, prefixed) {
				return false, false
			}
		case "radial-gradient":
			if !validRadialPrelude(first) {
				return false, false
			}
		case "conic-gradient":
			if !validConicPrelude(first) {
				return false, false
			}
		default:
			return false, false
		}
		start = 1
	}
	if len(args)-start < 2 {
		// At least two stops unless an opaque substitution could expand to multiple stops.
		if !strings.Contains(inside, "var(") && !strings.Contains(inside, "env(") {
			return false, false
		}
	}
	conic := base == "conic-gradient"
	stops := 0
	for _, a := range args[start:] {
		f := cssWords(a, "")
		if len(f) == 0 {
			return false, false
		}
		if !isStopOrHint(f, conic) {
			return false, false
		}
		if len(f) > 1 || (!validStopPos(f[0], conic) && !isOpaque(f[0])) || isStopColour(f[0]) {
			stops++
		}
	}
	return stops > 0, prefixed
}

func isStopColour(w string) bool {
	if isOpaque(w) {
		return true
	}
	_, kind := parseColour(w)
	return kind != colourBad
}

func validStopPos(w string, conic bool) bool {
	if conic {
		n, zero := cssNumber(w)
		return (zero && n == 0) || validAngle(w) || (validLength(w) && strings.HasSuffix(w, "%"))
	}
	return validLength(w)
}

func isStopOrHint(f []string, conic bool) bool {
	if len(f) == 0 || len(f) > 3 {
		return false
	}
	if len(f) == 1 && (validStopPos(f[0], conic) || isOpaque(f[0])) {
		return true
	}
	if !isStopColour(f[0]) {
		return false
	}
	for _, w := range f[1:] {
		if !validStopPos(w, conic) && !isOpaque(w) {
			return false
		}
	}
	return true
}

func validLinearPrelude(f []string, prefixed bool) bool {
	if len(f) == 0 {
		return false
	}
	// Strip optional "in <colorspace> ..." clause.
	if in := slices.Index(f, "in"); in >= 0 {
		if in+1 >= len(f) || !colourSpaceWords[f[in+1]] {
			return false
		}
		for _, w := range f[in+1:] {
			if !colourSpaceWords[w] {
				return false
			}
		}
		if f = f[:in]; len(f) == 0 {
			return true
		}
	}
	if len(f) == 1 {
		n, zero := cssNumber(f[0])
		if validAngle(f[0]) || (zero && n == 0) {
			return true
		}
		return prefixed && (sideWords[f[0]] || f[0] == "center")
	}
	if f[0] == "to" && (len(f) == 2 || len(f) == 3) {
		if !sideWords[f[1]] {
			return false
		}
		if len(f) == 3 {
			if !sideWords[f[2]] {
				return false
			}
			if (horizontal[f[1]] && horizontal[f[2]]) || (vertical[f[1]] && vertical[f[2]]) {
				return false
			}
		}
		return true
	}
	if prefixed && len(f) == 2 && sideWords[f[0]] && sideWords[f[1]] {
		return (!horizontal[f[0]] || !horizontal[f[1]]) && (!vertical[f[0]] || !vertical[f[1]])
	}
	return false
}

func validRadialPrelude(f []string) bool {
	if len(f) == 0 {
		return false
	}
	if in := slices.Index(f, "in"); in >= 0 {
		if in+1 >= len(f) || !colourSpaceWords[f[in+1]] {
			return false
		}
		for _, w := range f[in+1:] {
			if !colourSpaceWords[w] {
				return false
			}
		}
		if f = f[:in]; len(f) == 0 {
			return true
		}
	}
	var at []string
	if i := slices.Index(f, "at"); i >= 0 {
		at, f = f[i+1:], f[:i]
		if len(at) == 0 || len(at) > 4 || !validPlace(at) {
			return false
		}
	}
	if len(f) > 3 {
		return false
	}
	for _, w := range f {
		if !radialWords[w] && (!validLength(w) || belowZero(w)) {
			return false
		}
	}
	return len(f) > 0 || len(at) > 0
}

func validConicPrelude(f []string) bool {
	if len(f) == 0 {
		return false
	}
	if in := slices.Index(f, "in"); in >= 0 {
		if in+1 >= len(f) || !colourSpaceWords[f[in+1]] {
			return false
		}
		for _, w := range f[in+1:] {
			if !colourSpaceWords[w] {
				return false
			}
		}
		if f = f[:in]; len(f) == 0 {
			return true
		}
	}
	var at []string
	if i := slices.Index(f, "at"); i >= 0 {
		at, f = f[i+1:], f[:i]
		if len(at) == 0 || len(at) > 4 || !validPlace(at) {
			return false
		}
	}
	switch len(f) {
	case 0:
		return len(at) > 0
	case 2:
		n, zero := cssNumber(f[1])
		return f[0] == "from" && (validAngle(f[1]) || (zero && n == 0))
	}
	return false
}

// validImageSetRes parses an image-set resolution token like 1x, 2dppx, 96dpi, 300dpcm.
// It returns its value in dppx and false if invalid or negative.
func validImageSetRes(w string) (float64, bool) {
	if w == "" || belowZero(w) {
		return 0, false
	}
	for _, u := range []struct {
		name string
		per  float64
	}{{"dppx", 1}, {"dpcm", 96 / 2.54}, {"dpi", 96}, {"x", 1}} {
		if num, ok := strings.CutSuffix(w, u.name); ok && num != "" {
			v, ok := cssNumber(num)
			return v / u.per, ok && v > 0
		}
	}
	return 0, false
}
