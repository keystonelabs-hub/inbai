// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

const (
	showSocket = "systemctl show --property=ActiveState,Listen inbaid.socket"
	showConfig = "systemctl show --property=Environment,EnvironmentFiles,ExecStart inbaid"
)

// heldBySystemd is what systemctl prints for a socket unit that holds addr.
func heldBySystemd(addr string) string { return "ActiveState=active\nListen=" + addr + " (Stream)\n" }

// calledAfter returns the commands after the first one with part.
func (f *fakeRun) calledAfter(t *testing.T, part string) string {
	t.Helper()
	at := slices.IndexFunc(f.calls, func(c string) bool { return strings.Contains(c, part) })
	if at < 0 {
		t.Fatalf("no %q in %v", part, f.calls)
	}
	return strings.Join(f.calls[at+1:], "\n")
}

func TestInstallServiceOnlyRestartsWhenSystemdHoldsTheAddress(t *testing.T) {
	srv := healthServer(t, 0)
	addr := strings.TrimPrefix(srv.URL, "http://")
	for _, tc := range []struct {
		name, shown, end string
		listens          bool
	}{
		{"holds it", heldBySystemd(addr), callRemain, true},
		{"names it, and nothing is open there", heldBySystemd(addr), callMove, false},
		{"holds another address", heldBySystemd("127.0.0.1:1"), callMove, true},
		{"holds a longer one", heldBySystemd(addr + "0"), callMove, true},
		{"is stopped", "ActiveState=inactive\nListen=" + addr + " (Stream)\n", callMove, false},
	} {
		f := &fakeRun{exact: map[string]string{showSocket: tc.shown}}
		h := fakeServiceHostValue("linux", f)
		h.portTaken = func(string) bool { return true } // by systemd, or by the running inbaid
		h.rootListens = func(at string) bool { return tc.listens && at == addr }
		useServiceHost(t, h)
		rep, err := installService(context.Background(), serviceOptions{ConfigPath: serviceTestConfig(t, srv.URL)}, io.Discard)
		if err != nil || !rep.Healthy {
			t.Fatalf("%s: %+v %v", tc.name, rep, err)
		}
		f.wantCalls(t, "sudo ", tc.end)
	}
}

// A free address is needed before anything changes when inbaid does not run.
func TestInstallServiceSaysThatTheAddressIsTaken(t *testing.T) {
	asked := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	f := &fakeRun{fail: map[string]error{"is-active": errors.New("inactive")}}
	h := fakeServiceHostValue("linux", f)
	h.portTaken = func(at string) bool { return at == addr }
	useServiceHost(t, h)
	var stdout, stderr bytes.Buffer
	code := run([]string{"service", "install", "--config", serviceTestConfig(t, srv.URL)}, &stdout, &stderr, noEnv)
	if code != 1 || !strings.Contains(stderr.String(), "another program listens on "+addr) || !strings.Contains(stderr.String(), "Nothing was changed") {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if len(f.calls) != 2 || asked {
		t.Fatalf("ran %v, asked the other program %v", f.calls, asked)
	}
}

// signalSelf sends this process a signal and waits until interruptible has it.
func signalSelf(t *testing.T, sig os.Signal) {
	t.Helper()
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, sig)
	defer signal.Stop(ch)
	self, err := os.FindProcess(os.Getpid())
	if err == nil {
		err = self.Signal(sig)
	}
	if err != nil {
		t.Error(err)
		return
	}
	<-ch
	// The goroutine of interruptible ends when it has cancelled its context.
	stacks := make([]byte, 1<<20)
	for limit := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if !bytes.Contains(stacks[:runtime.Stack(stacks, true)], []byte(".interruptible.func1(")) {
			return
		}
		if time.Now().After(limit) {
			t.Error("the signal did not arrive")
			return
		}
	}
}

