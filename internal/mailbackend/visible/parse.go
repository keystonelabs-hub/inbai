// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// The HTML parser has no limit of its own except on how deep elements nest. What it builds
// and the work it does can grow much faster than the page. So it reads the page through a
// meter, which stops it when it has used more than a page of that size needs.
const (
	// baseCopies and copiesPerByte limit the elements the parser adds that are not in the
	// page: it repeats an open element such as b in each paragraph that follows.
	baseCopies    = 20_000
	copiesPerByte = 1
	// baseWork and workPerByte limit the elements the parser looks through.
	baseWork    = 500_000
	workPerByte = 80
	// copyCost is the most copies of one element the parser makes in one step of the meter:
	// one for the text and one for the tag. For a tag that ends an element there are up to
	// endCost, because the parser works on it eight times.
	copyCost = 2
	endCost  = 8
	// attrCost is what an attribute of html or body counts as when the tag is in the page
	// again: the parser goes through all of them.
	attrCost = 64
	// attrBytes is how much of the value of an attribute is counted as one more element.
	attrBytes = 64
	// workPerStep is how many elements looked at take as long as one step of a matcher.
	workPerStep = 40
	// tokenBytes is how much of a half-read token is counted as one element looked at. The
	// parser moves the token each time it reads more.
	tokenBytes = 32
)

// errCostly is returned for a page that takes more to parse than its size allows.
var errCostly = errors.New("visible: page takes too much to parse")

// errParser is returned when the parser is not built as meter expects.
var errParser = errors.New("visible: unknown HTML parser")

// allowance is what the parser may still use.
type allowance struct {
	ctx    context.Context
	checks int
	copies int
	work   int
}

// allow returns the allowance for pages of size bytes together.
func allow(size int) *allowance {
	return &allowance{copies: baseCopies + copiesPerByte*size, work: baseWork + workPerByte*size}
}

func allowContext(ctx context.Context, size int) *allowance {
	return &allowance{ctx: ctx, copies: baseCopies + copiesPerByte*size, work: baseWork + workPerByte*size}
}

// steps returns what was used of the allowance for pages of size bytes, as the steps of a
// matcher that take as long.
func (a *allowance) steps(size int) int {
	all := allow(size)
	return all.copies - a.copies + (all.work-a.work)/workPerStep
}

// Parse parses the HTML parts of one message as a mail app does, which runs no script. It
// returns an error when one nests too deep, or when they take much more memory or time than
// parts of their size need. The answer is the same on every computer.
func Parse(pages ...string) ([]*html.Node, error) {
	return ParseContext(context.Background(), pages...)
}

// ParseContext is Parse, stopping early and returning ctx.Err() when ctx is cancelled.
func ParseContext(ctx context.Context, pages ...string) ([]*html.Node, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	size := 0
	for _, page := range pages {
		size += len(page)
	}
	return parseAll(allowContext(ctx, size), pages)
}

func parseAll(left *allowance, pages []string) ([]*html.Node, error) {
	docs := make([]*html.Node, len(pages))
	for i, page := range pages {
		if left.ctx != nil {
			if err := left.ctx.Err(); err != nil {
				return nil, err
			}
		}
		doc, err := parse(page, left)
		if err != nil {
			return nil, err
		}
		docs[i] = doc
	}
	return docs, nil
}

func parse(page string, left *allowance) (*html.Node, error) {
	m := &meter{page: page, left: left}
	doc, err := html.ParseWithOptions(m, html.ParseOptionEnableScripting(false), watch(m, html.ParseOptionEnableScripting(false)))
	if err != nil {
		return nil, err
	}
	m.past.place()
	return doc, nil
}

// hasTableInParagraph reports whether doc contains an HTML table element with an HTML p
// ancestor. That only happens in quirks mode (no doctype or a legacy quirks doctype); in
// standards mode the parser closes p before opening table.
func hasTableInParagraph(doc *html.Node) bool {
	type frame struct {
		n   *html.Node
		inP bool
	}
	var stack []frame
	for c := doc.LastChild; c != nil; c = c.PrevSibling {
		stack = append(stack, frame{c, false})
	}
	for len(stack) > 0 {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		n, inP := f.n, f.inP
		if n.Type != html.ElementNode {
			continue
		}
		if n.Namespace == "" {
			if n.Data == "table" && inP {
				return true
			}
			if n.Data == "p" {
				inP = true
			}
		}
		for c := n.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, frame{c, inP})
		}
	}
	return false
}

