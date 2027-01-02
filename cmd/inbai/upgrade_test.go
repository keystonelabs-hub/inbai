// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/version"
)

const (
	upgradeArchive = "/download/v0.2.0/inbai_0.2.0_linux_amd64.tar.gz"
	upgradeSums    = "/download/v0.2.0/checksums.txt"
)

// childExitError stands for a program that ended with this exit code.
type childExitError int

func (e childExitError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e childExitError) ExitCode() int { return int(e) }

// upgradeHost is a fullHost with inbAI 0.1.0 and a release server that has 0.2.0. Every
// request, host command and child process is recorded in events, in order.
type upgradeHost struct {
	*fullHost
	mu     sync.Mutex
	events []string
	// files are the answers of the release server, by path.
	files map[string]string

	newVersion   string           // what the new inbai version prints
	childErr     map[string]error // the first argument of a child -> its error
	childEnv     []string
	marked       []string // the first argument of each child that got upgradeRunsInitEnv
	initRestarts bool     // init restarts the service, as on a public host
	noMove       bool     // init cannot move the service to the socket
	pid          int
	downPath     string // the API answers 502 here
}

func newUpgradeHost(t *testing.T) *upgradeHost {
	t.Helper()
	h := &upgradeHost{fullHost: newFullHost(t), newVersion: "inbai 0.2.0", childErr: map[string]error{}, pid: 100}

	origVersion := version.Version
	t.Cleanup(func() { version.Version = origVersion })
	version.Version = "0.1.0"

	// Every temporary folder of the command must be gone at the end.
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Cleanup(func() {
		if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
			t.Errorf("left in the temporary folder: %v %v", left, err)
		}
	})
	t.Setenv("INBAI_DATABASE_URL", "postgres://elsewhere")
	t.Setenv(recoveryPasswordEnv, "made-up-recovery-word")
	t.Setenv("UPGRADE_TEST_KEEP", "kept")

	h.api = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.event("GET " + r.URL.Path)
		if !h.byHand && (!h.active || h.crashing) || r.URL.Path == h.downPath {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	t.Cleanup(h.api.Close)
	h.writeConfig(h.config, "live")

	h.files = map[string]string{"/releases": `[{"tag_name": "v0.2.0"}]`}
	h.setArchive(releaseArchive(t, tarEntry{name: "inbai", body: "new inbai"}, tarEntry{name: "inbaid", body: "new inbaid"}, tarEntry{name: "README.md", body: "text"}))
	release := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.event("release " + r.URL.Path)
		body, ok := h.files[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if to, ok := strings.CutPrefix(body, "redirect "); ok {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(release.Close)
	useReleaseServer(t, release)

	h.onCall = h.event
	sh := serviceEnv
	sh.run = func(ctx context.Context, out io.Writer, name string, args ...string) error {
		call := strings.Join(append([]string{name}, args...), " ")
		if call == "systemctl show --property=MainPID inbaid" {
			pid := h.pid
			if !h.active {
				pid = 0
			}
			writef(out, "MainPID=%d\n", pid)
			return nil
		}
		err := h.runHost(ctx, out, name, args...)
		if err == nil && (call == callRestart || call == callStartInbaid) {
			h.pid++
			h.active = true
		}
		return err
	}
	useServiceHost(t, sh)

	origExec := upgradeExec
	t.Cleanup(func() { upgradeExec = origExec })
	upgradeExec = func(_ context.Context, env []string, stdout, _ io.Writer, name string, args ...string) error {
		if name != filepath.Join(h.programs, "inbai") {
			t.Errorf("ran %s", name)
		}
		h.event(strings.Join(append([]string{"inbai"}, args...), " "))
		h.wantPrograms("new inbai", "new inbaid")
		h.childEnv = env
		if slices.Contains(env, upgradeRunsInitEnv+"=1") {
			h.marked = append(h.marked, args[0])
		}
		if err := h.childErr[args[0]]; err != nil {
			return err
		}
		switch args[0] {
		case "version":
			writef(stdout, "%s\n", h.newVersion)
		case "init":
			writef(stdout, "printed by init\n")
			h.socket = !h.noMove
			if h.initRestarts {
				h.pid++
				h.active = true
			}
		case "doctor":
			writef(stdout, "printed by doctor\n")
		}
		return nil
	}
	return h
}

func (h *upgradeHost) event(s string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, s)
}

func (h *upgradeHost) wantEvents(want ...string) {
	h.t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Equal(h.events, want) {
		h.t.Fatalf("events:\n%s\nwant:\n%s", strings.Join(h.events, "\n"), strings.Join(want, "\n"))
	}
}

func (h *upgradeHost) wantPrograms(inbai, inbaid string) {
	h.t.Helper()
	for name, want := range map[string]string{"inbai": inbai, "inbaid": inbaid} {
		if got := readFile(h.t, filepath.Join(h.programs, name)); got != want {
			h.t.Errorf("%s holds %q, want %q", name, got, want)
		}
	}
	if entries, err := os.ReadDir(h.programs); err != nil || len(entries) != 2 {
		h.t.Errorf("the program folder holds %v (%v)", entries, err)
	}
}

// setArchive publishes an archive with its checksum line.
func (h *upgradeHost) setArchive(archive []byte) {
	h.files[upgradeArchive] = string(archive)
	h.files[upgradeSums] = fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), filepath.Base(upgradeArchive))
}