// The install from before comes back as it was when a step fails or a signal ends it.
func TestInstallServiceUndoesAFailedMove(t *testing.T) {
	const (
		dir      = "/etc/systemd/system/inbaid"
		noSocket = "sudo systemctl disable --now inbaid.socket\nsudo systemctl stop inbaid\n"
		oldUnits = "sudo install -D -m 0644 <inbaid.service> " + dir + ".service\nsudo install -D -m 0644 <10-inbai.conf> " + dir + ".service.d/10-inbai.conf\n"
		remove   = "sudo rm -f " + dir + ".socket\nsudo rm -f " + dir + ".socket.d/10-inbai.conf\n"
		move     = "sudo systemctl stop inbaid\nsudo systemctl restart inbaid.socket\n"
		reload   = "sudo systemctl daemon-reload"
		oldFiles = oldUnits + "sudo install -D -m 0644 <inbaid.socket> " + dir + ".socket\nsudo install -D -m 0644 <10-inbai-socket.conf> " + dir + ".socket.d/10-inbai.conf\n" + reload
		address  = oldFiles + "\n" + move + "sudo systemctl start inbaid"
		enable   = "enable inbaid.socket inbaid"
		dropIn   = "<10-inbai.conf>"
	)
	asked := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer srv.Close()
	old := map[string]string{dir + ".service": "old unit", dir + ".service.d/10-inbai.conf": "old drop-in"}
	withSocket := map[string]string{
		dir + ".service": "old unit", dir + ".service.d/10-inbai.conf": "old drop-in",
		dir + ".socket": "old socket", dir + ".socket.d/10-inbai.conf": "old address",
	}
	socketRuns := map[string]string{"systemctl is-active inbaid.socket": "active\n"}
	bothDisabled := map[string]string{"systemctl is-enabled inbaid.socket": "disabled\n", "systemctl is-enabled inbaid": "disabled\n"}
	for _, tc := range []struct {
		name    string
		old     map[string]string
		states  map[string]string // what systemctl says before the install
		stopped bool
		failing string // fails the first time
		undoing string // a step of the undo that fails the first time
		taken   bool
		signal  os.Signal
		after   string // calls are the ones after this step. Empty is enable
		calls   string
		want    []string
	}{
		{
			name: "a file cannot be written", old: old, failing: dropIn, after: dropIn,
			calls: oldUnits + remove + reload,
			want:  []string{"10-inbai.conf failed: exit status 1. The files from before are back, and nothing was stopped or started"},
		},
		{
			name: "stopped with Ctrl-C between the files", old: withSocket, states: socketRuns, failing: "<inbaid.socket>", signal: os.Interrupt, after: "<inbaid.socket>",
			calls: oldFiles,
			want:  []string{"interrupted by SIGINT. The files from before are back"},
		},
		{
			name: "a file of a first install cannot be written", stopped: true, failing: dropIn, after: dropIn,
			want: []string{"The new files stay, but the install is not finished"},
		},
		{
			name: "the socket and inbaid were stopped", old: withSocket, stopped: true, failing: "restart inbaid.socket",
			calls: move + oldFiles + "\nsudo systemctl stop inbaid.socket inbaid",
			want:  []string{"inbaid did not run, and it is not started"},
		},
		{
			name: "inbaid ran without the socket", old: withSocket, failing: "restart inbaid.socket",
			calls: move + oldFiles + "\nsudo systemctl stop inbaid.socket inbaid\nsudo systemctl start inbaid",
			want:  []string{"and inbaid is started"},
		},
		{
			name: "the service was disabled", old: old, states: map[string]string{"systemctl is-enabled inbaid": "disabled\n"}, stopped: true, failing: "restart inbaid.socket",
			calls: move + noSocket + oldUnits + remove + reload + "\nsudo systemctl disable inbaid",
			want:  []string{"inbaid did not run, and it is not started"},
		},
		{
			name: "both were disabled", old: withSocket, states: bothDisabled, failing: "restart inbaid.socket",
			calls: move + oldFiles + "\nsudo systemctl disable inbaid.socket inbaid\nsudo systemctl stop inbaid.socket inbaid\nsudo systemctl start inbaid",
			want:  []string{"and inbaid is started"},
		},
		{
			name: "a second Ctrl-C ends a step of the undo", old: old, failing: "restart inbaid.socket", signal: os.Interrupt, undoing: "daemon-reload",
			calls: move + noSocket + oldUnits + remove + reload + "\n" + reload + "\nsudo systemctl start inbaid",
			want:  []string{"interrupted by SIGINT. The units from before are back, and inbaid is started"},
		},
		{
			name: "the terminal closes", old: old, failing: "restart inbaid.socket", signal: syscall.SIGHUP,
			calls: move + noSocket + oldUnits + remove + reload + "\nsudo systemctl start inbaid",
			want:  []string{"interrupted by SIGHUP. The units from before are back, and inbaid is started"},
		},
		{
			name: "address taken", old: old, failing: "restart inbaid.socket", taken: true,
			calls: move + noSocket + oldUnits + remove + reload + "\nsudo systemctl start inbaid",
			want:  []string{"another program listens on ", "The units from before are back, and inbaid is started"},
		},
		{
			name: "socket does not start", old: old, failing: "restart inbaid.socket",
			calls: move + noSocket + oldUnits + remove + reload + "\nsudo systemctl start inbaid",
			want:  []string{"sudo systemctl restart inbaid.socket failed: exit status 1", "and inbaid is started"},
		},
		{
			name: "inbaid did not run", old: old, stopped: true, failing: "restart inbaid.socket",
			calls: move + noSocket + oldUnits + remove + reload,
			want:  []string{"inbaid did not run, and it is not started"},
		},
		{
			name: "another address before", old: withSocket, states: socketRuns, failing: enable,
			calls: address,
			want:  []string{"enable inbaid.socket inbaid failed", "and inbaid is started"},
		},
		{
			name: "stopped with Ctrl-C", old: old, failing: "restart inbaid.socket", signal: os.Interrupt,
			calls: move + noSocket + oldUnits + remove + reload + "\nsudo systemctl start inbaid",
			want:  []string{"service install: interrupted by SIGINT. The units from before are back, and inbaid is started"},
		},
		{
			name: "stopped with Ctrl-C at another address", old: withSocket, states: socketRuns, failing: enable, signal: os.Interrupt,
			calls: address,
			want:  []string{"interrupted by SIGINT. The units from before are back, and inbaid is started"},
		},
		{
			name: "first install", stopped: true, failing: "restart inbaid.socket",
			calls: strings.TrimSuffix(move, "\n"),
			want:  []string{"The new files stay, but the install is not finished"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.signal != nil && runtime.GOOS == "windows" {
				t.Skip("a process cannot send itself a signal on Windows")
			}
			f := &fakeRun{fail: map[string]error{tc.failing: errors.New("exit status 1")}, exact: tc.states}
			if tc.stopped {
				f.fail["is-active"] = errors.New("inactive")
			}
			f.onCall = func(call string) {
				last := ""
				if len(f.calls) > 1 {
					last = f.calls[len(f.calls)-2]
				}
				if strings.Contains(last, tc.failing) {
					delete(f.fail, tc.failing)
					if tc.undoing != "" {
						f.fail[tc.undoing] = errors.New("signal: interrupt")
					}
				} else if tc.undoing != "" && strings.Contains(last, tc.undoing) {
					delete(f.fail, tc.undoing)
				}
				if tc.signal != nil && strings.Contains(call, tc.failing) && f.fail[tc.failing] != nil {
					signalSelf(t, tc.signal) // It reaches this process and the command that it runs.
				}
			}
			h := fakeServiceHostValue("linux", f)
			h.readFile = func(p string) ([]byte, error) {
				if raw, ok := tc.old[p]; ok {
					return []byte(raw), nil
				}
				return nil, os.ErrNotExist
			}
			// Another program takes the address while inbaid is stopped.
			h.portTaken = func(string) bool { return tc.taken && slices.Contains(f.calls, "sudo systemctl stop inbaid") }
			useServiceHost(t, h)
			var stdout, stderr bytes.Buffer
			code := run([]string{"service", "install", "--config", serviceTestConfig(t, srv.URL)}, &stdout, &stderr, noEnv)
			if code != 1 || stdout.Len() != 0 || asked {
				t.Fatalf("exit %d, asked %v: %s", code, asked, stdout.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr lacks %q:\n%s", want, stderr.String())
				}
			}
			if got := f.calledAfter(t, cmp.Or(tc.after, enable)); got != tc.calls {
				t.Errorf("commands:\n%s\nwant:\n%s", got, tc.calls)
			}
			for file, want := range tc.old {
				if f.files[file] != want {
					t.Errorf("%s holds %q, want %q", file, f.files[file], want)
				}
			}
		})
	}
}

