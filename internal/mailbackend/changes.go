// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package mailbackend

import (
	"context"
	"errors"
	"time"
)

// ErrChangesLost means the mail server can no longer report changes since the
// stored cursor, such as a JMAP cannotCalculateChanges or a changed IMAP
// uidvalidity. Asking again from the same cursor fails the same way.
var ErrChangesLost = errors.New("mail server cannot report changes since the stored state")

// ErrLoginRefused means the mail server answered a login with a refusal, such as
// for a wrong password. A lost connection, a timeout, a cancelled call, or an answer
// that the server cannot check logins now is not one. A mail server may ban an address after many refused logins, so background
// work must not repeat one quickly.
var ErrLoginRefused = errors.New("mail server refused the login")

// Delta is a JMAP change since a stored state cursor.
type Delta struct {
	State     string
	Created   []string
	Destroyed []string
	More      bool
}

// Watcher reports mailbox changes. The event cursor is the record. A webhook is only a hint to ask.
type Watcher interface {
	MailState(context.Context, string) (string, error)
	MailChanges(context.Context, string, string) (Delta, error)
}

// InboxChecker is a Watcher that can tell whether an inbox still exists.
// False with a nil error means the server said the inbox is gone. Any doubt is an error.
type InboxChecker interface {
	InboxExists(context.Context, string) (bool, error)
}

// OldLister is a Backend that can list only the mail received before a time. Mail without a
// received time may be in the list or not. An inbox that is gone may give an empty list.
type OldLister interface {
	ListBefore(ctx context.Context, accountID string, before time.Time, page Page) ([]Message, string, error)
}
