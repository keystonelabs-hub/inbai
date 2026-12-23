// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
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

// The style of a message is read as a mail app on a desktop screen shows it: a screen
// 1024px wide and 768px high with a light colour scheme. A rule for a narrow screen, for
// print or for a dark scheme is not applied. This is a known gap: text such a rule hides
// on a phone is kept, and text it shows only on a phone is dropped.
const (
	screenWidth  = 1024
	screenHeight = 768
)

// rule is one style rule. An unsure rule may or may not apply in a mail app: it is inside
// a condition this package cannot work out, or its selector has a part it does not read.
// An unsure rule is never used to show text. It is used only when it would hide text.
type rule struct {
	decls  []decl
	unsure bool
	quirky bool // a declaration in it is valid only as a quirk
	order  uint32
	part   int // the message part it is in. See Parts.
}

// ruleSel is one selector of a rule.
type ruleSel struct {
	r *rule
	s *selector
}

// sheet holds every rule of a message, indexed by the last compound of its selector.
type sheet struct {
	byID, byClass, byTag map[string][]ruleSel
	rest                 []ruleSel
	rules                uint32
	selectors            int
	tooBig               bool
	part                 int // the message part being parsed
}

func newSheet() *sheet {
	return &sheet{byID: map[string][]ruleSel{}, byClass: map[string][]ruleSel{}, byTag: map[string][]ruleSel{}}
}

var universal = &selector{parts: [][]simple{nil}}

// parse reads a list of rules. cond says whether the list applies.
func (sh *sheet) parse(css string, cond tri, depth int) {
	for i := 0; i < len(css) && !sh.tooBig; {
		switch {
		case cssSpace(css[i]):
			i++
			continue
		case strings.HasPrefix(css[i:], "<!--"):
			i += 4
			continue
		case strings.HasPrefix(css[i:], "-->"):
			i += 3
			continue
		}
		at := css[i] == '@'
		open, block := preludeEnd(css, i, at)
		if !block {
			i = open + 1
			continue
		}
		pre := cssTrim(css[i:open])
		end := matchBrace(css, open)
		body := css[open+1 : end]
		i = end + 1
		if at {
			sh.atRule(pre, body, cond, depth)
		} else {
			sh.add(pre, body, cond, 0)
		}
	}
}

// preludeEnd finds the { that starts the block of the rule at css[i]. An at-rule can also
// end at a semicolon, and then block is false.
func preludeEnd(css string, i int, at bool) (end int, block bool) {
	depth := 0
	for ; i < len(css); i++ {
		switch c := css[i]; {
		case c == '"' || c == '\'':
			i = skipString(css, i) - 1
		case c == '\\':
			i++
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			if depth > 0 {
				depth--
			}
		case c == '{' && depth == 0:
			return i, true
		case c == ';' && depth == 0 && at:
			return i, false
		}
	}
	return len(css), false
}

func (sh *sheet) atRule(pre, body string, cond tri, depth int) {
	name := pre[1:]
	if end := strings.IndexAny(name, cssSpaces+"("); end >= 0 {
		name = name[:end]
	}
	params := pre[1+len(name):]
	switch asciiLower(unescape(name)) {
	case "media":
		cond = min(cond, mediaList(params))
	case "supports", "layer", "container", "scope", "document", "-moz-document", "starting-style":
		cond = min(cond, maybe)
	default:
		return // @font-face, @keyframes, @page and the like hold no style rules
	}
	if depth >= maxAtDepth {
		sh.tooBig = true
		return
	}
	if cond != no {
		sh.parse(body, cond, depth+1)
	}
}