// Ctrl-C also ends a tee that reads the output. The test runs itself again, because only a write
// to the standard output of a process sends it SIGPIPE.
func TestInstallServiceUndoesTheMoveWhenItsOutputIsClosed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no SIGPIPE")
	}
	const resultFile = "INBAI_TEST_CLOSED_OUTPUT"
	result := os.Getenv(resultFile)
	if result == "" {
		result = filepath.Join(t.TempDir(), "calls")
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Close()
		defer func() { _ = w.Close() }()
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
		cmd.Env = append(os.Environ(), resultFile+"="+result)
		cmd.Stdout = w
		_ = cmd.Run() // The test framework can end on the closed output after the install.
		raw, err := os.ReadFile(result)
		if err != nil || !strings.HasSuffix(string(raw), "sudo systemctl daemon-reload\nsudo systemctl start inbaid") {
			t.Fatalf("the old units are not back: %v\n%s", err, raw)
		}
		return
	}
	f := &fakeRun{fail: map[string]error{"restart inbaid.socket": errors.New("exit status 1")}}
	h := fakeServiceHostValue("linux", f)
	h.readFile = func(p string) ([]byte, error) {
		if p == serviceUnitPath {
			return []byte("old unit"), nil
		}
		return nil, os.ErrNotExist
	}
	useServiceHost(t, h)
	_, _ = installService(context.Background(), serviceOptions{ConfigPath: serviceTestConfig(t, "")}, os.Stdout)
	if err := os.WriteFile(result, []byte(strings.Join(f.calls, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInstallServiceSaysWhenTheUndoFailsToo(t *testing.T) {
	f := &fakeRun{fail: map[string]error{"systemctl start inbaid": errors.New("exit status 1")}}
	h := fakeServiceHostValue("linux", f)
	h.readFile = func(p string) ([]byte, error) {
		if p == serviceUnitPath {
			return []byte("old unit"), nil
		}
		return nil, os.ErrNotExist
	}
	useServiceHost(t, h)
	_, err := installService(context.Background(), serviceOptions{ConfigPath: serviceTestConfig(t, "")}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "not back completely, and inbaid may be stopped: sudo systemctl start inbaid failed") {
		t.Fatalf("error %v", err)
	}
}

// The move is undone too when the note in the lock file cannot be cleared.
func TestInstallServiceUndoesTheMoveWhenTheNoteStays(t *testing.T) {
	cfg := serviceTestConfig(t, "")
	f := &fakeRun{}
	h := fakeServiceHostValue("linux", f)
	useServiceHost(t, h)
	p, err := h.plan(serviceOptions{ConfigPath: cfg})
	if err != nil {
		t.Fatal(err)
	}
	lock, err := config.TakeLock(cfg)
	if err != nil {
		t.Fatal(err)
	}
	lock.Release() // so the note cannot be written
	p.buildSteps("staged")
	err = h.apply(context.Background(), p, lock, serviceBefore{files: map[string][]byte{serviceUnitPath: []byte("old unit")}, active: true}, false, t.TempDir(), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "The units from before are back, and inbaid is started") {
		t.Fatalf("error %v", err)
	}
	if last := f.calls[len(f.calls)-1]; last != "sudo systemctl start inbaid" {
		t.Fatalf("ran %v", f.calls)
	}
}

func TestInstallServiceSaysToRestartMCPServersAtANewAddress(t *testing.T) {
	srv := healthServer(t, 0)
	addr := strings.TrimPrefix(srv.URL, "http://")
	for _, tc := range []struct {
		before string
		told   bool
	}{{"", false}, {renderSocketDropIn(addr), false}, {renderSocketDropIn(inbaidUpstream), true}} {
		h := fakeServiceHostValue("linux", &fakeRun{})
		h.readFile = func(p string) ([]byte, error) {
			if tc.before != "" && p == socketDropIn {
				return []byte(tc.before), nil
			}
			return nil, os.ErrNotExist
		}
		useServiceHost(t, h)
		var out bytes.Buffer
		if _, err := installService(context.Background(), serviceOptions{ConfigPath: serviceTestConfig(t, srv.URL)}, &out); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(out.String(), "Restart every running inbai mcp serve, so it uses "+srv.URL); got != tc.told {
			t.Errorf("before %q: %s", tc.before, out.String())
		}
	}
}

// inbaid that waits for its next try is a running service.
func TestInstallServiceStartsACrashedInbaidAgainAfterAFailedMove(t *testing.T) {
	f := &fakeRun{
		exact: map[string]string{"systemctl is-active inbaid": "activating\n"},
		fail:  map[string]error{"is-active": errors.New("exit status 3"), "restart inbaid.socket": errors.New("exit status 1")},
	}
	h := fakeServiceHostValue("linux", f)
	h.readFile = func(string) ([]byte, error) { return []byte("old"), nil }
	useServiceHost(t, h)
	_, err := installService(context.Background(), serviceOptions{ConfigPath: serviceTestConfig(t, "")}, io.Discard)
	if last := f.calls[len(f.calls)-1]; err == nil || last != "sudo systemctl start inbaid" {
		t.Fatalf("error %v, ran %v", err, f.calls)
	}
}

// service install is how a person starts inbaid again, so a note goes away with its last step.
func TestInstallServiceClearsTheNoteAtTheEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("nothing locks the file on Windows")
	}
	srv := healthServer(t, 0)
	cfg := serviceTestConfig(t, srv.URL)
	lock, err := config.TakeLock(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.SetNote(stalwartNote); err != nil {
		t.Fatal(err)
	}
	lock.Release()
	notes := map[string]string{}
	f := &fakeRun{onCall: func(call string) {
		raw, _ := os.ReadFile(config.LockPath(cfg))
		notes[call] = strings.TrimSpace(string(raw))
		if reason, err := config.CheckLock(cfg); strings.HasPrefix(call, "sudo ") && (reason == "" || err != nil) {
			t.Errorf("the lock is free during %q: %v", call, err)
		}
	}}
	useServiceHost(t, fakeServiceHostValue("linux", f))
	if _, err := installService(context.Background(), serviceOptions{ConfigPath: cfg}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if notes["sudo systemctl restart inbaid.socket"] != stalwartNote || notes["sudo systemctl start inbaid"] != "" {
		t.Fatalf("notes %v", notes)
	}
	if reason, err := config.CheckLock(cfg); reason != "" || err != nil {
		t.Fatalf("after: %q %v", reason, err)
	}
}

func TestInstallServiceWaitsForNoOtherCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("nothing locks the file on Windows")
	}
	cfg := serviceTestConfig(t, "")
	lock, err := config.TakeLock(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	f := &fakeRun{}
	useServiceHost(t, fakeServiceHostValue("linux", f))
	if _, err := installService(context.Background(), serviceOptions{ConfigPath: cfg}, io.Discard); err == nil || !strings.Contains(err.Error(), config.ErrLocked.Error()) {
		t.Fatalf("error %v", err)
	}
	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "sudo ") }) {
		t.Fatalf("ran %v", f.calls)
	}
}

