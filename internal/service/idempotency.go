// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// ErrInProgress is returned when another request with the same Idempotency-Key has not finished.
var ErrInProgress = errors.New("a request with this Idempotency-Key is still in progress; retry later")

// ErrMaybeSent is returned when a send or reply is repeated with an Idempotency-Key whose first
// request handed its message to the mail server and has no known result: the mail server gave no
// clear answer, or no result was stored within idempotencyTakeover. See submitOnce.
var ErrMaybeSent = errors.New("the first request with this Idempotency-Key has no clear result, so its message may have gone out; nothing was sent now; check whether it arrived before you send again with a new key")

// ErrKeyReused is returned when an Idempotency-Key is repeated with a different request.
var ErrKeyReused = errors.New("this Idempotency-Key was used for a different request")

// Idempotency namespaces. Each operation has its own, so a key used for a send does not
// answer a reply. "sent", "created", and "generate" are the names rows were stored under
// before keys were reserved, so keys completed before an upgrade still match.
const (
	kindSend     = "sent"
	kindReply    = "reply"
	kindCreate   = "created"
	kindGenerate = "generate"
)

// The payloads of a send or reply key that is still in progress. A key with a payload is not taken
// over, so its message is never submitted again. See submitOnce.
const (
	// sendingPayload is stored right before the message is handed to the mail server. A repeat is
	// ErrInProgress until the key is older than idempotencyTakeover, and ErrMaybeSent from then on.
	sendingPayload = "sending"
	// unsurePayload replaces it when the send ended with mailbackend.ErrUnsure. A repeat is
	// ErrMaybeSent at once.
	unsurePayload = "unsure"
)

// idempotencyTakeover is how old an in-progress key must be before another request may take it over.
// A request whose process stopped never finishes its key. A key with a payload is not taken over.
// For a send or reply that was handed to the mail server, this is instead the time after which a
// repeat no longer hears that the first request still runs, but that its message may have gone out.
//
// The listener's WriteTimeout ends the response, not the handler. In IMAP mode a send waits up to
// 10 minutes for the SMTP server's final reply (finalReplyLimit in internal/mailbackend/imap), after
// the time it took to send the message. 15 minutes leaves room for the usual upload before that. A
// live request can still outlast it: the upload has a 60 second limit per write and no total limit.
const idempotencyTakeover = 15 * time.Minute

// idemEntry is one key held in memory when no database is configured.
type idemEntry struct {
	done    bool
	hash    string
	payload string
	at      time.Time
}

// claim is a key this request reserved. A claim without a key does nothing: the request has no
// key, or another request holds it, and at is then when that one reserved it.
type claim struct {
	kind, key string
	at        time.Time
}

