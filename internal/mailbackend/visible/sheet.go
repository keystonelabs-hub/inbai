// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"context"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// tri is the answer to "does this apply?" when the answer is not always known.
type tri uint8

const (
	no tri = iota
	maybe
	yes
)

const (
	maxSelectors = 20000 // in all style blocks of one message
	maxAtDepth   = 8     // of @media and the like inside each other
	maxNestDepth = 4     // of style rules inside each other
)

// rule is one style rule. An unsure rule may or may not apply in a mail app: it is inside
// a condition this package cannot work out, or its selector has a part it does not read.
// An unsure rule is never used to show text. It is used only when it would hide text.
type rule struct {
	decls   []decl
	unsure  bool
	quirky  bool // a declaration in it is valid only as a quirk
	wider   bool // letters it styles can have other widths than their size says
	moves   bool // it asks for an animation, or says how one runs
	toRight bool // it can move an element to the right of its place: see ends.go
	cond    int  // the index in sheet.conds of the condition it is in
	order   uint32
	part    int // the message part it is in. See Parts.
}

// ruleSel is one selector of a rule.
type ruleSel struct {
	r *rule
	s *selector
}

// sheet holds every rule of a message, indexed by the last compound of its selector.
type sheet struct {
	ctx                  context.Context
	checks               int
	byID, byClass, byTag map[string][]ruleSel
	rest                 []ruleSel
	rules                uint32
	selectors            int
	tooBig               bool
	toRight              bool // a rule can move an element to the right of its place
	part                 int  // the message part being parsed

	conds []condition       // conds[always] always holds
	known map[string]int    // the index in conds of a media query list, or -1 when it never applies
	inUse []*rule           // the rules in the index
	steps map[string][]step // the steps of each animation: see sheet.keep
	names []string          // the names of those animations

	below  map[string]bool // the custom properties that can be below 0: see define
	unread bool            // some can be set in a place that is not read
	missed bool            // a style sheet could not be read: see miss
	short  bool            // there was not enough work left for measure: see sizeSteps
	first  int             // the condition of the first of those that was read
	within int             // how many style sheets outside a style element are being read
	work   int             // the work of noting them

	capitals     bool             // a style turns small letters into large ones
	spaces       bool             // a style can keep the spaces in a way that is not read
	widens       bool             // a style can make text wider, or add something, in a way that is not worked out here
	reorders     bool             // a style can turn the order of the letters around
	hyphened     bool             // a style lets a browser end a line inside a word
	reflows      bool             // a style can change how wide the letters of a font are, or where a line of them breaks
	counterStyle bool             // a @counter-style rule is declared in the message
	hasAdded     bool             // a ::before or ::after rule was parsed
	added        *addedIndex      // indexed ::before/::after rules
	signs        signRules        // what the ::marker rules say
	motions      map[string]uint8 // what each animation does to the places in a message: see motionOf
	motion       uint8            // what any of them does
	longMarks    bool             // the marks around a quote can be more than marks
	counterWidth int              // maximum decimal counter character width seen in counter-reset/set/increment

	faces map[string]fontFace // metric overrides declared by @font-face rules, keyed by normalized family name

	lines  map[*html.Node]bool // see findLines
	shapes map[string]*shape   // each clip-path and clip that was read: see shapeOf
}

// fontFace tracks metric overrides declared by @font-face rules for one family.
type fontFace struct {
	brought bool // declared by @font-face
	wide    bool // size-adjust > 125% or unreadable
	tall    bool // ascent/descent/line-gap overrides exceed normalLine or are unreadable
}

func newSheet() *sheet {
	return &sheet{
		byID: map[string][]ruleSel{}, byClass: map[string][]ruleSel{}, byTag: map[string][]ruleSel{},
		conds: []condition{{fixed: yes}}, known: map[string]int{}, below: map[string]bool{}, shapes: map[string]*shape{},
	}
}

var universal = &selector{parts: [][]simple{nil}}