func TestCheckSocket(t *testing.T) {
	const (
		held    = "127.0.0.1:8787"
		install = "Run inbai service install. If the service is not in use any more, run inbai service uninstall"
		another = "To use another inbaid, give its https address, or run it and inbai on a host without this service"
		moved   = another + ". If you changed apiUrl of the service, run inbai service install"
		uses    = "The service uses " + held + ". "
		down    = "The socket of the service is not active. If you want the inbaid of the service, run inbai service status to see its state. "
		stopped = "ActiveState=inactive\nListen=" + held + " (Stream)\n"
		notHeld = "ActiveState=active\nListen=127.0.0.1:1 (Stream)\n"
	)
	dir := t.TempDir()
	own, second, none := filepath.Join(dir, "config.json"), filepath.Join(dir, "second.json"), filepath.Join(dir, "none.json")
	for _, p := range []string{own, second} {
		writeStored(t, p, storedConfig{File: config.File{Domain: "example.com"}})
	}
	for _, tc := range []struct {
		name, base string
		installed  bool
		shown      string
		service    string // the config of the service that this user can see
		config     string // the config in use
		want       string // what the message says to do, or nothing when the address is fine
	}{
		{"held, in capitals", "HTTP://" + held, true, heldBySystemd(held), own, own, ""},
		{"no config, not active", "http://" + held, true, stopped, own, "", down + another},
		{"not active, in capitals", "HTTP://" + held, true, "ActiveState=inactive\n", own, own, install},
		{"no service here", "http://" + held, false, "", "", own, ""},
		{"held", "http://" + held, true, heldBySystemd(held), own, own, ""},
		{"held, with another config", "http://" + held, true, heldBySystemd(held), own, second, ""},
		{"held on ::1", "http://[::1]:8787", true, heldBySystemd("[::1]:8787"), own, own, ""},
		{"not active", "http://" + held, true, stopped, own, own, install},
		{"no socket unit", "http://" + held, true, "ActiveState=inactive\n", own, own, install},
		{"the service has a new apiUrl", "http://127.0.0.1:9000", true, heldBySystemd(held), own, own, install},
		{"another port", "http://127.0.0.1:9000", true, heldBySystemd(held), own, second, uses + another},
		{"no port", "http://127.0.0.1", true, heldBySystemd(held), own, second, uses + another},
		{"a new config", "http://127.0.0.1:9000", true, heldBySystemd(held), own, none, uses + another},
		{"another config, not active", "http://127.0.0.1:9000", true, stopped, own, second, down + another},
		{"the address of the service in another config, not active", "http://" + held, true, stopped, own, second, down + another},
		{"another config, and nothing is open for the service", "http://127.0.0.1:9000", true, notHeld, own, second, another},
		{"a config that this user cannot see", "http://127.0.0.1:9000", true, heldBySystemd(held), "", second, uses + moved},
		{"a config that this user cannot see, not active", "http://" + held, true, stopped, "", second, down + moved},
		{"https", "https://inbai.example.com", true, "", own, second, ""},
		{"another host", "http://10.0.0.5:8787", true, "", own, second, ""},
	} {
		f := &fakeRun{exact: map[string]string{showSocket: tc.shown, showConfig: "Environment=INBAI_CONFIG=" + own + "\n"}}
		h := fakeServiceHostValue("linux", f)
		h.isFile = func(p string) bool { return tc.installed && p == serviceUnitPath || p != "" && p == tc.service }
		h.rootListens = func(addr string) bool { return addr != "127.0.0.1:1" }
		useServiceHost(t, h)
		got := ""
		if err := checkSocket(context.Background(), tc.base, tc.config); err != nil {
			got = err.Error()
		}
		want := tc.want
		if want != "" {
			want = "the inbaid service is installed on this host, but systemd does not hold the address of " + tc.base + " for it (inbaid.socket). Nothing was sent there. " + want
		} else if countCalls(f, "systemctl") > 1 {
			t.Errorf("%s: ran %v", tc.name, f.calls)
		}
		if got != want {
			t.Errorf("%s: %q, want %q", tc.name, got, want)
		}
	}
}

