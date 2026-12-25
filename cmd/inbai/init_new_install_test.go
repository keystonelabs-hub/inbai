// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

// fakeVolumes answers the question which Docker volumes exist, and counts how often init asks.
func fakeVolumes(t *testing.T, err error, names ...string) *int {
	t.Helper()
	asked := 0
	orig := runDocker
	t.Cleanup(func() { runDocker = orig })
	runDocker = func(_ context.Context, _ string, _ io.Reader, out io.Writer, args ...string) error {
		if want := []string{"volume", "ls", "--quiet"}; !slices.Equal(args, want) {
			t.Errorf("docker %v, want %v", args, want)
		}
		asked++
		writef(out, "%s\n", strings.Join(names, "\n"))
		return err
	}
	return &asked
}

// finishedInstall runs a first init and moves its config away. It returns the path the config
// had and the stack folder.
func finishedInstall(t *testing.T, extra ...string) (cfgPath, stack string) {
	t.Helper()
	cfgPath = filepath.Join(t.TempDir(), "config.json")
	if code, out, errOut := initOut(t, cfgPath, extra...); code != 0 {
		t.Fatalf("first init exit %d: %s%s", code, out, errOut)
	}
	if err := os.Rename(cfgPath, filepath.Join(t.TempDir(), "moved.json")); err != nil {
		t.Fatal(err)
	}
	return cfgPath, filepath.Join(filepath.Dir(cfgPath), "stack")
}

func hasMark(t *testing.T, stack string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(stack, firstInitMark))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

func TestInitStopsWhenTheStackHasAnInstallWithoutItsConfig(t *testing.T) {
	loginOnly := func(t *testing.T, cfgPath string) {
		writeStored(t, cfgPath, storedConfig{File: config.File{APIURL: "http://127.0.0.1:8787", ClientID: "agent"}})
	}
	cases := []struct {
		name  string
		first []string
		// args are the flags of the second run. DIR is the folder of the first config.
		args    []string
		env     string // INBAI_CONFIG
		prepare func(t *testing.T, cfgPath string)
		config  string // the config the message names
	}{
		{name: "same domain", args: []string{"--domain", "example.com", "--config", "DIR/config.json"}, config: "DIR/config.json"},
		{name: "another domain", args: []string{"--domain", "example.org", "--config", "DIR/config.json"}, config: "DIR/config.json"},
		{name: "json", args: []string{"--domain", "example.com", "--config", "DIR/config.json", "--json"}, config: "DIR/config.json"},
		{name: "public", first: []string{"--public"}, args: []string{"--domain", "example.com", "--config", "DIR/config.json", "--public"}, config: "DIR/config.json"},
		{name: "public without the flag", first: []string{"--public"}, args: []string{"--domain", "example.com", "--config", "DIR/config.json"}, config: "DIR/config.json"},
		{name: "local", first: []string{"--public"}, args: []string{"--domain", "example.com", "--config", "DIR/config.json", "--local"}, config: "DIR/config.json"},
		{name: "a config of a client", args: []string{"--domain", "example.com", "--config", "DIR/config.json"}, prepare: loginOnly, config: "DIR/config.json"},
		{name: "a new config folder", args: []string{"--domain", "example.com", "--config", "DIR/new/config.json", "--stack-dir", "DIR/stack"}, config: "DIR/new/config.json"},
		{name: "INBAI_CONFIG", args: []string{"--domain", "example.com", "--stack-dir", "DIR/stack"}, env: "DIR/new/config.json", config: "DIR/new/config.json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeCompose(t, "")
			cfgPath, stack := finishedInstall(t, tc.first...)
			if tc.prepare != nil {
				tc.prepare(t, cfgPath)
			}
			fakeVolumes(t, nil, "other_stalwart", "inbai_postgres", "inbai_stalwart")
			dir := filepath.Dir(cfgPath)
			full := func(s string) string {
				if rest, ok := strings.CutPrefix(s, "DIR/"); ok {
					return filepath.Join(dir, filepath.FromSlash(rest))
				}
				return s
			}
			st := &recoveryState{keySecret: "second"}
			args := []string{"init", "--recovery-port", portOf(fakeRecovery(t, st).URL)}
			for _, a := range tc.args {
				args = append(args, full(a))
			}
			before := stackSnapshot(t, cfgPath)
			calls := fakeCompose(t, "")
			waitForURL = func(context.Context, string, bool) error { return errors.New("init went on") }
			var stdout, stderr bytes.Buffer
			code := run(args, &stdout, &stderr, func(key string) string {
				if key == configEnv {
					return full(tc.env)
				}
				return ""
			})
			if code != 2 || stdout.Len() != 0 {
				t.Fatalf("exit %d, stdout %q, stderr %s", code, stdout.String(), stderr.String())
			}
			for _, want := range []string{
				"init: the stack in " + stack + " belongs to an install that " + full(tc.config) + " does not describe.\n",
				"--config or INBAI_CONFIG",
				"--new-install",
			} {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr lacks %q:\n%s", want, stderr.String())
				}
			}
			if !strings.HasSuffix(stderr.String(), "Nothing was written or changed.\n") {
				t.Errorf("stderr does not end with what was written:\n%s", stderr.String())
			}
			if !maps.Equal(before, stackSnapshot(t, cfgPath)) {
				t.Error("init changed a file")
			}
			if _, err := os.Stat(filepath.Join(dir, "new")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("init made the config folder: %v", err)
			}
			if len(*calls) != 0 || st.apiKeys != 0 || st.operatorSecret() != "" {
				t.Errorf("init ran docker compose %+v and made %d API keys", *calls, st.apiKeys)
			}
		})
	}
}

