// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"fmt"
)

// accountBatch is how many accounts one Account/set request creates.
// Stalwart accepts up to a few hundred objects in one set.
var accountBatch = 200

// CreateInboxes creates many accounts. It sends one JMAP request per batch.
// It returns one id per spec, in order. The id is empty for a spec whose
// address an account already has: that account was not created or returned.
// On an error the ids are those of the accounts that were created all the same, each in
// the place of its spec. An empty id then says nothing about the address.
func CreateInboxes(ctx context.Context, client *Client, specs []InboxInput) ([]string, error) {
	if client == nil {
		return nil, fmt.Errorf("missing stalwart client")
	}
	if len(specs) == 0 {
		return nil, fmt.Errorf("no inboxes to create")
	}
	var ids []string
	for start := 0; start < len(specs); start += accountBatch {
		end := start + accountBatch
		if end > len(specs) {
			end = len(specs)
		}
		made, err := createBatch(ctx, client, specs[start:end])
		ids = append(ids, made...)
		if err != nil {
			return ids, err
		}
	}
	return ids, nil
}

func createBatch(ctx context.Context, client *Client, specs []InboxInput) ([]string, error) {
	create := make(map[string]any, len(specs))
	keys := make([]string, len(specs))
	for i, spec := range specs {
		local, err := cleanLocal(spec.Local)
		if err != nil {
			return nil, err
		}
		if spec.DomainID == "" || spec.RoleID == "" {
			return nil, fmt.Errorf("inbox needs a domain and a role")
		}
		secret, err := randomSecret()
		if err != nil {
			return nil, err
		}
		keys[i] = fmt.Sprintf("u%d", i)
		create[keys[i]] = accountWithQuota(local, spec.DomainID, spec.RoleID, secret, spec.QuotaBytes)
	}
	raw, err := client.invoke(ctx, "b", "x:Account/set", map[string]any{"create": create})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(keys))
	created := false
	var failed error
	for i, key := range keys {
		id, err := createdOnly(raw, key)
		if err == nil {
			ids[i], created = id, true
		} else if !accountExists(err) && failed == nil {
			failed = nameRefused(err)
		}
	}
	if failed != nil && !created {
		return nil, failed
	}
	return ids, failed
}
