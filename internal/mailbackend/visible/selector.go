// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

type simpleKind uint8

const (
	sTag simpleKind = iota
	sID
	sClass
	sAttr
	sTrue  // a part this package does not read: taken to match, and the rule is unsure
	sFalse // a state such as :hover, which is never true in a message at rest
	sNot
	sIs
	sLink
	sChecked
	sRoot
	sEmpty
	sNth
)

// simple is one test of a compound selector, such as .name or [type=x].
type simple struct {
	kind   simpleKind
	name   string
	op     byte // of an attribute test: 0 is presence, otherwise = ~ | ^ $ *
	val    string
	fold   bool // the attribute test ignores case
	list   []*selector
	a, b   int  // :nth-child(an+b)
	ofType bool // count only siblings with the same tag
	last   bool // count from the end
}

// selector is a complex selector: compound selectors joined by combinators.
type selector struct {
	parts [][]simple
	combs []byte // combs[i] joins parts[i] and parts[i+1]: ' ', '>', '+' or '~'
	spec  uint32 // specificity: ids, classes and types, 8 bits each
	never bool   // names a pseudo-element, so it matches no element
	side  prop   // pClearFirst or pClearLast when that is a box first or last in the element
	sign  bool   // that is the sign before a part of a list
}

const (
	maxCompounds     = 32
	maxSelectorDepth = 4 // of :not() and :is() inside each other
)

// stateWords are pseudo-classes for a state a message at rest is not in.
var stateWords = words("hover active focus focus-within focus-visible visited target target-within " +
	"fullscreen modal picture-in-picture popover-open user-invalid user-valid autofill -webkit-autofill " +
	"playing paused current past future")

// boxPseudoElements are pseudo-elements that style something other than the element's own text.
var boxPseudoElements = words("before after marker placeholder selection backdrop file-selector-button " +
	"cue grammar-error spelling-error target-text highlight")

type selParser struct {
	s      string
	i      int
	unsure bool // something was not understood: the rule may or may not apply
	depth  int
}

// parseSelectors reads a selector list. ok is false when it cannot be read at all.
// unsure is true when part of it was not understood and was taken to match.
func parseSelectors(s string) (sels []*selector, unsure, ok bool) {
	p := &selParser{s: joined(s)}
	sels, ok = p.list()
	return sels, p.unsure, ok && p.i == len(p.s)
}

// joined takes the comments out of a selector. Where that would make one word of two, it
// puts a character that no selector has, or a space when the second is a number.
func joined(s string) string {
	if !strings.Contains(s, commentMark) {
		return s
	}
	var b strings.Builder
	word, last := false, byte(0)
	for i := 0; i < len(s); {
		if s[i] != commentMark[0] {
			start := i
			if escapes(s[i:]) {
				_, n := escaped(s[i+1:])
				i, word = i+1+n, true
			} else {
				word = nameChar(s[i]) || s[i] == '#'
				i++
			}
			b.WriteString(s[start:i])
			last = s[start]
			continue
		}
		for i < len(s) && s[i] == commentMark[0] {
			i++
		}
		switch {
		case i == len(s):
		case word && (s[i] == '(' || startsName(s[i:])), s[i] == '=' && strings.IndexByte("~|^$*", last) >= 0:
			b.WriteByte('?')
		case word && nameChar(s[i]):
			b.WriteByte(' ')
		}
	}
	return b.String()
}

func (p *selParser) ws() bool {
	start := p.i
	for p.i < len(p.s) && cssSpace(p.s[p.i]) {
		p.i++
	}
	return p.i > start
}

func (p *selParser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *selParser) list() ([]*selector, bool) {
	var out []*selector
	for {
		sel, ok := p.complex()
		if !ok {
			return nil, false
		}
		out = append(out, sel)
		if p.peek() != ',' {
			return out, true
		}
		p.i++
	}
}

