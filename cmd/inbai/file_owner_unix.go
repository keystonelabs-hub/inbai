// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// onlyThisFile are the flags to open a file, and not what a link points to or a
// pipe that waits for a reader.
const onlyThisFile = syscall.O_NOFOLLOW | onlyNoWait

// onlyNoWait is the flag to open a file without waiting for the reader of a pipe.
const onlyNoWait = syscall.O_NONBLOCK

// statOwner returns the user id that owns the file.
func statOwner(info os.FileInfo) (int, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(st.Uid), true
}

// keepOwner gives f, a new file next to old, the owner and the group of old
// when root runs the command. oldName is the name of old in that folder.
// Another user may not do that, and gets a file of their own.
//
// The folder must belong to root, and no one else may write to it. Then the old
// file is there because root wants it. In any other folder, such as /tmp or the
// home of a user, the new file belongs to root.
func keepOwner(f *os.File, oldName string, old os.FileInfo) error {
	st, ok := old.Sys().(*syscall.Stat_t)
	if !ok || os.Geteuid() != 0 {
		return nil
	}
	dir, err := os.OpenRoot(filepath.Dir(f.Name()))
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	folder, err := dir.Stat(".")
	if err != nil {
		return err
	}
	uid, ok := statOwner(folder)
	if !ok || uid != 0 || folder.Mode().Perm()&0o022 != 0 {
		return nil
	}
	// Both files must be in the folder that was just looked at, and not in one
	// that had its name before.
	made, err := f.Stat()
	if err != nil {
		return err
	}
	for name, want := range map[string]os.FileInfo{filepath.Base(f.Name()): made, oldName: old} {
		if now, err := dir.Lstat(name); err != nil || !os.SameFile(now, want) {
			return nil
		}
	}
	return f.Chown(int(st.Uid), int(st.Gid))
}

// replaceAsRoot tries again to put a new file in place of old when root runs the command and
// old belongs to another user. It does every step in one open folder. That user can change
// the folder behind the path, and so make the first try fail. The new file belongs to root.
//
// It returns false when no new file can take the place of old in the folder old is in, so
// old is mounted by itself or its folder is read-only.
func replaceAsRoot(path string, old os.FileInfo, data []byte) (done bool, err error) {
	if uid, ok := statOwner(old); !ok || uid == 0 || os.Geteuid() != 0 {
		return false, nil
	}
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return false, err
	}
	defer func() { _ = dir.Close() }()
	name := filepath.Base(path)
	if now, err := dir.Lstat(name); err != nil || !os.SameFile(now, old) {
		return false, fmt.Errorf("%s was not written to: another file took its place in the meantime. Run the command again", path)
	}
	tmpName := ".inbai-" + rand.Text() + ".tmp"
	tmp, err := dir.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		_, err = tmp.Write(data)
		err = errors.Join(err, tmp.Sync(), tmp.Close())
		if err == nil {
			err = dir.Rename(tmpName, name)
		}
		if err != nil {
			_ = dir.Remove(tmpName)
		}
	}
	var kept notReplacedError
	if errors.As(notReplaced(err), &kept) {
		return false, nil
	}
	return err == nil, err
}