func (h *upgradeHost) upgrade(args ...string) (int, string, string) {
	h.t.Helper()
	return h.run(append([]string{"upgrade", "--config", h.config}, args...)...)
}

func (h *upgradeHost) backups() []string {
	h.t.Helper()
	dirs, err := filepath.Glob(filepath.Join(h.home, "inbai-backup-*"))
	if err != nil {
		h.t.Fatal(err)
	}
	return dirs
}

// unchanged fails when a refused upgrade ran, stopped, wrote or replaced something.
func (h *upgradeHost) unchanged() {
	h.t.Helper()
	h.wantPrograms("inbai program", "inbaid program")
	if len(h.calls) != 0 || len(h.backups()) != 0 || h.childEnv != nil {
		h.t.Errorf("commands %v, backups %v, child ran %v", h.calls, h.backups(), h.childEnv != nil)
	}
}

// refused runs an upgrade that must stop before it changes anything.
func (h *upgradeHost) refused(want string, args ...string) {
	h.t.Helper()
	code, stdout, stderr := h.upgrade(args...)
	if code != 1 || !strings.Contains(stderr, want) || !strings.HasSuffix(stderr, "Nothing was changed.\n") {
		h.t.Errorf("exit %d stdout %q stderr %q, want %q", code, stdout, stderr, want)
	}
	h.unchanged()
}

