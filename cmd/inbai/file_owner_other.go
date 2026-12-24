// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package main

import "os"

// onlyThisFile has no flags here.
const onlyThisFile = 0

const onlyNoWait = 0

// statOwner reports that this system has no user id for a file.
func statOwner(os.FileInfo) (int, bool) { return 0, false }

// keepOwner does nothing: a new file belongs to the user who made it.
func keepOwner(*os.File, string, os.FileInfo) error { return nil }

// replaceAsRoot does nothing: only root on Unix needs it.
func replaceAsRoot(string, os.FileInfo, []byte) (bool, error) { return false, nil }
