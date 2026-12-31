// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

const (
	// maxAddedChars is the maximum rune count of generated ::before/::after text
	// that is measured directly instead of treated as unknown width.
	maxAddedChars = 192
	// maxAttrBytes is how much text from attributes is read for one box.
	maxAttrBytes = 512
	// maxAddedLines caps the line count estimated for wrapping generated labels.
	maxAddedLines = 16
	// minAddedRoom is the minimum width budget treated as known regardless of container size.
	minAddedRoom = 48.0

	// longMark is how many bytes a word of quotes can have and still be a mark in its quotes.
	longMark = 12
	// maxCounterWidth is the character width of the minimum 32-bit signed counter (-2147483648).
	maxCounterWidth = 11
)

type contentPartKind uint8

const (
	partText contentPartKind = iota
	partCounter
	partAttr // what attr() with a plain name gives, which depends on the element: see fill
	partUnknown
)

type contentPart struct {
	kind  contentPartKind
	text  string // decoded text for partText, or the name for partAttr
	style string // counter style ("" or "decimal" for decimal counters)
}

type addedContentKind uint8

const (
	addedUnset addedContentKind = iota
	addedNone                   // content: none | normal
	addedValue                  // one or more content parts (possibly empty "")
)

type addedContent struct {
	kind      addedContentKind
	parts     []contentPart
	important bool
}

type addedRule struct {
	r       *rule
	s       *selector // copy with never=false for matching the host element
	side    prop      // pClearFirst (::before) or pClearLast (::after)
	content addedContent
	spread  bool // it can set space between the cells of a table
}

type addedIndex struct {
	byID    map[string][]addedRule
	byClass map[string][]addedRule
	byTag   map[string][]addedRule
	rest    []addedRule
}

func (a *addedIndex) add(ar addedRule) {
	var tag, class, id string
	for _, part := range ar.s.parts[len(ar.s.parts)-1] {
		switch {
		case part.kind == sID && id == "":
			id = part.name
		case part.kind == sClass && class == "":
			class = part.name
		case part.kind == sTag:
			tag = part.name
		}
	}
	switch {
	case id != "":
		if a.byID == nil {
			a.byID = map[string][]addedRule{}
		}
		k := strings.ToLower(id)
		a.byID[k] = append(a.byID[k], ar)
	case class != "":
		if a.byClass == nil {
			a.byClass = map[string][]addedRule{}
		}
		k := strings.ToLower(class)
		a.byClass[k] = append(a.byClass[k], ar)
	case tag != "":
		if a.byTag == nil {
			a.byTag = map[string][]addedRule{}
		}
		a.byTag[tag] = append(a.byTag[tag], ar)
	default:
		a.rest = append(a.rest, ar)
	}
}

func (a *addedIndex) each(n *html.Node, visit func([]addedRule)) {
	if a == nil {
		return
	}
	if id, ok := attrOf(n, "id"); ok && len(a.byID) > 0 {
		visit(a.byID[strings.ToLower(id)])
	}
	if class, ok := attrOf(n, "class"); ok && len(a.byClass) > 0 {
		names := cssFields(class)
		var seen map[string]bool
		if len(names) > 8 {
			seen = make(map[string]bool, len(names))
		}
		for _, w := range names {
			w = strings.ToLower(w)
			if seen != nil {
				if seen[w] {
					continue
				}
				seen[w] = true
			}
			visit(a.byClass[w])
		}
	}
	visit(a.byTag[n.Data])
	visit(a.rest)
}

// scanCounters inspects counter-reset, counter-set, and counter-increment declarations
// in a rule body or inline style attribute and updates sh.counterWidth with the widest
// decimal counter value seen across the message.
func (sh *sheet) scanCounters(body string) {
	if low := asciiLower(body); !strings.Contains(low, "counter-") && !strings.Contains(low, "quotes") && !strings.Contains(body, `\`) {
		return
	}
	for _, chunk := range splitTop(body, func(c byte) bool { return c == ';' }) {
		name, rest := cssName(cssTrim(spaced(chunk)))
		rest = cssTrim(rest)
		if !strings.HasPrefix(rest, ":") {
			continue
		}
		propName := asciiLower(unescape(name))
		switch propName {
		case "counter-reset", "counter-set", "counter-increment":
			sh.noteCounter(propName, cssTrim(rest[1:]))
		case "quotes":
			sh.longMarks = sh.longMarks || slices.ContainsFunc(cssWords(rest[1:], ""), func(w string) bool {
				return w[0] != '"' && w[0] != '\'' && isOpaque(asciiLower(w)) || len(unquote(w)) > longMark
			})
		}
	}
}

func (sh *sheet) noteCounterWidth(w int) {
	if w > sh.counterWidth {
		sh.counterWidth = w
	}
}

func (sh *sheet) noteCounter(propName, val string) {
	if bang := strings.LastIndexByte(val, '!'); bang >= 0 {
		if asciiLower(cssTrim(unescape(val[bang+1:]))) == "important" {
			val = cssTrim(val[:bang])
		} else if !strings.ContainsAny(val, `"'`) {
			return
		}
	}
	s := cssTrim(unescape(val))
	low := asciiLower(s)
	if low == "" || low == "none" || globalWords[low] {
		return
	}
	if isOpaque(low) || notValid(low) {
		sh.noteCounterWidth(maxCounterWidth)
		return
	}
	toks := cssWords(s, "")
	for i := 0; i < len(toks); {
		tok := toks[i]
		tl := asciiLower(tok)
		if propName == "counter-reset" && strings.HasPrefix(tl, "reversed(") && strings.HasSuffix(tl, ")") {
			inner := cssTrim(tok[len("reversed(") : len(tok)-1])
			if !validName(inner) {
				sh.noteCounterWidth(maxCounterWidth)
				return
			}
		} else if !validName(tok) {
			sh.noteCounterWidth(maxCounterWidth)
			return
		}
		i++
		if i >= len(toks) {
			sh.noteCounterWidth(1)
			break
		}
		next := toks[i]
		if digits, neg, ok := parseCounterInt(next); ok {
			width := digits
			if neg {
				width++
			}
			if propName == "counter-increment" && digits >= 3 {
				width = maxCounterWidth
			}
			if width > maxCounterWidth {
				width = maxCounterWidth
			}
			sh.noteCounterWidth(width)
			i++
		} else if strings.Contains(next, "(") {
			sh.noteCounterWidth(maxCounterWidth)
			return
		} else {
			sh.noteCounterWidth(1)
		}
	}
}

