// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/version"
)

const (
	fullPGWord = "made-up-pg-word"
	fullDSN    = "postgres://stalwart:" + fullPGWord + "@db-host.internal:5433/inbai?sslmode=disable"
	fullUID    = 1000
	// The trailing slash is there to be trimmed.
	fullStalwart = "https://stalwart.invalid:8443/"
)

// fullHost is a host with a Docker-mode install in temporary folders. Every command the code
// runs is recorded in calls, in order, and none runs for real.
type fullHost struct {
	t        *testing.T
	home     string
	config   string
	stack    string
	programs string
	api      *httptest.Server

	calls []string
	fail  map[string]error // a substring of a call -> its error
	// onCall runs before the result of a call is decided.
	onCall func(call string)

	active      bool   // systemd runs inbaid
	installed   bool   // the unit file is there
	byHand      bool   // inbaid serve runs in a terminal
	socket      bool   // systemd holds the port, and the socket unit is there
	unitConfig  string // the config path of the service, when it is another name
	unitShows   string // the Environment= values of the service, when they name no config
	noSudo      bool
	crashing    bool // inbaid does not answer after a start
	volumeFiles string
	dump        string
	loaded      string // what psql read
	initArgs    []string
}

func newFullHost(t *testing.T) *fullHost {
	t.Helper()
	// The real path, because the code resolves links in the path of the programs.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &fullHost{
		t: t, home: filepath.Join(root, "home"), programs: filepath.Join(root, "programs"),
		active: true, installed: true, dump: "CREATE TABLE mail ();\n", fail: map[string]error{},
	}
	h.config = filepath.Join(h.home, ".config", "inbai", "config.json")
	h.stack = filepath.Join(h.home, ".config", "inbai", "stack")
	h.api = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !h.byHand && (!h.active || h.crashing) {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	t.Cleanup(h.api.Close)
	h.writeConfig(h.config, "live")
	h.write(filepath.Join(h.stack, "compose.yaml"), "services: {}\n", 0o644)
	h.write(filepath.Join(h.stack, ".env"), "COMPOSE_PROJECT_NAME=mailbox\nPG_PASSWORD="+fullPGWord+"\nSMTP_BIND=127.0.0.1:2525\n", 0o644)
	h.write(filepath.Join(h.stack, "initdb", "01-inbai.sql"), "CREATE DATABASE inbai;\n", 0o644)
	h.write(filepath.Join(h.programs, "inbai"), "inbai program", 0o755)
	h.write(filepath.Join(h.programs, "inbaid"), "inbaid program", 0o755)

	sh := fakeServiceHostValue("linux", nil)
	sh.euid = func() int { return fullUID }
	sh.executable = func() (string, error) { return filepath.Join(h.programs, "inbai"), nil }
	sh.isFile = func(p string) bool {
		if p == serviceUnitPath || p == socketUnitPath {
			return h.installed && (h.socket || p == serviceUnitPath)
		}
		info, err := os.Stat(p)
		return err == nil && info.Mode().IsRegular()
	}
	sh.lookPath = func(name string) (string, error) {
		if name == "sudo" && !h.noSudo {
			return "/usr/bin/sudo", nil
		}
		return "", errors.New("not found")
	}
	sh.run = h.runHost
	useServiceHost(t, sh)

	origCompose, origDocker, origSnapshot, origNow, origHome := runCompose, runDocker, fullSnapshot, fullNow, userHomeDir
	origOwner, origInit, origTerminal, origWritable, origInput := fileOwner, restoreInit, confirmTerminal, dirWritable, confirmInput
	origWait := waitForURL
	t.Cleanup(func() {
		runCompose, runDocker, fullSnapshot, fullNow, userHomeDir = origCompose, origDocker, origSnapshot, origNow, origHome
		fileOwner, restoreInit, confirmTerminal, dirWritable, confirmInput = origOwner, origInit, origTerminal, origWritable, origInput
		waitForURL = origWait
	})
	waitForURL = func(ctx context.Context, rawURL string, insecure bool) error {
		if left, ok := ctx.Deadline(); !ok || time.Until(left) > time.Minute {
			t.Errorf("the wait for Stalwart has the deadline %v %v", left, ok)
		}
		if !insecure {
			t.Errorf("the wait for %s checks the certificate", rawURL)
		}
		return h.record(ctx, "wait "+rawURL)
	}
	runCompose = func(ctx context.Context, dir string, _ []string, _ io.Writer, args ...string) ([]byte, error) {
		h.inStack(dir)
		return []byte("compose says PG_PASSWORD=" + fullPGWord), h.record(ctx, "docker compose "+strings.Join(args, " "))
	}
	runDocker = h.runDocker
	fullSnapshot = func(name, file, configPath string, _ bool, stdout, stderr io.Writer, getenv func(string) string) int {
		if configPath != h.config || getenv("INBAI_DATABASE_URL") != "" {
			t.Errorf("%s for config %s with INBAI_DATABASE_URL %q", name, configPath, getenv("INBAI_DATABASE_URL"))
		}
		if err := h.record(context.Background(), name+" --file "+filepath.Base(file)); err != nil {
			writef(stderr, "%s: %s\n", name, err)
			return 1
		}
		if name == "backup" {
			h.write(file, "{}", 0o600)
		}
		writef(stdout, "printed by --file\n")
		return 0
	}
	fullNow = func() time.Time { return time.Date(2026, 12, 23, 14, 5, 0, 0, time.UTC) }
	userHomeDir = func() (string, error) { return h.home, nil }
	fileOwner = func(os.FileInfo) (int, bool) { return fullUID, true }
	restoreInit = func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
		h.initArgs = args
		if getenv(recoveryPasswordEnv) != "" {
			t.Error("init got the recovery password, which switches it to external mode")
		}
		writef(stdout, "connect code MADE-UP-CODE\n")
		if err := h.record(context.Background(), "init"); err != nil {
			writef(stderr, "init: %s\n", err)
			return 1
		}
		return 0
	}
	confirmTerminal = func() bool { return false }
	return h
}