// parse reads a list of rules inside the condition cond.
func (sh *sheet) parse(css string, cond, depth int) {
	late := depth > 0
	outer := cond
	for i := 0; i < len(css) && !sh.tooBig; {
		if sh.ctx != nil && sh.checks&255 == 0 && sh.ctx.Err() != nil {
			sh.tooBig = true
			return
		}
		sh.checks++
		switch {
		case cssSpace(css[i]), css[i] == commentMark[0]:
			i++
			continue
		case depth == 0 && strings.HasPrefix(css[i:], "<!--"):
			i += 4
			continue
		case depth == 0 && strings.HasPrefix(css[i:], "-->"):
			i += 3
			continue
		}
		at := css[i] == '@' && startsName(css[i+1:])
		open, block := preludeEnd(css, i, at)
		if !block {
			if at && depth == 0 {
				if other, ok := namespace(css[i:open]); ok && other {
					cond = sh.perhaps(outer)
				} else if ok {
					cond = outer
				}
			}
			if at && !sh.anImport(css[i:open], cond, late) {
				late = true
			}
			i = open + 1
			continue
		}
		late = true
		pre := css[i:open]
		end := blockEnd(css, open)
		body := css[open+1 : end]
		i = end + 1
		outer = cond // a browser reads no @namespace after a rule, so none makes the rest sure
		if at {
			sh.atRule(pre, body, cond, depth)
		} else {
			sh.add(pre, body, cond, false, 0)
		}
	}
}

// htmlNamespace is the namespace of every element of a message that is not in an image.
const htmlNamespace = "http://www.w3.org/1999/xhtml"

// namespace reads an at-rule without a block. ok is true when it is an @namespace for the
// selectors without a prefix. other is true when those then match no HTML element. A browser
// uses such a rule only before the first style rule, and which rules count as one is not
// worked out here, so what comes after it may or may not apply.
func namespace(rule string) (other, ok bool) {
	name, rest := ident(spaced(rule[1:]))
	if name != "namespace" {
		return false, false
	}
	addr, rest, ok := sheetAddress(rest)
	return addr != htmlNamespace, ok && rest == ""
}

// startsName is true when a CSS name starts s. An @ before anything else starts no at-rule.
func startsName(s string) bool {
	s = strings.TrimPrefix(s, "-")
	if s == "" || (s[0] >= '0' && s[0] <= '9') {
		return false
	}
	return nameChar(s[0]) || escapes(s)
}

// preludeEnd finds the { that starts the block of the rule at css[i]. An at-rule can also
// end at a semicolon, and then block is false.
func preludeEnd(css string, i int, at bool) (end int, block bool) {
	for ; i < len(css); i++ {
		switch c := css[i]; {
		case c == '"' || c == '\'':
			i = skipString(css, i) - 1
		case c == '\\':
			i++
		case c == '(' || c == '[':
			i = blockEnd(css, i)
		case c == '{':
			return i, true
		case c == ';' && at:
			return i, false
		}
	}
	return len(css), false
}

func (sh *sheet) atRule(pre, body string, cond, depth int) {
	cond, ok := sh.enter(pre, body, cond)
	if !ok {
		return
	}
	if depth >= maxAtDepth {
		sh.tooBig = true
		return
	}
	sh.parse(body, cond, depth+1)
}

