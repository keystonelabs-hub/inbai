// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"slices"
	"strings"
)

// opaqueMore stands for a margin set through var() that is not known here either, but not
// below 0: see varMargin.
const opaqueMore = "var(0)"

// What is known of a white-space or a text-wrap set through var(), next to opaqueMore for one
// that is read as normal: that lines may not wrap, or that spaces and line breaks may be kept.
// With opaqueValue both can be so.
const (
	opaqueLine  = "var(nowrap)"
	opaqueSpace = "var(pre-wrap)"
)

// pName is no property: it marks a custom property that can be below 0, or, with "line " or
// "space " before its name, one that can say what opaqueLine and opaqueSpace do. See sheet.define.
const pName = nProps

// pWider is no property either: it marks a declaration that can make text wider in a way that
// is not worked out here. See widerDecl.
const pWider = nProps + 1

// plainMore is true for 0, and for a number of 0 or more with a unit.
func plainMore(v string) bool {
	return !strings.ContainsAny(v, "(%") && validLength(v) && !belowZero(v)
}

// varMargin reads a margin of lengths of 0 or more and plain var() values, and returns
// var() with their names in it. For any other value it returns opaqueValue.
func varMargin(val string) string {
	names := ""
	for _, w := range cssWords(val, "") {
		if in, ok := strings.CutPrefix(w, "var("); ok {
			name, other, second := strings.Cut(strings.TrimSuffix(in, ")"), ",")
			name, w = cssTrim(name), cssTrim(other)
			if !plainName(name) {
				return opaqueValue
			}
			if names += " " + name; !second {
				continue
			}
		}
		if w != "auto" && !plainMore(w) {
			return opaqueValue
		}
	}
	return "var(" + cssTrim(names) + ")"
}

// plainName is true for the name of a custom property without an escape.
func plainName(s string) bool {
	return strings.HasPrefix(s, "--") && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x80 && !nameChar(byte(r)) })
}

// varSpace reads a white-space or a text-wrap that is one var(), and returns var() with its
// name in it, and the words that stand for it when nothing sets it. For any other value it
// returns opaqueValue.
func varSpace(val string) string {
	in, ok := strings.CutPrefix(val, "var(")
	name, other, _ := strings.Cut(strings.TrimSuffix(in, ")"), ",")
	if name = cssTrim(name); !ok || !plainName(name) || strings.ContainsAny(other, "()") {
		return opaqueValue
	}
	return "var(" + cssTrim(name+" "+asciiLower(other)) + ")"
}

// spaceWords says if one of the words in val keeps lines from wrapping, and if one keeps
// spaces or line breaks.
func spaceWords(val string) (line, space bool) {
	for _, w := range cssFields(strings.ReplaceAll(asciiLower(val), "!", " ")) {
		odd := strings.ContainsAny(w, `(\`) || strings.HasPrefix(w, "revert")
		line = line || odd || w == "nowrap" || w == "pre"
		space = space || odd || w == "pre" || strings.HasPrefix(w, "pre-") || strings.HasPrefix(w, "preserve") || w == "break-spaces"
	}
	return line, space
}

// define notes the custom properties in decls that can be below 0, and what is said of the
// letters in the message, and takes both out.
func (sh *sheet) define(decls []decl) []decl {
	return slices.DeleteFunc(decls, func(d decl) bool {
		switch d.p {
		case pName:
			sh.below[d.v] = true
			sh.work += 1 + len(d.v)/8
		case pWider:
			sh.missed = sh.missed || d.v == notRead
			sh.capitals = sh.capitals || strings.HasPrefix(d.v, capitals)
			sh.spaces = sh.spaces || d.v == spaces
			sh.widens = sh.widens || strings.HasPrefix(d.v, wider)
			sh.reflows = sh.reflows || strings.HasSuffix(d.v, reflows)
			sh.reorders = sh.reorders || d.v == reorders
			sh.hyphened = sh.hyphened || strings.HasPrefix(d.v, hyphened)
		default:
			return false
		}
		return true
	})
}

// settle works out which margins in decls are never below 0, and what a white-space can be,
// when every style in the message has been read. The result is the work it took.
func (sh *sheet) settle(decls []decl) (work int) {
	for i, d := range decls {
		if !strings.HasPrefix(d.v, "var(--") {
			continue
		}
		work += 1 + len(d.v)/8
		decls[i].v = opaqueMore
		names := cssFields(d.v[4 : len(d.v)-1])
		if d.p == pWhiteSpace || d.p == pTextWrap {
			line, space := spaceWords(strings.Join(names[1:], " "))
			line, space = line || sh.unread || sh.below["line "+names[0]], space || sh.unread || sh.below["space "+names[0]]
			switch {
			case line && space:
				decls[i].v = opaqueValue
			case line:
				decls[i].v = opaqueLine
			case space:
				decls[i].v = opaqueSpace
			}
			continue
		}
		if sh.unread || slices.ContainsFunc(names, func(name string) bool { return sh.below[name] }) {
			decls[i].v = opaqueValue
		}
	}
	return work
}

// skip notes that css is not read. It may set custom properties.
func (sh *sheet) skip(css string) {
	sh.unread = sh.unread || strings.Contains(css, "--") || strings.Contains(css, `\`)
	sh.widens = sh.widens || strings.Contains(strings.ReplaceAll(asciiLower(css), "text-size-adjust", ""), "size-adjust")
}
