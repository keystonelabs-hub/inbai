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

	// previewWork is how many messages one page of a list can read when each one
	// takes the most work that one message may. An ordinary newsletter takes less
	// than a thirtieth of that, so a page of 100 of them stays far below it.
	previewWork = 5

	// previewCacheSize is the most entries each cache of a Client keeps. A
	// preview is at most 256 characters, so a full cache is a few MiB.
	previewCacheSize = 8192
)

// preview is the preview of one message and whether something a person would
// not see was left out of the body it was made from.
type preview struct {
	text    string
	removed bool
	// unread is true when the work of the page was used up before this message.
	// Such a preview is not kept, so the next list makes it.
	unread bool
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
//
// The messages share the budget work. When it is used up, an HTML message that
// is left gets an empty preview with removed set, until the next call.
func previewsOf(ctx context.Context, client *Client, accountID string, ids []string, blobs map[string]string, work *visible.Budget) (map[string]preview, error) {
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
	made := func(id string, value preview) {
		out[id] = value
		if blob := blobs[id]; blob != "" && !value.unread {
			client.previews.put(previewKey{accountID, id, blob}, value)
		}
	}
	for len(missing) > 0 {
		batch := missing[:min(previewBatch, len(missing))]
		missing = missing[len(batch):]
		if err := makePreviews(ctx, client, accountID, batch, work, made); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// makePreviews reads the bodies of ids and gives made a preview of each one
// Stalwart returned. It stops between two messages, or inside one, when the
// caller has gone. The previews made until then are kept, so the next call
// starts from there. A message it stopped inside gets no preview.
//
// One message with many body parts can make the response larger than
// maxJMAPResponse, or nested too deep to read. Then the batch is read again in
// two halves, so the other messages still get a preview and one message cannot
// stop an inbox from being listed. A message that is too large alone gets an
// empty preview with removed set.
func makePreviews(ctx context.Context, client *Client, accountID string, ids []string, work *visible.Budget, made func(id string, value preview)) error {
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
			made(ids[0], preview{removed: true})
			return nil
		}
		half := len(ids) / 2
		if err := makePreviews(ctx, client, accountID, ids[:half], work, made); err != nil {
			return err
		}
		return makePreviews(ctx, client, accountID, ids[half:], work, made)
	}
	if err != nil {
		return err
	}
	var got struct {
		List []struct {
			ID string `json:"id"`
			emailBody
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return err
	}
	for _, item := range got.List {
		if err := ctx.Err(); err != nil {
			return err
		}
		unread := false
		text, _, removed, err := visibleBody(item.emailBody, previewBodyBytes, func(pages []string) ([]string, bool, error) {
			texts, removed, ok, err := work.PartsContext(ctx, pages)
			if err != nil {
				return nil, true, err
			}
			unread = !ok
			return texts, removed, nil
		})
		if err != nil {
			return err
		}
		made(item.ID, preview{text: visible.Preview(text), removed: removed, unread: unread})
	}
	return nil
}
