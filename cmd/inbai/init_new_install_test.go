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
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

// askContainers is the question from which folders the containers of a project were started.
func askContainers(project string) []string {
	return []string{"ps", "--all", "--filter", "label=com.docker.compose.project=" + project,
		"--format", `{{.Label "com.docker.compose.project.working_dir"}}`}
}

// fakeVolumes answers the question which Docker volumes exist, and counts how often init asks.
// Docker has no containers.
func fakeVolumes(t *testing.T, err error, names ...string) *int {
	t.Helper()
	return fakeContainers(t, err, nil, names...)
}

// fakeContainers is fakeVolumes with containers of the project inbai. folders has the stack
// folder of each.
func fakeContainers(t *testing.T, err error, folders []string, volumes ...string) *int {
	t.Helper()
	asked := 0
	orig := runDocker
	t.Cleanup(func() { runDocker = orig })
	runDocker = func(_ context.Context, dir string, _ io.Reader, out io.Writer, args ...string) error {
		if answerRunningStalwart(dir, out, args) {
			return nil // not a question about volumes or containers
		}
		asked++
		switch {
		case len(args) == 6 && slices.Equal(args, askContainers(strings.TrimPrefix(args[3], "label=com.docker.compose.project="))):
			writef(out, "%s\n", strings.Join(folders, "\n"))
		case slices.Equal(args, []string{"volume", "ls", "--quiet"}):
			writef(out, "%s\n", strings.Join(volumes, "\n"))
		default:
			t.Errorf("unexpected docker %v", args)
		}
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
				"keeps mail for 30 days",
				"--no-service",
				"retentionDays",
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
		showConfig: "Environment=INBAI_CONFIG=" + path + "\nEnvironmentFiles=\nExecStart={ path=/usr/local/bin/inbaid ; argv[]=/usr/local/bin/inbaid serve --config ${INBAI_CONFIG} ; ignore_errors=no }\n",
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
	const gone = "Docker has no data of the earlier install in "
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
		{name: "the volume is gone", volumes: []string{"inbai_caddy", "my_inbai_stalwart", "inbai_stalwart2"}, says: gone},
		{name: "no volume at all", says: gone},
		{name: "Docker does not answer", err: errors.New("cannot connect to the Docker daemon"), code: 2, says: "Init could not ask Docker whether the data of that install still exists: cannot connect to the Docker daemon.\n"},
		{name: "another project, which exists", first: "mail", volumes: []string{"mail_stalwart"}, code: 2},
		{name: "another project, which is gone", first: "mail", volumes: []string{"inbai_stalwart"}, says: gone},
		{name: "the project of this run exists", project: "mail", volumes: []string{"mail_stalwart"}, code: 2, says: "init: Docker already has data of the project mail, but "},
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
			if strings.Contains(errOut, gone) != (tc.says == gone) {
				t.Errorf("stderr says that the data is gone, or does not say so: %s", errOut)
			}
			if hasMark(t, stack) {
				t.Error("the mark of an unfinished first init is there")
			}
		})
	}
}

