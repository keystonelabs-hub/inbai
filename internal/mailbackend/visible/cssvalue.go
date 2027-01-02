// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"errors"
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
	if strings.Contains(v, "cq") && hasUnit(v, containerUnits) || strings.Contains(v, "cap") && hasUnit(v, capUnits) {
		return true
	}
	if hasFunc(v, "-webkit-calc") {
		return true // not every browser knows this name, and one that does not drops the value
	}
	for i := 0; i < len(v); i++ {
		if v[i] == '"' || v[i] == '\'' {
			i = skipString(v, i) - 1
			continue
		}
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
			// "infinity", still has a value in a mail app. So does math whose result goes both
			// up and down when a window grows: no list of windows shows all it does.
			p := lenParser{s: v, i: j, c: lenCtx{16, 100, 16, nil}}
			l, ok := p.value()
			if p.area && !strings.Contains(v, "/") {
				continue // that is not a value, so the declaration has no effect
			}
			if !ok || math.IsNaN(l.v) || math.IsInf(l.v, 0) || l.turns() {
				return true
			}
			i = p.i - 1
		}
	}
	return false
}

// hasFunc is true when v calls the CSS function named target outside strings.
func hasFunc(v, target string) bool {
	for i := 0; i < len(v); i++ {
		if v[i] == '"' || v[i] == '\'' {
			i = skipString(v, i) - 1
			continue
		}
		if v[i] != '(' {
			continue
		}
		j := i
		for j > 0 && nameChar(v[j-1]) {
			j--
		}
		if v[j:i] == target {
			return true
		}
	}
	return false
}

// opaqueFuncs are the functions whose result is not known here.
var opaqueFuncs = words("var env attr round mod rem sin cos tan asin acos atan atan2 pow sqrt hypot log exp abs sign " +
	"calc-size anchor anchor-size sibling-index sibling-count if random progress inherit toggle")

var mathFuncs = words("calc -webkit-calc min max clamp")

func nameChar(c byte) bool {
	return c >= 0x80 || c == '-' || c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// skipString returns the index after the CSS string that starts at s[i]. A string ends at
// its quote or at a line break, as in a browser.
func skipString(s string, i int) int {
	end, _ := stringEnd(s, i)
	return end
}

// stringEnd is skipString. broken is true for a string that a line break ends. A browser
// does not use a value or a selector with one in it.
func stringEnd(s string, i int) (end int, broken bool) {
	quote := s[i]
	for i++; i < len(s); i++ {
		switch s[i] {
		case '\\':
			_, n := escaped(s[i+1:]) // it can take the line break after it
			i += n
		case '\n':
			return i, true
		case quote:
			return i + 1, false
		}
	}
	return len(s), false
}

// stringText is what stands between the quotes of the string s, with its escapes still in it. The
// style can end before the string does: it then goes on to the end, and a backslash that is the
// last sign of it means nothing.
func stringText(s string) string {
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if i+1 == len(s) {
				return s[1:i]
			}
			_, n := escaped(s[i+1:])
			i += n
		case s[0]:
			return s[1:i]
		}
	}
	return s[1:]
}

// commentMark stands where a comment was. It ends a word and is no space. A style has no
// such byte of its own: a browser reads it as U+FFFD, and so does stripComments.
const commentMark = "\x00"

// spaced makes each comment a space. That is right in a value, but not in a selector, where
// a space has a meaning: see joined.
func spaced(s string) string { return strings.ReplaceAll(s, commentMark, " ") }

