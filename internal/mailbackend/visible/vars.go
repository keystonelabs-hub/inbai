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

// pName is no property: it marks a custom property that can be below 0. See sheet.define.
const pName = nProps

// pWider is no property either: it marks a declaration that can make text wider in a way that
// is not worked out here. See widerDecl.
const pWider = nProps + 1

// plainMore is true for 0, and for a number of 0 or more with a unit.
func plainMore(v string) bool {
	return v != "" && (v[0] == '.' || (v[0] >= '0' && v[0] <= '9')) && !strings.ContainsAny(v, "(%") && validLength(v)
}

// varMargin reads a margin of lengths of 0 or more and plain var() values, and returns
// var() with their names in it. For any other value it returns opaqueValue.
func varMargin(val string) string {
	names := ""
	for _, w := range splitTop(val, cssSpace) {
		if in, ok := strings.CutPrefix(w, "var("); ok {
			name, other, second := strings.Cut(strings.TrimSuffix(in, ")"), ",")
			name, w = cssTrim(name), cssTrim(other)
			if !strings.HasPrefix(name, "--") || strings.ContainsFunc(name, func(r rune) bool { return r < 0x80 && !nameChar(byte(r)) }) {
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

// define notes the custom properties in decls that can be below 0, and what is said of the
// letters in the message, and takes both out.
func (sh *sheet) define(decls []decl) []decl {
	return slices.DeleteFunc(decls, func(d decl) bool {
		switch d.p {
		case pName:
			sh.below[d.v] = true
			sh.work += 1 + len(d.v)/8
		case pWider:
			sh.capitals = sh.capitals || strings.HasPrefix(d.v, capitals)
			sh.widens = sh.widens || strings.HasPrefix(d.v, wider)
			sh.reflows = sh.reflows || strings.HasSuffix(d.v, reflows)
		default:
			return false
		}
		return true
	})
}

// settle works out which margins in decls are never below 0, when every style in the
// message has been read. The result is the work it took.
func (sh *sheet) settle(decls []decl) (work int) {
	for i, d := range decls {
		if !strings.HasPrefix(d.v, "var(--") {
			continue
		}
		work += 1 + len(d.v)/8
		decls[i].v = opaqueMore
		if sh.unread || slices.ContainsFunc(cssFields(d.v[4:len(d.v)-1]), func(name string) bool { return sh.below[name] }) {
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
