// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"encoding/base64"
	"strings"
	"unicode/utf8"
)

// maxSheets is how deep style sheets that are not in a style element can name each other.
const maxSheets = 4

// anImport reads an at-rule without a block. When it is an @import, the style sheet it
// names is read. late is true when it may stand after another rule, where a browser does
// not use it: it is then read as rules that may or may not apply. more is true when an
// @import can still follow the at-rule.
func (sh *sheet) anImport(rule string, cond int, late bool) (more bool) {
	name, rest := ident(spaced(rule[1:]))
	if name != "import" {
		return name == "charset" || name == "layer"
	}
	addr, rest, ok := sheetAddress(rest)
	if !ok {
		sh.miss()
		return false
	}
	for {
		word, after := ident(rest)
		if word != "layer" && word != "supports" {
			break
		}
		late, rest = true, cssTrim(after)
		if after != "" && after[0] == '(' {
			rest = cssTrim(after[min(matchParen(after, 0)+1, len(after)):])
		}
	}
	if late {
		cond = sh.perhaps(cond)
	}
	sh.load(addr, rest, cond)
	return true
}

// perhaps returns a condition inside cond that may or may not hold.
func (sh *sheet) perhaps(cond int) int {
	sh.conds = append(sh.conds, condition{parent: cond, fixed: maybe})
	return len(sh.conds) - 1
}

// when returns a condition inside cond that holds in the views with v on the axis by.
func (sh *sheet) when(cond int, by axis, v float64) int {
	sh.conds = append(sh.conds, condition{parent: cond, list: []mediaQuery{{base: yes, tests: []mediaTest{is01(by, v)}}}})
	return len(sh.conds) - 1
}

// miss notes that a style sheet could not be read. What it hides is not known.
func (sh *sheet) miss() { sh.missed, sh.unread, sh.reflows = true, true, true }

// load reads the style sheet at addr, for the screens in media. Only an address that holds
// the sheet itself can be read. A sheet on a web server is left out without a note. Some
// mail apps use such a sheet and others do not, so the message is read both ways.
func (sh *sheet) load(addr, media string, cond int) {
	if sh.work += 1 + len(addr)/8; sh.work > maxSteps {
		sh.tooBig = true
		return
	}
	cond, ok := sh.media(cond, media)
	if !ok {
		return
	}
	addr = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, strings.TrimFunc(addr, func(r rune) bool { return r <= ' ' }))
	head := asciiLower(addr[:min(len(addr), 8)])
	switch {
	case strings.HasPrefix(head, "//"), strings.HasPrefix(head, "http://"), head == "https://":
		return
	case !strings.HasPrefix(head, "data:"), sh.within == maxSheets:
		sh.miss()
		return
	}
	if sh.within == 0 {
		cond = sh.when(cond, axSheets, 1)
	}
	// Mail apps differ in which of several such sheets they use. So when there are several, no
	// rule in them shows what another one hides.
	sh.conds = append(sh.conds, condition{parent: cond, fixed: yes})
	cond = len(sh.conds) - 1
	if sh.first == 0 {
		sh.first = cond
	} else {
		sh.conds[sh.first].fixed, sh.conds[cond].fixed = maybe, maybe
	}
	addr, _, cut := strings.Cut(addr[len("data:"):], "#")
	css, ok := dataSheet(addr)
	if !ok || cut {
		sh.miss()
	}
	sh.within++
	sh.parse(stripComments(css), cond, 0)
	sh.within--
}

