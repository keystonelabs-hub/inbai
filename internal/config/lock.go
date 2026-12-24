// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"io"
	"os"
	"strings"
	"time"
)

// ErrLocked says that another command holds the lock file.
var ErrLocked = errors.New("another inbai command is at work on this install")

// lockPatience is how long TakeLock tries again. inbaid holds the lock for a moment when it
// starts.
const lockPatience = 2 * time.Second

// Lock is the lock file next to config.json. inbai holds it while inbaid must not use the
// database, and inbaid waits for it before it opens the database. The system drops the lock
// when the program that holds it ends. The file itself stays: a new file would have a lock of
// its own.
//
// The file is empty, or holds a note: one line that says why inbaid must stay stopped after
// the command has ended. inbaid waits for that too.
type Lock struct{ f *os.File }

// LockPath is the lock file for the config file at configPath.
func LockPath(configPath string) string { return configPath + ".lock" }

// TakeLock makes the lock file when it is not there, and takes the lock.
func TakeLock(configPath string) (*Lock, error) {
	f, err := openLock(configPath)
	if err != nil {
		return nil, err
	}
	for end := time.Now().Add(lockPatience); ; time.Sleep(50 * time.Millisecond) {
		if err = flock(f, true); err == nil {
			return &Lock{f}, nil
		}
		if !errors.Is(err, ErrLocked) || time.Now().After(end) {
			return nil, errors.Join(err, f.Close())
		}
	}
}

// Note returns the note in the file.
func (l *Lock) Note() (string, error) {
	_, err := l.f.Seek(0, io.SeekStart)
	if err != nil {
		return "", err
	}
	return readNote(l.f)
}

// SetNote replaces the note. An empty one lets inbaid start again.
func (l *Lock) SetNote(note string) error {
	if err := l.f.Truncate(0); err != nil || note == "" {
		return err
	}
	if _, err := l.f.WriteAt([]byte(note+"\n"), 0); err != nil {
		return err
	}
	return l.f.Sync()
}

// Release gives the lock back. It may be called more than once.
func (l *Lock) Release() { _ = l.f.Close() }

// CheckLock says why inbaid must wait, or returns an empty reason. It does not keep the lock.
// The error is os.ErrNotExist when there is no lock file.
func CheckLock(configPath string) (reason string, err error) {
	f, err := openLockToRead(configPath)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	if err := flock(f, false); errors.Is(err, ErrLocked) {
		return "an inbai backup, restore, upgrade or service install is at work", nil
	} else if err != nil {
		return "", err
	}
	return readNote(f)
}

func readNote(f *os.File) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(f, 1000))
	return strings.TrimSpace(string(raw)), err
}
