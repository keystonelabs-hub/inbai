// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// sendTo sends msg to a fake server that answers each RCPT with onRcpt. It returns the
// commands, the RCPT lines and the bytes after DATA.
func sendTo(t *testing.T, msg mailbackend.Outbound, onRcpt func(line string) string) (refused []mailbackend.Refusal, commands, envelope, data string, err error) {
	t.Helper()
	var seen, rcpt, body record
	backend := &Backend{accounts: ada, smtp: fakeSMTPTLS(t, nil, fakeOptions{
		onRcpt: func(line string) string {
			rcpt.add(line)
			return onRcpt(line)
		},
		onData: body.add,
	}, &seen)}
	refused, err = backend.Deliver(context.Background(), msg)
	return refused, seen.String(), rcpt.String(), strings.ReplaceAll(body.String(), "\n|", "\n"), err
}

func TestDeliverPutsBccInTheEnvelopeOnly(t *testing.T) {
	msg := outbound()
	msg.Cc = []string{"cat@example.com", "dan@example.com"}
	msg.Bcc = []string{"secret.eve@example.com"}
	refused, commands, envelope, data, err := sendTo(t, msg, always(""))
	if err != nil || refused != nil {
		t.Fatalf("refused %v err %v", refused, err)
	}
	if want := "RCPT TO:<bob@example.com>|RCPT TO:<cat@example.com>|RCPT TO:<dan@example.com>|RCPT TO:<secret.eve@example.com>"; envelope != want {
		t.Errorf("envelope %s, want %s", envelope, want)
	}
	if want := "plain MAIL|plain RCPT|plain RCPT|plain RCPT|plain RCPT|plain DATA"; !strings.Contains(commands, want) {
		t.Errorf("commands %s", commands)
	}
	if low := strings.ToLower(data); strings.Contains(low, "bcc") || strings.Contains(low, "secret.eve") {
		t.Errorf("the message names the bcc recipient:\n%s", data)
	}
	header, _ := parseSent(t, data)
	if header.Get("To") != "bob@example.com" || header.Get("Cc") != "cat@example.com, dan@example.com" {
		t.Errorf("to %q cc %q", header.Get("To"), header.Get("Cc"))
	}
	if _, _, _, data, err := sendTo(t, outbound(), always("")); err != nil || strings.Contains(strings.ToLower(data), "cc:") {
		t.Errorf("without cc: err %v\n%s", err, data)
	}
}

func TestDeliverSendsNothingWhenOneRecipientIsRefused(t *testing.T) {
	msg := outbound()
	msg.Cc, msg.Bcc = []string{"cat@example.com"}, []string{"dan@example.com"}
	for _, bad := range []string{"bob", "cat", "dan"} {
		refused, commands, _, data, err := sendTo(t, msg, func(line string) string {
			if strings.Contains(line, bad) {
				return "550 5.1.1 no such user"
			}
			return ""
		})
		var refusal *mailbackend.RefusedError
		if refused != nil || !errors.As(err, &refusal) || errors.Is(err, mailbackend.ErrUnsure) {
			t.Fatalf("%s: refused %v err %v", bad, refused, err)
		}
		if got, want := refusal.Reason(), "550: "+bad+"@example.com: 5.1.1 no such user"; got != want {
			t.Errorf("%s: reason %q, want %q", bad, got, want)
		}
		if got, want := err.Error(), "smtp RCPT: 550, for an email to 3 recipients"; got != want {
			t.Errorf("%s: error %q, want %q", bad, got, want)
		}
		if strings.Contains(commands, "DATA") || data != "" {
			t.Errorf("%s: the message was sent to the others: %s", bad, commands)
		}
	}
}

func TestDeliverChecksEveryRecipientBeforeItConnects(t *testing.T) {
	for _, bad := range []string{"", "eve@example.com\r\nX-Evil: 1", "eve@example.com\nX-Evil: 1", "eve@example.com, mal@example.com", "Eve <eve@example.com>", strings.Repeat("e", maxLineBytes) + "@example.com"} {
		for _, field := range []string{"cc", "bcc"} {
			msg := outbound()
			if field == "cc" {
				msg.Cc = []string{"cat@example.com", bad}
			} else {
				msg.Bcc = []string{"cat@example.com", bad}
			}
			_, commands, _, _, err := sendTo(t, msg, always(""))
			if !errors.Is(err, mailbackend.ErrInvalid) || !strings.Contains(err.Error(), ": "+field+" must be") || commands != "" {
				t.Errorf("%s %.60q: err %v, commands %s", field, bad, err, commands)
			}
		}
	}
}

func TestCcIsFolded(t *testing.T) {
	msg := outbound()
	for i := range 48 {
		msg.Cc = append(msg.Cc, fmt.Sprintf("person%d@department.example.com", i))
	}
	msg.Cc = append(msg.Cc, strings.Repeat("a", maxAddressBytes-len("@example.com"))+"@example.com")
	raw := string(messageBytes(msg, "ada@example.com"))
	header, _ := parseSent(t, raw)
	list, err := mail.ParseAddressList(header.Get("Cc"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, one := range list {
		got = append(got, one.Address)
	}
	equal(t, "cc", got, msg.Cc)
	_, after, _ := strings.Cut(raw, "\r\nCc:")
	field, _, _ := strings.Cut(after, "\r\nSubject:")
	lines := strings.Split(field, "\r\n")
	for i, line := range lines {
		if i == 0 {
			line = "Cc:" + line
		} else if line == "" || line[0] != ' ' {
			t.Errorf("line %q is not part of the field", line)
		}
		if len(line) > 78 && !strings.Contains(line, "aaaa") {
			t.Errorf("a line of %d characters: %q", len(line), line)
		}
	}
	if len(lines) < 10 {
		t.Errorf("cc is on %d lines", len(lines))
	}
}

// The service and Deliver check the addresses. A break that got past both still adds no field.
func TestCcCannotAddAHeaderField(t *testing.T) {
	msg := outbound()
	msg.Cc = []string{"cat@example.com\r\nX-Evil: 1", "dan@example.com\n\nbody"}
	header, _ := parseSent(t, string(messageBytes(msg, "ada@example.com")))
	if header.Get("X-Evil") != "" {
		t.Errorf("header %v", header)
	}
}
