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
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
// recovery port in .env. It says that Docker is on another machine, because the server of the
// test has the port all the time, so init must not try it. It reports false for another question.
func answerRunningStalwart(dir string, out io.Writer, args []string) bool {
	if slices.Equal(args, askEndpoint) {
		writef(out, "%s\n", "tcp://build.example.com:2376")
		return true
	}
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

// publishedPort is the recovery port of a stack on this host. It serves srv's requests while
// Stalwart runs. After stop the port is free, unless another program has it too.
type publishedPort struct {
	srv   *httptest.Server
	other bool // another program has the port

	mu     sync.Mutex
	closed bool
}

// compose is what docker compose does to the port. recordCompose takes it as fail.
func (p *publishedPort) compose(t *testing.T, args []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case slices.Equal(args, stopStalwart) && !p.other && !p.closed:
		p.closed = true
		return p.srv.Listener.Close()
	case p.closed && (slices.Contains(args, "up") || slices.Contains(args, "start")):
		l, err := net.Listen("tcp", p.srv.Listener.Addr().String())
		if err != nil {
			return err
		}
		p.closed = false
		again := &http.Server{Handler: p.srv.Config.Handler, ReadHeaderTimeout: time.Minute}
		t.Cleanup(func() { _ = again.Close() })
		go func() { _ = again.Serve(l) }()
	}
	return nil
}

var (
	stopStalwart  = []string{"-f", "compose.yaml", "stop", "stalwart"}
	startStalwart = []string{"-f", "compose.yaml", "start", "stalwart"}
)

