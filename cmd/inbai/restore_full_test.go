// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/version"
)

const (
	callPS     = "docker compose -f compose.yaml ps -q"
	callExec   = "docker compose -f compose.yaml exec -T postgres "
	callUp     = "docker compose -f compose.yaml up -d --wait postgres"
	callLoad   = callExec + "psql -U stalwart -d stalwart -v ON_ERROR_STOP=1 -q"
	callImport = "restore --file inbai.json"
)

// newRestoreHost is a host that was upgraded after a full backup. It returns the backup folder.
func newRestoreHost(t *testing.T) (*fullHost, string) {
	t.Helper()
	h := newFullHost(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Whatever the umask is: the restore refuses a folder above the backup that others can write.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, "copy")
	if code, _, stderr := h.backup("--dir", dir); code != 0 {
		t.Fatalf("backup: exit %d: %s", code, stderr)
	}
	h.calls = nil
	h.writeConfig(h.config, "after")
	h.write(filepath.Join(h.programs, "inbai"), "new inbai", 0o755)
	h.write(filepath.Join(h.programs, "inbaid"), "new inbaid", 0o755)
	return h, dir
}

func (h *fullHost) installCall(dir, name string) string {
	return "install -m 0755 " + filepath.Join(dir, "bin", name) + " " + filepath.Join(h.programs, name)
}

