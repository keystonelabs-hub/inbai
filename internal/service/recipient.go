// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// MaxRecipients is the most addresses one email goes to: to, cc, and bcc together, without repeats.
const MaxRecipients = 50

// maxListed is the most entries cc and bcc may have together, repeats included. An entry must be
// read before it is known to be a repeat, so a list far over MaxRecipients is refused unread.
const maxListed = 10 * MaxRecipients

// plainRecipients returns msg with every recipient as plainAddress gives it. An address is kept
// once, compared without letter case: one in to is dropped from cc and bcc, and one in cc is
// dropped from bcc. The first address that is not plain, or more than MaxRecipients of them, is
// ErrInvalid for the whole email.
func plainRecipients(msg mailbackend.Outbound) (mailbackend.Outbound, error) {
	if listed := len(msg.Cc) + len(msg.Bcc); listed > maxListed {
		return msg, fmt.Errorf("%w: cc and bcc list %d addresses; one email may have at most %d recipients", ErrInvalid, listed, MaxRecipients)
	}
	seen := make(map[string]bool)
	plain := func(field string, raw []string) ([]string, error) {
		var out []string
		for _, one := range raw {
			address, err := plainAddress(one)
			if err != nil {
				return nil, &recipientError{err: err, to: field == "to", before: "; the address in " + field + " is ", name: quoted(one)}
			}
			if key := strings.ToLower(address); !seen[key] {
				seen[key] = true
				out = append(out, address)
			}
		}
		return out, nil
	}
	to, err := plain("to", []string{msg.To})
	if err != nil {
		return msg, err
	}
	msg.To = to[0]
	if msg.Cc, err = plain("cc", msg.Cc); err != nil {
		return msg, err
	}
	if msg.Bcc, err = plain("bcc", msg.Bcc); err != nil {
		return msg, err
	}
	if len(seen) > MaxRecipients {
		return msg, fmt.Errorf("%w: the email has %d recipients in to, cc, and bcc; at most %d are allowed", ErrInvalid, len(seen), MaxRecipients)
	}
	return msg, nil
}

// recipientError is a refusal because of one recipient. Its text is that of err, before, name and
// after. name is the address in quotes, or originalSender.
type recipientError struct {
	err                 error
	to                  bool // the recipient is the one in to
	before, name, after string
}

func (e *recipientError) Error() string { return e.err.Error() + e.before + e.name + e.after }
func (e *recipientError) Unwrap() error { return e.err }

// originalSender stands for the address a reply goes to, for a caller that may not read it.
const originalSender = "the original sender"

// withoutSender is the answer of a reply for a caller that left out to and may not read the
// inbox. to is where the reply went or was to go. The caller must not learn that address, so
// originalSender stands in its place. What the mail server or the suppression list says about it
// is left out too, because that text can hold the address.
func withoutSender(to string, refused []mailbackend.Refusal, err error) ([]mailbackend.Refusal, error) {
	hide := func(list []mailbackend.Refusal) []mailbackend.Refusal {
		list = slices.Clone(list)
		for i, one := range list {
			if strings.EqualFold(one.Address, to) {
				list[i] = mailbackend.Refusal{Address: originalSender, Reason: "the mail server refused this recipient"}
			}
		}
		return list
	}
	var bad *recipientError
	if errors.As(err, &bad) && bad.to {
		return nil, &recipientError{err: bad.err, to: true, before: bad.before, name: originalSender}
	}
	var refusal *mailbackend.RefusedError
	if errors.As(err, &refusal) {
		shown := *refusal
		shown.Description = "the reason is not shown, because it can name " + originalSender
		shown.Refused = hide(refusal.Refused)
		return nil, hiddenReason{err, &shown}
	}
	// The limit a minute names the domain of a recipient. It is left out whichever recipient it was:
	// a text that hides only the sender's domain would tell the caller which one it was.
	var limit errSendLimit
	if errors.As(err, &limit) && limit.per == "minute" {
		limit.scope = "to the domain of a recipient"
		return nil, limit
	}
	return hide(refused), err
}

// hiddenReason is an error of the mail server that shows the caller only what shown holds. Its
// own text, which goes to the log, is unchanged.
type hiddenReason struct {
	error
	shown *mailbackend.RefusedError
}

// Unwrap gives shown first, so errors.As finds it before the full one.
func (e hiddenReason) Unwrap() []error { return []error{e.shown, e.error} }

// maxQuoted is the most bytes of an address an error repeats. The longest address SMTP carries
// has 254.
const maxQuoted = 254

// quoted returns address in quotes for an error, cut between two letters when it is very long.
func quoted(address string) string {
	if len(address) <= maxQuoted {
		return fmt.Sprintf("%q", address)
	}
	return fmt.Sprintf("%q...", strings.ToValidUTF8(address[:maxQuoted], ""))
}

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
