// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

const (
	// maxAddedChars is the maximum rune count of generated ::before/::after text
	// that is measured directly instead of treated as unknown width.
	maxAddedChars = 192
	// maxAddedLines caps the line count estimated for wrapping generated labels.
	maxAddedLines = 16
	// minAddedRoom is the minimum width budget treated as known regardless of container size.
	minAddedRoom = 48.0
	// maxCounterWidth is the character width of the minimum 32-bit signed counter (-2147483648).
	maxCounterWidth = 11
)

type contentPartKind uint8

const (
	partText contentPartKind = iota
	partCounter
	partUnknown
)

type contentPart struct {
	kind  contentPartKind
	text  string // decoded text for partText, or counter style name for partCounter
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
	if !strings.Contains(asciiLower(body), "counter-") && !strings.Contains(body, `\`) {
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
	ac := extractContent(body)
	for _, s := range sels {
		if s.side != pClearFirst && s.side != pClearLast {
			continue
		}
		of := *s
		of.never = false
		if sh.added == nil {
			sh.added = &addedIndex{}
		}
		sh.added.add(addedRule{r: r, s: &of, side: s.side, content: ac})
		sh.hasAdded = true
	}
}

// stripPseudoContentReflow drops global reflows emitted solely by content declarations on
// ::before/::after rules while leaving widens conservative and preserving other reflows.
func stripPseudoContentReflow(decls []decl, body string) []decl {
	hasContent := false
	for _, chunk := range splitTop(body, func(c byte) bool { return c == ';' }) {
		name, val := cssName(cssTrim(spaced(chunk)))
		if strings.HasPrefix(cssTrim(val), ":") && asciiLower(name) == "content" {
			hasContent = true
			break
		}
	}
	if !hasContent {
		return decls
	}
	out := make([]decl, 0, len(decls))
	droppedOne := false
	for _, d := range decls {
		if !droppedOne && d.p == pWider && d.v == wider+" "+reflows {
			d.v = wider
			droppedOne = true
		}
		out = append(out, d)
	}
	return out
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
	if isOpaque(low) {
		return addedContent{kind: addedValue, parts: []contentPart{{kind: partUnknown}}}, true
	}
	toks := cssWords(s, "")
	if len(toks) == 0 {
		return addedContent{}, false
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
		ac.parts = append(ac.parts, contentPart{kind: partUnknown})
	}
	return ac, true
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
}

type addedState struct {
	p           props
	content     addedContent
	contentPrio uint64
	anyMatched  bool
	unsureRule  bool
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

func (w *walker) addedBoxes(n *html.Node, c *computed) (before, after addedBox) {
	if !w.sheet.hasAdded || w.sheet.added == nil {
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
			if ar.side == pClearFirst {
				stBefore.apply(ar, unsure)
			} else {
				stAfter.apply(ar, unsure)
			}
		}
	})
	w.added = stBefore.anyMatched || stAfter.anyMatched
	if stBefore.anyMatched {
		before = measureAdded(&stBefore, c, c.wide)
	}
	if stAfter.anyMatched {
		after = measureAdded(&stAfter, c, c.wide)
	}
	return before, after
}

func measureAdded(st *addedState, c *computed, containerRoom float64) addedBox {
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
	isContents := display == "contents"
	isBlock := display == "block" || display == "flex" || display == "grid" ||
		display == "table" || display == "flow-root" || display == "list-item"
	isInlineBlock := display == "inline-block" || display == "inline-flex" ||
		display == "inline-grid" || display == "inline-table" || display == "table-cell"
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
			} else {
				linePx = l.v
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
	if !isContents {
		padL, padR = evalBoxLen(pPadLeft), evalBoxLen(pPadRight)
		marL, marR = evalBoxLen(pMarginLeft), evalBoxLen(pMarginRight)
		if hasBox {
			padT, padB = evalBoxLen(pPadTop), evalBoxLen(pPadBottom)
			marT, marB = evalBoxLen(pMarginTop), evalBoxLen(pMarginBottom)
		}
	}
	borderPadX := padL + padR
	padX := borderPadX + marL + marR
	padY := padT + padB + marT + marB

	// Measure generated content text and counters.
	contentW := 0.0
	contentChars := 0
	hasText := false
	contentUnsure := false
	caps := c.sheet != nil && c.sheet.capitals
	spacing := max(0, c.spacing)
	ws := max(0, c.wordSpace)
	if math.IsInf(c.spacing, 0) || math.IsInf(c.wordSpace, 0) {
		contentUnsure = true
	}

	measureText := func(s string) {
		if s == "" {
			return
		}
		hasText = true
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
			hasText = true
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
			hasText = true
			contentUnsure = true
		}
	}
	if lineUnknown && hasText {
		contentUnsure = true
	}

	// Explicit width on block / inline-block pseudo-elements.
	if hasBox {
		wv := p[pWidth]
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
			totalW := boxW + marL + marR
			if totalW > half {
				return addedBox{present: true, block: isBlock, unsure: true}
			}
			hv := p[pHeight]
			hasExplicitH := false
			h := padY
			if hv.set && hv.v != "" && hv.v != "auto" && !globalWords[hv.v] {
				hl, hok := evalLength(hv.v, lenCtx{fontPx, max(0, c.minH), c.rem, c.win})
				if !hok || hv.v == opaqueValue || hv.v == opaqueMore || strings.Contains(hv.v, "%") {
					unsure = true
				} else {
					hasExplicitH = true
					eh := max(0, hl.v)
					if p[pBoxSizing].v == "border-box" {
						h = max(eh, padT+padB) + marT + marB
					} else {
						h = eh + padY
					}
				}
			} else if lineZero {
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
			if explicitW > minAddedRoom && !hasExplicitH && !lineZero {
				extraH = linePx
			}
			return addedBox{present: true, block: isBlock, w: totalW, h: h, extraH: extraH, unsure: unsure || contentUnsure}
		}
	}

	// Auto width (inline, or block/inline-block without explicit width).
	if contentUnsure || unsure {
		return addedBox{present: true, block: isBlock, unsure: true}
	}
	totalW := contentW + padX
	if totalW > half {
		return addedBox{present: true, block: isBlock, unsure: true}
	}
	if totalW == 0 && padY == 0 && (!hasText || lineZero) {
		return addedBox{}
	}
	h := padY
	extraH := 0.0
	if !lineZero && hasText {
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
	return addedBox{present: true, block: isBlock, w: totalW, h: h, extraH: extraH}
}

func (f *flow) applyAdded(ab addedBox, c *computed) {
	if !ab.present || !f.on {
		return
	}
	if ab.unsure {
		f.xBy = f.xBy.plus(unknownMore)
		f.yBy = f.yBy.plus(unknownMore)
		return
	}
	if ab.block {
		f.newline()
		f.settle()
		f.y += ab.h
		f.low = max(f.low, f.y)
		f.yBy[2].hi += ab.extraH
		return
	}
	if ab.w > 0 || ab.h > 0 {
		f.put(ab.w, ab.w, ab.h, !c.nowrap, rates{}, nil, false)
	}
	f.lineBy[2].hi += ab.extraH
}
