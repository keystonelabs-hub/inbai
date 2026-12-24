// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"fmt"
	"net/mail"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

const maxAllowlist = 100

// SetAllowlist replaces the sender allowlist for one inbox.
// An empty list removes it. A list for an inbox the mail server does not have is ErrNotFound.
// An operator may do this, and so may an agent with manage on that inbox.
// A read grant does not. The list is a signal on a later message read. It does not reject mail.
// A call that changes nothing writes no audit row.
func (s *Service) SetAllowlist(ctx context.Context, caller Caller, inbox string, senders []string) error {
	if inbox == "" || strings.ContainsAny(inbox, " \t") {
		return fmt.Errorf("%w: allowlist needs an inbox", ErrInvalid)
	}
	if err := s.permitManage(ctx, caller, inbox); err != nil {
		return err
	}
	if len(senders) > maxAllowlist {
		return fmt.Errorf("%w: an allowlist holds at most %d senders", ErrInvalid, maxAllowlist)
	}
	normalized, err := normalizeSenders(senders)
	if err != nil {
		return err
	}
	// Clearing a list stores nothing, so it does not ask the mail server.
	if len(normalized) > 0 {
		if err := s.inboxExists(ctx, inbox); err != nil {
			return err
		}
	}
	changed, err := s.storeAllowlist(ctx, inbox, normalized)
	if err != nil || !changed {
		return err
	}
	// The list is stored, so the row is written also when the caller is gone.
	return s.record(context.WithoutCancel(ctx), caller, "allowlist.set", inbox)
}

// Allowlist returns the stored senders. set is false when the inbox has no list.
// An operator, a read grant, or a manage grant on that inbox may read it.
func (s *Service) Allowlist(ctx context.Context, caller Caller, inbox string) ([]string, bool, error) {
	if inbox == "" || strings.ContainsAny(inbox, " \t") {
		return nil, false, fmt.Errorf("%w: allowlist needs an inbox", ErrInvalid)
	}
	if err := s.permitAllowlistRead(ctx, caller, inbox); err != nil {
		return nil, false, err
	}
	senders, set, err := s.allowlist(ctx, inbox)
	if err != nil || senders == nil {
		senders = []string{}
	}
	return senders, set, err
}

func (s *Service) permitManage(ctx context.Context, caller Caller, inbox string) error {
	if caller.Operator {
		return nil
	}
	return s.permit(ctx, caller, inbox, PermManage)
}

func (s *Service) permitAllowlistRead(ctx context.Context, caller Caller, inbox string) error {
	if caller.Operator {
		return nil
	}
	ok, err := s.allowed(ctx, caller, inbox, PermRead)
	if err != nil || ok {
		return err
	}
	return s.permit(ctx, caller, inbox, PermManage)
}

func (s *Service) applyAllowlist(ctx context.Context, inbox string, msg *mailbackend.Message) error {
	senders, set, err := s.allowlist(ctx, inbox)
	if err != nil || !set {
		return err
	}
	match := !msg.FromUnclear && senderMatches(msg.From, senders)
	msg.SenderAllowed = &match
	return nil
}

