// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"errors"
	"strings"

	"golang.org/x/net/html"
)

// Text such as List<String> or <name@example.com> starts an element with a name that HTML
// does not know. Nothing ends it, so a long message can have more of them open than the
// parser allows. Chromium reads on. It still counts each one as open, but it puts those past
// the limit side by side in the last one within it. Text goes into the element that is open
// last, also when it comes after a line break or a picture in it.
//
// The meter makes the parser build that tree. It ends the open element with a tag of its own
// before the next one starts, and moves the elements to their place when the page is read.
// That is right only as long as the tags past the limit are of such elements, or end so much
// that none of them is still open. Any other page is not read, as when known elements nest
// that deep.

const (
	// maxOpen is how many elements the parser lets be open at the same time.
	maxOpen = 512
	// standIn is a tag that opens an element for text that belongs in an earlier one.
	standIn = "<x>"
	// ownWork is what the least work of a step past the limit counts as.
	ownWork = 8
)

// errNested is returned for a page with too many open elements.
var errNested = errors.New("visible: page nests too deep")

var (
	// knownTags are the elements of HTML, also old ones, and names a browser gives a meaning.
	// The parser and the mail apps treat any other name as they treat span.
	knownTags = words("a abbr acronym address applet area article aside audio b base basefont bdi bdo bgsound big blink " +
		"blockquote body br button camera canvas caption center cite code col colgroup command content data " +
		"datalist dd del details dfn dialog dir div dl dt element em embed fencedframe fieldset figcaption " +
		"figure font footer form frame frameset geolocation h1 h2 h3 h4 h5 h6 head header hgroup hr html i " +
		"iframe image img input ins install isindex kbd keygen label layer legend li link listing main map " +
		"mark marquee math menu menuitem meta meter microphone model multicol nav nextid nobr noembed " +
		"noframes nolayer noscript object ol optgroup option output p param permission picture plaintext " +
		"portal pre progress q rb rbc rp rt rtc ruby s samp script search section select selectedcontent " +
		"shadow slot small source spacer span strike strong style sub summary sup svg table tbody td " +
		"template textarea tfoot th thead time title tr track tt u ul usermedia var video wbr xmp")
	// emptyTags have nothing in them and end no other element.
	emptyTags = words("br img wbr")
	// repeatedTags are the elements the parser repeats in what follows them.
	repeatedTags = words("a b big code em font i nobr s small strike strong tt u")
	// rowTags are the elements that put what does not belong in them before the table.
	rowTags = words("table tbody tfoot thead tr")
)

// lastTag says what the last tag means for the elements past the limit.
type lastTag int

const (
	tagNone  lastTag = iota // the parser is done with it
	tagKeeps                // it ends no element past the limit
	tagOpens                // it opens one more
	tagEmpty                // it is one of emptyTags
	tagStand                // it is standIn
	tagEnds                 // it must end all elements past the limit
)

// past follows the elements that are open past maxOpen.
type past struct {
	base  *html.Node // element number maxOpen, or nil when no tag past it was read
	last  *html.Node // the one Chromium has open last
	empty *html.Node // where Chromium puts one of emptyTags: the first element past base still takes it
	open  *html.Node // the one the parser has open in place of base and all after it
	moves []move

	tag lastTag
	at  int // where that tag starts in the page

	own    string // the rest of a tag that is not in the page
	before int    // where in the page own comes
	cheap  bool   // the last step was such a tag or the one after it
}

// move is an element that goes to the end of to, or only the text in it when text is set.
type move struct {
	n, to *html.Node
	text  bool
}

// opened returns the open element number i. watch has checked its type.
func (m *meter) opened(i int) *html.Node {
	return (*html.Node)(m.open.Index(i - 1).UnsafePointer())
}

