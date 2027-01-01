// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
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

// Delivery is one message submitted as an existing account. See mailbackend.Outbound.
type Delivery struct {
	AccountID   string
	From        string
	To          string
	Cc          []string
	Bcc         []string
	Subject     string
	Body        string
	InReplyTo   []string
	References  []string
	Attachments []mailbackend.File
}

// Message is one message in an inbox. See mailbackend.Message for what
// Subject, Preview, Text and HiddenTextRemoved hold.
type Message struct {
	ID                   string                      `json:"id"`
	Subject              string                      `json:"subject"`
	Preview              string                      `json:"preview"`
	Text                 string                      `json:"text,omitempty"`
	TextTruncated        bool                        `json:"textTruncated,omitempty"`
	HiddenTextRemoved    bool                        `json:"hiddenTextRemoved,omitempty"`
	MessageID            []string                    `json:"messageId,omitempty"`
	InReplyTo            []string                    `json:"inReplyTo,omitempty"`
	References           []string                    `json:"references,omitempty"`
	ReceivedAt           time.Time                   `json:"receivedAt,omitempty"`
	From                 string                      `json:"from,omitempty"`
	ReplyTo              string                      `json:"replyTo,omitempty"`
	To                   []string                    `json:"to,omitempty"`
	Cc                   []string                    `json:"cc,omitempty"`
	RecipientsIncomplete bool                        `json:"recipientsIncomplete,omitempty"`
	Attachments          []Attachment                `json:"attachments,omitempty"`
	Authentication       *mailbackend.Authentication `json:"authentication,omitempty"`
	FromUnclear          bool                        `json:"-"` // see mailbackend.Message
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
// The recipients it returns were refused while the message was queued for others.
func Deliver(ctx context.Context, client *Client, msg Delivery) ([]mailbackend.Refusal, error) {
	if client == nil {
		return nil, fmt.Errorf("missing stalwart client")
	}
	if msg.AccountID == "" || msg.From == "" || msg.To == "" {
		return nil, fmt.Errorf("delivery needs an account, a sender, and a recipient")
	}
	identityID, err := identityFor(ctx, client, msg.AccountID, msg.From)
	if err != nil {
		return nil, err
	}
	roles, err := mailboxesByRole(ctx, client, msg.AccountID)
	if err != nil {
		return nil, err
	}
	targetBox := roles["sent"]
	if targetBox == "" {
		targetBox = roles["drafts"]
	}
	if targetBox == "" {
		targetBox = roles["inbox"]
	}
	if targetBox == "" {
		return nil, fmt.Errorf("account %s has no mailbox", msg.AccountID)
	}
	// Bcc goes into the envelope only. A bcc property here would be written into the message
	// that every recipient gets, or into the stored copy.
	outbound := map[string]any{
		"mailboxIds": map[string]bool{targetBox: true},
		"from":       []any{map[string]any{"email": msg.From}},
		"to":         emailAddresses([]string{msg.To}),
		"subject":    msg.Subject,
		"keywords":   map[string]bool{"$seen": true},
		"textBody":   []any{map[string]any{"partId": "p", "type": "text/plain"}},
		"bodyValues": map[string]any{"p": map[string]any{"value": msg.Body}},
	}
	if len(msg.Cc) > 0 {
		outbound["cc"] = emailAddresses(msg.Cc)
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
				return nil, err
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
	recipients := slices.Concat([]string{msg.To}, msg.Cc, msg.Bcc)
	if err := ctx.Err(); err != nil {
		return nil, err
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
						"rcptTo":   emailAddresses(recipients),
					},
				},
			},
		}},
	})
	if err != nil {
		return nil, markUnsure(forLog(err, len(recipients)))
	}
	emailID, err := createdOnly(found["e"], "m")
	if err != nil {
		return nil, markUnsure(fmt.Errorf("stalwart did not store the message: %w", forLog(err, len(recipients))))
	}
	submissionID, err := createdOnly(found["s"], "s")
	if err != nil {
		return nil, removeCopy(ctx, client, msg.AccountID, emailID, markUnsure(fmt.Errorf("stalwart did not submit the message: %w", forLog(err, len(recipients)))))
	}
	// Stalwart answers created even when it refused every recipient and
	// queued nothing. A queued send, also one with a later sendAt, is
	// pending, so final right after create means the mail will not go out.
	if submissionUndoStatus(found["s"], "s") == "final" {
		// Without a readable answer the refusal has no reason, which the caller is told.
		statuses, _ := recipientStatuses(ctx, client, msg.AccountID, submissionID, recipients)
		return nil, removeCopy(ctx, client, msg.AccountID, emailID, fmt.Errorf("stalwart did not queue the message: %w", notQueued(statuses, len(recipients))))
	}
	if len(recipients) == 1 {
		return nil, nil
	}
	return refusedRecipients(ctx, client, msg.AccountID, submissionID, recipients), nil
}