// The volumes are gone, but the service of this host still uses another config.
func TestInitStopsWhenTheVolumesAreGoneAndTheServiceIsNot(t *testing.T) {
	fakeCompose(t, "")
	cfgPath, _ := finishedInstall(t)
	other := filepath.Join(t.TempDir(), "config.json")
	writeStored(t, other, storedConfig{File: config.File{Domain: "example.com"}})
	installedServiceUses(t, other)
	before := stackSnapshot(t, cfgPath)
	calls := fakeCompose(t, "")
	code, _, errOut := initOut(t, cfgPath)
	if code != 2 || len(*calls) != 0 || !maps.Equal(before, stackSnapshot(t, cfgPath)) {
		t.Fatalf("exit %d, %d compose calls: %s", code, len(*calls), errOut)
	}
	for _, want := range []string{"Docker on this host has no data of that install.\n", "The inbaid service of this host uses " + other + ".\n", "--new-install"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	if code, _, errOut := initOut(t, cfgPath, "--new-install"); code != 0 {
		t.Fatalf("with the flag exit %d: %s", code, errOut)
	}
}

// A public init installs the inbaid service, and a host has only one.
func TestInitPublicStopsWhenTheServiceUsesAnotherConfig(t *testing.T) {
	const other, own, none = "other", "own", "none"
	const refused = "init: this public install would replace the inbaid service of this host.\n"
	public := []string{"--public"}
	cases := []struct {
		name    string
		service string   // the config of the service
		first   []string // the flags of a first run that fails at the pull, or nothing
		login   bool     // the config of this run is there, without a domain
		flags   []string
		code    int
	}{
		{name: "a first run", service: other, flags: public, code: 2},
		{name: "json", service: other, flags: []string{"--public", "--json"}, code: 2},
		{name: "a first run that did not finish", service: other, first: public, flags: public, code: 2},
		{name: "a first run that did not finish, now without --public", service: other, first: public, code: 2},
		{name: "a local first run that did not finish", service: other, first: []string{"--local"}, flags: public, code: 2},
		{name: "--new-install", service: other, flags: []string{"--public", "--new-install"}},
		{name: "--new-install after a first run that did not finish", service: other, first: public, flags: []string{"--public", "--new-install"}},
		{name: "--no-service", service: other, flags: []string{"--public", "--no-service"}},
		{name: "local", service: other},
		{name: "a public first run that did not finish, now with --local", service: other, first: public, flags: []string{"--local"}},
		{name: "the service of the first try", service: own, first: public, flags: public},
		{name: "the service of the first try and a config without a domain", service: own, first: public, login: true, flags: public},
		{name: "a config that is not there", service: none, flags: public},
		{name: "no service", flags: public},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			stack := filepath.Join(filepath.Dir(cfgPath), "stack")
			if tc.first != nil {
				recordCompose(t, func(_ context.Context, _, args []string) error {
					if slices.Contains(args, "pull") {
						return errors.New("exit status 1")
					}
					return nil
				})
				if code, _, errOut := initOut(t, cfgPath, tc.first...); code != 1 || !hasMark(t, stack) {
					t.Fatalf("first run exit %d: %s", code, errOut)
				}
			}
			if tc.login {
				writeStored(t, cfgPath, storedConfig{File: config.File{APIURL: "http://127.0.0.1:8787"}})
			}
			files := map[string]string{own: cfgPath, other: filepath.Join(t.TempDir(), "config.json"), none: filepath.Join(t.TempDir(), "config.json")}
			writeStored(t, files[other], storedConfig{File: config.File{Domain: "example.com"}})
			if tc.service != "" {
				installedServiceUses(t, files[tc.service])
			}
			before := stackSnapshot(t, cfgPath)
			calls := fakeCompose(t, "")
			code, out, errOut := initOut(t, cfgPath, tc.flags...)
			if code != tc.code || strings.Contains(errOut, refused) != (tc.code == 2) {
				t.Fatalf("exit %d, want %d: %s", code, tc.code, errOut)
			}
			if tc.code == 0 {
				return
			}
			if len(*calls) != 0 || out != "" || !maps.Equal(before, stackSnapshot(t, cfgPath)) {
				t.Errorf("init ran docker compose %+v, printed %q or changed a file", *calls, out)
			}
			for _, want := range []string{"The inbaid service of this host uses " + files[other] + ".\n", "--config or INBAI_CONFIG", "give --new-install", "Nothing was written or changed.\n"} {
				if !strings.Contains(errOut, want) {
					t.Errorf("stderr lacks %q:\n%s", want, errOut)
				}
			}
			if strings.Contains(errOut, "Stalwart") {
				t.Errorf("stderr is about Stalwart:\n%s", errOut)
			}
		})
	}
}

func TestInitPublicStopsWhenSystemdDoesNotSayWhichConfigTheServiceUses(t *testing.T) {
	h := fakeServiceHostValue("linux", &fakeRun{fail: map[string]error{showConfig: errors.New("exit status 1")}, output: map[string]string{showConfig: "Failed to connect to bus"}})
	h.isFile = func(p string) bool { return p == serviceUnitPath }
	useServiceHost(t, h)
	calls := fakeCompose(t, "")
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	before := stackSnapshot(t, cfgPath)
	code, _, errOut := initOut(t, cfgPath, "--public")
	if want := "Init could not find out which config the inbaid service of this host uses: "; code != 2 || !strings.Contains(errOut, want) {
		t.Fatalf("exit %d, stderr lacks %q:\n%s", code, want, errOut)
	}
	if len(*calls) != 0 || !maps.Equal(before, stackSnapshot(t, cfgPath)) {
		t.Errorf("init ran docker compose %+v or changed a file", *calls)
	}
}

