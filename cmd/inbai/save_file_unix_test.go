// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Root can write a backup to the file of a backup user, who can still read it.
// The file belongs to root when anyone else can write to the folder.
func TestSavePrivateFileOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("only root can give a file to another user")
	}
	const owner, other = 1000, 1001
	for name, tc := range map[string]struct {
		uid  int
		mode os.FileMode
		link string // the name that is a link, if any
		want uint32
	}{
		"folder of root":                     {uid: 0, mode: 0o755, want: owner},
		"folder of root behind a link":       {uid: 0, mode: 0o755, link: "folder", want: owner},
		"file in it behind a link":           {uid: 0, mode: 0o755, link: "file", want: owner},
		"folder of the owner":                {uid: owner, mode: 0o700},
		"folder of the owner behind a link":  {uid: owner, mode: 0o755, link: "folder"},
		"folder of another user":             {uid: other, mode: 0o755},
		"folder that everyone shares":        {uid: 0, mode: 0o777 | os.ModeSticky},
		"shared folder behind a link":        {uid: 0, mode: 0o777 | os.ModeSticky, link: "folder"},
		"folder of root for a group":         {uid: 0, mode: 0o775},
		"folder of the owner for a group":    {uid: owner, mode: 0o775},
		"folder of the owner for all others": {uid: owner, mode: 0o757},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			folder := filepath.Join(dir, "folder")
			if err := os.Mkdir(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(folder, "out")
			putFile(t, path, "old", 0o644)
			if err := errors.Join(os.Chown(path, owner, other), os.Chown(folder, tc.uid, other), os.Chmod(folder, tc.mode)); err != nil {
				t.Fatal(err)
			}
			named, link := path, filepath.Join(dir, "link")
			switch tc.link {
			case "file":
				named = link
				if err := os.Symlink(path, link); err != nil {
					t.Fatal(err)
				}
			case "folder":
				named = filepath.Join(link, "out")
				if err := os.Symlink(folder, link); err != nil {
					t.Fatal(err)
				}
			}
			if err := savePrivateFile(named, []byte("new")); err != nil {
				t.Fatal(err)
			}
			wantFile(t, path, "new")
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			st := info.Sys().(*syscall.Stat_t)
			if st.Uid != tc.want || (tc.want == owner && st.Gid != other) {
				t.Fatalf("the file belongs to %d:%d, want user %d", st.Uid, st.Gid, tc.want)
			}
		})
	}
}

// When something else takes the place of the file while the command runs, the
// command stops and changes neither.
func TestSavePrivateFileStopsWhenAnotherFileTakesItsPlace(t *testing.T) {
	for name, put := range map[string]func(path, other string) error{
		"a link":       func(path, other string) error { return os.Symlink(other, path) },
		"another file": func(path, other string) error { return os.Link(other, path) },
		"a folder":     func(path, _ string) error { return os.Mkdir(path, 0o700) },
		"a pipe":       func(path, _ string) error { return syscall.Mkfifo(path, 0o600) },
		"a pipe with a reader": func(path, _ string) error {
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				return err
			}
			r, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err == nil {
				t.Cleanup(func() { _ = r.Close() })
			}
			return err
		},
	} {
		// The file is opened twice: to ask for the right to write to it, and to
		// write into it when no new file can take its place.
		for _, at := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s at open %d", name, at), func(t *testing.T) {
				dir := t.TempDir()
				path, moved, other := filepath.Join(dir, "out"), filepath.Join(dir, "moved"), filepath.Join(dir, "other")
				putFile(t, path, "old", 0o644)
				putFile(t, other, "another", 0o644)
				failRename(t, syscall.EBUSY)
				orig, opened := openOldFile, 0
				t.Cleanup(func() { openOldFile = orig })
				openOldFile = func(name string, flag int, mode os.FileMode) (*os.File, error) {
					if opened++; opened == at {
						if err := errors.Join(os.Rename(path, moved), put(path, other)); err != nil {
							t.Fatal(err)
						}
					}
					return orig(name, flag, mode)
				}
				err := savePrivateFile(path, []byte("new"))
				if err == nil || !strings.Contains(err.Error(), path+" was not written to") {
					t.Fatal(err)
				}
				for file, want := range map[string]string{moved: "old", other: "another"} {
					info, err := os.Stat(file)
					if err != nil || info.Mode() != 0o644 {
						t.Fatalf("%s: %v, %v", file, info, err)
					}
					if got, err := os.ReadFile(file); err != nil || string(got) != want {
						t.Fatalf("%s holds %q, %v", file, got, err)
					}
				}
				wantOnly(t, dir, "moved", "other", "out")
			})
		}
	}
}