// emailAddresses returns the addresses as JMAP writes them, in an email and in an envelope.
func emailAddresses(addresses []string) []any {
	out := make([]any, 0, len(addresses))
	for _, address := range addresses {
		out = append(out, map[string]any{"email": address})
	}
	return out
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

// recipientStatus is what Stalwart recorded for one recipient of a submission.
type recipientStatus struct{ address, delivered, reply string }

// recipientStatuses reads what Stalwart recorded for the recipients of a submission. It keeps
// their order, and leaves out one that Stalwart recorded nothing for.
func recipientStatuses(ctx context.Context, client *Client, accountID, submissionID string, recipients []string) ([]recipientStatus, error) {
	raw, err := client.invoke(ctx, "g", "EmailSubmission/get", map[string]any{
		"accountId":  accountID,
		"ids":        []string{submissionID},
		"properties": []string{"deliveryStatus"},
	})
	if err != nil {
		return nil, err
	}
	type status struct {
		SMTPReply string `json:"smtpReply"`
		Delivered string `json:"delivered"`
	}
	var got struct {
		List []struct {
			DeliveryStatus map[string]status `json:"deliveryStatus"`
		} `json:"list"`
	}
	if json.Unmarshal(raw, &got) != nil {
		// The error of the decoder can hold a key of the answer, which is an address.
		return nil, errors.New("the answer could not be read")
	}
	recorded := make(map[string]status)
	for _, sub := range got.List {
		for address, one := range sub.DeliveryStatus {
			recorded[strings.ToLower(address)] = one
		}
	}
	var statuses []recipientStatus
	for _, address := range recipients {
		if one, ok := recorded[strings.ToLower(address)]; ok {
			statuses = append(statuses, recipientStatus{address, one.Delivered, strings.TrimSpace(one.SMTPReply)})
		}
	}
	if len(recipients) == 1 && len(statuses) == 0 {
		// Any entry is the one recipient, also when Stalwart writes its address another way.
		for _, one := range recorded {
			return []recipientStatus{{recipients[0], one.Delivered, strings.TrimSpace(one.SMTPReply)}}, nil
		}
	}
	return statuses, nil
}

// statusTimeout is how long a send that went out waits to hear which recipients were refused.
// Tests make it shorter.
var statusTimeout = 10 * time.Second

// refusedRecipients returns the recipients Stalwart refused although it queued the message for
// others. Stalwart sends no bounce and no event for them. Only the status of each recipient
// counts: undoStatus is not reliable once the message is queued. The message went out, so a
// status that cannot be read is logged, without addresses, and is never an error: the caller
// would send again.
func refusedRecipients(ctx context.Context, client *Client, accountID, submissionID string, recipients []string) []mailbackend.Refusal {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	statuses, err := recipientStatuses(ctx, client, accountID, submissionID, recipients)
	known := 0
	var refused []mailbackend.Refusal
	for _, one := range statuses {
		if one.delivered != "" {
			known++
		}
		if one.delivered == "no" {
			refused = append(refused, mailbackend.Refusal{Address: one.address, Reason: mailbackend.ReplyText(one.reply)})
		}
	}
	if err == nil && known < len(recipients) {
		err = errors.New("the answer does not cover every recipient")
	}
	var problem *methodError
	if errors.As(err, &problem) {
		// Without the description, which Stalwart writes and which could hold an address.
		err = &methodError{CallID: problem.CallID, Type: problem.Type}
	}
	if err != nil {
		slog.Default().WarnContext(ctx, "message sent, but the mail server did not say clearly whether it refused any of the recipients, so the sender is not told of one it may have refused",
			"inbox", accountID, "recipients", len(recipients), "known", known, "error", err.Error())
	}
	return refused
}

// notQueued says why a message was not queued for any of its recipients. For one recipient it
// holds the SMTP reply. For more, it names each address with its reply.
func notQueued(statuses []recipientStatus, recipients int) *mailbackend.RefusedError {
	refused := &mailbackend.RefusedError{Type: "notQueued", Description: "the mail server refused every recipient"}
	statuses = slices.DeleteFunc(statuses, func(one recipientStatus) bool { return one.reply == "" })
	if recipients == 1 {
		if len(statuses) > 0 {
			refused.Description = statuses[0].reply
		}
		return refused
	}
	refused.Recipients = recipients
	for _, one := range statuses {
		refused.Refused = append(refused.Refused, mailbackend.Refusal{Address: one.address, Reason: mailbackend.ReplyText(one.reply)})
	}
	return refused
}

// forLog returns the error of a submission without the text Stalwart wrote in it, when the
// message had more than one recipient. That text can hold the address of a Bcc recipient, and
// the error goes to the log. The caller still gets the text of a refusal, from its Reason.
func forLog(err error, recipients int) error {
	var refused *mailbackend.RefusedError
	var problem *methodError
	switch {
	case recipients == 1:
	case errors.As(err, &refused):
		return &mailbackend.RefusedError{Type: refused.Type, Description: refused.Description, Recipients: recipients}
	case errors.As(err, &problem):
		return fmt.Errorf("%w, for an email to %d recipients", &methodError{CallID: problem.CallID, Type: problem.Type}, recipients)
	}
	return err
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