// stripComments makes CSS ready for the functions that cut it into rules and declarations.
// Every line break is a line feed, and a comment is a commentMark. An address in url( )
// without quotes is one piece for a browser, so it is written without the characters that
// start or end a block: see plainURL. U+FFFD is put in what is not valid for a browser.
func stripComments(s string) string {
	if strings.ContainsAny(s, "\r\f\x00") {
		s = lineBreaks.Replace(s)
	}
	var b strings.Builder
	from, last := 0, 0 // s[:from] is written, and the last name with an escape ends at last
	put := func(upTo int, more string, next int) {
		b.WriteString(s[from:upTo])
		b.WriteString(more)
		from = next
	}
	for i := 0; i < len(s); {
		switch s[i] {
		case '"', '\'':
			quote := s[i : i+1]
			end, broken := stringEnd(s, i)
			if i = end; broken {
				put(i, quote+"\uFFFD", i) // closed, so that what is not valid stands outside it
			}
		case '/':
			if i++; i == len(s) || s[i] != '*' {
				continue
			}
			end := strings.Index(s[i+1:], "*/")
			if end < 0 {
				put(i-1, "", len(s))
				return b.String()
			}
			end += i + 3
			put(i-1, commentMark, end)
			i = end
		case '\\', '(':
			start := i
			for start > 0 && nameChar(s[start-1]) {
				start--
			}
			if start >= last+2 && strings.HasPrefix(s[start-2:], "<!--") {
				start += 2
			}
			for i < len(s) && (nameChar(s[i]) || escapes(s[i:])) {
				if s[i] == '\\' {
					_, n := escaped(s[i+1:])
					i += n
				}
				i++
				last = i
			}
			if i == len(s) || (s[i] != '(' && s[i] != '\\') {
				continue
			}
			url := s[i] == '(' && namesURL(s, start, i)
			if i++; !url {
				continue
			}
			addr, end := plainURL(s, i)
			if end < 0 {
				continue
			}
			if addr != s[i:end] || end == len(s) {
				put(i, addr+")", end+1)
			}
			i = end + 1
		default:
			i++
		}
	}
	if from == 0 {
		return s
	}
	if from < len(s) {
		b.WriteString(s[from:])
	}
	return b.String()
}

// escapes is true when an escape starts s. A backslash before a line break is none.
func escapes(s string) bool { return s[0] == '\\' && (len(s) == 1 || s[1] != '\n') }

