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
	case "url":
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
		return ok && number && len(at) <= 4 && all(at, 'p', atWords) &&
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
