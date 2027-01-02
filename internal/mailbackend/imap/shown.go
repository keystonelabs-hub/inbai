// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/quotedprintable"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/visible"
)

// messageText returns the text a person sees when a mail app shows the message
// raw. Only its first limit bytes are read. The rules for which part is shown
// are those of visibleBody in package stalwart, repeated here on purpose: that
// one reads a JMAP body, where the server split and decoded the message.
//
// truncated reports that text is missing because of a size limit. removed
// reports that something was left out that a person would not see, or may not.
//
// When a part cannot be read for certain, no HTML part gives any text. Its
// style may hide text in the others. A text/plain part that was read still does.
func messageText(raw []byte, limit int) (text string, truncated, removed bool) {
	text, truncated, removed, _ = messageTextContext(context.Background(), raw, limit)
	return text, truncated, removed
}

func messageTextContext(ctx context.Context, raw []byte, limit int) (text string, truncated, removed bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", false, true, err
	}
	cut := len(raw) > limit
	if cut {
		raw = raw[:limit]
	}
	root := parseMessage(raw, cut)
	settled := root.settle()
	// While sure is true, every part that can change what is shown was read.
	sure := settled && !cut
	var html, plain []*node
	choose([]*node{root}, "multipart/mixed", false, &html, &plain)
	root.markShown(true)
	leaves := root.leaves(nil)

	// A plain part cut at the limit is only shorter. In any other message the
	// missing end could change what is shown.
	truncated, removed = cut, !settled || root.hasCut() || (cut && root.media != "text/plain")
	seesHTML := slices.ContainsFunc(html, func(n *node) bool { return n.media == "text/html" })
	var shown []*node
	texts := map[*node]string{}
	var pages []string
	var known []bool // for each page, if its charset is known for sure
	size := 0
	for _, n := range leaves {
		if !n.text() || !n.inline() {
			continue
		}
		listed, other := slices.Contains(html, n), slices.Contains(plain, n)
		// A plain part next to the HTML is its alternative, which is not shown.
		lost := !listed && (!other || !seesHTML)
		removed = removed || lost || (listed && n.drop)
		if n.media == "text/plain" {
			if !listed || n.drop {
				continue
			}
			value, over, err := n.decode()
			if err != nil && !errors.Is(err, errCharset) {
				sure, removed = false, true
				continue
			}
			value, gone := visible.Clean(value)
			gone = gone || err != nil
			truncated, removed = truncated || over, removed || gone
			shown, texts[n] = append(shown, n), value
			continue
		}
		if (!listed && !lost) || !sure {
			continue
		}
		// A part that is not shown is read as well: a mail app that shows all
		// parts as one page can use its styles in the others.
		value, over, err := n.decode()
		if size += len(value); over || size > mailbackend.MaxTextBytes {
			truncated, sure, removed = true, false, true
			continue
		}
		if err != nil {
			sure, removed = false, true
			continue
		}
		pages, known = append(pages, value), append(known, n.known)
		n.page = len(pages)
		if listed && !n.drop {
			shown = append(shown, n)
		}
	}
	if sure {
		clear, err := clearMarkupContext(ctx, pages, known)
		if err != nil {
			return "", false, true, err
		}
		if !clear {
			sure, removed = false, true
		}
	}
	if !sure {
		pages = make([]string, len(pages))
	} else if len(pages) > 0 {
		var gone bool
		pages, gone, err = visible.PartsContext(ctx, pages)
		if err != nil {
			return "", false, true, err
		}
		removed = removed || gone
	}
	var out []string
	for _, n := range shown {
		value := texts[n]
		if n.page > 0 {
			value = pages[n.page-1]
		}
		if strings.TrimSpace(value) != "" {
			out = append(out, value)
		}
	}
	for i := range len(out) - 1 {
		out[i] = strings.TrimRight(out[i], "\r\n")
	}
	text, over := capText([]byte(strings.Join(out, "\n\n")))
	return text, truncated || over, removed, nil
}

