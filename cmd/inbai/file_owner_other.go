// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package main

import "os"

// statOwner reports that this system has no user id for a file.
func statOwner(os.FileInfo) (int, bool) { return 0, false }
