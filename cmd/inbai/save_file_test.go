// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

func putFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// wantFile checks the content of path and, except on Windows, that only the
// user can read it.
func wantFile(t *testing.T, path, content string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != content {
		t.Fatalf("%s holds %q, %v, want %q", path, got, err, content)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode() != 0o600 {
		t.Fatalf("%s has mode %v, want a file with 0600", path, info.Mode())
	}
}

// wantOnly checks that dir holds these names and no temporary file.
func wantOnly(t *testing.T, dir string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(names) {
		t.Fatalf("%v, %v, want %v", entries, err, names)
	}
	for i, entry := range entries {
		if entry.Name() != names[i] {
			t.Fatalf("%v, want %v", entries, names)
		}
	}
}

func failSync(t *testing.T) {
	t.Helper()
	orig := syncNewFile
	t.Cleanup(func() { syncNewFile = orig })
	syncNewFile = func(*os.File) error { return errors.New("disk full") }
}

func TestSavePrivateFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out")
	if err := savePrivateFile(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	wantFile(t, path, "first")
	putFile(t, path, "a longer old file", 0o644)
	if err := savePrivateFile(path, []byte("second")); err != nil {
		t.Fatal(err)
	}
	wantFile(t, path, "second")
	failSync(t)
	if err := savePrivateFile(path, []byte("third")); err == nil {
		t.Fatal("a failed write was not reported")
	}
	wantFile(t, path, "second")
	wantOnly(t, dir, "out")
}

func TestSavePrivateFileThroughALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a link needs an extra right on Windows")
	}
	for name, old := range map[string]bool{"to a file": true, "to no file yet": false} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "disk"), 0o700); err != nil {
				t.Fatal(err)
			}
			target, link := filepath.Join(dir, "disk", "real"), filepath.Join(dir, "link")
			if old {
				putFile(t, target, "old", 0o644)
			}
			if err := os.Symlink(filepath.Join("disk", "real"), link); err != nil {
				t.Fatal(err)
			}
			if err := savePrivateFile(link, []byte("new")); err != nil {
				t.Fatal(err)
			}
			wantFile(t, target, "new")
			if to, err := os.Readlink(link); err != nil || to != filepath.Join("disk", "real") {
				t.Fatalf("the link is %q, %v", to, err)
			}
			wantOnly(t, filepath.Join(dir, "disk"), "real")
		})
	}
}

func TestSavePrivateFileRefusesAFileTheUserMayNotWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out")
	putFile(t, path, "keep", 0o400)
	if f, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
		_ = f.Close()
		t.Skip("this user may write to every file")
	}
	if err := savePrivateFile(path, []byte("new")); err == nil {
		t.Fatal("a read-only file was replaced")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "keep" {
		t.Fatalf("%q, %v", got, err)
	}
}

// A backup user can have a file of their own in a folder of root.
func TestSavePrivateFileInAFolderTheUserMayNotWriteTo(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out")
	putFile(t, path, "a longer old file", 0o644)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if f, err := os.CreateTemp(dir, "x"); err == nil {
		_ = f.Close()
		t.Skip("this user may write to every folder")
	}
	if err := savePrivateFile(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	wantFile(t, path, "new")
	if err := savePrivateFile(filepath.Join(dir, "other"), []byte("new")); err == nil {
		t.Fatal("a new file was reported in a folder that takes none")
	}
	wantOnly(t, dir, "out")
}

func failRename(t *testing.T, err error) {
	t.Helper()
	orig := renameFile
	t.Cleanup(func() { renameFile = orig })
	renameFile = func(from, to string) error { return &os.LinkError{Op: "rename", Old: from, New: to, Err: err} }
}

// A container can have one file mounted by itself, which no other file can
// replace.
func TestSavePrivateFileWritesToAFileThatCannotBeReplaced(t *testing.T) {
	for _, reason := range []syscall.Errno{syscall.EBUSY, syscall.EXDEV, syscall.EROFS, syscall.EACCES} {
		t.Run(reason.Error(), func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "out")
			putFile(t, path, "a longer old file", 0o644)
			failRename(t, reason)
			if err := savePrivateFile(path, []byte("new")); err != nil {
				t.Fatal(err)
			}
			wantFile(t, path, "new")
			wantOnly(t, dir, "out")
		})
	}
	t.Run("another reason", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "out")
		putFile(t, path, "old", 0o600)
		failRename(t, syscall.EIO)
		if err := savePrivateFile(path, []byte("new")); !errors.Is(err, syscall.EIO) {
			t.Fatal(err)
		}
		wantFile(t, path, "old")
	})
}