// storeAllowlist reports whether the stored list changed. senders is sorted.
func (s *Service) storeAllowlist(ctx context.Context, inbox string, senders []string) (changed bool, err error) {
	if s.db != nil {
		if len(senders) == 0 {
			return s.db.DeleteAllowlist(ctx, inbox)
		}
		return s.db.SaveAllowlist(ctx, inbox, senders)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.allow == nil {
		s.allow = map[string][]string{}
	}
	old, had := s.allow[inbox]
	if len(senders) == 0 {
		delete(s.allow, inbox)
		return had, nil
	}
	if had && slices.Equal(old, senders) {
		return false, nil
	}
	s.allow[inbox] = append([]string(nil), senders...)
	return true, nil
}

func (s *Service) allowlist(ctx context.Context, inbox string) ([]string, bool, error) {
	if s.db != nil {
		return s.db.Allowlist(ctx, inbox)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	senders, ok := s.allow[inbox]
	if !ok {
		return nil, false, nil
	}
	return append([]string(nil), senders...), true, nil
}

func normalizeSenders(raw []string) ([]string, error) {
	seen := map[string]struct{}{}
	var out []string
	for _, item := range raw {
		one, err := normalizeSender(item)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[one]; ok {
			continue
		}
		seen[one] = struct{}{}
		out = append(out, one)
	}
	sort.Strings(out)
	return out, nil
}

func normalizeSender(raw string) (string, error) {
	sender := lowerASCII(strings.TrimSpace(raw))
	if sender == "" || strings.ContainsAny(sender, " \t<>/,\\") {
		return "", fmt.Errorf("%w: %q is not an address or a domain", ErrInvalid, raw)
	}
	local, domain, addressed := strings.Cut(sender, "@")
	if addressed {
		if local == "" || strings.Contains(domain, "@") || !domainName(domain) {
			return "", fmt.Errorf("%w: %q is not an address or a domain", ErrInvalid, raw)
		}
		return sender, nil
	}
	if !domainName(sender) {
		return "", fmt.Errorf("%w: %q is not an address or a domain", ErrInvalid, raw)
	}
	return sender, nil
}

func domainName(value string) bool {
	if value == "" || strings.HasPrefix(value, ".") || strings.HasSuffix(value, ".") || strings.Contains(value, "..") {
		return false
	}
	for _, r := range value {
		if r != '.' && r != '-' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func senderMatches(from string, senders []string) bool {
	addr := senderAddress(from)
	_, domain, ok := strings.Cut(addr, "@")
	if !ok || domain == "" || !plainLocal(addr[:strings.LastIndexByte(addr, '@')]) {
		return false
	}
	for _, item := range senders {
		if item == addr || item == domain {
			return true
		}
	}
	return false
}

// lowerASCII lowers the letters A to Z. Only they have another case in an address.
func lowerASCII(s string) string {
	out := []byte(s)
	for i, c := range out {
		if 'A' <= c && c <= 'Z' {
			out[i] = c + 'a' - 'A'
		}
	}
	return string(out)
}

// senderAddress returns the one address in a From value, in lower case, or "" when there is
// not exactly one. It is the address a reply without a Reply-To goes to.
func senderAddress(from string) string {
	if !hasBracket(from) {
		from = strings.TrimSpace(from)
		if !plainLocal(from[:max(strings.LastIndexByte(from, '@'), 0)]) {
			return ""
		}
	}
	if list, err := mail.ParseAddressList(from); err == nil {
		if len(list) != 1 {
			return ""
		}
		return lowerASCII(list[0].Address)
	}
	// Package mail refuses some values that hold one address all the same, such as a name in
	// a charset it does not know, or the address itself as the name. Take the address only
	// when nothing else can be one.
	const special = ",;()\"\\\r\n\x00"
	name, rest := "", from
	if at := strings.IndexByte(from, '<'); at >= 0 {
		name, rest = strings.TrimSpace(from[:at]), from[at:]
	}
	inName := special
	if len(name) > 1 && name[0] == '"' && name[len(name)-1] == '"' {
		name, inName = name[1:len(name)-1], "\"\\\r\n\x00"
	}
	if strings.ContainsAny(name, inName) || strings.ContainsAny(rest, special) ||
		strings.Count(rest, "@") != 1 || strings.Count(rest, "<") > 1 {
		return ""
	}
	addr := lowerASCII(firstAddress(from))
	for _, word := range strings.Fields(name) {
		if strings.Contains(word, "@") && lowerASCII(strings.Trim(word, "'")) != addr {
			return ""
		}
	}
	return addr
}

// hasBracket reports whether a From value has its address in angle brackets. A bracket in a
// quoted text or in a comment does not count.
func hasBracket(from string) bool {
	quoted, depth := false, 0
	for i := 0; i < len(from); i++ {
		switch c := from[i]; {
		case c == '\\':
			i++
		case c == '"' && depth == 0:
			quoted = !quoted
		case quoted:
		case c == '(':
			depth++
		case c == ')':
			depth = max(depth-1, 0)
		case c == '<' && depth == 0:
			return true
		}
	}
	return false
}

// plainLocal reports whether the text before the @ of an address can only be read as a part
// of that address.
func plainLocal(local string) bool {
	return !strings.Contains(local, "=?") && !strings.ContainsFunc(local, func(r rune) bool {
		return r == ':' || unicode.IsControl(r) || unicode.IsSpace(r) && r != ' '
	})
}
