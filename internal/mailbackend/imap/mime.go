// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"bytes"
	"errors"
	"mime"
	"slices"
	"strings"
)

const (
	// maxDepth is how deep multiparts may nest. A deeper one is not read.
	maxDepth = 16
	// maxParts is the most parts a message may have. With more, none is read.
	maxParts = 1000
	// maxHeaderBytes is the longest header of a message or a part.
	maxHeaderBytes = 1 << 20
	// maxBoundary is the longest boundary RFC 2046 section 5.1.1 allows.
	maxBoundary = 70
	// maxValues is how many values one field may have in a header.
	maxValues = 8
	// unknown stands for a charset or a transfer encoding that cannot be told.
	unknown = "?"
)

// node is one part of a message. Its body is a slice of the message, not a copy.
//
// Mail apps read a broken message in different ways. doubt is set when they may
// disagree about what the part is or where it ends. Then nothing in it is read.
type node struct {
	media       string // the type in lower case, such as text/html
	boundary    string
	cut         string // the boundary up to an equals sign that should be quoted
	charset     string // as the header names it, or unknown
	start       string // the start parameter of a multipart/related
	id          string // the Content-ID
	encoding    string // in lower case, "" when there is none, or unknown
	disposition string // in lower case
	named       bool   // it has a file name
	subs        []*node
	body        []byte
	partial     bool // the message was cut in this part
	doubt       bool

	drop  bool // set by markShown: a later alternative has text
	page  int  // which HTML page it is, from 1, or 0 when it is none
	known bool // set by decode: the charset is known for sure
}

func (n *node) multipart() bool { return strings.HasPrefix(n.media, "multipart/") }

func (n *node) alternative() bool { return n.media == "multipart/alternative" }

func (n *node) text() bool { return n.media == "text/plain" || n.media == "text/html" }

// hasCut reports whether n is or holds a multipart with an unquoted equals sign
// in its boundary. A mail app that ends the boundary there finds no parts in it.
func (n *node) hasCut() bool {
	return n.multipart() && (n.cut != "" || slices.ContainsFunc(n.subs, (*node).hasCut))
}

// inline is false for an attachment, which is any disposition but inline (RFC
// 2183 section 2.8).
func (n *node) inline() bool { return n.disposition == "" || n.disposition == "inline" }

// openPart is a multipart whose end was not reached yet.
type openPart struct {
	*node
	dash   []byte // two hyphens and the boundary
	cut    []byte // two hyphens and node.cut, or nil when that is empty
	begun  bool   // its first boundary line was read
	crlf   bool   // that line ended in CRLF
	closed bool   // its closing boundary line was read
}

// splitter finds the parts of a message in one pass over it.
//
// multipart.Reader is not used. It copies a part at every level, it ends at a
// malformed header line in a part, and it does not tell about a line that
// another reader could take for a boundary.
type splitter struct {
	raw   []byte
	end   int // after the last byte that is not white space
	root  *node
	open  []openPart
	leaf  *node // the part being read, or nil
	from  int   // where its body starts
	count int
}

// parseMessage splits a message into its parts. cut tells that raw is only the
// start of the message.
func parseMessage(raw []byte, cut bool) *node {
	s := &splitter{raw: raw}
	at := s.part(0)
	if cut && len(s.open) > 0 {
		// The last line may be the start of a boundary line.
		s.raw = raw[:max(at, bytes.LastIndexByte(raw, '\n')+1)]
	}
	s.end = len(bytes.TrimRight(s.raw, " \t\r\n"))
	for len(s.open) > 0 {
		at = s.nextDashes(at)
		if at < 0 {
			break
		}
		if k := s.match(at); k >= 0 {
			at = s.boundary(at, k)
			continue
		}
		if k := s.matchCut(at); k >= 0 {
			s.giveUp(k)
		}
		at += 2
	}
	if s.leaf != nil {
		s.leaf.body, s.leaf.partial = s.raw[s.from:], cut
	}
	for _, p := range s.open {
		if cut && !p.closed {
			// What comes next in it is not known.
			p.subs = append(p.subs, &node{doubt: true})
		}
	}
	return s.root
}

// nextDashes returns where the next line that starts with two hyphens is, or
// -1. A bare CR counts as a line break here, because some mail apps read it so.
func (s *splitter) nextDashes(at int) int {
	for {
		i := bytes.Index(s.raw[at:], []byte("--"))
		if i < 0 {
			return -1
		}
		at += i
		if at == 0 || s.raw[at-1] == '\n' || s.raw[at-1] == '\r' {
			return at
		}
		at += 2
	}
}

