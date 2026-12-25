// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

var (
	askStalwart = []string{"compose", "-f", "compose.yaml", "ps", "--format", "json", "stalwart"}
	askEndpoint = []string{"context", "inspect", "--format", "{{.Endpoints.docker.Host}}"}
)

// runningStalwart is what Compose prints for a Stalwart that runs with port as its recovery port.
func runningStalwart(port string) string {
	return `{"Service":"stalwart","State":"running","Publishers":[{"URL":"127.0.0.1","TargetPort":443,"PublishedPort":8443,"Protocol":"tcp"},{"URL":"127.0.0.1","TargetPort":8080,"PublishedPort":` + port + `,"Protocol":"tcp"}]}` + "\n"
}

// answerRunningStalwart answers whether the Stalwart of the stack in dir runs. It does, with the
// recovery port in .env. It reports false for another question.
func answerRunningStalwart(dir string, out io.Writer, args []string) bool {
	if !slices.Equal(args, askStalwart) {
		return false
	}
	port := readEnvValue(filepath.Join(dir, ".env"), "RECOVERY_PORT")
	if port == "" {
		port = "0" // a dockerStack that a test made by hand
	}
	writef(out, "%s", runningStalwart(port))
	return true
}

// fakeStalwart answers the questions whether Stalwart runs with ps, one answer for each
// question and the last one again after that, and where Docker is with endpoint.
func fakeStalwart(t *testing.T, endpoint string, ps ...string) {
	t.Helper()
	orig := runDocker
	t.Cleanup(func() { runDocker = orig })
	runDocker = func(ctx context.Context, dir string, in io.Reader, out io.Writer, args ...string) error {
		switch {
		case slices.Equal(args, askEndpoint):
			writef(out, "%s\n", endpoint)
			return nil
		case slices.Equal(args, askStalwart):
			answer := ps[0]
			if len(ps) > 1 {
				ps = ps[1:]
			}
			if answer == "fails" {
				return errors.New("cannot connect to the Docker daemon")
			}
			writef(out, "%s", answer)
			return nil
		}
		return orig(ctx, dir, in, out, args...)
	}
}

func TestInitChecksWhoHasTheRecoveryPort(t *testing.T) {
	const (
		local    = "unix:///var/run/docker.sock"
		notFree  = "init: the recovery port PORT is not free: "
		cannot   = "init: could not tell whether Stalwart runs: docker compose ps gave "
		notOurs  = "init: something answers on 127.0.0.1:PORT, but the Stalwart container of this stack does not run with that port."
		noAnswer = "init: could not ask Docker whether Stalwart runs: docker compose ps: cannot connect to the Docker daemon"
	)
	running := runningStalwart("PORT")
	cases := []struct {
		name     string
		endpoint string
		ps       []string
		want     string // the message init stops with
		started  bool   // init started Stalwart in recovery mode
	}{
		{"no container", local, []string{""}, notFree, false},
		{"no container, as an array", local, []string{"[]\n"}, notFree, false},
		{"no container, Docker on Windows", "npipe:////./pipe/docker_engine", []string{""}, notFree, false},
		{"Docker does not say where it is", "", []string{""}, notFree, false},
		{"stopped", local, []string{`{"State":"exited","ExitCode":0,"Publishers":null}`}, notFree, false},
		{"runs with another recovery port", local, []string{runningStalwart("1")}, notFree, false},
		{"not JSON", local, []string{"no such option"}, cannot + "an answer that inbai cannot read: ", false},
		{"cut off", local, []string{running[:40]}, cannot + "an answer that inbai cannot read: ", false},
		{"no state", local, []string{`{"Publishers":[{"PublishedPort":PORT}]}`}, cannot + "no state for its container", false},
		{"no answer", local, []string{"fails"}, noAnswer, false},
		{"does not run after the start", local, []string{running, ""}, notOurs, true},
		{"starts again and again", local, []string{running, `{"State":"restarting","Publishers":[{"PublishedPort":PORT}]}`}, notOurs, true},
		{"no answer after the start", local, []string{running, "fails"}, noAnswer, true},
		{"not JSON after the start", local, []string{running, "no such option"}, cannot + "an answer that inbai cannot read: ", true},
		{"runs", local, []string{running}, "", true},
		{"runs, as an array", local, []string{"[" + running + "]"}, "", true},
		{"Docker on another machine", "ssh://docker@build.example.com", []string{"", running}, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &recoveryState{keySecret: "shown-once"}
			stalwart := fakeRecovery(t, st)
			var signedIn atomic.Int32
			recovery := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" {
					signedIn.Add(1)
				}
				stalwart.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(recovery.Close)
			https := fakeHTTPS(t, func(string) int { return http.StatusOK }, nil)
			calls := recordCompose(t, nil)
			port := portOf(recovery.URL)
			var ps []string
			for _, p := range tc.ps {
				ps = append(ps, strings.ReplaceAll(p, "PORT", port))
			}
			fakeStalwart(t, tc.endpoint, ps...)

			var stdout, stderr strings.Builder
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			code := run(dockerInitArgs(cfgPath, recovery, https), &stdout, &stderr, noEnv)
			started, left := false, false
			for _, c := range calls() {
				started = started || containsEnv(c.env, "STALWART_RECOVERY_MODE=1")
				left = left || isLeave(c)
			}
			if started != tc.started || left != tc.started {
				t.Errorf("started recovery mode %v and left it %v, want %v", started, left, tc.started)
			}
			if tc.want == "" {
				if code != 0 || signedIn.Load() == 0 {
					t.Fatalf("exit %d after %d signed-in requests: %s", code, signedIn.Load(), stderr.String())
				}
				return
			}
			want := strings.ReplaceAll(tc.want, "PORT", port)
			if code != 1 || !strings.Contains(stderr.String(), want) {
				t.Errorf("exit %d, want 1 and %q:\n%s", code, want, stderr.String())
			}
			if tc.want == notFree && !strings.Contains(stderr.String(), "run init again with --recovery-port and a free port. Stalwart was not started") {
				t.Errorf("the message does not say what to do: %s", stderr.String())
			}
			if n := signedIn.Load(); n != 0 {
				t.Errorf("init sent %d signed-in requests", n)
			}
			if _, err := os.Stat(cfgPath); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("init wrote a config: %v", err)
			}
		})
	}
}

