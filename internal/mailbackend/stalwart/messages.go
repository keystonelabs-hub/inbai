// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
// The HTML parts of one message are read only when they are at most this size
// together. See visibleBody.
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
	// see. bodyProperties names what is read of the htmlBody parts, of the
	// attachments and of the parts in bodyStructure.
	raw, err := client.invoke(ctx, "g", "Email/get", map[string]any{
		"accountId":           accountID,
		"ids":                 []string{messageID},
		"properties":          []string{"subject", "receivedAt", "from", "replyTo", "messageId", "inReplyTo", "references", "bodyStructure", "htmlBody", "bodyValues", "attachments", "keywords", "headers"},
		"bodyProperties":      []string{"partId", "blobId", "size", "name", "type", "disposition", "subParts"},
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
			Headers json.RawMessage `json:"headers"`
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
	text, truncated, gone, err := visibleBody(item.emailBody, maxBodyValueBytes, func(pages []string) ([]string, bool, error) {
		return visible.PartsContext(ctx, pages)
	})
	if err != nil {
		return Message{}, err
	}
	removed = removed || gone
	fields := headerFields(item.Headers)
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
		FromUnclear:   !oneFrom(item.From, fields),
	}
	message.To, message.Cc, message.RecipientsIncomplete = mailbackend.RecipientsOf(fields)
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
// order, the values Stalwart returned for them, and how the parts are nested.
type emailBody struct {
	BodyStructure json.RawMessage `json:"bodyStructure"`
	HTMLBody      []struct {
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
// A part that has a later alternative with text gives no text, because mail
// apps do not agree on which of the two they show. See shownParts.
//
// truncated reports that a part arrived cut or the result was cut. removed
// reports that something a person would not see was left out.
//
// When an HTML part arrived cut, or the HTML parts are more than limit bytes
// together, no HTML part gives any text, and both are set. The limit bounds the
// memory one message takes. A style sheet in the missing end can hide text in the part that did
// arrive, and in the other HTML parts where a mail app shows them as one page.
// So what a person sees of them cannot be known. read turns the HTML parts into
// text. See visible.Parts.
func visibleBody(body emailBody, limit int, read func([]string) ([]string, bool, error)) (text string, truncated, removed bool, err error) {
	type shownPart struct {
		value string
		html  bool
		drop  bool
	}
	var parts []shownPart
	var pages []string
	shows := shownParts(body.BodyStructure)
	cut, size := false, 0
	for _, part := range body.HTMLBody {
		value, ok := body.BodyValues[part.PartID]
		if !ok || part.PartID == "" {
			continue
		}
		drop := !shows(part.PartID)
		removed = removed || drop
		if htmlPart(part.Type) {
			// A dropped part is read as well: a mail app that shows all
			// parts as one page can use its styles in the others.
			size += len(value.Value)
			cut = cut || value.IsTruncated || size > limit
			pages = append(pages, value.Value)
			parts = append(parts, shownPart{html: true, drop: drop})
			continue
		}
		if drop {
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
		pages, gone, err = read(pages)
		if err != nil {
			return "", false, true, err
		}
		removed = removed || gone
	}
	var texts []string
	for _, part := range parts {
		shown := part.value
		if part.html {
			shown, pages = pages[0], pages[1:]
		}
		if !part.drop && strings.TrimSpace(shown) != "" {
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
	return text, truncated, removed, nil
}

// htmlPart reports whether a body part is read as HTML: its Content-Type
// names HTML, whatever its case and parameters, or it has none. A part
// without a type is not what Stalwart returns. Reading it as HTML can only
// leave text out, where reading it as plain text could let raw HTML through.
func htmlPart(contentType string) bool {
	media := mediaType(contentType)
	return media == "" || media == "text/html"
}

// mediaType returns a Content-Type in lower case and without its parameters.
func mediaType(contentType string) string {
	media, _, _ := strings.Cut(contentType, ";")
	return strings.ToLower(strings.TrimSpace(media))
}

// bodyPart is one part of a bodyStructure.
type bodyPart struct {
	PartID      string     `json:"partId"`
	Type        string     `json:"type"`
	Disposition string     `json:"disposition"`
	SubParts    []bodyPart `json:"subParts"`
}

// shownParts reads a bodyStructure and returns whether a mail app surely shows
// the part with an id. htmlBody holds the text/html part of a
// multipart/alternative wherever it stands. But the last alternative is the
// preferred one (RFC 2046 section 5.1.4), and some mail apps show that one.
// So a part is not surely shown when a later alternative holds text/plain or
// text/html that is not an attachment. Another type there, such as an
// invitation in text/calendar, changes nothing.
//
// Without a bodyStructure every part counts as shown: a sender cannot make
// Stalwart leave it out. A part that is missing in it, and every part when it
// cannot be read, counts as not shown.
func shownParts(structure json.RawMessage) func(partID string) bool {
	if len(structure) == 0 || string(structure) == "null" {
		return func(string) bool { return true }
	}
	shown := map[string]bool{}
	var root bodyPart
	if json.Unmarshal(structure, &root) == nil {
		root.markShown(true, shown)
	}
	return func(partID string) bool { return shown[partID] }
}

// markShown sets in shown the parts of p that a mail app surely shows when it
// shows p, and returns whether p holds text.
func (p bodyPart) markShown(shows bool, shown map[string]bool) (text bool) {
	if len(p.SubParts) == 0 {
		shown[p.PartID] = shows
		return !strings.EqualFold(p.Disposition, "attachment") && (htmlPart(p.Type) || mediaType(p.Type) == "text/plain")
	}
	alternative := mediaType(p.Type) == "multipart/alternative"
	for _, sub := range slices.Backward(p.SubParts) {
		superseded := alternative && text
		text = sub.markShown(shows && !superseded, shown) || text
	}
	return text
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
	list, err := pageEntries(ctx, client, accountID, ids)
	if err != nil {
		return nil, "", err
	}
	listed := make([]string, len(list))
	blobs := make(map[string]string, len(list))
	for i, item := range list {
		listed[i] = item.ID
		blobs[item.ID] = item.BlobID
	}
	shown, err := previewsOf(ctx, client, accountID, listed, blobs, visible.NewBudget(previewWork))
	if err != nil {
		return nil, "", err
	}
	found := make([]Message, len(list))
	for i, item := range list {
		subject, removed := visible.Clean(item.Subject)
		removed = removed || item.noSubject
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

// listEntry is what a list or a search reads of one message before its body.
type listEntry struct {
	ID         string    `json:"id"`
	Subject    string    `json:"subject"`
	BlobID     string    `json:"blobId"`
	ReceivedAt time.Time `json:"receivedAt"`
	// noSubject is set when the subject is over maxListSubject.
	noSubject bool
}

// maxListSubject is the most bytes of a subject in a list or a search. A
// longer one is empty there, with noSubject set. A page can take several
// requests, so maxJMAPResponse does not limit the page.
const maxListSubject = 64 << 10

// pageEntries returns the entry of each message in ids that Stalwart still
// has.
//
// A message known to have a subject over maxListSubject is read without it, all
// of them in one request, so its subject is asked for once and not for every
// list. blobId changes when the content does, so an id that came to mean
// another message is read as a new one.
func pageEntries(ctx context.Context, client *Client, accountID string, ids []string) ([]listEntry, error) {
	var long, rest []string
	blobs := make(map[string]string)
	for _, id := range ids {
		if blob, ok := client.longSubjects.get(messageKey{accountID, id}); ok {
			long = append(long, id)
			blobs[id] = blob
		} else {
			rest = append(rest, id)
		}
	}
	if len(long) == 0 {
		return listEntries(ctx, client, accountID, ids)
	}
	known, err := getEntries(ctx, client, accountID, long, "receivedAt", "blobId")
	if err != nil {
		return nil, err
	}
	var list []listEntry
	for _, item := range known {
		if item.BlobID != blobs[item.ID] {
			rest = append(rest, item.ID)
			continue
		}
		item.noSubject = true
		list = append(list, item)
	}
	if len(rest) > 0 {
		read, err := listEntries(ctx, client, accountID, rest)
		if err != nil {
			return nil, err
		}
		list = append(list, read...)
	}
	slices.SortStableFunc(list, func(a, b listEntry) int {
		return slices.Index(ids, a.ID) - slices.Index(ids, b.ID)
	})
	return list, nil
}

// listEntries returns the entry of each message in ids that Stalwart still
// has, in the order it returned them.
//
// Long subjects can together make the response larger than maxJMAPResponse.
// Then the batch is read again in two halves, so the messages can still be
// listed. A message with a subject over maxListSubject gets an empty one with
// noSubject set, and still has its date, which the deletion of old mail needs.
// n ids take at most 3n-1 requests, and n is at most mailbackend.MaxLimit.
func listEntries(ctx context.Context, client *Client, accountID string, ids []string) ([]listEntry, error) {
	list, err := getEntries(ctx, client, accountID, ids, "subject", "receivedAt", "blobId")
	if !errors.Is(err, errResponseTooLarge) {
		for i := range list {
			if len(list[i].Subject) > maxListSubject {
				client.leaveOutSubject(accountID, &list[i])
			}
		}
		return list, err
	}
	if len(ids) == 1 {
		list, err = getEntries(ctx, client, accountID, ids, "receivedAt", "blobId")
		for i := range list {
			client.leaveOutSubject(accountID, &list[i])
		}
		return list, err
	}
	half := len(ids) / 2
	list, err = listEntries(ctx, client, accountID, ids[:half])
	if err != nil {
		return nil, err
	}
	rest, err := listEntries(ctx, client, accountID, ids[half:])
	if err != nil {
		return nil, err
	}
	return append(list, rest...), nil
}

// leaveOutSubject empties the subject of item and remembers the message. One
// without a blobId is not remembered, so it is read every time.
func (c *Client) leaveOutSubject(accountID string, item *listEntry) {
	item.Subject, item.noSubject = "", true
	if item.BlobID != "" {
		c.longSubjects.put(messageKey{accountID, item.ID}, item.BlobID)
	}
}

// getEntries reads properties of ids. Stalwart's own preview is not asked for:
// it is built from text a person may not see. blobId names the content of the
// message, so a preview made once can be kept. See previewsOf.
func getEntries(ctx context.Context, client *Client, accountID string, ids []string, properties ...string) ([]listEntry, error) {
	raw, err := client.invoke(ctx, "g", "Email/get", map[string]any{
		"accountId":  accountID,
		"ids":        ids,
		"properties": properties,
	})
	if err != nil {
		return nil, err
	}
	var got struct {
		List []listEntry `json:"list"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, err
	}
	return got.List, nil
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

// oneFrom reports whether a message has one From field with one address. from is the
// from property, and fields are all fields of the header.
func oneFrom(from json.RawMessage, fields []mailbackend.HeaderField) bool {
	var many []json.RawMessage
	if json.Unmarshal(from, &many) != nil || len(many) != 1 {
		return false
	}
	count := 0
	for _, field := range fields {
		if mailbackend.LikeField(field.Name, "From") {
			count++
		}
	}
	return count <= 1
}

func junkKeyword(raw json.RawMessage) bool {
	var keywords map[string]bool
	if json.Unmarshal(raw, &keywords) != nil {
		return false
	}
	return keywords["$junk"]
}