func (h *fullHost) write(path, text string, mode os.FileMode) {
	h.t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), mode), os.Chmod(path, mode)); err != nil {
		h.t.Fatal(err)
	}
}

// writeConfig writes a Docker-mode config. hostname tells two of them apart.
func (h *fullHost) writeConfig(path, hostname string) {
	h.t.Helper()
	writeStored(h.t, path, storedConfig{OperatorPassword: "made-up-operator-word", File: config.File{
		Domain: "agents.example.com", Hostname: hostname, APIURL: h.api.URL, StackDir: h.stack,
		StalwartURL: fullStalwart, DatabaseURL: fullDSN, APIKey: "made-up-api-key", OperatorToken: "made-up-operator-token",
	}})
}

// setPublicURL adds a publicUrl to the config file at path, and writes the Caddyfile that
// init --public writes for it.
func (h *fullHost) setPublicURL(path string) {
	h.t.Helper()
	var cfg map[string]any
	if err := json.Unmarshal([]byte(readFile(h.t, path)), &cfg); err != nil {
		h.t.Fatal(err)
	}
	cfg["publicUrl"] = "https://api.agents.example.com"
	raw, err := json.Marshal(cfg)
	if err != nil {
		h.t.Fatal(err)
	}
	h.write(path, string(raw), 0o600)
	h.write(filepath.Join(h.stack, "Caddyfile"), "api.agents.example.com {\n\treverse_proxy inbaid:8080\n}\n", 0o644)
}

func (h *fullHost) inStack(dir string) {
	if dir != h.stack {
		h.t.Errorf("docker ran in %s, not in the stack folder", dir)
	}
}