// timesCalled returns how many of calls have these args.
func timesCalled(calls []liveCall, args []string) int {
	n := 0
	for _, c := range calls {
		if slices.Equal(c.args, args) {
			n++
		}
	}
	return n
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
	paused := strings.Replace(running, "running", "paused", 1)
	cases := []struct {
		name     string
		endpoint string
		ps       []string
		want     string // the message init stops with
		started  bool   // init started Stalwart in recovery mode
		other    bool   // another program has the port beside Stalwart
		stopped  bool   // init stopped the Stalwart that ran
	}{
		{"no container", local, []string{""}, notFree, false, false, false},
		{"no container, as an array", local, []string{"[]\n"}, notFree, false, false, false},
		{"no container, Docker on Windows", "npipe:////./pipe/docker_engine", []string{""}, notFree, false, false, false},
		{"Docker does not say where it is", "", []string{""}, notFree, false, false, false},
		{"stopped", local, []string{`{"State":"exited","ExitCode":0,"Publishers":null}`}, notFree, false, false, false},
		{"runs with another recovery port", local, []string{runningStalwart("1")}, notFree, false, false, false},
		{"not JSON", local, []string{"no such option"}, cannot + "an answer that inbai cannot read: ", false, false, false},
		{"cut off", local, []string{running[:40]}, cannot + "an answer that inbai cannot read: ", false, false, false},
		{"no state", local, []string{`{"Publishers":[{"PublishedPort":PORT}]}`}, cannot + "no state for its container", false, false, false},
		{"no answer", local, []string{"fails"}, noAnswer, false, false, false},
		{"does not run after the start", local, []string{running, ""}, notOurs, true, false, true},
		{"starts again and again", local, []string{running, `{"State":"restarting","Publishers":[{"PublishedPort":PORT}]}`}, notOurs, true, false, true},
		{"no answer after the start", local, []string{running, "fails"}, noAnswer, true, false, true},
		{"not JSON after the start", local, []string{running, "no such option"}, cannot + "an answer that inbai cannot read: ", true, false, true},
		{"runs", local, []string{running}, "", true, false, true},
		{"runs, as an array", local, []string{"[" + running + "]"}, "", true, false, true},
		{"paused", local, []string{paused, running}, "", true, false, true},
		{"paused after the start", local, []string{running, paused}, notOurs, true, false, true},
		{"runs, and another program has the port too", local, []string{running}, notFree, false, true, true},
		{"paused, and another program has the port too", local, []string{paused}, notFree, false, true, true},
		{"Docker on another machine", "ssh://docker@build.example.com", []string{"", running}, "", true, false, false},
		{"Docker on another machine, runs", "ssh://docker@build.example.com", []string{running}, "", true, false, false},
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
			published := &publishedPort{srv: recovery, other: tc.other}
			calls := recordCompose(t, func(_ context.Context, _, args []string) error { return published.compose(t, args) })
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
			stops, starts := timesCalled(calls(), stopStalwart), timesCalled(calls(), startStalwart)
			if (stops > 0) != tc.stopped || (starts > 0) != (tc.stopped && !tc.started) {
				t.Errorf("init stopped Stalwart %d times and started it again %d times", stops, starts)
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
			outcome := "Stalwart was not started"
			if tc.other {
				outcome = "Stalwart was stopped for this check and runs again"
			}
			if tc.want == notFree && !strings.Contains(stderr.String(), "run init again with --recovery-port and a free port. "+outcome) {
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
	if stopped, err := (dockerStack{dir: t.TempDir(), recoveryPort: addr.Port}).checkRecoveryPort(context.Background()); err != nil || stopped {
		t.Fatal(stopped, err)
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
	if stopped, err := (dockerStack{dir: t.TempDir(), recoveryPort: port}).checkRecoveryPort(context.Background()); err != nil || stopped {
		t.Fatal(stopped, err)
	}
}

// Once init stopped the Stalwart that ran, every way out of init makes it run again, also when
// init is cancelled.
func TestInRecoveryStartsAStoppedStalwartAgain(t *testing.T) {
	broken := errors.New("exit status 1")
	recovery := []string{"-f", "compose.yaml", "up", "-d"}
	cases := []struct {
		name   string
		at     []string // the call that goes wrong
		cancel bool     // init is cancelled during that call
		fails  bool     // the call fails
		want   string
		leave  bool // Stalwart comes back in normal mode, and not with start
	}{
		{"stop fails", stopStalwart, false, true, "stop Stalwart to check the recovery port: exit status 1", false},
		{"cancelled during stop", stopStalwart, true, true, "stop Stalwart to check the recovery port: exit status 1", false},
		{"cancelled after stop", stopStalwart, true, false, "docker compose up: context canceled", true},
		{"up fails", recovery, false, true, "docker compose up: exit status 1", true},
		{"cancelled during up", recovery, true, true, "docker compose up: exit status 1", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.NotFoundHandler())
			t.Cleanup(srv.Close)
			port := portOf(srv.URL)
			fakeStalwart(t, "unix:///var/run/docker.sock", runningStalwart(port))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			published := &publishedPort{srv: srv}
			calls := recordCompose(t, func(ctx context.Context, _, args []string) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				if slices.Equal(args, tc.at) {
					if tc.cancel {
						cancel()
					}
					if tc.fails {
						return broken
					}
				}
				return published.compose(t, args)
			})
			number, err := strconv.Atoi(port)
			if err != nil {
				t.Fatal(err)
			}
			stack := dockerStack{dir: t.TempDir(), recoveryPort: number, recoveryURL: srv.URL, httpsURL: "https://normal", recoveryPassword: "pw"}
			err = stack.inRecovery(ctx, []string{"up", "-d"}, func() error {
				t.Error("init signed in")
				return nil
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want %q", err, tc.want)
			}
			got := calls()
			last := got[len(got)-1]
			if back := isLeave(last); back != tc.leave || !back && !slices.Equal(last.args, startStalwart) || !last.live {
				t.Errorf("the last call does not make Stalwart run again: %+v", last)
			}
		})
	}
}

// Docker goes on with a stop when init is cancelled during it. A start before the end of that
// stop does nothing, so init must wait for the end first.
func TestCheckRecoveryPortWaitsForAStopThatWasCutShort(t *testing.T) {
	fakeStalwart(t, "unix:///var/run/docker.sock", runningStalwart("8080"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	running, stopping := true, false
	recordCompose(t, func(ctx context.Context, _, args []string) error {
		switch {
		case slices.Equal(args, stopStalwart) && !stopping && running:
			stopping = true
			cancel()
			return ctx.Err()
		case slices.Equal(args, stopStalwart):
			running, stopping = false, false
		case slices.Equal(args, startStalwart) && !stopping:
			running = true
		}
		return nil
	})
	_, err := (dockerStack{dir: t.TempDir(), recoveryPort: 8080}).checkRecoveryPort(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want that init was cancelled", err)
	}
	if !running || stopping {
		t.Errorf("Stalwart runs %v and a stop goes on %v", running, stopping)
	}
}

// shortPause shortens the pause between two tries.
func shortPause(t *testing.T) {
	orig := pollInterval
	t.Cleanup(func() { pollInterval = orig })
	pollInterval = time.Millisecond
}

// A second Ctrl-C reaches the Compose that waits for the end of that stop too.
func TestCheckRecoveryPortWaitsWhenTheSecondStopIsCutShortToo(t *testing.T) {
	fakeStalwart(t, "unix:///var/run/docker.sock", runningStalwart("8080"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	shortPause(t)
	running, stops := true, 0
	recordCompose(t, func(ctx context.Context, _, args []string) error {
		switch {
		case slices.Equal(args, stopStalwart):
			stops++
			if stops == 1 {
				cancel()
				return ctx.Err()
			}
			if stops == 2 {
				return errors.New("signal: interrupt")
			}
			running = false
		case slices.Equal(args, startStalwart) && !running:
			running = true
			stops = 0
		}
		return nil
	})
	var out strings.Builder
	_, err := (dockerStack{dir: t.TempDir(), recoveryPort: 8080, progress: &out}).checkRecoveryPort(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want that init was cancelled", err)
	}
	if !running || stops != 0 {
		t.Errorf("Stalwart runs %v after %d stops without a start", running, stops)
	}
	if !strings.Contains(out.String(), "Starting Stalwart again...") {
		t.Errorf("progress %q does not say that Stalwart starts again", out.String())
	}
}

// When Docker does not work, the start is still tried and its error is shown.
func TestCheckRecoveryPortStopsTryingWhenDockerFails(t *testing.T) {
	fakeStalwart(t, "unix:///var/run/docker.sock", runningStalwart("8080"))
	shortPause(t)
	stops, starts := 0, 0
	recordCompose(t, func(_ context.Context, _, args []string) error {
		switch {
		case slices.Equal(args, stopStalwart):
			stops++
		case slices.Equal(args, startStalwart):
			starts++
		}
		return errors.New("exit status 1")
	})
	_, err := (dockerStack{dir: t.TempDir(), recoveryPort: 8080}).checkRecoveryPort(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Stalwart may be stopped") {
		t.Errorf("error %v does not say that Stalwart may be stopped", err)
	}
	if stops != 1+startAgainStops || starts != 1 {
		t.Errorf("%d stops and %d starts, want %d and 1", stops, starts, 1+startAgainStops)
	}
}

func TestCheckRecoveryPortSaysWhenStalwartStaysStopped(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	number, err := strconv.Atoi(portOf(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	fakeStalwart(t, "unix:///var/run/docker.sock", runningStalwart(portOf(srv.URL)))
	recordCompose(t, func(_ context.Context, _, args []string) error {
		if slices.Equal(args, startStalwart) {
			return errors.New("exit status 1")
		}
		return nil
	})
	dir := t.TempDir()
	_, err = (dockerStack{dir: dir, recoveryPort: number}).checkRecoveryPort(context.Background())
	want := "Start it with: docker compose -f " + strconv.Quote(filepath.Join(dir, "compose.yaml")) + " start stalwart"
	if err == nil || !strings.Contains(err.Error(), "is not free") || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "runs again") {
		t.Fatalf("error %v, want %q", err, want)
	}
}
