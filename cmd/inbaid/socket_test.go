// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package main

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

const socketChildEnv = "INBAI_TEST_SOCKET_CHILD"

// TestMain lets the test binary be a program that systemd started: the child has the socket
// as file 3. LISTEN_PID is its own process id, which only the child knows.
func TestMain(m *testing.M) {
	switch os.Getenv(socketChildEnv) {
	case "":
		// A config file named in the shell that runs the tests must not reach a test.
		_ = os.Unsetenv(configEnv)
		os.Exit(m.Run())
	case "serve": // the real command, with the arguments of this process
		_ = os.Setenv("LISTEN_PID", strconv.Itoa(os.Getpid()))
		os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
	case "answer": // only the listener
		_ = os.Setenv("LISTEN_PID", strconv.Itoa(os.Getpid()))
		passed, err := passedListener(os.Getenv)
		if err != nil || passed == nil {
			writef(os.Stderr, "listener %v %v\n", passed, err)
			os.Exit(1)
		}
		body := passed.Addr().String() + " " + os.Getenv("LISTEN_PID") + os.Getenv("LISTEN_FDS") + os.Getenv("LISTEN_FDNAMES")
		server := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writef(w, "%s", body)
		})}
		writef(os.Stderr, "%v\n", listenAndServe(server, passed))
		os.Exit(1)
	}
}

// syncBuffer is a buffer that a running program writes and the test reads.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuffer) waitFor(t *testing.T, want string) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !strings.Contains(b.String(), want); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no %q in:\n%s", want, b.String())
		}
	}
}

// socketChild starts the test binary with a listening socket as file 3. The test keeps its
// own copy open, as systemd does.
func socketChild(t *testing.T, mode, fds string, args ...string) (*exec.Cmd, *syncBuffer, string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	f, err := l.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	stderr := &syncBuffer{}
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = []string{socketChildEnv + "=" + mode, "LISTEN_FDS=" + fds, "LISTEN_FDNAMES=inbaid.socket", "HOME=" + t.TempDir()}
	cmd.ExtraFiles = []*os.File{f}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd, stderr, l.Addr().String()
}

func TestServesOnTheSocketFromSystemd(t *testing.T) {
	_, stderr, addr := socketChild(t, "answer", "1")
	client := &http.Client{Timeout: 20 * time.Second}
	res, err := client.Get("http://" + addr)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	// After the address nothing: a program that inbaid starts does not see the variables.
	if err != nil || string(body) != addr+" " {
		t.Fatalf("body %q %v, want the address %s", body, err, addr)
	}
}

func TestSocketFromSystemdRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, fds string
		args      []string
		want      string
	}{
		{"two sockets", "2", []string{"serve"}, "systemd passed 2 sockets, and inbaid takes one"},
		{"another address", "1", []string{"serve", "--addr", "127.0.0.1:1"}, "--addr is 127.0.0.1:1, and systemd holds 127.0.0.1:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, stderr, _ := socketChild(t, "serve", tc.fds, tc.args...)
			err := cmd.Wait()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(stderr.String(), tc.want) {
				t.Fatalf("%v:\n%s", err, stderr)
			}
		})
	}
}

func TestPassedListenerIsForThisProcessOnly(t *testing.T) {
	for _, pid := range []string{"", "1", strconv.Itoa(os.Getpid() + 1)} {
		l, err := passedListener(func(k string) string { return map[string]string{"LISTEN_PID": pid, "LISTEN_FDS": "1"}[k] })
		if l != nil || err != nil {
			t.Fatalf("pid %q: %v %v", pid, l, err)
		}
	}
}

func TestListenAddr(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	held := l.Addr().String()
	for _, tc := range []struct {
		name   string
		args   []string
		passed net.Listener
		want   string
	}{
		{"no socket", nil, nil, "127.0.0.1:8787"},
		{"no socket, with --addr", []string{"--addr", "127.0.0.1:9000"}, nil, "127.0.0.1:9000"},
		{"socket", nil, l, held},
		{"socket and the same --addr", []string{"--addr", held}, l, held},
		{"socket and another --addr", []string{"--addr", "127.0.0.1:1"}, l, ""},
		{"socket and every address", []string{"--addr", held[strings.LastIndex(held, ":"):]}, l, ""},
		{"socket and no address", []string{"--addr", "here"}, l, ""},
	} {
		fs := flag.NewFlagSet("serve", flag.ContinueOnError)
		addr := fs.String("addr", "127.0.0.1:8787", "")
		if err := fs.Parse(tc.args); err != nil {
			t.Fatal(err)
		}
		got, err := listenAddr(fs, *addr, tc.passed)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%s: %q %v, want %q", tc.name, got, err, tc.want)
		}
	}
}

func lockedConfig(t *testing.T) (string, *config.Lock) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	lock, err := config.TakeLock(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lock.Release)
	return path, lock
}

func TestWaitForLock(t *testing.T) {
	old := lockPoll
	lockPoll = 10 * time.Millisecond
	t.Cleanup(func() { lockPoll = old })
	path, lock := lockedConfig(t)
	stderr := &syncBuffer{}
	type answer struct {
		ready bool
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		ready, err := waitForLock(path, true, stderr)
		done <- answer{ready, err}
	}()
	stderr.waitFor(t, "waiting for "+config.LockPath(path)+" before the database is opened: an inbai backup, restore, upgrade or service install is at work\n")
	if err := lock.SetNote("Stalwart does not run"); err != nil {
		t.Fatal(err)
	}
	lock.Release()
	// The command has ended, and its note still keeps inbaid waiting.
	stderr.waitFor(t, "opened: Stalwart does not run\n")
	select {
	case got := <-done:
		t.Fatalf("did not wait: %+v", got)
	case <-time.After(100 * time.Millisecond):
	}
	if err := os.WriteFile(config.LockPath(path), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := <-done; !got.ready || got.err != nil {
		t.Fatalf("%+v", got)
	}
	if out := stderr.String(); strings.Count(out, "waiting for") != 2 || !strings.HasSuffix(out, "is free. Starting.\n") {
		t.Fatalf("log:\n%s", out)
	}
}

func TestWaitForLockWithoutTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if ready, err := waitForLock(path, false, io.Discard); !ready || err != nil {
		t.Fatalf("started by hand: %v %v", ready, err)
	}
	if ready, err := waitForLock(path, true, io.Discard); ready || err == nil || !strings.Contains(err.Error(), "Run inbai service install") {
		t.Fatalf("started by systemd: %v %v", ready, err)
	}
}

// The process waits before it reads its config, and a stop signal ends the wait at once.
func TestServeStopsWhileItWaits(t *testing.T) {
	path, lock := lockedConfig(t)
	cmd, stderr, _ := socketChild(t, "serve", "1", "serve", "--config", path)
	stderr.waitFor(t, "waiting for "+config.LockPath(path))
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil || !strings.HasSuffix(stderr.String(), "stopped while waiting for "+config.LockPath(path)+"\n") {
		t.Fatalf("%v:\n%s", err, stderr)
	}

	// With a free lock the same command goes on, and says what the empty config lacks.
	lock.Release()
	cmd, stderr, _ = socketChild(t, "serve", "1", "serve", "--config", path)
	if err := cmd.Wait(); err == nil || !strings.Contains(stderr.String(), "INBAI_OPERATOR_TOKEN is required") || strings.Contains(stderr.String(), "waiting") {
		t.Fatalf("%v:\n%s", err, stderr)
	}
}
