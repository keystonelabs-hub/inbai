// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build race

package imap

import "time"

// The race detector makes the same work many times slower, and more so on a busy
// computer.
func init() { slow = 180 * time.Second }