func (p *selParser) complex() (*selector, bool) {
	sel := &selector{}
	var spec [3]int
	for {
		p.ws()
		c, ok := p.compound(sel, &spec)
		if !ok {
			return nil, false
		}
		if sel.parts = append(sel.parts, c); len(sel.parts) > maxCompounds {
			// What is left of the selector matches the same elements, and maybe others.
			sel.parts, sel.combs, p.unsure = sel.parts[1:], sel.combs[1:], true
		}
		spaced := p.ws()
		comb := p.peek()
		switch comb {
		case 0, ',', ')':
			for _, n := range spec {
				sel.spec = sel.spec<<8 | uint32(min(n, 255))
			}
			return sel, true
		case '>', '+', '~':
			p.i++
		default:
			if !spaced {
				return nil, false
			}
			comb = ' '
		}
		sel.combs = append(sel.combs, comb)
	}
}

func (p *selParser) compound(sel *selector, spec *[3]int) ([]simple, bool) {
	var c []simple
	n := 0
	switch ch := p.peek(); {
	case ch == '*':
		p.i++
		n++
	case ch == '\\' || (nameChar(ch) && (ch < '0' || ch > '9')):
		name, ok := p.ident()
		if !ok {
			return nil, false
		}
		c = append(c, simple{kind: sTag, name: asciiLower(name)})
		spec[2]++
		n++
	}
	if p.peek() == '|' { // a namespace
		return nil, false
	}
	for {
		switch p.peek() {
		case '#', '.':
			kind := sClass
			if p.s[p.i] == '#' {
				kind = sID
				spec[0]++
			} else {
				spec[1]++
			}
			p.i++
			name, ok := p.ident()
			if !ok {
				return nil, false
			}
			c = append(c, simple{kind: kind, name: name})
		case '[':
			s, ok := p.attr()
			if !ok {
				return nil, false
			}
			c = append(c, s)
			spec[1]++
		case ':':
			if !p.pseudo(sel, &c, spec) {
				return nil, false
			}
		default:
			return c, n > 0
		}
		n++
	}
}

// ident reads a CSS identifier and decodes its escapes.
func (p *selParser) ident() (string, bool) {
	if !startsName(p.s[p.i:]) {
		return "", false
	}
	name, rest := cssName(p.s[p.i:])
	p.i = len(p.s) - len(rest)
	return name, name != ""
}

func (p *selParser) attr() (simple, bool) {
	s := simple{kind: sAttr}
	p.i++ // [
	p.ws()
	name, ok := p.ident()
	if !ok {
		return s, false
	}
	s.name = asciiLower(name)
	p.ws()
	if p.peek() == ']' {
		p.i++
		return s, true
	}
	switch op := p.peek(); op {
	case '=':
		s.op = '='
		p.i++
	case '~', '|', '^', '$', '*':
		if p.i+1 >= len(p.s) || p.s[p.i+1] != '=' {
			return s, false
		}
		s.op = op
		p.i += 2
	default:
		return s, false
	}
	p.ws()
	if q := p.peek(); q == '"' || q == '\'' {
		end := skipString(p.s, p.i)
		if end > len(p.s) || p.s[end-1] != q || end-1 == p.i {
			return s, false
		}
		s.val = unquote(p.s[p.i+1 : end-1])
		p.i = end
	} else if s.val, ok = p.ident(); !ok {
		return s, false
	}
	p.ws()
	if flag := p.peek(); flag == 'i' || flag == 'I' || flag == 's' || flag == 'S' {
		s.fold = flag == 'i' || flag == 'I'
		p.unsure = p.unsure || !s.fold // not every browser knows the s
		p.i++
		p.ws()
	}
	if p.peek() != ']' {
		return s, false
	}
	p.i++
	return s, true
}

// unquote decodes the escapes inside a CSS string.
func unquote(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		if i+1 < len(s) && s[i+1] == '\n' {
			i++
			continue
		}
		r, n := escaped(s[i+1:])
		b.WriteRune(r)
		i += n
	}
	return b.String()
}

