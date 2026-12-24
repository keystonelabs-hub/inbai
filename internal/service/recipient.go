// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// plainAddress reads raw as one email address with nothing around it, such as bob@example.com.
// Anything else is ErrInvalid: a name or angle brackets, white space, a control character, or a
// character that cannot be seen inside it, a second @, or an empty part.
//
// The suppression list, the send counters, the idempotency hash, and the mail server all get the
// value it returns, so they mean the same recipient. White space around the address is dropped, as
// is one dot at the end of the domain. An international domain is returned in its ASCII form
// (xn--), because mail servers read both forms as one domain. An IP address in square brackets is
// returned in its standard form. Letter case is kept: the suppression
// list and the counters compare without it.
func plainAddress(raw string) (string, error) {
	address := strings.TrimSpace(raw)
	local, domain, ok := strings.Cut(address, "@")
	if !ok || local == "" || !utf8.ValidString(address) || strings.ContainsFunc(address, notPlain) ||
		strings.ContainsFunc(local, invisible) || strings.ContainsAny(local, `()<>[]:;@\,"`) {
		return "", errRecipient
	}
	domain, ok = plainDomain(strings.TrimSuffix(domain, "."))
	if !ok {
		return "", errRecipient
	}
	return local + "@" + domain, nil
}

var errRecipient = fmt.Errorf("%w: the recipient must be one plain address such as bob@example.com, with no name, white space, invisible character, or angle brackets, and with an IP address in square brackets", ErrInvalid)

func notPlain(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }

// invisible reports whether r shows nothing by itself, such as a zero-width space. Two addresses
// that differ only in such characters look the same. plainDomain needs no such check: the ASCII
// form of a domain leaves these characters out, or the domain is refused.
func invisible(r rune) bool {
	return unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// plainDomain returns the domain of an address, or false when it is not one. A domain of plain
// ASCII letters is returned as written. An IP address needs square brackets: no top-level domain
// starts with a digit, so a last part that does is refused.
func plainDomain(domain string) (string, bool) {
	if literal, ok := strings.CutPrefix(domain, "["); ok {
		literal, ok = strings.CutSuffix(literal, "]")
		if !ok {
			return "", false
		}
		return addressLiteral(literal)
	}
	if strings.ContainsFunc(domain, func(r rune) bool { return r > unicode.MaxASCII }) || strings.Contains(strings.ToLower(domain), "xn--") {
		ascii, err := idna.Lookup.ToASCII(domain)
		if err != nil {
			return "", false
		}
		domain = ascii
	}
	last := ""
	for label := range strings.SplitSeq(domain, ".") {
		if label == "" || strings.ContainsFunc(label, func(r rune) bool { return !domainRune(r) }) {
			return "", false
		}
		last = label
	}
	if last[0] >= '0' && last[0] <= '9' {
		return "", false
	}
	return domain, true
}

// addressLiteral returns the IP address between the square brackets of a domain in its one
// standard form: [192.0.2.1], or [IPv6:2001:db8::1] (RFC 5321 section 4.1.3). It is false for
// anything else, for a zone, and for an IPv4 address written as IPv6, which has its own form.
func addressLiteral(text string) (string, bool) {
	const tag = "IPv6:"
	v6 := len(text) > len(tag) && strings.EqualFold(text[:len(tag)], tag)
	if v6 {
		text = text[len(tag):]
	}
	ip, err := netip.ParseAddr(text)
	switch {
	case err != nil || ip.Zone() != "" || ip.Is4In6() || ip.Is4() == v6:
		return "", false
	case v6:
		return "[" + tag + ip.String() + "]", true
	}
	return "[" + ip.String() + "]", true
}

// suppressed looks address, a result of plainAddress, up on the suppression list. An address with
// an international domain is looked up in both forms, because an older server stored the domain as
// the mail server wrote it.
func (s *Service) suppressed(ctx context.Context, address string) (reason string, found bool, err error) {
	reason, found, err = s.feed.Suppressed(ctx, address)
	if err != nil || found {
		return reason, found, err
	}
	local, domain, _ := strings.Cut(address, "@")
	international, err := idna.Lookup.ToUnicode(domain)
	if err != nil || strings.EqualFold(international, domain) {
		return "", false, nil //nolint:nilerr // the domain has no other form
	}
	return s.feed.Suppressed(ctx, local+"@"+international)
}

// domainRune reports whether r may stand in a domain name. The underscore is not in host names, but
// some mail domains have one.
func domainRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_'
}
