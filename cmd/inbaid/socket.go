// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

// lockPoll is how often inbaid looks again at a lock it waits for.
var lockPoll = 500 * time.Millisecond

// passedSocket is the first file that systemd hands to a program it starts.
const passedSocket = 3

// passedListener returns the socket that systemd opened for this process, or nil when there
// is none. It takes the variables away, so no program that inbaid starts reads them.
func passedListener(getenv func(string) string) (net.Listener, error) {
	if getenv == nil || getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) {
		return nil, nil
	}
	count := getenv("LISTEN_FDS")
	for _, name := range []string{"LISTEN_PID", "LISTEN_FDS", "LISTEN_FDNAMES"} {
		_ = os.Unsetenv(name)
	}
	if count != "1" {
		return nil, fmt.Errorf("systemd passed %s sockets, and inbaid takes one. Set one ListenStream= in inbaid.socket", count)
	}
	f := os.NewFile(passedSocket, "inbaid.socket")
	// The listener has a copy that no other program gets, so this one is closed.
	l, err := net.FileListener(f)
	_ = f.Close()
	if err != nil {
		return nil, fmt.Errorf("the socket from systemd: %w", err)
	}
	if _, ok := l.(*net.TCPListener); !ok {
		_ = l.Close()
		return nil, errors.New("the socket from systemd is not a TCP socket. Set an IP address and a port as ListenStream= in inbaid.socket")
	}
	return l, nil
}

// listenAddr is the address inbaid listens on. With a socket from systemd it is the address
// of that socket, and an --addr that names another one is an error.
func listenAddr(fs *flag.FlagSet, addr string, passed net.Listener) (string, error) {
	if passed == nil {
		return addr, nil
	}
	given := false
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == "addr" })
	if given {
		want, err := net.ResolveTCPAddr("tcp", addr)
		if err != nil {
			return "", fmt.Errorf("--addr %s: %w", addr, err)
		}
		if want.String() != passed.Addr().String() {
			return "", fmt.Errorf("--addr is %s, and systemd holds %s for inbaid. Run inbai service install, which sets both, or set ListenStream= in inbaid.socket to the same address", addr, passed.Addr())
		}
	}
	return passed.Addr().String(), nil
}

// waitForLock waits until no inbai command works on this install. It returns false when a
// signal ends the wait. An inbaid with a socket from systemd can be started by any
// connection, so there the lock file must exist.
func waitForLock(configPath string, passed bool, stderr io.Writer) (bool, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	lock := config.LockPath(configPath)
	last := ""
	for {
		reason, err := config.CheckLock(configPath)
		if !passed && (errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission)) {
			return true, nil
		}
		if errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("inbaid cannot see its lock file %s. Run inbai service install. With a unit made by hand, create the file and name it in a BindReadOnlyPaths= line", lock)
		}
		if err != nil {
			return false, fmt.Errorf("lock file: %w", err)
		}
		if reason == "" {
			if last != "" {
				writef(stderr, "%s is free. Starting.\n", lock)
			}
			return true, nil
		}
		if reason != last {
			writef(stderr, "waiting for %s before the database is opened: %s\n", lock, reason)
			last = reason
		}
		select {
		case <-ctx.Done():
			writef(stderr, "stopped while waiting for %s\n", lock)
			return false, nil
		case <-time.After(lockPoll):
		}
	}
}

// listenAndServe serves on the socket from systemd, or opens addr when there is none.
func listenAndServe(server *http.Server, passed net.Listener) error {
	if passed != nil {
		return server.Serve(passed)
	}
	return server.ListenAndServe()
}