// match returns the innermost open multipart whose boundary the line at at
// starts with, or -1.
func (s *splitter) match(at int) int {
	for k := len(s.open) - 1; k >= 0; k-- {
		if bytes.HasPrefix(s.raw[at:], s.open[k].dash) {
			return k
		}
	}
	return -1
}

// matchCut returns the innermost open multipart that the line at at would be a
// boundary line of if its boundary ended at the equals sign, or -1. Some mail
// apps read it so. A longer line is one too, as in match, but not when that
// boundary is only hyphens: many people write such lines.
func (s *splitter) matchCut(at int) int {
	for k := len(s.open) - 1; k >= 0; k-- {
		p := &s.open[k]
		if p.cut == nil || !bytes.HasPrefix(s.raw[at:], p.cut) {
			continue
		}
		if strings.Trim(p.node.cut, "-") != "" {
			return k
		}
		rest := s.raw[at+len(p.cut):]
		rest = bytes.TrimPrefix(rest, []byte("--"))
		for len(rest) > 0 && (rest[0] == ' ' || rest[0] == '\t') {
			rest = rest[1:]
		}
		if len(rest) == 0 || rest[0] == '\r' || rest[0] == '\n' {
			return k
		}
	}
	return -1
}

// cutMatches is matchCut for the boundary of another multipart. One that has the
// same start and the equals sign too is fine: mail apps make them so.
func cutMatches(cut, boundary string) bool {
	rest, ok := strings.CutPrefix(boundary, cut)
	return ok && cut != "" && (rest == "" || (rest[0] != '=' && strings.Trim(cut, "-") != ""))
}

// line returns the line at at without its line break, and where the next starts.
func (s *splitter) line(at int) (line []byte, next int) {
	if i := bytes.IndexByte(s.raw[at:], '\n'); i >= 0 {
		return s.raw[at : at+i], at + i + 1
	}
	return s.raw[at:], len(s.raw)
}

// giveUp marks open multipart k as not readable. Only the multiparts around it
// are read on.
func (s *splitter) giveUp(k int) {
	s.open[k].doubt, s.open[k].subs = true, nil
	s.open, s.leaf = s.open[:k], nil
}

// boundary reads the line at at, which starts with the boundary of open
// multipart k, and returns where to read on. A line that is not clearly a
// boundary line, or that comes after the closing one, makes k not readable: a
// mail app may split it in another way.
func (s *splitter) boundary(at, k int) int {
	p := &s.open[k]
	line, next := s.line(at)
	rest := bytes.TrimRight(line[len(p.dash):], " \t\r")
	closing := string(rest) == "--"
	crlf := bytes.HasSuffix(line, []byte("\r"))
	before := at >= 2 && s.raw[at-2] == '\r'
	if s.raw[at-1] != '\n' || p.closed || (len(rest) > 0 && !closing) ||
		(p.begun && (before != p.crlf || (crlf != p.crlf && next < len(s.raw)))) {
		s.giveUp(k)
		return at + 2
	}
	if !p.begun {
		p.begun, p.crlf = true, crlf
	}
	// The line break before a boundary line belongs to it.
	if s.leaf != nil {
		end := at - 1
		if before {
			end--
		}
		s.leaf.body, s.leaf = s.raw[s.from:max(s.from, end)], nil
	}
	// An inner multipart without its closing line is fine at the end of the
	// message. Elsewhere a mail app may read on past this line.
	for _, inner := range s.open[k+1:] {
		if !inner.closed && next < s.end {
			inner.doubt, inner.subs = true, nil
		}
	}
	s.open = s.open[:k+1]
	if closing {
		p.closed = true
		return next
	}
	return s.part(next)
}

// part reads the header of the part at at and adds it to the innermost open
// multipart. It returns where to read on.
func (s *splitter) part(at int) int {
	top := len(s.open) - 1
	h, body := s.header(at)
	if s.count++; s.count > maxParts {
		s.giveUp(0)
		return body
	}
	fallback := "text/plain"
	if top >= 0 && s.open[top].media == "multipart/digest" {
		fallback = "message/rfc822"
	}
	n := h.node(fallback)
	if s.root == nil {
		s.root = n
	}
	if !h.sure() {
		if n.doubt = true; top >= 0 {
			s.giveUp(top)
		}
		return body
	}
	if top >= 0 {
		s.open[top].subs = append(s.open[top].subs, n)
	}
	if !n.multipart() {
		s.leaf, s.from = n, body
		return body
	}
	dash := []byte("--" + n.boundary)
	n.doubt = n.doubt || n.boundary == "" || len(n.boundary) > maxBoundary ||
		strings.TrimSpace(n.boundary) != n.boundary || n.boundary == unknown || len(s.open) >= maxDepth
	if n.doubt {
		return body
	}
	for k, outer := range s.open {
		// The lines of one would be boundary lines of the other too.
		if bytes.HasPrefix(dash, outer.dash) || bytes.HasPrefix(outer.dash, dash) ||
			cutMatches(outer.node.cut, n.boundary) || cutMatches(n.cut, outer.boundary) {
			s.giveUp(k)
			return body
		}
	}
	p := openPart{node: n, dash: dash}
	if n.cut != "" {
		p.cut = []byte("--" + n.cut)
	}
	s.open = append(s.open, p)
	return body
}

