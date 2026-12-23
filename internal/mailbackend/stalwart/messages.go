// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/visible"
)

// SearchMessages returns messages whose text matches query.
func SearchMessages(ctx context.Context, client *Client, accountID, query string) ([]Message, error) {
	found, _, err := queryMessages(ctx, client, accountID, map[string]any{"text": query}, mailbackend.Page{})
	return found, err
}

// maxBodyValueBytes caps each body part Stalwart returns for one message read.
// A longer part arrives cut at this size, with isTruncated set on the part.
// The parts read are the ones a mail app shows, htmlBody in RFC 8621 section
// 4.1.4: the HTML part when the message has one, the text part when not.
const maxBodyValueBytes = mailbackend.MaxTextBytes

// GetMessage returns one message, including its body text and threading headers.
// The subject, the text, the preview and the attachment names are what a person
// sees in a mail app, as far as package visible can tell. See visibleBody.
// A message the account does not have is mailbackend.ErrNotFound: an id Stalwart
// lists under notFound, and an id that is not a JMAP Id at all, which is refused
// before any request. A JMAP method error, such as invalidArguments, stays a
// plain error: it cannot be told apart from a failure of the request itself.
// authservID is the authserv-id our Stalwart writes in Authentication-Results,
// which is its hostname. See mailbackend.AuthenticationOf.
func GetMessage(ctx context.Context, client *Client, accountID, messageID, authservID string) (Message, error) {
	if client == nil {
		return Message{}, fmt.Errorf("missing stalwart client")
	}
	if accountID == "" || messageID == "" {
		return Message{}, fmt.Errorf("message needs an account and an id")
	}
	if !jmapID(messageID) {
		return Message{}, fmt.Errorf("%w: %s", mailbackend.ErrNotFound, messageID)
	}
	// headers is every header field in message order, top first (RFC 8621
	// section 4.1.3). AuthenticationOf needs where Authentication-Results sits
	// among the other fields, not only its values.
	// preview is not asked for: Stalwart builds it from text a person may not
	// see. bodyProperties names what is read of the htmlBody parts and of the
	// attachments.
	raw, err := client.invoke(ctx, "g", "Email/get", map[string]any{
		"accountId":           accountID,
		"ids":                 []string{messageID},
		"properties":          []string{"subject", "receivedAt", "from", "replyTo", "messageId", "inReplyTo", "references", "htmlBody", "bodyValues", "attachments", "keywords", "headers"},
		"bodyProperties":      []string{"partId", "blobId", "size", "name", "type"},
		"fetchHTMLBodyValues": true,
		"maxBodyValueBytes":   maxBodyValueBytes,
	})
	if err != nil {
		return Message{}, err
	}
	var got struct {
		List []struct {
			ID         string    `json:"id"`
			Subject    string    `json:"subject"`
			MessageID  []string  `json:"messageId"`
			InReplyTo  []string  `json:"inReplyTo"`
			References []string  `json:"references"`
			ReceivedAt time.Time `json:"receivedAt"`
			emailBody
			Attachments []struct {
				Name   string `json:"name"`
				Type   string `json:"type"`
				Size   int    `json:"size"`
				BlobID string `json:"blobId"`
			} `json:"attachments"`
			From    json.RawMessage `json:"from"`
			ReplyTo json.RawMessage `json:"replyTo"`
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return Message{}, err
	}
	if len(got.List) == 0 {
		return Message{}, fmt.Errorf("%w: %s", mailbackend.ErrNotFound, messageID)
	}
	item := got.List[0]
	subject, removed := visible.Clean(item.Subject)
	text, truncated, gone := visibleBody(item.emailBody)
	removed = removed || gone
	message := Message{
		ID:            item.ID,
		Subject:       subject,
		Preview:       visible.Preview(text),
		Text:          text,
		TextTruncated: truncated,
		MessageID:     item.MessageID,
		InReplyTo:     item.InReplyTo,
		References:    item.References,
		ReceivedAt:    item.ReceivedAt,
		From:          fromEmail(item.From),
		ReplyTo:       fromEmail(item.ReplyTo),
	}
	for _, file := range item.Attachments {
		name, gone := visible.Clean(file.Name)
		removed = removed || gone
		message.Attachments = append(message.Attachments, Attachment{
			Name: name, Type: file.Type, Size: file.Size, BlobID: file.BlobID,
		})
	}
	message.HiddenTextRemoved = removed
	auth := authenticationOf(raw, authservID)
	message.Authentication = &auth
	return message, nil
}

// emailBody is the body of one Email/get item: the parts a mail app shows, in
// order, and the values Stalwart returned for them.
type emailBody struct {
	HTMLBody []struct {
		PartID string `json:"partId"`
		Type   string `json:"type"`
	} `json:"htmlBody"`
	BodyValues map[string]struct {
		Value       string `json:"value"`
		IsTruncated bool   `json:"isTruncated"`
	} `json:"bodyValues"`
}

// visibleBody returns the text a person sees when a mail app shows body. An
// HTML part gives its visible text, any other part its text without the
// characters that draw nothing. Parts are joined with a blank line, and the
// result is cut to mailbackend.MaxTextBytes. The text/plain alternative of an
// HTML message is not in htmlBody and is never read: a mail app does not show
// it, so its sender can write anything there.
//
// truncated reports that a part arrived cut or the result was cut. removed
// reports that something a person would not see was left out.
//
// When an HTML part arrived cut, no HTML part gives any text, and both are
// set. A style sheet in the missing end can hide text in the part that did
// arrive, and in the other HTML parts where a mail app shows them as one page.
// So what a person sees of them cannot be known. See visible.Parts.
func visibleBody(body emailBody) (text string, truncated, removed bool) {
	type shownPart struct {
		value string
		html  bool
	}
	var parts []shownPart
	var pages []string
	cut := false
	for _, part := range body.HTMLBody {
		value, ok := body.BodyValues[part.PartID]
		if !ok || part.PartID == "" {
			continue
		}
		if htmlPart(part.Type) {
			cut = cut || value.IsTruncated
			pages = append(pages, value.Value)
			parts = append(parts, shownPart{html: true})
			continue
		}
		truncated = truncated || value.IsTruncated
		shown, gone := visible.Clean(value.Value)
		removed = removed || gone
		parts = append(parts, shownPart{value: shown})
	}
	if cut {
		truncated, removed = true, true
		pages = make([]string, len(pages))
	} else if len(pages) > 0 {
		var gone bool
		pages, gone = visible.Parts(pages)
		removed = removed || gone
	}
	var texts []string
	for _, part := range parts {
		shown := part.value
		if part.html {
			shown, pages = pages[0], pages[1:]
		}
		if strings.TrimSpace(shown) != "" {
			texts = append(texts, shown)
		}
	}
	for i := range len(texts) - 1 {
		texts[i] = strings.TrimRight(texts[i], "\r\n")
	}
	text = strings.Join(texts, "\n\n")
	if len(text) > mailbackend.MaxTextBytes {
		cut := mailbackend.MaxTextBytes
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text, truncated = text[:cut], true
	}
	return text, truncated, removed
}

// htmlPart reports whether a body part is read as HTML: its Content-Type
// names HTML, whatever its case and parameters, or it has none. A part
// without a type is not what Stalwart returns. Reading it as HTML can only
// leave text out, where reading it as plain text could let raw HTML through.
func htmlPart(contentType string) bool {
	media, _, _ := strings.Cut(contentType, ";")
	media = strings.TrimSpace(media)
	return media == "" || strings.EqualFold(media, "text/html")
}

// jmapID reports whether id can name a JMAP record: 1 to 255 characters from
// the URL and filename safe base64 alphabet, without padding (RFC 8620
// section 1.2). No message on any JMAP server has another id.
func jmapID(id string) bool {
	if id == "" || len(id) > 255 {
		return false
	}
	for _, c := range []byte(id) {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

// authenticationOf reads the header fields and the junk keyword of the one
// message in an Email/get response.
func authenticationOf(raw json.RawMessage, authservID string) mailbackend.Authentication {
	var got struct {
		List []struct {
			Keywords json.RawMessage `json:"keywords"`
			Headers  json.RawMessage `json:"headers"`
		} `json:"list"`
	}
	if json.Unmarshal(raw, &got) != nil || len(got.List) == 0 {
		return mailbackend.Authentication{}
	}
	item := got.List[0]
	return mailbackend.AuthenticationOf(headerFields(item.Headers), authservID, junkKeyword(item.Keywords))
}

// DeleteMessage removes one message from the account.
// A message that is already gone counts as deleted, as it does for the IMAP backend.
// Any other notDestroyed entry is a mailbackend.RefusedError.
func DeleteMessage(ctx context.Context, client *Client, accountID, messageID string) error {
	if client == nil {
		return fmt.Errorf("missing stalwart client")
	}
	if accountID == "" || messageID == "" {
		return fmt.Errorf("message needs an account and an id")
	}
	raw, err := client.invoke(ctx, "e", "Email/set", map[string]any{
		"accountId": accountID,
		"destroy":   []string{messageID},
	})
	if err != nil {
		return err
	}
	var body struct {
		NotDestroyed map[string]struct {
			Type        string `json:"type"`
			Description string `json:"description"`
		} `json:"notDestroyed"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return err
	}
	if missing, ok := body.NotDestroyed[messageID]; ok {
		if missing.Type == "notFound" {
			return nil
		}
		refused := &mailbackend.RefusedError{Type: missing.Type, Description: missing.Description}
		return fmt.Errorf("stalwart did not delete the message: stalwart %s: %w", messageID, refused)
	}
	if err := destroyedID(raw, messageID); err != nil {
		return fmt.Errorf("stalwart did not delete the message: %w", err)
	}
	return nil
}

// queryMessages returns one page of the inbox, newest first, and the cursor of
// the next page. Each message has its subject, when it arrived and a preview.
func queryMessages(ctx context.Context, client *Client, accountID string, filter map[string]any, page mailbackend.Page) ([]Message, string, error) {
	if client == nil {
		return nil, "", fmt.Errorf("missing stalwart client")
	}
	limit, err := page.Bound()
	if err != nil {
		return nil, "", err
	}
	inboxID, err := inboxMailboxID(ctx, client, accountID)
	if err != nil {
		return nil, "", err
	}
	combined := map[string]any{"inMailbox": inboxID}
	for k, v := range filter {
		combined[k] = v
	}
	args := map[string]any{
		"accountId": accountID,
		"limit":     limit + 1,
		"filter":    combined,
		// Newest first. The anchor is an id looked up in this sorted result, so a
		// message that arrives between pages does not move the next page.
		"sort": []map[string]any{{"property": "receivedAt", "isAscending": false}},
	}
	if page.After != "" {
		args["anchor"] = page.After
		args["anchorOffset"] = 1
	}
	raw, err := client.invoke(ctx, "q", "Email/query", args)
	if err != nil {
		if strings.Contains(err.Error(), "anchorNotFound") {
			return nil, "", mailbackend.ErrPage
		}
		return nil, "", err
	}
	var query struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(raw, &query); err != nil {
		return nil, "", err
	}
	ids := query.IDs
	next := ""
	if len(ids) > limit {
		next = ids[limit-1]
		ids = ids[:limit]
	}
	if len(ids) == 0 {
		return nil, "", nil
	}
	// Stalwart's own preview is not asked for: it is built from text a person
	// may not see. blobId names the content of the message, so a preview made
	// once can be kept. See previewsOf.
	raw, err = client.invoke(ctx, "g", "Email/get", map[string]any{
		"accountId":  accountID,
		"ids":        ids,
		"properties": []string{"subject", "receivedAt", "blobId"},
	})
	if err != nil {
		return nil, "", err
	}
	var got struct {
		List []struct {
			ID         string    `json:"id"`
			Subject    string    `json:"subject"`
			BlobID     string    `json:"blobId"`
			ReceivedAt time.Time `json:"receivedAt"`
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, "", err
	}
	listed := make([]string, len(got.List))
	blobs := make(map[string]string, len(got.List))
	for i, item := range got.List {
		listed[i] = item.ID
		blobs[item.ID] = item.BlobID
	}
	shown, err := previewsOf(ctx, client, accountID, listed, blobs)
	if err != nil {
		return nil, "", err
	}
	found := make([]Message, len(got.List))
	for i, item := range got.List {
		subject, removed := visible.Clean(item.Subject)
		found[i] = Message{
			ID:                item.ID,
			Subject:           subject,
			Preview:           shown[item.ID].text,
			HiddenTextRemoved: removed || shown[item.ID].removed,
			ReceivedAt:        item.ReceivedAt,
		}
	}
	return found, next, nil
}

// headerFields reads the headers property, an array of EmailHeader objects
// in message order. Anything else reads as no headers.
func headerFields(raw json.RawMessage) []mailbackend.HeaderField {
	var many []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if json.Unmarshal(raw, &many) != nil {
		return nil
	}
	out := make([]mailbackend.HeaderField, len(many))
	for i, field := range many {
		out[i] = mailbackend.HeaderField{Name: field.Name, Value: field.Value}
	}
	return out
}

func fromEmail(raw json.RawMessage) string {
	var many []struct {
		Email string `json:"email"`
	}
	if json.Unmarshal(raw, &many) == nil && len(many) > 0 {
		return many[0].Email
	}
	return ""
}

func junkKeyword(raw json.RawMessage) bool {
	var keywords map[string]bool
	if json.Unmarshal(raw, &keywords) != nil {
		return false
	}
	return keywords["$junk"]
}
