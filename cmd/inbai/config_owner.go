// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
)

// configOwnerProblem says why root must not run a command that writes the config at path,
// or returns "". The new file would belong to root, and inbaid, which runs as the user
// that owns the old one, could not read it. Without a file it looks at the folder the file
// would be written to, or else at the nearest folder that exists.
func configOwnerProblem(path string) string {
	if serviceEnv.euid() != 0 {
		return ""
	}
	for {
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) && filepath.Dir(path) != path {
			path = filepath.Dir(path)
			continue
		}
		// The command says itself what is wrong with a path that cannot be read.
		if err != nil {
			return ""
		}
		uid, ok := fileOwner(info)
		if !ok || uid == 0 {
			return ""
		}
		name := strconv.Itoa(uid)
		if u, err := user.LookupId(name); err == nil {
			name = u.Username
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		return fmt.Sprintf("%s belongs to %s. Run this command as %s, without sudo.", path, name, name)
	}
}
