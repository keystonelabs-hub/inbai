// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

const (
	// maxSteps is the work HTML does on selectors, on the values that rules set, and on rules
	// that may or may not apply. A message that needs more is not read: HTML returns no text
	// and removed is true.
	maxSteps = 2_000_000
	// maxDepth is deeper than the parser lets elements nest.
	maxDepth = 1024
	// maxUnsure is how many rules that may or may not apply one element can match.
	maxUnsure = 8
	// maxAlts is how many styles an element can have at once because of such rules.
	maxAlts = 8
	// altCost is the work one more style of an element is counted as.
	altCost = 16
	// trimCost is the work of finding what one clip-path or clip shows of a box, which is
	// worked out for several sizes of the box, each time the box is read.
	trimCost = 100
	// baseCSS and cssPerByte limit the style text that is read. Only a style in another
	// one, which mail does not have, makes it more than the page.
	baseCSS    = 10_000
	cssPerByte = 4
	// sizePerStep is how much of a message counts as one step in a Budget, for the work that
	// every message takes.
	sizePerStep = 32
	// seenCost is the work an element is counted as in each view after the first.
	seenCost = 10
	// againCost is how many times less that is when a box is read again for its height. That
	// happens a few times at most, so that a long message with many cards is still read.
	againCost = 4
)

var (
	// skipTags are never shown in a mail app. Dropping one is not a removal.
	skipTags = words("head style script template title rp")
	// dropTags show something other than their text, or nothing. Text in one is hidden text.
	dropTags = words("iframe noembed noframes object svg math canvas audio video applet embed datalist " +
		"progress meter geolocation usermedia camera microphone install fencedframe")
	// ownTags are the ones in dropTags that some browsers draw, in a size of their own, and
	// others lay out as an element they do not know: see walker.unsure.
	ownTags = words("geolocation usermedia camera microphone install fencedframe")
	// unshownTags take up no room unless a style sheet says so.
	unshownTags = words("head style script template title rp datalist noembed noframes area")
	// Each kind of element below starts on a new line. A paragraph also has a blank line
	// before and after it.
	blockTags = words("address article aside body caption center dd details dialog dir div dt fieldset " +
		"figcaption footer form header hgroup html legend main menu nav optgroup option section summary " +
		"table tbody tfoot thead tr")
	paraTags = words("blockquote dl figure h1 h2 h3 h4 h5 h6 hr listing ol p plaintext pre ul xmp")
)

// HTML returns the text of an HTML message part that a person would see in a mail app.
// removed is true when text was left out because styling hides it, or because it is made
// of invisible characters. Text in a comment, a style or a script is left out without
// setting removed. A link is written as its text and then its address in brackets.
//
// HTML is best effort. It reads the style in the message and nothing from the network. A
// message it cannot read in full gives no text and removed true.
//
// The text is that of a wide screen with a light colour scheme. When the style depends on
// the screen, only the lines whose words are also shown on the other screens it asks about
// are kept, wherever they are shown there. A table line keeps the cells that are shown on
// all of them, and leftOut stands where the others were.
func HTML(src string) (text string, removed bool) {
	texts, removed := Parts([]string{src})
	return texts[0], removed
}

// Parts returns the text of each HTML part of one message, as HTML does for one part.
//
// Some mail apps show all the parts of a message as one page, where a style block in one
// part also applies to the others. Other mail apps show each part alone. So a style block
// of another part is read as rules that may or may not apply: it can hide text in this
// part and never show it.
//
// All parts share one budget of work, from the parser on. When one part cannot be read in
// full, what its style does to the others is not known either: every text is empty and
// removed is true.
func Parts(srcs []string) (texts []string, removed bool) {
	texts, removed, _ = parts(srcs)
	return texts, removed
}

// Budget is the work that reading several messages may take together, such as those on one
// page of a list. It is not safe for use from many goroutines.
type Budget struct{ left int }

// NewBudget returns a budget for the work that messages may take when each one takes the
// most that one message may.
func NewBudget(messages int) *Budget { return &Budget{left: messages * maxSteps} }

// Parts returns what the function Parts does and takes the work from the budget. Each
// message still has its own limit, so what it gives does not depend on the ones before it.
// When the budget is used up, the message is not read: ok is false, every text is empty and
// removed is true.
func (b *Budget) Parts(srcs []string) (texts []string, removed, ok bool) {
	if b.left <= 0 {
		return make([]string, len(srcs)), true, false
	}
	texts, removed, work := parts(srcs)
	b.left -= work
	return texts, removed, true
}

// parts is Parts. work is what it took, in steps.
func parts(srcs []string) (texts []string, removed bool, work int) {
	texts = make([]string, len(srcs))
	valid, css, size := make([]string, len(srcs)), baseCSS, 0
	for i, src := range srcs {
		valid[i] = strings.ToValidUTF8(src, "\uFFFD")
		css += cssPerByte * len(src)
		size += len(valid[i])
	}
	left, m := allow(size), matcher{steps: maxSteps, rows: rowSteps, sides: sideSteps, sizes: sizeSteps}
	more := 0 // the work of reading a part again for the edge of the page
	defer func() {
		work = size/sizePerStep + left.steps(size) + maxSteps - m.steps + rowSteps - m.rows + sideSteps - m.sides + sizeSteps - m.sizes + more
	}()
	docs, err := parseAll(left, valid)
	if err != nil {
		return texts, true, 0
	}
	altDocs, age := make([]*html.Node, len(docs)), newAge
	hasAlt := false
	for i, doc := range docs {
		age = max(age, ageOf(doc, valid[i]))
		if !hasTableInParagraph(doc) {
			continue
		}
		alt, err := parse(standardsMode(valid[i]), left)
		if err != nil {
			return texts, true, 0
		}
		sortAttrs(alt)
		altDocs[i], hasAlt = alt, true
	}
	blocks, named := make([][]styleBlock, len(srcs)), titles{}
	for i, doc := range docs {
		sortAttrs(doc)
		if blocks[i] = styleBlocks(doc, &css, &named); css < 0 {
			return texts, true, 0
		}
	}
	named.settle(blocks)
	// One sheet holds the rules of every part, in the order of the parts, which is their
	// order on one page. Each rule knows its part.
	all := newSheet()
	for i, part := range blocks {
		all.part = i
		for _, b := range part {
			cond := always
			if b.unsure {
				cond = all.perhaps(cond)
			}
			if b.barred {
				cond = all.when(cond, axPolicy, 0)
			}
			if b.link {
				all.load(b.css, b.media, cond)
			} else if cond, ok := all.media(cond, b.media); ok {
				all.parse(b.css, cond, 0)
			} else {
				all.skip(b.css)
			}
		}
	}
	var ask asks
	for _, r := range all.inUse {
		for _, d := range r.decls {
			ask.add(d)
		}
	}
	var scheme theme
	unsure := false
	inline := make([]int, len(docs)) // the condition of the style attributes in each part
	for i, doc := range docs {
		dark, light, barred, own := readAsks(doc, all, &ask)
		scheme.dark, scheme.light, unsure = scheme.dark || dark, scheme.light || light, unsure || own
		if barred {
			inline[i] = all.when(always, axPolicy, 0)
			all.inUse = append(all.inUse, &rule{cond: inline[i]}) // the views depend on it
		}
	}
	ask.fits()
	narrow := !ask.width // the narrowest window goes for all of them
	ask.width = ask.width || ask.grows
	for _, doc := range docs {
		if ask.shapes && all.findLines(doc, &m) {
			ask.width = true // where a line ends goes with the window
		}
	}
	m.steps -= all.work
	for _, r := range all.inUse {
		m.steps -= all.settle(r.decls)
	}
	views, ok := all.views(ask, &m.steps)
	if all.tooBig || !ok {
		return texts, true, 0
	}
	var seen map[*html.Node]*matched
	if len(views) > 1 {
		seen = map[*html.Node]*matched{}
	}
	tables := map[*html.Node]*tableHints{}
	letters := slices.ContainsFunc(valid, lettersRTL)
	all.reorders = all.reorders || all.unread || slices.ContainsFunc(valid, ordersLetters)
	pages := make([]*page, len(docs))
	placed := make([]bool, len(docs))  // the part has a box that is placed on the page
	ends := make([]bool, len(docs))    // and one that counts from the right side of another box
	offs := make([]offPage, len(docs)) // what is outside the page in one of the windows
	edge := m                          // for the readings that look for the edge of the page: see offpage.go
	goes := make([]goings, 2*len(docs))
	styles := new([maxDepth + 1]*computed)
	pool := &stylePool{}
	viewCaches := make([]*styleCache, len(views))
	viewOnce := make([]*onceFits, len(views))
	outside := &cutWords{words: map[cutWord]bool{}}
	labels := map[*html.Node]*html.Node{}
	for v, grown, again := 0, false, false; v < len(views); v++ {
		if viewCaches[v] == nil {
			if !disableStyleCache {
				viewCaches[v] = newStyleCache(seen == nil)
			}
			viewOnce[v] = &onceFits{kept: map[onceKey]*onceFit{}}
		}
		vcache := viewCaches[v]
		vonce := viewOnce[v]
		root := rootStyle
		root.win, root.wide, root.wideBy = &views[v].win, views[v].win.w, rates{}
		if !root.win.still() {
			root.wideBy = rates{{1, 1}} // the page is as wide as the window
		}
		if root.slim = root.wide; narrow {
			root.slim = min(root.wide, windowWidths[0])
		}
		root.box, root.spare = pageSpan(root.win, ask.width), infinite
		root.pos = root.box
		root.scheme, root.sheet = scheme, all
		root.facing.letters = letters
		root.scheme.on, root.scheme.asked = views[v].scheme, views[v].dark
		for i, doc := range docs {
			read := func(doc *html.Node, m *matcher, off offPage, page, single, aged bool) *walker {
				root := root
				root.aged, root.forgets = aged, aged && age == oldAge
				w := &walker{sheet: all, tables: tables, state: views[v].state, seen: seen, cache: vcache, pool: pool, part: i, inline: inline[i], m: *m, floated: i > 0, pulled: i > 0, unsure: unsure, singleView: single, styles: styles, selectRows: -1, off: off, age: newAge, labels: labels, goes: &goes[i], once: vonce}
				if doc != docs[i] {
					w.goes = &goes[len(docs)+i]
				}
				if aged {
					w.age = age
				}
				w.flow.page, w.flow.aged, w.flow.lines, w.outside = page, aged, &lineLog{old: age == oldAge}, outside
				w.flow.whole = page && ends[i]
				w.out.keeps = age != newAge && !page && doc != altDocs[i]
				for n := doc.FirstChild; n != nil; n = n.NextSibling {
					if n.Type == html.ElementNode {
						w.element(n, &root, nil, 0)
					}
				}
				*m, placed[i], ends[i] = w.m, placed[i] || w.placed || w.byRight, ends[i] || w.byRight
				return w
			}
			late := false // the reading without what is outside the page took too long
			// whole reads doc without what is outside the page.
			whole := func(doc *html.Node, single bool) (w *walker) {
				again, dated, twice := m, m, m
				var off offPage
				if !placed[i] {
					w = read(doc, &m, nil, false, single, false)
				}
				if placed[i] && !m.spent {
					// What this takes is not taken from what is left for the reading without it.
					was := edge.left() + again.left()
					at := read(doc, &edge, offPage{}, true, false, false)
					if offs[i] == nil {
						offs[i] = offPage{}
					}
					// It is left out in all the windows, so that the text beside it is the same in each.
					if edge.pay(len(at.off)/8) && offs[i].join(at.off) && v > 0 {
						grown = true
					}
					off = offs[i]
					removed = removed || at.cuts > 0
					if w == nil {
						w = read(doc, &m, off, false, single, false)
					} else if len(off) > 0 {
						w = read(doc, &again, off, false, single, false)
						late = late || again.spent || again.steps < 0
					}
					more += was - edge.left() - again.left()
				}
				if w.out.keeps && w.laid && w.flow.lines.aged && !m.spent && !late {
					was := dated.left() + twice.left()
					at := read(doc, &dated, off, false, single, true)
					w.m.steps = m.steps
					if all, less := w.unseenIn(at, off); less {
						w = read(doc, &twice, all, false, single, false)
						w.removed = true
					}
					late = late || dated.spent || dated.steps < 0 || twice.spent || twice.steps < 0
					more += was - dated.left() - twice.left()
				}
				return w
			}
			w := whole(doc, len(all.conds) == 1 && !hasAlt)
			grown = outside.add(w.late) && v > 0 || grown
			switch {
			case v > 0:
				if !m.spent && m.steps >= 0 {
					// The texts are paid for in keep, and the lines without any here.
					if p := newPage(&w.out); m.pay(len(p.lines) / 8) {
						pages[i].keep(p, &m.steps)
					}
				}
			case len(views) > 1 || altDocs[i] != nil:
				pages[i] = newPage(&w.out)
				fallthrough
			default:
				text, cleaned := Clean(string(w.out.b))
				texts[i] = tidy(text)
				removed = removed || w.removed || cleaned
			}
			if m.spent || m.steps < 0 || edge.spent || late {
				return make([]string, len(srcs)), true, 0
			}
			if alt := altDocs[i]; alt != nil {
				w := whole(alt, false)
				grown = outside.add(w.late) && v > 0 || grown
				if !m.spent && m.steps >= 0 {
					if p := newPage(&w.out); m.pay(len(p.lines) / 8) {
						pages[i].keep(p, &m.steps)
					}
				}
				removed = removed || w.removed
				if m.spent || m.steps < 0 || edge.spent || late {
					return make([]string, len(srcs)), true, 0
				}
			}
		}
		if grown && !again && v == len(views)-1 {
			v, again = -1, true // the views before this one still have the words that were found last
		}
	}
	removed = removed || all.missed || all.short
	if len(views) > 1 || hasAlt {
		for i, p := range pages {
			if p == nil {
				continue
			}
			text, dropped := p.result()
			texts[i], removed = text, removed || dropped
		}
	}
	return texts, removed, 0
}