// add adds the style rule with the selector list pre and the declarations in body.
func (sh *sheet) add(pre, body string, cond tri, nest int) {
	var nested []nestedRule
	r := &rule{decls: parseDecls(body, &nested), order: sh.rules + 1, part: sh.part}
	sh.rules++
	for _, d := range r.decls {
		r.quirky = r.quirky || d.quirk
	}
	sels, unsure, ok := parseSelectors(pre)
	if !ok {
		// A selector this package cannot read. With a namespace or a nesting mark it may be
		// valid in a browser, so it is taken to match everything and may only hide.
		// Anything else is not a selector, and a browser drops the rule.
		sels = nil
		if strings.ContainsAny(pre, "|&") {
			sels, unsure = []*selector{universal}, true
		}
	}
	r.unsure = unsure || cond == maybe
	if len(r.decls) > 0 {
		for _, s := range sels {
			sh.index(r, s)
		}
	}
	for _, n := range nested {
		inner := cssTrim(n.prelude)
		if nest >= maxNestDepth || inner == "" || inner[0] == '@' {
			continue // known gap: an at-rule inside a style rule is not read
		}
		// A rule inside a rule applies below the outer selector. It is read as if it applied
		// anywhere, and may only hide.
		if strings.ContainsRune(">+~", rune(inner[0])) {
			inner = "* " + inner
		}
		sh.add(strings.ReplaceAll(inner, "&", "*"), n.body, maybe, nest+1)
	}
}

func (sh *sheet) index(r *rule, s *selector) {
	if s.never {
		return
	}
	if sh.selectors++; sh.selectors > maxSelectors {
		sh.tooBig = true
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

var printMedia = words("print speech tty tv projection handheld braille embossed aural")

// mediaList says whether a media query list is true on the screen described above.
func mediaList(params string) tri {
	params = asciiLower(cssTrim(params))
	if params == "" {
		return yes
	}
	out := no
	for _, q := range strings.Split(params, ",") {
		out = max(out, mediaQuery(q))
	}
	return out
}

func mediaQuery(q string) tri {
	f := splitTop(q, cssSpace)
	negate := false
	if len(f) > 0 && (f[0] == "not" || f[0] == "only") {
		negate, f = f[0] == "not", f[1:]
	}
	if len(f) == 0 || len(f)%2 == 0 {
		return no
	}
	out := yes
	for i, w := range f {
		switch {
		case i%2 == 1:
			if w != "and" {
				return maybe
			}
		case w[0] == '(':
			out = min(out, mediaFeature(w))
		case w == "all" || w == "screen":
		case printMedia[w]:
			out = no
		default:
			return maybe
		}
	}
	if negate && out != maybe {
		out = yes - out
	}
	return out
}

func is(ok bool) tri {
	if ok {
		return yes
	}
	return no
}

func mediaFeature(w string) tri {
	if w[len(w)-1] != ')' || strings.ContainsAny(w[1:len(w)-1], "()<>=") {
		return maybe
	}
	name, val, valued := strings.Cut(w[1:len(w)-1], ":")
	name, val = cssTrim(name), cssTrim(val)
	if !valued {
		switch name {
		case "color", "width", "height", "device-width", "device-height", "hover", "pointer":
			return yes
		case "monochrome":
			return no
		}
		return maybe
	}
	size, sized := evalLength(val, lenCtx{16, 0, 16})
	sized = sized && !size.pct
	switch name {
	case "min-width", "min-device-width":
		if sized {
			return is(size.v <= screenWidth)
		}
	case "max-width", "max-device-width":
		if sized {
			return is(size.v >= screenWidth)
		}
	case "min-height", "min-device-height":
		if sized {
			return is(size.v <= screenHeight)
		}
	case "max-height", "max-device-height":
		if sized {
			return is(size.v >= screenHeight)
		}
	case "orientation":
		return is(val == "landscape")
	case "prefers-color-scheme":
		return is(val == "light")
	case "prefers-reduced-motion":
		return is(val == "no-preference")
	case "forced-colors":
		return is(val == "none")
	case "hover", "any-hover":
		return is(val == "hover")
	case "pointer", "any-pointer":
		return is(val == "fine")
	case "-webkit-min-device-pixel-ratio", "min-resolution":
		// Screens differ in this. A ratio of 1 or less is true on all of them.
		if sized && size.unitless && size.v <= 1 {
			return yes
		}
	}
	return maybe
}