func TestUpgradeRunsEveryStepInOrder(t *testing.T) {
	h := newUpgradeHost(t)
	h.initRestarts = true
	code, stdout, stderr := h.upgrade("--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	initCall := "init --config " + h.config
	h.wantEvents("release /releases", "release "+upgradeSums, "release "+upgradeArchive,
		callImage, callStopInbaid, callStopStalwart, "backup --file inbai.json", callDump, callVolume+"ls 0123abcd -A /data", callStart, callWait, callStartInbaid,
		"inbai version", "inbai "+initCall, "GET /healthz", "GET /readyz", "inbai doctor --config "+h.config)
	h.wantPrograms("new inbai", "new inbaid")
	if got := modeOf(t, filepath.Join(h.programs, "inbai")); got != 0o755 {
		t.Errorf("inbai has mode %o", got)
	}

	dir := filepath.Join(h.home, "inbai-backup-20261223-1405-0.1.0")
	if readFile(t, filepath.Join(dir, "bin/inbai")) != "inbai program" || readFile(t, filepath.Join(dir, "bin/inbaid")) != "inbaid program" {
		t.Error("the backup does not hold the old programs")
	}
	env := strings.Join(h.childEnv, "\n")
	if strings.Contains(env, "INBAI_DATABASE_URL") || strings.Contains(env, recoveryPasswordEnv) || !slices.Contains(h.childEnv, "UPGRADE_TEST_KEEP=kept") {
		t.Error("the new programs got the wrong environment")
	}
	if !slices.Equal(h.marked, []string{"init"}) {
		t.Errorf("told %v that upgrade runs it, want only init", h.marked)
	}
	assertInOrder(t, stdout, "This upgrades inbAI 0.1.0 to 0.2.0.", "agents.example.com", "local trial", h.programs+"\n", "Mail pauses", upgradeChangelog,
		"Backed up inbAI 0.1.0 to "+dir+".", "printed by init", "printed by doctor", "Upgraded inbAI 0.1.0 to 0.2.0.\n", "Backup: "+dir+"\n",
		"Roll back with: "+dir+"/bin/inbai restore --full "+dir+" --config "+h.config+"\n")
	assertInOrder(t, stderr, "Downloading https://", "+ sudo systemctl stop inbaid", "+ "+h.programs+"/inbai version", "+ "+h.programs+"/inbai "+initCall)
}

// init leaves a service alone on a local install. The old inbaid must not pass the check.
func TestUpgradeRestartsAServiceThatInitDidNotRestart(t *testing.T) {
	h := newUpgradeHost(t)
	if code, _, stderr := h.upgrade("--yes", "--no-backup"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.wantEvents("release /releases", "release "+upgradeSums, "release "+upgradeArchive,
		"inbai version", "inbai init --config "+h.config, callRestart, "GET /healthz", "GET /readyz", "inbai doctor --config "+h.config)
}

// A unit written by hand can name its config in a way that inbai does not read. The full backup
// stops before it stops the service, and an upgrade with --no-backup still runs.
func TestUpgradeWithAUnitThatNamesNoReadableConfig(t *testing.T) {
	h := newUpgradeHost(t)
	h.unitShows = "Environment="
	if code, _, stderr := h.upgrade("--yes"); code != 1 || !strings.Contains(stderr, "could not find out which config the inbaid service uses") {
		t.Fatalf("with backup: exit %d: %s", code, stderr)
	}
	h.wantPrograms("inbai program", "inbaid program")
	if len(h.backups()) != 0 || !h.active {
		t.Fatalf("backups %v, active %v", h.backups(), h.active)
	}
	if code, _, stderr := h.upgrade("--yes", "--no-backup"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.wantPrograms("new inbai", "new inbaid")
}

func TestUpgradeRefusesABadRelease(t *testing.T) {
	good := tarEntry{name: "inbaid", body: "new inbaid"}
	for title, tc := range map[string]struct {
		want string
		set  func(h *upgradeHost)
	}{
		"wrong checksum": {"expected " + strings.Repeat("a", 64) + ", got ", func(h *upgradeHost) {
			h.files[upgradeSums] = strings.Repeat("a", 64) + "  " + filepath.Base(upgradeArchive) + "\n"
		}},
		"no checksum line": {"checksums.txt has no line for", func(h *upgradeHost) { h.files[upgradeSums] = "\n" }},
		"malformed hash":   {"no valid SHA-256", func(h *upgradeHost) { h.files[upgradeSums] = "abc  " + filepath.Base(upgradeArchive) + "\n" }},
		"one program missing": {"the release has no inbai", func(h *upgradeHost) {
			h.setArchive(releaseArchive(h.t, good))
		}},
		"program is a link": {"not a regular file", func(h *upgradeHost) {
			h.setArchive(releaseArchive(h.t, tarEntry{name: "inbai", kind: tar.TypeSymlink}, good))
		}},
		"program in the parent folder": {"the release has no inbai", func(h *upgradeHost) {
			h.setArchive(releaseArchive(h.t, tarEntry{name: "../inbai", body: "other"}, good))
		}},
		"program in a folder": {"the release has no inbai", func(h *upgradeHost) {
			h.setArchive(releaseArchive(h.t, tarEntry{name: "sub/inbai", body: "other"}, good))
		}},
		"not an archive": {"unpack the release", func(h *upgradeHost) { h.setArchive([]byte("text")) }},
		"large checksums": {"larger than 1 MiB", func(h *upgradeHost) {
			h.files[upgradeSums] = strings.Repeat("\n", maxChecksums+1)
		}},
		"no archive":       {"status 404", func(h *upgradeHost) { delete(h.files, upgradeArchive) }},
		"redirect to http": {"not https", func(h *upgradeHost) { h.files[upgradeArchive] = "redirect " + h.api.URL }},
	} {
		t.Run(title, func(t *testing.T) {
			h := newUpgradeHost(t)
			tc.set(h)
			h.refused(tc.want, "--yes")
			if slices.Contains(h.events, "GET /") {
				t.Error("followed a redirect to http")
			}
		})
	}
}

func TestUpgradeLooksUpTheRelease(t *testing.T) {
	for title, tc := range map[string]struct{ body, want string }{
		"not a version":     {`[{"tag_name": "v0.2.0/../x"}]`, "is not a version"},
		"no release":        {`[]`, "the releases list is empty"},
		"not JSON":          {`<html>`, "read the releases list"},
		"larger than 4 MiB": {strings.Repeat(" ", maxReleaseList+1), "larger than 4 MiB"},
		"older":             {`[{"tag_name": "v0.0.9"}]`, "does not go back"},
	} {
		t.Run(title, func(t *testing.T) {
			h := newUpgradeHost(t)
			h.files["/releases"] = tc.body
			h.refused(tc.want, "--yes")
			h.wantEvents("release /releases")
		})
	}
}

func TestUpgradeToTheInstalledVersionDoesNothing(t *testing.T) {
	for _, args := range [][]string{nil, {"--version", "v0.2.0"}, {"--dry-run"}} {
		h := newUpgradeHost(t)
		version.Version = "0.2.0"
		code, stdout, stderr := h.upgrade(args...)
		if code != 0 || stdout != "inbai 0.2.0 is already installed. Nothing to do.\n" {
			t.Errorf("%v: exit %d stdout %q stderr %q", args, code, stdout, stderr)
		}
		h.unchanged()
		if slices.Contains(h.events, "release "+upgradeArchive) {
			t.Errorf("%v: downloaded the release", args)
		}
	}
}

func TestUpgradeVersionFlag(t *testing.T) {
	h := newUpgradeHost(t)
	h.refused("0.1.0-rc.1 is older than the installed 0.1.0", "--yes", "--version", "0.1.0-rc.1")
	for _, bad := range []string{"latest", "v", "0.2", "0.2.0/../0.1.0", "-1.0.0"} {
		code, _, stderr := h.upgrade("--yes", "--version", bad)
		if code != 2 || !strings.HasSuffix(stderr, "Nothing was changed.\n") {
			t.Errorf("%s: exit %d stderr %q", bad, code, stderr)
		}
	}
	if code, _, _ := h.upgrade("--yes", "0.2.0"); code != 2 {
		t.Errorf("exit %d for an argument", code)
	}
	h.unchanged()
	h.wantEvents()

	// A version that this program cannot compare does not stop the upgrade.
	version.Version = "from-source"
	if code, _, stderr := h.upgrade("--yes", "--version", "v0.2.0"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.wantPrograms("new inbai", "new inbaid")
}

func TestUpgradeRefusesAHostItCannotUpgrade(t *testing.T) {
	setEnv := func(t *testing.T, change func(sh *serviceHost)) {
		sh := serviceEnv
		change(&sh)
		useServiceHost(t, sh)
	}
	// movePrograms puts the programs in another folder of the host.
	movePrograms := func(t *testing.T, h *upgradeHost, dir string) {
		h.programs = filepath.Join(filepath.Dir(h.programs), dir)
		h.write(filepath.Join(h.programs, "inbai"), "inbai program", 0o755)
		h.write(filepath.Join(h.programs, "inbaid"), "inbaid program", 0o755)
	}
	for title, tc := range map[string]struct {
		want string
		set  func(t *testing.T, h *upgradeHost)
	}{
		"windows": {"needs Linux or macOS", func(t *testing.T, _ *upgradeHost) {
			setEnv(t, func(sh *serviceHost) { sh.goos = "windows" })
		}},
		"other architecture": {"there is no release for riscv64", func(*testing.T, *upgradeHost) { upgradeArch = "riscv64" }},
		"no Docker stack": {"works only for the Docker stack of inbai init. Install the new programs with the install script, then run inbai init with the same --url or --no-docker. See docs/guides/install.md#upgrade-with-the-install-script", func(_ *testing.T, h *upgradeHost) {
			h.write(h.config, `{"domain":"agents.example.com","databaseUrl":"postgres://made-up"}`, 0o600)
		}},
		"no config": {"read config", func(t *testing.T, h *upgradeHost) {
			if err := os.Remove(h.config); err != nil {
				t.Fatal(err)
			}
		}},
		"Homebrew on an Intel Mac": {"Run brew upgrade inbai, then inbai init", func(t *testing.T, h *upgradeHost) { movePrograms(t, h, "Cellar/inbai/0.1.0/bin") }},
		"Homebrew":                 {"is from Homebrew", func(t *testing.T, h *upgradeHost) { movePrograms(t, h, "homebrew/bin") }},
		"Homebrew on Linux":        {"is from Homebrew", func(t *testing.T, h *upgradeHost) { movePrograms(t, h, ".linuxbrew/bin") }},
		"program of a backup": {"is a program in a backup folder", func(t *testing.T, h *upgradeHost) {
			movePrograms(t, h, "copy/bin")
			h.write(filepath.Join(filepath.Dir(h.programs), manifestName), "{}", 0o600)
		}},
		"no inbaid in the folder": {"inbai upgrade replaces both programs in one folder. See docs/guides/install.md#upgrade-with-the-install-script", func(t *testing.T, h *upgradeHost) {
			setEnv(t, func(sh *serviceHost) { sh.isFile = func(string) bool { return false } })
		}},
		"inbaid serve in a terminal": {"Stop inbaid serve", func(_ *testing.T, h *upgradeHost) { h.active, h.byHand = false, true }},
		"public or local is unclear": {"cannot tell whether this host is public or local", func(_ *testing.T, h *upgradeHost) { h.setPublicURL(h.config) }},
		"no sudo for the folder": {"cannot write to", func(_ *testing.T, h *upgradeHost) {
			h.active, h.noSudo = false, true
			dirWritable = func(string) bool { return false }
		}},
		"no sudo for the service": {"cannot restart the inbaid service", func(_ *testing.T, h *upgradeHost) { h.noSudo = true }},
	} {
		t.Run(title, func(t *testing.T) {
			h := newUpgradeHost(t)
			tc.set(t, h)
			h.refused(tc.want, "--yes")
			if slices.Contains(h.events, "release "+upgradeArchive) {
				t.Error("downloaded the release")
			}
		})
	}
}

func TestUpgradeDryRunChangesNothing(t *testing.T) {
	h := newUpgradeHost(t)
	h.write(filepath.Join(h.stack, ".env"), "SMTP_BIND=0.0.0.0:25\n", 0o600)
	dirWritable = func(string) bool { return false }
	code, stdout, stderr := h.upgrade("--dry-run")
	if code != 0 || strings.Contains(stdout, "Type yes") {
		t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	assertInOrder(t, stdout, "0.1.0 to 0.2.0", "public host", h.programs+" (with sudo)", "inbai-backup-<time>-0.1.0", "Upgrade lines", upgradeChangelog, "The release was not downloaded")
	h.wantEvents("release /releases")
	h.unchanged()
}

func TestUpgradeAsksFirst(t *testing.T) {
	h := newUpgradeHost(t)
	code, stdout, stderr := h.upgrade()
	if code != 2 || stdout != "" || !strings.Contains(stderr, "Pass --yes") || !strings.HasSuffix(stderr, "Nothing was changed.\n") {
		t.Fatalf("no terminal: exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	confirmTerminal = func() bool { return true }
	for _, answer := range []string{"", "y\n", "no\n"} {
		confirmInput = strings.NewReader(answer)
		if code, stdout, _ := h.upgrade(); code != 1 || !strings.HasSuffix(stdout, "Type yes to continue: \nNothing was changed.\n") {
			t.Errorf("answer %q: exit %d stdout %q", answer, code, stdout)
		}
	}
	h.unchanged()
	if slices.Contains(h.events, "release "+upgradeArchive) {
		t.Error("downloaded the release before the answer")
	}
	confirmInput = strings.NewReader("yes\n")
	if code, _, stderr := h.upgrade(); code != 0 {
		t.Fatalf("answer yes: exit %d: %s", code, stderr)
	}
	h.wantPrograms("new inbai", "new inbaid")
}

func TestUpgradeWithoutABackup(t *testing.T) {
	h := newUpgradeHost(t)
	h.active, h.installed, h.byHand = false, false, true // a local trial that runs
	code, stdout, stderr := h.upgrade("--yes", "--no-backup")
	if code != 0 || len(h.backups()) != 0 {
		t.Fatalf("exit %d, backups %v: %s", code, h.backups(), stderr)
	}
	h.wantCalls()
	h.wantEvents("release /releases", "release "+upgradeSums, "release "+upgradeArchive, "inbai version", "inbai init --config "+h.config)
	assertInOrder(t, stdout, "no backup (--no-backup)", "No backup is made", "stop it and start it again", "inbai doctor", "Upgraded inbAI 0.1.0 to 0.2.0.\n"+noBackupMade+"\n")
	if strings.Contains(stdout, "Roll back with") {
		t.Errorf("stdout: %s", stdout)
	}
}

func TestUpgradeWithAStoppedService(t *testing.T) {
	h := newUpgradeHost(t)
	h.active = false
	code, stdout, stderr := h.upgrade("--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	assertInOrder(t, stdout, "Start it with: "+callStartInbaid, "inbai doctor", "Upgraded inbAI")
	if slices.Contains(h.events, "GET /readyz") || slices.Contains(h.events, "inbai doctor --config "+h.config) || slices.Contains(h.calls, callRestart) {
		t.Errorf("checked a stopped service: %v", h.events)
	}
}

// init starts the service on a public host, also one that was stopped before.
func TestUpgradeChecksAServiceThatInitStarted(t *testing.T) {
	h := newUpgradeHost(t)
	h.active, h.initRestarts = false, true
	if code, _, stderr := h.upgrade("--yes", "--no-backup"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.wantCalls()
	if !slices.Contains(h.events, "GET /readyz") || !slices.Contains(h.events, "inbai doctor --config "+h.config) {
		t.Errorf("events %v", h.events)
	}
}

// A connection to the socket can have started the old inbaid before the programs were replaced.
func TestUpgradeRestartsAnInbaidThatAConnectionStarted(t *testing.T) {
	h := newUpgradeHost(t)
	h.active, h.socket = false, true
	h.onCall = func(call string) {
		h.event(call)
		if call == callStart { // the last step of the backup here
			h.active = true
		}
	}
	if code, _, stderr := h.upgrade("--yes"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !slices.Contains(h.calls, callRestart) || !slices.Contains(h.events, "GET /readyz") {
		t.Errorf("events %v", h.events)
	}
}

func TestUpgradeSaysThatTheServiceWasNotMoved(t *testing.T) {
	h := newUpgradeHost(t)
	h.noMove, h.unitConfig = true, h.config
	code, _, stderr := h.upgrade("--yes", "--no-backup")
	if code != 1 || !strings.Contains(stderr, "systemd does not hold the address of "+h.api.URL) || !strings.Contains(stderr, "Run "+serviceInstallCommand) {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if slices.Contains(h.events, "GET /healthz") {
		t.Errorf("asked an inbaid that systemd does not hold the port for: %v", h.events)
	}
}

func TestUpgradeStopsWhenTheBackupFails(t *testing.T) {
	h := newUpgradeHost(t)
	h.fail["pg_dump"] = errors.New("made-up failure")
	code, _, stderr := h.upgrade("--yes")
	if code != 1 || h.childEnv != nil {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.wantPrograms("inbai program", "inbaid program")
	assertInOrder(t, stderr, "could not back up: could not copy the Stalwart database", "is incomplete", "Stalwart and inbaid are started again.", "The programs were not replaced. inbAI 0.1.0 is still installed.")
	if strings.Contains(stderr, "Roll back with") || strings.Contains(stderr, "Nothing was changed") {
		t.Errorf("stderr: %s", stderr)
	}
}

// The backup is complete here, and the upgrade still stops before it replaces a program.
func TestUpgradeStopsWhenStalwartDoesNotAnswerAfterTheBackup(t *testing.T) {
	h := newUpgradeHost(t)
	h.fail[callWait] = context.DeadlineExceeded
	code, _, stderr := h.upgrade("--yes")
	if code != 1 || h.childEnv != nil {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.wantPrograms("inbai program", "inbaid program")
	assertInOrder(t, stderr, "could not back up: the backup in ", "is complete.", "Stalwart and inbaid are started again.", "did not answer within", "The programs were not replaced. inbAI 0.1.0 is still installed.")
}

func TestUpgradeAfterARunInTheSameMinute(t *testing.T) {
	t.Run("backup that did not finish", func(t *testing.T) {
		h := newUpgradeHost(t)
		h.fail["pg_dump"] = errors.New("made-up failure")
		if code, _, stderr := h.upgrade("--yes"); code != 1 {
			t.Fatalf("exit %d: %s", code, stderr)
		}
		delete(h.fail, "pg_dump")
		code, _, stderr := h.upgrade("--yes")
		if code != 1 || h.childEnv != nil {
			t.Fatalf("exit %d: %s", code, stderr)
		}
		dir := h.backups()[0]
		assertInOrder(t, stderr, "could not back up: "+dir+" is left from a run in this same minute and is not a complete backup. Delete that folder, or run inbai upgrade again in a minute\nThis run changed nothing.\n")
		if strings.Contains(stderr, "--dir") || strings.Contains(stderr, "Roll back with") || strings.Contains(stderr, "were not replaced") {
			t.Errorf("stderr: %s", stderr)
		}
		h.wantPrograms("inbai program", "inbaid program")
	})
	t.Run("complete backup", func(t *testing.T) {
		h := newUpgradeHost(t)
		h.childErr["version"] = errors.New("exec format error")
		if code, _, stderr := h.upgrade("--yes"); code != 1 {
			t.Fatalf("exit %d: %s", code, stderr)
		}
		delete(h.childErr, "version")
		calls := len(h.calls)
		code, _, stderr := h.upgrade("--yes")
		// The second run stops nothing: it only asks Docker for the image of the stack.
		if code != 1 || !slices.Equal(h.calls[calls:], []string{"docker compose -f compose.yaml images -q postgres"}) {
			t.Fatalf("exit %d, commands %v: %s", code, h.calls[calls:], stderr)
		}
		dir := h.backups()[0]
		assertInOrder(t, stderr, "could not back up: "+dir+" already holds a full backup from a run in this same minute. Run inbai upgrade again in a minute. To go back to that backup instead: "+dir+"/bin/inbai restore --full "+dir+" --config "+h.config+"\nThis run changed nothing.\n")
		if strings.Contains(stderr, "--dir") || strings.Contains(stderr, "were not replaced") || len(h.backups()) != 1 {
			t.Errorf("backups %v, stderr: %s", h.backups(), stderr)
		}
	})
}

func TestUpgradeUsesSudoForTheProgramFolder(t *testing.T) {
	h := newUpgradeHost(t)
	dirWritable = func(string) bool { return false }
	code, _, stderr := h.upgrade("--yes", "--no-backup")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for i, name := range []string{"inbaid", "inbai"} {
		fields := strings.Fields(h.calls[i])
		if len(fields) != 6 || !slices.Equal(fields[:4], []string{"sudo", "install", "-m", "0755"}) || filepath.Base(fields[4]) != name || fields[5] != filepath.Join(h.programs, name) {
			t.Errorf("command %q", h.calls[i])
		}
	}
	h.wantPrograms("new inbai", "new inbaid")
}

func TestUpgradeSaysWhichProgramIsNew(t *testing.T) {
	h := newUpgradeHost(t)
	dirWritable = func(string) bool { return false }
	h.onCall = func(call string) {
		h.event(call)
		if strings.HasSuffix(call, h.programs+"/inbai") {
			h.fail["install"] = errors.New("made-up failure")
		}
	}
	code, _, stderr := h.upgrade("--yes")
	if code != 1 || h.childEnv != nil {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.wantPrograms("inbai program", "new inbaid")
	assertInOrder(t, stderr, "could not replace the programs", "inbaid is version 0.2.0 and inbai is still version 0.1.0. The inbai there may be incomplete.", "Backup: ", "Roll back with: ")
}

func TestUpgradeStopsAfterTheReplacement(t *testing.T) {
	for title, tc := range map[string]struct {
		set  func(h *upgradeHost)
		want []string
		last string
	}{
		"wrong program": {func(h *upgradeHost) { h.newVersion = "inbai 0.1.9" },
			[]string{"could not check the new inbai", `"inbai 0.1.9"`, "inbai init did not run"}, "inbai version"},
		"program does not run": {func(h *upgradeHost) { h.childErr["version"] = errors.New("exec format error") },
			[]string{"could not check the new inbai: exec format error"}, "inbai version"},
		"init": {func(h *upgradeHost) { h.childErr["init"] = childExitError(3) },
			[]string{"could not run inbai init: it stopped with exit code 3", "are version 0.2.0. Fix the cause and run inbai init again."}, "inbai init"},
		"restart": {func(h *upgradeHost) { h.fail["restart"] = errors.New("made-up failure") },
			[]string{"could not restart inbaid", "inbai init is done"}, callRestart},
		"health": {func(h *upgradeHost) { h.downPath = "/healthz" },
			[]string{"could not check inbaid", "/healthz did not answer 200", serviceLogCommand, "inbai init is done"}, "GET /healthz"},
		"ready": {func(h *upgradeHost) { h.downPath = "/readyz" },
			[]string{"could not check inbaid", "/readyz did not answer 200", serviceLogCommand}, "GET /readyz"},
	} {
		t.Run(title, func(t *testing.T) {
			h := newUpgradeHost(t)
			tc.set(h)
			code, stdout, stderr := h.upgrade("--yes")
			if code != 1 || strings.Contains(stdout, "Upgraded inbAI") {
				t.Fatalf("exit %d stdout %q", code, stdout)
			}
			dir := h.backups()[0]
			assertInOrder(t, stderr, append(tc.want, "Backup: "+dir+"\n", "Roll back with: "+dir+"/bin/inbai restore --full "+dir)...)
			h.mu.Lock()
			defer h.mu.Unlock()
			if last := h.events[len(h.events)-1]; !strings.HasPrefix(last, tc.last) {
				t.Errorf("the last step is %q, want %q", last, tc.last)
			}
			// The upgrade never rolls back by itself.
			h.wantPrograms("new inbai", "new inbaid")
		})
	}
}

func TestUpgradeDoctorResultIsInformation(t *testing.T) {
	for want, err := range map[string]error{
		"inbai doctor has open points":                childExitError(1),
		"inbai doctor did not run: made-up failure\n": errors.New("made-up failure"),
	} {
		h := newUpgradeHost(t)
		h.childErr["doctor"] = err
		code, stdout, stderr := h.upgrade("--yes")
		if code != 0 || !strings.Contains(stdout+stderr, want) || !strings.Contains(stdout, "Upgraded inbAI") {
			t.Errorf("exit %d stdout %q stderr %q, want %q", code, stdout, stderr, want)
		}
	}
}

func TestUpgradeStopsOnCtrlC(t *testing.T) {
	for title, tc := range map[string]struct {
		during string
		want   []string
	}{
		"backup": {callDump, []string{"could not back up: interrupted by SIGINT", "Stalwart and inbaid are started again.", "The programs were not replaced."}},
		"init":   {"inbai init", []string{"could not run inbai init: interrupted by SIGINT", "are version 0.2.0", "Roll back with: "}},
	} {
		t.Run(title, func(t *testing.T) {
			h := newUpgradeHost(t)
			interrupt := func(ctx context.Context) {
				if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
					t.Fatal(err)
				}
				<-ctx.Done()
			}
			docker, child := runDocker, upgradeExec
			runDocker = func(ctx context.Context, dir string, stdin io.Reader, stdout io.Writer, args ...string) error {
				if "docker "+strings.Join(args, " ") == tc.during {
					interrupt(ctx)
				}
				return docker(ctx, dir, stdin, stdout, args...)
			}
			upgradeExec = func(ctx context.Context, env []string, stdout, stderr io.Writer, name string, args ...string) error {
				if "inbai "+args[0] == tc.during {
					interrupt(ctx)
					return childExitError(130)
				}
				return child(ctx, env, stdout, stderr, name, args...)
			}
			code, _, stderr := h.upgrade("--yes")
			if code != 130 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			assertInOrder(t, stderr, tc.want...)
		})
	}
}