// pageAge is how a browser reads a page because of its doctype: see aged.go.
type pageAge int

const (
	newAge  pageAge = iota
	nearAge         // only its lines are read the way those of old pages are
	oldAge          // it is an old page, or it has no doctype
)

// ageOf is how old the page doc is, which is what the parser made of src.
func ageOf(doc *html.Node, src string) pageAge {
	for n := doc.FirstChild; n != nil; n = n.NextSibling {
		if n.Type != html.DoctypeNode {
			continue
		}
		name, public, system, ok := readDoctype(src)
		switch public = strings.ToLower(public); {
		case !ok, !strings.EqualFold(name, "html"), strings.EqualFold(system, oldSystem):
			return oldAge
		case strings.HasPrefix(public, "-//w3c//dtd html 4.01") && system == "":
			return oldAge
		case hasAnyPrefix(public, "-//w3c//dtd xhtml 1.0 transitional//", "-//w3c//dtd xhtml 1.0 frameset//",
			"-//w3c//dtd html 4.01 transitional//", "-//w3c//dtd html 4.01 frameset//"):
			return nearAge
		case public == "", hasAnyPrefix(public, "-//w3c//dtd xhtml 1.", "-//w3c//dtd html 4.01"):
			return newAge
		}
		return oldAge
	}
	return oldAge
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(s, p) })
}

// oldSystem is the one address in a doctype that makes a page an old one.
const oldSystem = "http://www.ibm.com/data/dtd/v11/ibmxhtml1-transitional.dtd"

// space is what HTML counts as space.
const space = " \t\n\f\r"

// readDoctype returns the name and the two identifiers in the first doctype in src, as they
// are written. ok is false when it has none, or when something else is where a browser looks
// for them: that makes a page an old one, and the parser does not keep it.
func readDoctype(src string) (name, public, system string, ok bool) {
	z := html.NewTokenizer(strings.NewReader(src))
	for kind := z.Next(); kind != html.DoctypeToken; kind = z.Next() {
		if kind == html.ErrorToken {
			return "", "", "", false
		}
	}
	rest, ended := strings.CutSuffix(string(z.Raw()), ">")
	if !ended {
		return "", "", "", false
	}
	rest = strings.TrimLeft(rest[len("<!doctype"):], space)
	name = rest
	if i := strings.IndexAny(rest, space); i >= 0 {
		name = rest[:i]
	}
	if rest = strings.TrimLeft(rest[len(name):], space); rest == "" {
		return name, "", "", true
	}
	if len(rest) < len("public") {
		return name, "", "", false
	}
	word, rest := strings.ToLower(rest[:len("public")]), rest[len("public"):]
	if word == "public" {
		if public, rest, ok = cutQuoted(rest); !ok || strings.Trim(rest, space) == "" {
			return name, public, "", ok
		}
	} else if word != "system" {
		return name, "", "", false
	}
	// What is after the last one is left out by browsers.
	system, _, ok = cutQuoted(rest)
	return name, public, system, ok
}

// cutQuoted returns the text in the quotes that s starts with, and what is after them.
func cutQuoted(s string) (in, after string, ok bool) {
	if s = strings.TrimLeft(s, space); s == "" || s[0] != '"' && s[0] != '\'' {
		return "", s, false
	}
	return strings.Cut(s[1:], s[:1])
}