// Compose finds an install by its project name, so a folder without a stack says nothing about
// whether that project is in use.
func TestInitInAFolderWithoutTheStackOfTheProject(t *testing.T) {
	const data = "init: Docker already has data of the project "
	cases := []struct {
		name    string
		volumes []string
		err     error
		flags   []string
		project string            // COMPOSE_PROJECT_NAME of the environment
		files   map[string]string // in the stack folder
		code    int
		says    string
	}{
		{name: "the PostgreSQL volume exists", volumes: []string{"inbai_postgres"}, code: 2, says: data + "inbai, but "},
		{name: "the Stalwart volume exists", volumes: []string{"inbai_stalwart"}, code: 2, says: data + "inbai, but "},
		{name: "a new install on purpose", volumes: []string{"inbai_postgres"}, flags: []string{"--new-install"}, code: 2, says: data + "inbai, but "},
		{name: "public", volumes: []string{"inbai_postgres"}, flags: []string{"--public"}, code: 2, says: data + "inbai, but "},
		{name: "json", volumes: []string{"inbai_postgres"}, flags: []string{"--json"}, code: 2, says: data + "inbai, but "},
		{name: "the mark but no .env", volumes: []string{"inbai_postgres"}, files: map[string]string{firstInitMark: ""}, code: 2, says: data + "inbai, but "},
		{name: "the mark and the .env of another project", volumes: []string{"mail_postgres"}, project: "mail", files: map[string]string{firstInitMark: "", ".env": "COMPOSE_PROJECT_NAME=inbai\n"}, code: 2, says: data + "mail, but "},
		{name: "the .env of another project and --new-install", volumes: []string{"mail_postgres"}, project: "mail", flags: []string{"--new-install"}, files: map[string]string{".env": "COMPOSE_PROJECT_NAME=inbai\n"}, code: 2, says: data + "mail, but "},
		{name: "the .env of another project and --new-install, and this project is free", volumes: []string{"inbai_postgres"}, project: "mail", flags: []string{"--new-install"}, files: map[string]string{".env": "COMPOSE_PROJECT_NAME=inbai\n"}},
		{name: "another project, which is in use", volumes: []string{"mail_postgres"}, project: "mail", code: 2, says: data + "mail, but "},
		{name: "another project, which is free", volumes: []string{"inbai_postgres", "inbai_stalwart"}, project: "mail"},
		{name: "a first run"},
		{name: "a first run with --new-install", flags: []string{"--new-install"}},
		{name: "Docker does not answer", err: errors.New("cannot connect to the Docker daemon"), code: 2, says: "init: could not ask Docker whether it has data of the project inbai: cannot connect to the Docker daemon.\n"},
		{name: "Docker does not answer and --new-install", err: errors.New("cannot connect to the Docker daemon"), flags: []string{"--new-install"}, code: 2, says: "cannot connect to the Docker daemon"},
		{name: "a project name that Compose refuses", project: "Mail", code: 2, says: "init: COMPOSE_PROJECT_NAME in the environment is Mail.\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			stack := filepath.Join(filepath.Dir(cfgPath), "stack")
			for name, text := range tc.files {
				if err := os.MkdirAll(stack, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(stack, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := stackSnapshot(t, cfgPath)
			calls := fakeCompose(t, "")
			fakeVolumes(t, tc.err, tc.volumes...)
			st := &recoveryState{keySecret: "shown-once"}
			https := fakeHTTPS(t, func(string) int { return http.StatusOK }, nil)
			var stdout, stderr bytes.Buffer
			code := run(dockerInitArgs(cfgPath, fakeRecovery(t, st), https, tc.flags...), &stdout, &stderr, func(key string) string {
				if key == "COMPOSE_PROJECT_NAME" {
					return tc.project
				}
				return ""
			})
			errOut := stderr.String()
			if code != tc.code || !strings.Contains(errOut, tc.says) {
				t.Fatalf("exit %d, want %d and %q; stderr %s", code, tc.code, tc.says, errOut)
			}
			if tc.code == 0 {
				if hasMark(t, stack) {
					t.Error("the mark is still there")
				}
				return
			}
			if len(*calls) != 0 || st.apiKeys != 0 || stdout.Len() != 0 || !maps.Equal(before, stackSnapshot(t, cfgPath)) {
				t.Errorf("init ran docker compose %+v, made %d API keys, printed %q or changed a file", *calls, st.apiKeys, stdout.String())
			}
			if _, err := os.Stat(stack); tc.files == nil && !errors.Is(err, os.ErrNotExist) {
				t.Errorf("init made the stack folder: %v", err)
			}
			if strings.Contains(errOut, "give --new-install") || !strings.HasSuffix(errOut, "Nothing was written or changed.\n") {
				t.Errorf("stderr %s", errOut)
			}
			if strings.HasPrefix(tc.says, data) {
				for _, want := range []string{stack + " has no stack of that project.\n", "--config or INBAI_CONFIG", "--stack-dir", "COMPOSE_PROJECT_NAME"} {
					if !strings.Contains(errOut, want) {
						t.Errorf("stderr lacks %q:\n%s", want, errOut)
					}
				}
			}
		})
	}
}

// A Docker that is too slow is an error, not a host without volumes.
func TestDockerVolumesSaysThatDockerWasTooSlow(t *testing.T) {
	fakeVolumes(t, errors.New("signal: killed"))
	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	if names, err := dockerVolumes(ctx); err == nil || !strings.HasPrefix(err.Error(), "no answer in 30s: ") {
		t.Fatalf("%v, %v", names, err)
	}
}

// Without the docker program init says what to install.
func TestInitWithoutDockerSaysWhatToInstall(t *testing.T) {
	recordCompose(t, func(context.Context, []string, []string) error {
		return &exec.Error{Name: "docker", Err: exec.ErrNotFound}
	})
	fakeVolumes(t, &exec.Error{Name: "docker", Err: exec.ErrNotFound})
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	code, _, errOut := initOut(t, cfgPath)
	if code != 1 || !strings.Contains(errOut, "docker compose is required to start the local stack") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(cfgPath), "stack")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("init made the stack folder: %v", err)
	}
}