// enter returns the condition of the block body of at-rule pre inside cond. ok is false
// when the block has no style rules for a screen.
func (sh *sheet) enter(pre, body string, cond int) (inner int, ok bool) {
	isFace := false
	defer func() {
		if !ok {
			if isFace {
				// Only check custom-property/escape markers; size-adjust is tracked per family.
				raw := pre + body
				sh.unread = sh.unread || strings.Contains(raw, "--") || strings.Contains(raw, `\`)
			} else {
				sh.skip(pre + body)
			}
			sh.reflows = sh.reflows || renames(pre, body)
		}
	}()
	name, rest := ident(pre[1:])
	switch name {
	case "media":
		return sh.media(cond, rest)
	case "supports", "layer", "container", "scope", "document", "-moz-document", "starting-style":
		return sh.perhaps(cond), true
	case "font-face":
		isFace = true
		sh.addFontFace(body)
		return 0, false
	case "counter-style":
		sh.counterStyle = true
		return 0, false
	case "keyframes", "-webkit-keyframes", "-moz-keyframes":
		sh.animation(rest, body)
	}
	return 0, false // @keyframes, @page and the like hold no style rules
}

// addFontFace records size-adjust and line-metric overrides from an @font-face block.
func (sh *sheet) addFontFace(body string) {
	var (
		family                      string
		ff                          fontFace
		hasAsc, hasDesc, hasLineGap bool
		asc, desc, lineGap          float64
	)
	ff.brought = true
	for _, declStr := range splitTop(stripComments(body), func(c byte) bool { return c == ';' }) {
		name, val, ok := strings.Cut(declStr, ":")
		if !ok {
			continue
		}
		name = asciiLower(cssTrim(unescape(name)))
		val = asciiLower(cssTrim(unescape(val)))
		if val == "" {
			continue
		}
		switch name {
		case "font-family":
			family = cleanFamily(val)
		case "size-adjust":
			// 100-125% fits inside the widest-letter margin used for unknown fonts; above 125%
			// or unreadable makes the family uncertain in cutting boxes.
			n, ok := parsePercent(val)
			if !ok || n > 125 {
				ff.wide = true
			}
		case "ascent-override":
			hasAsc = true
			if val == "normal" {
				asc = 105 // safe upper bound covering the table fonts (max ~100.5%)
			} else if n, ok := parsePercent(val); ok {
				asc = n
			} else {
				ff.tall = true
			}
		case "descent-override":
			hasDesc = true
			if val == "normal" {
				desc = 31 // safe upper bound covering the table fonts (max ~30.0%)
			} else if n, ok := parsePercent(val); ok {
				desc = n
			} else {
				ff.tall = true
			}
		case "line-gap-override":
			hasLineGap = true
			if val == "normal" {
				lineGap = 10 // safe upper bound covering the table fonts (max ~8.3%)
			} else if n, ok := parsePercent(val); ok {
				lineGap = n
			} else {
				ff.tall = true
			}
		}
	}
	if family == "" {
		return
	}
	if !ff.tall && (hasAsc || hasDesc || hasLineGap) {
		if !hasAsc {
			asc = 105
		}
		if !hasDesc {
			desc = 31
		}
		if !hasLineGap {
			lineGap = 10
		}
		if asc+desc+lineGap > normalLine*100 {
			ff.tall = true
		}
	}
	if sh.faces == nil {
		sh.faces = map[string]fontFace{}
	}
	prev := sh.faces[family]
	prev.brought = true
	prev.wide = prev.wide || ff.wide
	prev.tall = prev.tall || ff.tall
	sh.faces[family] = prev
}

// cleanFamily normalizes a single font-family name for @font-face matching.
func cleanFamily(name string) string {
	name = cssTrim(unescape(name))
	if n := len(name); n > 1 && (name[0] == '"' || name[0] == '\'') && name[n-1] == name[0] {
		name = name[1 : n-1]
	}
	return asciiLower(strings.Join(cssFields(name), " "))
}

// parsePercent parses a non-negative CSS percentage value such as "125%".
func parsePercent(v string) (float64, bool) {
	v = cssTrim(v)
	s, ok := strings.CutSuffix(v, "%")
	if !ok {
		return 0, false
	}
	n, ok := cssNumber(cssTrim(s))
	if !ok || n < 0 || n >= mostNumber {
		return 0, false
	}
	return n, true
}

// faceFlags returns the combined @font-face flags for the families referenced before any
// generic family in a font-family list.
func (sh *sheet) faceFlags(list string) (brought, wide, tall bool) {
	if len(sh.faces) == 0 || list == "" || list == "-" {
		return false, false, false
	}
	for _, name := range splitTop(list, isComma) {
		name = cleanFamily(name)
		if name == "" {
			continue
		}
		if _, isGeneric := genericFonts[name]; isGeneric {
			return brought, wide, tall
		}
		if ff, ok := sh.faces[name]; ok {
			brought = brought || ff.brought
			wide = wide || ff.wide
			tall = tall || ff.tall
		}
	}
	return brought, wide, tall
}

// add adds the style rule with the selector list pre and the declarations in body. An
// unsure rule may only hide.
func (sh *sheet) add(pre, body string, cond int, unsure bool, nest int) {
	sels, loose, ok := parseSelectors(pre)
	// The first letter or line can have larger letters than the element says.
	first := strings.Contains(asciiLower(unescape(pre)), "first-l")
	sh.widens, sh.reflows = sh.widens || loose && first, sh.reflows || first
	if !ok {
		// A selector this package cannot read. With a namespace or a nesting mark it may be
		// valid in a browser, so it is taken to match everything and may only hide.
		// Anything else is not a selector, and a browser drops the rule with all that is in it.
		if !strings.ContainsAny(pre, "|&") {
			sh.skip(body)
			return
		}
		sels, loose = []*selector{universal}, true
	}
	sh.addTo(sels, body, cond, unsure || loose, nest)
}

// addTo adds the declarations in body for the elements that sels match.
func (sh *sheet) addTo(sels []*selector, body string, cond int, unsure bool, nest int) {
	var nested []nestedRule
	sh.rules++
	sh.scanCounters(body)
	decls := parseDecls(body, &nested)
	allPseudo := len(sels) > 0
	anyPseudo := false
	for _, s := range sels {
		if s.side == pClearFirst || s.side == pClearLast {
			anyPseudo = true
		} else {
			allPseudo = false
		}
	}
	if allPseudo {
		decls = ownContent(decls, body)
	}
	wide := slices.ContainsFunc(decls, func(d decl) bool { return d.p == pWider && strings.HasSuffix(d.v, reflows) })
	r := &rule{decls: sh.define(decls), wider: wide, unsure: unsure, order: sh.rules, part: sh.part, cond: cond}
	for _, d := range r.decls {
		r.quirky, r.moves = r.quirky || d.quirk, r.moves || d.p == pMotion || d.p == pPace
	}
	r.toRight = anyToRight(r.decls)
	sh.toRight = sh.toRight || r.toRight
	if len(r.decls) > 0 && len(sels) > 0 {
		sh.inUse = append(sh.inUse, r)
		for _, s := range sels {
			sh.index(r, s)
			if s.side != pDisplay && r.clears() {
				of := *s // the element itself
				of.never = false
				own := *r
				own.decls, own.moves, own.toRight = []decl{{p: s.side, v: "both"}}, false, false
				sh.inUse = append(sh.inUse, &own)
				sh.index(&own, &of)
			}
		}
	}
	if anyPseudo {
		sh.addPseudo(sels, body, r)
	}
	if slices.ContainsFunc(sels, func(s *selector) bool { return s.sign }) {
		sh.signs.add(r.decls, body)
	}
	for _, n := range nested {
		inner := strings.TrimLeft(n.prelude, cssSpaces+commentMark)
		if nest >= maxNestDepth || inner == "" || sh.tooBig {
			sh.skip(n.body)
			continue
		}
		if inner[0] == '@' {
			if within, ok := sh.enter(inner, n.body, cond); ok {
				sh.addTo(sels, n.body, within, unsure, nest+1)
			}
			continue
		}
		// A rule inside a rule applies below the outer selector. It is read as if it applied
		// anywhere, and may only hide.
		if strings.ContainsRune(">+~", rune(inner[0])) {
			inner = "* " + inner
		}
		sh.add(strings.ReplaceAll(inner, "&", "*"), n.body, cond, true, nest+1)
	}
}

// clears is true when what the rule styles can go below the floats before it.
func (r *rule) clears() bool {
	for _, d := range r.decls {
		if d.p == pClear && d.v != "none" {
			return true
		}
	}
	return false
}

func (sh *sheet) index(r *rule, s *selector) {
	if sh.selectors++; sh.selectors > maxSelectors {
		sh.tooBig = true
		return
	}
	if s.never {
		return
	}
	rs := ruleSel{r, s}
	var tag, class, id string
	for _, part := range s.parts[len(s.parts)-1] {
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
		sh.byID[strings.ToLower(id)] = append(sh.byID[strings.ToLower(id)], rs)
	case class != "":
		sh.byClass[strings.ToLower(class)] = append(sh.byClass[strings.ToLower(class)], rs)
	case tag != "":
		sh.byTag[tag] = append(sh.byTag[tag], rs)
	default:
		sh.rest = append(sh.rest, rs)
	}
}

// each calls visit with every list of rules that can match n.
func (sh *sheet) each(n *html.Node, visit func([]ruleSel)) {
	if id, ok := attrOf(n, "id"); ok && len(sh.byID) > 0 {
		visit(sh.byID[strings.ToLower(id)])
	}
	if class, ok := attrOf(n, "class"); ok && len(sh.byClass) > 0 {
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
			visit(sh.byClass[w])
		}
	}
	visit(sh.byTag[n.Data])
	visit(sh.rest)
}