// A new recovery port is checked too, also while Stalwart runs with the old one.
func TestInitRerunChecksANewRecoveryPort(t *testing.T) {
	recovery := fakeRecovery(t, &recoveryState{keySecret: "shown-once"})
	https := fakeHTTPS(t, func(string) int { return http.StatusOK }, nil)
	calls := recordCompose(t, nil)
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	var stdout, stderr strings.Builder
	if code := run(dockerInitArgs(cfgPath, recovery, https), &stdout, &stderr, noEnv); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	before := len(calls())
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("init sent a request to another program")
	}))
	t.Cleanup(other.Close)
	fakeStalwart(t, "unix:///var/run/docker.sock", runningStalwart(portOf(recovery.URL)))
	stderr.Reset()
	code := run(dockerInitArgs(cfgPath, other, https), &stdout, &stderr, noEnv)
	if code != 1 || !strings.Contains(stderr.String(), "the recovery port "+portOf(other.URL)+" is not free") {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	for _, c := range calls()[before:] {
		if containsEnv(c.env, "STALWART_RECOVERY_MODE=1") {
			t.Fatalf("init started recovery mode: %+v", c)
		}
	}
}

func TestInitSaysWhenTheCertificateChanged(t *testing.T) {
	const line = "init: Stalwart has another certificate than after the last init"
	now := installed().sha256(t)
	cases := []struct {
		name, stored string
		external     bool
		want         bool
	}{
		{"changed", "an-earlier-value", false, true},
		{"changed, external", "an-earlier-value", true, true},
		{"the same", now, false, false},
		{"the same, external", now, true, false},
		{"none before", "", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recovery := fakeRecovery(t, &recoveryState{accountsExist: true})
			https := fakeHTTPS(t, func(string) int { return http.StatusOK }, nil)
			fakeCompose(t, "")
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			file := config.File{Domain: "example.com", APIKey: "stored-key", StalwartCertSha256: tc.stored}
			args := []string{"init", "--url", recovery.URL, "--config", cfgPath, "--json"}
			if !tc.external {
				file.StackDir = filepath.Join(filepath.Dir(cfgPath), "stack")
				args = dockerInitArgs(cfgPath, recovery, https, "--json")
			}
			writeStored(t, cfgPath, storedConfig{File: file, OperatorPassword: "stored-password"})
			var stdout, stderr strings.Builder
			code := run(args, &stdout, &stderr, func(key string) string {
				if tc.external && key == recoveryPasswordEnv {
					return "recovery-secret"
				}
				return ""
			})
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			if got := strings.Count(stderr.String(), line); got != map[bool]int{true: 1}[tc.want] {
				t.Errorf("stderr has the line %d times:\n%s", got, stderr.String())
			}
			if !json.Valid([]byte(stdout.String())) {
				t.Errorf("stdout is not JSON: %s", stdout.String())
			}
			for _, value := range []string{"an-earlier-value", now, "stored-key", "stored-password", "recovery-secret"} {
				if strings.Contains(stderr.String(), value) {
					t.Errorf("stderr has the value %s", value)
				}
			}
			// Without a stored value, init makes a new certificate.
			if cfg, err := readConfig(cfgPath); err != nil || tc.stored != "" && cfg.StalwartCertSha256 != now {
				t.Errorf("stored %q, want %q (%v)", cfg.StalwartCertSha256, now, err)
			}
		})
	}
}

func TestCheckRecoveryPortLeavesAFreePortFree(t *testing.T) {
	fakeStalwart(t, "unix:///var/run/docker.sock", "")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().(*net.TCPAddr)
	_ = l.Close()
	if err := (dockerStack{dir: t.TempDir(), recoveryPort: addr.Port}).checkRecoveryPort(context.Background()); err != nil {
		t.Fatal(err)
	}
	if l, err = net.Listen("tcp", addr.String()); err != nil {
		t.Fatalf("the check kept the port: %v", err)
	}
	_ = l.Close()
}

// Docker can publish a low port that the user who runs init cannot listen on.
func TestCheckRecoveryPortLetsAPortPassThatTheUserCannotTry(t *testing.T) {
	const port = 1
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err == nil {
		_ = l.Close()
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Skipf("this user may listen on port %d: %v", port, err)
	}
	fakeStalwart(t, "unix:///var/run/docker.sock", "")
	if err := (dockerStack{dir: t.TempDir(), recoveryPort: port}).checkRecoveryPort(context.Background()); err != nil {
		t.Fatal(err)
	}
}
