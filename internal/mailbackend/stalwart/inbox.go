// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// InboxInput names the account to create inside an existing domain.
type InboxInput struct {
	DomainID   string
	RoleID     string
	Local      string
	QuotaBytes int64
}

// Delivery is one message submitted as an existing account.
type Delivery struct {
	AccountID   string
	From        string
	To          string
	Subject     string
	Body        string
	InReplyTo   []string
	References  []string
	Attachments []mailbackend.File
}

// Message is one message in an inbox. See mailbackend.Message for what
// Subject, Preview, Text and HiddenTextRemoved hold.
type Message struct {
	ID                string                      `json:"id"`
	Subject           string                      `json:"subject"`
	Preview           string                      `json:"preview"`
	Text              string                      `json:"text,omitempty"`
	TextTruncated     bool                        `json:"textTruncated,omitempty"`
	HiddenTextRemoved bool                        `json:"hiddenTextRemoved,omitempty"`
	MessageID         []string                    `json:"messageId,omitempty"`
	InReplyTo         []string                    `json:"inReplyTo,omitempty"`
	References        []string                    `json:"references,omitempty"`
	ReceivedAt        time.Time                   `json:"receivedAt,omitempty"`
	From              string                      `json:"from,omitempty"`
	ReplyTo           string                      `json:"replyTo,omitempty"`
	Attachments       []Attachment                `json:"attachments,omitempty"`
	Authentication    *mailbackend.Authentication `json:"authentication,omitempty"`
	FromUnclear       bool                        `json:"-"` // see mailbackend.Message
}

// Attachment is one file on a stored message.
type Attachment struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int    `json:"size"`
	BlobID string `json:"blobId,omitempty"`
}

// maxLocalBytes is the longest name before the @ that SMTP carries: 64 octets
// (RFC 5321, section 4.5.3.1.1). Other mail servers may refuse a longer one.
const maxLocalBytes = 64

// localSymbols are the symbols besides letters, digits and dots that the mail
// server accepts in a name. It has no @, / or +: the mail server delivers mail
// for name+tag to name, so a name with a + could never get its own mail.
const localSymbols = "!#$%&'*-=?^_{|}~`"

// notLocalChar reports whether r may not be in an inbox name: it is not a
// letter or digit of any script, a dot, or one of localSymbols.
func notLocalChar(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '.' && !strings.ContainsRune(localSymbols, r)
}

// cleanLocal lowercases and trims an inbox name and refuses one the mail server
// would not store as given.
// A name holds letters or digits of any script, dots, and the symbols in
// localSymbols. A dot may not start or end it or come twice in a row, and it may
// not be longer than maxLocalBytes bytes.
// Stalwart drops whitespace and control characters inside a name, so the stored
// address would differ from the account. It refuses every other character, and
// the caller would see that as a gateway error.
// The error wraps mailbackend.ErrInvalid.
func cleanLocal(raw string) (string, error) {
	local := strings.ToLower(strings.TrimSpace(raw))
	if local == "" {
		return "", fmt.Errorf("%w: inbox name may not be empty", mailbackend.ErrInvalid)
	}
	if strings.ContainsAny(local, "@/") || strings.ContainsFunc(local, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return "", fmt.Errorf("%w: inbox name %q may not hold @, /, a space, or a control character", mailbackend.ErrInvalid, raw)
	}
	if i := strings.IndexFunc(local, notLocalChar); i >= 0 {
		r, _ := utf8.DecodeRuneInString(local[i:])
		return "", fmt.Errorf("%w: inbox name %q may hold only letters, digits, dots, and the symbols %s, not %U", mailbackend.ErrInvalid, raw, localSymbols, r)
	}
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return "", fmt.Errorf("%w: inbox name %q may not start or end with a dot or hold two dots in a row", mailbackend.ErrInvalid, raw)
	}
	if len(local) > maxLocalBytes {
		return "", fmt.Errorf("%w: inbox name is %d bytes long, the limit is %d", mailbackend.ErrInvalid, len(local), maxLocalBytes)
	}
	return local, nil
}