// A name in quotes is not the name that Docker gives the volumes.
func TestInitStopsAtAProjectNameInQuotes(t *testing.T) {
	fakeCompose(t, "")
	cfgPath, stack := finishedInstall(t)
	env := filepath.Join(stack, ".env")
	raw, err := os.ReadFile(env)
	if err != nil {
		t.Fatal(err)
	}
	quoted := strings.Replace(string(raw), "COMPOSE_PROJECT_NAME=inbai\n", "COMPOSE_PROJECT_NAME=\"inbai\"\n", 1)
	if err := os.WriteFile(env, []byte(quoted), 0o600); err != nil {
		t.Fatal(err)
	}
	before := stackSnapshot(t, cfgPath)
	for _, flags := range [][]string{nil, {"--new-install"}} {
		code, _, errOut := initOut(t, cfgPath, flags...)
		if want := "init: COMPOSE_PROJECT_NAME in " + env + " is \"inbai\".\n"; code != 2 || !strings.Contains(errOut, want) || !maps.Equal(before, stackSnapshot(t, cfgPath)) {
			t.Errorf("%v: exit %d, stderr lacks %q or a file changed:\n%s", flags, code, want, errOut)
		}
	}
}

// With --json, stderr has no progress.
func TestInitJSONDoesNotSayThatTheVolumesAreGone(t *testing.T) {
	fakeCompose(t, "")
	cfgPath, _ := finishedInstall(t)
	if code, _, errOut := initOut(t, cfgPath, "--json"); code != 0 || strings.Contains(errOut, "Docker has no data") {
		t.Fatalf("exit %d: %s", code, errOut)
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
	for _, flags := range [][]string{nil, {"--new-install"}} {
		code, _, errOut := initOut(t, cfgPath, flags...)
		if code != 2 || !strings.Contains(errOut, "init: could not read "+env+": ") || len(*calls) != 0 {
			t.Fatalf("%v: exit %d, %d compose calls, stderr %s", flags, code, len(*calls), errOut)
		}
	}
}

// Each case ends the first init at one step. The same command must then finish it without a
// flag, although Docker has the volumes when the run came as far as the start.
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
			// The .env is the last stack file. Before it is there, nothing was started.
			var volumes, folders []string
			if _, err := os.Stat(filepath.Join(stack, ".env")); err == nil {
				volumes, folders = []string{"inbai_postgres", "inbai_stalwart"}, []string{stack, stack}
			}
			asked := fakeContainers(t, nil, folders, volumes...)
			code, out, errOut := initOut(t, cfgPath)
			if code != 0 {
				t.Fatalf("second run exit %d: %s%s", code, out, errOut)
			}
			if *asked != 1 {
				t.Errorf("init asked Docker %d times, want 1", *asked)
			}
			if hasMark(t, stack) {
				t.Error("the mark is still there")
			}
		})
	}
}