// pseudo reads a pseudo-class or pseudo-element at p.i and adds its test to c.
func (p *selParser) pseudo(sel *selector, c *[]simple, spec *[3]int) bool {
	p.i++
	element := p.peek() == ':'
	if element {
		p.i++
	}
	raw, ok := p.ident()
	if !ok {
		return false
	}
	name, args, hasArgs := asciiLower(raw), "", false
	if p.peek() == '(' {
		end := matchParen(p.s, p.i)
		if end < 0 {
			return false
		}
		args, hasArgs = p.s[p.i+1:end], true
		p.i = end + 1
	}
	switch name {
	case "first-line", "first-letter":
		// These style the element's own text. The rule is kept and may only hide.
		p.unsure = true
		spec[2]++
		return true
	case "before":
		element, sel.side = true, pClearFirst
	case "after":
		element, sel.side = true, pClearLast
	case "marker":
		element, sel.sign = true, true
	}
	if element {
		sel.never = true
		spec[2]++
		// A browser drops a whole rule over a pseudo-element it does not know.
		p.unsure = p.unsure || !boxPseudoElements[name]
		return true
	}
	add := func(s simple) { *c = append(*c, s) }
	spec[1]++
	switch {
	case stateWords[name]:
		add(simple{kind: sFalse})
	case name == "checked":
		add(simple{kind: sChecked})
	case name == "disabled":
		add(simple{kind: sAttr, name: "disabled"})
	case name == "link" || name == "any-link":
		add(simple{kind: sLink})
	case name == "root":
		add(simple{kind: sRoot})
	case name == "empty":
		add(simple{kind: sEmpty})
	case name == "first-child":
		add(simple{kind: sNth, b: 1})
	case name == "last-child":
		add(simple{kind: sNth, b: 1, last: true})
	case name == "only-child":
		add(simple{kind: sNth, b: 1})
		add(simple{kind: sNth, b: 1, last: true})
	case name == "first-of-type":
		add(simple{kind: sNth, b: 1, ofType: true})
	case name == "last-of-type":
		add(simple{kind: sNth, b: 1, ofType: true, last: true})
	case name == "only-of-type":
		add(simple{kind: sNth, b: 1, ofType: true})
		add(simple{kind: sNth, b: 1, ofType: true, last: true})
	case hasArgs && strings.HasPrefix(name, "nth-"):
		s := simple{kind: sNth, ofType: strings.HasSuffix(name, "of-type"), last: strings.HasPrefix(name, "nth-last-")}
		switch name {
		case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type":
			if s.a, s.b, ok = nth(args); ok {
				add(s)
				return true
			}
		}
		p.unsure = true
	case hasArgs && (name == "not" || name == "is" || name == "where" || name == "matches" || name == "-webkit-any" || name == "-moz-any"):
		if p.depth >= maxSelectorDepth {
			p.unsure = true
			return true
		}
		spec[1]--
		inner := &selParser{s: args, depth: p.depth + 1}
		list, ok := inner.list()
		for _, s := range list {
			ok = ok && !s.never
		}
		if !ok || inner.i != len(args) || inner.unsure {
			p.unsure = true
			spec[1]++
			return true
		}
		kind, top := sIs, uint32(0)
		if name == "not" {
			kind = sNot
		}
		for _, s := range list {
			top = max(top, s.spec)
		}
		if name != "where" {
			spec[0] += int(top >> 16)
			spec[1] += int(top >> 8 & 0xFF)
			spec[2] += int(top & 0xFF)
		}
		// Chrome knows only the first of these names, with one compound selector in each place.
		long := slices.ContainsFunc(list, func(s *selector) bool { return len(s.parts) > 1 })
		p.unsure = p.unsure || name == "matches" || name == "-moz-any" || (name == "-webkit-any" && long)
		add(simple{kind: kind, list: list})
	default:
		p.unsure = true
	}
	return true
}

// matchParen returns the index of the ) that closes the ( at s[i], or -1.
func matchParen(s string, i int) int {
	if end := blockEnd(s, i); end < len(s) {
		return end
	}
	return -1
}

// nth reads the an+b of :nth-child(). It has a space only at its ends and around the sign
// before b. With one in another place it is not valid, and a browser drops the rule.
func nth(s string) (a, b int, ok bool) {
	s = asciiLower(cssTrim(s))
	switch s {
	case "odd":
		return 2, 1, true
	case "even":
		return 2, 0, true
	}
	head, tail, hasN := strings.Cut(s, "n")
	if !hasN {
		b, ok := readWhole(s)
		return 0, b, ok
	}
	switch head {
	case "", "+":
		a = 1
	case "-":
		a = -1
	default:
		if a, ok = readWhole(head); !ok {
			return 0, 0, false
		}
	}
	// With no space, n-3 is one name for a browser. It takes no number there that is too large.
	if _, err := strconv.ParseInt(tail, 10, 32); errors.Is(err, strconv.ErrRange) && tail[0] == '-' {
		return 0, 0, false
	}
	if tail = cssTrim(tail); tail != "" {
		num := cssTrim(tail[1:])
		if (tail[0] != '+' && tail[0] != '-') || num == "" || num[0] < '0' || num[0] > '9' {
			return 0, 0, false
		}
		if b, ok = readWhole(tail[:1] + num); !ok {
			return 0, 0, false
		}
	}
	if a == noChild || b == noChild {
		a, b = 0, 0
	}
	return a, b, true
}