type walker struct {
	sheet     *sheet
	state     []tri                   // for each condition in the sheet, whether it holds in the view being read
	seen      map[*html.Node]*matched // what is the same in every view, or nil when there is one view
	part      int                     // the part being read: a rule of another part may or may not apply
	inline    int                     // the condition of the style attributes in it
	m         matcher
	out       writer
	removed   bool
	doubt     bool                       // the room of the element being read, or of one in it, is not known for sure
	link      *link                      // the link being read, or nil
	gone      map[*html.Node]bool        // table cells in a collapsed column
	goneIn    map[*html.Node]uint64      // which of them each element has in it, as a sum that is another one for other cells
	tables    map[*html.Node]*tableHints // what each table asks for with attributes: see table
	rows      *rows                      // the table being read, when where its cells end matters
	inRow     inRow                      // the box that gets the room that is left in the row being read
	placed    bool                       // it has a box that is placed on the page
	byRight   bool                       // it has a box that counts from the right side of another box
	off       offPage                    // see offpage.go
	columns   int                        // how many columns the table being read has, or 0 when that is not known
	single    bool                       // that table has one cell in each row and nothing else
	cols      *tableCols                 // column widths for the table being read
	container *containerCtx              // enclosing flex row or grid container
	marks     []mark                     // the pieces of text in the cells around what is being read
	age       pageAge                    // how old the page is that the message is read as: see aged.go
	laid      bool                       // it has a box that cuts off what is in it
	unseen    []*html.Node               // the images that are cut off, when it is read in both ways
	labels    map[*html.Node]*html.Node  // the text of the options that are shown, the same in each reading
	goes      *goings                    // which boxes have something in them that can go to the right, the same
	flow      flow                       // where the next text goes in a box that clips
	since     int                        // where in out the box being read starts
	selfUp    float64                    // the upFactor of the box being read in a row, or below 0 when the row says it
	selfDown  float64                    // the same for alignFactor
	item      *html.Node                 // the box in a row that was read last
	itemHigh  tall                       // and how high that is
	itemDown  float64                    // and how far down in the row it is already: see place.down
	itemMore  float64                    // and how much higher it can be: see squeezed
	itemTurn  float64                    // and how far what is in it goes down when it gets 1px higher
	slid      float64                    // how much further down than they were read rising.goDown puts words
	lifts     bool                       // a box around what is read moves it up or down by how high it is
	tilted    bool                       // moved, and not only by where the row or the box itself puts it up and down
	kept      int                        // what is before it in out is needed again as it is: see again
	sizes     *sizeNotes                 // what side works out more than once
	once      *onceFits                  // the same for the whole reading
	cuts      int                        // how many pieces of text such a box cut off
	placedOff int                        // how many of them are in boxes whose place at the side is known: see ends.go
	late      []cutWord                  // the words outside the shape of an element in a line
	outside   *cutWords                  // the same for all windows
	blank     bool                       // what is being read is not shown, and only takes up room
	sizing    bool                       // see measure
	reread    reread                     // see foot.go
	ordered   bool                       // the same because of a style of one of them
	moved     bool                       // the box being read has them in an order that is not known here
	floated   bool                       // there can be a float beside what is being read
	led       bool                       // the same for one that a line starts after
	pulled    bool                       // a margin below 0 may have pulled what is being read up

	selectRowH   float64 // conservative row height inside an open <select> with explicit height
	selectRows   int     // max visible rows inside an open <select> with explicit height (-1 = unlimited)
	selectIdx    int     // option index inside an open <select>
	added        bool    // the element that is read has something from ::before or ::after
	inNowrapCell bool    // inside a table cell with the nowrap attribute

	// unsure is true when the message has one of the ownTags. How much room it takes up is not
	// known, before it or after it, so in a box that cuts off its text no place is known.
	unsure     bool
	singleView bool // true when there are no @media / alternate views

	// The style of the element being read, and of each one around it, by depth. The place
	// is used again for the next element, because a style is large.
	styles *[maxDepth + 1]*computed
	cache  *styleCache
	pool   *stylePool

	listNum  int // next ordinal for an item in the current list
	listStep int // +1 for normal lists, -1 for reversed <ol>, 0 outside a list
}

// link is an a element with an address that can be shown.
type link struct {
	url   string
	label []byte // the text shown in the link
	image bool   // the link shows an image
}

// readAsks notes what the style attributes and the meta elements of a part ask about, and
// returns the themes that its meta elements allow. barred is true when a browser does not
// use its style attributes: see policy. own is true when the part has one of the ownTags.
func readAsks(doc *html.Node, all *sheet, ask *asks) (dark, light, barred, own bool) {
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.Data == "meta" {
			_, attrs := policy(n)
			barred = barred || attrs
			name, _ := attrOf(n, "name")
			if name = asciiLower(cssTrim(name)); name == "color-scheme" || name == "supported-color-schemes" {
				content, _ := attrOf(n, "content")
				ask.add(decl{p: pScheme, v: strings.ReplaceAll(content, ",", " ")})
				d, l := schemes(strings.ReplaceAll(content, ",", " "))
				dark, light = dark || d, light || l
			}
		}
		own = own || n.Namespace == "" && ownTags[n.Data]
		style, ok := attrOf(n, "style")
		if !ok || !mayAsk(style) {
			continue
		}
		cleaned := stripComments(style)
		all.scanCounters(cleaned)
		for _, d := range all.define(parseDecls(cleaned, nil)) {
			ask.add(d)
		}
	}
	return dark, light, barred, own
}

// policy reads a meta element with a content policy. blocks and attrs are true when a
// browser then uses no style element after it, and no style attribute in the message. Many
// mail apps do not follow it, so the message is read both ways.
func policy(n *html.Node) (blocks, attrs bool) {
	name, _ := attrOf(n, "http-equiv")
	if asciiLower(name) != "content-security-policy" || n.Parent == nil || n.Parent.Data != "head" || n.Parent.Namespace != "" {
		return false, false
	}
	content, _ := attrOf(n, "content")
	for _, one := range strings.Split(asciiLower(content), ",") {
		rules := map[string][]string{}
		for _, s := range strings.Split(one, ";") {
			if f := cssFields(s); len(f) > 0 && rules[f[0]] == nil {
				rules[f[0]] = f // the first one with a name counts
			}
		}
		bars := func(name string) bool {
			for _, name := range [...]string{name, "style-src", "default-src"} {
				if rule := rules[name]; rule != nil {
					return !slices.Contains(rule, "'unsafe-inline'") || slices.ContainsFunc(rule, func(s string) bool {
						return strings.HasPrefix(s, "'nonce-") || strings.HasPrefix(s, "'sha")
					})
				}
			}
			return false
		}
		blocks, attrs = blocks || bars("style-src-elem"), attrs || bars("style-src-attr")
	}
	return blocks, attrs
}