// settle drops what is inside a part that is in doubt, and returns whether
// there is none. Doubt inside a multipart/alternative is doubt about all of it:
// the part that cannot be read may be the one a mail app shows.
func (n *node) settle() bool {
	if n.multipart() {
		sure := len(n.subs) > 0
		for _, sub := range n.subs {
			sure = sub.settle() && sure
		}
		// The part a multipart/related starts with is the one shown (RFC 2387
		// section 3.2). Not every mail app looks for another than the first.
		other := n.media == "multipart/related" && n.start != "" && len(n.subs) > 0 && n.subs[0].id != n.start
		n.doubt = n.doubt || other || (n.alternative() && !sure)
		if n.doubt {
			n.subs = nil
		}
		return sure && !n.doubt
	}
	return !n.doubt
}

// choose fills html and plain with the parts a mail app shows when it prefers
// HTML and when it prefers plain text. It is parseStructure of RFC 8621 section
// 4.1.4 without the list of attachments.
func choose(parts []*node, within string, inAlternative bool, html, plain *[]*node) {
	count := func(list *[]*node) int {
		if list == nil {
			return -1
		}
		return len(*list)
	}
	add := func(list *[]*node, n *node) {
		if list != nil {
			*list = append(*list, n)
		}
	}
	hadHTML, hadPlain := count(html), count(plain)
	for i, n := range parts {
		if n.multipart() {
			choose(n.subs, n.media, inAlternative || n.alternative(), html, plain)
			continue
		}
		kind, _, _ := strings.Cut(n.media, "/")
		medium := kind == "image" || kind == "audio" || kind == "video"
		if n.doubt || !n.inline() || (!n.text() && !medium) ||
			(i > 0 && (within == "multipart/related" || (!medium && n.named))) {
			continue
		}
		if within == "multipart/alternative" {
			switch n.media {
			case "text/plain":
				add(plain, n)
			case "text/html":
				add(html, n)
			}
			continue
		}
		if inAlternative && n.media == "text/plain" {
			html = nil
		}
		if inAlternative && n.media == "text/html" {
			plain = nil
		}
		add(plain, n)
		add(html, n)
	}
	if within == "multipart/alternative" && html != nil && plain != nil {
		newHTML, newPlain := (*html)[hadHTML:], (*plain)[hadPlain:]
		if len(newPlain) == 0 {
			*plain = append(*plain, newHTML...)
		} else if len(newHTML) == 0 {
			*html = append(*html, newPlain...)
		}
	}
}

// markShown sets drop on each part that has a later alternative with text, and
// returns whether n holds text. shows is false when n itself has one. Mail apps
// do not agree on which of the two they show.
func (n *node) markShown(shows bool) (text bool) {
	if !n.multipart() {
		n.drop = !shows
		return n.disposition != "attachment" && n.text()
	}
	for _, sub := range slices.Backward(n.subs) {
		superseded := n.alternative() && text
		text = sub.markShown(shows && !superseded) || text
	}
	return text
}

// leaves appends the parts of n that hold no others to list.
func (n *node) leaves(list []*node) []*node {
	if !n.multipart() {
		return append(list, n)
	}
	for _, sub := range n.subs {
		list = sub.leaves(list)
	}
	return list
}

// maxDecoded is the most bytes read of one part before its charset is decoded.
// UTF-16 has two bytes for each one of English text in UTF-8.
const maxDecoded = 4 * mailbackend.MaxTextBytes

var errUnreadable = errors.New("imap: part cannot be read")

// decode returns the text of a text part in UTF-8, with LF line breaks, and
// whether it was cut to mailbackend.MaxTextBytes. With errCharset there is text.
func (n *node) decode() (text string, over bool, err error) {
	if n.doubt {
		return "", false, errUnreadable
	}
	var data []byte
	switch n.encoding {
	case "":
		data = n.body[:min(len(n.body), maxDecoded+1)]
	case "base64":
		data, err = decodeBase64(n.body, n.partial)
	case "quoted-printable":
		data, err = decodeQuotedPrintable(n.body)
	default:
		err = errUnreadable
	}
	if err != nil {
		return "", false, err
	}
	if over = len(data) > maxDecoded; over || n.partial {
		data = wholeRunes(data[:min(len(data), maxDecoded)])
	}
	text, n.known, err = decodeCharset(data, n.charset, n.media == "text/html")
	text, long := capText([]byte(strings.ReplaceAll(text, "\r\n", "\n")))
	return text, over || long, err
}

