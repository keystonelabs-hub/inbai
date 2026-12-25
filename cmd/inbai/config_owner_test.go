// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

// ownerID is a user id that no account on a test host has.
const ownerID = 1999999999

// runsAs makes the commands see a host where the user euid runs them, and where every file
// and folder belongs to owner.
func runsAs(t *testing.T, euid, owner int) *fakeRun {
	t.Helper()
	f := &fakeRun{}
	h := fakeServiceHostValue("linux", f)
	h.euid = func() int { return euid }
	useServiceHost(t, h)
	orig := fileOwner
	t.Cleanup(func() { fileOwner = orig })
	fileOwner = func(os.FileInfo) (int, bool) { return owner, true }
	return f
}

func TestConfigOwnerProblem(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "inbai")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "config.json")
	putFile(t, file, "{}", 0o600)

	for _, tc := range []struct {
		name        string
		euid, owner int
		path, stops string
	}{
		{"root, file of a user", 0, ownerID, file, file},
		{"root, file of root", 0, 0, file, ""},
		{"a user, own file", 1000, 1000, file, ""},
		{"no user ids", -1, ownerID, file, ""},
		{"root, no file, folder of a user", 0, ownerID, filepath.Join(folder, "other.json"), folder},
		{"root, no folder, folder above of a user", 0, ownerID, filepath.Join(root, "a", "b", "config.json"), root},
		{"root, no file, folder of root", 0, 0, filepath.Join(folder, "other.json"), ""},
		{"root, a file where a folder belongs", 0, ownerID, filepath.Join(file, "config.json"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && strings.Contains(tc.name, "where a folder belongs") {
				t.Skip("Windows reports this as a missing path")
			}
			runsAs(t, tc.euid, tc.owner)
			want := ""
			if tc.stops != "" {
				id := strconv.Itoa(ownerID)
				want = tc.stops + " belongs to " + id + ". Run this command as " + id + ", without sudo."
			}
			if got := configOwnerProblem(tc.path); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}

	t.Run("the message names the user", func(t *testing.T) {
		me, err := user.Current()
		if err != nil {
			t.Skip(err)
		}
		uid, err := strconv.Atoi(me.Uid)
		if err != nil || uid == 0 {
			t.Skip("needs a user id other than root's")
		}
		runsAs(t, 0, uid)
		want := file + " belongs to " + me.Username + ". Run this command as " + me.Username + ", without sudo."
		if got := configOwnerProblem(file); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

// ownedConfig writes a config that points at a server which counts its requests.
func ownedConfig(t *testing.T) (path, before string, requests *int) {
	t.Helper()
	requests = new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*requests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"days":30}`))
	}))
	t.Cleanup(srv.Close)
	path = filepath.Join(t.TempDir(), "config.json")
	if err := writeConfig(path, config.File{
		Domain: "example.com", APIURL: srv.URL, OperatorToken: strings.Repeat("a", 40),
		Inboxes: map[string]string{"alice@example.com": "acc1"},
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, string(raw), requests
}

func TestRootDoesNotWriteTheConfigOfAUser(t *testing.T) {
	env := map[string]string{"INBAI_OPERATOR_TOKEN": strings.Repeat("b", 40)}
	oauth := map[string]string{"INBAI_CLIENT_SECRET": "made-up-secret"}
	for _, tc := range []struct {
		args []string
		env  map[string]string
	}{
		{[]string{"init", "--domain", "example.com"}, nil},
		{[]string{"login"}, env},
		{[]string{"login", "--client-id", "made-up-id"}, oauth},
		{[]string{"login", "--clear"}, nil},
		{[]string{"inbox", "create", "bob"}, nil},
		{[]string{"inbox", "delete", "alice"}, nil},
		{[]string{"inbox", "generate", "--count", "2"}, nil},
		{[]string{"retention", "--days", "7"}, nil},
		{[]string{"service", "install"}, nil},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			path, before, requests := ownedConfig(t)
			f := runsAs(t, 0, ownerID)
			var stdout, stderr bytes.Buffer
			args := configArgs(tc.args, path)
			code := run(args, &stdout, &stderr, func(key string) string { return tc.env[key] })
			if code != 2 || !strings.Contains(stderr.String(), path+" belongs to ") || !strings.Contains(stderr.String(), ", without sudo.") {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			if *requests != 0 || len(f.calls) != 0 {
				t.Fatalf("%d requests, commands %v", *requests, f.calls)
			}
			wantFile(t, path, before)
			wantOnly(t, filepath.Dir(path), "config.json")
		})
	}
}

func TestRootMayReadTheConfigOfAUser(t *testing.T) {
	for _, args := range [][]string{
		{"retention"},
		{"retention", "--days", "7", "--inbox", "acc1"},
		{"retention", "run"},
		{"inbox", "list"},
		{"init", "--help"},
		{"login", "--help"},
		{"service", "install", "--dry-run"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			path, before, _ := ownedConfig(t)
			runsAs(t, 0, ownerID)
			var stdout, stderr bytes.Buffer
			run(configArgs(args, path), &stdout, &stderr, func(string) string { return "" })
			if strings.Contains(stderr.String(), "without sudo") {
				t.Fatal(stderr.String())
			}
			wantFile(t, path, before)
		})
	}
}

// configArgs adds --config after the command words and before what follows them, so a
// flag is not read as an argument.
func configArgs(args []string, path string) []string {
	words := 1
	if args[0] == "inbox" || args[0] == "service" || len(args) > 1 && args[1] == "run" {
		words = 2
	}
	out := append([]string{}, args[:words]...)
	out = append(out, "--config", path)
	return append(out, args[words:]...)
}