// The config in use changes only what the message says to do, never which addresses are refused.
func TestCheckSocketRefusesTheSameAddressesForEveryConfig(t *testing.T) {
	const held = "127.0.0.1:8787"
	dir := t.TempDir()
	own, second := filepath.Join(dir, "config.json"), filepath.Join(dir, "second.json")
	for _, p := range []string{own, second} {
		writeStored(t, p, storedConfig{File: config.File{Domain: "example.com"}})
	}
	addresses := []struct {
		base    string
		refused bool // when systemd holds 127.0.0.1:8787
		never   bool // not refused, whatever systemd holds
	}{
		{base: "http://" + held},
		{base: "http://" + held + "/"},
		{base: "http://localhost:8787"},
		{base: "http://127.0.0.1:9000", refused: true},
		{base: "http://localhost:9000", refused: true},
		{base: "http://127.0.0.2:8787", refused: true},
		{base: "http://[::1]:8787", refused: true},
		{base: "http://127.0.0.1", refused: true},
		{base: "http://" + held + "/api", refused: true},
		{base: "https://127.0.0.1:9000", never: true},
		{base: "https://inbai.example.com", never: true},
		{base: "http://10.0.0.5:8787", never: true},
	}
	for _, state := range []struct {
		name, shown string
		open, held  bool
	}{
		{"held", heldBySystemd(held), true, true},
		{"not active", "ActiveState=inactive\nListen=" + held + " (Stream)\n", true, false},
		{"not open", heldBySystemd(held), false, false},
		{"no socket unit", "", true, false},
	} {
		for _, visible := range []bool{true, false} {
			for _, configPath := range []string{own, second, filepath.Join(dir, "none.json"), ""} {
				h := fakeServiceHostValue("linux", &fakeRun{exact: map[string]string{showSocket: state.shown, showConfig: "Environment=INBAI_CONFIG=" + own + "\n"}})
				h.isFile = func(p string) bool { return p == serviceUnitPath || visible && p == own }
				h.rootListens = func(string) bool { return state.open }
				useServiceHost(t, h)
				for _, a := range addresses {
					err := checkSocket(context.Background(), a.base, configPath)
					if want := !a.never && (a.refused || !state.held); (err != nil) != want {
						t.Errorf("%s, config of the service visible %v, config %q: %s: %v, want refused %v", state.name, visible, filepath.Base(configPath), a.base, err, want)
					}
				}
			}
		}
	}
}

// login --url can name the address of another inbaid, which the config of the service does not have.
func TestLoginToAnotherAddressThanTheService(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.json")
	writeStored(t, cfg, storedConfig{File: config.File{Domain: "example.com", APIURL: "http://127.0.0.1:8787"}})
	f := &fakeRun{exact: map[string]string{showSocket: heldBySystemd("127.0.0.1:8787"), showConfig: "Environment=INBAI_CONFIG=" + cfg + "\n"}}
	h := fakeServiceHostValue("linux", f)
	h.isFile = func(p string) bool { return p == serviceUnitPath || p == cfg }
	useServiceHost(t, h)
	var stderr bytes.Buffer
	code := run([]string{"login", "--url", "http://127.0.0.1:9000", "--config", cfg}, io.Discard, &stderr, func(name string) string {
		return map[string]string{"INBAI_OPERATOR_TOKEN": "op-tok-0123456789abcdef0123456789abcdef"}[name]
	})
	if code != 1 || !strings.Contains(stderr.String(), "To use another inbaid") || strings.Contains(stderr.String(), "inbai service") {
		t.Errorf("exit %d: %s", code, stderr.String())
	}
}