// wholeRunes returns data without a UTF-8 sequence that its end cuts in two.
func wholeRunes(data []byte) []byte {
	for back := 1; back < utf8.UTFMax && back <= len(data); back++ {
		if tail := data[len(data)-back:]; utf8.RuneStart(tail[0]) {
			if !utf8.FullRune(tail) {
				return data[:len(data)-back]
			}
			break
		}
	}
	return data
}

// decodeBase64 decodes up to a little over maxDecoded bytes. Characters outside
// the alphabet are ignored (RFC 2045 section 6.8). Data after the padding is an
// error: some mail apps stop at the padding and some read on.
func decodeBase64(body []byte, partial bool) ([]byte, error) {
	const most = (maxDecoded/3 + 2) * 4
	digits := make([]byte, 0, min(len(body), most))
	padded := false
	for _, c := range body {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '+', c == '/':
			if padded {
				return nil, errUnreadable
			}
			if digits = append(digits, c); len(digits) == most {
				return base64.StdEncoding.DecodeString(string(digits))
			}
		case c == '=':
			padded = true
		}
	}
	if partial && len(digits)%4 == 1 {
		digits = digits[:len(digits)-1]
	}
	return base64.RawStdEncoding.DecodeString(string(digits))
}

// decodeQuotedPrintable decodes up to maxDecoded+1 bytes.
func decodeQuotedPrintable(body []byte) ([]byte, error) {
	// The reader needs a buffer that holds the longest line. RFC 2045 allows 76
	// characters, but not every sender keeps to it.
	longest := 0
	for rest := body; len(rest) > 0; {
		line := bytes.IndexByte(rest, '\n') + 1
		if line == 0 {
			line = len(rest)
		}
		longest, rest = max(longest, line), rest[line:]
	}
	buffered := bufio.NewReaderSize(bytes.NewReader(body), min(longest+1, 3*maxDecoded))
	return io.ReadAll(io.LimitReader(quotedprintable.NewReader(buffered), maxDecoded+1))
}

// lookup returns the decoder of a charset, or an error when it is not known or
// a mail app may read it in another way.
func lookup(label string) (func(io.Reader) io.Reader, string, error) {
	enc, name := charset.Lookup(label)
	if enc == nil || name == "replacement" || name == "x-user-defined" {
		return nil, "", fmt.Errorf("imap: unknown charset %q", label)
	}
	if name == "gbk" {
		// Browsers read both in the same way.
		enc, name = charset.Lookup("gb18030")
	}
	return func(r io.Reader) io.Reader { return enc.NewDecoder().Reader(r) }, name, nil
}

// charsetReader decodes an encoded word in a header field. A language may follow
// the charset (RFC 2231 section 5).
func charsetReader(label string, input io.Reader) (io.Reader, error) {
	label, _, _ = strings.Cut(label, "*")
	decoder, _, err := lookup(label)
	if err != nil {
		return nil, err
	}
	return decoder(input), nil
}

// namedValue matches the value after the name. Some browsers skip control characters
// as white space.
const namedValue = `[\x00-\x20]*=[\x00-\x20]*["']?[\x00-\x20]*([^\s"'/>;]+)`

var (
	// metaCharset finds the charset in a meta tag, also one written in an odd way.
	metaCharset = regexp.MustCompile(`(?i)charset` + namedValue)
	// xmlCharset finds it in an XML declaration.
	xmlCharset = regexp.MustCompile(`(?i)(?:encoding|charset)` + namedValue)
)

const (
	bomUTF8    = "\xef\xbb\xbf"
	bomUTF16LE = "\xff\xfe"
	bomUTF16BE = "\xfe\xff"
)

// errCharset is returned with the text of a plain part whose charset cannot be
// used. A mail app may show other characters.
var errCharset = errors.New("imap: charset cannot be used")

