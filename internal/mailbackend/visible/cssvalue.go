// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// opaqueValue stands for a value set through var(), env() or attr(). It is valid CSS and
// its result is not known here, so it counts as hiding.
const opaqueValue = "var()"

const cssSpaces = " \t\n\r\f"

func cssSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func cssTrim(s string) string { return strings.Trim(s, cssSpaces) }

// cssFields splits at CSS white space. A no-break space is not CSS white space.
func cssFields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r < 0x80 && cssSpace(byte(r)) })
}

// asciiLower lowers A to Z only. CSS matches names that way, and Unicode case folding
// would make a Kelvin sign equal a k.
func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

func isOpaque(v string) bool {
	for i := 0; i < len(v); i++ {
		if v[i] != '(' {
			continue
		}
		j := i
		for j > 0 && nameChar(v[j-1]) {
			j--
		}
		switch name := v[j:i]; {
		case opaqueFuncs[name]:
			return true
		case mathFuncs[name]:
			// Math that cannot be worked out here, such as a division by zero or
			// "infinity", still has a value in a mail app.
			p := lenParser{s: v, i: j, c: lenCtx{16, 100, 16}}
			l, ok := p.value()
			if !ok || math.IsNaN(l.v) || math.IsInf(l.v, 0) {
				return true
			}
			i = p.i - 1
		}
	}
	return false
}

// opaqueFuncs are the functions whose result is not known here.
var opaqueFuncs = words("var env attr round mod rem sin cos tan asin acos atan atan2 pow sqrt hypot log exp abs sign " +
	"calc-size anchor anchor-size sibling-index sibling-count if random progress inherit toggle")

var mathFuncs = words("calc -webkit-calc -moz-calc min max clamp")

func nameChar(c byte) bool {
	return c >= 0x80 || c == '-' || c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// skipString returns the index after the CSS string that starts at s[i]. A string ends at
// its quote or at a line break, as in a browser.
func skipString(s string, i int) int {
	quote := s[i]
	for i++; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '\n':
			return i
		case quote:
			return i + 1
		}
	}
	return len(s)
}

// stripComments replaces each CSS comment with a space, so a comment still splits a word.
func stripComments(s string) string {
	if !strings.Contains(s, "/*") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		switch {
		case s[i] == '"' || s[i] == '\'':
			end := skipString(s, i)
			b.WriteString(s[i:end])
			i = end
		case s[i] == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return b.String()
			}
			b.WriteByte(' ')
			i += end + 4
		default:
			b.WriteByte(s[i])
			i++
		}
	}
	return b.String()
}

// escaped decodes the CSS escape that follows a backslash. n is the number of bytes read.
func escaped(rest string) (r rune, n int) {
	if rest == "" {
		return utf8.RuneError, 0
	}
	if hexVal(rest[0]) < 0 {
		if rest[0] == '\n' {
			return utf8.RuneError, 1
		}
		return utf8.DecodeRuneInString(rest)
	}
	v := 0
	for n < 6 && n < len(rest) && hexVal(rest[n]) >= 0 {
		v = v*16 + hexVal(rest[n])
		n++
	}
	if n < len(rest) && cssSpace(rest[n]) {
		n++
	}
	if v == 0 || v > utf8.MaxRune || (v >= 0xD800 && v <= 0xDFFF) {
		return utf8.RuneError, n
	}
	return rune(v), n
}

// unescape decodes CSS escapes in a property name or value. An escape may spell a letter,
// or a hex digit of a #colour. Any other escaped character would not mean in CSS what the
// bare character means, so it becomes U+FFFD and the declaration is dropped.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	hash := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"', '\'':
			end := skipString(s, i)
			b.WriteString(s[i:end])
			i = end - 1
			hash = false
		case '\\':
			r, n := escaped(s[i+1:])
			i += n
			letter := r < 0x80 && ((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_')
			if !letter && r < 0x80 && (!hash || hexVal(byte(r)) < 0) {
				r = utf8.RuneError
			}
			b.WriteRune(r)
		default:
			if c == '#' {
				hash = true
			} else if !nameChar(c) {
				hash = false
			}
			b.WriteByte(c)
		}
	}
	return b.String()
}