// The first init of the folder stopped halfway, and since then the project was started from
// another folder.
func TestInitStopsWhenAnotherFolderHasTheProject(t *testing.T) {
	other := t.TempDir()
	const belongs = "init: the project inbai in Docker belongs to the stack in "
	noAnswer := errors.New("cannot connect to the Docker daemon")
	cases := []struct {
		name    string
		folders func(stack string) []string
		err     error
		flags   []string
		code    int
		says    string
	}{
		{name: "another folder", folders: func(string) []string { return []string{other, other} }, code: 2, says: belongs + other + ", not to the one in "},
		{name: "another folder and --new-install", folders: func(string) []string { return []string{other} }, flags: []string{"--new-install"}, code: 2, says: belongs + other + ", not to the one in "},
		{name: "another folder and --json", folders: func(string) []string { return []string{other} }, flags: []string{"--json"}, code: 2, says: belongs + other + ", not to the one in "},
		{name: "this folder and another one", folders: func(stack string) []string { return []string{stack, other} }, code: 2, says: belongs + other + ", not to the one in "},
		{name: "a folder that is not there", folders: func(string) []string { return []string{filepath.Join(other, "gone")} }, code: 2, says: belongs + filepath.Join(other, "gone") + ", not to the one in "},
		{name: "this folder", folders: func(stack string) []string { return []string{stack, stack} }},
		{name: "this folder by another name", folders: func(stack string) []string {
			link := filepath.Join(t.TempDir(), "link")
			if err := os.Symlink(stack, link); err != nil {
				t.Skip(err)
			}
			return []string{link}
		}},
		{name: "a container that does not name its folder", folders: func(string) []string { return []string{""} }},
		{name: "no container", folders: func(string) []string { return nil }},
		{name: "Docker does not answer", folders: func(string) []string { return nil }, err: noAnswer, code: 2, says: "init: could not ask Docker which folder the containers of the project inbai belong to: cannot connect to the Docker daemon.\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			stack := filepath.Join(filepath.Dir(cfgPath), "stack")
			recordCompose(t, func(_ context.Context, _, args []string) error {
				if slices.Contains(args, "pull") {
					return errors.New("exit status 1")
				}
				return nil
			})
			if code, _, errOut := initOut(t, cfgPath); code != 1 || !hasMark(t, stack) {
				t.Fatalf("first run exit %d: %s", code, errOut)
			}
			before := stackSnapshot(t, cfgPath)
			calls := fakeCompose(t, "")
			fakeContainers(t, tc.err, tc.folders(stack), "inbai_postgres", "inbai_stalwart")
			code, out, errOut := initOut(t, cfgPath, tc.flags...)
			if code != tc.code || !strings.Contains(errOut, tc.says) {
				t.Fatalf("exit %d, want %d and %q; stderr %s", code, tc.code, tc.says, errOut)
			}
			if tc.code == 0 {
				return
			}
			if len(*calls) != 0 || out != "" || !maps.Equal(before, stackSnapshot(t, cfgPath)) {
				t.Errorf("init ran docker compose %+v, printed %q or changed a file", *calls, out)
			}
			if strings.Contains(errOut, "give --new-install") || !strings.HasSuffix(errOut, "Nothing was written or changed.\n") {
				t.Errorf("stderr %s", errOut)
			}
			moved := "If you moved it to " + stack + ", remove the old containers with docker compose -p inbai down, which keeps the data, and run init again. If you deleted it, do not do that: its database has another password, and the old containers can hold the last copy of it.\n"
			if gone := tc.name == "a folder that is not there"; strings.Contains(errOut, moved) != gone {
				t.Errorf("stderr has %q: %v, want %v:\n%s", moved, !gone, gone, errOut)
			}
		})
	}
}

// Another Docker than the one of the install can say that there are no volumes. When the run then
// fails, the next one must ask again.
func TestInitDoesNotMarkAFinishedStack(t *testing.T) {
	fakeCompose(t, "")
	cfgPath, stack := finishedInstall(t)
	fakeVolumes(t, nil)
	recordCompose(t, func(_ context.Context, env, _ []string) error {
		if slices.Contains(env, "STALWART_RECOVERY_MODE=1") {
			return errors.New("exit status 1")
		}
		return nil
	})
	if code, _, errOut := initOut(t, cfgPath); code != 1 || !strings.Contains(errOut, "Docker has no data of the earlier install in "+stack) {
		t.Fatalf("the run that fails: exit %d: %s", code, errOut)
	}
	if hasMark(t, stack) {
		t.Error("the stack of a finished install has the mark")
	}
	fakeCompose(t, "")
	fakeContainers(t, nil, []string{stack}, "inbai_postgres", "inbai_stalwart")
	const want = "If an earlier inbai init in this folder failed, run it again with --new-install.\n"
	if code, _, errOut := initOut(t, cfgPath); code != 2 || !strings.Contains(errOut, want) {
		t.Fatalf("the next run: exit %d, stderr lacks %q:\n%s", code, want, errOut)
	}
	if code, _, errOut := initOut(t, cfgPath, "--new-install"); code != 0 || hasMark(t, stack) {
		t.Fatalf("with --new-install: exit %d, mark %v: %s", code, hasMark(t, stack), errOut)
	}
}

