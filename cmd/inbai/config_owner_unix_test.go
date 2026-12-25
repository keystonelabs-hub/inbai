// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestRootDoesNotUpgradeOverTheConfigOfAUser(t *testing.T) {
	h := newUpgradeHost(t)
	serviceEnv.euid = func() int { return 0 }
	fileOwner = func(os.FileInfo) (int, bool) { return ownerID, true }
	code, stdout, stderr := h.upgrade("--yes")
	want := h.config + " belongs to " + strconv.Itoa(ownerID)
	if code != 2 || stdout != "" || !strings.Contains(stderr, want) || !strings.HasSuffix(stderr, "Nothing was changed.\n") {
		t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	h.wantEvents("release /releases")
	h.unchanged()

	if code, _, stderr := h.upgrade("--dry-run"); code != 0 {
		t.Fatalf("dry run: exit %d: %s", code, stderr)
	}
}

func TestRootDoesNotRestoreOverTheConfigOfAUser(t *testing.T) {
	for _, mail := range [][]string{nil, {"--with-mail"}} {
		t.Run(strings.Join(mail, ""), func(t *testing.T) {
			h, dir := newRestoreHost(t)
			before := readFile(t, h.config)
			config, err := os.Stat(h.config)
			if err != nil {
				t.Fatal(err)
			}
			// Root made the backup, and the config belongs to a user.
			serviceEnv.euid = func() int { return 0 }
			fileOwner = func(info os.FileInfo) (int, bool) {
				if os.SameFile(info, config) {
					return ownerID, true
				}
				return 0, true
			}
			code, stdout, stderr := h.run(append([]string{"restore", "--full", dir, "--yes"}, mail...)...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, h.config+" belongs to ") || !strings.HasSuffix(stderr, "Nothing was changed.\n") {
				t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
			}
			h.wantCalls(callPS)
			if readFile(t, h.config) != before {
				t.Error("config.json changed")
			}
		})
	}
}