// parseCounterInt parses a CSS integer token and returns its significant digit count
// (leading zeros stripped except for zero itself) and whether it is strictly negative.
func parseCounterInt(tok string) (digits int, neg, ok bool) {
	if tok == "" {
		return 0, false, false
	}
	i := 0
	if tok[i] == '+' || tok[i] == '-' {
		neg = tok[i] == '-'
		i++
	}
	if i == len(tok) {
		return 0, false, false
	}
	start := i
	for ; i < len(tok); i++ {
		if tok[i] < '0' || tok[i] > '9' {
			return 0, false, false
		}
	}
	num := strings.TrimLeft(tok[start:], "0")
	if num == "" {
		return 1, false, true
	}
	return len(num), neg, true
}

// addPseudo indexes ::before and ::after rules from a rule block so generated content
// can be sized against the host element's container width.
func (sh *sheet) addPseudo(sels []*selector, body string, r *rule) {
	ac, spread := extractContent(body), strings.Contains(asciiLower(body), "border-spacing")
	for _, s := range sels {
		if s.side != pClearFirst && s.side != pClearLast {
			continue
		}
		of := *s
		of.never = false
		if sh.added == nil {
			sh.added = &addedIndex{}
		}
		sh.added.add(addedRule{r: r, s: &of, side: s.side, content: ac, spread: spread})
		sh.hasAdded = true
	}
}

// ownContent takes out what the content of a rule for ::before and ::after says of the letters
// in the message. It says that of the boxes it adds, and these are measured: see addedBoxes.
func ownContent(decls []decl, body string) []decl {
	left := 0
	for _, chunk := range splitTop(body, func(c byte) bool { return c == ';' }) {
		if name, val := cssName(cssTrim(spaced(chunk))); strings.HasPrefix(cssTrim(val), ":") && asciiLower(name) == "content" {
			left++
		}
	}
	return slices.DeleteFunc(decls, func(d decl) bool {
		if left == 0 || d.p != pWider || d.v != wider && d.v != wider+" "+reflows {
			return false
		}
		left--
		return true
	})
}

// extractContent finds the winning content declaration in a rule body.
func extractContent(body string) addedContent {
	var best addedContent
	for _, chunk := range splitTop(body, func(c byte) bool { return c == ';' }) {
		name, rest := cssName(cssTrim(spaced(chunk)))
		rest = cssTrim(rest)
		if !strings.HasPrefix(rest, ":") || asciiLower(name) != "content" {
			continue
		}
		val := cssTrim(rest[1:])
		important := false
		if bang := strings.LastIndexByte(val, '!'); bang >= 0 {
			if asciiLower(cssTrim(unescape(val[bang+1:]))) == "important" {
				important, val = true, cssTrim(val[:bang])
			} else if !strings.ContainsAny(val, `"'`) {
				continue
			}
		}
		parsed, ok := parseContentValue(val)
		if !ok {
			continue
		}
		parsed.important = important
		if best.kind == addedUnset || important || !best.important {
			best = parsed
		}
	}
	return best
}

func parseContentValue(raw string) (addedContent, bool) {
	s := cssTrim(unescape(raw))
	if s == "" {
		return addedContent{}, false
	}
	// Strip optional CSS alt text after '/' (e.g. content: url(...) / "alt").
	if parts := splitTop(s, func(c byte) bool { return c == '/' }); len(parts) > 1 {
		s = cssTrim(parts[0])
		if s == "" {
			return addedContent{}, false
		}
	}
	low := asciiLower(s)
	if low == "none" || low == "normal" {
		return addedContent{kind: addedNone}, true
	}
	if globalWords[low] {
		return addedContent{kind: addedValue, parts: []contentPart{{kind: partUnknown}}}, true
	}
	toks := cssWords(s, "")
	if len(toks) == 0 {
		return addedContent{}, false
	}
	if slices.ContainsFunc(toks, func(tok string) bool {
		_, plain := plainAttr(asciiLower(tok))
		return !plain && isOpaque(asciiLower(tok))
	}) {
		return addedContent{kind: addedValue, parts: []contentPart{{kind: partUnknown}}}, true
	}
	ac := addedContent{kind: addedValue}
	for _, tok := range toks {
		if tok[0] == '"' || tok[0] == '\'' {
			if skipString(tok, 0) != len(tok) {
				return addedContent{}, false
			}
			text := unquote(tok[1:max(1, len(tok)-1)])
			if text != "" {
				ac.parts = append(ac.parts, contentPart{kind: partText, text: text})
			}
			continue
		}
		tl := asciiLower(tok)
		if strings.HasPrefix(tl, "counter(") && strings.HasSuffix(tl, ")") {
			inner := cssTrim(tok[len("counter(") : len(tok)-1])
			args := splitTop(inner, isComma)
			style := "decimal"
			if len(args) >= 2 {
				style = asciiLower(cssTrim(args[1]))
			}
			ac.parts = append(ac.parts, contentPart{kind: partCounter, style: style})
			continue
		}
		if name, ok := plainAttr(tl); ok {
			ac.parts = append(ac.parts, contentPart{kind: partAttr, text: name})
			continue
		}
		part := contentPart{kind: partUnknown}
		if strings.HasPrefix(tl, "counters(") && strings.HasSuffix(tl, ")") {
			args := splitTop(cssTrim(tok[len("counters("):len(tok)-1]), isComma)
			if len(args) == 2 || len(args) == 3 && asciiLower(cssTrim(args[2])) == "decimal" {
				part.style = "counters" // it has the usual digits, but can be of any length
			}
		}
		ac.parts = append(ac.parts, part)
	}
	return ac, true
}