// splitTop splits s at each sep that is outside a string and outside brackets.
func splitTop(s string, sep func(byte) bool) []string {
	var out []string
	start, depth := 0, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\'':
			i = skipString(s, i) - 1
		case c == '\\':
			i++
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			if depth > 0 {
				depth--
			}
		case depth == 0 && sep(c):
			if start < i {
				out = append(out, s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func isComma(c byte) bool { return c == ',' }

// cssFunc is one name(args) of a value such as a transform.
type cssFunc struct{ name, args string }

// funcList reads a value made only of functions. ok is false when it has anything else.
func funcList(v string) (out []cssFunc, ok bool) {
	for _, f := range splitTop(v, cssSpace) {
		open := strings.IndexByte(f, '(')
		if open <= 0 || f[len(f)-1] != ')' {
			return nil, false
		}
		out = append(out, cssFunc{f[:open], f[open+1 : len(f)-1]})
	}
	return out, len(out) > 0
}

// list splits the arguments at commas and white space.
func (f cssFunc) list() []string {
	return splitTop(f.args, func(c byte) bool { return c == ',' || cssSpace(c) })
}

// length is a CSS length in px. unitless is true for a plain number and pct for a value
// that has a percentage in it.
type length struct {
	v        float64
	unitless bool
	pct      bool
}

// lenCtx says what a relative unit is worth in px: 1em, 100% and 1rem.
type lenCtx struct{ em, pct, rem float64 }

var units = map[string]float64{
	"px": 1, "pt": 4.0 / 3, "pc": 16, "in": 96, "cm": 96 / 2.54, "mm": 96 / 25.4, "q": 96 / 101.6,
	// A viewport is taken to be 1000px on each side.
	"vw": 10, "vh": 10, "vmin": 10, "vmax": 10, "vi": 10, "vb": 10, "svw": 10, "svh": 10, "lvw": 10,
	"lvh": 10, "dvw": 10, "dvh": 10, "svmin": 10, "svmax": 10, "lvmin": 10, "lvmax": 10, "dvmin": 10, "dvmax": 10,
}

// evalLength works out a length, a percentage or a number, also inside calc(), min(),
// max() and clamp(). ok is false when s is none of those.
func evalLength(s string, c lenCtx) (length, bool) {
	p := lenParser{s: s, c: c}
	v, ok := p.value()
	p.ws()
	if !ok || p.i != len(p.s) || math.IsNaN(v.v) || math.IsInf(v.v, 0) {
		return length{}, false
	}
	return v, true
}

type lenParser struct {
	s     string
	i     int
	c     lenCtx
	depth int
}

func (p *lenParser) ws() bool {
	start := p.i
	for p.i < len(p.s) && cssSpace(p.s[p.i]) {
		p.i++
	}
	return p.i > start
}

func (p *lenParser) eat(prefix string) bool {
	if strings.HasPrefix(p.s[p.i:], prefix) {
		p.i += len(prefix)
		return true
	}
	return false
}

func (p *lenParser) value() (length, bool) {
	p.ws()
	if p.depth++; p.depth > 32 {
		return length{}, false
	}
	defer func() { p.depth-- }()
	switch {
	case p.eat("calc("), p.eat("-webkit-calc("), p.eat("-moz-calc("), p.eat("("):
		v, ok := p.sum()
		p.ws()
		return v, ok && p.eat(")")
	case p.eat("min("):
		return p.fold(math.Min, 0)
	case p.eat("max("):
		return p.fold(math.Max, 0)
	case p.eat("clamp("):
		return p.fold(nil, 3)
	}
	return p.number()
}

// fold reads the arguments of min(), max() or clamp().
func (p *lenParser) fold(pick func(a, b float64) float64, want int) (length, bool) {
	var args []length
	for {
		v, ok := p.sum()
		if !ok {
			return length{}, false
		}
		args = append(args, v)
		p.ws()
		if p.eat(")") {
			break
		}
		if !p.eat(",") {
			return length{}, false
		}
	}
	if want > 0 && len(args) != want {
		return length{}, false
	}
	out := args[0]
	if pick == nil {
		out.v = math.Max(args[0].v, math.Min(args[1].v, args[2].v))
	}
	for _, a := range args[1:] {
		if pick != nil {
			out.v = pick(out.v, a.v)
		}
		out.pct = out.pct || a.pct
		out.unitless = out.unitless && a.unitless
	}
	return out, true
}

func (p *lenParser) sum() (length, bool) {
	v, ok := p.product()
	for ok {
		spaced := p.ws()
		if !spaced || p.i+1 >= len(p.s) || (p.s[p.i] != '+' && p.s[p.i] != '-') || !cssSpace(p.s[p.i+1]) {
			break
		}
		minus := p.s[p.i] == '-'
		p.i++
		var rhs length
		if rhs, ok = p.product(); !ok {
			break
		}
		if minus {
			rhs.v = -rhs.v
		}
		v = length{v.v + rhs.v, v.unitless && rhs.unitless, v.pct || rhs.pct}
	}
	return v, ok
}

func (p *lenParser) product() (length, bool) {
	v, ok := p.value()
	for ok {
		// The space before a + or a - is for sum to see.
		before := p.i
		p.ws()
		if p.i >= len(p.s) || (p.s[p.i] != '*' && p.s[p.i] != '/') {
			p.i = before
			break
		}
		div := p.s[p.i] == '/'
		p.i++
		var rhs length
		if rhs, ok = p.value(); !ok {
			break
		}
		if div {
			if rhs.v == 0 || !rhs.unitless {
				return length{}, false
			}
			rhs.v = 1 / rhs.v
		}
		v = length{v.v * rhs.v, v.unitless && rhs.unitless, v.pct || rhs.pct}
	}
	return v, ok
}

func (p *lenParser) number() (length, bool) {
	start := p.i
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		p.i++
	}
	digits := 0
	for ; p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9'; p.i++ {
		digits++
	}
	if p.i+1 < len(p.s) && p.s[p.i] == '.' && p.s[p.i+1] >= '0' && p.s[p.i+1] <= '9' {
		for p.i++; p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9'; p.i++ {
			digits++
		}
	}
	if digits == 0 {
		return length{}, false
	}
	// An exponent needs a digit after it. Without one the e starts a unit such as em.
	if j := p.i; j < len(p.s) && p.s[j] == 'e' {
		if j++; j < len(p.s) && (p.s[j] == '+' || p.s[j] == '-') {
			j++
		}
		if j < len(p.s) && p.s[j] >= '0' && p.s[j] <= '9' {
			for ; j < len(p.s) && p.s[j] >= '0' && p.s[j] <= '9'; j++ {
			}
			p.i = j
		}
	}
	v, err := strconv.ParseFloat(p.s[start:p.i], 64)
	if err != nil {
		return length{}, false
	}
	unitStart := p.i
	for p.i < len(p.s) && (p.s[p.i] == '%' || (p.s[p.i] >= 'a' && p.s[p.i] <= 'z')) {
		p.i++
	}
	switch unit := p.s[unitStart:p.i]; unit {
	case "":
		return length{v: v, unitless: true}, true
	case "%":
		return length{v: v * p.c.pct / 100, pct: true}, true
	case "em":
		return length{v: v * p.c.em}, true
	case "ex", "ch":
		return length{v: v * p.c.em / 2}, true
	case "lh":
		return length{v: v * p.c.em * 1.2}, true
	case "rem":
		return length{v: v * p.c.rem}, true
	case "rlh":
		return length{v: v * p.c.rem * 1.2}, true
	default:
		scale, ok := units[unit]
		return length{v: v * scale}, ok
	}
}