func TestFullRestoreWithoutMail(t *testing.T) {
	h, dir := newRestoreHost(t)
	before := readFile(t, h.config)
	code, stdout, stderr := h.run("restore", "--full", dir, "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.wantCalls(callPS, callStopInbaid, h.installCall(dir, "inbai"), h.installCall(dir, "inbaid"), "init", callImport, callRestart)
	if readFile(t, h.config) != before {
		t.Error("config.json changed")
	}
	if readFile(t, filepath.Join(h.programs, "inbai")) != "inbai program" || readFile(t, filepath.Join(h.programs, "inbaid")) != "inbaid program" {
		t.Error("the programs were not put back")
	}
	if want := []string{"--domain", "agents.example.com", "--config", h.config, "--no-service"}; !slices.Equal(h.initArgs, want) {
		t.Errorf("init %v, want %v", h.initArgs, want)
	}
	assertInOrder(t, stdout, "Agents, keys, grants and events made after the backup are lost", "mail and inboxes stay",
		"Keys, tokens and secrets that you revoked or replaced after the backup work again",
		"Restored the programs and the inbAI database of inbAI "+version.Version+" from "+dir+". Every hosted MCP client must sign in again.\n")
}

func TestFullRestoreUsesTheConfigPathOfTheBackup(t *testing.T) {
	h, dir := newRestoreHost(t)
	other := filepath.Join(t.TempDir(), "config.json")
	h.writeConfig(other, "other")
	env := map[string]string{configEnv: other}
	var stdout, stderr bytes.Buffer
	code := run([]string{"restore", "--full", dir, "--yes"}, &stdout, &stderr, func(key string) string { return env[key] })
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if i := slices.Index(h.initArgs, "--config"); i < 0 || h.initArgs[i+1] != h.config {
		t.Errorf("init %v, want --config %s", h.initArgs, h.config)
	}
}

func TestFullRestoreWithMail(t *testing.T) {
	h, dir := newRestoreHost(t)
	h.write(filepath.Join(h.stack, ".env"), "COMPOSE_PROFILES=public\n", 0o600)
	code, stdout, stderr := h.run("restore", "--full", dir, "--with-mail", "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.wantCalls(callPS, callStopInbaid, h.installCall(dir, "inbai"), h.installCall(dir, "inbaid"),
		callUp, callStopStalwart, callExec+"dropdb -U stalwart stalwart", callExec+"createdb -U stalwart stalwart", callLoad,
		"init", callImport, callRestart)
	if readFile(t, h.config) != readFile(t, filepath.Join(dir, "config.json")) || modeOf(t, h.config) != 0o600 {
		t.Error("config.json was not put back with mode 0600")
	}
	if h.loaded != h.dump {
		t.Errorf("psql read %q", h.loaded)
	}
	if !slices.Contains(h.initArgs, "--public") {
		t.Errorf("init %v on a public install", h.initArgs)
	}
	assertInOrder(t, stdout, "All mail and inboxes that came after the backup are lost", "Restored the programs, config.json, the Stalwart database and the inbAI database")
}

func TestFullRestoreUsesSudoOnlyWhenNeeded(t *testing.T) {
	h, dir := newRestoreHost(t)
	dirWritable = func(string) bool { return false }
	if code, _, stderr := h.run("restore", "--full", dir, "--yes"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, name := range []string{"inbai", "inbaid"} {
		if want := "sudo " + h.installCall(dir, name); !slices.Contains(h.calls, want) {
			t.Errorf("did not run %q: %v", want, h.calls)
		}
	}
}

func TestDirWritable(t *testing.T) {
	dir := t.TempDir()
	if !dirWritable(dir) || dirWritable(filepath.Join(dir, "missing")) {
		t.Error("wrong answer")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestFullRestoreWithoutAService(t *testing.T) {
	h, dir := newRestoreHost(t)
	h.active, h.installed, h.noSudo = false, false, true
	code, stdout, stderr := h.run("restore", "--full", dir, "--yes")
	if code != 0 || !strings.Contains(stdout, "Start inbaid serve now") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, call := range h.calls {
		if strings.Contains(call, "systemctl") || strings.Contains(call, "sudo") {
			t.Errorf("ran %q", call)
		}
	}
}

func TestFullRestoreAsks(t *testing.T) {
	for answer, want := range map[string]int{"yes\n": 0, "y\n": 1, "": 1} {
		h, dir := newRestoreHost(t)
		confirmTerminal = func() bool { return true }
		confirmInput = strings.NewReader(answer)
		code, stdout, stderr := h.run("restore", "--full", dir)
		if code != want || !strings.Contains(stdout, "Type yes to continue: ") {
			t.Errorf("answer %q: exit %d: %s", answer, code, stderr)
		}
		if want != 0 {
			h.untouched()
		}
	}
}

func TestFullRestoreRefusals(t *testing.T) {
	missing := func(name string) func(*fullHost, string) {
		return func(_ *fullHost, dir string) { _ = os.Remove(filepath.Join(dir, name)) }
	}
	mode := func(name string, mode os.FileMode) func(*fullHost, string) {
		return func(_ *fullHost, dir string) { _ = os.Chmod(filepath.Join(dir, name), mode) }
	}
	yes, mail := []string{"--yes"}, []string{"--yes", "--with-mail"}
	for _, tc := range []struct {
		name  string
		setup func(h *fullHost, dir string)
		args  []string
		code  int
		want  string
	}{
		{"no terminal", nil, nil, 2, "Pass --yes"},
		{"with --file", nil, []string{"--file", "x"}, 2, "not both"},
		{"with --json", nil, []string{"--json"}, 2, "--json does not work"},
		{"no manifest", missing("backup.json"), yes, 1, "has no backup.json"},
		{"no database", missing("inbai.json"), yes, 1, "has no inbai.json"},
		{"no inbai", missing("bin/inbai"), yes, 1, "has no bin/inbai"},
		{"no inbaid", missing("bin/inbaid"), yes, 1, "has no bin/inbaid"},
		{"no dump", missing("stalwart.sql"), mail, 1, "has no stalwart.sql"},
		{"no saved config", missing("config.json"), mail, 1, "has no config.json"},
		{"empty dump", func(h *fullHost, dir string) { h.write(filepath.Join(dir, "stalwart.sql"), "", 0o600) }, mail, 1, "stalwart.sql is empty"},
		{"group-writable folder", mode(".", 0o770), yes, 1, "is writable by other users"},
		{"world-writable program folder", mode("bin", 0o757), yes, 1, "is writable by other users"},
		{"group-writable program", mode("bin/inbaid", 0o775), yes, 1, "is writable by other users"},
		{"another owner", func(_ *fullHost, dir string) {
			fileOwner = func(info os.FileInfo) (int, bool) {
				if info.Name() == "inbaid" {
					return fullUID + 1, true
				}
				return fullUID, true
			}
		}, yes, 1, "is not owned by the user"},
		{"group-writable folder above", mode("..", 0o775), yes, 1, "is writable by other users, who could swap the backup"},
		{"folder above of another owner", func(_ *fullHost, dir string) {
			above := filepath.Base(filepath.Dir(dir))
			fileOwner = func(info os.FileInfo) (int, bool) {
				if info.Name() == above {
					return fullUID + 1, true
				}
				return fullUID, true
			}
		}, yes, 1, "belongs to another user, who could swap the backup"},
		{"another version", func(_ *fullHost, dir string) {
			old := version.Version
			version.Version = "9.9.9"
			t.Cleanup(func() { version.Version = old })
		}, yes, 1, "Run the one in the backup"},
		{"external mode", func(h *fullHost, _ string) {
			h.write(h.config, `{"domain":"agents.example.com","databaseUrl":"`+fullDSN+`"}`, 0o600)
		}, yes, 1, "has no stackDir"},
		{"inbaid by hand", func(h *fullHost, _ string) { h.active, h.installed, h.byHand = false, false, true }, yes, 1, "Stop inbaid serve"},
		{"no sudo", func(h *fullHost, _ string) { h.noSudo = true }, yes, 1, "sudo is not installed"},
		{"no Docker", func(h *fullHost, _ string) { h.fail["ps -q"] = errors.New("exit status 1") }, yes, 1, "ps -q failed"},
		{"another install", func(h *fullHost, dir string) {
			h.write(filepath.Join(dir, "config.json"), `{"domain":"other.example.com","databaseUrl":"x","stackDir":"/x"}`, 0o600)
		}, mail, 1, "not from this install"},
		{"config says public and the stack does not", func(h *fullHost, _ string) { h.setPublicURL(h.config) }, yes, 1, "cannot tell whether this host is public or local"},
		{"public backup on a host that is local now", func(h *fullHost, dir string) { h.setPublicURL(filepath.Join(dir, "config.json")) }, mail, 1, "Run inbai init --public first, or restore without --with-mail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, dir := newRestoreHost(t)
			before := readFile(t, h.config)
			if tc.setup != nil {
				tc.setup(h, dir)
			}
			changed := readFile(t, h.config) != before
			code, _, stderr := h.run(append([]string{"restore", "--full", dir}, tc.args...)...)
			if code != tc.code || !strings.Contains(stderr, tc.want) {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			h.untouched()
			if !changed && readFile(t, h.config) != before {
				t.Error("config.json changed")
			}
			if readFile(t, filepath.Join(h.programs, "inbai")) != "new inbai" {
				t.Error("the program changed")
			}
		})
	}
}

// A folder like /tmp is fine above the backup: only the owner of an entry can rename it there.
// A folder of root is fine too.
func TestFullRestoreFromAStickyFolder(t *testing.T) {
	h, dir := newRestoreHost(t)
	if err := os.Chmod(filepath.Dir(dir), os.ModeSticky|0o777); err != nil {
		t.Fatal(err)
	}
	above := filepath.Base(filepath.Dir(dir))
	fileOwner = func(info os.FileInfo) (int, bool) {
		if info.Name() == above {
			return 0, true
		}
		return fullUID, true
	}
	if code, _, stderr := h.run("restore", "--full", dir, "--yes"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}

func TestStatOwner(t *testing.T) {
	info, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if uid, ok := statOwner(info); !ok || uid != os.Geteuid() {
		t.Fatalf("owner %d %v", uid, ok)
	}
}

func TestFullRestoreFailureSaysWhereItStopped(t *testing.T) {
	for i, tc := range []struct {
		part string
		want []string
	}{
		{"stop inbaid", []string{"could not stop inbaid", "inbaid may be stopped", "were not replaced", "config.json was not replaced"}},
		{"bin/inbaid ", []string{"could not put the programs back", "inbaid is stopped", "may be partly replaced", "Stalwart was not stopped"}},
		{"dropdb", []string{"could not drop the Stalwart database", "config.json is the one from the backup", "Stalwart is stopped", "may be dropped", "createdb -U stalwart stalwart"}},
		{"createdb", []string{"could not create the Stalwart database", "is dropped. Its copy is", "If there is no database named stalwart, first run this in", "docker compose exec -T postgres createdb -U stalwart stalwart"}},
		{"psql", []string{"could not load the Stalwart database", "is not loaded completely"}},
		{"init", []string{"could not run inbai init", "Stalwart may be stopped", "inbAI database was not restored"}},
		{"restore --file", []string{"could not restore the inbAI database: made-up failure", "Stalwart is started", "inbAI database was not restored"}},
		{"restart inbaid", []string{"could not start inbaid", "inbaid may be stopped", "The inbAI database is restored"}},
	} {
		// The name is part of the paths in the commands, so it must not hold tc.part.
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			h, dir := newRestoreHost(t)
			h.fail[tc.part] = errors.New("made-up failure")
			code, stdout, stderr := h.run("restore", "--full", dir, "--with-mail", "--yes")
			if code != 1 || strings.Contains(stdout, "Restored") {
				t.Fatalf("exit %d: %s", code, stdout)
			}
			assertInOrder(t, stderr, append(tc.want, "run the restore again:", dir+"/bin/inbai restore --full "+dir+" --with-mail")...)
			if last := h.calls[len(h.calls)-1]; !strings.Contains(last, tc.part) {
				t.Errorf("went on with %q", last)
			}
		})
	}
}

// Between the stop and the end inbaid must not start: first the lock is taken, and after a
// restore that did not finish a note says why. A restore that finishes takes both away.
func TestFullRestoreKeepsInbaidStoppedUntilItFinishes(t *testing.T) {
	h, dir := newRestoreHost(t)
	h.socket = true
	h.onCall = func(call string) {
		if reason, err := config.CheckLock(h.config); call != callPS && !strings.Contains(reason, "is at work") {
			t.Errorf("%s: reason %q, error %v", call, reason, err)
		}
	}
	h.fail["dropdb"] = errors.New("made-up failure")
	code, _, stderr := h.run("restore", "--full", dir, "--with-mail", "--yes")
	if code != 1 || !strings.Contains(stderr, "inbaid is stopped, and stays stopped until a restore finishes or you run "+serviceInstallCommand) {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if reason, err := config.CheckLock(h.config); err != nil || !strings.HasPrefix(reason, "a restore did not finish. Run it again: "+dir) {
		t.Fatalf("reason %q, error %v", reason, err)
	}
	delete(h.fail, "dropdb")
	if code, _, stderr := h.run("restore", "--full", dir, "--with-mail", "--yes"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if reason, err := config.CheckLock(h.config); err != nil || reason != "" {
		t.Fatalf("after the restore: %q %v", reason, err)
	}
}

func TestFullRestoreInterrupted(t *testing.T) {
	h, dir := newRestoreHost(t)
	h.onCall = func(call string) {
		if strings.Contains(call, "dropdb") {
			_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
			time.Sleep(100 * time.Millisecond) // until the handler has cancelled the context
		}
	}
	code, _, stderr := h.run("restore", "--full", dir, "--with-mail", "--yes")
	if code != 130 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	assertInOrder(t, stderr, "could not drop the Stalwart database: interrupted by SIGINT", "may be dropped")
	if last := h.calls[len(h.calls)-1]; !strings.Contains(last, "dropdb") {
		t.Errorf("went on with %q", last)
	}
}

func TestFullRestoreReportsAnInbaidThatDoesNotAnswer(t *testing.T) {
	h, dir := newRestoreHost(t)
	h.crashing = true
	code, _, stderr := h.run("restore", "--full", dir, "--yes")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	assertInOrder(t, stderr, "could not start inbaid", "/healthz did not answer 200", serviceLogCommand, "inbaid was started.")
}