// header holds the fields of one header that say how to read the part.
type header struct {
	types, encodings, dispositions, ids []string
	// broken is set when the header is too long, has no end, has one field with
	// too many values, starts with an indented line, or has a line that some mail
	// apps read as two.
	broken bool
	// stray is set when a line that is not a field comes after a Content-Type.
	stray bool
}

// sure is false when mail apps may disagree about the type of the part, or
// about where its body starts. A stray line ends the header in some of them. That
// changes nothing in a part that is not shown, such as a PDF.
func (h *header) sure() bool {
	if h.broken || len(h.types) > 1 {
		return false
	}
	shown := len(h.types) > 0 && (hasPrefixFold(h.types[0], "text/") || hasPrefixFold(h.types[0], "multipart/"))
	return !h.stray || !shown
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// header reads the header at at and returns where the body starts. A line that
// is not a field is skipped. It does not end the header: a Content-Type below
// it would be missed, and the source of an HTML part taken for plain text. A
// field that is there twice with the same value counts once.
func (s *splitter) header(at int) (h *header, body int) {
	h = &header{}
	var field *[]string
	start, from := at, 0
	flush := func(end int) {
		if field != nil {
			value := strings.TrimSpace(unfold.Replace(string(s.raw[from:end])))
			switch {
			case slices.Contains(*field, value):
			case len(*field) == maxValues:
				h.broken = true
			default:
				*field = append(*field, value)
			}
			field = nil
		}
	}
	for at < len(s.raw) {
		line, next := s.line(at)
		if next-start > maxHeaderBytes {
			h.broken = true
			return h, at
		}
		if line = bytes.TrimSuffix(line, []byte("\r")); splitsHeader(line) {
			h.broken = true
		}
		if len(line) == 0 {
			flush(at)
			return h, next
		}
		if s.match(at) >= 0 || s.matchCut(at) >= 0 {
			h.broken = true
			return h, at
		}
		if line[0] != ' ' && line[0] != '\t' {
			flush(at)
			name, _, ok := bytes.Cut(line, []byte(":"))
			if ok {
				field, from = h.field(string(bytes.TrimSpace(name))), at+len(name)+1
			}
			if !ok || bytes.ContainsAny(bytes.TrimSpace(name), " \t") {
				h.stray = h.stray || len(h.types) > 0
			}
		} else if len(bytes.TrimSpace(line)) == 0 {
			// Not every mail app takes white space alone for a folded line.
			h.stray = h.stray || len(h.types) > 0 || field == &h.types
		}
		if at == start && (line[0] == ' ' || line[0] == '\t') {
			// It continues no field. Some mail apps read it as one.
			h.broken = true
		}
		at = next
	}
	flush(at)
	return h, at
}

var unfold = strings.NewReplacer("\r", "", "\n", "")

// splitsHeader reports whether a header line holds a CR that would change how
// the message is read if it were a line break.
func splitsHeader(line []byte) bool {
	if bytes.IndexByte(line, '\r') < 0 {
		return false
	}
	line = append(bytes.ToLower(line), '\r')
	for _, next := range []string{"\r\r", "\r--", "\rcontent-"} {
		if bytes.Contains(line, []byte(next)) {
			return true
		}
	}
	return false
}

func (h *header) field(name string) *[]string {
	switch strings.ToLower(name) {
	case "content-type":
		return &h.types
	case "content-transfer-encoding":
		return &h.encodings
	case "content-disposition":
		return &h.dispositions
	case "content-id":
		return &h.ids
	}
	return nil
}

// node returns the part a header describes. fallback is its type when the
// header names none.
func (h *header) node(fallback string) *node {
	n := &node{media: fallback}
	if len(h.types) > 0 {
		n.contentType(h.types[0])
	}
	if len(h.ids) > 0 {
		n.id = strings.Trim(h.ids[0], "<> ")
	}
	if len(h.encodings) > 0 {
		n.encoding = strings.ToLower(h.encodings[0])
	}
	switch n.encoding {
	case "quoted-printable", "base64":
	default:
		if !plainEncoding(n.encoding) {
			n.encoding = unknown
			break
		}
		n.encoding = ""
	}
	if len(h.encodings) > 1 {
		n.encoding = unknown
	}
	for i, field := range h.dispositions {
		kind, params, _ := strings.Cut(strings.ToLower(field), ";")
		if kind = strings.TrimSpace(kind); i > 0 && kind != n.disposition && (n.text() || n.multipart()) {
			n.doubt = true
		}
		n.disposition = kind
		n.named = n.named || strings.Contains(params, "name")
	}
	if n.multipart() {
		// A multipart has no transfer encoding (RFC 2045 section 6.4). Mail apps
		// do not agree on whether to undo one, or to show one that is attached.
		n.doubt = n.doubt || n.encoding != "" || !n.inline()
	}
	if n.media == "" && len(h.dispositions) == 1 && n.disposition == "attachment" {
		n.doubt = false // whatever it is, it is not shown
	}
	return n
}

// plainEncoding reports whether a transfer encoding leaves the body as it is.
// That includes common misspellings: no mail app decodes anything for them.
func plainEncoding(value string) bool {
	if strings.Contains(value, "base64") || strings.Contains(value, "quoted") {
		return false
	}
	if end := strings.IndexAny(value, "; \t("); end >= 0 {
		value = value[:end]
	}
	switch value {
	case "", "7bit", "8bit", "binary", "7-bit", "8-bit", "utf-8":
		return true
	}
	return false
}

// contentType reads a Content-Type value. One that cannot be read leaves the
// part in doubt.
func (n *node) contentType(value string) {
	media, params, err := mime.ParseMediaType(value)
	broken := errors.Is(err, mime.ErrInvalidMediaParameter)
	if (err != nil && !broken) || !strings.Contains(media, "/") {
		n.media, n.doubt = "", true
		return
	}
	n.media = media
	n.start, n.charset, n.boundary = params["start"], params["charset"], params["boundary"]
	_, n.named = params["name"]
	lower := strings.ToLower(value)
	if broken {
		// No parameter is returned when one of them is malformed.
		n.named = strings.Contains(lower, "name")
		n.start, _ = looseParam(value, "start")
		n.charset, _ = looseParam(value, "charset")
		var quoted bool
		n.boundary, quoted = looseParam(value, "boundary")
		if cut, _, ok := strings.Cut(n.boundary, "="); ok && !quoted {
			if n.cut = cut; cut == "" {
				n.boundary = ""
			}
		}
	}
	if strings.Contains(value, `\`) || (strings.Contains(value, "=?") && strings.Contains(value, "?=")) {
		// Not every mail app undoes these in a boundary, or in the same way.
		n.boundary = ""
	}
	n.start = strings.Trim(n.start, "<> ")
	// Not every mail app knows the parameter forms of RFC 2231.
	if strings.Contains(lower, "charset*") {
		n.charset = unknown
	}
	if strings.Contains(lower, "boundary*") {
		n.boundary = ""
	}
}

// looseParam returns a parameter of a Content-Type value that has a malformed
// parameter. It is "" when there is none, and unknown when it is there more
// than once or cannot be read in only one way.
func looseParam(value, name string) (param string, quoted bool) {
	lower := strings.ToLower(value)
	at := strings.Index(lower, name)
	if at < 0 {
		return "", false
	}
	if strings.Count(lower, name) > 1 || len(lower) != len(value) {
		return unknown, false
	}
	// The name may be the end of another one, or be in a comment.
	if before := value[:at]; !strings.HasSuffix(strings.TrimSpace(before), ";") || strings.Contains(before, "(") {
		return unknown, false
	}
	rest := strings.TrimSpace(value[at+len(name):])
	if !strings.HasPrefix(rest, "=") {
		return unknown, false
	}
	rest = strings.TrimSpace(rest[1:])
	if strings.HasPrefix(rest, `"`) {
		quoted, _, ok := strings.Cut(rest[1:], `"`)
		if !ok || strings.Contains(quoted, `\`) {
			return unknown, false
		}
		return quoted, true
	}
	end := strings.IndexAny(rest, "; \t")
	if end < 0 {
		end = len(rest)
	}
	// An equals sign must be quoted, but many senders do not. See matchCut.
	if strings.ContainsAny(rest[:end], `()<>@,:\"/[]?`) {
		return unknown, false
	}
	return rest[:end], false
}