// installedServiceUses is a Linux host whose inbaid service runs with the config at path.
func installedServiceUses(t *testing.T, path string) {
	t.Helper()
	h := fakeServiceHostValue("linux", &fakeRun{exact: map[string]string{
		showSocket: heldBySystemd("127.0.0.1:8787"),
		showConfig: "Environment=INBAI_CONFIG=" + path + "\n",
	}})
	h.isFile = func(p string) bool {
		_, err := os.Stat(p)
		return p == serviceUnitPath || err == nil
	}
	useServiceHost(t, h)
}

func TestInitNamesTheConfigOfTheServiceWhenItStops(t *testing.T) {
	fakeCompose(t, "")
	cfgPath, _ := finishedInstall(t)
	fakeVolumes(t, nil, "inbai_stalwart")
	other := filepath.Join(t.TempDir(), "config.json")
	writeStored(t, other, storedConfig{File: config.File{Domain: "example.com"}})
	installedServiceUses(t, other)
	code, _, errOut := initOut(t, cfgPath)
	if want := "The inbaid service of this host uses " + other + ".\n"; code != 2 || !strings.Contains(errOut, want) {
		t.Fatalf("exit %d, stderr lacks %q:\n%s", code, want, errOut)
	}
}

func TestInitAsksDockerWhetherTheInstallStillExists(t *testing.T) {
	cases := []struct {
		name    string
		volumes []string
		err     error
		first   string // COMPOSE_PROJECT_NAME of the first run
		project string // and of the second
		code    int
		says    string
	}{
		{name: "the volume exists", volumes: []string{"inbai_stalwart"}, code: 2},
		{name: "only the PostgreSQL volume exists", volumes: []string{"inbai_postgres"}, code: 2},
		{name: "the volume is gone", volumes: []string{"inbai_caddy", "my_inbai_stalwart", "inbai_stalwart2"}},
		{name: "no volume at all"},
		{name: "Docker does not answer", err: errors.New("cannot connect to the Docker daemon"), code: 2, says: "Init could not ask Docker whether the data of that install still exists: cannot connect to the Docker daemon.\n"},
		{name: "another project, which exists", first: "mail", volumes: []string{"mail_stalwart"}, code: 2},
		{name: "another project, which is gone", first: "mail", volumes: []string{"inbai_stalwart"}},
		{name: "the project of this run exists", project: "mail", volumes: []string{"mail_stalwart"}, code: 2},
		{name: "the project of the stack exists", project: "mail", volumes: []string{"inbai_stalwart"}, code: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeCompose(t, "")
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			stack := filepath.Join(filepath.Dir(cfgPath), "stack")
			recovery := fakeRecovery(t, &recoveryState{keySecret: "shown-once"})
			https := fakeHTTPS(t, func(string) int { return http.StatusOK }, nil)
			initWith := func(project string) (int, string) {
				var out, errOut bytes.Buffer
				code := run(dockerInitArgs(cfgPath, recovery, https), &out, &errOut, func(key string) string {
					if key == "COMPOSE_PROJECT_NAME" {
						return project
					}
					return ""
				})
				return code, errOut.String()
			}
			if code, errOut := initWith(tc.first); code != 0 {
				t.Fatalf("first init exit %d: %s", code, errOut)
			}
			if err := os.Remove(cfgPath); err != nil {
				t.Fatal(err)
			}
			asked := fakeVolumes(t, tc.err, tc.volumes...)
			code, errOut := initWith(tc.project)
			if code != tc.code || *asked != 1 || !strings.Contains(errOut, tc.says) {
				t.Fatalf("exit %d, want %d; asked %d times; stderr %s", code, tc.code, *asked, errOut)
			}
			if hasMark(t, stack) {
				t.Error("the mark of an unfinished first init is there")
			}
		})
	}
}