// decodeCharset returns data in UTF-8. label is the charset in the header of the
// part, which goes before the one an HTML part names itself.
//
// For an HTML part, an error means that a mail app could read other tags or
// other names in it than we do. A plain part has none, so it is read as UTF-8
// then, and the error is errCharset.
//
// sure is false when a letter outside ASCII may be another one. In an HTML part,
// clearMarkup then looks at where they are.
func decodeCharset(data []byte, label string, page bool) (text string, sure bool, err error) {
	text, sure, err = decodeLabel(data, strings.ToLower(strings.TrimSpace(label)), page)
	if !page {
		if err != nil {
			return strings.ToValidUTF8(string(data), "\uFFFD"), false, errCharset
		}
		return text, sure, nil
	}
	if err != nil {
		return "", false, err
	}
	// Both draw nothing. They are what is left of a charset that has other
	// characters in place of the ASCII ones, when nothing names it.
	if strings.ContainsAny(text, "\x00\x1b") {
		return "", false, errUnreadable
	}
	return text, sure, nil
}

// foreignTag finds the start of an SVG or MathML element.
var foreignTag = regexp.MustCompile(`(?i)<(?:svg|math)`)

// clearMarkup reports whether the tags and styles of the HTML pages of a message can be
// read for certain. In the text of a page an unclear character is only drawn in
// another way. In a name it decides which style rule applies. sure tells for each
// page if its charset is known.
//
// The pages are parsed together, so all of them have the limits of one message. A mail
// app that shows them as one page can also use the styles of one for the attributes
// of another.
func clearMarkup(pages []string, sure []bool) bool {
	clear, err := clearMarkupContext(context.Background(), pages, sure)
	return err == nil && clear
}

func clearMarkupContext(ctx context.Context, pages []string, sure []bool) (bool, error) {
	// A character reference such as &eacute; is clear, so the ones that are not
	// get a mark before the page is parsed. It is from a private use area.
	const mark = '\ue000'
	marked, unclear := slices.Clone(pages), make([]bool, len(pages))
	foreign := slices.ContainsFunc(pages, foreignTag.MatchString)
	for i, page := range pages {
		marked[i] = strings.Map(func(c rune) rune {
			if c == utf8.RuneError || (!sure[i] && c >= utf8.RuneSelf) {
				unclear[i] = true
				return mark
			}
			return c
		}, page)
		// In some charsets the byte takes the bracket after it along, and the section
		// goes on past its end. Outside of SVG and MathML there are no such sections.
		if unclear[i] && foreign && strings.Contains(page, "<![CDATA[") {
			return false, nil
		}
	}
	if !slices.Contains(unclear, true) {
		return true, nil
	}
	docs, err := visible.ParseContext(ctx, marked...)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return false, cerr
		}
		return false, nil
	}
	names := map[string]bool{} // the attributes with an unclear value
	for i, doc := range docs {
		if !unclear[i] {
			continue
		}
		for n := range doc.Descendants() {
			if n.Type != html.ElementNode {
				continue
			}
			if strings.ContainsRune(n.Data, mark) || strings.ContainsRune(styleCode(n), mark) {
				return false, nil
			}
			for _, a := range n.Attr {
				if strings.ContainsRune(a.Key, mark) {
					return false, nil
				}
				if strings.ContainsRune(a.Val, mark) {
					if !aside(n, a) {
						return false, nil
					}
					names[a.Key] = true
				}
			}
		}
	}
	return len(names) == 0 || !tests(docs, names), nil
}

