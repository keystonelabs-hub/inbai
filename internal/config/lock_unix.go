// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package config

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

const lockFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// openLock opens the lock file, which only the owner of config.json and root can open. A file
// that root makes gets that owner.
func openLock(configPath string) (*os.File, error) {
	path := LockPath(configPath)
	info, err := os.Stat(configPath)
	if err != nil {
		return nil, err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, fmt.Errorf("cannot tell who owns %s", configPath)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|lockFlags, 0o600)
	if err == nil && os.Geteuid() == 0 {
		if err := f.Chown(int(owner.Uid), int(owner.Gid)); err != nil {
			return nil, errors.Join(err, f.Close())
		}
	} else if errors.Is(err, os.ErrExist) {
		f, err = os.OpenFile(path, os.O_RDWR|lockFlags, 0)
	}
	if err != nil {
		return nil, err
	}
	info, err = f.Stat()
	if err == nil {
		if st, ok := info.Sys().(*syscall.Stat_t); !ok || !info.Mode().IsRegular() || st.Uid != owner.Uid {
			err = fmt.Errorf("%s is not a file of the user that owns config.json. Delete it", path)
		} else {
			err = f.Chmod(0o600)
		}
	}
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

func openLockToRead(configPath string) (*os.File, error) {
	return os.OpenFile(LockPath(configPath), os.O_RDONLY|lockFlags, 0)
}

// flock takes the lock without waiting, for one holder or for any number of readers.
func flock(f *os.File, alone bool) error {
	how := syscall.LOCK_SH
	if alone {
		how = syscall.LOCK_EX
	}
	for {
		err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB)
		switch {
		case errors.Is(err, syscall.EINTR):
		case errors.Is(err, syscall.EWOULDBLOCK):
			return ErrLocked
		default:
			return err
		}
	}
}
