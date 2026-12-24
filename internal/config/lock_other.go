// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build !linux && !darwin

package config

import (
	"errors"
	"os"
	"runtime"
)

// openLock makes the file on Windows, but nothing locks it. Only tests get here: the commands
// that take the lock need Linux or macOS.
func openLock(configPath string) (*os.File, error) {
	if runtime.GOOS != "windows" {
		return nil, errors.New("this needs Linux or macOS")
	}
	return os.OpenFile(LockPath(configPath), os.O_RDWR|os.O_CREATE, 0o600)
}

func openLockToRead(string) (*os.File, error) { return nil, os.ErrNotExist }

func flock(*os.File, bool) error { return nil }