// styleText returns all text in the style element n, or "" when n is another
// element or in a style itself: the text of the outer one has all of it.
func styleText(n *html.Node) string {
	if n.Type != html.ElementNode || n.Data != "style" {
		return ""
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Data == "style" {
			return ""
		}
	}
	var b strings.Builder
	for c := range n.Descendants() {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

// styleCode returns the text of the style element n with a space for each comment.
// When it is not certain where the comments are, it returns all of the text.
func styleCode(n *html.Node) string {
	css := styleText(n)
	if !strings.Contains(css, "/*") || hasElement(n) {
		return css
	}
	var code strings.Builder
	for i := 0; i < len(css); {
		rest := css[i:]
		if strings.HasPrefix(rest, "/*") {
			end := strings.Index(rest[2:], "*/")
			if end < 0 {
				return css
			}
			code.WriteByte(' ')
			i += 2 + end + 2
			continue
		}
		size := cssPiece(rest)
		if size == 0 || strings.Contains(rest[:size], "/*") {
			return css
		}
		code.WriteString(rest[:size])
		i += size
	}
	return code.String()
}

// cssPiece returns the length of the string, the escaped character, the address or
// the other character that css starts with. It is 0 when that is not certain.
func cssPiece(css string) int {
	switch c := css[0]; {
	case c == '"' || c == '\'':
		for i := 1; i < len(css); i++ {
			switch css[i] {
			case c:
				return i + 1
			case '\\':
				i++
			case '\n', '\r', '\f':
				return 0
			}
		}
		return 0
	case c == '\\':
		// An escaped letter or digit can be part of the name url. A slash and a star start
		// a comment for some mail apps, also when the slash is escaped.
		if len(css) == 1 || !strings.Contains(`:/.!#%&*+,-@_`, css[1:2]) || strings.HasPrefix(css, `\/*`) {
			return 0
		}
		return 2
	case hasPrefixFold(css, "url("):
		inside := strings.TrimLeft(css[len("url("):], " \t\n\r\f")
		if inside != "" && (inside[0] == '"' || inside[0] == '\'') {
			return len(css) - len(inside)
		}
		end := strings.IndexAny(inside, `()"'\`)
		if end < 0 || inside[end] != ')' {
			return 0
		}
		return len(css) - len(inside) + end + 1
	}
	return 1
}

// aside is true for an attribute whose value does not change which text is
// shown, unless a style tests it: a description, a name or an address. Ordinary
// mail has letters such as å there. The title of a style sheet can switch it off,
// and so can the content of some meta elements change how a page is drawn.
func aside(n *html.Node, a html.Attribute) bool {
	if n.Namespace != "" || a.Namespace != "" {
		return false
	}
	switch a.Key {
	case "alt", "aria-label", "title":
		return n.Data != "style" && n.Data != "link"
	case "content":
		return n.Data == "meta" && !slices.ContainsFunc(n.Attr, func(other html.Attribute) bool {
			if other.Key != "name" {
				return other.Key == "http-equiv"
			}
			name := strings.ToLower(other.Val)
			return strings.Contains(name, "color-scheme") || strings.Contains(name, "viewport")
		})
	case "summary":
		return n.Data == "table"
	case "name":
		return n.Data == "a"
	case "placeholder":
		return n.Data == "input" || n.Data == "textarea"
	case "href":
		return n.Data == "a" || n.Data == "area"
	case "src":
		return n.Data == "img"
	}
	return false
}

// hasElement reports whether there is an element in n. In a style, a browser leaves
// out the text of one.
func hasElement(n *html.Node) bool {
	for c := range n.ChildNodes() {
		if c.Type == html.ElementNode {
			return true
		}
	}
	return false
}

// plainTest is an attribute test in a style, with its name written out.
var plainTest = regexp.MustCompile(`\[\s*([\w-]+)\s*(?:[\]=~^$*]|\|=)`)

// anImport is an @import in a style, or an at-rule that may be one, and webImport
// one that names a style sheet on a web server.
var (
	anImport  = regexp.MustCompile(`(?i)@(?:import|[\w-]*\\)`)
	webImport = regexp.MustCompile(`(?i)@import\s*(?:url\(\s*)?["']?(?:https?:)?//`)
)

// tests reports whether a style in one of the pages tests an attribute in names. A
// test that is not plain counts as one, and so does a style sheet in an address, which
// package visible may read. The function attr() does not: package visible takes any
// value for it.
func tests(docs []*html.Node, names map[string]bool) bool {
	for _, doc := range docs {
		for n := range doc.Descendants() {
			if n.Type != html.ElementNode {
				continue
			}
			if n.Data == "link" && slices.ContainsFunc(n.Attr, func(a html.Attribute) bool {
				return a.Key == "href" && strings.Contains(strings.ToLower(strings.Join(strings.Fields(a.Val), "")), "data:")
			}) {
				return true
			}
			if n.Data != "style" {
				continue
			}
			css := styleCode(n)
			if len(anImport.FindAllStringIndex(css, -1)) != len(webImport.FindAllStringIndex(css, -1)) {
				return true
			}
			plain := plainTest.FindAllStringSubmatch(css, -1)
			if len(plain) != strings.Count(css, "[") || hasElement(n) {
				return true
			}
			for _, test := range plain {
				if names[strings.ToLower(test[1])] {
					return true
				}
			}
		}
	}
	return false
}

// decodeLabel decodes data. sure is false when the header does not name its
// charset, or two names do not fit together, and it matters: data is not all
// ASCII. A page may name one itself, but not every mail app looks there.
func decodeLabel(data []byte, label string, page bool) (text string, sure bool, err error) {
	has := func(bom string) bool { return bytes.HasPrefix(data, []byte(bom)) }
	name := ""
	if label != "" {
		if _, name, err = lookup(label); err != nil {
			return "", false, err
		}
	}
	sure = true
	switch {
	case has(bomUTF16LE) || has(bomUTF16BE):
		// A byte order mark that does not fit the label is not looked into.
		order := "utf-16le"
		if has(bomUTF16BE) {
			order = "utf-16be"
		}
		if name != order && (!strings.HasPrefix(name, "utf-16") || label == name) {
			return "", false, errUnreadable
		}
		data, name = data[2:], order
	case (strings.HasPrefix(name, "utf-16") && label != name) || (has(bomUTF8) && (strings.HasPrefix(name, "utf-16") || name == "iso-2022-jp")):
		// UTF-16 without a byte order mark: mail apps do not agree on the order.
		return "", false, errUnreadable
	case has(bomUTF8):
		sure = name == "" || name == "utf-8"
		data, name = data[len(bomUTF8):], "utf-8"
	case label == "" || label == "us-ascii" || label == "ascii":
		sure = !slices.ContainsFunc(data, func(c byte) bool { return c >= utf8.RuneSelf })
		if name, err = guessCharset(data, page && label == "", sure); err != nil {
			return "", false, err
		}
	}
	if name == "utf-8" {
		return strings.ToValidUTF8(string(data), "\uFFFD"), sure, nil
	}
	if page && !strict(data, name) {
		return "", false, errUnreadable
	}
	decoder, _, err := lookup(name)
	if err != nil {
		return "", false, err
	}
	decoded, err := io.ReadAll(decoder(bytes.NewReader(data)))
	text = strings.ToValidUTF8(string(decoded), "\uFFFD")
	if page && multiByte[name] && strings.ContainsRune(text, utf8.RuneError) {
		// Some mail apps take the ASCII character after a bad byte as part of it.
		return "", false, errUnreadable
	}
	if page && name == "big5" && strings.ContainsAny(text, "\u0304\u030c") {
		// Four pairs of bytes are a letter and an accent. Chromium reads them as
		// something else.
		return "", false, errUnreadable
	}
	return text, sure, err
}

// multiByte are the charsets where a byte of a character can be an ASCII one,
// such as a quote or a bracket.
var multiByte = map[string]bool{
	"gb18030": true, "big5": true, "euc-kr": true, "euc-jp": true, "shift_jis": true,
	"iso-2022-jp": true, "utf-16le": true, "utf-16be": true,
}

// strict is false when data has bytes that are not valid in the charset name
// and that its decoder does not tell about.
func strict(data []byte, name string) bool {
	switch name {
	case "gb18030":
		for i := 0; i+1 < len(data); i++ {
			if data[i] <= 0x80 || data[i] == 0xff {
				continue
			}
			// Of a character of four bytes, the last two look like one of two.
			if i++; data[i] >= 0x3a && data[i] <= 0x3f {
				return false
			}
		}
	case "iso-2022-jp":
		return strictJIS(data)
	}
	return true
}

// strictJIS checks the escape sequences of ISO-2022-JP, and the bytes that its
// decoder does not refuse in the character set they switch to.
func strictJIS(data []byte) bool {
	set, escaped := byte('B'), false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if c == 0x1b {
			// Browsers draw a character between two sequences with nothing between.
			if escaped || i+2 >= len(data) {
				return false
			}
			switch string(data[i+1 : i+3]) {
			case "(B", "(J", "(I":
				set = data[i+2]
			case "$B", "$@":
				set = '$'
			default:
				return false
			}
			i, escaped = i+2, true
			continue
		}
		escaped = false
		switch set {
		case '$':
			if i++; i >= len(data) || c < 0x21 || c > 0x7e || data[i] < 0x21 || data[i] > 0x7e {
				return false
			}
		default:
			// In JIS X 0201, which is J, two characters are not those of ASCII.
			if c == 0x0e || c == 0x0f || (set == 'J' && (c == '\\' || c == '~')) {
				return false
			}
		}
	}
	return true
}

// guessCharset returns the charset of a part whose header names none: UTF-8 when
// data is valid UTF-8, else the one an HTML part names, else windows-1252.
func guessCharset(data []byte, page, ascii bool) (string, error) {
	name := "windows-1252"
	if page {
		named, err := namedCharset(data, ascii)
		if err != nil {
			return "", err
		}
		if named != "" {
			name = named
		}
	}
	if utf8.Valid(data) {
		return "utf-8", nil
	}
	return name, nil
}

// namedCharset returns the charset an HTML part names itself, or "". Not every
// mail app looks there, or in the same way, so it is an error when that would
// change how the part is read. ascii tells that data is all ASCII.
func namedCharset(data []byte, ascii bool) (name string, err error) {
	check := func(tag []byte, label *regexp.Regexp) error {
		// Some mail apps look before character references are decoded.
		for _, text := range []string{string(tag), html.UnescapeString(string(tag))} {
			for _, found := range label.FindAllStringSubmatch(text, -1) {
				_, next, err := lookup(found[1])
				if err != nil || strings.HasPrefix(next, "utf-16") ||
					(!ascii && (multiByte[next] || (name != "" && next != name))) {
					return errUnreadable
				}
				name = next
			}
		}
		return nil
	}
	const declaration = "<?xml"
	if start := bytes.TrimLeft(data, " \t\r\n\f\v\ufeff"); hasPrefixFold(string(start[:min(len(start), len(declaration))]), declaration) {
		if err := check(tags(start, declaration)[0], xmlCharset); err != nil {
			return "", err
		}
	}
	for _, tag := range tags(data, "<meta") {
		if err := check(tag, metaCharset); err != nil {
			return "", err
		}
	}
	return name, nil
}

// tagState is where in a tag a reader is.
type tagState uint8

const (
	tagEnd tagState = iota
	// As the HTML standard reads a tag: a quote counts only at the start of a value.
	beforeName
	inName
	beforeValue
	inValue
	inDouble
	inSingle
	// As a simpler reader does: every quote counts.
	loose
	looseDouble
	looseSingle
	tagStates
)

func (s tagState) next(c byte) tagState {
	space := c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
	switch {
	case (s == inDouble && c == '"') || (s == inSingle && c == '\''):
		return beforeName
	case (s == looseDouble && c == '"') || (s == looseSingle && c == '\''):
		return loose
	case s == inDouble || s == inSingle || s == looseDouble || s == looseSingle:
		return s
	case c == '>':
		return tagEnd
	case s == beforeValue && c == '"':
		return inDouble
	case s == beforeValue && c == '\'':
		return inSingle
	case s == beforeValue && !space:
		return inValue
	case s == inValue && space:
		return beforeName
	case s == loose && c == '"':
		return looseDouble
	case s == loose && c == '\'':
		return looseSingle
	case s == beforeValue || s == inValue || s == loose:
		return s
	case c == '/' || (s == beforeName && space):
		return beforeName
	case s == inName && c == '=':
		return beforeValue
	}
	return inName
}

// tags returns what follows each open in data, up to the end of the tag. It
// looks everywhere, also in a comment, a script or another tag, because mail apps
// do not agree on where those end. A tag goes on until it has ended for both
// readers of tagState, and one that has no end is the rest of the page.
//
// It takes one pass. Tags that overlap are returned as one.
func tags(data []byte, open string) (found [][]byte) {
	var states uint16 // a bit for each state that a reader of a tag is in
	from := 0
	for i, c := range data {
		if states != 0 {
			next := uint16(0)
			for s := beforeName; s < tagStates; s++ {
				if states&(1<<s) != 0 {
					next |= 1 << s.next(c)
				}
			}
			if states = next &^ (1 << tagEnd); states == 0 {
				found = append(found, data[from:i])
			}
		}
		if at := i + 1 - len(open); at >= 0 && data[at] == '<' && strings.EqualFold(string(data[at:i+1]), open) {
			if states == 0 {
				from = i + 1
			}
			states |= 1<<beforeName | 1<<loose
		}
	}
	if states != 0 {
		found = append(found, data[from:])
	}
	return found
}
