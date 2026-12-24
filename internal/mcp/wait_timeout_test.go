// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"testing"
	"time"
)

func TestWaitTimeout(t *testing.T) {
	tests := []struct {
		name string
		args map[string]any
		want time.Duration
	}{
		{"above the maximum is cut to 25", map[string]any{"timeoutSeconds": float64(30)}, 25 * time.Second},
		{"the maximum stays 25", map[string]any{"timeoutSeconds": float64(25)}, 25 * time.Second},
		{"zero becomes the default 5", map[string]any{"timeoutSeconds": float64(0)}, 5 * time.Second},
		{"missing becomes the default 5", map[string]any{}, 5 * time.Second},
		{"negative becomes the default 5", map[string]any{"timeoutSeconds": float64(-3)}, 5 * time.Second},
		{"null becomes the default 5", map[string]any{"timeoutSeconds": nil}, 5 * time.Second},
		{"a fraction stays as given", map[string]any{"timeoutSeconds": 0.5}, 500 * time.Millisecond},
		{"in range stays as given", map[string]any{"timeoutSeconds": float64(10)}, 10 * time.Second},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := waitTimeout(tc.args); err != nil || got != tc.want {
				t.Fatalf("waitTimeout(%v) = %v, %v, want %v", tc.args, got, err, tc.want)
			}
		})
	}
}
