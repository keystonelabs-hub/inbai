// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "slices"

var (
	horizontal     = words("left right")
	vertical       = words("top bottom")
	backBoxes      = words("border-box padding-box content-box text")
	repeatWords    = words("repeat no-repeat space round")
	oneRepeatWords = words("repeat-x repeat-y")
	attachWords    = words("scroll fixed local")
)

// backLayer is one layer of a background.
type backLayer struct {
	image, colour string // "" when the layer has none
	placed        bool   // it says where the image goes, how large it is or how it repeats
	doubt         bool   // a browser may drop the image function
}

// readBackLayer reads one layer of a background as a browser does: each part once, in any
// order, with the words of one part next to each other. ok is false when a browser takes
// something else. v is lower case.
func readBackLayer(v string) (l backLayer, ok bool) {
	if v == "" || v[0] == '/' || v[len(v)-1] == '/' {
		return l, false
	}
	halves := splitTop(v, func(c byte) bool { return c == '/' })
	f := cssWords(halves[0], "")
	size := 0 // where the words after the slash start, or 0 without a slash
	if len(halves) == 2 && len(f) > 0 {
		size = len(f)
		f = append(f, cssWords(halves[1], "")...)
	}
	if len(f) == 0 || len(halves) > 2 || size == len(f) {
		return l, false
	}
	var place, repeat, attach, image bool
	placeEnd := 0
	var boxes []string
	// run is how many words from f[i] on, and not past the slash, belong to the same part.
	run := func(i, most int, is func(string) bool) int {
		n := 0
		for i+n < len(f) && n < most && (n == 0 || i+n != size) && is(f[i+n]) {
			n++
		}
		return n
	}
	for i := 0; i < len(f); {
		w, n := f[i], 1
		_, kind := parseColour(w)
		switch {
		case size > 0 && i == size: // it comes right after the place
			n = run(i, 2, func(w string) bool { return w == "auto" || validLength(w) && !belowZero(w) })
			if w == "cover" || w == "contain" {
				n = 1
			}
			if n == 0 || placeEnd != size {
				return l, false
			}
			l.placed = true
		case isPlaceWord(w):
			n = run(i, 4, isPlaceWord)
			if place || !validPlace(f[i:i+n]) {
				return l, false
			}
			place, placeEnd, l.placed = true, i+n, true
		case repeatWords[w] || oneRepeatWords[w]:
			if repeat {
				return l, false
			}
			if repeatWords[w] {
				n = run(i, 2, func(w string) bool { return repeatWords[w] })
			}
			repeat, l.placed = true, true
		case attachWords[w] && !attach:
			attach = true
		case (w == "none" || func() bool {
			rest, ok, doubt := readImage(w, false)
			if ok && rest == "" {
				l.doubt = l.doubt || doubt
				return true
			}
			return false
		}()) && !image:
			image, l.image = true, w
		case backBoxes[w] && len(boxes) < 2 && (w != "text" || !slices.Contains(boxes, w)):
			boxes = append(boxes, w)
		case kind != colourBad && kind != colourInherit && l.colour == "" || w == "currentcolor" && l.colour == "":
			l.colour = w
		default:
			return l, false
		}
		i += n
	}
	return l, true
}

func isPlaceWord(w string) bool { return atWords[w] || validLength(w) }

// validPlace reads the place of a background: a word or a length for each way, or a side
// with how far from it. A word for the one way does not go with a second one for that way,
// and a length goes across only when it comes first.
func validPlace(f []string) bool {
	switch len(f) {
	case 1:
		return true
	case 2:
		if atWords[f[0]] && atWords[f[1]] {
			return (!horizontal[f[0]] || !horizontal[f[1]]) && (!vertical[f[0]] || !vertical[f[1]])
		}
		return !vertical[f[0]] && !horizontal[f[1]]
	}
	// Two sides, each with at most one length after it.
	var sides []string
	for i, w := range f {
		switch {
		case atWords[w]:
			sides = append(sides, w)
		case i == 0 || !atWords[f[i-1]] || f[i-1] == "center":
			return false
		}
	}
	return len(sides) == 2 && validPlace(sides)
}