// When init cannot read the stack's .env, the stack is not taken for a new one.
func TestInitStopsWhenItCannotReadTheStack(t *testing.T) {
	calls := fakeCompose(t, "")
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	env := filepath.Join(filepath.Dir(cfgPath), "stack", ".env")
	if err := os.MkdirAll(env, 0o700); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := initOut(t, cfgPath)
	if code != 2 || !strings.Contains(errOut, "Init could not read "+env+": ") || len(*calls) != 0 {
		t.Fatalf("exit %d, %d compose calls, stderr %s", code, len(*calls), errOut)
	}
}

// Each case ends the first init at one step. The same command must then finish it without a
// flag, although Docker has the volumes by then.
func TestInitFinishesAFirstRunThatStoppedHalfway(t *testing.T) {
	composeFails := func(want string) func(t *testing.T, stack string) {
		return func(t *testing.T, _ string) {
			recordCompose(t, func(_ context.Context, env, args []string) error {
				if strings.Contains(strings.Join(append(slices.Clone(env), args...), " "), want) {
					return errors.New("exit status 1")
				}
				return nil
			})
			waitForURL = func(context.Context, string, bool) error { return nil }
		}
	}
	waitFails := func(scheme string) func(t *testing.T, stack string) {
		return func(t *testing.T, _ string) {
			fakeCompose(t, "")
			waitForURL = func(_ context.Context, rawURL string, _ bool) error {
				if strings.HasPrefix(rawURL, scheme) {
					return context.DeadlineExceeded
				}
				return nil
			}
		}
	}
	signalAt := func(sig os.Signal, want string) func(t *testing.T, stack string) {
		return func(t *testing.T, _ string) {
			recordCompose(t, func(ctx context.Context, env, args []string) error {
				if strings.Contains(strings.Join(append(slices.Clone(env), args...), " "), want) {
					signalSelf(t, sig)
					return ctx.Err()
				}
				return nil
			})
			waitForURL = func(ctx context.Context, _ string, _ bool) error { return ctx.Err() }
		}
	}
	cases := []struct {
		name string
		stop func(t *testing.T, stack string)
		code int
		// noStack is true when the run ends before it writes a stack file.
		noStack bool
		// noKey makes Stalwart refuse the last step of the setup.
		noKey bool
	}{
		{name: "docker compose is missing", stop: composeFails("version"), code: 1, noStack: true},
		{name: "a stack file cannot be written", stop: func(t *testing.T, stack string) {
			dir := filepath.Join(stack, "compose.yaml")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Remove(dir) })
		}, code: 1},
		{name: "the pull fails", stop: composeFails("pull"), code: 1},
		{name: "the start fails", stop: composeFails("STALWART_RECOVERY_MODE=1"), code: 1},
		{name: "the recovery API does not answer", stop: waitFails("http://"), code: 1},
		{name: "the domain cannot be set up", stop: func(*testing.T, string) {}, code: 1, noKey: true},
		{name: "the switch to normal mode fails", stop: composeFails("STALWART_RECOVERY_MODE=0"), code: 1},
		{name: "Stalwart does not answer in normal mode", stop: waitFails("https://"), code: 1},
		{name: "Ctrl-C during the pull", stop: signalAt(os.Interrupt, "pull"), code: 130},
		{name: "SIGTERM during the start", stop: signalAt(syscall.SIGTERM, "STALWART_RECOVERY_MODE=1"), code: 143},
		{name: "SIGTERM during the switch to normal mode", stop: signalAt(syscall.SIGTERM, "STALWART_RECOVERY_MODE=0"), code: 143},
		{name: "the config cannot be written", stop: func(t *testing.T, _ string) {
			orig := renameFile
			t.Cleanup(func() { renameFile = orig })
			renameFile = func(string, string) error { return errors.New("no space left") }
		}, code: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.code > 128 && runtime.GOOS == "windows" {
				t.Skip("a process cannot send itself SIGINT or SIGTERM on Windows")
			}
			fakeCompose(t, "")
			asked := fakeVolumes(t, nil, "inbai_stalwart")
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			stack := filepath.Join(filepath.Dir(cfgPath), "stack")
			ok := t.Run("first", func(t *testing.T) {
				tc.stop(t, stack)
				st := &recoveryState{keySecret: "shown-once", destroyFails: tc.noKey}
				recovery := fakeRecovery(t, st)
				https := fakeHTTPS(t, func(string) int { return http.StatusOK }, nil)
				var out, errOut bytes.Buffer
				if code := run(dockerInitArgs(cfgPath, recovery, https), &out, &errOut, noEnv); code != tc.code {
					t.Fatalf("exit %d, want %d: %s", code, tc.code, errOut.String())
				}
			})
			if !ok {
				return
			}
			if got := hasMark(t, stack); got == tc.noStack {
				t.Fatalf("mark %v, want %v", got, !tc.noStack)
			}
			if _, err := os.Stat(cfgPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the first run wrote a config: %v", err)
			}
			code, out, errOut := initOut(t, cfgPath)
			if code != 0 {
				t.Fatalf("second run exit %d: %s%s", code, out, errOut)
			}
			if *asked != 0 {
				t.Errorf("init asked Docker %d times", *asked)
			}
			if hasMark(t, stack) {
				t.Error("the mark is still there")
			}
		})
	}
}