// CreateInbox creates a Stalwart account that can receive mail.
// An account that already has the address is mailbackend.ErrExists: unlike
// Bootstrap, it never returns the id of an account it did not create.
func CreateInbox(ctx context.Context, client *Client, in InboxInput) (string, error) {
	if client == nil {
		return "", fmt.Errorf("missing stalwart client")
	}
	local, err := cleanLocal(in.Local)
	if err != nil {
		return "", err
	}
	if in.DomainID == "" || in.RoleID == "" {
		return "", fmt.Errorf("inbox needs a domain and a role")
	}
	secret, err := randomSecret()
	if err != nil {
		return "", err
	}
	raw, err := client.invoke(ctx, "a", "x:Account/set", map[string]any{
		"create": map[string]any{
			"a": accountWithQuota(local, in.DomainID, in.RoleID, secret, in.QuotaBytes),
		},
	})
	if err != nil {
		return "", err
	}
	id, err := createdOnly(raw, "a")
	if accountExists(err) {
		return "", fmt.Errorf("account %s: %w", local, mailbackend.ErrExists)
	}
	return id, nameRefused(err)
}

// nameRefused turns a create refused as invalidPatch into an error that wraps
// mailbackend.ErrInvalid and keeps the server's reason. The refusal holds only
// a type and a text, so it is matched by type. It is the answer for a name the
// mail server does not accept. Any other error is returned as it is.
func nameRefused(err error) error {
	var refused *mailbackend.RefusedError
	if errors.As(err, &refused) && refused.Type == "invalidPatch" {
		return fmt.Errorf("%w: %s", mailbackend.ErrInvalid, refused.Error())
	}
	return err
}

// accountExists reports whether err is Stalwart refusing an account create
// because the address is taken. Stalwart 1.1 answers primaryKeyViolation;
// alreadyExists is the JMAP name other servers use.
func accountExists(err error) bool {
	var refused *mailbackend.RefusedError
	if !errors.As(err, &refused) {
		return false
	}
	return refused.Type == "primaryKeyViolation" || refused.Type == "alreadyExists"
}

// submitTimeout is how long Deliver waits for Stalwart to take a message, and to
// clean up after one it refused. The uploads before it are not part of it.
// Tests make it shorter.
var submitTimeout = time.Minute