// standardsMode returns src with a leading HTML5 doctype, replacing any leading legacy
// doctype after optional whitespace and comments.
func standardsMode(src string) string {
	i := 0
	for i < len(src) {
		for i < len(src) && cssSpace(src[i]) {
			i++
		}
		if strings.HasPrefix(src[i:], "<!--") {
			if end := strings.Index(src[i+4:], "-->"); end >= 0 {
				i += end + 7
				continue
			}
			break
		}
		if len(src)-i >= 9 && strings.EqualFold(src[i:i+9], "<!doctype") {
			quote := byte(0)
			for j := i + 9; j < len(src); j++ {
				ch := src[j]
				if quote != 0 {
					if ch == quote {
						quote = 0
					}
					continue
				}
				switch ch {
				case '"', '\'':
					quote = ch
				case '>':
					return src[:i] + "<!DOCTYPE html>" + src[j+1:]
				}
			}
			break
		}
		break
	}
	return "<!DOCTYPE html>" + src
}

// meter gives the parser a page one tag at a time, and a comment or a text in fewer steps:
// see step. Each time the parser asks for more, the meter looks at how much is open in it and
// counts what it did with the last tag.
type meter struct {
	page string
	at   int
	left *allowance

	known   bool
	open    reflect.Value // the elements that are open, outermost first
	repeats reflect.Value // the open elements the parser repeats in what follows
	token   reflect.Value // the length of the half-read token
	raw     reflect.Value // the tag that ends a text such as a style, or "" outside one

	ends  bool      // the last tag may end an element
	again bool      // the last tag may be html or body
	depth int       // the length of open at the last step
	last  []uintptr // repeats at the last step
	past  past
}

// watch returns an option that lets m look at the parser. The parser type is not exported,
// so its name comes from another option, and its fields are read by reflection. A test
// checks that they are there.
func watch[P any](m *meter, _ func(*P)) func(*P) {
	return func(p *P) {
		v := reflect.ValueOf(p).Elem()
		if v.Kind() != reflect.Struct {
			return
		}
		m.open, m.repeats = v.FieldByName("oe"), v.FieldByName("afe")
		nodes := reflect.TypeFor[[]*html.Node]()
		for _, f := range []reflect.Value{m.open, m.repeats} {
			if !f.IsValid() || !f.Type().ConvertibleTo(nodes) {
				return
			}
		}
		z := v.FieldByName("tokenizer")
		if !z.IsValid() || z.Type() != reflect.TypeFor[*html.Tokenizer]() || z.IsNil() {
			return
		}
		raw := z.Elem().FieldByName("raw")
		if !raw.IsValid() || raw.Kind() != reflect.Struct {
			return
		}
		m.token, m.raw = raw.FieldByName("end"), z.Elem().FieldByName("rawTag")
		m.known = m.token.IsValid() && m.token.CanInt() && m.raw.IsValid() && m.raw.Kind() == reflect.String
	}
}

func (m *meter) Read(p []byte) (int, error) {
	if !m.known {
		return 0, errParser
	}
	if m.left.ctx != nil {
		if m.left.checks&255 == 0 {
			if err := m.left.ctx.Err(); err != nil {
				return 0, err
			}
		}
		m.left.checks++
	}
	m.count()
	if m.left.copies < 0 || m.left.work < 0 {
		return 0, errCostly
	}
	if m.past.own == "" {
		if err := m.follow(); err != nil {
			return 0, err
		}
	}
	if d := &m.past; d.own != "" {
		n := copy(p, m.page[m.at:d.before])
		m.at += n
		own := copy(p[n:], d.own)
		d.own = d.own[own:]
		m.ends, m.again = false, false
		return n + own, nil
	}
	if m.at == len(m.page) {
		return 0, io.EOF
	}
	n := copy(p, m.page[m.at:m.at+m.step(len(p))])
	rest := m.page[m.at:]
	m.at += n
	// A tag with a > in an attribute takes more than one step. An a or a nobr ends the one
	// before it.
	half := m.token.Int() > 0
	m.ends = m.ends && half || hasTag(rest[:n], "/", "a", "nobr")
	m.again = m.again && half || hasTag(rest[:n], "html", "body")
	return n, nil
}

