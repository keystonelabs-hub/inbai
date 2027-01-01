// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package mailbackend

import (
	"io"
	"mime"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxListed is the most addresses of To, and of Cc, that a message read returns.
	maxListed = 100
	// maxListBytes is how much of all To fields together, and of all Cc fields, is read.
	maxListBytes = 64 << 10
	// maxAddressBytes is the longest address in SMTP: 64 octets, the @ and 255 octets
	// (RFC 5321, section 4.5.3.1).
	maxAddressBytes = 320
)

// RecipientsOf returns the addresses in the To and Cc fields of a message, in order, without
// their names. fields is its whole header. The sender wrote them, so they do not say who got the
// message. incomplete is true when the message names more than the two lists hold: one of them
// is full, or something in a field could not be read as an address. Bcc is never read.
func RecipientsOf(fields []HeaderField) (to, cc []string, incomplete bool) {
	to, toCut := listed(fields, "To")
	cc, ccCut := listed(fields, "Cc")
	return to, cc, toCut || ccCut
}

func listed(fields []HeaderField, name string) (out []string, incomplete bool) {
	left := maxListBytes
	for _, field := range fields {
		if !strings.EqualFold(strings.TrimRight(field.Name, " \t"), name) {
			continue
		}
		value := strings.TrimSpace(unfold.Replace(field.Value))
		if len(value) > left {
			value, incomplete = value[:max(0, strings.LastIndexByte(value[:left], ','))], true
			left = 0
		}
		left = max(0, left-len(value))
		addresses, all := addressList(value)
		incomplete = incomplete || !all
		for _, address := range addresses {
			if !readable(address) {
				incomplete = true
				continue
			}
			if len(out) == maxListed {
				return out, true
			}
			out = append(out, address)
		}
	}
	return out, incomplete
}

// namesOnly reads a name in any charset. The name is not returned, so its letters do not matter.
var namesOnly = mail.AddressParser{WordDecoder: &mime.WordDecoder{
	CharsetReader: func(_ string, input io.Reader) (io.Reader, error) { return input, nil },
}}

// unfold puts a field that is written over more lines on one line.
var unfold = strings.NewReplacer("\r", " ", "\n", " ")

// addressList returns the addresses in the unfolded value of one field. all is false when a part
// of the value was left out. Real mail has names that should be in quotes and are not, such as
// "bob@example.com <bob@example.com>", so what does not parse as a whole is read item by item.
func addressList(value string) (addresses []string, all bool) {
	if value == "" {
		return nil, true
	}
	if list, err := namesOnly.ParseList(value); err == nil {
		for _, one := range list {
			addresses = append(addresses, one.Address)
		}
		return addresses, true
	}
	items, all := listItems(value)
	for _, item := range items {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		if one, err := namesOnly.Parse(item); err == nil {
			addresses = append(addresses, one.Address)
			continue
		}
		start := strings.LastIndexByte(item, '<')
		if start < 0 || !strings.HasSuffix(item, ">") {
			all = false
			continue
		}
		// What is in other brackets can be an address too, and only the last one is returned.
		all = all && !strings.Contains(item[:start], "<")
		addresses = append(addresses, strings.TrimSpace(item[start+1:len(item)-1]))
	}
	return addresses, all
}

// listItems splits value at each comma, and at each semicolon as some mail apps write, that is
// not in quotes, in angle brackets or in a comment. closed is false when one of those does not
// end, so that the last item can hold more than one address.
func listItems(value string) (items []string, closed bool) {
	start, depth := 0, 0
	quoted, angle := false, false
	for i := 0; i < len(value); i++ {
		switch c := value[i]; {
		case c == '\\' && (quoted || depth > 0):
			i++
		case c == '"' && depth == 0:
			quoted = !quoted
		case quoted:
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case depth > 0:
		case c == '<':
			angle = true
		case c == '>':
			angle = false
		case (c == ',' || c == ';') && !angle:
			items = append(items, value[start:i])
			start = i + 1
		}
	}
	return append(items, value[start:]), !quoted && !angle && depth == 0
}

// readable reports whether address is one plain address that reads as what it is: one @, and
// nothing that draws nothing or ends an address in a header.
func readable(address string) bool {
	local, domain, ok := strings.Cut(address, "@")
	return ok && local != "" && domain != "" && len(address) <= maxAddressBytes && utf8.ValidString(address) &&
		!strings.ContainsAny(local, `()<>[]:;@\,"`) && !strings.ContainsAny(domain, `()<>;@\,"`) &&
		!strings.ContainsFunc(address, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r) ||
				unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
		})
}