// The unit of the service can name its config in a way that init does not read.
func TestInitStopsWhenTheUnitHasNoReadableConfig(t *testing.T) {
	const says = "Init could not find out which config the inbaid service of this host uses: its unit sets no INBAI_CONFIG that inbai can read.\n"
	for name, shows := range map[string]string{
		"nothing":                     "Environment=\n",
		"no value":                    "Environment=INBAI_CONFIG=\n",
		"an unquoted path with space": "Environment=INBAI_CONFIG=/srv/my mail/config.json\n",
		"an environment file":         "Environment=INBAI_CONFIG=/etc/inbai/config.json\nEnvironmentFiles=/etc/default/inbaid (ignore_errors=no)\n",
		"other settings":              "Environment=INBAI_LISTEN_ADDR=127.0.0.1:8787 HOME=/srv/mail\n",
	} {
		for _, public := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				h := fakeServiceHostValue("linux", &fakeRun{output: map[string]string{showConfig: shows}})
				h.isFile = func(p string) bool { return p == serviceUnitPath }
				useServiceHost(t, h)
				calls := fakeCompose(t, "")
				cfgPath := filepath.Join(t.TempDir(), "config.json")
				initWith := func(flags ...string) (int, string) {
					if public {
						code, _, errOut := initOut(t, cfgPath, append([]string{"--public"}, flags...)...)
						return code, errOut
					}
					recovery := fakeRecovery(t, &recoveryState{keySecret: "shown-once"})
					args := append([]string{"init", "--domain", "example.com", "--config", cfgPath, "--url", recovery.URL}, flags...)
					var out, errOut bytes.Buffer
					code := run(args, &out, &errOut, recoveryEnv)
					return code, errOut.String()
				}
				code, errOut := initWith()
				if code != 2 || !strings.Contains(errOut, says) || !strings.HasSuffix(errOut, "Nothing was written or changed.\n") {
					t.Fatalf("exit %d, stderr lacks %q:\n%s", code, says, errOut)
				}
				if _, err := os.Stat(cfgPath); len(*calls) != 0 || !errors.Is(err, os.ErrNotExist) {
					t.Errorf("init ran docker compose %+v or wrote a config: %v", *calls, err)
				}
				if code, errOut := initWith("--new-install"); code != 0 {
					t.Fatalf("with --new-install exit %d: %s", code, errOut)
				}
			})
		}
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
		fakeVolumes(t, nil)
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
	const own, other, none, closed = "own", "other", "none", "closed"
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
		{name: "a config that this user cannot see", service: closed, code: 2},
		{name: "a config that this user cannot see and --new-install", service: closed, flags: []string{"--new-install"}},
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
			if tc.service == closed {
				if runtime.GOOS == "windows" || os.Geteuid() == 0 {
					t.Skip("this user can see every file")
				}
				folder := t.TempDir()
				files[closed] = filepath.Join(folder, "config.json")
				writeStored(t, files[closed], storedConfig{File: config.File{Domain: "example.com"}})
				if err := os.Chmod(folder, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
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
				"The inbaid service of this host uses " + files[tc.service],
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

func TestInitExternalStopsWhenSystemdDoesNotSayWhichConfigTheServiceUses(t *testing.T) {
	h := fakeServiceHostValue("linux", &fakeRun{fail: map[string]error{showConfig: errors.New("exit status 1")}, output: map[string]string{showConfig: "Failed to connect to bus"}})
	h.isFile = func(p string) bool { return p == serviceUnitPath }
	useServiceHost(t, h)
	st := &recoveryState{keySecret: "shown-once"}
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	args := []string{"init", "--domain", "example.com", "--config", cfgPath, "--url", fakeRecovery(t, st).URL}
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr, recoveryEnv)
	if want := "Init could not find out which config the inbaid service of this host uses: "; code != 2 || st.apiKeys != 0 || !strings.Contains(stderr.String(), want) {
		t.Fatalf("exit %d, %d API keys, stderr lacks %q:\n%s", code, st.apiKeys, want, stderr.String())
	}
}

func TestInitWithTheConfigOfOneInstallAndTheStackOfAnother(t *testing.T) {
	fakeCompose(t, "")
	cfgA := filepath.Join(t.TempDir(), "config.json")
	if code, out, errOut := initOut(t, cfgA); code != 0 {
		t.Fatalf("install A exit %d: %s%s", code, out, errOut)
	}
	stackA := filepath.Join(filepath.Dir(cfgA), "stack")

	cfgB := filepath.Join(t.TempDir(), "config.json")
	if code, out, errOut := initOut(t, cfgB, "--domain", "other.org"); code != 0 {
		t.Fatalf("install B exit %d: %s%s", code, out, errOut)
	}
	stackB := filepath.Join(filepath.Dir(cfgB), "stack")

	noDB := filepath.Join(t.TempDir(), "nodb.json")
	writeStored(t, noDB, storedConfig{File: config.File{Domain: "example.com", StackDir: stackA}})

	noPWStack := filepath.Join(t.TempDir(), "nopw-stack")
	if err := os.MkdirAll(noPWStack, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(noPWStack, ".env"), []byte("COMPOSE_PROJECT_NAME=inbai\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		cfg   string
		stack string
		extra []string
	}{
		{"default rerun", cfgA, stackB, nil},
		{"with --new-install", cfgA, stackB, []string{"--new-install"}},
		{"with --public", cfgA, stackB, []string{"--public"}},
		{"with --local", cfgA, stackB, []string{"--local"}},
		{"with --json", cfgA, stackB, []string{"--json"}},
		{"config without databaseUrl", noDB, stackB, []string{"--new-install"}},
		{"stack .env without PG_PASSWORD", cfgA, noPWStack, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			beforeA := stackSnapshot(t, cfgA)
			beforeB := stackSnapshot(t, cfgB)
			beforeCfg := readFile(t, tc.cfg)
			calls := fakeCompose(t, "")
			st := &recoveryState{keySecret: "second"}
			recovery := fakeRecovery(t, st)
			args := append([]string{"init", "--config", tc.cfg, "--stack-dir", tc.stack, "--recovery-port", portOf(recovery.URL)}, tc.extra...)
			var stdout, stderr bytes.Buffer
			code := run(args, &stdout, &stderr, noEnv)
			if code != 2 || stdout.Len() != 0 {
				t.Fatalf("exit %d, stdout %q, stderr %s", code, stdout.String(), stderr.String())
			}
			for _, want := range []string{
				"init: " + tc.cfg + " belongs to the stack in " + stackA + ", and " + tc.stack + " already holds another stack.\n",
				"--config or INBAI_CONFIG",
				"leave out --stack-dir",
				"Nothing was written or changed.\n",
			} {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr lacks %q:\n%s", want, stderr.String())
				}
			}
			assertNoSecrets(t, cfgA, stderr.String())
			assertNoSecrets(t, cfgB, stderr.String())
			if len(*calls) != 0 || st.apiKeys != 0 || st.operatorSecret() != "" {
				t.Errorf("ran docker compose %+v or touched Stalwart (apiKeys=%d)", *calls, st.apiKeys)
			}
			if !maps.Equal(beforeA, stackSnapshot(t, cfgA)) || !maps.Equal(beforeB, stackSnapshot(t, cfgB)) || readFile(t, tc.cfg) != beforeCfg {
				t.Error("init changed a file")
			}
		})
	}
}