// step returns how much of the page to give next, at most size bytes. It never has more than
// the end of the half-read token and one tag, so that what the parser does with each tag is
// counted. A > that ends nothing and a < that starts no tag do not end the step, because the
// parser moves the half-read token each time.
func (m *meter) step(size int) int {
	rest := m.page[m.at:]
	rest = rest[:min(size, len(rest))]
	if token := m.page[m.at-int(m.token.Int()) : m.at]; m.raw.Len() == 0 && strings.HasPrefix(token, "<!--") {
		for i := 0; i < len(rest); i++ {
			next := strings.IndexByte(rest[i:], '>')
			if next < 0 {
				break
			}
			i += next
			if before := m.page[:m.at+i]; strings.HasSuffix(before, "--") || strings.HasSuffix(before, "--!") {
				return i + 1
			}
		}
		return len(rest)
	}
	end := strings.IndexByte(rest, '>') + 1
	if end == 0 {
		return len(rest)
	}
	if m.past.tag == tagEmpty {
		return end // the text after it needs a tag before it
	}
	// No other tag can start or end before the next < that starts one. A < at the end of
	// text is not in the step, whatever follows it, because no > comes after it.
	text := rest[end:]
	for i := 0; i+1 < len(text); i++ {
		next := strings.IndexByte(text[i:len(text)-1], '<')
		if next < 0 {
			break
		}
		i += next
		if startsTag(text[i+1]) {
			text = text[:i]
			break
		}
	}
	return end + strings.LastIndexByte(text, '>') + 1
}

// startsTag is true when the parser reads a < before c as the start of a tag, a comment or a
// declaration. Any other < is text.
func startsTag(c byte) bool {
	return c == '/' || c == '!' || c == '?' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// hasTag is true when s has a tag that starts with one of names, or ends inside the name.
func hasTag(s string, names ...string) bool {
	for {
		_, rest, ok := strings.Cut(s, "<")
		if !ok {
			return false
		}
		for _, name := range names {
			if n := min(len(rest), len(name)); strings.EqualFold(rest[:n], name[:n]) {
				return true
			}
		}
		s = rest
	}
}

var (
	attrField = fieldOf[html.Node]("Attr")
	valField  = fieldOf[html.Attribute]("Val")
)

func fieldOf[T any](name string) int {
	f, _ := reflect.TypeFor[T]().FieldByName(name)
	return f.Index[0]
}

// weigh returns what one more copy of an element counts as.
func weigh(node reflect.Value) int {
	attrs := node.Elem().Field(attrField)
	size := 1 + attrs.Len()
	for i := range attrs.Len() {
		size += attrs.Index(i).Field(valField).Len() / attrBytes
	}
	return size
}

// count takes what the parser did since the last step from what is left.
func (m *meter) count() {
	depth, repeats := m.open.Len(), m.repeats.Len()
	// An element the parser copied is in the list in place of the old one. One more at the
	// end is not a copy but the element of the last tag.
	old := repeats
	if repeats > len(m.last) {
		old--
	}
	copies, cost := 0, copyCost
	if m.ends {
		cost = endCost
	}
	for i := range repeats {
		node := m.repeats.Index(i)
		id := node.Pointer()
		if i < len(m.last) {
			if m.last[i] == id {
				continue
			}
			m.last[i] = id
		} else {
			m.last = append(m.last, id)
		}
		if i < old {
			size := weigh(node)
			m.left.copies -= cost * size
			copies += size
		}
	}
	grew := old < repeats
	m.last = m.last[:repeats]

	// The parser looks through both lists for each tag and for each element it copies.
	work := (m.depth + depth + repeats) * (1 + copies)
	if m.past.cheap && copies == 0 {
		// It only looks for the last one of repeats, and for none after the start of a cell.
		work = ownWork + repeats
		if repeats > 0 && (*html.Node)(m.repeats.Index(repeats-1).UnsafePointer()).Data != "" {
			work += depth
		}
	}
	m.left.work -= work
	if grew { // it compares a new one with those in the list
		for i := range repeats {
			m.left.work -= weigh(m.repeats.Index(i))
		}
	}
	if m.again {
		for i := range min(depth, 2) {
			m.left.work -= attrCost * (1 + m.open.Index(i).Elem().Field(attrField).Len())
		}
	}
	m.left.work -= int(m.token.Int()) / tokenBytes
	m.depth = depth
}