// noChild stands for a number in an+b that is too large. A browser takes the rule, and then
// the selector finds nothing.
const noChild = 1 << 30

// readWhole reads digits with at most a sign before them.
func readWhole(s string) (v int, ok bool) {
	v, err := strconv.Atoi(s)
	if errors.Is(err, strconv.ErrRange) || v >= noChild || v < -noChild {
		return noChild, true
	}
	return v, err == nil
}

// matcher matches selectors against elements and counts the work it does.
type matcher struct {
	ctx      context.Context // stops work when the caller cancels, or nil
	checks   int             // calls to pay since the last ctx check
	steps    int             // work left
	rows     int             // work left for roomInRow
	sides    int             // work left for side
	sizes    int             // work left for measure
	spent    bool            // the work budget ran out, or ctx was cancelled
	canceled bool            // ctx was cancelled
	loose    bool            // the last match needed a class, id or value that differs in case only
}

func (m *matcher) step() bool { return m.pay(1) }

// left is all the work left.
func (m *matcher) left() int { return m.steps + m.rows + m.sides + m.sizes }

// pay takes n steps, and is false when there are no more or ctx is done.
func (m *matcher) pay(n int) bool {
	if m.steps -= n; m.steps < 0 {
		m.spent = true
	} else if m.ctx != nil && m.checks&255 == 0 && m.ctx.Err() != nil {
		m.spent, m.canceled = true, true
	}
	m.checks++
	return !m.spent
}

// read pays for reading the name and the attributes of n once more.
func (m *matcher) read(n *html.Node) bool {
	size := len(n.Data)
	for _, a := range n.Attr {
		size += len(a.Key) + len(a.Val)
	}
	return m.pay(len(n.Attr)/8 + size/64)
}

func (m *matcher) matches(sel *selector, n *html.Node) bool {
	return !sel.never && m.from(sel, len(sel.parts)-1, n)
}

func (m *matcher) from(sel *selector, i int, n *html.Node) bool {
	if !m.step() || !m.compound(sel.parts[i], n) {
		return false
	}
	if i == 0 {
		return true
	}
	switch sel.combs[i-1] {
	case '>':
		p := parentElement(n)
		return p != nil && m.from(sel, i-1, p)
	case '+':
		p := m.prevElement(n)
		return p != nil && m.from(sel, i-1, p)
	case '~':
		for p := m.prevElement(n); p != nil && !m.spent; p = m.prevElement(p) {
			if m.from(sel, i-1, p) {
				return true
			}
		}
	default:
		for p := parentElement(n); p != nil && !m.spent; p = parentElement(p) {
			if m.from(sel, i-1, p) {
				return true
			}
		}
	}
	return false
}

func parentElement(n *html.Node) *html.Node {
	if p := n.Parent; p != nil && p.Type == html.ElementNode {
		return p
	}
	return nil
}

func (m *matcher) prevElement(n *html.Node) *html.Node {
	for n = n.PrevSibling; n != nil && n.Type != html.ElementNode; n = n.PrevSibling {
		m.steps--
	}
	return n
}

// fewAttrs is up to how many attributes attrOf looks at one by one.
const fewAttrs = 16

// sortAttrs puts the attributes of each element with more than fewAttrs in order. A table is
// asked for its attributes again for each of its cells.
func sortAttrs(doc *html.Node) {
	for n := range doc.Descendants() {
		if len(n.Attr) > fewAttrs {
			slices.SortStableFunc(n.Attr, byKey)
		}
	}
}

func byKey(a, b html.Attribute) int { return strings.Compare(a.Key, b.Key) }