// The mark is there from before the first stack file until the config is in place, so a run
// that is killed at any point in between can be run again.
func TestFirstInitMarkLastsUntilTheConfigIsStored(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	stack := filepath.Join(filepath.Dir(cfgPath), "stack")
	checked := 0
	recordCompose(t, func(_ context.Context, _, args []string) error {
		if args[0] != "version" {
			checked++
			if !hasMark(t, stack) {
				t.Errorf("no mark during docker compose %v", args)
			}
		}
		return nil
	})
	waitForURL = func(context.Context, string, bool) error { return nil }
	orig := renameFile
	t.Cleanup(func() { renameFile = orig })
	renameFile = func(from, to string) error {
		if to == cfgPath {
			checked++
			if !hasMark(t, stack) {
				t.Error("no mark when the config is stored")
			}
		}
		return orig(from, to)
	}
	if code, out, errOut := initOut(t, cfgPath); code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errOut)
	}
	if checked < 4 {
		t.Fatalf("checked the mark %d times", checked)
	}
	if hasMark(t, stack) {
		t.Fatal("a finished install has the mark")
	}
}

func TestInitNewInstall(t *testing.T) {
	fakeCompose(t, "")
	cfgPath, stack := finishedInstall(t)
	fakeVolumes(t, nil, "inbai_stalwart")

	// A run that fails leaves the earlier install protected.
	t.Run("fails", func(t *testing.T) {
		recordCompose(t, func(_ context.Context, _, args []string) error {
			if slices.Contains(args, "pull") {
				return errors.New("exit status 1")
			}
			return nil
		})
		if code, _, errOut := initOut(t, cfgPath, "--new-install"); code != 1 || hasMark(t, stack) {
			t.Fatalf("exit %d, mark %v: %s", code, hasMark(t, stack), errOut)
		}
	})
	if code, _, errOut := initOut(t, cfgPath); code != 2 {
		t.Fatalf("without the flag exit %d: %s", code, errOut)
	}
	if code, _, errOut := initOut(t, cfgPath, "--new-install"); code != 0 {
		t.Fatalf("with the flag exit %d: %s", code, errOut)
	}
	if cfg, err := readStoredConfig(cfgPath); err != nil || cfg.Domain != "example.com" || cfg.APIKey == "" || hasMark(t, stack) {
		t.Fatalf("config domain %q, mark %v, %v", cfg.Domain, hasMark(t, stack), err)
	}
}

