// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package config

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const lockChildEnv = "INBAI_TEST_LOCK_CHILD"

// childLock is the lock of the other program. Go closes a file that nothing uses any more, and
// that would give the lock back while the program still runs.
var childLock *Lock

// TestMain lets the test binary be the other program that holds a lock.
func TestMain(m *testing.M) {
	if path := os.Getenv(lockChildEnv); path != "" {
		var err error
		if childLock, err = TakeLock(path); err != nil {
			_, _ = os.Stdout.WriteString(err.Error() + "\n")
			os.Exit(1)
		}
		_, _ = os.Stdout.WriteString("held\n")
		select {}
	}
	os.Exit(m.Run())
}

func lockConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func wantReason(t *testing.T, path, want string) {
	t.Helper()
	got, err := CheckLock(path)
	if err != nil || (want == "") != (got == "") || !strings.Contains(got, want) {
		t.Fatalf("reason %q %v, want %q", got, err, want)
	}
}

func TestLockIsHeldUntilRelease(t *testing.T) {
	path := lockConfig(t)
	if _, err := CheckLock(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("without a lock file: %v", err)
	}
	lock, err := TakeLock(path)
	if err != nil {
		t.Fatal(err)
	}
	wantReason(t, path, "is at work")
	if _, err := TakeLock(path); !errors.Is(err, ErrLocked) {
		t.Fatalf("a second command got the lock: %v", err)
	}
	info, err := os.Stat(LockPath(path))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("lock file: %v %v", info, err)
	}
	lock.Release()
	lock.Release()
	wantReason(t, path, "")
	if lock, err = TakeLock(path); err != nil {
		t.Fatal(err)
	}
	lock.Release()
}

// The system gives the lock back when the program ends, also when it is killed.
func TestLockEndsWithItsProgram(t *testing.T) {
	path := lockConfig(t)
	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), lockChildEnv+"="+path)
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if line, _ := bufio.NewReader(out).ReadString('\n'); line != "held\n" {
		_ = child.Process.Kill()
		t.Fatalf("the other program said %q", line)
	}
	wantReason(t, path, "is at work")
	_ = child.Process.Kill()
	_ = child.Wait()
	wantReason(t, path, "")
}

func TestLockNoteStaysAfterTheCommand(t *testing.T) {
	path := lockConfig(t)
	for _, note := range []string{"a restore did not finish, run it again", "shorter", ""} {
		lock, err := TakeLock(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := lock.SetNote(note); err != nil {
			t.Fatal(err)
		}
		if got, err := lock.Note(); err != nil || got != note {
			t.Fatalf("note %q %v, want %q", got, err, note)
		}
		lock.Release()
		if got, err := CheckLock(path); err != nil || got != note {
			t.Fatalf("reason %q %v, want %q", got, err, note)
		}
	}
}

func TestLockRefusesAFileThatIsNotItsOwn(t *testing.T) {
	path := lockConfig(t)
	other := filepath.Join(filepath.Dir(path), "other")
	if err := os.WriteFile(other, []byte("text"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, LockPath(path)); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeLock(path); err == nil {
		t.Fatal("took a link to another file")
	}
	if _, err := CheckLock(path); err == nil {
		t.Fatal("read a link to another file")
	}
	if raw, err := os.ReadFile(other); err != nil || string(raw) != "text" {
		t.Fatalf("the other file: %q %v", raw, err)
	}
	if err := os.Remove(LockPath(path)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(LockPath(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeLock(path); err == nil {
		t.Fatal("took a folder")
	}
}

func TestLockMakesAnOpenFilePrivate(t *testing.T) {
	path := lockConfig(t)
	if err := os.WriteFile(LockPath(path), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	lock, err := TakeLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if info, err := os.Stat(LockPath(path)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("lock file: %v %v", info, err)
	}
}