func TestInitWithAStackFolderThatMoved(t *testing.T) {
	fakeCompose(t, "")
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if code, out, errOut := initOut(t, cfgPath); code != 0 {
		t.Fatalf("first init exit %d: %s%s", code, out, errOut)
	}
	before, err := readStoredConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	oldStack := filepath.Join(filepath.Dir(cfgPath), "stack")
	movedStack := filepath.Join(t.TempDir(), "moved-stack")
	if err := os.Rename(oldStack, movedStack); err != nil {
		t.Fatal(err)
	}
	pwBefore := readEnvValue(filepath.Join(movedStack, ".env"), "PG_PASSWORD")
	if code, out, errOut := initOut(t, cfgPath, "--stack-dir", movedStack); code != 0 {
		t.Fatalf("moved init exit %d: %s%s", code, out, errOut)
	}
	after, err := readStoredConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if after.StackDir != movedStack {
		t.Fatalf("stackDir %q, want %q", after.StackDir, movedStack)
	}
	if after.APIKey != before.APIKey || after.OperatorPassword != before.OperatorPassword || after.OperatorToken != before.OperatorToken {
		t.Error("init replaced a stored credential")
	}
	if got := readEnvValue(filepath.Join(movedStack, ".env"), "PG_PASSWORD"); got != pwBefore {
		t.Errorf("PG_PASSWORD changed in moved stack")
	}
}

// A drop-in can pass --config in ExecStart= while the packaged unit's Environment=INBAI_CONFIG=
// names a file that does not exist. Both public and external init must see the real config.
func TestInitSeesTheConfigThatExecStartNames(t *testing.T) {
	systemdEscape := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace
	other := filepath.Join(t.TempDir(), "active-config.json")
	missing := filepath.Join(t.TempDir(), "missing-config.json")
	writeStored(t, other, storedConfig{File: config.File{Domain: "example.com"}})
	shown := "Environment=INBAI_CONFIG=" + systemdEscape(missing) + "\nEnvironmentFiles=\n" +
		"ExecStart={ path=/usr/local/bin/inbaid ; argv[]=/usr/local/bin/inbaid serve --config \"" + systemdEscape(other) + "\" ; ignore_errors=no }\n"

	for _, public := range []bool{true, false} {
		name := "external"
		if public {
			name = "public"
		}
		t.Run(name, func(t *testing.T) {
			h := fakeServiceHostValue("linux", &fakeRun{exact: map[string]string{
				showSocket: heldBySystemd("127.0.0.1:8787"),
				showConfig: shown,
			}})
			h.isFile = func(p string) bool {
				_, err := os.Stat(p)
				return p == serviceUnitPath || err == nil
			}
			useServiceHost(t, h)
			calls := fakeCompose(t, "")
			st := &recoveryState{keySecret: "shown-once"}
			recovery := fakeRecovery(t, st)
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			var stdout, stderr bytes.Buffer
			var code int
			if public {
				https := fakeHTTPS(t, func(string) int { return http.StatusOK }, nil)
				code = run(dockerInitArgs(cfgPath, recovery, https, "--public"), &stdout, &stderr, noEnv)
			} else {
				code = run([]string{"init", "--domain", "example.com", "--config", cfgPath, "--url", recovery.URL}, &stdout, &stderr, recoveryEnv)
			}
			wantHead := "init: this host has an install that " + cfgPath + " does not describe.\n"
			if public {
				wantHead = "init: this public install would replace the inbaid service of this host.\n"
			}
			for _, want := range []string{
				wantHead,
				"The inbaid service of this host uses " + other + ".\n",
				"Nothing was written or changed.\n",
			} {
				if code != 2 || !strings.Contains(stderr.String(), want) {
					t.Fatalf("exit %d, stderr lacks %q:\n%s", code, want, stderr.String())
				}
			}
			if len(*calls) != 0 || st.apiKeys != 0 {
				t.Errorf("ran docker compose %+v or made %d API keys", *calls, st.apiKeys)
			}
		})
	}
}