// A run that finds its config asks Docker nothing, keeps the API key and the operator password,
// also with --new-install, and removes a mark that a killed run left.
func TestInitWithItsConfigNeedsNoFlag(t *testing.T) {
	for _, extra := range [][]string{nil, {"--new-install"}} {
		fakeCompose(t, "")
		cfgPath := filepath.Join(t.TempDir(), "config.json")
		stack := filepath.Join(filepath.Dir(cfgPath), "stack")
		if code, out, errOut := initOut(t, cfgPath); code != 0 {
			t.Fatalf("first init exit %d: %s%s", code, out, errOut)
		}
		before, err := readStoredConfig(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := markFirstInit(stack); err != nil {
			t.Fatal(err)
		}
		asked := fakeVolumes(t, nil, "inbai_stalwart")
		if code, out, errOut := initOut(t, cfgPath, extra...); code != 0 {
			t.Fatalf("%v: exit %d: %s%s", extra, code, out, errOut)
		}
		after, err := readStoredConfig(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if after.APIKey != before.APIKey || after.OperatorPassword != before.OperatorPassword || after.OperatorToken != before.OperatorToken {
			t.Errorf("%v: init replaced a stored value", extra)
		}
		if *asked != 0 || hasMark(t, stack) {
			t.Errorf("%v: asked Docker %d times, mark %v", extra, *asked, hasMark(t, stack))
		}
	}
}

func TestInitExternalStopsWhenTheServiceUsesAnotherConfig(t *testing.T) {
	const own, other, none = "own", "other", "none"
	cases := []struct {
		name    string
		service string // the config of the service
		flags   []string
		code    int
	}{
		{name: "another config", service: other, code: 2},
		{name: "another config and --new-install", service: other, flags: []string{"--new-install"}},
		{name: "this config", service: own},
		{name: "a config that is not there", service: none},
		{name: "no service"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{
				own:   filepath.Join(dir, "own", "config.json"),
				other: filepath.Join(t.TempDir(), "config.json"),
				none:  filepath.Join(t.TempDir(), "config.json"),
			}
			writeStored(t, files[other], storedConfig{File: config.File{Domain: "example.com"}})
			if tc.service == own {
				writeStored(t, files[own], storedConfig{File: config.File{APIURL: "http://127.0.0.1:8787"}})
			}
			if tc.service != "" {
				installedServiceUses(t, files[tc.service])
			}
			st := &recoveryState{keySecret: "shown-once"}
			args := append([]string{"init", "--domain", "example.com", "--config", files[own], "--url", fakeRecovery(t, st).URL}, tc.flags...)
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr, recoveryEnv); code != tc.code {
				t.Fatalf("exit %d, want %d: %s", code, tc.code, stderr.String())
			}
			if tc.code == 0 {
				return
			}
			for _, want := range []string{
				"init: this host has an install that " + files[own] + " does not describe.\n",
				"The inbaid service of this host uses " + files[other] + ".\n",
				"Nothing was written or changed.\n",
			} {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr lacks %q:\n%s", want, stderr.String())
				}
			}
			if _, err := os.Stat(filepath.Dir(files[own])); !errors.Is(err, os.ErrNotExist) || st.apiKeys != 0 {
				t.Errorf("init made the config folder (%v) or %d API keys", err, st.apiKeys)
			}
		})
	}
}