// The lines are from /proc/net/tcp and tcp6 on a server with the socket on 127.0.0.1:8787 and
// on [::1]:8787.
func TestRootListens(t *testing.T) {
	if binary.NativeEndian.Uint16([]byte{1, 0}) != 1 {
		t.Skip("the lines are from a machine with the other byte order")
	}
	const (
		head = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
		v4   = "   0: 0100007F:2253 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 34811 1 0000000000000000 100 0 0 10 0\n"
		v6   = "   0: 00000000000000000000000001000000:2253 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 34812 1 0000000000000000 100 0 0 10 0\n"
	)
	systemd := t.TempDir()
	if err := os.Symlink("socket:[34811]", filepath.Join(systemd, "43")); err != nil {
		t.Skip(err)
	}
	ofUser := strings.NewReplacer("00000000     0 ", "00000000  1001 ").Replace
	for _, tc := range []struct {
		name, addr, tcp, tcp6 string
		want                  bool
		euid                  int
	}{
		{"IPv4", "127.0.0.1:8787", v4, "", true, 1000},
		{"IPv6", "[::1]:8787", "", v6, true, 1000},
		{"after another line", "127.0.0.1:8787", ofUser(v4) + v4, "", true, 1000},
		{"only the other family", "127.0.0.1:8787", "", v6, false, 1000},
		{"another port", "127.0.0.1:8788", v4, "", false, 1000},
		{"another address", "127.0.0.2:8787", v4, "", false, 1000},
		{"not opened by root", "127.0.0.1:8787", ofUser(v4), "", false, 1000},
		{"IPv6, not opened by root", "[::1]:8787", "", ofUser(v6), false, 1000},
		{"a connection", "127.0.0.1:8787", strings.Replace(v4, " 0A ", " 01 ", 1), "", false, 1000},
		{"nothing", "127.0.0.1:8787", "", "", false, 1000},
		{"no address", "localhost", v4, v6, false, 1000},
		{"root sees it at systemd", "127.0.0.1:8787", v4, "", true, 0},
		{"root sees it at another program", "127.0.0.1:8787", strings.Replace(v4, "34811", "34899", 1), "", false, 0},
		{"systemd is not the first", "127.0.0.1:8787", strings.Replace(v4, "34811", "34899", 1) + v4, "", true, 0},
	} {
		read := func(p string) ([]byte, error) {
			return []byte(head + map[string]string{"/proc/net/tcp": tc.tcp, "/proc/net/tcp6": tc.tcp6}[p]), nil
		}
		if got := rootListens(read, systemd, tc.euid, tc.addr); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	if rootListens(func(string) ([]byte, error) { return nil, os.ErrNotExist }, "", 1000, "127.0.0.1:8787") {
		t.Error("without the list")
	}
}

// Every command that sends a token or a client secret asks for the socket first.
func TestCredentialsGoOnlyToTheSocket(t *testing.T) {
	const token = "op-tok-0123456789abcdef0123456789abcdef"
	env := func(pairs ...string) func(string) string {
		return func(k string) string {
			if i := slices.Index(pairs, k); i >= 0 {
				return pairs[i+1]
			}
			return ""
		}
	}
	envToken := env("INBAI_OPERATOR_TOKEN", token)
	envClient := env("INBAI_CLIENT_ID", "id", "INBAI_CLIENT_SECRET", "s3cret")
	for _, held := range []bool{true, false} {
		sent := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "Bearer "+token || r.URL.Path == "/oauth/token" {
				sent++
			}
			writeAPIJSON(w, map[string]any{"access_token": token, "days": 30, "inboxes": []any{}, "messages": []any{}, "enabled": false})
		}))
		defer srv.Close()
		f := &fakeRun{exact: map[string]string{}}
		if held {
			f.exact[showSocket] = heldBySystemd(strings.TrimPrefix(srv.URL, "http://"))
		}
		h := fakeServiceHostValue("linux", f)
		cfg := filepath.Join(t.TempDir(), "config.json")
		f.exact[showConfig] = "Environment=INBAI_CONFIG=" + cfg + "\n"
		h.isFile = func(p string) bool { return p == serviceUnitPath || p == cfg }
		useServiceHost(t, h)
		writeStored(t, cfg, storedConfig{File: config.File{Domain: "example.com", APIURL: srv.URL, OperatorToken: token}})
		mcpIn := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_messages","arguments":{"inbox":"inbox-a"}}}`
		for _, tc := range []struct {
			name string
			run  func(stderr io.Writer) int
		}{
			{"stored token", func(stderr io.Writer) int {
				return run([]string{"inbox", "list", "--config", cfg}, io.Discard, stderr, noEnv)
			}},
			{"token from the environment", func(stderr io.Writer) int {
				return run([]string{"inbox", "list", "--config", cfg}, io.Discard, stderr, envToken)
			}},
			{"login", func(stderr io.Writer) int {
				return run([]string{"login", "--url", srv.URL, "--config", filepath.Join(t.TempDir(), "config.json")}, io.Discard, stderr, envToken)
			}},
			{"mcp", func(stderr io.Writer) int {
				return mcpCmd([]string{"serve", "--config", cfg}, strings.NewReader(mcpIn), io.Discard, stderr, noEnv)
			}},
			{"mcp from the environment", func(stderr io.Writer) int {
				return mcpCmd([]string{"serve", "--config", cfg}, strings.NewReader(mcpIn), io.Discard, stderr, envToken)
			}},
			{"mcp with an access token", func(stderr io.Writer) int {
				return mcpCmd([]string{"serve", "--config", cfg}, strings.NewReader(mcpIn), io.Discard, stderr, env("INBAI_ACCESS_TOKEN", token))
			}},
			{"mcp with a client secret", func(stderr io.Writer) int {
				return mcpCmd([]string{"serve", "--config", cfg}, strings.NewReader(mcpIn), io.Discard, stderr, envClient)
			}},
			{"client secret", func(stderr io.Writer) int {
				return run([]string{"inbox", "list", "--config", cfg}, io.Discard, stderr, envClient)
			}},
			{"login with the same config", func(stderr io.Writer) int {
				return run([]string{"login", "--url", srv.URL + "/", "--config", cfg}, io.Discard, stderr, envToken)
			}},
			{"login with a client secret", func(stderr io.Writer) int {
				return run([]string{"login", "--url", srv.URL, "--config", filepath.Join(t.TempDir(), "config.json")}, io.Discard, stderr, envClient)
			}},
		} {
			sent, f.calls = 0, nil
			var stderr bytes.Buffer
			code := tc.run(&stderr)
			// Once at the start, and again before each request with a token.
			want, advice := 1, ""
			if held && tc.name != "login with a client secret" {
				want = 2
			}
			if !held { // It asks for the config of the service too, and login with a new config for its address.
				want, advice = 2, "Run inbai service install. If"
				if tc.name == "login" || tc.name == "login with a client secret" {
					want, advice = 3, "To use another inbaid"
				}
			}
			if n := countCalls(f, "systemctl"); n != want {
				t.Errorf("%s: asked systemd %d times, want %d", tc.name, n, want)
			}
			if held && (code != 0 || sent == 0) {
				t.Errorf("%s: exit %d, sent %d: %s", tc.name, code, sent, stderr.String())
			}
			if !held && (code == 0 || sent != 0 || !strings.Contains(stderr.String(), "systemd does not hold the address") || !strings.Contains(stderr.String(), advice)) {
				t.Errorf("%s without the socket: exit %d, sent %d: %s", tc.name, code, sent, stderr.String())
			}
		}
	}
}