// plainAttr returns the name in w, in lower case, when w is attr() with the name of an attribute
// and nothing more: no type, unit or other value.
func plainAttr(w string) (string, bool) {
	name, ok := strings.CutPrefix(w, "attr(")
	if !ok {
		return "", false
	}
	if name, ok = strings.CutSuffix(name, ")"); !ok {
		return "", false
	}
	name = cssTrim(name)
	odd := func(c rune) bool { return (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' }
	return name, name != "" && (name[0] < '0' || name[0] > '9') && !strings.ContainsFunc(name, odd)
}

// fill puts the text that the attributes of n have in the place of each attr(). A missing
// attribute is an empty string.
func (ac *addedContent) fill(m *matcher, n *html.Node) {
	if !slices.ContainsFunc(ac.parts, func(p contentPart) bool { return p.kind == partAttr }) {
		return
	}
	parts, size := make([]contentPart, 0, len(ac.parts)), 0
	for _, part := range ac.parts { // the ones in ac belong to the rule
		if part.kind == partAttr {
			val, _ := attrOf(n, part.text)
			if size += len(val); size > maxAttrBytes || !m.pay(1+len(val)/8) {
				ac.parts = []contentPart{{kind: partUnknown}}
				return
			}
			if val == "" {
				continue
			}
			part = contentPart{kind: partText, text: val}
		}
		parts = append(parts, part)
	}
	ac.parts = parts
}

// upperExpand returns s with CSS text-transform: uppercase expansion applied,
// handling characters whose uppercase mapping produces multiple runes.
func upperExpand(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case 'ß': // U+00DF
			b.WriteString("SS")
		case 'ŉ': // U+0149
			b.WriteString("\u02BCN")
		case 'ǰ': // U+01F0
			b.WriteString("J\u030C")
		case '\uFB00':
			b.WriteString("FF")
		case '\uFB01':
			b.WriteString("FI")
		case '\uFB02':
			b.WriteString("FL")
		case '\uFB03':
			b.WriteString("FFI")
		case '\uFB04':
			b.WriteString("FFL")
		case '\uFB05', '\uFB06':
			b.WriteString("ST")
		default:
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

type addedBox struct {
	present bool
	block   bool
	w, h    float64
	extraH  float64 // conservative extra height precaution when width > 48px
	unsure  bool
	first   bool   // it stands before the others, though it is the last one
	line    bool   // it stands on a line, and makes one when there is no text beside it
	part    bool   // its width is a part of the width of the element
	side    string // the side it floats at, or empty
	placed  bool   // it names its place in the grid
	fits    bool   // its text is on one line, when the element is no narrower than it is taken to be

	// said is the text of a part that is only that, on the line of the element, when it is too
	// wide for a guess at its width. It is laid out as any other text, with the style c.
	said string
	c    *computed
}

// breaks is true when the box can end the line that it is in.
func (b addedBox) breaks() bool {
	return b.unsure || b.block || b.part || b.side != "" || b.w > minAddedRoom
}

type addedState struct {
	p           props
	content     addedContent
	contentPrio uint64
	anyMatched  bool
	unsureRule  bool
	wider       bool // its letters can have another width than their size says
	spread      bool // a table can have space around its cells
	stirs       bool // an animation can change the room it takes
}

func (st *addedState) apply(ar addedRule, unsure bool) {
	st.anyMatched = true
	prio := uint64(ar.s.spec)<<32 | uint64(ar.r.order)
	if unsure {
		if ar.content.kind != addedUnset || len(ar.r.decls) > 0 {
			st.unsureRule = true
		}
		return
	}
	st.p.apply(ar.r.decls, prio, false)
	st.wider = st.wider || ar.r.wider
	st.spread = st.spread || ar.spread
	if ar.content.kind != addedUnset {
		cp := prio
		if ar.content.important {
			cp |= prioImportant
		}
		if st.content.kind == addedUnset || cp >= st.contentPrio {
			st.content = ar.content
			st.contentPrio = cp
		}
	}
}

// grows is true when an animation can give the box room, also when it has none without it.
func (st *addedState) grows() bool {
	at, display := st.p[pPosition].v, st.p[pDisplay].v
	return st.stirs && st.content.kind == addedValue && display != "none" && at != "absolute" && at != "fixed"
}

func (w *walker) addedBoxes(n *html.Node, c *computed) (before, after addedBox) {
	longMarks := n.Data == "q" && w.sheet.longMarks
	if !w.sheet.hasAdded && !longMarks {
		return before, after
	}
	var stBefore, stAfter addedState
	w.sheet.added.each(n, func(list []addedRule) {
		for _, ar := range list {
			state := w.state[ar.r.cond]
			if state == no || !w.m.pay(1) {
				continue
			}
			w.m.loose = false
			if !w.m.matches(ar.s, n) {
				continue
			}
			unsure := ar.r.unsure || w.m.loose || state == maybe || ar.r.part != w.part
			st := &stBefore
			if ar.side != pClearFirst {
				st = &stAfter
			}
			st.apply(ar, unsure)
			st.stirs = st.stirs || ar.r.moves && w.stirs(ar.r.decls)&stirsAfter != 0
		}
	})
	w.added = stBefore.anyMatched || stAfter.anyMatched
	for _, st := range [...]*addedState{&stBefore, &stAfter} {
		if n.Data == "q" && st.anyMatched && st.content.kind == addedUnset {
			// A quote has a mark there without a rule for it.
			st.content = addedContent{kind: addedValue, parts: []contentPart{{kind: partText, text: "\u00AB"}}}
		}
		if longMarks && st.content.kind == addedUnset {
			st.anyMatched, st.content = true, addedContent{kind: addedValue, parts: []contentPart{{kind: partUnknown}}}
		}
		st.content.fill(&w.m, n)
	}
	if stBefore.anyMatched {
		before = w.measureAdded(&stBefore, c)
		if stBefore.grows() {
			before.present, before.unsure = true, true
		}
		before.splits(n, c)
		before.placed = stBefore.p[pFar].v != ""
		if c.manyColumns() && (before.w >= c.wide || c.secondColumnOut()) {
			before.unsure = true // the others go one column on, and that one is past the box
		}
	}
	if stAfter.anyMatched {
		after = w.measureAdded(&stAfter, c)
		if stAfter.grows() {
			after.present, after.unsure = true, true
		}
		after.splits(n, c)
		after.placed = stAfter.p[pFar].v != ""
		if c.kids != kidsFlow && after.present {
			after.unsure = after.unsure || c.manyColumns() && (after.w > minAddedRoom || after.w > 0 && c.secondColumnOut())
			order := stAfter.p[pOrder].v
			after.first = strings.HasPrefix(order, "-") || strings.Contains(order, "(") || order == opaqueValue ||
				strings.Contains(c.own[pFlexDirection], "column-reverse") // it is above the text
		}
	}
	return before, after
}

// splits says that a block with nothing in it is there all the same when it stands in a part of
// a line: the text beside it goes on another line.
func (ab *addedBox) splits(n *html.Node, c *computed) {
	ab.present = ab.present || ab.block && layoutOf(n.Data, c.own[pDisplay]) == layoutInline && !c.floats() && !c.outOfFlow()
}

// takes is the room that the added parts have in a flex row, and unsure when it is not known.
func (c *computed) takes(boxes ...addedBox) (px float64, unsure bool) {
	if c.kids != kidsRow || c.flexWraps() {
		return 0, false
	}
	for _, b := range boxes {
		if b.present {
			px, unsure = px+b.w+c.gap(pGapX), unsure || b.unsure
		}
	}
	return px, unsure
}

// addedLength reads a size of an added part. ok is false when it is not known, and set when it
// says one.
func addedLength(v pval, c *computed, font, whole float64) (px float64, set, ok bool) {
	switch {
	case !v.set || v.v == "" || v.v == "auto" || v.v == "none" || v.v == "content" || globalWords[v.v] || sizeWords[v.v]:
		return 0, false, true
	case v.v == opaqueValue || v.v == opaqueMore:
		return 0, true, false
	}
	l, ok := evalLength(v.v, lenCtx{font, whole, c.rem, c.win})
	if !ok || c.remUnknown && strings.Contains(v.v, "rem") || whole <= 0 && strings.Contains(v.v, "%") {
		return 0, true, false
	}
	return max(0, l.v), true, true
}

// measureAdded is the room that an added part takes, and the style of one that is laid out as text.
func (w *walker) measureAdded(st *addedState, c *computed) addedBox {
	ab := measureAdded(st, c, c.wide)
	if ab.said == "" {
		return ab
	}
	if w.flow.on && w.m.pay(st.p.cost(c)+len(ab.said)/4) {
		s, hidden := resolve(&html.Node{Type: html.ElementNode, Data: "span"}, &st.p, c, w.floated, w.pulled)
		var e extent
		if set := s.fonts(); set != 0 {
			if _, known := s.widths(ab.said, 0, true, set, &e); known == len(ab.said) {
				ab.w = min(ab.w, e.most())
			}
		}
		if ab.c = &s; ab.w <= c.wide && !hidden && !s.boxed("span") && !s.fontUnknown && !s.outOfFlow() {
			return ab
		}
	}
	return addedBox{present: true, unsure: true}
}

// measureAdded is the room that an added part takes.
func measureAdded(st *addedState, c *computed, containerRoom float64) addedBox {
	ab := measurePart(st, c, containerRoom)
	if z := st.p[pZoom].v; ab.present && z == opaqueValue {
		ab.unsure = true
	} else if times := ratio(z, 1); times > 1 {
		ab.w, ab.h, ab.extraH = ab.w*times, ab.h*times, ab.extraH*times
		ab.unsure = ab.unsure || ab.w > max(minAddedRoom, containerRoom/2) && !ab.block && ab.side == ""
	}
	return ab
}

// measurePart is measureAdded without a zoom.
func measurePart(st *addedState, c *computed, containerRoom float64) addedBox {
	if st.unsureRule {
		if st.content.kind == addedNone {
			return addedBox{present: true, unsure: true}
		}
		if st.content.kind == addedUnset {
			return addedBox{present: true, unsure: true}
		}
	}
	if st.content.kind != addedValue {
		return addedBox{}
	}
	p := &st.p
	display := p[pDisplay].v
	if display == "none" {
		return addedBox{}
	}
	if pos := p[pPosition].v; pos == "absolute" || pos == "fixed" {
		return addedBox{}
	}
	if display == "" {
		switch p[pOldBox].v { // an old name of a flex box
		case oldBox:
			display = "flex"
		case oldInline:
			display = "inline-flex"
		}
	}
	isContents := display == "contents"
	isBlock := display == "block" || display == "flex" || display == "grid" ||
		display == "table" || display == "flow-root" || display == "list-item"
	isInlineBlock := display == "inline-block" || display == "inline-flex" ||
		display == "inline-grid" || display == "inline-table" || display == "table-cell"
	floats := false
	switch side := p[pFloat].v; {
	case isContents:
	case c.kids == kidsFlow:
		if floats = side != "" && side != "none" && !globalWords[side]; floats { // the text stands beside it
			isBlock, isInlineBlock = false, true
		}
	default: // a part of a flex box or a grid is a box, whatever it says
		isInlineBlock = c.kids == kidsRow
		if isBlock = !isInlineBlock; isInlineBlock && c.flexWraps() { // a wide one gets a line of its own
			w, set, ok := addedLength(p[pWidth], c, 16, containerRoom)
			isBlock = set && ok && w >= containerRoom
			isInlineBlock = !isBlock
		}
	}
	hasBox := isBlock || isInlineBlock

	half := max(minAddedRoom, containerRoom/2)

	// Font size (explicit 0 counts text width as 0 only when definitely 0).
	fontPx, fontUnknown, _, ownFont := fontSize("", p[pFontSize], c)
	fontZero := !fontUnknown && fontPx == 0

	// Line height (explicit 0 counts height as 0 only when definitely 0).
	linePx := c.lineHeight()
	lineZero := false
	lineUnknown := false
	if v := p[pLineHeight]; v.set && v.v != "inherit" && v.v != "unset" && v.v != "revert" && v.v != "revert-layer" && v.v != "revert-rule" {
		switch v.v {
		case opaqueValue:
			lineUnknown = true
		case "normal", "initial":
			linePx = fontPx * normalLine
			lineZero = fontZero
		default:
			l, ok := evalLength(v.v, lenCtx{fontPx, fontPx, c.rem, c.win})
			if !ok {
				lineUnknown = true
			} else if l.v <= 0 {
				if fontUnknown && (strings.Contains(v.v, "em") || strings.Contains(v.v, "%")) {
					lineUnknown = true
				} else if c.remUnknown && strings.Contains(v.v, "rem") {
					lineUnknown = true
				} else {
					linePx = 0
					lineZero = true
				}
			} else if linePx = l.v; l.unitless {
				linePx = l.v * fontPx
			}
		}
	} else if ownFont && c.lineTimes > 0 {
		linePx = c.lineTimes * fontPx
		lineZero = fontZero
	}

	// Text transform.
	cases := c.typeface.cases
	if v := p[pTextTransform]; v.set && (!globalWords[v.v] || v.v == "initial") {
		switch v.v {
		case "none", "initial":
			cases = caseKept
		case "uppercase":
			cases = caseUpper
		case "lowercase":
			cases = caseLower
		case "capitalize":
			cases = caseAny
		default:
			cases = caseOdd
		}
	}

	nowrap := c.nowrap
	if v := p[pWhiteSpace]; v.set && !globalWords[v.v] {
		nowrap = v.v == "nowrap" || v.v == "pre"
	} else if v.set && v.v == "initial" {
		nowrap = false
	}

	// Box model padding/margin.
	unsure := st.unsureRule
	at := ""
	if floats {
		at = "right"
		if v := p[pFloat].v; v == "left" || v == "inline-start" && !c.rtl || v == "inline-end" && c.rtl {
			at = "left"
		}
	}
	var padL, padR, marL, marR, padT, padB, marT, marB float64
	evalBoxLen := func(pr prop) float64 {
		v := p[pr]
		if !v.set || v.v == "" || v.v == "auto" || v.v == "0" || globalWords[v.v] {
			return 0
		}
		if v.v == opaqueValue || v.v == opaqueMore {
			unsure = true
			return 0
		}
		l, ok := evalLength(v.v, lenCtx{fontPx, containerRoom, c.rem, c.win})
		if !ok || (c.remUnknown && strings.Contains(v.v, "rem")) || (containerRoom <= 0 && strings.Contains(v.v, "%")) {
			unsure = true
			return 0
		}
		if noLess[pr] {
			return max(0, l.v)
		}
		return l.v
	}
	// rim is the border beside the padding pr.
	rim := func(pr prop) float64 {
		line := lineProps[pr]
		switch width, style := p[line[0]], p[line[1]].v; {
		case style == "" || style == "none" || style == "hidden" || globalWords[style]:
			return 0
		case !width.set || width.v == "" || globalWords[width.v]:
			return 3 // medium
		default:
			unsure = unsure || style == mayDraw && width.v != "0"
			return evalBoxLen(line[0])
		}
	}
	if !isContents {
		padL, padR = evalBoxLen(pPadLeft)+rim(pPadLeft), evalBoxLen(pPadRight)+rim(pPadRight)
		marL, marR = evalBoxLen(pMarginLeft), evalBoxLen(pMarginRight)
		if hasBox {
			padT, padB = evalBoxLen(pPadTop)+rim(pPadTop), evalBoxLen(pPadBottom)+rim(pPadBottom)
			marT, marB = evalBoxLen(pMarginTop), evalBoxLen(pMarginBottom)
		}
	}
	borderPadX := padL + padR
	padX := borderPadX + marL + marR
	padY := padT + padB + marT + marB
	minW, minH := 0.0, 0.0 // that it takes with all around it, whatever is in it
	if hasBox {
		least := func(size prop, around, outside float64, whole float64) float64 {
			px, set, ok := addedLength(p[size], c, fontPx, whole)
			unsure = unsure || !ok
			switch {
			case !set || !ok:
				return 0
			case p[pBoxSizing].v == "border-box":
				return max(px, around) + outside
			}
			return px + around + outside
		}
		minW = least(pMinWidth, borderPadX, marL+marR, containerRoom)
		minH = least(pMinHeight, padT+padB, marT+marB, 0)
	}

	// Measure generated content text and counters.
	contentW := 0.0
	contentChars := 0
	hasText := false
	inked := false // more than spaces that go away
	spaced := false
	contentUnsure := false
	said, plain := "", true // all that it says, when that is known
	caps := c.sheet != nil && c.sheet.capitals
	// apart is the room that the part names between its letters or words, or the one of the
	// element.
	apart := func(pr prop, px float64) float64 {
		switch v := p[pr]; {
		case v.set && (v.v == "normal" || v.v == "initial"):
			return 0
		case v.set && !globalWords[v.v]:
			l, ok := evalLength(v.v, lenCtx{fontPx, fontPx, c.rem, c.win})
			contentUnsure = contentUnsure || !ok || v.v == opaqueValue || strings.Contains(v.v, "%")
			return max(0, l.v)
		}
		contentUnsure = contentUnsure || math.IsInf(px, 0)
		return max(0, px)
	}
	spacing, ws := apart(pLetterSpacing, c.spacing), apart(pWordSpacing, c.wordSpace)

	measureText := func(s string) {
		if s == "" {
			return
		}
		said += s
		hasText = true
		inked = inked || strings.Trim(s, " \t\r\n") != ""
		spaced = spaced || strings.ContainsAny(s, " \t\r\n")
		if fontZero {
			return
		}
		if fontUnknown {
			contentUnsure = true
			return
		}
		measureCaps := caps
		switch cases {
		case caseUpper:
			s = upperExpand(s)
			measureCaps = false
		case caseLower:
			s = strings.Map(unicode.ToLower, s)
			measureCaps = false
		case caseAny:
			measureCaps = true
		case caseOdd:
			contentUnsure = true
			return
		}
		for _, r := range s {
			contentChars++
			if contentChars > maxAddedChars {
				contentUnsure = true
				return
			}
			em := 0.0
			if cases == caseAny {
				em1, ok1 := widest(r, measureCaps)
				if !ok1 {
					contentUnsure = true
					return
				}
				exp := upperExpand(string(r))
				em2 := 0.0
				for _, er := range exp {
					m, ok2 := widest(er, false)
					if !ok2 {
						contentUnsure = true
						return
					}
					em2 += m
				}
				em = max(em1, em2)
			} else {
				m, ok := widest(r, measureCaps)
				if !ok {
					contentUnsure = true
					return
				}
				em = m
			}
			contentW += em*fontPx + spacing
			if r == ' ' || r == 0xA0 {
				contentW += ws
			}
		}
	}

	for _, part := range st.content.parts {
		switch part.kind {
		case partText:
			measureText(part.text)
		case partCounter:
			hasText, inked, plain = true, true, false
			if fontZero {
				continue
			}
			if fontUnknown {
				contentUnsure = true
				continue
			}
			if part.style == "" || part.style == "decimal" || part.style == "decimal-leading-zero" {
				digits := 3
				if c.sheet != nil && c.sheet.counterWidth > digits {
					digits = c.sheet.counterWidth
				}
				contentChars += digits
				if contentChars > maxAddedChars {
					contentUnsure = true
					continue
				}
				contentW += float64(digits) * 0.75 * fontPx
			} else {
				contentUnsure = true
			}
		case partUnknown:
			hasText, inked = true, true
			contentUnsure = true
		}
	}
	if display == "list-item" { // its sign makes a line
		hasText, inked = true, true
	}
	if v := p[pWhiteSpace]; isBlock && hasText && !inked && display != "list-item" && !contentUnsure && (c.sheet == nil || !c.sheet.spaces) &&
		(v.v == "normal" || v.v == "nowrap" || !v.set && c.space == spaceNormal) { // spaces alone make no line
		hasText, contentW = false, 0
	}
	if st.spread && strings.Contains(display, "table") { // there can be space around what is in it
		unsure = true
	}
	if (lineUnknown || st.wider) && hasText {
		contentUnsure = true
	}
	if hasBox && hasText && !fontZero {
		first := c.indent
		if v := p[pTextIndent]; v.set {
			first = evalBoxLen(pTextIndent)
		}
		if c.space == spacePre || p[pWhiteSpace].v == "pre" || p[pWhiteSpace].v == "pre-wrap" || inked {
			contentW += max(0, first)
		}
	}
	if v := p[pTurned]; v.set && !globalWords[v.v] && v.v != "horizontal-tb" && hasBox && hasText { // its line goes down
		if v := p[pHeight]; !v.set || v.v == "" || v.v == "auto" || globalWords[v.v] {
			minH = max(minH, contentW+padY)
		} else if contentW > linePx {
			contentUnsure = true
		}
	}
	if minW > half && !isBlock {
		return addedBox{present: true, block: isBlock, unsure: true}
	}

	inLine := !isBlock && !floats && c.kids == kidsFlow && (isInlineBlock || inked || padX > 0)
	raised := 0.0 // how far it stands above or below the others on its line
	if v := p[pVAlign].v; inLine && v != "" && !globalWords[v] && !plainWords["vertical-align"][v] {
		l, ok := evalLength(v, lenCtx{fontPx, linePx, c.rem, c.win})
		unsure = unsure || !ok
		raised = math.Abs(l.v)
	}
	// high is the height h, or the least one when that is more. A block that pulls up what is
	// under it takes less than nothing.
	most, capped := 0.0, false
	if hasBox && !strings.Contains(display, "table") {
		px, set, ok := addedLength(p[pMaxHeight], c, fontPx, 0)
		unsure = unsure || !ok && !strings.Contains(p[pMaxHeight].v, "%")
		if most, capped = px+padY, set && ok; capped && p[pBoxSizing].v == "border-box" {
			most = max(px, padT+padB) + marT + marB
		}
	}
	high := func(h float64) float64 {
		if capped {
			h = min(h, most)
		}
		if isInlineBlock && !floats && hasText && !lineZero { // the text beside it stands as low as its own
			h = max(h, marT+padT+linePx)
		}
		switch {
		case minH != 0:
			h = max(h, minH)
		case !isBlock:
			h = max(h, 0)
		}
		return h + raised
	}

	// tall returns the height of the box when it has one of its own, or one that goes with its
	// width wide, which is less than 0 when that is not known.
	hv := p[pHeight]
	tall := func(wide float64) (h float64, own bool) {
		if hv.v == "auto" || !hv.set || hv.v == "" || globalWords[hv.v] {
			if rows := p[pGridRows].v; rows != "" && strings.Contains(display, "grid") {
				px, ok := explicitGridRowsH(rows, c)
				unsure = unsure || !ok
				minH = max(minH, px+padY)
			}
			shape := strings.TrimPrefix(p[pShape].v, "auto ")
			if shape == "" || shape == "auto" || shape == "none" || globalWords[shape] {
				return 0, false
			}
			times, err := strconv.ParseFloat(shape, 64)
			unsure = unsure || err != nil || wide < 0
			if h = max(0, wide) * times; p[pBoxSizing].v == "border-box" {
				h = max(h-padT-padB, 0)
			}
			if h += padY; hasText { // it gets higher than that for its text
				minH = max(minH, h)
				return 0, false
			}
			return h, true
		}
		whole := 0.0
		if strings.Contains(hv.v, "%") { // of the height of the element, or none
			if c.auto(pHeight) && c.auto(pMinHeight) {
				return 0, false
			}
			if v, state := c.px(pHeight, -1); state == lenKnown {
				whole = v
			}
		}
		px, set, ok := addedLength(hv, c, fontPx, whole)
		unsure = unsure || !ok
		switch {
		case !set || !ok:
			return 0, false
		case p[pBoxSizing].v == "border-box":
			return max(px, padT+padB) + marT + marB, true
		}
		return px + padY, true
	}
	// Explicit width on block / inline-block pseudo-elements.
	if hasBox {
		wv := p[pWidth]
		if b := p[pBasis]; c.flex() && b.set && b.v != "" && b.v != "auto" && b.v != "content" {
			if c.column() {
				hv = b
			} else {
				wv = b
			}
		}
		if wv.set && wv.v != "" && wv.v != "auto" && !globalWords[wv.v] {
			if wv.v == opaqueValue || wv.v == opaqueMore {
				return addedBox{present: true, block: isBlock, unsure: true}
			}
			l, ok := evalLength(wv.v, lenCtx{fontPx, containerRoom, c.rem, c.win})
			if !ok || (c.remUnknown && strings.Contains(wv.v, "rem")) || (containerRoom <= 0 && strings.Contains(wv.v, "%")) {
				return addedBox{present: true, block: isBlock, unsure: true}
			}
			explicitW := max(0, l.v)
			innerW := explicitW
			boxW := explicitW + borderPadX
			if p[pBoxSizing].v == "border-box" {
				innerW = max(0, explicitW-borderPadX)
				boxW = max(explicitW, borderPadX)
			}
			if b := p[pBasis]; c.flex() && !c.column() && b.set && wv == b && p[pWidth].v == "" && p[pMinWidth].v == "" {
				boxW = max(boxW, contentW+borderPadX) // it does not get smaller than its word
				if !spaced {
					innerW = max(innerW, contentW)
				}
			}
			totalW := boxW + marL + marR
			known := !contentUnsure && c.kids == kidsFlow && c.wideBy == (rates{}) && totalW <= containerRoom && marL >= 0 && marR >= 0
			if totalW > half && !isBlock && !floats && !known { // one with a line of its own moves nothing to the side
				return addedBox{present: true, block: isBlock, unsure: true}
			}
			shapeW := innerW
			if p[pBoxSizing].v == "border-box" {
				shapeW = boxW
			}
			if strings.Contains(wv.v, "%") && c.wideBy != (rates{}) {
				shapeW = -1
			}
			h, hasExplicitH := tall(shapeW)
			if hasExplicitH {
			} else if h = padY; lineZero {
				h = padY
			} else if contentUnsure {
				unsure = true
				h = linePx + padY
			} else if contentW > 0 && innerW > 0 {
				lines := max(1, int(math.Ceil(contentW/innerW)))
				if lines > maxAddedLines {
					return addedBox{present: true, block: isBlock, unsure: true}
				}
				h = float64(lines)*linePx + padY
			} else if hasText {
				h = linePx + padY
			}
			extraH := 0.0
			oneLine := floats && contentW*wideLetters <= innerW || c.kids == kidsFlow && (!hasText || fontPx <= c.font && contentW <= innerW)
			if explicitW > minAddedRoom && !hasExplicitH && !lineZero && !oneLine {
				extraH = linePx
			}
			return addedBox{present: true, block: isBlock, w: max(totalW, minW), h: high(h), extraH: extraH, unsure: unsure || contentUnsure, line: inLine, part: strings.Contains(wv.v, "%"), side: at}
		}
	}

	// Auto width (inline, or block/inline-block without explicit width).
	ownH, sized := 0.0, false
	if hasBox {
		shapeW := -1.0
		if isBlock && c.kids == kidsFlow && c.wideBy == (rates{}) {
			if shapeW = containerRoom - marL - marR; p[pBoxSizing].v != "border-box" {
				shapeW -= borderPadX
			}
		}
		ownH, sized = tall(shapeW)
	}
	if contentUnsure || unsure {
		return addedBox{present: true, block: isBlock, unsure: true}
	}
	totalW := max(contentW+padX, minW)
	sure := c.kids == kidsFlow && fontPx <= c.font && c.wideBy == (rates{}) && min(marL, marR) >= 0
	// A block that does not wrap has one line, however wide it is.
	single := isBlock && nowrap && fontPx <= c.font && c.kids == kidsFlow && min(marL, marR) >= 0 && !strings.ContainsAny(said, "\n\r\f")
	fits := single || sure && contentW+padX <= containerRoom
	if totalW > half && (!isBlock || hasText && !fits) && !floats {
		if !hasBox && plain && sure && st.p[pZoom].v == "" {
			return addedBox{present: true, said: said, w: totalW}
		}
		return addedBox{present: true, block: isBlock, unsure: true}
	}
	if totalW == 0 && padY == 0 && minH == 0 && ownH == 0 && (!hasText || lineZero) && (!inLine || !isInlineBlock) {
		return addedBox{present: c.manyColumns(), block: isBlock} // a place in the row, with nothing in it
	}
	h := padY
	extraH := 0.0
	if sized {
		h = ownH
	} else if !lineZero && hasText {
		if !nowrap && containerRoom > 0 && contentW > 0 {
			lines := max(1, int(math.Ceil(contentW/max(1, containerRoom-padX))))
			if lines > maxAddedLines {
				return addedBox{present: true, block: isBlock, unsure: true}
			}
			h = float64(lines)*linePx + padY
			if contentW > minAddedRoom {
				extraH = linePx
			}
		} else {
			h = linePx + padY
		}
	}
	return addedBox{present: true, block: isBlock, w: totalW, h: high(h), extraH: extraH, line: inLine, side: at, fits: fits}
}

// flexWraps is true for a flex row that can have more than one line.
func (c *computed) flexWraps() bool {
	wrap := c.own[pFlexWrap]
	return wrap == opaqueValue || strings.Contains(wrap, "wrap") && !strings.Contains(wrap, "nowrap")
}

// manyColumns is true for a grid with more than one box beside each other.
func (c *computed) manyColumns() bool {
	return c.grid() && (c.own[pGridColumns] == severalColumns || c.own[pGridFlow] != "")
}

const longTracks = 1000 // bytes: a longer list of columns is not read for each element

// secondColumnOut is true when the second column of a grid is past the end of the box, or
// has its end far past it, and when the columns are not known.
func (c *computed) secondColumnOut() bool {
	if len(c.own[pGridTracks]) > longTracks {
		return true
	}
	cols := expandRepeat(c.own[pGridTracks])
	if len(cols) < 2 {
		if c.own[pGridColumns] == severalColumns {
			return true
		}
		// The columns that the list does not name.
		if more := cmp.Or(c.own[pGridAuto], "auto"); len(cols) == 1 {
			cols = append(cols, cssWords(more, "")...)
		} else {
			cols = append(cssWords(more, ""), cssWords(more, "")...)
		}
		if len(cols) < 2 {
			return true
		}
	}
	var size [2]float64
	for i := range size {
		s, _, _ := strings.Cut(strings.TrimPrefix(cols[i], "minmax("), ",")
		if s == "auto" || strings.HasSuffix(s, "fr") || strings.HasSuffix(s, "-content") || strings.HasPrefix(s, "fit-content(") {
			continue
		}
		l, ok := evalLength(s, lenCtx{c.font, c.wide, c.rem, c.win})
		if !ok {
			return true
		}
		size[i] = l.v
	}
	first := size[0] + c.gap(pGapX)
	return first >= c.wide || first+size[1] > c.wide+minAddedRoom
}

func (f *flow) applyAdded(ab addedBox, c *computed) {
	if !ab.present || !f.on {
		return
	}
	if ab.said != "" {
		at := f.enter(ab.c, "span", false)
		x, y := f.x, f.y
		f.text(ab.said, ab.c, nil)
		// The letters of plain text are taken to be narrow. Here they can be as wide as they get.
		if more := ab.w - (f.x - x); f.y == y {
			f.xBy[2].hi += max(0, more)
		} else {
			f.xBy[2].hi += max(0, f.x-f.left) * (wideLetters - 1)
		}
		f.leave(ab.c, "span", false, at)
		return
	}
	if ab.fits && !f.guess {
		ab.extraH = 0
	}
	if ab.unsure || ab.side == "right" && c.rtl && c.nowrap && ab.w > minAddedRoom || (ab.block || ab.side != "") && f.guess && ab.w > max(minAddedRoom, f.width/2) { // it can make the box around it wider
		f.xBy = f.xBy.plus(unknownMore)
		f.yBy = f.yBy.plus(unknownMore)
		return
	}
	if ab.side != "" {
		f.floatAdded(ab)
		return
	}
	if ab.block && c.manyColumns() && !ab.placed { // the others stand beside it
		f.flat += ab.w
		f.put(ab.w, ab.w, ab.h, !c.nowrap, rates{}, nil, false)
		f.xBy[2].lo -= ab.w // its column can be narrower than it is
		f.taken.lower += ab.w
		f.lineBy[2].hi += ab.extraH
		if !f.later {
			f.sign = f.x
		}
		return
	}
	if ab.block {
		f.newline()
		if ab.h < 0 { // it pulls up what is under the element too
			f.pull = min(f.pull, ab.h)
			return
		}
		f.settle()
		f.far = max(f.far, f.left+ab.w)
		f.y += ab.h
		if c.manyColumns() { // the text can stand beside it, in the same row
			f.yBy[2].lo -= ab.h
		}
		f.low = max(f.low, f.y)
		f.yBy[2].hi += ab.extraH
		return
	}
	if ab.line {
		h, _, by := c.line(c.fonts())
		f.flat += ab.w
		f.put(ab.w, ab.w, max(ab.h, h), !c.nowrap, rates{}, nil, false)
		f.grow(by, c.lineSrc)
		f.gap = true // a line can end after such a box
	} else if ab.w > 0 || ab.h > 0 {
		f.flat += ab.w
		f.put(ab.w, ab.w, ab.h, !c.nowrap, rates{}, nil, false)
	}
	f.lineBy[2].hi += ab.extraH
}

// takesDown is true when the added part after the text can go to a line that is cut off, with
// the word before it, as there is no space between them.
func (f *flow) takesDown(ab addedBox, c *computed) bool {
	return f.on && ab.present && !ab.block && ab.side == "" && c.kids == kidsFlow && !c.nowrap && f.line > 0 && !f.gap &&
		f.x-f.from() > f.run+tinyPx && f.y+f.line >= f.cut.bottom-tinyPx &&
		(ab.unsure || ab.said != "" || f.x+ab.w > f.from()+f.room(false))
}

// floatAdded places a box that floats. One with no height or no width takes no room.
func (f *flow) floatAdded(ab addedBox) {
	if ab.w <= 0 || ab.h <= 0 {
		return
	}
	if f.line == 0 {
		f.settle()
	}
	top := f.y
	if f.line > 0 && f.x+ab.w > f.left+f.width-f.taken.right {
		top += f.line
	}
	var c computed
	c.own[pFloat] = ab.side
	bottomBy := f.yBy
	bottomBy[2].hi += ab.extraH
	f.floated(&c, float{top: top, topBy: f.yBy, bottom: top + ab.h, bottomBy: bottomBy}, ab.w, ab.w)
}