// The file of another user can be open to everyone, and only its owner can
// change that.
func TestSavePrivateFileLeavesAFileWhoseModeCannotBeSet(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out")
	putFile(t, path, "old", 0o600)
	failRename(t, syscall.EBUSY)
	orig := setFileMode
	t.Cleanup(func() { setFileMode = orig })
	setFileMode = func(*os.File, os.FileMode) error { return syscall.EPERM }
	err := savePrivateFile(path, []byte("new"))
	if !errors.Is(err, syscall.EPERM) || !strings.Contains(err.Error(), filepath.Base(path)+" was not changed") {
		t.Fatal(err)
	}
	wantFile(t, path, "old")
	wantOnly(t, dir, "out")
}

// config.json is only ever replaced as a whole.
func TestWriteConfigDoesNotWriteIntoTheOldFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	putFile(t, path, "{}", 0o600)
	failRename(t, syscall.EBUSY)
	if err := writeConfig(path, config.File{Domain: "example.com"}); !errors.Is(err, syscall.EBUSY) {
		t.Fatal(err)
	}
	wantFile(t, path, "{}")
	wantOnly(t, dir, "config.json")
}

// A shell gives a command such a path for >(...), and /dev/stdout is a link to
// one.
func TestSavePrivateFileWritesToAnOpenPipeAndFile(t *testing.T) {
	if _, err := os.Stat("/dev/fd"); err != nil {
		t.Skip("no /dev/fd here")
	}
	t.Run("pipe", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Close() }()
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(fmt.Sprintf("/dev/fd/%d", w.Fd()), link); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{fmt.Sprintf("/dev/fd/%d", w.Fd()), link} {
			if err := savePrivateFile(path, []byte("data ")); err != nil {
				t.Fatal(err)
			}
		}
		_ = w.Close()
		if got, err := io.ReadAll(r); err != nil || string(got) != "data data " {
			t.Fatalf("%q, %v", got, err)
		}
	})
	t.Run("file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "out")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := savePrivateFile(fmt.Sprintf("/dev/fd/%d", f.Fd()), []byte("data")); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != "data" {
			t.Fatalf("%q, %v", got, err)
		}
	})
}

func TestMessageAttachmentReplacesTheFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("new"))
	}))
	defer srv.Close()
	cfg := writeSnapshotConfig(t, fmt.Sprintf(`{"domain":"example.com","apiUrl":%q,"inboxes":{"alice@example.com":"a"}}`, srv.URL))
	out := filepath.Join(t.TempDir(), "note.txt")
	putFile(t, out, "old", 0o644)
	save := func() (int, string) {
		var stdout, stderr bytes.Buffer
		code := run([]string{"message", "attachment", "--config", cfg, "--output", out, "alice@example.com", "m", "b"}, &stdout, &stderr, func(string) string { return "t" })
		return code, stderr.String()
	}
	if code, msg := save(); code != 0 {
		t.Fatalf("code %d %s", code, msg)
	}
	wantFile(t, out, "new")
	putFile(t, out, "old", 0o600)
	failSync(t)
	if code, msg := save(); code != 1 || !strings.Contains(msg, "disk full") {
		t.Fatalf("code %d %s", code, msg)
	}
	wantFile(t, out, "old")
}

func TestBackupReplacesTheFile(t *testing.T) {
	dsn := os.Getenv("INBAI_TEST_DATABASE")
	if dsn == "" {
		t.Skip("set INBAI_TEST_DATABASE")
	}
	db, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	out := filepath.Join(t.TempDir(), "inbai.json")
	putFile(t, out, "old", 0o644)
	backup := func() (int, string) {
		var stdout, stderr bytes.Buffer
		code := run([]string{"backup", "--file", out}, &stdout, &stderr, envOf(map[string]string{"INBAI_DATABASE_URL": dsn}))
		return code, stderr.String()
	}
	if code, msg := backup(); code != 0 {
		t.Fatalf("code %d %s", code, msg)
	}
	made, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decode(made); err != nil {
		t.Fatal(err)
	}
	wantFile(t, out, string(made))
	failSync(t)
	if code, msg := backup(); code != 1 || !strings.Contains(msg, "disk full") {
		t.Fatalf("code %d %s", code, msg)
	}
	wantFile(t, out, string(made))
}