func TestDoctorSaysWhenTheSocketIsMissing(t *testing.T) {
	f := &fakeRun{}
	h := fakeServiceHostValue("linux", f)
	path := serviceTestConfig(t, "")
	f.exact = map[string]string{showConfig: "Environment=INBAI_CONFIG=" + path + "\n"}
	h.isFile = func(p string) bool { return p == serviceUnitPath || p == path }
	useServiceHost(t, h)
	cfg := config.File{OperatorToken: "op-tok-0123456789abcdef0123456789abcdef"}
	got := registrationLine(context.Background(), cfg, doctorAPI{base: "http://127.0.0.1:1", configPath: path, getenv: noEnv})
	if !strings.Contains(got.Text, "systemd does not hold the address") || !strings.Contains(got.Text, "Run inbai service install. If") {
		t.Fatalf("%+v", got)
	}
}

func TestServiceUninstallRemovesTheSocket(t *testing.T) {
	const dir = "/etc/systemd/system/inbaid"
	const rm = "sudo rm -f " + dir + ".service.d/10-inbai.conf " + dir + ".service " + dir + ".socket.d/10-inbai.conf " + dir + ".socket"
	for _, tc := range []struct {
		name  string
		files []string
		want  []string
	}{
		{"service and socket", []string{serviceUnitPath, serviceDropIn, socketUnitPath, socketDropIn}, []string{
			"sudo systemctl disable --now inbaid.socket inbaid", rm,
			"sudo rmdir --ignore-fail-on-non-empty " + dir + ".service.d " + dir + ".socket.d", "sudo systemctl daemon-reload",
		}},
		{"only the socket", []string{socketUnitPath, socketDropIn}, []string{
			"sudo systemctl disable --now inbaid.socket", rm,
			"sudo rmdir --ignore-fail-on-non-empty " + dir + ".socket.d", "sudo systemctl daemon-reload",
		}},
	} {
		f := &fakeRun{}
		h := fakeServiceHostValue("linux", f)
		h.isFile = func(p string) bool { return slices.Contains(tc.files, p) }
		useServiceHost(t, h)
		var stdout, stderr bytes.Buffer
		if code := run([]string{"service", "uninstall"}, &stdout, &stderr, noEnv); code != 0 || !slices.Equal(f.calls, tc.want) {
			t.Errorf("%s: exit %d %s\n%s\nwant:\n%s", tc.name, code, stderr.String(), strings.Join(f.calls, "\n"), strings.Join(tc.want, "\n"))
		}
	}
}

// inbai upgrade runs init, so init moves a service from before the socket on every host.
func TestInitMovesAServiceWithoutTheSocket(t *testing.T) {
	health := healthServer(t, 0)
	held := heldBySystemd(strings.TrimPrefix(health.URL, "http://"))
	dir := t.TempDir()
	this, other, link := filepath.Join(dir, "config.json"), filepath.Join(dir, "production.json"), filepath.Join(dir, "linked.json")
	writeStored(t, other, storedConfig{File: config.File{Domain: "example.com"}})
	if err := os.Symlink(this, link); err != nil {
		t.Skip(err)
	}
	const (
		restart = "Restart inbaid so that it runs this version: sudo systemctl restart inbaid"
		byHand  = "Run inbaid serve to start the API server."
	)
	for _, tc := range []struct {
		name    string
		service string // its config file
		shown   string
		flags   []string
		moves   int
		next    string // of the JSON output, and the first step of the summary when it is one
	}{
		{"a service without the socket", this, "ActiveState=inactive\n", nil, 1, serviceRunsText},
		{"its config by another name", link, "ActiveState=inactive\n", nil, 1, serviceRunsText},
		{"with --no-service", this, "ActiveState=inactive\n", []string{"--no-service"}, 0, restart},
		{"the socket was turned off", this, strings.Replace(held, "=active", "=inactive", 1), nil, 1, serviceRunsText},
		{"a service with the socket", this, held, nil, 0, restart},
		{"a service of another config at another address", other, heldBySystemd(inbaidUpstream), nil, 0, byHand},
		{"a service of another config without the socket", other, "ActiveState=inactive\n", nil, 0, byHand},
		{"a config that this user cannot see", filepath.Join(dir, "none.json"), "ActiveState=inactive\n", nil, 0, byHand},
		{"no service", "", "ActiveState=inactive\n", nil, 0, byHand},
	} {
		f := &fakeRun{exact: map[string]string{
			showSocket: tc.shown, showConfig: "Environment=INBAI_CONFIG=" + tc.service + "\n",
		}}
		h := fakeServiceHostValue("linux", f)
		isFile := h.isFile
		h.isFile = func(p string) bool {
			_, err := os.Stat(p)
			return isFile(p) || tc.service != "" && p == serviceUnitPath || err == nil
		}
		tc.flags = append(tc.flags, "--api-url", health.URL, "--config", this)
		stdout := &bytes.Buffer{}
		code, stderr := serviceInit(t, h, stdout, tc.flags...)
		if code != 0 || countCalls(f, "restart inbaid.socket") != tc.moves {
			t.Errorf("%s: exit %d, ran %v\n%s", tc.name, code, f.calls, stderr.String())
		}
		if got := strings.Contains(stderr.String(), "The inbaid service: "); got != (tc.moves == 1) {
			t.Errorf("%s: stderr:\n%s", tc.name, stderr.String())
		}
		if strings.Contains(stdout.String(), "inbaid serve") != (tc.next == byHand) || strings.Contains(stdout.String(), restart) != (tc.next == restart) {
			t.Errorf("%s: stdout:\n%s", tc.name, stdout.String())
		}

		stdout.Reset()
		if code, stderr := serviceInit(t, h, stdout, append(tc.flags, "--json")...); code != 0 {
			t.Fatalf("%s: --json: exit %d: %s", tc.name, code, stderr.String())
		}
		if got := decodePayload(t, stdout)["next"]; got != tc.next {
			t.Errorf("%s: next %q, want %q", tc.name, got, tc.next)
		}
	}
}