func (h *fullHost) record(ctx context.Context, call string) error {
	h.calls = append(h.calls, call)
	if h.onCall != nil {
		h.onCall(call)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for part, err := range h.fail {
		if strings.Contains(call, part) {
			return err
		}
	}
	return nil
}

func (h *fullHost) runHost(ctx context.Context, out io.Writer, name string, args ...string) error {
	call := strings.Join(append([]string{name}, args...), " ")
	switch call {
	case showConfig:
		if h.unitShows != "" {
			writef(out, "%s\n", h.unitShows)
		} else {
			writef(out, "Environment=INBAI_CONFIG=%s\nEnvironmentFiles=\nExecStart={ path=/usr/local/bin/inbaid ; argv[]=/usr/local/bin/inbaid serve --config ${INBAI_CONFIG} ; ignore_errors=no }\n", cmp.Or(h.unitConfig, h.config))
		}
		return h.fail[call]
	case "systemctl show --property=ActiveState,Listen inbaid.socket":
		if h.socket {
			writef(out, "Listen=%s (Stream)\nActiveState=active\n", strings.TrimPrefix(h.api.URL, "http://"))
		}
		return nil
	}
	if strings.Contains(call, "is-active") {
		if !h.active {
			return errors.New("exit status 3")
		}
		return nil
	}
	if err := h.record(ctx, call); err != nil {
		return err
	}
	switch {
	case strings.HasSuffix(call, "systemctl stop inbaid"):
		h.active = false
	case strings.HasSuffix(call, "systemctl start inbaid"), strings.HasSuffix(call, "systemctl restart inbaid"):
		h.active = true
	case strings.Contains(call, "install -m 0755 "):
		h.write(args[len(args)-1], readFile(h.t, args[len(args)-2]), 0o755)
	}
	return nil
}

func (h *fullHost) runDocker(ctx context.Context, dir string, stdin io.Reader, stdout io.Writer, args ...string) error {
	h.inStack(dir)
	call := "docker " + strings.Join(args, " ")
	if err := h.record(ctx, call); err != nil {
		return err
	}
	switch {
	case strings.Contains(call, "images -q"):
		_, _ = io.WriteString(stdout, "0123abcd\n")
	case strings.Contains(call, "pg_dump"):
		_, _ = io.WriteString(stdout, h.dump)
	case strings.Contains(call, "--entrypoint ls"):
		_, _ = io.WriteString(stdout, h.volumeFiles)
	case strings.Contains(call, "--entrypoint tar"):
		_, _ = io.WriteString(stdout, "tar bytes")
	case strings.Contains(call, "psql"):
		raw, err := io.ReadAll(stdin)
		h.loaded = string(raw)
		return err
	}
	return nil
}

// run runs one command line and checks that it printed no secret.
func (h *fullHost) run(args ...string) (int, string, string) {
	h.t.Helper()
	var stdout, stderr bytes.Buffer
	env := map[string]string{"INBAI_DATABASE_URL": "postgres://elsewhere", recoveryPasswordEnv: "made-up-recovery-word"}
	code := run(args, &stdout, &stderr, func(key string) string { return env[key] })
	printed := stdout.String() + stderr.String()
	for _, secret := range []string{fullPGWord, "db-host.internal", "elsewhere", "made-up-recovery-word", "MADE-UP-CODE", "made-up-api-key", "made-up-operator"} {
		if strings.Contains(printed, secret) {
			h.t.Errorf("printed %q:\n%s", secret, printed)
		}
	}
	if _, err := os.Stat(h.config); err == nil {
		assertNoSecrets(h.t, h.config, printed)
	}
	return code, stdout.String(), stderr.String()
}

func (h *fullHost) backup(args ...string) (int, string, string) {
	h.t.Helper()
	return h.run(append([]string{"backup", "--full", "--config", h.config}, args...)...)
}

func (h *fullHost) wantCalls(want ...string) {
	h.t.Helper()
	if !slices.Equal(h.calls, want) {
		h.t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(h.calls, "\n"), strings.Join(want, "\n"))
	}
}

// untouched fails when a refused command stopped, started or wrote something.
func (h *fullHost) untouched() {
	h.t.Helper()
	for _, call := range h.calls {
		if !strings.Contains(call, "images -q") && !strings.Contains(call, " ps -q") {
			h.t.Errorf("ran %q", call)
		}
	}
}

const (
	callImage        = "docker compose -f compose.yaml images -q postgres"
	callStopInbaid   = "sudo systemctl stop inbaid"
	callStartInbaid  = "sudo systemctl start inbaid"
	callRestart      = "sudo systemctl restart inbaid"
	callStopStalwart = "docker compose -f compose.yaml stop stalwart"
	callStart        = "docker compose -f compose.yaml start stalwart"
	callWait         = "wait " + fullStalwart + "jmap/"
	callDump         = "docker compose -f compose.yaml exec -T postgres pg_dump -U stalwart -d stalwart"
	callVolume       = "docker run --rm --pull never --network none -v mailbox_stalwart:/data:ro --entrypoint "
)

func TestFullBackupCopiesEverythingInOrder(t *testing.T) {
	h := newFullHost(t)
	setUmask(t, 0o077)
	code, stdout, stderr := h.backup()
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.wantCalls(callImage, callStopInbaid, callStopStalwart, "backup --file inbai.json", callDump, callVolume+"ls 0123abcd -A /data", callStart, callWait, callStartInbaid)

	dir := filepath.Join(h.home, "inbai-backup-20261223-1405-"+version.Version)
	for name, mode := range map[string]os.FileMode{
		".": 0o700, "inbai.json": 0o600, "stalwart.sql": 0o600, "config.json": 0o600, "backup.json": 0o600,
		"stack/.env": 0o600, "stack/compose.yaml": 0o644, "stack/initdb": 0o755, "bin/inbai": 0o755, "bin/inbaid": 0o755,
	} {
		if got := modeOf(t, filepath.Join(dir, name)); got != mode {
			t.Errorf("%s has mode %o, want %o", name, got, mode)
		}
	}
	for name, want := range map[string]string{
		"version.txt": "inbai " + version.Version + "\n", "stalwart.sql": h.dump, "bin/inbai": "inbai program", "bin/inbaid": "inbaid program",
		"config.json": readFile(t, h.config), "stack/initdb/01-inbai.sql": "CREATE DATABASE inbai;\n",
	} {
		if got := readFile(t, filepath.Join(dir, name)); got != want {
			t.Errorf("%s holds %q, want %q", name, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, volumeArchiveName)); !os.IsNotExist(err) {
		t.Errorf("an empty volume was archived: %v", err)
	}
	var m backupManifest
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, manifestName))), &m); err != nil {
		t.Fatal(err)
	}
	if want := (backupManifest{Version: version.Version, CreatedAt: fullNow(), ProgramDir: h.programs, ConfigPath: h.config, ServiceActive: true}); m != want {
		t.Errorf("manifest %+v, want %+v", m, want)
	}
	assertNoSecrets(t, h.config, readFile(t, filepath.Join(dir, manifestName)))
	assertInOrder(t, stdout, "Backed up inbAI "+version.Version+" to "+dir, "Mail was paused", "Copy the folder off the server", dir+"/bin/inbai restore --full "+dir)
}

