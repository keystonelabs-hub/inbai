// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package mailbackend

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Refusal is one recipient the mail server refused.
// Reason is the server's reply, as ReplyText gives it.
type Refusal struct {
	Address string `json:"address"`
	Reason  string `json:"reason"`
}

// RefusedError means the mail server processed the request and refused one
// operation in it, such as a send over quota or from a sender it does not
// allow. Type and Description are the server's own reason, for example a JMAP
// SetError. A transport may show Reason to the caller. It does not show the text
// of other backend errors, which can name hosts and accounts.
type RefusedError struct {
	Type        string
	Description string
	// Recipients is how many recipients the refused email had, when it had more than one.
	// Error, which goes to the log, then leaves out what the server wrote: that can hold
	// the address of a Bcc recipient.
	Recipients int
	// Refused names the recipients the server refused, when it said which. Reason then
	// gives them in place of Description.
	Refused []Refusal
}

// Error is the text for the log.
func (e *RefusedError) Error() string {
	if e.Recipients <= 1 {
		return e.Reason()
	}
	text := e.Type
	var codes []string
	for _, one := range e.Refused {
		if code := replyCode(one.Reason); code != "" && !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	if len(codes) > 0 {
		text += " (" + strings.Join(codes, ", ") + ")"
	}
	return fmt.Sprintf("%s, for an email to %d recipients", text, e.Recipients)
}

// maxReasons is the most refused recipients Reason names.
const maxReasons = 5

// Reason is the text for the caller, who knows the recipients. It must not go to the log.
func (e *RefusedError) Reason() string {
	text := e.Description
	if len(e.Refused) > 0 {
		var reasons []string
		for _, one := range e.Refused[:min(len(e.Refused), maxReasons)] {
			reasons = append(reasons, one.Address+": "+one.Reason)
		}
		if more := len(e.Refused) - maxReasons; more > 0 {
			reasons = append(reasons, fmt.Sprintf("and %d more", more))
		}
		text = strings.Join(reasons, "; ")
	}
	if text == "" {
		return e.Type
	}
	return e.Type + ": " + text
}

// replyCode returns the SMTP code a refusal starts with, or "".
func replyCode(reply string) string {
	code, _, _ := strings.Cut(reply, " ")
	if len(code) != 3 || code[0] != '4' && code[0] != '5' || strings.Trim(code, "0123456789") != "" {
		return ""
	}
	return code
}

// maxReplyBytes is the most bytes of a reply ReplyText keeps.
const maxReplyBytes = 300

// ReplyText returns an SMTP reply on one line, cut between two letters when it is long. The
// server of the recipient writes it, so what cannot be printed is left out.
func ReplyText(reply string) string {
	text := strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, strings.ToValidUTF8(reply, ""))
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > maxReplyBytes {
		text = strings.ToValidUTF8(text[:maxReplyBytes], "") + "..."
	}
	if text == "" {
		return "the mail server gave no reason"
	}
	return text
}
