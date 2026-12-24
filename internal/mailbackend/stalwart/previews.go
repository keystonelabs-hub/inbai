// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend/visible"
)

const (
	// previewBodyBytes caps each body part fetched to make the preview of a
	// listed message. It is far more than a preview holds, on purpose: what an
	// HTML part shows is known only when the whole part was read, because a
	// style sheet at its end can hide text at its start. A message with more
	// HTML than this, in one part or together, gets no preview of it. See
	// visibleBody.
	previewBodyBytes = 256 << 10

	// previewBatch is the most messages in one request for bodies.
	previewBatch = 25

	// previewCacheSize is the most entries each cache of a Client keeps. A
	// preview is at most 256 characters, so a full cache is a few MiB.
	previewCacheSize = 8192
)

// preview is the preview of one message and whether something a person would
// not see was left out of the body it was made from.
type preview struct {
	text    string
	removed bool
}

// previewKey names the content of one message. A message id is only unique in
// its account. blob changes when the content does, so an id that came to mean
// other content never gets an old preview.
type previewKey struct {
	account, message, blob string
}

// messageKey names one message. A message id is only unique in its account.
type messageKey struct {
	account, message string
}

// recent keeps the newest previewCacheSize values put in it, for every request
// that uses one Client. The zero value is ready. It is safe for use from many
// goroutines.
type recent[K comparable, V any] struct {
	mu    sync.Mutex
	kept  map[K]V
	order []K // ring of the keys in kept, oldest at next
	next  int
}

type previewCache = recent[previewKey, preview]

func (c *recent[K, V]) get(key K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	found, ok := c.kept[key]
	return found, ok
}

func (c *recent[K, V]) put(key K, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.kept == nil {
		c.kept = make(map[K]V)
	}
	if _, ok := c.kept[key]; ok {
		c.kept[key] = value
		return
	}
	if len(c.order) < previewCacheSize {
		c.order = append(c.order, key)
	} else {
		delete(c.kept, c.order[c.next])
		c.order[c.next] = key
		c.next = (c.next + 1) % previewCacheSize
	}
	c.kept[key] = value
}

// previewsOf returns the preview of each message in ids. blobs maps a message
// id to its blobId. A preview comes from the cache when the same content was
// seen before, and from the message's body when not. A message without a
// blobId is read every time. A message Stalwart no longer has gets no entry.
func previewsOf(ctx context.Context, client *Client, accountID string, ids []string, blobs map[string]string) (map[string]preview, error) {
	out := make(map[string]preview, len(ids))
	var missing []string
	for _, id := range ids {
		if blob := blobs[id]; blob != "" {
			if found, ok := client.previews.get(previewKey{accountID, id, blob}); ok {
				out[id] = found
				continue
			}
		}
		missing = append(missing, id)
	}
	for len(missing) > 0 {
		batch := missing[:min(previewBatch, len(missing))]
		missing = missing[len(batch):]
		made, err := makePreviews(ctx, client, accountID, batch)
		if err != nil {
			return nil, err
		}
		for id, value := range made {
			out[id] = value
			if blob := blobs[id]; blob != "" {
				client.previews.put(previewKey{accountID, id, blob}, value)
			}
		}
	}
	return out, nil
}

// makePreviews reads the bodies of ids and returns a preview of each one
// Stalwart returned.
//
// One message with many body parts can make the response larger than
// maxJMAPResponse, or nested too deep to read. Then the batch is read again in
// two halves, so the other messages still get a preview and one message cannot
// stop an inbox from being listed. A message that is too large alone gets an
// empty preview with removed set.
func makePreviews(ctx context.Context, client *Client, accountID string, ids []string) (map[string]preview, error) {
	raw, err := client.invoke(ctx, "g", "Email/get", map[string]any{
		"accountId":           accountID,
		"ids":                 ids,
		"properties":          []string{"bodyStructure", "htmlBody", "bodyValues"},
		"bodyProperties":      []string{"partId", "type", "disposition", "subParts"},
		"fetchHTMLBodyValues": true,
		"maxBodyValueBytes":   previewBodyBytes,
	})
	if errors.Is(err, errResponseTooLarge) {
		if len(ids) == 1 {
			return map[string]preview{ids[0]: {removed: true}}, nil
		}
		half := len(ids) / 2
		out, err := makePreviews(ctx, client, accountID, ids[:half])
		if err != nil {
			return nil, err
		}
		rest, err := makePreviews(ctx, client, accountID, ids[half:])
		if err != nil {
			return nil, err
		}
		for id, value := range rest {
			out[id] = value
		}
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var got struct {
		List []struct {
			ID string `json:"id"`
			emailBody
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, err
	}
	out := make(map[string]preview, len(got.List))
	for _, item := range got.List {
		text, _, removed := visibleBody(item.emailBody, previewBodyBytes)
		out[item.ID] = preview{text: visible.Preview(text), removed: removed}
	}
	return out, nil
}