// A package manager puts links to the programs on PATH. The backup records the folder of the
// real files, so a restore never replaces a link.
func TestFullBackupFollowsLinksToThePrograms(t *testing.T) {
	h := newFullHost(t)
	links := filepath.Join(filepath.Dir(h.programs), "links")
	if err := os.Mkdir(links, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"inbai", "inbaid"} {
		if err := os.Symlink(filepath.Join(h.programs, name), filepath.Join(links, name)); err != nil {
			t.Fatal(err)
		}
	}
	sh := serviceEnv
	sh.executable = func() (string, error) { return filepath.Join(links, "inbai"), nil }
	useServiceHost(t, sh)
	dir := filepath.Join(t.TempDir(), "copy")
	if code, _, stderr := h.backup("--dir", dir); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var m backupManifest
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, manifestName))), &m); err != nil {
		t.Fatal(err)
	}
	if m.ProgramDir != h.programs {
		t.Errorf("program folder %s, want %s", m.ProgramDir, h.programs)
	}
	if got := readFile(t, filepath.Join(dir, "bin", "inbaid")); got != "inbaid program" || modeOf(t, filepath.Join(dir, "bin", "inbaid")) != 0o755 {
		t.Errorf("bin/inbaid holds %q", got)
	}
}

func TestFullBackupJSON(t *testing.T) {
	h := newFullHost(t)
	dir := filepath.Join(t.TempDir(), "copy")
	code, stdout, stderr := h.backup("--dir", dir, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	got := decodePayload(t, bytes.NewBufferString(stdout))
	if got["dir"] != dir || got["version"] != version.Version || got["serviceRestarted"] != true {
		t.Fatalf("json %v", got)
	}
}

func TestFullBackupArchivesAVolumeWithFiles(t *testing.T) {
	h := newFullHost(t)
	h.volumeFiles = "blobs\n"
	dir := filepath.Join(t.TempDir(), "copy")
	code, stdout, stderr := h.backup("--dir", dir)
	if code != 0 || !slices.Contains(h.calls, callVolume+"tar 0123abcd -czf - -C /data .") {
		t.Fatalf("exit %d: %s\n%v", code, stderr, h.calls)
	}
	archive := filepath.Join(dir, volumeArchiveName)
	if readFile(t, archive) != "tar bytes" || modeOf(t, archive) != 0o600 {
		t.Error("the archive has the wrong content or mode")
	}
	if !strings.Contains(stdout, "inbai restore does not put them back") {
		t.Errorf("stdout: %s", stdout)
	}
}

func TestFullBackupStartsTheServicesAgainAfterAFailure(t *testing.T) {
	for part, step := range map[string]string{
		"stop stalwart":   "could not stop Stalwart",
		"backup --file":   "could not copy the inbAI database",
		"pg_dump":         "could not copy the Stalwart database",
		"--entrypoint ls": "could not check the Stalwart volume",
	} {
		t.Run(step, func(t *testing.T) {
			h := newFullHost(t)
			h.fail[part] = errors.New("made-up failure for " + fullDSN)
			if part == "backup --file" {
				h.fail[part] = errors.New("made-up failure") // the --file code redacts its own errors
			}
			dir := filepath.Join(t.TempDir(), "copy")
			code, stdout, stderr := h.backup("--dir", dir)
			if code != 1 || stdout != "" {
				t.Fatalf("exit %d stdout %q", code, stdout)
			}
			if got := h.calls[len(h.calls)-3:]; !slices.Equal(got, []string{callStart, callWait, callStartInbaid}) {
				t.Errorf("last commands %v", got)
			}
			assertInOrder(t, stderr, step, "made-up failure", dir+" is incomplete", "Stalwart and inbaid are started again.")
			if _, err := os.Stat(filepath.Join(dir, manifestName)); !os.IsNotExist(err) {
				t.Errorf("an incomplete folder has backup.json: %v", err)
			}
		})
	}
}

func TestFullBackupRefusesAnEmptyDump(t *testing.T) {
	h := newFullHost(t)
	h.dump = ""
	code, _, stderr := h.backup()
	if code != 1 || !strings.Contains(stderr, "could not copy the Stalwart database: stalwart.sql is empty") || !h.active {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}

func TestFullBackupInterrupted(t *testing.T) {
	h := newFullHost(t)
	h.onCall = func(call string) {
		if strings.Contains(call, "pg_dump") {
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			time.Sleep(100 * time.Millisecond) // until the handler has cancelled the context
		}
	}
	code, _, stderr := h.backup()
	if code != 143 || !strings.Contains(stderr, "could not copy the Stalwart database: interrupted by SIGTERM") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if got := h.calls[len(h.calls)-3:]; !slices.Equal(got, []string{callStart, callWait, callStartInbaid}) {
		t.Errorf("last commands %v", got)
	}
}

func TestFullBackupSaysHowToStartByHand(t *testing.T) {
	h := newFullHost(t)
	h.fail["start inbaid"] = errors.New("exit status 1")
	code, _, stderr := h.backup()
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	assertInOrder(t, stderr, "is complete, but not everything runs again", "Stalwart is started again", "inbaid is stopped", "Start it by hand: "+callStartInbaid)
}

// The wait for Stalwart has its own time, so systemctl start has all of restartBudget after it.
func TestFullBackupWaitDoesNotUseTheTimeOfInbaid(t *testing.T) {
	h := newFullHost(t)
	var waited, deadline time.Time
	h.onCall = func(call string) {
		if call == callWait {
			waited = time.Now()
		}
	}
	sh := serviceEnv
	sh.run = func(ctx context.Context, out io.Writer, name string, args ...string) error {
		if strings.Join(append([]string{name}, args...), " ") == callStartInbaid {
			deadline, _ = ctx.Deadline()
		}
		return h.runHost(ctx, out, name, args...)
	}
	useServiceHost(t, sh)
	code, _, stderr := h.backup()
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	assertInOrder(t, stderr, "Waiting for Stalwart to answer...", "+ sudo systemctl start inbaid")
	if waited.IsZero() || deadline.Sub(waited) < restartBudget {
		t.Errorf("systemctl start inbaid had %v after the wait began", deadline.Sub(waited))
	}
}

// inbaid starts also when Stalwart does not answer in time, and the error says what is true.
func TestFullBackupWhenStalwartDoesNotAnswer(t *testing.T) {
	const slow = "Stalwart was started, but it did not answer within 1m0s: context deadline exceeded"
	for _, copyFails := range []bool{false, true} {
		h := newFullHost(t)
		h.fail[callWait] = context.DeadlineExceeded
		if copyFails {
			h.fail["pg_dump"] = errors.New("made-up failure")
		}
		dir := filepath.Join(t.TempDir(), "copy")
		code, stdout, stderr := h.backup("--dir", dir)
		if code != 1 || stdout != "" || !h.active {
			t.Fatalf("exit %d, active %v, stdout %q: %s", code, h.active, stdout, stderr)
		}
		first := "backup: the backup in " + dir + " is complete.\n"
		if copyFails {
			first = dir + " is incomplete"
			if strings.Contains(stderr, "is complete") {
				t.Errorf("an incomplete folder is called complete: %s", stderr)
			}
		}
		assertInOrder(t, stderr, first, "Stalwart and inbaid are started again.", slow, "In "+h.stack+", run: docker compose logs stalwart")
		if strings.Contains(stderr, "not everything runs") {
			t.Errorf("stderr: %s", stderr)
		}
		if reason, err := config.CheckLock(h.config); err != nil || reason != "" {
			t.Errorf("a note is left: %q %v", reason, err)
		}
	}

	// Without inbaid, not everything runs again.
	h := newFullHost(t)
	h.fail[callWait] = context.DeadlineExceeded
	h.fail["start inbaid"] = errors.New("exit status 1")
	code, _, stderr := h.backup()
	if code != 1 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	assertInOrder(t, stderr, "is complete, but not everything runs again", "Stalwart is started again.", slow, "inbaid is stopped")
}

// A config without a stalwartUrl has no address to wait for.
func TestFullBackupWithoutAStalwartURL(t *testing.T) {
	h := newFullHost(t)
	writeStored(t, h.config, storedConfig{File: config.File{Domain: "agents.example.com", APIURL: h.api.URL, StackDir: h.stack, DatabaseURL: fullDSN}})
	if code, _, stderr := h.backup(); code != 0 || strings.Contains(stderr, "Waiting for Stalwart") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if got := h.calls[len(h.calls)-2:]; !slices.Equal(got, []string{callStart, callStartInbaid}) {
		t.Errorf("last commands %v", got)
	}
}

// inbaid needs Stalwart, so it stays stopped until Stalwart runs, and the
// error gives both commands in the right order.
func TestFullBackupLeavesInbaidStoppedWithoutStalwart(t *testing.T) {
	h := newFullHost(t)
	h.fail["start stalwart"] = errors.New("exit status 1")
	code, _, stderr := h.backup()
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if slices.Contains(h.calls, callWait) {
		t.Errorf("waited for a Stalwart that did not start: %v", h.calls)
	}
	if slices.Contains(h.calls, callStartInbaid) || h.active {
		t.Errorf("inbaid was started without Stalwart: %v", h.calls)
	}
	assertInOrder(t, stderr, "is complete, but not everything runs again", "Stalwart is stopped: ", "stop that program first",
		"In "+h.stack+", run: docker compose start stalwart", "inbaid is stopped too", "it stays stopped", "start inbaid again with: "+serviceInstallCommand)
	if reason, err := config.CheckLock(h.config); err != nil || reason != stalwartNote {
		t.Errorf("inbaid does not stay stopped: %q %v", reason, err)
	}
	if strings.Contains(stderr, "started again") {
		t.Errorf("the error says that something runs again: %s", stderr)
	}
}

// A connection to the socket can start inbaid at any time, so inbaid finds the lock taken
// from the stop until Stalwart runs again. The socket itself is never stopped.
func TestFullBackupHoldsTheLockWhileInbaidIsStopped(t *testing.T) {
	for _, active := range []bool{true, false} {
		h := newFullHost(t)
		h.socket, h.active = true, active
		if err := os.WriteFile(h.config+".lock", []byte(stalwartNote+"\n"), 0o600); err != nil { // of an earlier backup
			t.Fatal(err)
		}
		h.onCall = func(call string) {
			held := strings.Contains(call, "systemctl stop") || strings.Contains(call, "stalwart") || strings.Contains(call, "--file")
			if reason, err := config.CheckLock(h.config); held && !strings.Contains(reason, "is at work") {
				t.Errorf("active %v, %s: reason %q, error %v", active, call, reason, err)
			}
			if strings.Contains(call, "mask") || strings.Contains(call, "inbaid.socket") {
				t.Errorf("ran %q", call)
			}
		}
		if code, _, stderr := h.backup(); code != 0 {
			t.Fatalf("exit %d: %s", code, stderr)
		}
		if !slices.Contains(h.calls, callStopInbaid) || !slices.Contains(h.calls, callWait) || slices.Contains(h.calls, callStartInbaid) != active {
			t.Errorf("active %v: ran %v", active, h.calls)
		}
		if reason, err := config.CheckLock(h.config); err != nil || reason != "" {
			t.Errorf("after the backup: %q %v", reason, err)
		}
	}
}

func TestFullBackupRefusesWhileAnotherCommandHoldsTheLock(t *testing.T) {
	h := newFullHost(t)
	// The service has another name for the same config file, and waits for the lock there.
	h.unitConfig = filepath.Join(t.TempDir(), "config.json")
	if err := os.Symlink(h.config, h.unitConfig); err != nil {
		t.Fatal(err)
	}
	lock, err := config.TakeLock(h.unitConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	code, _, stderr := h.backup()
	if code != 1 || !strings.Contains(stderr, "another inbai command is at work on this install (it holds "+h.unitConfig+".lock)") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.untouched()
}

// inbaid waits for the lock beside the config of the service. A lock at another place would not
// keep it from starting in the middle of the backup.
func TestFullBackupNeedsToKnowTheConfigOfTheService(t *testing.T) {
	h := newFullHost(t)
	h.fail = map[string]error{showConfig: errors.New("exit status 1")}
	if code, _, stderr := h.backup(); code != 1 || !strings.Contains(stderr, "could not find out which config the inbaid service uses") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.untouched()

	h = newFullHost(t)
	h.unitConfig = filepath.Join(h.config, "config.json") // a path that no user can look at
	if code, _, stderr := h.backup(); code != 1 || !strings.Contains(stderr, "the inbaid service uses "+h.unitConfig+", and this user cannot look at it") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.untouched()

	h = newFullHost(t)
	h.unitConfig = filepath.Join(t.TempDir(), "config.json") // nothing is there
	if code, _, stderr := h.backup(); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}

// When a drop-in overrides ExecStart with --config, the service waits on the lock beside that path,
// not beside Environment=INBAI_CONFIG= or the command's own --config.
func TestFullBackupLocksTheConfigThatExecStartNames(t *testing.T) {
	h := newFullHost(t)
	serviceCfg := filepath.Join(t.TempDir(), "service-config.json")
	if err := os.Symlink(h.config, serviceCfg); err != nil {
		t.Fatal(err)
	}
	h.unitShows = "Environment=INBAI_CONFIG=" + h.config + "\nEnvironmentFiles=\n" +
		"ExecStart={ path=/usr/local/bin/inbaid ; argv[]=/usr/local/bin/inbaid serve --config " + serviceCfg + " ; ignore_errors=no }"
	checked := false
	h.onCall = func(call string) {
		if !strings.Contains(call, "systemctl stop") {
			return
		}
		checked = true
		if reason, err := config.CheckLock(serviceCfg); err != nil || !strings.Contains(reason, "is at work") {
			t.Errorf("service lock: %q %v", reason, err)
		}
		if _, err := os.Stat(config.LockPath(h.config)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("locked the command's own config path too: %v", err)
		}
	}
	if code, _, stderr := h.backup(); code != 0 || !checked {
		t.Fatalf("exit %d, checked %v: %s", code, checked, stderr)
	}
}

// A unit written by hand can name its config in a way that inbai cannot read, such as through
// EnvironmentFile= or by leaving inbaid to its default path. Backup and restore stop before they
// stop the service or create a backup folder, because nothing would keep the service stopped.
func TestFullBackupAndRestoreWithAUnitThatNamesNoReadableConfig(t *testing.T) {
	for _, shows := range []string{
		"Environment=",
		"Environment=INBAI_CONFIG=/srv/my mail/config.json",
		"Environment=INBAI_CONFIG=/etc/inbai/config.json\nEnvironmentFiles=/etc/default/inbaid (ignore_errors=no)",
	} {
		h, dir := newRestoreHost(t)
		h.unitShows = shows
		code, _, stderr := h.run("restore", "--full", dir, "--yes")
		if code != 1 || !strings.Contains(stderr, "could not find out which config the inbaid service uses, so nothing would keep it stopped") || !strings.Contains(stderr, "Nothing was changed.") {
			t.Fatalf("%s: restore exit %d: %s", shows, code, stderr)
		}
		h.untouched()
		if !h.active {
			t.Fatalf("%s: restore stopped the service", shows)
		}

		h.calls = nil
		backupDir := filepath.Join(h.home, "second")
		code, _, stderr = h.backup("--dir", backupDir)
		if code != 1 || !strings.Contains(stderr, "could not find out which config the inbaid service uses, so nothing would keep it stopped") || !strings.Contains(stderr, "Environment=INBAI_CONFIG=") || !strings.Contains(stderr, "docs/guides/backup.md") {
			t.Fatalf("%s: backup exit %d: %s", shows, code, stderr)
		}
		h.untouched()
		if !h.active {
			t.Fatalf("%s: backup stopped the service", shows)
		}
		if _, err := os.Stat(backupDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: created backup folder: %v", shows, err)
		}
	}
}

// A question to /healthz would start inbaid when systemd holds the port.
func TestFullBackupDoesNotWakeAStoppedInbaid(t *testing.T) {
	h := newFullHost(t)
	h.active, h.socket, h.byHand = false, true, true // byHand: the API would answer
	if code, _, stderr := h.backup(); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}

// The unit can name the address while nothing is open there. Then an inbaid outside the
// service can answer, which this command cannot stop.
func TestFullBackupAsksWhenSystemdDoesNotHoldTheAddress(t *testing.T) {
	h := newFullHost(t)
	h.active, h.socket, h.byHand = false, true, true
	serviceEnv.rootListens = func(string) bool { return false }
	if code, _, stderr := h.backup(); code != 1 || !strings.Contains(stderr, "is not an active systemd service") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.untouched()
}

// A host whose inbaid does not run as a service has nothing to say about it. A service that
// was stopped stays stopped, and the error says how to start it.
func TestFullBackupWithoutARunningServiceAndStalwart(t *testing.T) {
	for _, installed := range []bool{false, true} {
		h := newFullHost(t)
		h.active, h.installed = false, installed
		h.fail["start stalwart"] = errors.New("exit status 1")
		code, _, stderr := h.backup()
		if code != 1 || !strings.Contains(stderr, "Stalwart is stopped") || strings.Contains(stderr, "it stays stopped. When Stalwart runs, start inbaid again with: "+serviceInstallCommand) != installed {
			t.Fatalf("installed %v: exit %d: %s", installed, code, stderr)
		}
	}
}

// A sudo that fails leaves inbaid running, so there is nothing to start.
func TestFullBackupStopFails(t *testing.T) {
	h := newFullHost(t)
	h.fail["stop inbaid"] = errors.New("exit status 1")
	code, _, stderr := h.backup()
	if code != 1 || !strings.Contains(stderr, "could not stop inbaid") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	h.wantCalls(callImage, callStopInbaid)
}

func TestFullBackupWithoutAService(t *testing.T) {
	h := newFullHost(t)
	h.active, h.installed, h.noSudo = false, false, true
	code, stdout, stderr := h.backup()
	if code != 0 || !strings.Contains(stdout, "inbaid was not running") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, call := range h.calls {
		if strings.Contains(call, "systemctl") {
			t.Errorf("ran %q", call)
		}
	}
}

func TestFullBackupRefusals(t *testing.T) {
	full := t.TempDir()
	if err := os.WriteFile(filepath.Join(full, "mine"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		setup func(*fullHost)
		args  []string
		code  int
		want  string
	}{
		{"external mode", func(h *fullHost) {
			writeStored(h.t, h.config, storedConfig{File: config.File{Domain: "agents.example.com", DatabaseURL: fullDSN}})
		}, nil, 1, "docs/guides/backup.md"},
		{"no config", func(h *fullHost) { _ = os.Remove(h.config) }, nil, 1, "read config"},
		{"broken config", func(h *fullHost) { h.write(h.config, `{"databaseUrl":"`+fullDSN+`",}`, 0o600) }, nil, 1, "cannot be read"},
		{"with --file", nil, []string{"--file", "x.json"}, 2, "use --full or --file, not both"},
		{"folder with files", nil, []string{"--dir", full}, 1, "already exists and is not empty"},
		{"inbaid by hand", func(h *fullHost) { h.active, h.installed, h.byHand = false, false, true }, nil, 1, "Stop inbaid serve"},
		{"no sudo", func(h *fullHost) { h.noSudo = true }, nil, 1, "sudo is not installed"},
		{"no inbaid", func(h *fullHost) { _ = os.Remove(filepath.Join(h.programs, "inbaid")) }, nil, 1, "there is no inbaid next to"},
		{"no project name", func(h *fullHost) { h.write(filepath.Join(h.stack, ".env"), "PG_PASSWORD="+fullPGWord+"\n", 0o644) }, nil, 1, "there is no COMPOSE_PROJECT_NAME"},
		{"odd project name", func(h *fullHost) {
			h.write(filepath.Join(h.stack, ".env"), "COMPOSE_PROJECT_NAME=/etc:/x\nPG_PASSWORD="+fullPGWord+"\n", 0o644)
		}, nil, 1, "COMPOSE_PROJECT_NAME may hold only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newFullHost(t)
			if tc.setup != nil {
				tc.setup(h)
			}
			var stdout, stderr bytes.Buffer
			code := run(append([]string{"backup", "--full", "--config", h.config}, tc.args...), &stdout, &stderr, noEnv)
			if code != tc.code || !strings.Contains(stderr.String(), tc.want) || strings.Contains(stderr.String(), fullPGWord) {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			h.untouched()
			if left, _ := filepath.Glob(filepath.Join(h.home, "inbai-backup-*")); len(left) != 0 {
				t.Errorf("wrote %v", left)
			}
		})
	}
}

func TestFullFlagsNeedFull(t *testing.T) {
	for _, args := range [][]string{{"backup", "--file", "x", "--dir", "y"}, {"restore", "--file", "x", "--with-mail"}, {"restore", "--yes"}} {
		code, _, stderr := runCapture(args...)
		if code != 2 || !strings.Contains(stderr, "needs --full") {
			t.Errorf("%v: exit %d: %s", args, code, stderr)
		}
	}
}

// A backup folder inside the stack folder does not copy itself.
func TestFullBackupInsideTheStackFolder(t *testing.T) {
	h := newFullHost(t)
	dir := filepath.Join(h.stack, "copies", "one")
	if code, _, stderr := h.backup("--dir", dir); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "stack", "copies", "one")); !os.IsNotExist(err) {
		t.Fatalf("the folder copied itself: %v", err)
	}
}

func TestDockerFailureHidesTheRow(t *testing.T) {
	s := fullStack{dsn: fullDSN}
	err := s.failure("compose exec", fmt.Errorf("exit status 3: ERROR:  duplicate key\nDETAIL:  Key (id)=(private)\nCONTEXT:  COPY mail"))
	if got := err.Error(); got != "docker compose exec failed: exit status 3: ERROR:  duplicate key" {
		t.Fatalf("error %q", got)
	}
}

func TestDockerFailureHidesTheSecretsInEnv(t *testing.T) {
	env := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(env, []byte("# PG_PASSWORD=comment\nCOMPOSE_PROJECT_NAME=mailbox\nPG_PASSWORD=pg-secret-1\nSMTP_BIND=127.0.0.1:2525\nRELAY_API_KEY = relay-secret-2\nSHORT_TOKEN=abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := fullStack{dsn: fullDSN, secrets: envSecrets(env)}
	if want := []string{"pg-secret-1", "relay-secret-2"}; !slices.Equal(s.secrets, want) {
		t.Fatalf("secrets %v, want %v", s.secrets, want)
	}
	err := s.failure("compose up", errors.New("exit status 1: mailbox on 127.0.0.1:2525: pg-secret-1 and relay-secret-2 and abc"))
	if got := err.Error(); got != "docker compose up failed: exit status 1: mailbox on 127.0.0.1:2525: [redacted] and [redacted] and abc" {
		t.Fatalf("error %q", got)
	}
}
