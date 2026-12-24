// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"testing"
)

func TestRetentionPositionKeepsTheLastInbox(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	want := ""
	for _, inbox := range []string{"inbox-b", "inbox-a", ""} {
		got, err := db.RetentionPosition(ctx)
		if err != nil || got != want {
			t.Fatalf("position %q err %v, want %q", got, err, want)
		}
		if err := db.SaveRetentionPosition(ctx, inbox); err != nil {
			t.Fatal(err)
		}
		want = inbox
	}
	if got, err := db.RetentionPosition(ctx); err != nil || got != "" {
		t.Fatalf("position %q err %v, want none", got, err)
	}
}