// inbai upgrade restarts the service after init, so init says nothing about that.
func TestInitInAnUpgradeLeavesTheRestartOut(t *testing.T) {
	health := healthServer(t, 0)
	cfg := filepath.Join(t.TempDir(), "config.json")
	h := fakeServiceHostValue("linux", &fakeRun{exact: map[string]string{
		showSocket: heldBySystemd(strings.TrimPrefix(health.URL, "http://")), showConfig: "Environment=INBAI_CONFIG=" + cfg + "\n",
	}})
	h.isFile = func(p string) bool {
		_, err := os.Stat(p)
		return p == serviceUnitPath || err == nil
	}
	useServiceHost(t, h)
	recovery := fakeRecovery(t, &recoveryState{keySecret: "shown-once"})
	https := fakeHTTPS(t, func(string) int { return http.StatusOK }, nil)
	fakeCompose(t, "")
	outputs := map[string]string{}
	for _, marker := range []string{"", "1"} {
		var stdout, stderr bytes.Buffer
		code := run(dockerInitArgs(cfg, recovery, https, "--api-url", health.URL), &stdout, &stderr, func(name string) string {
			return map[string]string{upgradeRunsInitEnv: marker}[name]
		})
		if code != 0 {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		outputs[marker] = stdout.String()
	}
	if strings.Contains(outputs["1"], "Restart inbaid") || strings.Contains(outputs["1"], "inbaid serve") || !strings.Contains(outputs[""], "Restart inbaid") {
		t.Errorf("stdout in an upgrade:\n%s\nalone:\n%s", outputs["1"], outputs[""])
	}
}

// A closed terminal during the service step ends init before it makes a code that nobody sees.
func TestInitStopsWhenTheTerminalCloses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a process cannot send itself a signal on Windows")
	}
	codes := useConnectCodes(t, "code")
	f := &fakeRun{fail: map[string]error{"restart inbaid.socket": errors.New("exit status 1")}, onCall: func(call string) {
		if strings.Contains(call, "restart inbaid.socket") {
			signalSelf(t, syscall.SIGHUP)
		}
	}}
	var stdout bytes.Buffer
	code, stderr := serviceInit(t, fakeServiceHostValue("linux", f), &stdout, "--public")
	if code != 129 || *codes != 0 || !strings.Contains(stderr.String(), "init: stopped by SIGHUP. Run it again to finish.") {
		t.Fatalf("exit %d, made %d codes: %s", code, *codes, stderr.String())
	}
}

// systemd can let go of the address while inbai mcp serve runs.
func TestMCPServeSendsNothingWhenTheSocketIsGone(t *testing.T) {
	sent := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sent++
		writeAPIJSON(w, map[string]any{"messages": []any{}})
	}))
	defer srv.Close()
	f := &fakeRun{exact: map[string]string{showSocket: heldBySystemd(strings.TrimPrefix(srv.URL, "http://"))}}
	f.onCall = func(string) {
		if countCalls(f, showSocket) == 2 { // After the start and the first tool call.
			delete(f.exact, showSocket)
		}
	}
	h := fakeServiceHostValue("linux", f)
	cfg := filepath.Join(t.TempDir(), "config.json")
	writeStored(t, cfg, storedConfig{File: config.File{Domain: "example.com", APIURL: srv.URL, OperatorToken: "op-tok"}})
	f.exact[showConfig] = "Environment=INBAI_CONFIG=" + cfg + "\n"
	h.isFile = func(p string) bool { return p == serviceUnitPath || p == cfg }
	useServiceHost(t, h)
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_messages","arguments":{"inbox":"inbox-a"}}}` + "\n"
	var stdout bytes.Buffer
	_ = mcpCmd([]string{"serve", "--config", cfg}, strings.NewReader(call+call), &stdout, io.Discard, noEnv)
	if sent != 1 || !strings.Contains(stdout.String(), "systemd does not hold the address") || !strings.Contains(stdout.String(), "Run inbai service install. If") {
		t.Fatalf("sent %d requests: %s", sent, stdout.String())
	}
}

// nohup makes a process ignore SIGHUP, and that must stay so.
func TestInterruptibleKeepsAnIgnoredSignal(t *testing.T) {
	signal.Ignore(syscall.SIGHUP)
	// Only Notify ends Ignore for the tests that run after this one.
	defer func() {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGHUP)
		signal.Stop(ch)
	}()
	_, stop := interruptible(context.Background(), syscall.SIGHUP)
	defer stop()
	if !signal.Ignored(syscall.SIGHUP) {
		t.Fatal("SIGHUP is not ignored any more")
	}
}

func TestLocalhostMeansTheAddressInbaidListensOn(t *testing.T) {
	for raw, want := range map[string]string{
		"":                           config.DefaultAPIURL,
		"http://localhost:9000":      "http://127.0.0.1:9000",
		"http://LocalHost:9000/":     "http://127.0.0.1:9000/",
		"http://localhost":           "http://127.0.0.1",
		"http://[::1]:9000":          "http://[::1]:9000",
		"https://localhost:9000":     "https://localhost:9000",
		"http://localhost.example:1": "http://localhost.example:1",
	} {
		if got := apiBaseURL(raw, io.Discard); got != want {
			t.Errorf("%q: %q, want %q", raw, got, want)
		}
	}
}

func writeAPIJSON(w http.ResponseWriter, v any) {
	raw, _ := json.Marshal(v)
	_, _ = w.Write(raw)
}