// mayAsk is false for a style attribute that asks nothing, which is nearly every one.
func mayAsk(s string) bool {
	if strings.Contains(s, `\`) || strings.Contains(s, "--") || (strings.Contains(s, "%") && strings.Contains(s, "(")) {
		return true
	}
	s = asciiLower(s)
	if strings.Contains(s, "%") && (strings.Contains(s, "margin") || strings.Contains(s, "padding")) {
		return true
	}
	for _, name := range [...]string{"color-scheme", "inset", "overflow", "contain", "content-visibility",
		"text-transform", "font-variant", "font-stretch", "font-size-adjust", "word-spacing",
		"font-feature", "clip-path", "font-variation", "font-width", "word-break", "line-break", "hyphens", "initial-letter", "inside", "text-wrap-style",
		"text-emphasis", "columns", "column-", "logical-width", "border-inline-end", "border-end", "counter-"} {
		if strings.Contains(s, name) {
			return true
		}
	}
	return hasSide(s) || asksWindow(s)
}

// hasSide is true for a style with left or right in it. The position they go with can stand in a
// style sheet.
func hasSide(s string) bool {
	for _, side := range [...]string{"left", "right"} {
		for at, end := 0, 0; ; at = end {
			i := strings.Index(s[at:], side)
			if i < 0 {
				break
			}
			end = at + i + len(side)
			rest := strings.TrimLeft(s[end:], cssSpaces)
			if (at+i == 0 || s[at+i-1] != '-') && rest != "" && (rest[0] == ':' || rest[0] == '/') {
				return true
			}
		}
	}
	return false
}

// styleBlock is the text of one style element and its media query list, or the address of
// the style sheet that a link element names.
type styleBlock struct {
	css, media string
	link       bool
	title      string // of a style element
	unsure     bool   // the sheet may not be in use
	barred     bool   // a browser does not use it: see policy
}

// titles finds the style sheets that a browser uses of those with a title: the ones with the
// first title. first is the first title in all the parts, and more is true when there is another
// one. odd is true when a sheet with a title may not count for the first one, such as one for
// print, and pick when something else can choose the title, such as a link with a title.
type titles struct {
	first           string
	more, odd, pick bool
}

// note reads the title of an element, which is a style sheet, a link to one or a meta element.
func (t *titles) note(n *html.Node, title string) {
	if n.Data == "meta" {
		name, _ := attrOf(n, "http-equiv")
		t.pick = t.pick || asciiLower(cssTrim(name)) == "default-style"
		return
	}
	if title == "" {
		return
	}
	if t.first == "" {
		t.first = title
	}
	media, _ := attrOf(n, "media")
	kind, _ := attrOf(n, "type")
	media, kind = asciiLower(cssTrim(media)), asciiLower(kind)
	t.more = t.more || title != t.first
	t.pick = t.pick || n.Data == "link"
	t.odd = t.odd || (media != "" && media != "all" && media != "screen") || (kind != "" && kind != "text/css") ||
		n.Namespace != "" || inside(n, "template") || inside(n, "noscript") ||
		// The parser moves some of what is in a table to before it, so this one can be the first.
		(title != t.first && inside(n, "table"))
}

// settle marks the sheets that a browser may leave out because of their title. It needs the
// titles of all the parts, so it comes after the last one is read.
func (t *titles) settle(parts [][]styleBlock) {
	for _, blocks := range parts {
		own := ""
		for i := range blocks {
			b := &blocks[i]
			if b.title == "" {
				continue
			}
			if own == "" {
				own = b.title
			}
			b.unsure = t.pick || (t.more && t.odd) || b.title != own || b.title != t.first
		}
	}
}

// styleBlocks reads every style element and every link to a style sheet in a part, wherever
// it is. A style in another one is read as part of both, so it stops when it has read more
// than left bytes.
func styleBlocks(doc *html.Node, left *int, named *titles) []styleBlock {
	var out []styleBlock
	barred := false
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		link, title := n.Data == "link" && n.Namespace == "", ""
		if link || n.Data == "style" || n.Data == "meta" {
			title, _ = attrOf(n, "title")
			named.note(n, title)
		}
		if n.Data == "meta" {
			blocks, _ := policy(n)
			barred = barred || blocks
		}
		if !link && (n.Data != "style" || (n.Namespace != "" && n.Namespace != "svg")) {
			continue
		}
		if inside(n, "template") {
			continue
		}
		kind, _ := attrOf(n, "type")
		if link {
			kind = cssTrim(kind) // a space around the type of a style element makes it another type
		}
		if kind != "" && asciiLower(kind) != "text/css" {
			continue
		}
		media, _ := attrOf(n, "media")
		if link {
			if b := linked(n); b.link {
				b.media, b.barred = stripComments(media), barred
				out = append(out, b)
			}
			continue
		}
		var css strings.Builder
		for c := range n.Descendants() {
			*left -= len(c.Data) + 1
			if *left < 0 {
				return nil
			}
			if c.Type == html.TextNode && c.Parent == n {
				css.WriteString(c.Data)
			}
		}
		out = append(out, styleBlock{css: stripComments(css.String()), media: stripComments(media), title: title, barred: barred})
		named.odd = named.odd || (title != "" && cssTrim(out[len(out)-1].css) == "") // not a sheet in every browser
	}
	return out
}

// linked returns the style sheet that a link element names. Its link is false when it
// names none. A browser does not use one that is off, or one of a set the reader can choose.
func linked(n *html.Node) (b styleBlock) {
	rel, _ := attrOf(n, "rel")
	for _, word := range cssFields(asciiLower(rel)) {
		b.link = b.link || word == "stylesheet"
		b.unsure = b.unsure || word == "alternate"
	}
	b.css, _ = attrOf(n, "href")
	b.link = b.link && cssTrim(b.css) != ""
	for _, name := range [...]string{"disabled", "title"} {
		_, has := attrOf(n, name)
		b.unsure = b.unsure || has
	}
	return b
}

// inside is true when n is in an HTML element with this tag.
func inside(n *html.Node, tag string) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && p.Data == tag && p.Namespace == "" {
			return true
		}
	}
	return false
}

// visibleText is true when s has a character a person can see.
func visibleText(s string) bool {
	for _, r := range s {
		switch r {
		case zwnj, zwj, textStyle, emojiStyle, brailleFill:
			continue
		}
		if !mongolianStyle(r) && !unicode.IsSpace(r) && !dropQuietly(r) && !dropAndTell(r) {
			return true
		}
	}
	return false
}

// drop leaves n and all in it out of the text, and notes it when that hides text.
func (w *walker) drop(n *html.Node) {
	if w.blank {
		return
	}
	if w.removed {
		return
	}
	if n.Type == html.TextNode {
		w.removed = visibleText(n.Data)
		return
	}
	for c := range n.Descendants() {
		if w.seen != nil && !w.m.pay(1+len(c.Data)/32) {
			return
		}
		if c.Type == html.TextNode && visibleText(c.Data) && !unshown(c, n) {
			w.removed = true
			return
		}
	}
}

// unshown is true when text node c is in a style, a script or the like below root.
func unshown(c, root *html.Node) bool {
	p := c.Parent
	return p != nil && p != root && p.Type == html.ElementNode && p.Namespace == "" && skipTags[p.Data]
}

// beside notes what an element with style c can do to the place of what comes after it.
func (w *walker) beside(c *computed) {
	w.floated = w.floated || c.floats()
	w.led = w.led || (c.own[pFloat] == "left" && !c.zeroSized())
	for _, p := range []prop{pMarginTop, pMarginBottom} {
		if c.own[p] != "" && !w.pulled {
			v, _ := c.px(p, c.room)
			w.pulled = v < -startRoom
		}
	}
}

// matched is what the style sheet and the style attribute say about an element.
type matched struct {
	rules  []matchedRule
	inline []decl
}

type matchedRule struct {
	ruleSel
	loose bool // see matcher.loose
}

// match finds the rules for n. With one view, those that do not apply in it are left out.
func (w *walker) match(n *html.Node) *matched {
	if f := w.seen[n]; f != nil {
		cost := seenCost + len(f.rules) + len(f.inline)
		if w.reread.boxes != nil {
			cost /= againCost
		}
		w.m.steps -= cost
		w.once.matched(f, cost)
		return f
	}
	if w.seen == nil && w.cache != nil && !w.m.spent {
		if sm := w.cache.matches[n]; sm != nil && (len(sm.f.inline) == 0 || sm.below == len(w.sheet.below)) {
			if sm.pays {
				w.m.pay(sm.steps)
			} else {
				w.m.steps -= sm.steps
			}
			return sm.f
		}
	}
	f, left, pays := &matched{}, w.m.steps, false
	w.sheet.each(n, func(list []ruleSel) {
		w.m.steps -= len(list) / 8
		for _, rs := range list {
			w.m.loose = false
			if w.m.spent || (w.seen == nil && w.state[rs.r.cond] == no) {
				continue
			}
			pays = true
			if !w.m.matches(rs.s, n) {
				continue
			}
			f.rules = append(f.rules, matchedRule{rs, w.m.loose})
		}
	})
	if style, ok := attrOf(n, "style"); ok {
		f.inline = w.sheet.define(parseDecls(stripComments(style), nil))
		pays = true
		w.m.pay(w.sheet.settle(f.inline))
		if w.inline != always && n.Data != "html" { // a browser reads the html element before the policy
			r := &rule{decls: f.inline, part: w.part, cond: w.inline}
			r.quirky = slices.ContainsFunc(r.decls, func(d decl) bool { return d.quirk })
			r.moves = slices.ContainsFunc(r.decls, func(d decl) bool { return d.p == pMotion || d.p == pPace })
			f.rules = append(f.rules, matchedRule{ruleSel: ruleSel{r, &selector{spec: prioInline >> 32}}})
			f.inline = nil
		}
	}
	if len(f.rules) == 0 && len(f.inline) == 0 {
		f = emptyMatched
	}
	if !w.m.spent {
		if w.seen != nil {
			w.seen[n] = f
			w.once.matched(f, left-w.m.steps)
		} else if w.cache != nil {
			w.cache.matches[n] = &singleMatch{
				f:     f,
				steps: left - w.m.steps,
				pays:  pays,
				below: len(w.sheet.below),
			}
		}
	}
	return f
}

// style works out the style of n. alts are the other styles its parent may have, and the
// result has the other styles n may have. hide is true when n is not shown in one of them.
func (w *walker) style(n *html.Node, parent *computed, alts []computed) (c computed, own []computed, hide bool) {
	own, hide = w.styleInto(n, parent, alts, &c)
	return c, own, hide
}

func (w *walker) styleInto(n *html.Node, parent *computed, alts []computed, dst *computed) (own []computed, hide bool) {
	f := w.match(n)
	var snap sheetSnap
	var ck contentStyleKey
	hasCK := false
	canCache := len(alts) == 0 && !w.m.spent && w.cache != nil
	if canCache {
		snap = snapOf(w.sheet)
		var e *cachedStyle
		if ck, hasCK = w.contentKey(n, f, parent, snap); hasCK {
			e = w.cache.byContent[ck]
		}
		if e == nil {
			e = w.cache.lookup(n, parent, w.singleView, w.floated, w.pulled, snap)
		}
		if e != nil && w.m.steps >= e.directSteps+e.paySteps+16 {
			w.m.steps -= e.directSteps
			w.m.pay(e.paySteps)
			*dst = w.cache.pool[e.resultID]
			copyStyleTransient(dst, parent, n, e.setsStarts)
			w.floated = w.floated || e.setsFloated
			w.led = w.led || e.setsLed
			w.pulled = w.pulled || e.setsPulled
			return nil, e.hide
		}
	}
	return w.styleSlow(n, parent, alts, dst, f, canCache, hasCK, ck, snap)
}

func (w *walker) styleSlow(n *html.Node, parent *computed, alts []computed, dst *computed, f *matched, canCache, hasCK bool, ck contentStyleKey, snap sheetSnap) (own []computed, hide bool) {
	// p0 is the style as the standard has it. p1 (built lazily when quirks are needed) also has
	// the declarations that are valid only as a quirk: a mail app may read a message the way old
	// pages are read.
	var p0 props
	w.hints(n, &p0)
	quirky := false
	stirs := uint8(0)
	var asks []decl
	var unsure []ruleSel
	// apply and settle pay for what they read.
	apply := func(p *props, rs ruleSel, quirks bool) {
		w.m.steps -= len(rs.r.decls) / 16
		p.apply(rs.r.decls, rulePrio(rs), quirks)
	}
	directSteps, paySteps := 0, 0
	settle := func(p *props, from *computed, track bool) (computed, bool) {
		if old := p[pOldBox].v; old == oldBox || old == oldInline || old == "inherit" {
			if old == "inherit" {
				old = from.own[pOldBox]
			}
			if old != "" && !w.onlyBlocks(n) {
				p[pOldBox].v = oldMixed
			}
		}
		// resolve reads the attributes of n again.
		cost := p.cost(from) + len(n.Attr)/8
		if track {
			paySteps = cost
		}
		if !w.m.pay(cost) {
			return *from, true
		}
		if n.Data == "body" {
			before := w.m.steps
			if !w.m.read(n) {
				return *from, true
			}
			if track {
				paySteps += before - w.m.steps
			}
		}
		c, hidden := resolve(n, p, from, w.floated, w.pulled)
		for _, t := range [...]*trim{c.trim, c.strip} {
			for ; t != nil; t = t.next {
				step := trimCost + 2*len(t.shape) + t.said.work()
				w.m.steps -= step
				if track {
					directSteps += step
				}
			}
		}
		return c, hidden
	}
	var sureRules []ruleSel
	for _, rs := range f.rules {
		state := w.state[rs.r.cond]
		if state == no || !w.m.pay(0) {
			continue
		}
		quirky = quirky || rs.r.quirky
		if rs.r.moves {
			stirs |= w.stirs(rs.r.decls)
			asks = motions(asks, rs.r.decls)
		}
		if rs.r.unsure || rs.loose || state == maybe || rs.r.part != w.part {
			unsure = append(unsure, rs.ruleSel)
			continue
		}
		directSteps += len(rs.r.decls) / 16
		apply(&p0, rs.ruleSel, false)
		sureRules = append(sureRules, rs.ruleSel)
	}
	for _, d := range f.inline {
		quirky = quirky || d.quirk
	}
	stirs |= w.stirs(f.inline)
	runs := w.runs(motions(asks, f.inline))
	quirky = quirky || runs.quirky
	p0.apply(f.inline, prioInline, false)
	several := len(unsure) > 0 || len(alts) > 0 || quirky || runs.moves
	one := !several && !runs.any()
	w.doubt = w.doubt || several
	mixed := parent.mixed
	parent.mixed = mixed || several
	wasFloated, wasPulled := w.floated, w.pulled
	defer func() {
		parent.mixed = mixed
		w.beside(dst)
		dst.mixed, dst.vague = several, dst.vague || several
		dst.stirs, dst.astir = stirs, parent.astir || stirs != 0
		for i := range own {
			w.beside(&own[i])
			own[i].mixed = true
		}
		if canCache && one && !w.m.spent && w.m.steps >= 0 {
			if hasCK {
				w.cache.storeContent(ck, n, parent, dst, hide, directSteps, paySteps)
			} else {
				w.cache.store(n, parent, dst, w.singleView, wasFloated, wasPulled, snap, hide, directSteps, paySteps)
			}
		}
	}()
	if *dst, hide = settle(&p0, parent, one); one || (hide && !w.flow.on) {
		if (hide || parent.netOff.active) && w.singleView && one {
			clips := clipping(dst.own[pOverflowX]) || clipping(dst.own[pOverflowY]) || dst.containsPaint() || dst.trimmed()
			if net, selfHidden, ok := dst.evalNestedPxOffset(n.Data, parent, parent.kids == kidsRow, clips, parent.inClip, w.singleView, several); ok {
				dst.netOff, dst.hideSelfOffset = net, selfHidden
				if !selfHidden {
					dst.off, dst.aside, dst.kept = false, false, false
				}
				hide = false
			} else if parent.hideSelfOffset {
				hide = true
			}
		} else if parent.hideSelfOffset {
			hide = true
		}
		return nil, hide
	}
	maybe, high := newLeeway(dst), attrHeight(n)
	defer func() {
		if *maybe != *newLeeway(dst) {
			dst.widen(maybe)
		}
	}()
	if len(unsure) > maxUnsure || runs.lost {
		maybe.gone, maybe.more = true, unknownPx
		return nil, true
	}
	dst.sway = dst.sway.join(runs.sway)

	var p1 props
	p1Built := false
	other := func(from *computed, quirks bool, with ...ruleSel) (computed, bool) {
		var q props
		if quirks {
			if !p1Built {
				w.hints(n, &p1)
				for _, rs := range sureRules {
					p1.apply(rs.r.decls, rulePrio(rs), true)
				}
				p1.apply(f.inline, prioInline, true)
				p1Built = true
			}
			q = p1
		} else {
			q = p0
		}
		for _, rs := range with {
			apply(&q, rs, quirks)
		}
		return settle(&q, from, false)
	}
	var still computed    // the style of the case being tried without its animations, and what they show on their way
	var stays []*computed // the styles before this one, while the steps an animation can stay at are tried
	try := func(from *computed, quirks bool, with ...ruleSel) bool {
		if w.m.steps -= altCost + 4*len(stays); w.m.steps < 0 {
			w.m.spent = true
			return true
		}
		alt, hidden := other(from, quirks, with...)
		if !w.m.spent {
			maybe.add(n, dst, &alt, high)
		}
		// Where the room of the element matters, its other styles are read for that.
		hide = hide || hidden
		for i, from := range stays {
			hide = hide || still.passes(from, &alt) || i == len(stays)-1 && from.turns(&alt)
		}
		if hide {
			return !w.flow.on
		}
		alt.quirk = quirks
		dst.odd, dst.facing, dst.typeface = dst.odd || alt.odd, dst.facing.or(alt.facing), dst.typeface.or(alt.typeface)
		if alt.block != dst.block || alt.lineSaid != dst.lineSaid {
			dst.block.set = 0
		}
		dst.stand.or(&alt.stand)
		if alt.own[pClear] != dst.own[pClear] {
			dst.own[pClear] = opaqueValue
		}
		if alt.own[pGridAreas] != dst.own[pGridAreas] {
			dst.own[pGridAreas] = opaqueValue
		}
		if stays != nil {
			was := alt
			stays = append(stays, &was)
			still.follow(&alt)
		}
		w.beside(&alt)
		// The box clips at the smaller size of the two, which is that of either one in
		// another window.
		if dst.clipH == infinite {
			dst.clipHBy = alt.clipHBy
		} else if alt.clipH < infinite {
			dst.clipHBy = dst.clipHBy.or(alt.clipHBy)
		}
		if dst.clipW == infinite {
			dst.clipWBy = alt.clipWBy
		} else if alt.clipW < infinite {
			dst.clipWBy = dst.clipWBy.or(alt.clipWBy)
		}
		dst.clipH, dst.clipW, dst.shut = min(dst.clipH, alt.clipH), min(dst.clipW, alt.clipW), max(dst.shut, alt.shut)
		dst.trim, dst.strip, dst.cellGap = dst.trim.or(alt.trim), dst.strip.or(alt.strip), dst.cellGap.or(alt.cellGap)
		same := func(o *computed) bool {
			if a := alt; runs.any() {
				a.alpha, a.behind, a.alphaWebkit, a.behindWebkit = o.alpha, o.behind, o.alphaWebkit, o.behindWebkit
				if !a.sameText(o) {
					return false
				}
				o.fade(&alt)
			} else if !a.sameText(o) {
				return false
			}
			o.sway = o.sway.join(alt.sway)
			return true
		}
		if same(dst) {
			return false
		}
		for i := range own {
			if same(&own[i]) {
				// The one without quirks stands for both: quirks are tried on it below.
				own[i].quirk = own[i].quirk && quirks
				return false
			}
		}
		own = append(own, alt)
		hide = len(own) > maxAlts
		return hide && !w.flow.on
	}
	// A rule that may or may not apply is tried alone, with each other such rule, and with
	// all of them. If the element is hidden in one of those cases, it is hidden here.
	cases := [][]ruleSel{nil}
	if len(unsure) > 1 {
		cases = append(cases, unsure)
	}
	for i := range unsure {
		cases = append(cases, unsure[i:i+1])
	}
	for i := 0; i < len(unsure) && len(unsure) > 2; i++ {
		for j := i + 1; j < len(unsure); j++ {
			cases = append(cases, []ruleSel{unsure[i], unsure[j]})
		}
	}
	from := []*computed{parent}
	for i := range alts {
		from = append(from, &alts[i])
	}
	for at, f := range from {
		for _, quirks := range []bool{false, true} {
			// A style with quirks stays with quirks. One without gets them where a
			// declaration here needs them.
			if quirks != f.quirk && (f.quirk || !quirky) {
				continue
			}
			for i, more := range cases {
				if hide && i > len(unsure)+1 { // pairs
					break
				}
				if (at > 0 || quirks || i > 0) && try(f, quirks, more...) {
					return nil, true
				}
				if !runs.any() {
					continue
				}
				// An animation goes between styles that hold in the same case, from the one
				// that the element has there without it.
				if len(runs.held) > 0 {
					still, _ = other(f, quirks, more...)
				}
				if runs.each(func(at moment, with ...ruleSel) bool {
					switch at {
					case atEnd:
						stays = nil
					case atFirst:
						stays = []*computed{&still}
					}
					return try(f, quirks, slices.Concat(with, more)...)
				}) {
					return nil, true
				}
				stays = nil
			}
		}
	}
	for i := range own {
		own[i].sway = own[i].sway.join(runs.sway)
	}
	if hide {
		own = nil
	}
	return own, hide
}

func (w *walker) element(n *html.Node, parent *computed, alts []computed, depth int) {
	if depth > maxDepth {
		w.m.spent = true
	}
	skip := n.Namespace == "" && skipTags[n.Data]
	if w.sizing {
		if w.m.sizes -= sizeStep; w.m.sizes < 0 {
			return
		}
	}
	if w.m.spent || (skip && !w.flow.on) || !w.m.read(n) || w.reread.of != nil && !w.m.step() {
		return
	}
	_, hidden := attrOf(n, "hidden")
	_, popover := attrOf(n, "popover")
	_, open := attrOf(n, "open")
	if skip || n.Namespace != "" || dropTags[n.Data] || hidden || popover || w.gone[n] || (n.Data == "dialog" && !open) {
		if w.flow.on && !w.gone[n] {
			w.skipped(n, parent, alts, depth)
		}
		if !skip {
			w.drop(n)
			w.floated = true
			w.led = w.led || ((n.Namespace != "" || dropTags[n.Data]) && !tinyImage(n) && !zeroStyleSize(n))
		}
		return
	}
	// The children of a flex box stand beside each other unless it is a column.
	item := parent.kids == kidsRow
	doubt := w.doubt
	w.doubt = false
	c := w.styles[depth]
	if c == nil {
		c = new(computed)
		w.styles[depth] = c
	}
	var hide bool
	led := w.led
	alts, hide = w.styleInto(n, parent, alts, c)
	if w.led != led { // what is in it does not stand after it
		w.led = led
		defer func() { w.led = true }()
	}
	if item && w.flow.on {
		c.slimIn(parent, n.Data)
	}
	w.inRow.give(n, c)
	w.placed, w.byRight = w.placed || c.opens(), w.byRight || c.endsAt() && !c.corner.page
	for i := range alts {
		w.placed, w.byRight = w.placed || alts[i].opens(), w.byRight || alts[i].endsAt() && !alts[i].corner.page
	}
	if !w.flow.page {
		hide = hide || c.unread(n.Data, item, w.flow.on)
	} else {
		c.uncut()
		for i := range alts {
			alts[i].uncut()
		}
	}
	var was *flow // before an element that may take another room than it is given
	collapsed := c.collapsed && ((parent.kids == kidsStack && parent.flex()) || partOf(n.Data, c.own[pDisplay]) == partRow || partOf(n.Data, c.own[pDisplay]) == partRows)
	if w.flow.on && (c.maybe != nil || parent.maybe != nil || collapsed) {
		was = new(flow)
		*was = w.flow
		defer func() {
			if collapsed { // it takes no room, but not every mail app knows that
				w.flow.without(was, false)
			}
			w.flow.may(was, c, parent, n.Data, item)
		}()
	}
	if hide {
		if w.flow.on && c.own[pDisplay] != "none" {
			w.room(n, c, item, open, depth)
		}
		if c.own[pDisplay] != "none" { // what is in it is not looked at
			w.floated, w.pulled = true, true
		}
		w.doubt = w.doubt || doubt
		w.drop(n)
		return
	}
	w.doubt = w.doubt || doubt
	if item || c.boxed(n.Data) {
		c.zoomed(n.Data)
	}
	if !w.blank {
		if z := c.own[pZoom]; z != "" && ratio(z, 1) != 1 {
			c.scaled = true
		}
	}

	if w.flow.on && parent.kids != kidsFlow {
		w.ordered = w.ordered || c.ordered()
		w.moved = w.moved || c.moved() || (c.maybe != nil && c.maybe.moved)
		w.tilted = w.tilted || len(alts) > 0 || c.maybe != nil || c.ordered() || c.own[pMarginTop] == "auto" || c.own[pMarginBottom] == "auto" || c.own[pAlignSelf] == lastBaseline || c.own[pAlignSelf] == opaqueValue
		if self := c.own[pAlignSelf]; item && parent.kids == kidsRow && self != "" && self != "auto" {
			w.selfUp, w.selfDown = upFactor(self), alignFactor(self)
			w.lifts = w.lifts || w.selfDown > 0
		}
		for i := range alts {
			w.moved = w.moved || alts[i].moved()
			w.ordered = w.ordered || alts[i].ordered()
		}
	}
	if c.hideSelfOffset {
		w.removed = true
	}
	w.inside(n, c, alts, item, open, depth)
}

// room lays out an element that is left out: it still takes up room, with all that is in it.
// Nothing of it is written. When that is not known for sure, only its own box counts.
func (w *walker) room(n *html.Node, c *computed, item, open bool, depth int) {
	c.zoomed(n.Data)
	if !item && !c.boxed(n.Data) && c.zoom > 0 { // its lengths count in a line, as they are written
		c.scaled = true
	}
	was, box := *w, *c
	w.out, w.link, w.blank = writer{}, nil, true
	w.inside(n, c, nil, item, open, depth)
	if w.doubt {
		whole := w.flow
		w.flow = was.flow
		w.flow.leave(&box, n.Data, item, w.flow.enter(&box, n.Data, item))
		w.flow.fills(&whole, &was.flow, item || box.sideways(n.Data))
	}
	w.flow.leftOut(&was.flow)
	was.flow, was.m, was.doubt = w.flow, w.m, w.doubt
	*w = was
}

// sizeSteps is the work done in measure in a message, in steps, and sizeStep that for one element.
// When there is no more left, how wide the boxes after that are is not known.
const (
	sizeSteps = maxSteps / 20
	sizeStep  = 10
)

// measure finds out how wide a box is that is as wide as what is in it, when it has no float
// beside it. What is in it is laid out one more time for that, but not once for each box
// around it.
func (w *walker) measure(n *html.Node, c *computed, open bool, depth int) {
	if w.sizing {
		return
	}
	most, ok := w.reread.most[n]
	if ok {
		c.most = most
		return
	}
	if w.m.sizes <= 0 {
		w.sheet.short = true
		return
	}
	was, box, f := *w, *c, &w.flow
	w.out, w.link, w.blank, w.sizing = writer{}, nil, true, true
	f.x, f.line, f.taken, f.floats, f.loose = f.left, 0, beside{}, nil, false
	from := f.left + c.pad(pMarginLeft)
	f.far = from
	box.own[pFloat], box.own[pClear] = "", ""
	if w.cols != nil { // the rows and cells in it are counted when it is laid out for real
		cols := *w.cols
		cols.taken = slices.Clone(cols.taken)
		w.cols = &cols
	}
	w.inside(n, &box, nil, false, open, depth)
	if far := w.flow.far; !w.flow.loose && !w.m.spent && w.m.sizes >= 0 {
		c.most = max(1, (far-from)*wideLetters)
	}
	if w.reread.most != nil && !w.reread.stops() { // else what is in it was not read
		w.reread.most[n] = c.most
	}
	w.sheet.short = w.sheet.short || w.m.sizes < 0
	was.m = w.m
	*w = was
}

// skipped lays out an element that is never read, such as a drawing or a film. Most of
// them take up no room unless a style asks for it: see hints.
func (w *walker) skipped(n *html.Node, parent *computed, alts []computed, depth int) {
	item, doubt := parent.kids == kidsRow, w.doubt
	w.doubt = false
	was := w.flow
	c, _, _ := w.style(n, parent, alts)
	w.styles[depth] = &c // what is in it asks for the box around it
	if w.flow.page {
		c.uncut()
	}
	defer func() {
		if w.flow.leftOut(&was); w.flow.on {
			w.flow.may(&was, &c, parent, n.Data, item)
		}
	}()
	// picture reads the attributes of n again.
	var drawn *height
	picture := false
	if c.own[pDisplay] != "none" && w.m.read(n) {
		if drawn, picture = w.flow.picture(n, &c, parent); picture {
			c.zoomed(n.Data)
		}
	}
	switch {
	case c.own[pDisplay] == "none", picture && c.own[pDisplay] == "contents":
	case picture:
		from := w.flow
		w.flow.image(n, &c, item, true, drawn)
		if w.flow.on && c.stirs&stirsAfter != 0 && !c.outOfFlow() {
			w.flow.astray(&from, item, item || c.sideways(n.Data) || !c.boxed(n.Data), c.stirs&stirsBack != 0)
		}
	case n.Data == "template", c.own[pContentVisibility] == "hidden": // what is in it takes up no room
		w.flow.leave(&c, n.Data, item, w.flow.enter(&c, n.Data, item))
	default:
		w.room(n, &c, item, true, depth)
		w.pulled = true
	}
	w.doubt = w.doubt || doubt
}

// selectOption holds metadata and text for one <option> inside a <select>.
type selectOption struct {
	node     *html.Node
	selected bool
	disabled bool
	label    string
	text     string
}

func (o selectOption) effectiveLabel() string {
	if o.label != "" {
		return o.label
	}
	return o.text
}

// collectSelectOptions gathers all <option> elements inside a <select> in document order,
// respecting disabled <optgroup> ancestors and skipping unrendered tags.
func collectSelectOptions(root *html.Node) []selectOption {
	var opts []selectOption
	var walk func(n *html.Node, grpDisabled bool)
	walk = func(n *html.Node, grpDisabled bool) {
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type != html.ElementNode || ch.Namespace != "" || skipTags[ch.Data] {
				continue
			}
			switch ch.Data {
			case "optgroup":
				_, dis := attrOf(ch, "disabled")
				walk(ch, grpDisabled || dis)
			case "option":
				_, sel := attrOf(ch, "selected")
				_, dis := attrOf(ch, "disabled")
				lbl, _ := attrOf(ch, "label")
				var b strings.Builder
				for d := range ch.Descendants() {
					if d.Type == html.TextNode && !unshown(d, ch) {
						b.WriteString(d.Data)
					}
				}
				opts = append(opts, selectOption{
					node:     ch,
					selected: sel,
					disabled: grpDisabled || dis,
					label:    lbl,
					text:     b.String(),
				})
			}
		}
	}
	walk(root, false)
	return opts
}

// selectLabelWidth estimates the intrinsic content width of a <select> from all option labels.
func selectLabelWidth(opts []selectOption, c *computed) float64 {
	const arrowRoom = 24.0
	var maxW float64
	font := c.font
	if font <= 0 {
		font = 16
	}
	for _, o := range opts {
		s := strings.Join(strings.Fields(o.effectiveLabel()), " ")
		if s == "" {
			continue
		}
		var w float64
		for _, r := range s {
			w += runeWidth(r)*font + max(0, c.spacing)
		}
		if w > maxW {
			maxW = w
		}
	}
	if len(opts) > 0 {
		maxW += arrowRoom
	}
	return maxW
}

// insideSelect handles closed and open <select> elements. Closed selects emit only the
// selected option (last selected, else first non-disabled, else first) and set removed
// when another option with visible text is omitted.
func (w *walker) insideSelect(n *html.Node, c *computed, alts []computed, item bool, depth int) {
	_, multiple := attrOf(n, "multiple")
	size := 1
	if sv, ok := attrOf(n, "size"); ok {
		if v, err := strconv.Atoi(cssTrim(sv)); err == nil && v > 0 {
			size = v
		}
	}
	isOpen := multiple || size > 1
	opts := collectSelectOptions(n)
	var f fieldSize
	if w.flow.on {
		if c.auto(pHeight) {
			w.flow.bottomUnsure = true
		}
		f = w.field(n, c, alts)
		c.setField(f)
		if f.unsureW && !item {
			defer func() { w.flow.grow(unknownMore, nil) }()
		}
		if f.unsureH {
			defer func() { w.flow.yBy = w.flow.yBy.plus(unknownMore) }()
		}
	}

	if isOpen {
		outerRowH, outerRows, outerIdx := w.selectRowH, w.selectRows, w.selectIdx
		defer func() {
			w.selectRowH, w.selectRows, w.selectIdx = outerRowH, outerRows, outerIdx
		}()
		if c.maxH < infinite {
			rowH := c.font * normalLine
			doubt := w.doubt
			for _, o := range opts {
				oc, _, _ := w.style(o.node, c, alts)
				rowH = max(rowH, oc.font*normalLine)
			}
			w.doubt = doubt
			avail := c.maxH - c.pad(pPadTop) - c.pad(pPadBottom)
			rows := 0
			if avail > tinyPx && rowH > 0 {
				rows = max(1, int(math.Floor(avail/rowH)))
			}
			w.selectRowH, w.selectRows, w.selectIdx = rowH, rows, 0
			c.clipH = min(c.clipH, c.maxH)
		} else {
			w.selectRowH, w.selectRows, w.selectIdx = 0, -1, 0
		}
		if w.reread.starts(n, c, item, &w.flow) && !w.blank && !w.sizing {
			w.again(n, c, alts, item, false, depth)
			return
		}
		w.hangIn(n, c, depth)
		ba := w.boxAgain(n, c, alts, item)
		defer ba.end(w)
		from := len(w.marks)
		at := w.flow.enter(c, n.Data, item)
		w.out.space()
		for ch := n.FirstChild; ch != nil && !w.m.spent && !w.reread.stops(); ch = ch.NextSibling {
			switch ch.Type {
			case html.TextNode:
				w.text(ch, c, alts)
			case html.ElementNode:
				w.element(ch, c, alts, depth+1)
			}
		}
		w.flow.fieldEnds(c, f, at.x)
		if c.auto(pHeight) { // the other rows of it are there after scrolling
			c.maxH = min(c.maxH, c.minH)
		}
		w.size(n, c, item, at)
		w.flow.leave(c, n.Data, item, at)
		w.lineEnds(from)
		w.out.space()
		return
	}

	// Closed <select>: pick the single shown option.
	shownIdx := -1
	for i, o := range opts {
		if o.selected {
			shownIdx = i
		}
	}
	if shownIdx < 0 {
		for i, o := range opts {
			if !o.disabled {
				shownIdx = i
				break
			}
		}
	}
	if shownIdx < 0 && len(opts) > 0 {
		shownIdx = 0
	}

	from := len(w.marks)
	at := w.flow.enter(c, n.Data, item)
	w.out.space()
	if shownIdx >= 0 {
		shown := opts[shownIdx]
		if text := shown.effectiveLabel(); text != "" {
			doubt := w.doubt
			oc, oAlts, oHide := w.style(shown.node, c, alts)
			w.doubt = doubt
			style := &oc
			if oHide && oc.own[pDisplay] == "none" {
				style = c
				oAlts = alts
			}
			label := w.labels[shown.node]
			if label == nil {
				label = &html.Node{Type: html.TextNode, Data: text}
				w.labels[shown.node] = label
			}
			w.text(label, style, oAlts)
		}
	}
	if !w.blank {
		for i, o := range opts {
			if i != shownIdx && visibleText(o.effectiveLabel()) {
				w.removed = true
				break
			}
		}
	}
	w.flow.fieldEnds(c, f, at.x)
	if c.auto(pHeight) { // it does not read the height of a line that a style gives
		c.maxH = min(c.maxH, c.minH)
	}
	w.size(n, c, item, at)
	w.flow.leave(c, n.Data, item, at)
	w.lineEnds(from)
	w.out.space()
}

// noWrapAfter says that what comes after a field in a cell with the nowrap attribute can be on
// the same line, past the end of the cell.
func (w *walker) noWrapAfter() {
	if f := &w.flow; f.x > f.from()+f.space()/2 {
		f.xBy, f.leftBy, f.loose = f.xBy.plus(unknownMore), f.leftBy.plus(unknownMore), true
	}
}

// formControl reports whether tag is a replaced HTML form widget.
func formControl(tag string) bool {
	return tag == "input" || tag == "textarea" || tag == "select" || tag == "button"
}

// fieldSize is how big a browser draws a form field that has no size of its own. The browsers
// do not agree, so without the padding and the border that a style gives it, it is slim to wide
// from side to side, and low to high. unsureW and unsureH are for one that can be any size.
type fieldSize struct {
	slim, wide, low, high float64
	sideEdge, edge        float64 // the most that a browser adds to a size that a style gives it
	unsureW, unsureH      bool
	framed                bool // that size holds the padding and the border
}

const (
	fieldFont = "13.333px" // the size of the letters in a field, whatever the ones around it have
	fieldLow  = 13         // no browser draws a line of such letters lower than this
)

// fieldEdge is the most that the padding and the border of a browser add to a field, for the
// padding at two sides of it and what the browser has for that. A style can take the place of
// the one, the other or both.
func (c *computed) fieldEdge(from, to prop, pad float64) float64 {
	line := func(p prop) bool { return c.own[lineProps[p][0]] != "" || c.own[lineProps[p][1]] != "" }
	pads, lines := c.own[from] != "" && c.own[to] != "", line(from) && line(to)
	switch {
	case pads && lines:
		return 1
	case pads:
		return 4
	case lines:
		return pad
	}
	return 4 + pad
}

// framesOwn reports whether a style says something of the padding or the border above or below c.
func (c *computed) framesOwn() bool {
	for _, p := range []prop{pPadTop, pPadBottom} {
		if c.own[p] != "" || c.own[lineProps[p][0]] != "" || c.own[lineProps[p][1]] != "" {
			return true
		}
	}
	return false
}

// field is the size of the form field n with the style c.
func (w *walker) field(n *html.Node, c *computed, alts []computed) (f fieldSize) {
	font, none := c.font, c.own[pAppearance] == "none"
	odd := func(auto prop, all ...prop) (odd bool) {
		if ap := c.own[pAppearance]; ap == opaqueValue || (ap != "" && !none && c.auto(auto)) {
			return true
		}
		for _, p := range all {
			odd = odd || c.opaque(p)
		}
		return odd || c.fontUnknown || c.vertical
	}
	f.unsureH = odd(pHeight, pHeight, pMinHeight, pMaxHeight, pPadTop, pPadBottom)
	f.unsureW = odd(pWidth, pWidth, pMinWidth, pMaxWidth, pPadLeft, pPadRight)
	for _, p := range []prop{pHeight, pMinHeight, pMaxHeight, pPadTop, pPadBottom} {
		f.unsureH = f.unsureH || strings.Contains(c.own[p], "%")
	}
	number := func(name string, def int) int {
		v, _ := attrOf(n, name)
		v = strings.TrimPrefix(cssTrim(v), "+") // a browser reads the digits it starts with
		if i, err := strconv.Atoi(v[:len(v)-len(strings.TrimLeft(v, "0123456789"))]); err == nil && i > 0 {
			return min(i, 1000)
		}
		return def
	}

	// The letters are as big as the browser or a style says, and in the font of the browser
	// when a style names no other one.
	lineLow, lineHigh, least, most := min(fieldLow, font), 1.28*font, 0.5*font, 0.7*font
	if c.faced {
		lineLow, lineHigh, least, most = min(lineLow, 0.85*font), 1.6*font, 0.3*font, 0.8*font
	}
	low, high := lineLow, lineHigh
	if c.lineSaid { // a list and a menu do not read it
		low, high = min(low, c.lineHeight()), max(high, c.lineHeight())
	}
	f.edge, f.sideEdge = c.fieldEdge(pPadTop, pPadBottom, max(4, 0.6*font-4)), c.fieldEdge(pPadLeft, pPadRight, max(12, 1.1*font))
	edge := 0.0
	if !none && !c.framesOwn() { // no style takes the edges of the browser away
		edge = min(4, font)
	}
	letters := func(slim, wide float64) {
		f.slim, f.wide = slim*least, wide*(most+max(0, c.spacing))+f.sideEdge
	}

	switch n.Data {
	case "input":
		typ, _ := attrOf(n, "type")
		switch strings.ToLower(cssTrim(typ)) {
		case "checkbox", "radio":
			f.slim, f.wide, f.low, f.high, f.edge, f.sideEdge, f.framed = 12, 14, 12, 14, 0, 0, true
			if none {
				f.slim, f.low = 0, 0
			}
		case "color":
			f.slim, f.wide, f.low, f.high, f.framed = 44, 64, 14, 34, true
		case "range":
			f.slim, f.wide, f.low, f.high, f.edge, f.sideEdge = min(129, 12*font), max(129, 12*font), 12, max(20, 1.3*font)+8, 0, 0
			if _, turned := attrOf(n, "orient"); turned {
				f.unsureW, f.unsureH = true, true
			}
		case "file": // with words in the language of the browser
			f.slim, f.wide = 10*font, 20.5*font+20+40*max(0, c.spacing)
			if c.faced {
				f.wide += 6 * font
			}
			f.low, f.high, f.edge, f.sideEdge = low+edge, max(high+f.edge, 16), 0, 0
		case "image": // it is as big as the picture
			_, tall := c.size(pHeight)
			_, broad := c.size(pWidth)
			line := c.own[pDisplay] == "inline"
			f.unsureH, f.edge, f.sideEdge = f.unsureH || !tall || line, 0, 0
			if !broad { // the words in it, when it does not load
				f.wide = 100
			}
		case "submit", "button", "reset":
			val, said := attrOf(n, "value")
			if val == "" && (said || strings.EqualFold(cssTrim(typ), "button")) {
				f.wide = f.sideEdge
			} else {
				if val == "" {
					val = "Submit Query"
				}
				long := 0.0
				for _, line := range strings.Split(val, "\n") {
					w := 0.0
					for _, r := range line {
						w += runeWidth(r) * font
					}
					long = max(long, w)
				}
				f.slim, f.wide = 0.8*long, 1.3*long+float64(len(val))*max(0, c.spacing)+f.sideEdge
				if own, _ := attrOf(n, "value"); own == "" { // no word, or one in the language of the browser
					f.slim = 0
				}
			}
			lines := float64(1 + strings.Count(val, "\n"))
			f.low, f.high, f.framed = low+edge, max(lines*high+f.edge, 16), true
			if !c.auto(pWidth) && c.space != spaceNormal { // its words can stand below each other
				f.unsureH = true
			}
		case "date", "time", "month", "week": // the number of letters says nothing
			letters(5, 20)
			f.low, f.high = low+edge, high+f.edge+4
		case "datetime-local":
			letters(15, 28)
			f.low, f.high = low+edge, high+f.edge+4
		case "number": // not every browser reads size
			least := min(20, number("size", 20))
			if _, ends := attrOf(n, "max"); ends { // it can be as wide as its longest number
				least = 1
			}
			letters(float64(least), float64(max(20, number("size", 20))))
			f.low, f.high = low+edge, high+f.edge
		default:
			letters(float64(number("size", 20)), float64(number("size", 20)))
			f.low, f.high, f.framed = low+edge, high+f.edge, strings.EqualFold(cssTrim(typ), "search")
		}
	case "textarea":
		rows := float64(number("rows", 2))
		letters(float64(number("cols", 20)), float64(number("cols", 20)))
		f.wide += 20 // a place to scroll
		f.low, f.high = rows*low+edge, rows*high+f.edge
	case "select":
		_, multiple := attrOf(n, "multiple")
		_, sized := attrOf(n, "size")
		rows := number("size", 1)
		if !sized && multiple {
			rows = 4
		}
		opts := collectSelectOptions(n)
		long := selectLabelWidth(opts, c)
		f.edge, f.framed = min(f.edge, 6), true
		if !multiple && rows == 1 {
			if f.slim, f.wide = 0.8*long+14, 1.3*long+0.4*font+24+f.sideEdge; none {
				f.slim = 0.8 * long
			}
			f.low, f.high = lineLow+edge/2, lineHigh+f.edge
			break
		}
		line, big := lineHigh+4, font
		doubt := w.doubt
		for _, o := range opts { // a row is as high as the highest of them
			oc, _, _ := w.style(o.node, c, alts)
			if line, big = max(line, 1.28*oc.font+4), max(big, oc.font); oc.fontUnknown || oc.pad(pPadTop)+oc.pad(pPadBottom) > 0 ||
				!oc.auto(pHeight) || !oc.auto(pMinHeight) {
				f.unsureH = true
			}
			f.unsureW = f.unsureW || oc.fontUnknown || oc.pad(pPadLeft)+oc.pad(pPadRight) > 0
		}
		w.doubt = doubt
		f.slim, f.wide = 0.8*long, 1.3*long*big/max(font, 1)+24+f.sideEdge
		f.low, f.high = float64(rows)*lineLow, float64(rows)*line+f.edge
	case "button": // it is as big as what is in it, with its edges
		f.wide, f.high, f.framed = f.sideEdge, f.edge, true
		for k := n.FirstChild; k != nil && c.lineSaid; k = k.NextSibling {
			if k.Type == html.ElementNode && k.Data != "br" { // it can have lower lines than the button
				f.high += c.lineHeight()
				break
			}
		}
	}
	if c.containsSize() || c.own[pShape] != "" || c.own[pContentVisibility] != "" || c.oddly() || c.vertical ||
		c.opaque(pHeight) || c.opaque(pMaxHeight) ||
		strings.Contains(c.own[pHeight], "%") || strings.Contains(c.own[pMaxHeight], "%") {
		f.low = 0 // it can be lower than its line
	}
	if c.containsSize() || c.own[pShape] != "" || c.oddly() || c.vertical || c.opaque(pWidth) || c.opaque(pMaxWidth) {
		f.slim = 0
	}
	return f
}

// setField gives the box c of a form field the height f says. What comes after the field and
// what holds it then count with each height it can have.
func (c *computed) setField(f fieldSize) {
	pads := c.pad(pPadTop) + c.pad(pPadBottom)
	was, by := max(c.minH, pads), rate{}
	if _, set := c.size(pHeight); set {
		if by.hi = f.edge; c.own[pBoxSizing] == "border-box" || (f.framed && c.own[pBoxSizing] == "") {
			by.hi = max(0, pads+by.hi-c.minH) // the edges are in it when there is room for them
		}
	} else {
		c.minH = max(c.minH, min(f.low+pads, c.maxH))
		by.hi = min(f.high+pads, c.maxH+f.edge) - max(c.minH, pads)
		if c.own[pMinHeight] != "" {
			by.hi = max(by.hi, was+f.edge-max(c.minH, pads))
		}
	}
	if f.framed {
		by.lo = -pads
	}
	c.heightBy = c.heightBy.or(rates{2: {min(0, by.lo), max(0, by.hi)}})
	if f.unsureH {
		c.heightBy = c.heightBy.or(unknownMore)
	}
	if f.unsureW {
		c.wideBy = c.wideBy.or(unknownMore)
	}
}

// fieldEnds makes the line in the form field c, which starts at x, as wide as size says, and
// what comes after it can stand at each place where the field can end.
func (f *flow) fieldEnds(c *computed, size fieldSize, x float64) {
	if !f.on {
		return
	}
	pads, by := c.pad(pPadLeft)+c.pad(pPadRight), rate{}
	if c.auto(pWidth) {
		slim, wide := size.slim, size.wide
		if most, st := c.px(pMaxWidth, c.room); st == lenKnown {
			slim, wide = min(slim, max(0, most)), min(wide, max(0, most)+size.sideEdge)
		}
		f.far = max(f.far, x+c.pad(pPadLeft)+slim)
		if by.hi = max(0, wide-slim); c.own[pMinWidth] != "" {
			by.hi = max(by.hi, size.sideEdge)
		}
	} else if by.hi = size.sideEdge; c.own[pBoxSizing] == "border-box" || (size.framed && c.own[pBoxSizing] == "") {
		by.hi = 0
	}
	if size.framed {
		by.lo = -pads
	}
	f.xBy = f.xBy.plus(rates{2: by})
	if size.unsureW {
		f.xBy = f.xBy.plus(unknownMore)
	}
}

// inside reads an element whose style is known, and what is in it. item is true when it
// stands beside the others in a flex box, and open when it has the open attribute.
func (w *walker) inside(n *html.Node, c *computed, alts []computed, item, open bool, depth int) {
	if w.flow.on && c.stirs&stirsAfter != 0 && !c.outOfFlow() {
		was := w.flow
		defer func() {
			w.flow.astray(&was, item, item || c.sideways(n.Data) || !c.boxed(n.Data), c.stirs&stirsBack != 0)
		}()
	}
	if w.flow.on && c.leaned && !w.blank && !w.sizing {
		w.removed = true // a font of the message can have letters of any size
	}
	if w.flow.rowBelow != partNone && !item && !c.floats() && !c.outOfFlow() {
		if part := partOf(n.Data, c.own[pDisplay]); part == partNone || part == partTable || part == partCaption {
			w.flow.rowsEnd()
		}
	}
	switch n.Data {
	case "br":
		w.out.br()
		if w.flow.on {
			h, _, by := c.line(c.fonts())
			w.flow.br(c, h, by, c.lineSrc)
			w.lineEnds(-1)
			if side := c.clears(); side != "" {
				w.flow.clear(side)
			}
		}
		return
	case "wbr":
		if w.flow.on {
			w.flow.gap, w.flow.lead = true, 0
		}
		return
	case "img":
		if c.own[pDisplay] == "contents" { // an image without a box is not shown and takes no room
			return
		}
		if w.flow.on {
			width, _ := attrOf(n, "width")
			height, _ := attrOf(n, "height")
			w.m.pay((len(width) + len(height)) / 8)
		}
		seen := (!w.flow.on || w.flow.image(n, c, item, w.blank, nil)) && !w.unplaced(c)
		if _, off := w.off[n]; off {
			seen = false
		} else if !seen && w.flow.page {
			w.off[n] = nil
		}
		if !seen && (w.age != newAge || w.out.keeps) && !w.blank && !w.sizing {
			w.unseen = append(w.unseen, n)
		}
		if w.link != nil && !tinyImage(n) && seen {
			w.link.image = true
		}
		if !seen {
			w.cuts++
		}
		return
	}
	if n.Data == "select" {
		if w.flow.on && w.inNowrapCell && !item {
			defer w.noWrapAfter()
		}
		w.insideSelect(n, c, alts, item, depth)
		return
	}
	if w.flow.on && w.inNowrapCell && !item && formControl(n.Data) {
		defer w.noWrapAfter()
	}
	var field fieldSize
	if w.flow.on && formControl(n.Data) {
		field = w.field(n, c, alts)
		c.setField(field)
		if n.Data == "input" {
			at := w.flow.enter(c, n.Data, item)
			w.flow.fieldEnds(c, field, at.x)
			w.size(n, c, item, at)
			w.flow.leave(c, n.Data, item, at)
			if field.unsureW && !item {
				w.flow.grow(unknownMore, nil)
			}
			if field.unsureH {
				w.flow.yBy = w.flow.yBy.plus(unknownMore)
			}
			return
		}
		if n.Data == "textarea" && c.auto(pHeight) && c.own[pOdd] == "" && !c.mixed { // its words do not make it higher, it scrolls
			c.maxH = min(c.maxH, c.minH)
		}
	}
	if n.Data == "option" && w.selectRows >= 0 {
		idx := w.selectIdx
		w.selectIdx++
		if idx >= w.selectRows {
			w.drop(n)
			return
		}
		if w.selectRowH > c.lineHeight() {
			c.linePx, c.lineTimes, c.lineSaid = w.selectRowH, 0, true
		}
		c.minH = max(c.minH, w.selectRowH)
	}
	if w.flow.on && (n.Data == "ruby" || n.Data == "rt" || n.Data == "rtc" || n.Data == "rb") {
		w.flow.bottomUnsure = true
	}
	if w.reread.starts(n, c, item, &w.flow) && !w.blank && !w.sizing {
		w.again(n, c, alts, item, open, depth)
		return
	}
	w.hangIn(n, c, depth)
	ba := w.boxAgain(n, c, alts, item)
	defer ba.end(w)
	if led := w.led; c.outOfFlow() {
		w.led = false
		defer func() { w.led = led }()
	}
	c.most = 0
	if w.flow.on && !item && w.flow.crowded(c, n.Data) {
		w.measure(n, c, open, depth)
	}
	part := partOf(n.Data, c.own[pDisplay])
	outerCols := w.cols
	if part == partTable || part == partCell {
		defer func() { w.cols = outerCols }()
	}
	if w.flow.on && part == partTable {
		if w.flow.inCell && strings.Contains(c.own[pHeight], "%") {
			c.heightBy = c.heightBy.or(unknownMore)
		}
		_, st := c.px(pWidth, c.room)
		w.cols = w.solveColumns(n, c, c.wide, st == lenKnown)
	}
	if w.flow.on && w.cols != nil && (part == partRow || part == partRows || part == partCaption) && !item && !c.floats() && !c.outOfFlow() {
		w.flow.clear("both") // a browser puts a cell around what floats between the rows
	}
	if w.flow.on && part == partRow && w.cols != nil {
		w.cols.colAt = 0
		for i := range w.cols.taken {
			w.cols.taken[i] = max(0, w.cols.taken[i]-1)
		}
		if w.cols.rowSpace != (tall{}) && !c.floats() && !c.outOfFlow() {
			w.flow.roomFor(w.cols.rowSpace)
			w.cols.rowCount++
			w.cols.odd = false
		}
	}
	if w.flow.on && w.cols != nil && !w.cols.odd && w.oddRow(n, c, part, depth) {
		w.flow.roomFor(w.cols.rowSpace)
		w.cols.rowCount++
		w.cols.odd = true
	}
	if w.flow.on && (part == partRow || part == partCell) && !item && !c.floats() && !c.outOfFlow() && w.ownTable(n, part, depth) {
		w.flow.looseRow(w.roundTable(n, depth), part)
	}
	if w.flow.on && part == partCell {
		of, _ := attrOf(n, "width")
		of, _ = dimension(of)
		px, known := c.size(pWidth)
		c.noWidth = (!known || px <= 0) && !strings.Contains(c.own[pWidth], "%") ||
			of == c.own[pWidth] && strings.Trim(of, "0.%") == "" // browsers take no notice of it
		c.enterCell(w, n)
		if w.flow.cut.bottom < infinite {
			w.cellShare(n, c, depth)
		}
	}
	outerNowrapCell := w.inNowrapCell
	if part == partCell {
		_, nw := attrOf(n, "nowrap")
		w.inNowrapCell = w.inNowrapCell || nw
		defer func() { w.inNowrapCell = outerNowrapCell }()
	}
	if first, _, _ := strings.Cut(c.own[pDisplay], " "); (first == "table" || first == "inline-table") &&
		c.hard(pOverflowX) && c.auto(pWidth) && w.emptyTable(n, c, alts) {
		if minW, st := c.px(pMinWidth, c.room); st == lenNone || (st == lenKnown && minW == 0) {
			c.clipW = c.pad(pPadLeft) + c.pad(pPadRight)
		}
	}
	if w.container != nil && (w.flow.on || c.hard(pOverflowX)) {
		w.deriveItemWidth(n, c)
	}
	w.side(n, c, depth)
	if part == partCell {
		c.leastW, c.leastIn = w.leastWide(n, c, depth), w.cellLeast(n, c, depth)
	} else if item && w.flow.on && depth > 0 && w.styles[depth-1].kids == kidsRow && !w.styles[depth-1].flexWraps() {
		row := w.styles[depth-1]
		if px, there := w.needs(n, row, row.wide); there {
			c.leastW = px - c.pad(pMarginLeft) - c.pad(pMarginRight)
		}
		c.wordsW = w.itemWords(n, c, depth)
	} else if w.flow.on && depth > 0 && w.styles[depth-1].manyColumns() {
		w.inGrid(n, c, depth)
	}
	if w.flow.on && depth > 0 && w.styles[depth-1].grid() {
		w.inRows(n, c, depth)
	}
	if depth > 0 {
		w.held(c, depth)
	}
	c.rowsMost = w.rowsThere(n, c)
	if rows := c.rows(); len(rows) >= 32 && len(rows) <= longTracks {
		w.m.pay(len(rows) / 32) // for reading them
	}
	marked := false
	if c.stuck, c.unsureMost = false, false; w.flow.on && !item && (c.onOneLine || w.flow.one) && !c.outOfFlow() && !c.floats() &&
		(part == partTable || layoutOf(n.Data, c.own[pDisplay]) == layoutBox) {
		c.stuck, marked = w.staysOn(n, c, depth)
		if strings.Contains(c.own[pMaxWidth], "%") {
			sure, _ := w.roomSure(n, depth, 0)
			c.unsureMost = !sure
		}
	}
	if part == partTable {
		c.lineW = w.tableWide(n, c, depth)
		c.keepsLine = item || w.flow.one || c.stuck || depth > 0 && w.styles[depth-1].nowrap
	} else {
		c.lineW = w.lineWide(n, c, item, depth)
	}
	c.rightW, c.rightLess, c.rightShare = w.rightWide(n, c, item, depth)
	w.snugly(n, c, item, depth)
	w.endly(n, c, item, depth)
	c.lineLast = depth > 0 && w.flow.on && !item && c.own[pDisplay] == "" && c.partOfLine(n.Data) && c.pad(pMarginRight) >= 0 && w.ends(n, w.styles[depth-1])
	if !marked {
		w.shrinkInline(n, c, item, depth)
	}
	w.lengthens(n, c, item, depth)
	if item && depth > 0 {
		c.tooWide = w.over(n.Parent, w.styles[depth-1], n, depth-1)
	}
	outerContainer := w.container
	defer func() { w.container = outerContainer }()
	if w.flow.on && part == partTable && c.own[pMaxWidth] != "" && !c.outOfFlow() {
		if vw, ok := c.size(pWidth); ok {
			if vm, stm := c.px(pMaxWidth, c.room); stm == lenKnown && vw > vm && w.flow.cut.right < infinite {
				// Browsers disagree about table{max-width}; evaluate against the wider width too.
				c.wide = max(c.wide, vw-c.pad(pPadLeft)-c.pad(pPadRight))
				if w.cols != nil {
					w.cols.wider = true
				}
			}
		}
	}
	if n.Data == "li" {
		if v, ok := attrOf(n, "value"); ok {
			if num, err := parseListInt(v); err == nil {
				c.listNum = num
				if w.listStep != 0 {
					w.listNum = num + w.listStep
				}
			} else if w.listStep != 0 {
				c.listNum = w.listNum
				w.listNum += w.listStep
			}
		} else if w.listStep != 0 {
			c.listNum = w.listNum
			w.listNum += w.listStep
		} else {
			c.listNum = 1
		}
	} else if c.isListItem(n.Data) {
		if w.listStep != 0 {
			c.listNum = w.listNum
			w.listNum += w.listStep
		} else {
			c.listNum = 1
		}
	}
	if n.Data == "ol" || n.Data == "ul" || n.Data == "menu" || n.Data == "dir" {
		oldNum, oldStep := w.listNum, w.listStep
		defer func() { w.listNum, w.listStep = oldNum, oldStep }()
		if n.Data == "ol" {
			w.listStep = 1
			if _, rev := attrOf(n, "reversed"); rev {
				w.listStep = -1
			}
			if v, ok := attrOf(n, "start"); ok {
				if num, err := parseListInt(v); err == nil {
					w.listNum = num
				} else if w.listStep == -1 {
					w.listNum = countListItems(n)
				} else {
					w.listNum = 1
				}
			} else if w.listStep == -1 {
				w.listNum = countListItems(n)
			} else {
				w.listNum = 1
			}
		} else {
			w.listNum, w.listStep = 1, 1
		}
	}
	c.lined = w.sheet.lines[n] && !w.unsure && !w.flow.page
	marks := len(w.marks)
	w.flow.shut = w.reread.shut
	at := w.flow.enter(c, n.Data, item)
	w.laid = w.laid || w.flow.on
	w.flow.lines.aged = w.flow.lines.aged || w.flow.lines.old && n.Data == "table"
	if late := w.flow.late; w.flow.on {
		// A line that ends where this box starts is looked at before the box is read.
		if w.lineEnds(-1); w.flow.late && !late {
			at.before.late = true
		}
	}
	if w.flow.col.many > 0 && at.before.col.many == 0 && !w.blank && !w.sizing {
		w.removed = true // where each line in the columns ends up is not worked out: see asOneColumn
	}
	if c.strip != nil {
		w.strip(n, c, &at.before, depth)
	} else if !at.boxed {
		w.flow.inPlace(c, n.Data)
	}
	if c.kids == kidsRow || c.grid() {
		w.container = newContainerCtx(n, c)
	} else {
		w.container = nil
	}
	if w.flow.on && w.cols == nil && part == partTable {
		_, st := c.px(pWidth, c.room)
		w.cols = w.solveColumns(n, c, c.wide, st == lenKnown)
	}
	if w.flow.on && part == partCell && !c.floats() && !c.outOfFlow() {
		w.flow.inCell = true
	}
	if w.flow.on && at.boxed {
		w.flow.pairs = w.flow.lines.old && c.joinsPictures(part)
	}
	if !at.before.on {
		w.flow.root, w.flow.guess = n, w.flow.guess || c.lined && w.floated
		w.flow.hazy = w.flow.guess
	}
	inRow := w.inRow
	_, hasShare := inRow.lookup(n)
	c.unshared = item && inRow.n == nil && !hasShare
	switch {
	case !w.flow.on || (inRow.n != n && !hasShare):
	case inRow.n == n && inRow.unsure:
		w.flow.cut.right = -infinite
	default:
		w.flow.snug, w.flow.guess, w.flow.hazy = true, at.before.guess, at.before.hazy
		if hasShare {
			w.flow.guess, w.flow.hazy = false, false
		}
	}
	var beforeBox, afterBox addedBox
	w.added = false
	if w.flow.on && (w.sheet.hasAdded || w.sheet.longMarks) {
		beforeBox, afterBox = w.addedBoxes(n, c)
	}
	c.begun = beforeBox != (addedBox{})
	added := w.added
	if w.flow.on && (c.kids == kidsRow || partOf(n.Data, c.own[pDisplay]) == partRow) {
		less, unsure := c.takes(beforeBox, afterBox)
		c.wide, c.slim = c.wide-less, c.slim-less
		if unsure || beforeBox.part || afterBox.part {
			w.inRow.n, w.inRow.shares, w.inRow.after = nil, nil, nil
		} else {
			w.inRow = w.roomInRow(n, c, alts, depth)
		}
		c.wide, c.slim = c.wide+less, c.slim+less
		defer func() { w.inRow = inRow }()
	}
	leave := w.inTable(n, c, alts, &at)
	if w.flow.on {
		defer func(cuts int) {
			if c.endFits {
				w.placedOff += w.cuts - cuts
			}
		}(w.cuts)
		wh := w.whole(n, c, alts)
		defer wh.end(w)
		if kind := layoutOf(n.Data, c.own[pDisplay]); n.Data == "table" || kind == layoutCell {
			outer, single := w.columns, w.single
			defer func() { w.columns, w.single = outer, single }()
			w.inColumns(n, kind == layoutCell, &at)
			if kind == layoutCell && !w.flow.tight && c.fillsRoom() { // it is as wide as the table
				c.wideBy = c.restBy(pPadLeft, pPadRight).or(rates{})
			}
		}
	}

	kind := layoutOf(n.Data, c.own[pDisplay])
	switch kind {
	case layoutPara:
		w.out.brk(2)
	case layoutBlock:
		w.out.brk(1)
	case layoutItem:
		w.out.brk(1)
		w.out.prefix = "- "
	case layoutCell:
		w.out.gap = '\t'
	case layoutBox:
		w.out.space()
	}
	var lk *link
	outer := w.link
	if n.Data == "a" {
		if url, ok := w.target(n); ok {
			lk = &link{url: url}
			w.link = lk
		}
	}

	if n.Data == "table" {
		w.collapsedCells(n, c, alts)
	}
	shadow := hasShadow(n)
	// A details element that is not open shows its first summary and nothing else.
	closed, summary := n.Data == "details" && !open, false
	if w.flow.on && n.Data == "details" && !hasSummary(n) { // a browser writes a line of its own there
		h, _, by := c.line(c.fonts())
		w.flow.br(c, h, by, c.lineSrc)
		w.lineEnds(-1)
	}
	w.added = added // the parts of a row are read before
	spill := 0.0    // how much higher the text can be than it is taken to be
	if w.flow.on && (w.sheet.hasAdded || w.sheet.longMarks) {
		if !at.boxed && beforeBox.breaks() {
			w.flow.shutStrips()
		}
		if beforeBox.present {
			w.flow.applyAdded(beforeBox, c)
		}
		if afterBox.first {
			w.flow.applyAdded(afterBox, c)
			afterBox = addedBox{}
		}
		if _, unsure := c.takes(afterBox); unsure || afterBox.unsure && c.manyColumns() { // what is before it has less room
			w.flow.xBy, w.flow.yBy = w.flow.xBy.plus(unknownMore), w.flow.yBy.plus(unknownMore)
		}
		if (beforeBox.part || afterBox.part) && c.kids == kidsRow && c.shrinks(n.Data, strings.HasPrefix(c.own[pDisplay], "inline") || c.own[pFloat] != "" || c.outOfFlow()) {
			spill = c.lineHeight() // the element is as wide as its text, so the text has less room than it needs
			w.flow.yBy[2].hi += spill
		}
		if afterBox.present && afterBox.unsure && w.flow.push > 0 {
			w.flow.xBy = w.flow.xBy.plus(unknownMore)
		}
	}
	addedWide := 0.0
	if beforeBox.present {
		if addedWide = beforeBox.w; beforeBox.unsure || beforeBox.part {
			addedWide = -1
		}
	}
	lines := w.lineUp(n, c, alts, depth, addedWide)
	each := c.flex() && !c.column() && lines == nil // each box in such a row goes up by itself
	rises := w.riseIn(c, each)
	for ch := n.FirstChild; ch != nil && !w.m.spent && !w.reread.stops(); ch = ch.NextSibling {
		if shadow {
			w.drop(ch)
			continue
		}
		if closed {
			if summary || ch.Type != html.ElementNode || ch.Data != "summary" {
				w.drop(ch)
				continue
			}
			summary = true
		}
		w.flow.lineBox(lines, ch, c)
		if w.flow.on && w.inRow.after == ch { // the boxes before it can be wider than they are taken to be
			w.flow.xBy[2].hi += w.inRow.more
		}
		rises.next(w, each)
		switch ch.Type {
		case html.TextNode:
			if w.flow.on {
				if s, ok := w.inRow.lookup(ch); ok && s.isText {
					item := *c
					item.wide, item.slim, item.wideBy, item.tooWide = s.wide, s.slim, rates{}, w.over(n, c, ch, depth)
					item.own[pDisplay] = "block"
					item.kids = kidsFlow
					item.minH, item.maxH = 0, infinite
					for _, p := range []prop{pPadTop, pPadBottom, pPadLeft, pPadRight} {
						item.own[p] = "" // these are of the row, not of the text in it
					}
					item.rims = rims{}
					item.clipH, item.clipW = infinite, infinite
					item.shut, item.trim, item.strip = shutNone, nil, nil
					atItem := w.flow.enter(&item, "div", true)
					wasGuess, wasHazy, wasSnug := w.flow.guess, w.flow.hazy, w.flow.snug
					w.flow.guess, w.flow.hazy, w.flow.snug = false, false, true
					w.out.space()
					w.text(ch, &item, alts)
					w.out.space()
					w.flow.guess, w.flow.hazy, w.flow.snug = wasGuess, wasHazy, wasSnug
					w.item, w.itemHigh, w.itemDown = ch, w.flow.leave(&item, "div", true, atItem).high, atItem.down
					w.itemMore, w.itemTurn = 0, 0
					rises.read(w, ch, c, each)
					continue
				}
			}
			if w.flow.rowBelow != partNone && strings.Trim(ch.Data, " \t\r\n\f") != "" {
				w.flow.rowsEnd()
			}
			w.text(ch, c, alts)
		case html.ElementNode:
			w.element(ch, c, alts, depth+1)
		}
		w.flow.boxRead(lines, ch, c)
		rises.read(w, ch, c, each)
	}
	w.flow.linesEnd(lines)
	rises.end(w, n, c, each)

	if w.flow.on && (w.ordered && c.piles() || w.moved && c.kids != kidsFlow) && w.flow.overflows(c.win) {
		w.cuts++ // and any of it can be what does not fit
	}
	if part != partRows {
		w.flow.rowsEnd()
	}
	if w.flow.on && part == partTable && w.cols != nil && w.cols.rowSpace != (tall{}) && w.cols.rowCount > 0 && !c.floats() && !c.outOfFlow() {
		w.flow.newline()
		w.flow.roomFor(w.cols.rowSpace)
	}
	if !at.boxed && afterBox.breaks() {
		w.flow.shutStrips()
	}
	if afterBox.present {
		w.removed = w.removed || w.flow.takesDown(afterBox, c)
		w.flow.applyAdded(afterBox, c)
	}
	if w.flow.on && formControl(n.Data) {
		w.flow.fieldEnds(c, field, at.x)
	}
	w.size(n, c, item, at)
	if w.flow.on && part == partTable && w.rows != nil {
		at.captions = w.rows.captions()
	}
	if w.flow.on && part == partTable && w.rows != nil && !item && !w.sizing && !c.floats() && !c.outOfFlow() && layoutOf(n.Data, c.own[pDisplay]) == layoutBox {
		at.sill = w.rows.sill(c, &w.m)
	}
	in := w.flow.leave(c, n.Data, item, at)
	if item {
		w.item, w.itemHigh, w.itemDown = n, in.high, at.down
		w.itemHigh.px += c.margin(pMarginTop, n.Data) + c.margin(pMarginBottom, n.Data)
		if w.itemMore, w.itemTurn = 0, 0; depth > 0 && c.stretched(w.styles[depth-1]) {
			w.itemTurn = max(rises.turn, c.drops())
		}
		if w.lifts {
			if w.itemMore = min(w.squeezed(n, c, depth, in.high), unknownPx); w.itemMore > 0 {
				by := rates{2: {0, w.itemMore}}
				w.itemHigh.by = w.itemHigh.by.plus(by)
				w.flow.grow(by, nil)
			}
		}
	}
	w.lineEnds(marks)
	if w.flow.on && w.reread.of != nil && w.reread.shut && (w.reread.boxes == nil || w.reread.sizes) &&
		!w.blank && !w.sizing && !c.outOfFlow() &&
		c.maxH < infinite && !c.hard(pOverflowY) && in.full.px+spill > c.maxH+tinyPx {
		w.reread.needed, w.reread.overflow = true, true
		if w.reread.box != nil {
			w.reread.spills[w.reread.box] = true
		}
	}
	leave.end(w, in)
	if c.strip != nil {
		w.flow.strip = w.flow.strip.leave()
	}
	if w.flow.on && field.unsureW && !item {
		w.flow.grow(unknownMore, nil)
	}
	if w.flow.on && field.unsureH {
		w.flow.yBy = w.flow.yBy.plus(unknownMore)
	}
	if w.flow.on && n.Data == "marquee" && (c.nowrap || w.inNowrapCell || w.flow.grows) {
		w.flow.xBy, w.flow.leftBy = w.flow.xBy.plus(unknownMore), w.flow.leftBy.plus(unknownMore)
		w.flow.loose = true
	}
	if w.flow.on && inRow.n == n && !inRow.firm && !inRow.unsure {
		w.flow.mayRise(&at, c)
	}
	if lk != nil {
		w.link = outer
		w.closeLink(lk)
	}
	switch kind {
	case layoutPara:
		w.out.brk(2)
	case layoutBlock:
		w.out.brk(1)
	case layoutItem:
		w.out.prefix = ""
		w.out.brk(1)
	case layoutBox:
		w.out.space()
	}
}

// emptyTable is true when a display:table box has no in-flow content of its own (only
// out-of-flow or hidden children), so its content width is 0.
func (w *walker) emptyTable(n *html.Node, c *computed, alts []computed) bool {
	if w.blank || w.sizing || w.m.spent {
		return false
	}
	floated, led, pulled, doubt := w.floated, w.led, w.pulled, w.doubt
	defer func() {
		w.floated, w.led, w.pulled, w.doubt = floated, led, pulled, doubt
	}()
	left := 64
	var scan func(parent *html.Node, pc *computed, pa []computed) bool
	scan = func(parent *html.Node, pc *computed, pa []computed) bool {
		for ch := parent.FirstChild; ch != nil; ch = ch.NextSibling {
			if left--; left < 0 || w.m.spent {
				return false
			}
			switch ch.Type {
			case html.TextNode:
				if visibleText(ch.Data) {
					return false
				}
			case html.ElementNode:
				if ch.Namespace == "" && skipTags[ch.Data] {
					continue
				}
				if _, hidden := attrOf(ch, "hidden"); hidden {
					continue
				}
				if _, pop := attrOf(ch, "popover"); pop {
					continue
				}
				if _, open := attrOf(ch, "open"); ch.Data == "dialog" && !open {
					continue
				}
				child, calts, _ := w.style(ch, pc, pa)
				if child.own[pDisplay] == "none" || child.outOfFlow() {
					inFlow := false
					for i := range calts {
						if calts[i].own[pDisplay] != "none" && !calts[i].outOfFlow() {
							inFlow = true
							break
						}
					}
					if !inFlow {
						continue
					}
					return false
				}
				if ch.Namespace != "" || dropTags[ch.Data] || ch.Data == "img" || ch.Data == "input" ||
					ch.Data == "button" || ch.Data == "select" || ch.Data == "textarea" {
					return false
				}
				if child.pad(pPadLeft) > 0 || child.pad(pPadRight) > 0 {
					return false
				}
				if v, st := child.px(pWidth, child.room); st == lenOpaque || (st == lenKnown && v > 0) {
					return false
				}
				if v, st := child.px(pMinWidth, child.room); st == lenOpaque || (st == lenKnown && v > 0) {
					return false
				}
				if !scan(ch, &child, calts) {
					return false
				}
			}
		}
		return true
	}
	return scan(n, c, alts)
}

// wholeScope holds the state saved by whole.
type wholeScope struct {
	n         *html.Node
	out       writer
	cuts      int
	moved     bool
	ordered   bool
	link      *link
	marks     []mark
	since     int
	tilted    bool
	placedOff int
	known     bool
	label     []byte
	image     bool
}

// whole starts a box that clips or is in one, and returns what ends it. When the order of
// what is in the box is not known, and some of it is cut off, it is not known which: then
// all of it is left out.
func (w *walker) whole(n *html.Node, c *computed, alts []computed) wholeScope {
	s := wholeScope{
		n:         n,
		out:       w.out,
		cuts:      w.cuts,
		moved:     w.moved,
		ordered:   w.ordered,
		link:      w.link,
		marks:     w.marks,
		since:     w.since,
		tilted:    w.tilted,
		placedOff: w.placedOff,
		known:     len(alts) == 0 && c.maybe == nil && c.onlyAcross(),
	}
	w.placedOff = 0
	w.tilted = len(alts) > 0 || c.maybe != nil || !c.onlyLevel()
	w.since = len(s.out.b)
	if s.link != nil {
		s.label, s.image = s.link.label, s.link.image
	}
	w.ordered = strings.Contains(c.own[pFlexDirection], "column-reverse") || strings.Contains(c.own[pFlexWrap], "reverse")
	if w.moved = c.moves() || (c.maybe != nil && c.maybe.moves) || w.moved && c.adrift(); !w.moved {
		for i := range alts {
			w.moved = w.moved || alts[i].moves()
		}
	}
	return s
}

func (s *wholeScope) end(w *walker) {
	cuts := s.cuts
	if !w.tilted { // each box in the row goes up or down by itself
		cuts = w.cuts
	}
	if s.known && !s.moved {
		cuts += w.placedOff
	}
	switch all := (w.moved && w.cuts > cuts) || w.flow.under; {
	case all && w.flow.page:
		w.allOff(s.n)
	case all:
		w.out, w.removed, w.marks = s.out, true, s.marks
		w.out.space()
		if s.link != nil {
			s.link.label, s.link.image = s.label, s.image
		}
	}
	w.moved, w.ordered, w.flow.under, w.since, w.tilted, w.placedOff = s.moved, s.ordered, false, s.since, s.tilted, s.placedOff
}

// hasSummary is true when n has a line of its own for what a reader opens it with.
func hasSummary(n *html.Node) bool {
	for c := range n.ChildNodes() {
		if c.Type == html.ElementNode && c.Data == "summary" {
			return true
		}
	}
	return false
}

// hasShadow is true when a template in n can take the place of everything else in n.
func hasShadow(n *html.Node) bool {
	for c := range n.ChildNodes() {
		if c.Type == html.ElementNode && c.Data == "template" {
			if _, ok := attrOf(c, "shadowrootmode"); ok {
				return true
			}
		}
	}
	return false
}

// unplaced is true in a box that cuts off its text when no place in it is known: see unsure
// and stirs.
func (w *walker) unplaced(c *computed) bool {
	return (w.unsure || c.astir) && (w.flow.on || c.facing.within)
}

func (w *walker) text(n *html.Node, c *computed, alts []computed) {
	if w.seen != nil {
		size := len(n.Data) / 16
		if w.flow.follows(c) {
			size = len(n.Data) / 2 // the place of each word is worked out for the windows in between
		}
		w.m.steps -= size * (1 + bits.OnesCount8(c.ways)) // see flow.anyWay
	}
	w.m.steps -= w.flow.figure.cost(len(n.Data)) + w.flow.strip.cost(len(n.Data))
	hidden, aside, over := w.blank || w.unplaced(c) || c.hideSelfOffset || textHidden(c) || w.flow.noRoom(), c.aside, c.over
	for i := range alts {
		hidden, aside, over = hidden || w.unplaced(&alts[i]) || textHidden(&alts[i]), aside || alts[i].aside, over || alts[i].over
	}
	if !hidden && c.rightOver && c.isRightAligned() {
		hidden = true
	}
	if !hidden && (aside || over) {
		further := pushed(n, c.starts)
		hidden = (aside && !w.led && !further) || (over && (further || c.strews()))
	}
	if hidden {
		w.removed = w.removed || visibleText(n.Data)
		// Text that is not shown still takes up room, unless its font has no size.
		if c.font >= tinyFont && !c.fontUnknown {
			w.out.space()
		}
		if w.flow.on {
			was := w.flow
			if w.flow.anyWay(n.Data, c, nil); visibleText(n.Data) { // a line with only a space on it is as high as said
				w.flow.leftOut(&was)
			}
		}
		return
	}
	if w.flow.trimmedMuch() {
		w.removed = w.removed || visibleText(n.Data) // see trimmedMuch
	}
	if c.lineTiny && w.flow.strutTiny() {
		// Such lines do not make the box around them higher, so it can have no room for them.
		w.reread.needed = w.reread.needed || w.reread.shut && !w.sizing && visibleText(n.Data)
		if f := &w.flow; f.on && f.foot.set && !f.foot.least && f.line <= tinyPx && !f.lineBy.unknown() {
			// They go on past the end of the box, and the letters stand out above their line.
			cut, by, grown := f.cut.bottom, f.cutBy.bottom, f.grown
			e := f.foot
			e.y, e.by = e.y+c.font/2, edgeRate{at: f.yBy}
			if f.stopAt(c.win, e); f.cut.bottom < cut {
				up := cut - f.cut.bottom
				defer func() { f.cut.bottom, f.cutBy.bottom, f.grown = f.cut.bottom+up, by, grown }()
			}
		}
	}
	at := 0
	show := func(s string, shown bool) {
		defer func() { at += len(s) }()
		if !shown {
			if visibleText(s) {
				w.removed = true
				w.cuts++
				w.out.cutWord()
			}
			w.out.space()
			return
		}
		w.lineEnds(-1)
		w.mark()
		w.out.say(piece{len(w.out.b), n, part{at, at + len(s)}})
		w.out.text(s, c.space)
		if w.link != nil {
			w.link.label = append(w.link.label, s...)
		}
	}
	if off := w.off[n]; w.flow.page {
		show = w.find(n)
	} else if off != nil {
		show = without(off, show)
	}
	if w.flow.on {
		w.flow.closed = w.flow.push > 0 && w.ends(n, c)
		w.flow.alone = false
		if p := n.Parent; p != nil && p.FirstChild == n && p.LastChild == n {
			kind := layoutOf(p.Data, c.own[pDisplay])
			w.flow.alone = (kind == layoutBlock || kind == layoutPara) && !w.added && !c.lastLine && c.own[pColumns] == ""
		}
		if p := w.outside; w.flow.strip == nil || w.sizing || p == nil {
			w.flow.anyWay(n.Data, c, show)
		} else {
			p.n, p.late, w.flow.cutOff = n, w.late, p
			w.flow.anyWay(n.Data, c, show)
			w.late, w.flow.cutOff = p.late, nil
		}
		if !w.blank && !w.sizing && !w.reread.sizes && w.flow.narrowClip {
			w.removed = true
		}
	} else {
		show(n.Data, true)
	}
}

// tinyImage is true for an image of one pixel or none, which a person does not see.
func tinyImage(n *html.Node) bool {
	for _, name := range []string{"width", "height"} {
		if v, ok := attrOf(n, name); ok {
			if d, ok := dimension(v); ok && (d == "0px" || d == "1px" || d == "0%") {
				return true
			}
		}
	}
	return false
}

// target returns the address of a link when it is one a mail app opens: http, https or
// mailto. No other kind of address is ever written.
func (w *walker) target(n *html.Node) (string, bool) {
	href, _ := attrOf(n, "href")
	// A browser drops tabs and line breaks anywhere in an address.
	href = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, href)
	href = strings.Trim(href, " \f")
	rest := ""
	for _, scheme := range []string{"http:", "https:", "mailto:"} {
		if len(href) > len(scheme) && strings.EqualFold(href[:len(scheme)], scheme) {
			rest = href[len(scheme):]
		}
	}
	if strings.Trim(rest, "/") == "" {
		return "", false
	}
	href, cleaned := Clean(href)
	w.removed = w.removed || cleaned
	var b strings.Builder
	for _, r := range href {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
			continue
		}
		var buf [utf8.UTFMax]byte
		for _, c := range buf[:utf8.EncodeRune(buf[:], r)] {
			const digits = "0123456789ABCDEF"
			b.WriteString("%" + digits[c>>4:c>>4+1] + digits[c&15:c&15+1])
		}
	}
	return b.String(), true
}

// closeLink writes the address of a link after its text, unless the text already says it.
func (w *walker) closeLink(l *link) {
	if w.seen != nil {
		w.m.steps -= len(l.url) / 16
	}
	label, _ := Clean(string(l.label))
	label = strings.Join(strings.Fields(label), " ")
	if label == "" && !l.image {
		return // nothing of the link is seen, so its address is not written either
	}
	if label != "" && sameTarget(label, l.url) {
		return
	}
	w.out.space()
	w.out.address("("+l.url+")", label == "")
}

func sameTarget(label, url string) bool {
	if strings.EqualFold(label, url) || strings.EqualFold(label+"/", url) {
		return true
	}
	if len(url) > 7 && strings.EqualFold(url[:7], "mailto:") {
		address, _, _ := strings.Cut(url[7:], "?")
		return strings.EqualFold(label, address)
	}
	return false
}

type layout uint8

const (
	layoutInline layout = iota
	layoutBox           // inline, with a space around it
	layoutBlock
	layoutPara
	layoutItem
	layoutCell
)

// layoutOf says how an element is laid out, from its tag and its display value.
func layoutOf(tag, display string) layout {
	first := display
	if i := strings.IndexByte(display, ' '); i >= 0 {
		first = display[:i]
	}
	switch first {
	case "":
		return tagLayout(tag)
	case "inline":
		if formControl(tag) {
			return layoutBox
		}
		return layoutInline
	case "contents", "ruby", "ruby-base", "ruby-text", "ruby-base-container", "ruby-text-container":
		return layoutInline
	case "inline-block", "inline-flex", "inline-grid", "inline-table":
		return layoutBox
	case "table-cell":
		return layoutCell
	case "list-item":
		return layoutItem
	}
	if isParaTag(tag) {
		return layoutPara
	}
	return layoutBlock
}

func isParaTag(tag string) bool {
	switch tag {
	case "blockquote", "dl", "figure", "h1", "h2", "h3", "h4", "h5", "h6", "hr", "listing", "ol", "p", "plaintext", "pre", "ul", "xmp":
		return true
	}
	return false
}

func tagLayout(tag string) layout {
	switch tag {
	case "td", "th":
		return layoutCell
	case "div", "tr", "tbody", "table", "thead", "tfoot", "body", "section", "header", "footer", "article", "main", "nav", "aside", "form", "center", "address", "caption", "dd", "details", "dialog", "dir", "dt", "fieldset", "figcaption", "hgroup", "html", "legend", "menu", "optgroup", "option", "summary":
		return layoutBlock
	case "p", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "blockquote", "pre", "hr", "dl", "figure", "listing", "plaintext", "xmp":
		return layoutPara
	case "li":
		return layoutItem
	case "input", "select", "textarea", "button":
		return layoutBox
	}
	return layoutInline
}

// writer builds the text. It owes line breaks and spaces until the next visible character,
// so that none are written at the start or the end of a line.
type writer struct {
	b       []byte
	addrs   []address
	said    []piece // the pieces of text in b, when they are kept: see aged.go
	keeps   bool
	breaks  int    // line breaks owed
	gap     byte   // a space or a tab owed, or 0
	prefix  string // a list marker owed
	started bool
	clipped bool       // a word on the current line was clipped by flow
	clips   []clipLine // line-byte ranges marked clipped for multi-view matching
}

type clipLine struct{ start, end int }

// cutWord says that a word was left out of the line that was written last, and of the next one when that
// is another one: which of them it stood on is not known yet.
func (w *writer) cutWord() {
	w.clipped = true
	if at := len(w.b); at > 0 && w.b[at-1] != '\n' {
		w.clips = append(w.clips, clipLine{at - 1, at})
	}
}

func (w *writer) brk(n int) {
	w.breaks = max(w.breaks, n)
	w.gap = 0
}

func (w *writer) br() {
	w.breaks = min(w.breaks+1, 2)
	w.gap = 0
}

func (w *writer) space() {
	if w.gap == 0 {
		w.gap = ' '
	}
}

// flush writes what is owed before a visible character.
func (w *writer) flush() {
	lineStart := !w.started || w.breaks > 0
	if w.started {
		if lineStart && w.clipped {
			w.clips = append(w.clips, clipLine{len(w.b), len(w.b)})
			w.clipped = false
		}
		w.b = append(w.b, "\n\n"[:w.breaks]...)
	}
	w.breaks, w.started = 0, true
	if w.clipped {
		w.clips = append(w.clips, clipLine{len(w.b), len(w.b) + 1})
		w.clipped = false
	}
	switch {
	case w.prefix != "":
		w.b = append(w.b, w.prefix...)
	case w.gap != 0 && !lineStart:
		w.b = append(w.b, w.gap)
	}
	w.prefix, w.gap = "", 0
}

// address writes the address of a link.
func (w *writer) address(s string, image bool) {
	w.flush()
	w.addrs = append(w.addrs, address{len(w.b), len(w.b) + len(s), image})
	w.b = append(w.b, s...)
}

func (w *writer) text(s string, space uint8) {
	for _, r := range s {
		switch {
		case r == '\n' && space != spaceNormal:
			w.br()
		case r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == 0xA0:
			if space != spacePre {
				w.space()
			} else if r != '\r' {
				w.flush()
				if r == '\t' {
					w.b = append(w.b, '\t')
				} else {
					w.b = append(w.b, ' ')
				}
			}
		case r == zwnj || r == zwj || r == textStyle || r == emojiStyle || mongolianStyle(r) || dropQuietly(r) || dropAndTell(r):
			// Clean decides about this one later. It must not start a line or use up a space.
			w.b = utf8.AppendRune(w.b, r)
		default:
			w.flush()
			w.b = utf8.AppendRune(w.b, r)
		}
	}
}

// tidy trims each line and the whole text, and leaves at most one blank line in a row.
func tidy(s string) string {
	var b strings.Builder
	blank := 0
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimRightFunc(line, unicode.IsSpace)
		if line == "" {
			blank++
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n\n"[:min(blank+1, 2)])
		} else {
			line = strings.TrimLeftFunc(line, unicode.IsSpace)
		}
		blank = 0
		b.WriteString(line)
	}
	return b.String()
}