// dataSheet returns the style sheet in the address "data:" + s. ok is false when it is not
// CSS in UTF-8.
func dataSheet(s string) (css string, ok bool) {
	kind, body, ok := strings.Cut(s, ",")
	if !ok {
		return "", false
	}
	params := strings.Split(asciiLower(kind), ";")
	for i := range params {
		params[i] = strings.TrimSpace(params[i])
	}
	data := percentDecoded(body)
	if last := len(params) - 1; last > 0 && params[last] == "base64" {
		params = params[:last]
		packed := strings.TrimRight(strings.Join(cssFields(string(data)), ""), "=")
		var err error
		if data, err = base64.RawStdEncoding.DecodeString(packed); err != nil {
			return "", false
		}
	}
	if params[0] != "text/css" || !utf8.Valid(data) {
		return "", false
	}
	css = strings.TrimPrefix(string(data), "\uFEFF")
	for _, p := range params[1:] {
		if label, is := strings.CutPrefix(p, "charset="); is && !readable(strings.Trim(label, `"`), css) {
			return "", false
		}
	}
	if rest, is := strings.CutPrefix(css, `@charset "`); is {
		if label, _, _ := strings.Cut(rest, `"`); !readable(asciiLower(label), css) {
			return "", false
		}
	}
	return lineBreaks.Replace(css), true
}

// lineBreaks makes every line break in a style sheet a line feed, as a browser does.
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\f", "\n", "\x00", "\uFFFD")

// readable is true when css, which is valid UTF-8, says the same in the charset label.
func readable(label, css string) bool {
	switch label {
	case "utf-8", "utf8":
		return true
	case "us-ascii", "ascii":
		return !strings.ContainsFunc(css, func(r rune) bool { return r >= utf8.RuneSelf })
	}
	return false
}

// percentDecoded decodes each %xx in s. As in a browser, any other % stands for itself.
func percentDecoded(s string) []byte {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && hexVal(s[i+1]) >= 0 && hexVal(s[i+2]) >= 0 {
			out = append(out, byte(hexVal(s[i+1])<<4|hexVal(s[i+2])))
			i += 2
			continue
		}
		out = append(out, s[i])
	}
	return out
}

// ident reads the name at the start of s, in lower case and without escapes.
func ident(s string) (name, rest string) {
	name, rest = cssName(s)
	return asciiLower(name), rest
}

// cssName is ident for a name in which case matters.
func cssName(s string) (name, rest string) {
	i := 0
	for i < len(s) && nameChar(s[i]) {
		i++
	}
	if i == len(s) || s[i] != '\\' {
		return s[:i], s[i:]
	}
	var b strings.Builder
	b.WriteString(s[:i])
	for i < len(s) {
		switch {
		case escapes(s[i:]):
			r, n := escaped(s[i+1:])
			b.WriteRune(r)
			i += 1 + n
		case nameChar(s[i]):
			b.WriteByte(s[i])
			i++
		default:
			return b.String(), s[i:]
		}
	}
	return b.String(), ""
}

// sheetAddress reads the address at the start of s, which is a string or a url().
func sheetAddress(s string) (addr, rest string, ok bool) {
	s = cssTrim(s)
	inside := len(s) > 4 && asciiLower(s[:4]) == "url("
	if inside {
		s = strings.TrimLeft(s[4:], cssSpaces)
	}
	switch {
	case s == "":
		return "", "", false
	case s[0] == '"' || s[0] == '\'':
		end, broken := stringEnd(s, 0)
		if broken || strings.HasPrefix(s[end:], "\uFFFD") { // which stripComments put there
			return "", "", false
		}
		addr, rest = s[1:end], cssTrim(s[end:])
		addr = strings.TrimSuffix(addr, s[:1])
		if inside && rest != "" {
			if rest[0] != ')' {
				return "", "", false
			}
			rest = rest[1:]
		}
	case inside:
		end := 0
		for end < len(s) && s[end] != ')' {
			if s[end] == '\\' {
				end++
			}
			end++
		}
		end = min(end, len(s))
		addr, rest = cssTrim(s[:end]), s[min(end+1, len(s)):]
		if strings.ContainsAny(addr, `"'(`+cssSpaces) {
			return "", "", false
		}
	default:
		return "", "", false
	}
	if !strings.Contains(addr, `\`) {
		return addr, cssTrim(rest), true
	}
	var b strings.Builder
	for i := 0; i < len(addr); i++ {
		if addr[i] != '\\' {
			b.WriteByte(addr[i])
			continue
		}
		r, n := escaped(addr[i+1:])
		if n == 0 || addr[i+1] != '\n' {
			b.WriteRune(r)
		}
		i += n
	}
	return b.String(), cssTrim(rest), true
}