// attrOf returns the first attribute of n with that name. The tree went through sortAttrs.
func attrOf(n *html.Node, name string) (string, bool) {
	attrs := n.Attr
	if len(attrs) > fewAttrs {
		i, _ := slices.BinarySearchFunc(attrs, html.Attribute{Key: name}, byKey)
		attrs = attrs[i:]
	}
	for _, a := range attrs {
		if a.Key != name && len(n.Attr) > fewAttrs {
			break
		}
		if a.Key == name && a.Namespace == "" {
			return a.Val, true
		}
	}
	return "", false
}

// same compares a name in a selector with one in the message. A match that differs only
// in case is true in some mail apps and false in others, so it is marked loose.
func (m *matcher) same(got, want string, fold bool) bool {
	if got == want {
		return true
	}
	if len(got) != len(want) || !strings.EqualFold(got, want) {
		return false
	}
	m.loose = m.loose || !fold
	return true
}

func (m *matcher) compound(c []simple, n *html.Node) bool {
	m.steps -= len(c) / 8
	for i := range c {
		if !m.pay(len(n.Attr)/16+(len(c[i].name)+len(c[i].val))/32) || !m.simple(&c[i], n) {
			return false
		}
	}
	return true
}

func (m *matcher) simple(s *simple, n *html.Node) bool {
	switch s.kind {
	case sTag:
		return n.Data == s.name
	case sID:
		id, ok := attrOf(n, "id")
		return ok && m.same(id, s.name, false)
	case sClass:
		class, _ := attrOf(n, "class")
		m.steps -= len(class) / 32
		for class != "" {
			class = strings.TrimLeft(class, cssSpaces)
			end := strings.IndexAny(class, cssSpaces)
			if end < 0 {
				end = len(class)
			}
			if end > 0 && m.same(class[:end], s.name, false) {
				return true
			}
			class = class[end:]
		}
		return false
	case sAttr:
		got, ok := attrOf(n, s.name)
		m.steps -= len(got) / 32
		return ok && m.attr(s, got)
	case sTrue:
		return true
	case sNot, sIs:
		outer := m.loose
		m.loose = false
		hit := false
		for _, sel := range s.list {
			if hit = m.matches(sel, n); hit || m.spent {
				break
			}
		}
		if inner := m.loose; inner {
			// Unsure either way: say it matches and let the caller treat the rule as unsure.
			return true
		}
		m.loose = outer
		return hit == (s.kind == sIs)
	case sLink:
		_, ok := attrOf(n, "href")
		return ok && (n.Data == "a" || n.Data == "area")
	case sChecked:
		_, checked := attrOf(n, "checked")
		_, selected := attrOf(n, "selected")
		return checked || selected
	case sRoot:
		return n.Parent != nil && n.Parent.Type == html.DocumentNode
	case sEmpty:
		for c := n.FirstChild; c != nil && m.step(); c = c.NextSibling {
			if c.Type == html.ElementNode || (c.Type == html.TextNode && c.Data != "") {
				return false
			}
		}
		return true
	case sNth:
		index := 1
		for c := n; m.step(); index++ {
			for {
				if s.last {
					c = c.NextSibling
				} else {
					c = c.PrevSibling
				}
				if c == nil || (c.Type == html.ElementNode && (!s.ofType || c.Data == n.Data)) {
					break
				}
				m.steps--
			}
			if c == nil {
				break
			}
		}
		if s.a == 0 {
			return index == s.b
		}
		return (index-s.b)%s.a == 0 && (index-s.b)/s.a >= 0
	}
	return false
}

func (m *matcher) attr(s *simple, got string) bool {
	want := s.val
	switch s.op {
	case 0:
		return true
	case '=':
		return m.same(got, want, s.fold)
	case '~':
		for _, w := range cssFields(got) {
			if m.same(w, want, s.fold) {
				return true
			}
		}
		return false
	case '|':
		return m.same(got, want, s.fold) || (len(got) > len(want) && got[len(want)] == '-' && m.same(got[:len(want)], want, s.fold))
	}
	if want == "" || len(got) < len(want) {
		return false
	}
	switch s.op {
	case '^':
		return m.same(got[:len(want)], want, s.fold)
	case '$':
		return m.same(got[len(got)-len(want):], want, s.fold)
	}
	if strings.Contains(got, want) {
		return true
	}
	if strings.Contains(strings.ToLower(got), strings.ToLower(want)) {
		m.loose = m.loose || !s.fold
		return true
	}
	return false
}