// reserve holds key for this request before the work is done.
// done is true when the same request already finished, with its payload.
// The same request still in progress is ErrInProgress, with its payload and, in c, its time. A different request is ErrKeyReused.
// An in-progress key older than idempotencyTakeover is taken over, unless note gave it a
// payload: that request did work a repeat must finish, not redo. See createOwned and submitOnce.
// A key stored before requests were hashed has no hash and matches any request.
func (s *Service) reserve(ctx context.Context, kind, key, hash string) (c claim, payload string, done bool, err error) {
	if key == "" {
		return claim{}, "", false, nil
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	stale := at.Add(-idempotencyTakeover)
	if s.db != nil {
		reserved, found, err := s.db.ReserveIdempotency(ctx, kind, key, hash, at, stale)
		if err != nil {
			return claim{}, "", false, err
		}
		if reserved {
			return claim{kind: kind, key: key, at: at}, "", false, nil
		}
		return claim{at: found.ReservedAt}, found.Payload, true, held(found.State == store.IdempotencyDone, found.RequestHash, hash)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := kind + "\n" + key
	entry, ok := s.idem[id]
	if !ok || (!entry.done && entry.payload == "" && entry.hash == hash && entry.at.Before(stale)) {
		s.idem[id] = idemEntry{hash: hash, at: at}
		return claim{kind: kind, key: key, at: at}, "", false, nil
	}
	return claim{at: entry.at}, entry.payload, true, held(entry.done, entry.hash, hash)
}

// held is the answer for a key another request holds. nil means that request finished and matches.
func held(done bool, stored, hash string) error {
	if stored != "" && stored != hash {
		return ErrKeyReused
	}
	if !done {
		return ErrInProgress
	}
	return nil
}

// complete marks the claim done with its payload. It runs even when the caller has gone away,
// because the work it records has already happened.
func (s *Service) complete(ctx context.Context, c claim, payload string) error {
	if c.key == "" {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	if s.db != nil {
		return s.db.CompleteIdempotency(ctx, c.kind, c.key, c.at, payload)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := c.kind + "\n" + c.key
	if entry, ok := s.idem[id]; ok && !entry.done && entry.at.Equal(c.at) {
		s.idem[id] = idemEntry{done: true, hash: entry.hash, payload: payload, at: c.at}
	}
	return nil
}

// note stores payload on a claim that is still in progress. A repeat of the request then gets
// ErrInProgress with that payload, and the key is not taken over. See createOwned and submitOnce.
// ours is false, and nothing is stored, when another request took the key over before this call.
func (s *Service) note(ctx context.Context, c claim, payload string) (ours bool, err error) {
	if c.key == "" {
		return true, nil
	}
	ctx = context.WithoutCancel(ctx)
	if s.db != nil {
		return s.db.NoteIdempotency(ctx, c.kind, c.key, c.at, payload)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := c.kind + "\n" + c.key
	entry, ok := s.idem[id]
	if !ok || entry.done || !entry.at.Equal(c.at) {
		return false, nil
	}
	entry.payload = payload
	s.idem[id] = entry
	return true, nil
}

// release drops the claim after the work failed, so a retry with the same key can run.
// A failed release is logged. It leaves the key to be taken over after idempotencyTakeover, or, for
// a message that was handed to the mail server, to answer ErrMaybeSent from then on.
func (s *Service) release(ctx context.Context, c claim) {
	if c.key == "" {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if s.db != nil {
		if err := s.db.ReleaseIdempotency(ctx, c.kind, c.key, c.at); err != nil {
			s.logger().WarnContext(ctx, "request failed, but giving its Idempotency-Key back failed too; a repeat with that key is refused for now",
				"operation", c.kind, "error", err.Error())
		}
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := c.kind + "\n" + c.key
	if entry, ok := s.idem[id]; ok && !entry.done && entry.at.Equal(c.at) {
		delete(s.idem, id)
	}
}

// refusalsPayload is the payload of a finished send or reply key: the refused recipients as JSON,
// or empty when there are none. It was always empty before an email could have several recipients.
func refusalsPayload(refused []mailbackend.Refusal) string {
	if len(refused) == 0 {
		return ""
	}
	raw, err := json.Marshal(refused)
	if err != nil {
		panic(err) // the values are strings, which always marshal
	}
	return string(raw)
}

// storedRefusals reads a payload of refusalsPayload. The message went out, so one that cannot
// be read is logged and is not an error.
func (s *Service) storedRefusals(ctx context.Context, inbox, payload string) []mailbackend.Refusal {
	if payload == "" {
		return nil
	}
	var refused []mailbackend.Refusal
	if err := json.Unmarshal([]byte(payload), &refused); err != nil {
		s.logger().WarnContext(ctx, "the stored answer of an Idempotency-Key could not be read; the repeat is answered without the refused recipients",
			"inbox", inbox)
		return nil
	}
	return refused
}

// sendRequest is the part of a send or reply an Idempotency-Key is bound to.
// MessageID is empty for a send. Attachments are named by the SHA-256 of their bytes.
// Cc and Bcc are left out of the hash when empty, so a key stored before they existed still
// matches a repeat of its request.
type sendRequest struct {
	Op          string        `json:"op"`
	Inbox       string        `json:"inbox"`
	MessageID   string        `json:"messageId,omitempty"`
	From        string        `json:"from"`
	To          string        `json:"to"`
	Cc          []string      `json:"cc,omitempty"`
	Bcc         []string      `json:"bcc,omitempty"`
	Subject     string        `json:"subject"`
	Text        string        `json:"text"`
	Attachments []fileRequest `json:"attachments"`
}

type fileRequest struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	SHA256 string `json:"sha256"`
}

// sendHash is the request hash for a send (messageID empty) or a reply.
// It hashes the message as it will be submitted, after from, the recipients, and subject are resolved.
func sendHash(op, messageID string, msg mailbackend.Outbound) string {
	req := sendRequest{
		Op: op, Inbox: msg.AccountID, MessageID: messageID,
		From: msg.From, To: msg.To, Cc: msg.Cc, Bcc: msg.Bcc, Subject: msg.Subject, Text: msg.Body,
		Attachments: make([]fileRequest, 0, len(msg.Attachments)),
	}
	for _, file := range msg.Attachments {
		sum := sha256.Sum256(file.Data)
		req.Attachments = append(req.Attachments, fileRequest{Name: file.Name, Type: file.Type, SHA256: hex.EncodeToString(sum[:])})
	}
	return hashJSON(req)
}

// inboxPlacer is a mail backend that creates every inbox in one fixed place
// on its mail server and names that place with two opaque strings.
type inboxPlacer interface {
	InboxPlacement() (string, string)
}

// createHash is the request hash for an inbox create, taken before the default quota is applied.
// Each InboxSpec once carried the backend's domain and role ids, and stored hashes include them
// under the JSON names domainId and roleId. The backend supplies them now, through inboxPlacer,
// so a create repeated with a key stored before then still matches. Another backend hashes them
// as empty strings.
// owned is true for a create through inbox:create. It is left out of the hash when false, so
// keys stored before it existed still match, and a key is never answered across the two kinds.
// spec.Domain is empty for the primary domain and is left out of the hash then, for the same
// reason. A key used again for another domain is a different request.
func createHash(backend mailbackend.Backend, spec mailbackend.InboxSpec, owned bool) string {
	var first, second string
	if placer, ok := backend.(inboxPlacer); ok {
		first, second = placer.InboxPlacement()
	}
	return hashJSON(struct {
		Op         string `json:"op"`
		First      string `json:"domainId"`
		Second     string `json:"roleId"`
		Local      string `json:"local"`
		QuotaBytes int64  `json:"quotaBytes"`
		Owned      bool   `json:"owned,omitempty"`
		Domain     string `json:"domain,omitempty"`
	}{"create", first, second, spec.Local, spec.QuotaBytes, owned, spec.Domain})
}

// generateHash is the request hash for a bulk generate. prefix is the normalized prefix.
// It is taken before the default quota is applied. Wait and Progress only change how the
// work runs, so they are not part of it. The domain and role ids come from the backend
// through inboxPlacer, as in createHash, under the same JSON names.
func generateHash(backend mailbackend.Backend, prefix string, req GenerateRequest) string {
	var first, second string
	if placer, ok := backend.(inboxPlacer); ok {
		first, second = placer.InboxPlacement()
	}
	return hashJSON(struct {
		Op         string `json:"op"`
		Domain     string `json:"domain"`
		First      string `json:"domainId"`
		Second     string `json:"roleId"`
		Prefix     string `json:"prefix"`
		Count      int    `json:"count"`
		QuotaBytes int64  `json:"quotaBytes"`
	}{"generate", req.Domain, first, second, prefix, req.Count, req.QuotaBytes})
}

func hashJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err) // the values are strings and numbers, which always marshal
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