// When the config path that the unit actually resolves to does not exist on disk, the unit is left
// over from a removed install and does not block a new init.
func TestInitWithAUnitWhoseConfigIsGone(t *testing.T) {
	systemdEscape := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace
	existing := filepath.Join(t.TempDir(), "other.json")
	writeStored(t, existing, storedConfig{File: config.File{Domain: "example.com"}})
	gone := filepath.Join(t.TempDir(), "gone.json")

	for caseName, shown := range map[string]string{
		"INBAI_CONFIG gone": "Environment=INBAI_CONFIG=\"" + systemdEscape(gone) + "\"\nEnvironmentFiles=\n" +
			"ExecStart={ path=/usr/local/bin/inbaid ; argv[]=/usr/local/bin/inbaid serve --config ${INBAI_CONFIG} ; ignore_errors=no }\n",
		"ExecStart --config gone while INBAI_CONFIG exists": "Environment=INBAI_CONFIG=\"" + systemdEscape(existing) + "\"\nEnvironmentFiles=\n" +
			"ExecStart={ path=/usr/local/bin/inbaid ; argv[]=/usr/local/bin/inbaid serve --config \"" + systemdEscape(gone) + "\" ; ignore_errors=no }\n",
	} {
		for _, public := range []bool{true, false} {
			mode := "external"
			if public {
				mode = "public"
			}
			t.Run(caseName+" "+mode, func(t *testing.T) {
				h := fakeServiceHostValue("linux", &fakeRun{exact: map[string]string{
					showSocket: heldBySystemd("127.0.0.1:8787"),
					showConfig: shown,
				}})
				h.isFile = func(p string) bool {
					_, err := os.Stat(p)
					return p == serviceUnitPath || err == nil
				}
				useServiceHost(t, h)
				fakeCompose(t, "")
				cfgPath := filepath.Join(t.TempDir(), "config.json")
				if public {
					if code, _, errOut := initOut(t, cfgPath, "--public"); code != 0 {
						t.Fatalf("exit %d: %s", code, errOut)
					}
					return
				}
				recovery := fakeRecovery(t, &recoveryState{keySecret: "shown-once"})
				var stdout, stderr bytes.Buffer
				if code := run([]string{"init", "--domain", "example.com", "--config", cfgPath, "--url", recovery.URL}, &stdout, &stderr, recoveryEnv); code != 0 {
					t.Fatalf("exit %d: %s", code, stderr.String())
				}
			})
		}
	}
}

func TestInitNewInstallOnAFinishedStackAsksDockerForTheFolder(t *testing.T) {
	other := t.TempDir()
	const belongs = "init: the project inbai in Docker belongs to the stack in "
	noAnswer := errors.New("cannot connect to the Docker daemon")
	for _, tc := range []struct {
		name    string
		folders func(stack string) []string
		err     error
		code    int
		says    string
	}{
		{name: "another folder", folders: func(string) []string { return []string{other} }, code: 2, says: belongs + other + ", not to the one in "},
		{name: "another folder that is gone", folders: func(string) []string { return []string{filepath.Join(other, "gone")} }, code: 2, says: "That folder does not exist any more."},
		{name: "this folder", folders: func(stack string) []string { return []string{stack} }},
		{name: "no container", folders: func(string) []string { return nil }},
		{name: "Docker does not answer", folders: func(string) []string { return nil }, err: noAnswer, code: 2, says: "init: could not ask Docker which folder the containers of the project inbai belong to: cannot connect to the Docker daemon.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeCompose(t, "")
			cfgPath, stack := finishedInstall(t)
			before := stackSnapshot(t, cfgPath)
			calls := fakeCompose(t, "")
			asked := fakeContainers(t, tc.err, tc.folders(stack), "inbai_postgres", "inbai_stalwart")
			code, out, errOut := initOut(t, cfgPath, "--new-install")
			if code != tc.code || *asked != 1 || !strings.Contains(errOut, tc.says) {
				t.Fatalf("exit %d, want %d; asked %d; stderr %s", code, tc.code, *asked, errOut)
			}
			if tc.code == 0 {
				if hasMark(t, stack) {
					t.Error("finished stack received first-init mark")
				}
				return
			}
			if len(*calls) != 0 || out != "" || !maps.Equal(before, stackSnapshot(t, cfgPath)) {
				t.Errorf("init ran docker compose %+v, printed %q or changed a file", *calls, out)
			}
			if strings.Contains(errOut, "give --new-install") || !strings.HasSuffix(errOut, "Nothing was written or changed.\n") {
				t.Errorf("stderr %s", errOut)
			}
		})
	}
}
