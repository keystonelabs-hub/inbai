// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package mailbackend

import (
	"context"
	"errors"
	"slices"
	"time"
)

// ErrInvalid means the input holds bytes a backend must not write to its mail
// server, such as a line break in a search query or an inbox name the mail
// server would change or refuse.
var ErrInvalid = errors.New("invalid mail backend input")

// ErrExists means the mail server already has an account with the address a
// create asked for. The backend did not create or return that account.
var ErrExists = errors.New("mail account already exists")

// ErrNotFound means the account has no message with the id a read or a delete
// asked for, including an id that no message on that mail server can have. A
// transport may show its text: it names the message id and not the account.
var ErrNotFound = errors.New("message was not found")

// ErrNoInbox means the mail server has no account for the inbox id a call
// named. A transport may show its text: it does not name the account.
var ErrNoInbox = errors.New("inbox was not found")

// ErrBusy means the mail server refused the request because the account had
// too many calls at the same moment, and still did after a few tries. The
// server changed nothing, so the caller may send the same request again. The
// wrapped text names the server's limit for the log. A transport shows only
// this sentinel's text.
var ErrBusy = errors.New("the mail server is busy, try again")

// ErrUnsure means a send ended without a clear answer from the mail server, for
// example because the connection broke after the message went out. The mail
// server may have taken the message, so the service counts it as sent.
var ErrUnsure = errors.New("the mail server may have taken the message")

// InboxSpec is an address to create. Local is the part before the @.
// Domain is the name of the domain after it, and empty is the backend's own
// domain. The service decides which domains a caller may name. How a domain
// name maps to a record on the mail server, and which role record the account
// gets, is the backend's own configuration.
// QuotaBytes sets the account disk storage quota in bytes when greater than zero.
type InboxSpec struct {
	Local      string
	Domain     string
	QuotaBytes int64
}

// StorageQuota is the disk storage cap and usage for one inbox, in bytes.
// LimitBytes zero means no storage cap is set on the account.
type StorageQuota struct {
	LimitBytes int64 `json:"limitBytes"`
	UsedBytes  int64 `json:"usedBytes"`
}

// QuotaBackend is implemented by mail backends that read and set per-inbox storage quotas.
type QuotaBackend interface {
	GetStorageQuota(ctx context.Context, accountID string) (StorageQuota, error)
	SetStorageQuota(ctx context.Context, accountID string, limitBytes int64) error
}

// File is one attachment submitted with a message.
type File struct {
	Name string
	Type string
	Data []byte
}

// Attachment is one file stored on a message.
type Attachment struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int    `json:"size"`
	BlobID string `json:"blobId,omitempty"`
}

// Account is one mailbox the backend already has. Local is the part before the
// @ for an account in the backend's own domain, and the whole address for an
// account in another domain.
type Account struct {
	ID    string
	Local string
}

// Outbound is a message submitted as an existing account. It goes to To, Cc and Bcc. A
// backend never writes Bcc into the message or its stored copy, where a recipient or a
// reader of the inbox could see it: those addresses belong in the envelope only.
type Outbound struct {
	AccountID   string
	From        string
	To          string
	Cc          []string
	Bcc         []string
	Subject     string
	Body        string
	InReplyTo   []string
	References  []string
	Attachments []File
}

// Recipients returns every address the message goes to: To, then Cc, then Bcc.
func (o Outbound) Recipients() []string {
	return slices.Concat([]string{o.To}, o.Cc, o.Bcc)
}

// MaxTextBytes is the most bytes of a message's text a backend returns. A
// longer body is cut to at most this many bytes, never inside a UTF-8
// sequence, and the message has TextTruncated set.
const MaxTextBytes = 1 << 20

// Message is one message stored for an inbox.
//
// The Stalwart backend fills Subject, Preview, Text and attachment names with
// what a person sees in a mail app, as far as package visible can tell: text
// that an HTML message hides and characters that draw nothing are left out.
// The IMAP backend does the same for Subject, and for Text on a read. It gives
// no Preview and no Attachments.
type Message struct {
	ID      string `json:"id"`
	Subject string `json:"subject"`
	// Preview is the start of the text, on one line.
	Preview string `json:"preview"`
	// Text is the body. For an HTML message it is the visible text of the HTML
	// part, not the text/plain alternative, which a mail app does not show.
	Text          string `json:"text,omitempty"`
	TextTruncated bool   `json:"textTruncated,omitempty"`
	// HiddenTextRemoved is set when something was left out of Subject, Preview,
	// Text or an attachment name because a person would not see it. On a read
	// it covers all four. In a list or search result it covers the subject and
	// the body the preview was made from, not attachment names. It is also set
	// when an HTML body could not be read safely and was left out whole, and when
	// the HTML names a style sheet that is not read.
	HiddenTextRemoved bool      `json:"hiddenTextRemoved,omitempty"`
	MessageID         []string  `json:"messageId,omitempty"`
	InReplyTo         []string  `json:"inReplyTo,omitempty"`
	References        []string  `json:"references,omitempty"`
	ReceivedAt        time.Time `json:"receivedAt,omitempty"`
	From              string    `json:"from,omitempty"`
	ReplyTo           string    `json:"replyTo,omitempty"`
	// To, Cc and RecipientsIncomplete are what RecipientsOf gives. They are set on a read only.
	To                   []string     `json:"to,omitempty"`
	Cc                   []string     `json:"cc,omitempty"`
	RecipientsIncomplete bool         `json:"recipientsIncomplete,omitempty"`
	Attachments          []Attachment `json:"attachments,omitempty"`
	// Authentication is set on a message read, even when nothing was recorded,
	// so it marshals as {}. It is nil in list and search results, so the key is absent.
	Authentication *Authentication `json:"authentication,omitempty"`
	SenderAllowed  *bool           `json:"senderAllowed,omitempty"`
	// FromUnclear is set when the message does not have exactly one From field, or when From is
	// only one of several addresses in it. The sender allowlist does not match it then.
	FromUnclear bool `json:"-"`
}

// Backend is how the service layer stores and sends mail.
type Backend interface {
	// CreateInbox returns the new account's id, or ErrExists when the address is taken.
	CreateInbox(context.Context, InboxSpec) (string, error)
	// CreateInboxes returns one id per spec, in order. An empty id means the
	// address was already taken and the backend did not create that account.
	// With an error it returns the ids of the accounts that were created all the same,
	// each in the place of its spec, and an empty id does not say the address is taken.
	CreateInboxes(context.Context, []InboxSpec) ([]string, error)
	// Deliver submits one message. An error that wraps ErrUnsure means the mail server may
	// have taken it. Any other error means it did not. Without an error the message went out,
	// but not to the recipients it returns, which the mail server refused. They are in the order
	// of Outbound.Recipients. The sender may hear of them in no other way, and sending the
	// message again would give the others a second copy.
	Deliver(context.Context, Outbound) ([]Refusal, error)
	// SenderAddresses returns the addresses the account may send as.
	// The first is the account's own address. The service refuses any other sender.
	SenderAddresses(ctx context.Context, accountID string) ([]string, error)
	List(context.Context, string, Page) ([]Message, string, error)
	Search(context.Context, string, string, Page) ([]Message, string, error)
	Get(context.Context, string, string) (Message, error)
	Delete(context.Context, string, string) error
	ListInboxes(context.Context, Page) ([]Account, string, error)
	DeleteInbox(context.Context, string) error
	Download(context.Context, string, string) ([]byte, error)
}