// Deliver submits a message as the account. Stalwart delivers it. A caller that
// goes away before the submission stops it, and one that goes away later does not.
func Deliver(ctx context.Context, client *Client, msg Delivery) error {
	if client == nil {
		return fmt.Errorf("missing stalwart client")
	}
	if msg.AccountID == "" || msg.From == "" || msg.To == "" {
		return fmt.Errorf("delivery needs an account, a sender, and a recipient")
	}
	identityID, err := identityFor(ctx, client, msg.AccountID, msg.From)
	if err != nil {
		return err
	}
	roles, err := mailboxesByRole(ctx, client, msg.AccountID)
	if err != nil {
		return err
	}
	targetBox := roles["sent"]
	if targetBox == "" {
		targetBox = roles["drafts"]
	}
	if targetBox == "" {
		targetBox = roles["inbox"]
	}
	if targetBox == "" {
		return fmt.Errorf("account %s has no mailbox", msg.AccountID)
	}
	outbound := map[string]any{
		"mailboxIds": map[string]bool{targetBox: true},
		"from":       []any{map[string]any{"email": msg.From}},
		"to":         []any{map[string]any{"email": msg.To}},
		"subject":    msg.Subject,
		"keywords":   map[string]bool{"$seen": true},
		"textBody":   []any{map[string]any{"partId": "p", "type": "text/plain"}},
		"bodyValues": map[string]any{"p": map[string]any{"value": msg.Body}},
	}
	if len(msg.InReplyTo) > 0 {
		outbound["inReplyTo"] = msg.InReplyTo
	}
	if len(msg.References) > 0 {
		outbound["references"] = msg.References
	}
	if len(msg.Attachments) > 0 {
		files := make([]any, 0, len(msg.Attachments))
		for _, file := range msg.Attachments {
			blobID, err := client.upload(ctx, msg.AccountID, file.Type, file.Data)
			if err != nil {
				return err
			}
			kind := file.Type
			if kind == "" {
				kind = "application/octet-stream"
			}
			files = append(files, map[string]any{
				"blobId":      blobID,
				"name":        file.Name,
				"type":        kind,
				"disposition": "attachment",
			})
		}
		outbound["attachments"] = files
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// From here the mail server may take the message, so the answer is waited for even when
	// the caller has gone away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), submitTimeout)
	defer cancel()
	found, err := client.invokeMany(ctx, []jmapCall{
		{Name: "Email/set", ID: "e", Args: map[string]any{
			"accountId": msg.AccountID,
			"create":    map[string]any{"m": outbound},
		}},
		{Name: "EmailSubmission/set", ID: "s", Args: map[string]any{
			"accountId": msg.AccountID,
			"create": map[string]any{
				"s": map[string]any{
					"emailId":    "#m",
					"identityId": identityID,
					"envelope": map[string]any{
						"mailFrom": map[string]any{"email": msg.From},
						"rcptTo":   []any{map[string]any{"email": msg.To}},
					},
				},
			},
		}},
	})
	if err != nil {
		return markUnsure(err)
	}
	emailID, err := createdOnly(found["e"], "m")
	if err != nil {
		return markUnsure(fmt.Errorf("stalwart did not store the message: %w", err))
	}
	submissionID, err := createdOnly(found["s"], "s")
	if err != nil {
		return removeCopy(ctx, client, msg.AccountID, emailID, markUnsure(fmt.Errorf("stalwart did not submit the message: %w", err)))
	}
	// Stalwart answers created even when it refused every recipient and
	// queued nothing. A queued send, also one with a later sendAt, is
	// pending, so final right after create means the mail will not go out.
	if submissionUndoStatus(found["s"], "s") == "final" {
		refused := &mailbackend.RefusedError{Type: "notQueued", Description: notQueuedReason(ctx, client, msg.AccountID, submissionID)}
		return removeCopy(ctx, client, msg.AccountID, emailID, fmt.Errorf("stalwart did not queue the message: %w", refused))
	}
	return nil
}

// markUnsure returns the error of a submission, wrapped in
// mailbackend.ErrUnsure unless it says that Stalwart did not take the message.
// An error it does not know counts as unsure.
func markUnsure(err error) error {
	var notTaken notTakenError
	var refused *mailbackend.RefusedError
	var problem *methodError
	switch {
	case errors.Is(err, mailbackend.ErrBusy), errors.As(err, &notTaken), errors.As(err, &refused):
		return err
	case errors.As(err, &problem) && problem.CallID == "e" && problem.Type != "serverPartialFail":
		// Without the stored message there was nothing to submit. An error on the
		// submission itself can come after Stalwart queued the message.
		return err
	}
	return fmt.Errorf("%w: %w", mailbackend.ErrUnsure, err)
}

// removeCopy deletes the stored copy of a send that failed and returns
// failure, with a note when the copy could not be removed.
func removeCopy(ctx context.Context, client *Client, accountID, emailID string, failure error) error {
	if cleanup := DeleteMessage(ctx, client, accountID, emailID); cleanup != nil {
		return fmt.Errorf("%w (stored copy %s was not removed: %v)", failure, emailID, cleanup)
	}
	return failure
}

// submissionUndoStatus returns the undoStatus Stalwart gave the created
// submission, or "" when the answer has none.
func submissionUndoStatus(raw json.RawMessage, key string) string {
	var body struct {
		Created map[string]struct {
			UndoStatus string `json:"undoStatus"`
		} `json:"created"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return ""
	}
	return body.Created[key].UndoStatus
}

// notQueuedReason returns the SMTP reply Stalwart recorded for the refused
// recipient. Deliver sends to one recipient, so any entry is that one.
func notQueuedReason(ctx context.Context, client *Client, accountID, submissionID string) string {
	const fallback = "the mail server refused every recipient"
	raw, err := client.invoke(ctx, "g", "EmailSubmission/get", map[string]any{
		"accountId":  accountID,
		"ids":        []string{submissionID},
		"properties": []string{"deliveryStatus"},
	})
	if err != nil {
		return fallback
	}
	var got struct {
		List []struct {
			DeliveryStatus map[string]struct {
				SMTPReply string `json:"smtpReply"`
			} `json:"deliveryStatus"`
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return fallback
	}
	for _, sub := range got.List {
		for _, status := range sub.DeliveryStatus {
			if reply := strings.TrimSpace(status.SMTPReply); reply != "" {
				return reply
			}
		}
	}
	return fallback
}

// SenderAddresses returns the email of each JMAP Identity on the account, in the order Stalwart lists them.
func SenderAddresses(ctx context.Context, client *Client, accountID string) ([]string, error) {
	if client == nil {
		return nil, fmt.Errorf("missing stalwart client")
	}
	if accountID == "" {
		return nil, fmt.Errorf("sender addresses need an account")
	}
	found, err := identities(ctx, client, accountID)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(found))
	for _, one := range found {
		out = append(out, one.Email)
	}
	return out, nil
}

type identity struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// identities returns the account's JMAP Identities that have both an id and an email.
func identities(ctx context.Context, client *Client, accountID string) ([]identity, error) {
	raw, err := client.invoke(ctx, "i", "Identity/get", map[string]any{
		"accountId":  accountID,
		"ids":        nil,
		"properties": []string{"id", "email"},
	})
	if err != nil {
		return nil, err
	}
	var got struct {
		List []identity `json:"list"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, err
	}
	out := make([]identity, 0, len(got.List))
	for _, one := range got.List {
		if one.ID != "" && one.Email != "" {
			out = append(out, one)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("account %s has no identity", accountID)
	}
	return out, nil
}

// identityFor returns the id of the Identity whose email is from, compared case-insensitively.
func identityFor(ctx context.Context, client *Client, accountID, from string) (string, error) {
	found, err := identities(ctx, client, accountID)
	if err != nil {
		return "", err
	}
	for _, one := range found {
		if strings.EqualFold(one.Email, from) {
			return one.ID, nil
		}
	}
	return "", fmt.Errorf("account %s has no identity for %s", accountID, from)
}

// createdOnly returns the id Stalwart created for key. Unlike createdID, it
// treats every notCreated entry as a failure, so an existing object is never
// mistaken for one this call made. A notCreated entry is a
// mailbackend.RefusedError carrying the SetError type and description.
func createdOnly(raw json.RawMessage, key string) (string, error) {
	if raw == nil {
		return "", fmt.Errorf("stalwart %s: missing response", key)
	}
	var body setResult
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", err
	}
	if missing, ok := body.NotCreated[key]; ok {
		return "", fmt.Errorf("stalwart %s: %w", key, &mailbackend.RefusedError{Type: missing.Type, Description: missing.Description})
	}
	created, ok := body.Created[key]
	if !ok {
		return "", fmt.Errorf("stalwart %s: missing result", key)
	}
	if created.ID == "" {
		return "", fmt.Errorf("stalwart %s: missing id", key)
	}
	return created.ID, nil
}

func mailboxesByRole(ctx context.Context, client *Client, accountID string) (map[string]string, error) {
	raw, err := client.invoke(ctx, "m", "Mailbox/get", map[string]any{
		"accountId":  accountID,
		"ids":        nil,
		"properties": []string{"id", "role"},
	})
	if err != nil {
		return nil, err
	}
	var got struct {
		List []struct {
			ID   string `json:"id"`
			Role string `json:"role"`
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, err
	}
	roles := make(map[string]string, len(got.List))
	for _, box := range got.List {
		if box.Role != "" && box.ID != "" {
			roles[strings.ToLower(box.Role)] = box.ID
		}
	}
	return roles, nil
}

func inboxMailboxID(ctx context.Context, client *Client, accountID string) (string, error) {
	raw, err := client.invoke(ctx, "q", "Mailbox/query", map[string]any{
		"accountId": accountID,
		"filter":    map[string]any{"role": "inbox"},
	})
	if err != nil {
		return "", err
	}
	var query struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(raw, &query); err != nil {
		return "", err
	}
	if len(query.IDs) == 0 {
		return "", fmt.Errorf("account %s has no inbox", accountID)
	}
	return query.IDs[0], nil
}

// ListMessages returns the first page of messages in the account.
func ListMessages(ctx context.Context, client *Client, accountID string) ([]Message, error) {
	found, _, err := queryMessages(ctx, client, accountID, nil, mailbackend.Page{})
	return found, err
}
