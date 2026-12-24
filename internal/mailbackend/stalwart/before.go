// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

var _ mailbackend.OldLister = Mail{}

// ListBefore returns one page of the messages in the inbox received before a time, newest first.
func (m Mail) ListBefore(ctx context.Context, accountID string, before time.Time, page mailbackend.Page) ([]mailbackend.Message, string, error) {
	filter := map[string]any{"before": before.UTC().Format(time.RFC3339)}
	raw, next, err := queryMessages(ctx, m.Client, accountID, filter, page)
	if err != nil {
		return nil, "", noInbox(err)
	}
	return toMessages(raw), next, nil
}
