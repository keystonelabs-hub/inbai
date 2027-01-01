// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build race

package visible

import "time"

// The race detector makes the same work several times slower.
func init() { slow, fullSize, withRace = 60*time.Second, 256<<10, true }