// namesURL is true when the name s[start:end], which stands before a bracket, is url. After
// # or @ it is the name of something else.
func namesURL(s string, start, end int) bool {
	if n := end - start; n < 3 || (n > 3 && !strings.Contains(s[start:end], `\`)) {
		return false
	}
	if start > 0 && (s[start-1] == '#' || s[start-1] == '@') {
		return false
	}
	name, _ := ident(s[start:end])
	return name == "url"
}

// plainURL reads the address without quotes that starts at s[i], after url and its bracket.
// end is the index of the bracket that closes it, or len(s), or -1 when the address is in
// quotes. addr is U+FFFD for an address that a browser does not take.
func plainURL(s string, i int) (addr string, end int) {
	end = i
	for end < len(s) && cssSpace(s[end]) {
		end++
	}
	if end < len(s) && (s[end] == '"' || s[end] == '\'') {
		return "", -1
	}
	start, bad, space := i, false, false
	var b strings.Builder
	for ; end < len(s) && s[end] != ')'; end++ {
		c := s[end]
		if cssSpace(c) {
			space = true
			continue
		}
		bad = bad || space || c == '"' || c == '\'' || c == '(' || c < ' ' || c == 0x7F
		if c == '\\' {
			bad = bad || !escapes(s[end:])
			r, n := escaped(s[end+1:])
			b.WriteString(s[start:end])
			b.WriteString(addressMarks.Replace(string(r)))
			end += n
			start = end + 1
		}
	}
	if bad {
		return "\uFFFD", end
	}
	end = min(end, len(s))
	b.WriteString(s[min(start, end):end])
	return blockless.Replace(b.String()), end
}

// addressMarks writes what would end an address without quotes, and that an escape can put in
// one, in another way.
var addressMarks = strings.NewReplacer("(", "%28", ")", "%29", `"`, "%22", "'", "%27", `\`, "%5C", " ", "%20", "\n", "%0A", "\t", "%09")

// notValid is true for a value that stripComments or unescape found not valid for a browser.
// In a string any character is.
func notValid(v string) bool {
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '"', '\'':
			i = skipString(v, i) - 1
		case '\\':
			i++
		case "\uFFFD"[0]:
			if strings.HasPrefix(v[i:], "\uFFFD") {
				return true
			}
		}
	}
	return false
}

// blockless writes what has a meaning in CSS outside an address in another way.
var blockless = strings.NewReplacer("{", "%7B", "}", "%7D", "[", "%5B", "]", "%5D", "!", "%21", "\uFFFD", "%EF%BF%BD")

// blockEnd returns the index of the bracket that closes the one at s[i], or len(s). As in
// a browser, any other closing bracket before it is a part of the block.
func blockEnd(s string, i int) int {
	var room [16]byte
	open := room[:0]
	for ; i < len(s); i++ {
		switch c := s[i]; c {
		case '"', '\'':
			i = skipString(s, i) - 1
		case '\\':
			i++
		case '(':
			open = append(open, ')')
		case '[', '{':
			open = append(open, c+2)
		case ')', ']', '}':
			if c != open[len(open)-1] {
				continue
			}
			if open = open[:len(open)-1]; len(open) == 0 {
				return i
			}
		}
	}
	return len(s)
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
			if r == '-' && i+1 < len(s) {
				next := s[i+1]
				letter = (next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') || next == '-' || next == '_' || next == '\\'
			}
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
	start := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\'':
			i = skipString(s, i) - 1
		case c == '\\':
			i++
		case c == '(' || c == '[' || c == '{':
			i = blockEnd(s, i)
		case sep(c):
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

// cssWords splits s into words: at white space, at each character in seps, and between two
// tokens that stand together, as in 0-5px, 0%auto, 0"a" and scale(1)rotate(0). A slash or a
// comma, as in 12px/1, joins what is on its two sides, and any other character that is no part
// of a token joins what comes after it. All this is outside brackets.
func cssWords(s, seps string) []string {
	var out []string
	start, joins := 0, true
	for i := 0; i < len(s); {
		if cssSpace(s[i]) || strings.IndexByte(seps, s[i]) >= 0 {
			if start < i {
				out = append(out, s[start:i])
			}
			i++
			start, joins = i, true
			continue
		}
		end := tokenEnd(s, i)
		if !joins && (end > i || s[i] != '/' && s[i] != ',') {
			out = append(out, s[start:i])
			start = i
		}
		joins = end == i
		i = max(end, i+1)
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// tokenEnd returns the index after the token that starts at s[i]: a string, a number with
// its unit, a name, a name with # before it, or brackets with the name before them. It is i
// when none does.
func tokenEnd(s string, i int) int {
	end := i
	switch s[i] {
	case '"', '\'':
		return skipString(s, i)
	case '#':
		return nameEnd(s, i+1)
	case '(', '[', '{':
	default:
		if end = numberEnd(s, i); end > i {
			if end < len(s) && s[end] == '%' {
				return end + 1
			}
			if startsName(s[end:]) {
				end = nameEnd(s, end)
			}
			return end
		}
		if !startsName(s[i:]) {
			return i
		}
		if end = nameEnd(s, i); end == len(s) || s[end] != '(' {
			return end
		}
	}
	return min(blockEnd(s, end)+1, len(s))
}

// nameEnd returns the index after the characters of a CSS name that start at s[i].
func nameEnd(s string, i int) int {
	for i < len(s) && (nameChar(s[i]) || s[i] == '\\') {
		if s[i] == '\\' {
			i++
		}
		i++
	}
	return min(i, len(s))
}

// numberEnd returns the index after the CSS number that starts at s[i], or i when none does.
func numberEnd(s string, i int) int {
	digits := func(j int) int {
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		return j
	}
	from := i
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		from++
	}
	end := digits(from)
	if end < len(s) && s[end] == '.' {
		if part := digits(end + 1); part > end+1 {
			end = part
		}
	}
	if end == from {
		return i
	}
	// An exponent needs a digit after it. Without one the e starts a unit such as em.
	if end < len(s) && (s[end] == 'e' || s[end] == 'E') {
		power := end + 1
		if power < len(s) && (s[power] == '+' || s[power] == '-') {
			power++
		}
		if last := digits(power); last > power {
			end = last
		}
	}
	return end
}

// mostNumber is the greatest number a browser counts with in CSS. A greater one is as this.
const mostNumber = math.MaxFloat32

func limited(v float64) float64 { return max(-mostNumber, min(v, mostNumber)) }

// readNumber reads digits. One that is too large is mostNumber, with its sign.
func readNumber(s string) (v float64, ok bool) {
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, false
	}
	return limited(v), true
}

// cssNumber reads a CSS number without a unit.
func cssNumber(s string) (v float64, ok bool) {
	if s == "" || numberEnd(s, 0) != len(s) {
		return 0, false
	}
	return readNumber(s)
}

// belowZero is true for a number below 0, with or without a unit. One that is -0 is not, and
// neither is math: what gives less than 0 there is valid, and counts as 0.
func belowZero(v string) bool {
	n, _ := readNumber(v[:numberEnd(v, 0)])
	return n < 0
}

// isZero is true for a length of 0, however it is written.
func isZero(v string) bool {
	l, ok := evalLength(v, lenCtx{16, 100, 16, nil})
	return ok && l.v == 0 && !l.pct
}

// cssFunc is one name(args) of a value such as a transform.
type cssFunc struct{ name, args string }

// funcList reads a value made only of functions. ok is false when it has anything else.
func funcList(v string) (out []cssFunc, ok bool) {
	for _, f := range cssWords(v, "") {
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
	slope    *slopes // nil when nothing in it depends on what is around it
}

// slopes says how much a length grows when 1px is added to what a relative unit is a part
// of: the least and the most, because min(), max() and clamp() bend it.
type slopes [byUnits]struct{ lo, hi float64 }

const (
	byWidth = iota // of the window
	byHeight
	byPct
	byEm
	byRem
	byUnits
)

// turns is true for a length that goes both up and down when one thing around it grows.
func (l length) turns() bool {
	const none = 1e-9
	if l.slope != nil {
		for _, s := range l.slope {
			if s.lo < -none && s.hi > none {
				return true
			}
		}
	}
	return false
}

// rate is how much a length grows when one side of the window grows by 1px: the least and
// the most. Both are infinite when it is not known: see rateOver.
type rate struct{ lo, hi float64 }

// maxRate is far above the rate of any real length, and low enough that a sum of many rates
// still has the small ones in it.
const maxRate = 1e6

// rateOver is the rate from lo to hi, or the one that is not known when either is greater
// than maxRate or is not a number. Whatever is worked out from a rate that is not known
// is not known either.
func rateOver(lo, hi float64) rate { return rateWithin(maxRate, lo, hi) }

func rateWithin(most, lo, hi float64) rate {
	if lo >= -most && hi <= most {
		return rate{lo, hi}
	}
	return rate{math.Inf(-1), math.Inf(1)}
}

// rates has the rate for the width of the window and the one for its height. The third one
// is not a rate. It is how many px less, and how many px more, a length can be than it is
// taken to be. One that is not known at all, such as var(), counts as 0 and can be any
// number of px more, and less when it can be below 0.
// Two places with the same such length above them are still a known distance apart: see
// rates.since.
type rates [3]rate

var mostOf = [3]float64{maxRate, maxRate, mostPx}

var (
	unknownRates = rates{2: {-unknownPx, unknownPx}}
	unknownMore  = rates{2: {0, unknownPx}} // for a length that is never below 0
)

const (
	unknownPx = 1e6  // stands for any number of px
	knownPx   = 1e5  // up to this many px, how far off a length can be is known
	mostPx    = 1e12 // a sum of many unknownPx still has the small ones in it
)

// follow is true for a length that changes with the window, or is not known.
func (r rates) follow() bool { return r[0] != (rate{}) || r[1] != (rate{}) || r.unknown() }

func (r rates) unknown() bool { return r[2].lo < -knownPx || r[2].hi > knownPx }

// less is for a length that can be up to px shorter than it is taken to be.
func less(px float64) rates { return rates{2: {-max(px, 0), 0}} }

func (r rates) plus(o rates) rates {
	for i := range r {
		r[i] = rateWithin(mostOf[i], r[i].lo+o[i].lo, r[i].hi+o[i].hi)
	}
	return r
}

func (r rates) minus(o rates) rates {
	for i := range r {
		r[i] = rateWithin(mostOf[i], r[i].lo-o[i].hi, r[i].hi-o[i].lo)
	}
	return r
}

// times is r for a length that grows by lo to hi when the length r is for grows by 1px.
func (r rates) times(lo, hi float64) rates {
	if lo == 0 && hi == 0 {
		return rates{}
	}
	was := r
	for i := range r {
		a, b, c, d := r[i].lo*lo, r[i].lo*hi, r[i].hi*lo, r[i].hi*hi
		r[i] = rateWithin(mostOf[i], min(a, b, c, d), max(a, b, c, d))
	}
	if v := &r[2]; was.unknown() { // a part of any number of px is any number of px
		if v.lo < 0 {
			v.lo = min(v.lo, -unknownPx)
		}
		if v.hi > 0 {
			v.hi = max(v.hi, unknownPx)
		}
	}
	return r
}

// or is the rate of a length that is the one r is for in some windows and the one o is
// for in the others.
func (r rates) or(o rates) rates {
	for i := range r {
		r[i].lo, r[i].hi = min(r[i].lo, o[i].lo), max(r[i].hi, o[i].hi)
	}
	return r
}

// straight is true for a length that grows by the same amount for each px of the window.
func (r rates) straight() bool { return r[0].lo == r[0].hi && r[1].lo == r[1].hi }

// source is a new computed.lineSrc for lines whose height moves as fast as r.
func (r rates) source() *byte {
	if r.straight() {
		return nil
	}
	return new(byte)
}

// follows is the rate of a length with these slopes. box is the rate of what a percentage
// in it is a part of, and em and rem those of the two font sizes. A percentage that no
// min(), max() or clamp() bends only makes the length grow with its box, as all of a
// layout does: it counts when plain is true, which is for the size of a box that clips and
// for a length that hides text by its value, and beside another unit.
func (s *slopes) follows(box, em, rem rates, plain bool) (r rates) {
	if s == nil {
		return r
	}
	for i, by := range [...]int{byWidth, byHeight} {
		r[i] = rateOver(s[by].lo, s[by].hi)
	}
	r = r.plus(em.times(s[byEm].lo, s[byEm].hi)).plus(rem.times(s[byRem].lo, s[byRem].hi))
	if pct := s[byPct]; plain || pct.lo != pct.hi || r != (rates{}) {
		r = r.plus(box.times(pct.lo, pct.hi))
	}
	return r
}

// still is true for the window of a group that has no other window, so that no length
// in it moves.
func (w *window) still() bool { return w == nil || w.span == [2]float64{} }

// dip is how much lower a length that moves as fast as r can be in a window between the
// least and the greatest one of a group than it is in those two, and how much higher. A
// length that only goes up or only goes down as the window grows is the least in one of
// the two. One that falls by up to a and grows by up to b for each px is, between two
// windows that are span apart, at most a*b/(a+b)*span below the smaller one of its two
// values there. With a rate that is not known, or a length that can be less than it
// is taken to be, it can be any amount.
func (w *window) dip(r rates) (px float64) {
	const none = 1e-6
	if r[2].lo < -knownPx {
		return infinite
	}
	if px = -min(r[2].lo, 0); w == nil {
		return px
	}
	for i, side := range r[:2] {
		switch a, b := -side.lo, side.hi; {
		case w.span[i] == 0 || a <= none || b <= none:
		case math.IsInf(b, 1):
			return b
		default:
			px += a * b / (a + b) * w.span[i]
		}
	}
	return px
}

// drift is how much lower a length that moves as fast as r can be in any window of the
// group than it is in this one, which can be the least, the greatest or one between them.
func (w *window) drift(r rates) (px float64) {
	if r[2].lo < -knownPx {
		return infinite
	}
	if px = -min(r[2].lo, 0); w == nil {
		return px
	}
	for i, side := range r[:2] {
		if w.span[i] > 0 {
			px += max(-side.lo, side.hi, 0) * w.span[i]
		}
	}
	return px
}

func (l length) times(k float64) length {
	l.v *= k
	if l.slope != nil {
		s := *l.slope
		for i := range s {
			if s[i].lo, s[i].hi = s[i].lo*k, s[i].hi*k; k < 0 {
				s[i].lo, s[i].hi = s[i].hi, s[i].lo
			}
		}
		l.slope = &s
	}
	return l
}

func (l length) plus(o length) length {
	l.v, l.unitless, l.pct = l.v+o.v, l.unitless && o.unitless, l.pct || o.pct
	switch {
	case l.slope == nil:
		l.slope = o.slope
	case o.slope != nil:
		s := *l.slope
		for i := range s {
			s[i].lo, s[i].hi = s[i].lo+o.slope[i].lo, s[i].hi+o.slope[i].hi
		}
		l.slope = &s
	}
	return l
}

// bend is the slope of what min(), max() or clamp() picks from args.
func bend(args []length) *slopes {
	var out *slopes
	for n, a := range args {
		var s slopes
		if a.slope != nil {
			s = *a.slope
			if out == nil {
				out = &slopes{} // the ones before it have no slope
				if n == 0 {
					*out = s
				}
			}
		}
		if out != nil {
			for i := range s {
				out[i].lo, out[i].hi = min(out[i].lo, s[i].lo), max(out[i].hi, s[i].hi)
			}
		}
	}
	return out
}

// lenCtx says what a relative unit is worth in px: 1em, 100% and 1rem. A nil window is the
// desktop.
type lenCtx struct {
	em, pct, rem float64
	win          *window
}

// window is the size of the window a message is read in.
type window struct {
	w, h float64
	bars float64 // the part of the height left when the bars of a browser are shown
	// span is how much wider and how much higher the greatest window of its group is than
	// the least one: see group.
	span [2]float64
}

var desktopWindow = window{w: screenWidth, h: screenHeight, bars: 1}

var units = map[string]float64{
	"px": 1, "pt": 4.0 / 3, "pc": 16, "in": 96, "cm": 96 / 2.54, "mm": 96 / 25.4, "q": 96 / 101.6,
}

// windowUnits are the units that are a part of the window. The value is true for one that
// is smaller when the bars of a browser are shown.
var windowUnits = map[string]bool{
	"vw": false, "vh": false, "vmin": false, "vmax": false, "vi": false, "vb": false,
	"svw": false, "svh": true, "svmin": true, "svmax": true, "svi": false, "svb": true,
	"lvw": false, "lvh": false, "lvmin": false, "lvmax": false, "lvi": false, "lvb": false,
	"dvw": false, "dvh": true, "dvmin": true, "dvmax": true, "dvi": false, "dvb": true,
}

// containerUnits are a part of a container. Which box that is, is not worked out here.
var containerUnits = words("cqw cqh cqi cqb cqmin cqmax")

// capUnits are as high as a capital letter, which goes by the font. Not every browser knows them.
var capUnits = words("cap rcap")

// part is what one of a window unit is worth, and what of it comes from each side.
func (w *window) part(unit string) (px, byW, byH float64) {
	if w == nil {
		w = &desktopWindow
	}
	high := w.h
	if windowUnits[unit] {
		high *= w.bars
	}
	switch {
	case strings.HasSuffix(unit, "vmin"):
		return min(w.w, high) / 100, 0.01, 0.01
	case strings.HasSuffix(unit, "vmax"):
		return max(w.w, high) / 100, 0.01, 0.01
	case strings.HasSuffix(unit, "w"), strings.HasSuffix(unit, "i"):
		return w.w / 100, 0.01, 0
	}
	return high / 100, 0, 0.01
}

// evalLength works out a length, a percentage or a number, also inside calc(), min(),
// max() and clamp(). ok is false when s is none of those.
func evalLength(s string, c lenCtx) (length, bool) {
	return evalSlopes(s, c, false)
}

// evalSlopes is evalLength. With all, the length also has its slopes when it is one
// number outside math.
func evalSlopes(s string, c lenCtx, all bool) (length, bool) {
	p := lenParser{s: s, c: c, all: all}
	v, ok := p.value()
	p.ws()
	if !ok || p.i != len(p.s) || math.IsNaN(v.v) || math.IsInf(v.v, 0) {
		return length{}, false
	}
	v.v = limited(v.v) // with its unit, or as the result of math
	return v, true
}

type lenParser struct {
	s     string
	i     int
	c     lenCtx
	depth int
	all   bool // a number outside math has a slope too
	area  bool // it stopped at math that no browser takes: a length times a length, or plus a number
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
	case p.eat("calc("), p.eat("-webkit-calc("), p.depth > 1 && p.eat("("): // a bracket of its own is only in one of the others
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
	out.slope = bend(args)
	if pick == nil {
		out.v = math.Max(args[0].v, math.Min(args[1].v, args[2].v))
	}
	for _, a := range args[1:] {
		if a.unitless != out.unitless {
			p.area = true
			return length{}, false
		}
		if pick != nil {
			out.v = pick(out.v, a.v)
		}
		out.pct = out.pct || a.pct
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
		if v.unitless != rhs.unitless {
			p.area = true
			return length{}, false
		}
		if minus {
			rhs = rhs.times(-1)
		}
		v = v.plus(rhs)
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
		} else if !v.unitless && !rhs.unitless {
			p.area = true // one of the two has to be a number
			return length{}, false
		}
		out := v.times(rhs.v)
		if v.slope == nil {
			out.slope = rhs.times(v.v).slope
		}
		out.unitless, out.pct = v.unitless && rhs.unitless, v.pct || rhs.pct
		v = out
	}
	return v, ok
}

func (p *lenParser) number() (length, bool) {
	end := numberEnd(p.s, p.i)
	v, ok := readNumber(p.s[p.i:end])
	if !ok {
		return length{}, false
	}
	p.i = end
	unitStart := p.i
	for p.i < len(p.s) && (p.s[p.i] == '%' || (p.s[p.i] >= 'a' && p.s[p.i] <= 'z')) {
		p.i++
	}
	unit := p.s[unitStart:p.i]
	switch unit {
	case "":
		return length{v: v, unitless: true}, true
	case "%":
		return p.relative(length{v: v * p.c.pct / 100, pct: true}, byPct, v/100), true
	case "em", "ic":
		return p.relative(length{v: v * p.c.em}, byEm, v), true
	case "ex", "ch", "cap":
		return p.relative(length{v: v * p.c.em / 2}, byEm, v/2), true
	case "lh":
		return p.relative(length{v: v * p.c.em * 1.2}, byEm, v*1.2), true
	case "rem", "ric":
		return p.relative(length{v: v * p.c.rem}, byRem, v), true
	case "rex", "rch", "rcap":
		return p.relative(length{v: v * p.c.rem / 2}, byRem, v/2), true
	case "rlh":
		return p.relative(length{v: v * p.c.rem * 1.2}, byRem, v*1.2), true
	}
	if _, ok := windowUnits[unit]; ok {
		px, byW, byH := p.c.win.part(unit)
		if p.all && byW > 0 && byH > 0 {
			// It is a part of the smaller or the greater side, so it grows with one side or
			// not at all.
			l := p.sloped(length{v: v * px}, byWidth, min(0, v*byW), max(0, v*byW))
			return p.sloped(l, byHeight, min(0, v*byH), max(0, v*byH)), true
		}
		return p.relative(p.relative(length{v: v * px}, byWidth, v*byW), byHeight, v*byH), true
	}
	scale, ok := units[unit]
	return length{v: v * scale}, ok
}

// relative notes the slope of a number inside math. Outside it every length has one slope,
// which is noted only when all is set.
func (p *lenParser) relative(l length, by int, slope float64) length {
	if (p.depth < 2 && !p.all) || slope == 0 {
		return l
	}
	return p.sloped(l, by, slope, slope)
}

func (p *lenParser) sloped(l length, by int, lo, hi float64) length {
	s := slopes{}
	if l.slope != nil {
		s = *l.slope
	}
	s[by].lo, s[by].hi = lo, hi
	l.slope = &s
	return l
}
