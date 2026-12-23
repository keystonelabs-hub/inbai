// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"unicode"
)

// previewRunes is the longest preview, in characters.
const previewRunes = 256

const (
	zwnj        = 0x200C
	zwj         = 0x200D
	textStyle   = 0xFE0E
	emojiStyle  = 0xFE0F
	brailleFill = 0x2800
)

// Clean removes characters a person cannot see. removed is true when one was removed that
// can carry hidden text: a zero-width space, a direction override, a Unicode tag character,
// a control character and the like. A soft hyphen, a byte order mark and a direction mark
// are removed without setting it, because ordinary mail has them.
// Invalid UTF-8 becomes U+FFFD. Clean of its own result changes nothing.
func Clean(s string) (out string, removed bool) {
	if plainASCII(s) {
		return s, false
	}
	in := []rune(s)
	kept := make([]rune, 0, len(in))
	for i := 0; i < len(in); i++ {
		c := in[i]
		switch {
		case c == brailleFill:
			// One or two blank braille cells are left alone. A longer run is padding.
			if end, n := brailleRun(in, i); n >= 3 {
				removed = true
				i = end - 1
				continue
			}
			kept = append(kept, c)
		case dropQuietly(c):
		case dropAndTell(c):
			removed = true
		case c == zwnj || c == zwj:
			next := rune(-1)
			if i+1 < len(in) {
				next = in[i+1]
			}
			if keepJoiner(c, last(kept), next) {
				kept = append(kept, c)
			} else {
				removed = true
			}
		case c == textStyle || c == emojiStyle:
			if shown(last(kept)) {
				kept = append(kept, c)
			} else {
				removed = true
			}
		case mongolianStyle(c):
			if prev := last(kept); unicode.Is(unicode.Mongolian, prev) && unicode.IsLetter(prev) {
				kept = append(kept, c)
			} else {
				removed = true
			}
		default:
			kept = append(kept, c)
		}
	}
	return string(kept), removed
}

// Preview is the start of text on one line: white space becomes single spaces and at most
// 256 characters are kept.
func Preview(text string) string {
	var b strings.Builder
	n, space := 0, false
	for _, r := range text {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && n > 0 {
			if n+1 >= previewRunes {
				break
			}
			b.WriteByte(' ')
			n++
		}
		space = false
		if n >= previewRunes {
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func plainASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x7F || (c < 0x20 && c != '\t' && c != '\n' && c != '\r') {
			return false
		}
	}
	return true
}

func last(r []rune) rune {
	if len(r) == 0 {
		return -1
	}
	return r[len(r)-1]
}

// brailleRun counts the blank braille cells from i on. Characters that Clean removes in
// that place anyway do not end the run. end is the index after the last cell.
func brailleRun(in []rune, i int) (end, n int) {
	for j := i; j < len(in); j++ {
		c := in[j]
		switch {
		case c == brailleFill:
			n++
			end = j + 1
		case dropQuietly(c), dropAndTell(c), mongolianStyle(c), c == zwnj, c == zwj, c == textStyle, c == emojiStyle:
		default:
			return end, n
		}
	}
	return end, n
}

// mongolianStyle is true for a character that picks the form of the Mongolian letter
// before it. After anything else it draws nothing.
func mongolianStyle(c rune) bool { return (c >= 0x180B && c <= 0x180D) || c == 0x180F }

// dropQuietly lists invisible characters that ordinary mail has.
func dropQuietly(c rune) bool {
	switch c {
	case 0x00AD, 0xFEFF, 0x200E, 0x200F, 0x061C:
		return true
	}
	return false
}

// dropAndTell lists invisible characters that can carry text a person does not see.
func dropAndTell(c rune) bool {
	switch {
	case c < 0x20:
		return c != '\t' && c != '\n' && c != '\r'
	case c < 0x7F:
		return false
	case c <= 0x9F: // DEL and the C1 controls
		return true
	case c < 0x034F:
		return false
	}
	switch c {
	case 0x034F, 0x115F, 0x1160, 0x17B4, 0x17B5, 0x180E, 0x200B, 0x3164, 0xFFA0:
		return true
	}
	return (c >= 0x202A && c <= 0x202E) ||
		(c >= 0x2060 && c <= 0x206F) ||
		(c >= 0xFE00 && c <= 0xFE0D) ||
		(c >= 0xFFF9 && c <= 0xFFFB) ||
		(c >= 0x1BCA0 && c <= 0x1BCA3) ||
		(c >= 0x1D173 && c <= 0x1D17A) ||
		(c >= 0xE0000 && c <= 0xE007F) ||
		(c >= 0xE0100 && c <= 0xE01EF)
}

// joinerScripts are the scripts that use a zero-width joiner or non-joiner between letters.
var joinerScripts = []*unicode.RangeTable{
	unicode.Arabic, unicode.Syriac, unicode.Nko, unicode.Mongolian, unicode.Devanagari,
	unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati, unicode.Oriya, unicode.Tamil,
	unicode.Telugu, unicode.Kannada, unicode.Malayalam, unicode.Sinhala, unicode.Tibetan,
	unicode.Myanmar, unicode.Khmer,
}

func joinerLetter(c rune) bool {
	return c >= 0x0600 && !dropAndTell(c) && !mongolianStyle(c) && unicode.In(c, joinerScripts...) && (unicode.IsLetter(c) || unicode.IsMark(c))
}

// pictograph is true for the characters an emoji sequence is built from.
func pictograph(c rune) bool {
	return (c >= 0x1F000 && c <= 0x1FAFF) || (c >= 0x2600 && c <= 0x27BF) ||
		(c >= 0x2300 && c <= 0x23FF) || (c >= 0x2B00 && c <= 0x2BFF) || (c >= 0x2190 && c <= 0x21FF)
}

// keepJoiner keeps a joiner between two letters of a script that needs it, and a
// zero-width joiner inside an emoji sequence. prev is the last kept character.
func keepJoiner(c, prev, next rune) bool {
	if joinerLetter(prev) && joinerLetter(next) {
		return true
	}
	return c == zwj && (pictograph(prev) || prev == emojiStyle) && pictograph(next)
}

// shown is true when c is a character a variation selector can follow.
func shown(c rune) bool {
	switch c {
	case -1, zwnj, zwj, textStyle, emojiStyle, brailleFill:
		return false
	}
	return !unicode.IsSpace(c)
}