// follow notes what the parser did with the last tag, and finds out whether the next one
// needs another before it.
func (m *meter) follow() error {
	d := &m.past
	d.cheap = false
	if d.tag != tagNone {
		if m.at-int(m.token.Int()) <= d.at { // it is not read to its end
			d.cheap = d.tag == tagOpens || d.tag == tagEmpty
			return nil
		}
		if err := m.noted(); err != nil || d.own != "" {
			return err
		}
	}
	if m.open.Len() != maxOpen || m.raw.Len() > 0 {
		return nil
	}
	top := m.opened(maxOpen)
	if d.base == nil && (top.Namespace != "" || knownTags[top.Data] || rowTags[m.opened(maxOpen-1).Data]) {
		return nil
	}
	next, name, end := nextTag(m.page[m.at:])
	if next < 0 {
		return nil
	}
	d.at = m.at + next
	switch known := knownTags[name]; {
	case name == "" || d.base == nil && (end || known && !emptyTags[name]) || end && (name == "body" || name == "html"):
		d.tag = tagKeeps
	case known && !emptyTags[name]:
		d.tag = tagEnds
	case end:
		return errNested // Chromium can have one with this name open that is closed here
	default:
		if d.base == nil {
			if m.stale() {
				return errNested
			}
			d.base, d.last, d.empty, d.open = top, top, top, top
		}
		d.tag = tagOpens
		if known {
			d.tag = tagEmpty
		}
		d.own, d.before, d.cheap = "</"+top.Data+">", d.at, true
	}
	return nil
}

// noted is follow for a tag that the parser is done with.
func (m *meter) noted() error {
	d := &m.past
	tag, depth := d.tag, m.open.Len()
	d.tag = tagNone
	switch {
	case d.base == nil:
	case tag == tagOpens && depth == maxOpen:
		d.open = m.opened(depth)
		if d.empty = d.base; d.last == d.base {
			d.empty = d.open
		}
		d.last = d.open
		d.moves = append(d.moves, move{n: d.open, to: d.base})
	case tag == tagEmpty && depth == maxOpen-1:
		d.moves = append(d.moves, move{n: m.opened(depth).LastChild, to: d.empty})
		d.tag, d.own, d.before, d.cheap = tagStand, standIn, m.at, true
	case tag == tagStand && depth == maxOpen:
		d.open = m.opened(depth)
		d.moves = append(d.moves, move{n: d.open, to: d.last, text: true})
	case tag == tagKeeps && depth == maxOpen && m.opened(depth) == d.open:
	case tag == tagEnds:
		for i := depth; i > 0; i-- {
			if m.opened(i) == d.open {
				return errNested
			}
		}
		d.base = nil
	default:
		return errNested
	}
	return nil
}

// stale is true when an element of repeatedTags is open but no longer repeated. The parser can
// keep one open that a browser has closed, and then it counts more open elements than that.
func (m *meter) stale() bool {
	m.left.work -= m.depth + len(m.last)
	repeats := make(map[uintptr]bool, len(m.last))
	for _, id := range m.last {
		repeats[id] = true
	}
	for i := 1; i <= maxOpen; i++ {
		if n := m.opened(i); n.Namespace == "" && repeatedTags[n.Data] && !repeats[m.open.Index(i-1).Pointer()] {
			return true
		}
	}
	return false
}

// nextTag returns where the next tag, comment or declaration in s starts, or -1, the name of
// the tag, and whether it is an end tag. The name of a comment or a declaration is "".
func nextTag(s string) (at int, name string, end bool) {
	for {
		i := strings.IndexByte(s[at:], '<')
		if i < 0 || at+i+1 == len(s) {
			return -1, "", false
		}
		if at += i; startsTag(s[at+1]) {
			break
		}
		at++
	}
	name = s[at+1:]
	if end = name[0] == '/'; end {
		name = name[1:]
	}
	if name == "" || name[0]|0x20 < 'a' || name[0]|0x20 > 'z' {
		return at, "", end
	}
	if i := strings.IndexAny(name, " \n\r\t\f/>"); i >= 0 {
		name = name[:i]
	}
	return at, asciiLower(name), end
}

// place moves the elements that were open past maxOpen to where Chromium has them.
func (d *past) place() {
	var text strings.Builder
	var in *html.Node // where text goes
	flush := func() {
		if text.Len() == 0 {
			return
		}
		if t := in.LastChild; t != nil && t.Type == html.TextNode {
			t.Data += text.String()
		} else {
			in.AppendChild(&html.Node{Type: html.TextNode, Data: text.String()})
		}
		text.Reset()
	}
	for _, v := range d.moves {
		if v.text != (in == v.to) {
			flush()
		}
		if v.n.Parent != nil {
			v.n.Parent.RemoveChild(v.n)
		}
		if !v.text {
			v.to.AppendChild(v.n)
			continue
		}
		in = v.to
		for c := v.n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.TextNode {
				text.WriteString(c.Data)
			}
		}
	}
	flush()
}
