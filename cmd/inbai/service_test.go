// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/packaging/systemd"
)

const (
	fakeConfigPath = "/home/ops/.config/inbai/config.json"
	fakeInbaidPath = "/usr/local/bin/inbaid"
)

// fakeRun records the commands the service code runs. It never runs one.
type fakeRun struct {
	mu     sync.Mutex
	calls  []string
	files  map[string]string // destination of an install -> content of its source
	fail   map[string]error  // a substring of a call -> its error
	output map[string]string // a substring of a call -> what it prints
	exact  map[string]string // a whole call -> what it prints
	onCall func(call string)
}

const (
	callMove   = "move"
	callRemain = "restart"
)

// wantCalls checks the commands of an installation. The first ones only ask and need no root.
// The rest install the four files and then move inbaid to the socket, or only restart it.
func (f *fakeRun) wantCalls(t *testing.T, sudo, end string) {
	t.Helper()
	const dir = "/etc/systemd/system/inbaid"
	want := []string{
		"systemctl show --property=ActiveState,Listen inbaid.socket", "systemctl is-active inbaid",
		"systemctl is-active inbaid.socket", "systemctl is-enabled inbaid.socket", "systemctl is-enabled inbaid",
		sudo + "install -D -m 0644 <inbaid.service> " + dir + ".service",
		sudo + "install -D -m 0644 <10-inbai.conf> " + dir + ".service.d/10-inbai.conf",
		sudo + "install -D -m 0644 <inbaid.socket> " + dir + ".socket",
		sudo + "install -D -m 0644 <10-inbai-socket.conf> " + dir + ".socket.d/10-inbai.conf",
		sudo + "systemctl daemon-reload",
		sudo + "systemctl enable inbaid.socket inbaid",
	}
	if end == callMove {
		want = append(want, sudo+"systemctl stop inbaid", sudo+"systemctl restart inbaid.socket", sudo+"systemctl start inbaid")
	} else {
		want = append(want, sudo+"systemctl restart inbaid")
	}
	if !slices.Equal(f.calls, want) {
		t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(f.calls, "\n"), strings.Join(want, "\n"))
	}
}

func (f *fakeRun) run(_ context.Context, out io.Writer, name string, args ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	argv := append([]string{name}, args...)
	call := strings.Join(argv, " ")
	start := 0
	if argv[0] == "sudo" {
		start = 1
	}
	if len(argv) >= start+3 && argv[start] == "install" {
		src, dest := argv[len(argv)-2], argv[len(argv)-1]
		if raw, err := os.ReadFile(src); err == nil {
			if f.files == nil {
				f.files = map[string]string{}
			}
			f.files[dest] = string(raw)
		}
		call = strings.Replace(call, src, "<"+filepath.Base(src)+">", 1)
	}
	f.calls = append(f.calls, call)
	writef(out, "%s", f.exact[call])
	if f.onCall != nil {
		f.onCall(call)
	}
	for part, text := range f.output {
		if strings.Contains(call, part) {
			writef(out, "%s", text)
		}
	}
	for part, err := range f.fail {
		if strings.Contains(call, part) {
			return err
		}
	}
	return nil
}

// fakeServiceHostValue is a Linux host with systemd, user ops, and inbaid in /usr/local/bin.
// A nil run panics, so a test that forgets to fake the commands fails loudly.
func fakeServiceHostValue(goos string, f *fakeRun) serviceHost {
	run := func(context.Context, io.Writer, string, ...string) error { panic("a test ran a host command") }
	if f != nil {
		run = f.run
	}
	present := map[string]bool{fakeConfigPath: true, fakeInbaidPath: true, "/opt/inbai/bin/inbaid": true}
	return serviceHost{
		goos:       goos,
		hasSystemd: func() bool { return true },
		euid:       func() int { return 1000 },
		userName:   func() (string, error) { return "ops", nil },
		executable: func() (string, error) { return "/usr/local/bin/inbai", nil },
		lookPath: func(name string) (string, error) {
			switch name {
			case "sudo":
				return "/usr/bin/sudo", nil
			case "inbaid":
				return fakeInbaidPath, nil
			}
			return "", errors.New("not found")
		},
		// A config path in a test is a real temporary file, which may have backslashes
		// on Windows. The plan sees a fixed Linux path instead.
		abs: func(p string) (string, error) {
			if strings.HasSuffix(p, "config.json") {
				return fakeConfigPath, nil
			}
			return p, nil
		},
		realPath:       func(p string) (string, error) { return p, nil },
		readLink:       func(string) (string, error) { return "", os.ErrInvalid },
		homeDir:        func() (string, error) { return "/home/ops", nil },
		isFile:         func(p string) bool { return present[p] },
		readFile:       func(string) ([]byte, error) { return nil, os.ErrNotExist },
		portTaken:      func(string) bool { return false },
		rootListens:    func(string) bool { return true },
		run:            run,
		healthTimeout:  300 * time.Millisecond,
		healthInterval: 10 * time.Millisecond,
	}
}

func useServiceHost(t *testing.T, h serviceHost) {
	t.Helper()
	orig := serviceEnv
	serviceEnv = h
	t.Cleanup(func() { serviceEnv = orig })
}

// serviceTestConfig writes a config whose API URL is apiURL and returns its path.
func serviceTestConfig(t *testing.T, apiURL string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	writeStored(t, path, storedConfig{File: config.File{Domain: "example.com", APIURL: apiURL}})
	return path
}

func healthServer(t *testing.T, failFirst int32) *httptest.Server {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" || n.Add(1) <= failFirst {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRenderDropIn(t *testing.T) {
	const (
		head = "# Written by inbai service install. Running it again replaces this file.\n[Service]\nUser=ops\nEnvironment=INBAI_CONFIG=" + fakeConfigPath + "\n"
		bind = "BindReadOnlyPaths=\nBindReadOnlyPaths=-" + fakeConfigPath + "\n"
	)
	config := serviceAccess{Files: []string{fakeConfigPath}}
	for _, tc := range []struct {
		name, inbaid, addr string
		access             serviceAccess
		want               string
	}{
		{"default", fakeInbaidPath, "", config, head + bind},
		{"default address", fakeInbaidPath, "127.0.0.1:8787", config, head + bind},
		{"other program", "/opt/inbai/bin/inbaid", "", config, head + bind + "ExecStart=\nExecStart=/opt/inbai/bin/inbaid serve --config ${INBAI_CONFIG}\n"},
		{"other address", fakeInbaidPath, "127.0.0.1:9000", config, head + bind + "ExecStart=\nExecStart=" + fakeInbaidPath + " serve --config ${INBAI_CONFIG} --addr 127.0.0.1:9000\n"},
		{"nothing to show", fakeInbaidPath, "", serviceAccess{}, head + "BindReadOnlyPaths=\n"},
		{
			"several files and a socket", fakeInbaidPath, "",
			serviceAccess{Files: []string{fakeConfigPath, "/home/ops/a:b/root.crt"}, UnixSocket: true},
			head + bind + "BindReadOnlyPaths=-/home/ops/a\\:b/root.crt\nRestrictAddressFamilies=AF_UNIX\n",
		},
	} {
		if got := renderDropIn("ops", fakeConfigPath, tc.inbaid, tc.addr, tc.access); got != tc.want {
			t.Errorf("%s:\n%s\nwant:\n%s", tc.name, got, tc.want)
		}
	}
}

// The unit empties the home folders for inbaid, so the drop-in names each file
// inbaid reads there.
func TestServiceAccess(t *testing.T) {
	const home = "/home/ops"
	for _, tc := range []struct {
		name, config, inbaid string
		cfg                  config.File
		// links maps a path to what it is a link to. files are there.
		links map[string]string
		files []string
		want  serviceAccess
	}{
		{name: "config in the home folder", config: fakeConfigPath, inbaid: fakeInbaidPath, want: serviceAccess{Files: []string{fakeConfigPath}}},
		{name: "config of root", config: "/root/.config/inbai/config.json", inbaid: fakeInbaidPath, want: serviceAccess{Files: []string{"/root/.config/inbai/config.json"}}},
		{name: "config elsewhere", config: "/etc/inbai/config.json", inbaid: fakeInbaidPath},
		{name: "a name that only starts like a home folder", config: "/homes/ops/config.json", inbaid: fakeInbaidPath},
		{
			name: "program in the home folder", config: fakeConfigPath, inbaid: "/home/ops/.local/bin/inbaid",
			want: serviceAccess{Files: []string{fakeConfigPath, "/home/ops/.local/bin/inbaid"}},
		},
		{
			name: "config elsewhere is a link into the home folder", config: "/etc/inbai/config.json", inbaid: fakeInbaidPath,
			links: map[string]string{"/etc/inbai/config.json": "/home/ops/config.json"},
			want:  serviceAccess{Files: []string{"/home/ops/config.json"}},
		},
		{
			name: "home folders on another disk", config: "/data/home/ops/config.json", inbaid: fakeInbaidPath,
			links: map[string]string{"/home": "/data/home"},
			want:  serviceAccess{Files: []string{"/home/ops/config.json"}},
		},
		{
			name: "the same host with the short path", config: "/home/ops/config.json", inbaid: "/data/home/ops/bin/inbaid",
			links: map[string]string{"/home": "/data/home"},
			want:  serviceAccess{Files: []string{"/home/ops/config.json", "/home/ops/bin/inbaid"}},
		},
		{
			name: "home folders behind a relative link", config: "/var/home/ops/config.json", inbaid: fakeInbaidPath,
			links: map[string]string{"/home": "var/home"},
			want:  serviceAccess{Files: []string{"/home/ops/config.json"}},
		},
		{
			name: "the folder of root on another disk", config: "/data/root/config.json", inbaid: fakeInbaidPath,
			links: map[string]string{"/root": "/data/root"},
			want:  serviceAccess{Files: []string{"/root/config.json"}},
		},
		{
			name: "the runtime folder by its older name", config: "/var/run/user/1000/config.json", inbaid: fakeInbaidPath,
			links: map[string]string{"/var/run": "/run"},
			want:  serviceAccess{Files: []string{"/run/user/1000/config.json"}},
		},
		{
			name: "links that lead to a link in the home folder", config: "/etc/inbai/config.json", inbaid: "/opt/inbaid",
			links: map[string]string{
				"/etc/inbai/config.json": "/home/ops/link.json", "/home/ops/link.json": "/home/ops/.config/inbai/config.json",
				"/opt/inbaid": "/home/ops/cur/inbaid", "/home/ops/cur": "v1",
			},
			want: serviceAccess{Files: []string{"/home/ops/link.json", "/home/ops/cur/inbaid"}},
		},
		{
			name: "a folder that links into the home folder by a relative path", config: "/etc/inbai/config.json", inbaid: fakeInbaidPath,
			links: map[string]string{"/etc/inbai": "../srv/inbai", "/srv/inbai": "../home/ops/inbai"},
			want:  serviceAccess{Files: []string{"/home/ops/inbai/config.json"}},
		},
		{
			name: "links that go in a circle", config: "/etc/a", inbaid: fakeInbaidPath,
			links: map[string]string{"/etc/a": "b", "/etc/b": "a"},
		},
		{
			name: "the stack's database", config: fakeConfigPath, inbaid: fakeInbaidPath,
			cfg:   config.File{DatabaseURL: "postgres://stalwart:x@127.0.0.1:5433/inbai?sslmode=disable", StackDir: home + "/.config/inbai/stack"},
			files: []string{home + "/.pgpass"},
			want:  serviceAccess{Files: []string{fakeConfigPath}},
		},
		{
			name: "another database with a certificate", config: fakeConfigPath, inbaid: fakeInbaidPath,
			cfg:   config.File{DatabaseURL: "postgres://inbai@db.example.com/inbai?sslmode=require&passfile=%2Fhome%2Fops%2Fdb%2Fpass"},
			files: []string{home + "/.pgpass"},
			want:  serviceAccess{Files: []string{fakeConfigPath, "/home/ops/db/pass", home + "/.pgpass"}},
		},
		{
			name: "another database in the other form", config: fakeConfigPath, inbaid: fakeInbaidPath,
			cfg:  config.File{DatabaseURL: "host=db.example.com user=inbai passfile='/home/ops/db/pass' sslmode=require"},
			want: serviceAccess{Files: []string{fakeConfigPath, "/home/ops/db/pass"}},
		},
		{
			name: "a database on a Unix socket", config: fakeConfigPath, inbaid: fakeInbaidPath,
			cfg:  config.File{DatabaseURL: "host=/run/postgresql user=inbai dbname=inbai"},
			want: serviceAccess{Files: []string{fakeConfigPath}, UnixSocket: true},
		},
		{
			name: "a database on a Unix socket as an address", config: fakeConfigPath, inbaid: fakeInbaidPath,
			cfg:  config.File{DatabaseURL: "postgres:///inbai?host=/run/postgresql&user=inbai"},
			want: serviceAccess{Files: []string{fakeConfigPath}, UnixSocket: true},
		},
	} {
		h := fakeServiceHostValue("linux", nil)
		h.isFile = func(p string) bool { return slices.Contains(tc.files, p) }
		h.realPath = func(p string) (string, error) {
			for range tc.links {
				if target := tc.links[p]; target != "" {
					p = "/" + strings.TrimPrefix(target, "/")
				}
			}
			return p, nil
		}
		h.readLink = func(p string) (string, error) {
			if target := tc.links[p]; target != "" {
				return target, nil
			}
			return "", os.ErrInvalid
		}
		got := h.access(tc.config, tc.inbaid, tc.cfg)
		// The lock file stands next to the name of the config file that inbaid gets.
		lock := h.hiddenFile(config.LockPath(tc.config))
		if at := slices.Index(got.Files, lock); lock != "" && at < 0 {
			t.Errorf("%s: %v lacks %s", tc.name, got.Files, lock)
		} else if lock != "" {
			got.Files = slices.Delete(got.Files, at, at+1)
		}
		if !slices.Equal(got.Files, tc.want.Files) || got.UnixSocket != tc.want.UnixSocket {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// The unit's own defaults fit together: the config it names is the file it shows.
func TestPackagedUnitShowsItsConfig(t *testing.T) {
	unit := string(systemd.Unit)
	m := regexp.MustCompile(`(?m)^Environment=INBAI_CONFIG=(.+)$`).FindStringSubmatch(unit)
	if m == nil {
		t.Fatal("the unit has no INBAI_CONFIG")
	}
	for _, want := range []string{
		"ProtectHome=tmpfs", "BindReadOnlyPaths=-" + m[1] + "\nBindReadOnlyPaths=-" + config.LockPath(m[1]),
		"RestartSec=5", "StartLimitIntervalSec=0",
		"InaccessiblePaths=-/run/docker.sock -/run/docker -/run/containerd -/run/podman -/run/crio",
		"InaccessiblePaths=-/var/lib/lxd -/var/snap/lxd/common/lxd -/var/snap/lxd/common/lxd-user",
		"InaccessiblePaths=-/run/incus -/var/lib/incus -/run/libvirt",
		"InaccessiblePaths=-/run/cri-dockerd.sock -/run/buildkit -/run/k3s -/var/snap/multipass/common",
		"RestrictAddressFamilies=AF_INET AF_INET6",
		"ProtectProc=invisible", "SystemCallErrorNumber=EPERM", "UMask=0077",
		// In this order: the second line takes calls out of the first.
		"SystemCallFilter=@system-service\n# inbaid does not use the calls for asynchronous I/O.\nSystemCallFilter=~@aio",
	} {
		if !strings.Contains(unit, "\n"+want+"\n") {
			t.Errorf("the unit lacks %q", want)
		}
	}
	for _, want := range []string{"ListenStream=" + inbaidUpstream, "StartLimitIntervalSec=0", "TriggerLimitIntervalSec=0", "WantedBy=sockets.target"} {
		if !strings.Contains(string(systemd.Socket), "\n"+want+"\n") {
			t.Errorf("the socket lacks %q", want)
		}
	}
}

func TestCheckSystemdValueRefusesWhatSystemdReadsDifferently(t *testing.T) {
	for _, bad := range []string{"", "my user", "a\tb", "a\nb", "a%h", "a$b", `a"b`, "a'b", "a`b", `a\b`, "a\x00b"} {
		if err := checkSystemdValue("path", bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, good := range []string{"ops", "/home/ops/.config/inbai/config.json", "/opt/inbai-1.2/bin/inbaid", "deploy_user", "svc.user"} {
		if err := checkSystemdValue("path", good); err != nil {
			t.Errorf("%q refused: %v", good, err)
		}
	}
}

func TestServicePlanRefusesUnsafeNames(t *testing.T) {
	cfg := serviceTestConfig(t, "")
	cases := []struct {
		name  string
		tweak func(*serviceHost)
		opts  serviceOptions
		want  string
	}{
		{"user with a space", func(h *serviceHost) { h.userName = func() (string, error) { return "my user", nil } }, serviceOptions{ConfigPath: cfg}, "user name"},
		{"user with a percent", func(h *serviceHost) { h.userName = func() (string, error) { return "a%b", nil } }, serviceOptions{ConfigPath: cfg}, "user name"},
		{"inbaid path with a dollar", func(h *serviceHost) {
			h.isFile = func(string) bool { return true }
		}, serviceOptions{ConfigPath: cfg, Inbaid: "/opt/in$baid/inbaid"}, "inbaid path"},
		{"config path with a quote", func(h *serviceHost) {
			h.abs = func(string) (string, error) { return `/home/o"ps/config.json`, nil }
			h.isFile = func(string) bool { return true }
		}, serviceOptions{ConfigPath: cfg}, "config path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeRun{}
			h := fakeServiceHostValue("linux", f)
			tc.tweak(&h)
			useServiceHost(t, h)
			_, err := installService(context.Background(), tc.opts, io.Discard)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "escape") {
				t.Fatalf("error %v", err)
			}
			if len(f.calls) != 0 {
				t.Fatalf("ran %v", f.calls)
			}
		})
	}
}

func TestInstallServiceAsRoot(t *testing.T) {
	srv := healthServer(t, 0)
	cfg := serviceTestConfig(t, srv.URL)
	f := &fakeRun{fail: map[string]error{"is-active": errors.New("inactive")}}
	h := fakeServiceHostValue("linux", f)
	h.euid = func() int { return 0 }
	useServiceHost(t, h)
	var out bytes.Buffer
	rep, err := installService(context.Background(), serviceOptions{ConfigPath: cfg}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Installed || !rep.Healthy || rep.User != "ops" || rep.Config != fakeConfigPath || rep.Inbaid != fakeInbaidPath {
		t.Fatalf("report %+v", rep)
	}
	f.wantCalls(t, "", callMove)
	if f.files["/etc/systemd/system/inbaid.service"] != string(systemd.Unit) {
		t.Fatal("the installed unit is not the packaged unit, byte for byte")
	}
	if got := f.files["/etc/systemd/system/inbaid.service.d/10-inbai.conf"]; got != renderDropIn("ops", fakeConfigPath, fakeInbaidPath, strings.TrimPrefix(srv.URL, "http://"), serviceAccess{Files: []string{fakeConfigPath, fakeConfigPath + ".lock"}}) {
		t.Fatalf("drop-in:\n%s", got)
	}
	if f.files["/etc/systemd/system/inbaid.socket"] != string(systemd.Socket) {
		t.Fatal("the installed socket is not the packaged one, byte for byte")
	}
	if got, want := f.files["/etc/systemd/system/inbaid.socket.d/10-inbai.conf"], "[Socket]\nListenStream=\nListenStream="+strings.TrimPrefix(srv.URL, "http://")+"\n"; !strings.HasSuffix(got, want) {
		t.Fatalf("socket drop-in:\n%s", got)
	}
	if info, err := os.Stat(cfg + ".lock"); err != nil || info.Size() != 0 {
		t.Fatalf("lock file: %v %v", info, err)
	}
}

// The unit that is there names its config in a way that inbai does not read. The install
// replaces it, and a drop-in then names the config.
func TestInstallServiceOverAUnitThatNamesNoReadableConfig(t *testing.T) {
	srv := healthServer(t, 0)
	cfg := serviceTestConfig(t, srv.URL)
	f := &fakeRun{output: map[string]string{showConfig: "Environment=\n"}}
	h := fakeServiceHostValue("linux", f)
	isFile := h.isFile
	h.isFile = func(p string) bool { return p == serviceUnitPath || isFile(p) }
	useServiceHost(t, h)
	var out, errOut bytes.Buffer
	if code := run([]string{"service", "install", "--config", cfg}, &out, &errOut, noEnv); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if got := f.files["/etc/systemd/system/inbaid.service.d/10-inbai.conf"]; !strings.Contains(got, "Environment=INBAI_CONFIG="+fakeConfigPath+"\n") {
		t.Fatalf("drop-in:\n%s", got)
	}
}

func TestInstallServiceThroughSudoMovesAnActiveService(t *testing.T) {
	srv := healthServer(t, 0)
	cfg := serviceTestConfig(t, srv.URL)
	f := &fakeRun{}
	h := fakeServiceHostValue("linux", f)
	h.lookPath = func(name string) (string, error) {
		switch name {
		case "sudo":
			return "/usr/bin/sudo", nil
		case "inbaid":
			return "/opt/inbai/bin/inbaid", nil
		}
		return "", errors.New("not found")
	}
	useServiceHost(t, h)
	// is-active succeeds, so the service was running before.
	if _, err := installService(context.Background(), serviceOptions{ConfigPath: cfg, Inbaid: "/opt/inbai/bin/inbaid"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	f.wantCalls(t, "sudo ", callMove)
	if got := f.files["/etc/systemd/system/inbaid.service.d/10-inbai.conf"]; !strings.Contains(got, "ExecStart=\nExecStart=/opt/inbai/bin/inbaid serve --config ${INBAI_CONFIG} --addr 127.0.0.1:") {
		t.Fatalf("drop-in:\n%s", got)
	}
}

func TestInstallServiceFindsInbaidNextToInbai(t *testing.T) {
	cfg := serviceTestConfig(t, "")
	f := &fakeRun{}
	h := fakeServiceHostValue("linux", f)
	h.executable = func() (string, error) { return "/opt/inbai/bin/inbai", nil }
	h.lookPath = func(string) (string, error) { return "/usr/bin/sudo", nil }
	h.healthTimeout = time.Millisecond
	useServiceHost(t, h)
	rep, err := installService(context.Background(), serviceOptions{ConfigPath: cfg}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Inbaid != "/opt/inbai/bin/inbaid" {
		t.Fatalf("inbaid %q", rep.Inbaid)
	}
}

func TestInstallServiceDryRunRunsNothing(t *testing.T) {
	cfg := serviceTestConfig(t, "")
	f := &fakeRun{}
	useServiceHost(t, fakeServiceHostValue("linux", f))
	var stdout, stderr bytes.Buffer
	code := run([]string{"service", "install", "--dry-run", "--config", cfg}, &stdout, &stderr, noEnv)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if len(f.calls) != 0 {
		t.Fatalf("a dry run ran %v", f.calls)
	}
	out := stdout.String()
	for _, want := range []string{
		"[Unit]", "ExecStart=/usr/local/bin/inbaid serve", // the packaged unit
		"User=ops\n", "Environment=INBAI_CONFIG=" + fakeConfigPath, "BindReadOnlyPaths=-" + fakeConfigPath + "\n",
		"sudo install -D -m 0644 <tmp>/inbaid.service /etc/systemd/system/inbaid.service",
		"ListenStream=127.0.0.1:8787\n", "TriggerLimitIntervalSec=0\n", "BindReadOnlyPaths=-" + fakeConfigPath + ".lock\n",
		"sudo systemctl enable inbaid.socket inbaid",
		"sudo systemctl stop inbaid\n  sudo systemctl restart inbaid.socket\n  sudo systemctl start inbaid\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run output lacks %q:\n%s", want, out)
		}
	}
}

func TestInstallServiceFailsBeforeChangingAnything(t *testing.T) {
	cfg := serviceTestConfig(t, "")
	cases := []struct {
		name  string
		tweak func(*serviceHost)
		want  string
	}{
		{"missing config", func(h *serviceHost) { h.isFile = func(p string) bool { return p != fakeConfigPath } }, "run inbai init first"},
		{"missing inbaid", func(h *serviceHost) {
			h.isFile = func(p string) bool { return p == fakeConfigPath }
			h.lookPath = func(string) (string, error) { return "", errors.New("not found") }
		}, "inbaid was not found"},
		{"inbaid flag is not a file", func(h *serviceHost) { h.isFile = func(p string) bool { return p == fakeConfigPath } }, "--inbaid /nowhere/inbaid is not a file"},
		{"no systemd", func(h *serviceHost) { h.hasSystemd = func() bool { return false } }, "does not run systemd"},
		{"macOS", func(h *serviceHost) { h.goos = "darwin" }, "needs Linux with systemd; this host is darwin"},
		{"Windows", func(h *serviceHost) { h.goos = "windows" }, "this host is windows"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeRun{}
			h := fakeServiceHostValue("linux", f)
			tc.tweak(&h)
			useServiceHost(t, h)
			args := []string{"service", "install", "--config", cfg}
			if tc.name == "inbaid flag is not a file" {
				args = append(args, "--inbaid", "/nowhere/inbaid")
			}
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr, noEnv); code != 1 {
				t.Fatalf("exit %d", code)
			}
			if !strings.Contains(stderr.String(), tc.want) {
				t.Fatalf("stderr %q lacks %q", stderr.String(), tc.want)
			}
			if len(f.calls) != 0 || stdout.Len() != 0 {
				t.Fatalf("ran %v, printed %q", f.calls, stdout.String())
			}
		})
	}
}

func TestInstallServiceWithoutSudoPrintsTheRootCommands(t *testing.T) {
	cfg := serviceTestConfig(t, "")
	f := &fakeRun{}
	h := fakeServiceHostValue("linux", f)
	h.lookPath = func(name string) (string, error) {
		if name == "inbaid" {
			return fakeInbaidPath, nil
		}
		return "", errors.New("not found")
	}
	useServiceHost(t, h)
	_, err := installService(context.Background(), serviceOptions{ConfigPath: cfg}, io.Discard)
	var serr *serviceError
	if !errors.As(err, &serr) {
		t.Fatalf("error %v", err)
	}
	if !strings.HasPrefix(serr.reason, "sudo is not installed") || strings.Contains(serr.reason, "\n") {
		t.Fatalf("reason %q", serr.reason)
	}
	for _, want := range []string{"Run these as root", " /etc/systemd/system/inbaid.service\n", "/etc/systemd/system/inbaid.socket\n", "systemctl daemon-reload", "systemctl enable inbaid.socket inbaid", "systemctl stop inbaid\n  systemctl restart inbaid.socket\n  systemctl start inbaid"} {
		if !strings.Contains(serr.extra, want) {
			t.Errorf("extra lacks %q:\n%s", want, serr.extra)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("ran %v", f.calls)
	}
	// The staged files are left for the root commands. Remove them.
	line := strings.SplitN(serr.extra, "\n", 2)[0]
	dir := strings.TrimSuffix(strings.TrimPrefix(line, "Run these as root. The files are in "), ":")
	if _, err := os.Stat(filepath.Join(dir, "inbaid.service")); err != nil {
		t.Fatalf("staged unit: %v", err)
	}
	if _, err := os.Stat(cfg + ".lock"); err != nil {
		t.Fatalf("the unit needs the lock file: %v", err)
	}
	_ = os.RemoveAll(dir)
}

func TestInstallServiceNoPromptNeedsPasswordlessSudo(t *testing.T) {
	cfg := serviceTestConfig(t, "")
	f := &fakeRun{fail: map[string]error{"sudo -n true": errors.New("exit status 1")}}
	useServiceHost(t, fakeServiceHostValue("linux", f))
	_, err := installService(context.Background(), serviceOptions{ConfigPath: cfg, NoPrompt: true}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "password") {
		t.Fatalf("error %v", err)
	}
	if strings.Join(f.calls, "|") != "sudo -n true" {
		t.Fatalf("ran %v", f.calls)
	}
}

func TestInstallServiceStopsAtTheFirstFailedCommand(t *testing.T) {
	cfg := serviceTestConfig(t, "")
	f := &fakeRun{fail: map[string]error{"daemon-reload": errors.New("exit status 1")}}
	useServiceHost(t, fakeServiceHostValue("linux", f))
	_, err := installService(context.Background(), serviceOptions{ConfigPath: cfg}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "sudo systemctl daemon-reload failed") {
		t.Fatalf("error %v", err)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "sudo systemctl enable") {
			t.Fatalf("ran %q after a failure", c)
		}
	}
}

func TestInstallServiceWaitsForHealth(t *testing.T) {
	srv := healthServer(t, 3)
	cfg := serviceTestConfig(t, srv.URL)
	h := fakeServiceHostValue("linux", &fakeRun{})
	h.healthTimeout = 5 * time.Second
	useServiceHost(t, h)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"service", "install", "--config", cfg}, &stdout, &stderr, noEnv); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "answers at "+srv.URL+"/healthz") || !strings.Contains(stdout.String(), "starts at boot") {
		t.Fatalf("stdout %q", stdout.String())
	}
}

func TestInstallServiceHealthTimeoutExitsOne(t *testing.T) {
	srv := healthServer(t, 1<<20)
	cfg := serviceTestConfig(t, srv.URL)
	useServiceHost(t, fakeServiceHostValue("linux", &fakeRun{}))
	var stdout, stderr bytes.Buffer
	code := run([]string{"service", "install", "--config", cfg}, &stdout, &stderr, noEnv)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(stderr.String(), "journalctl -u inbaid -e") {
		t.Fatalf("stderr %q", stderr.String())
	}
}

func TestInstallServiceJSON(t *testing.T) {
	srv := healthServer(t, 0)
	cfg := serviceTestConfig(t, srv.URL)
	useServiceHost(t, fakeServiceHostValue("linux", &fakeRun{}))
	var stdout, stderr bytes.Buffer
	if code := run([]string{"service", "install", "--json", "--config", cfg}, &stdout, &stderr, noEnv); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	var got serviceReport
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("json %q: %v", stdout.String(), err)
	}
	if !got.Installed || !got.Healthy || got.User != "ops" || got.Unit != "/etc/systemd/system/inbaid.service" || got.APIURL != srv.URL {
		t.Fatalf("report %+v", got)
	}
}

func TestServiceUninstall(t *testing.T) {
	f := &fakeRun{}
	h := fakeServiceHostValue("linux", f)
	h.isFile = func(p string) bool { return p == "/etc/systemd/system/inbaid.service" }
	useServiceHost(t, h)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"service", "uninstall"}, &stdout, &stderr, noEnv); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	want := []string{
		"sudo systemctl disable --now inbaid",
		"sudo rm -f /etc/systemd/system/inbaid.service.d/10-inbai.conf /etc/systemd/system/inbaid.service /etc/systemd/system/inbaid.socket.d/10-inbai.conf /etc/systemd/system/inbaid.socket",
		"sudo rmdir --ignore-fail-on-non-empty /etc/systemd/system/inbaid.service.d",
		"sudo systemctl daemon-reload",
	}
	if strings.Join(f.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("commands:\n%s", strings.Join(f.calls, "\n"))
	}
	// A dry run runs nothing.
	f.calls = nil
	if code := run([]string{"service", "uninstall", "--dry-run"}, &stdout, &stderr, noEnv); code != 0 || len(f.calls) != 0 {
		t.Fatalf("dry run: exit %d, ran %v", code, f.calls)
	}
}

func TestServiceStatus(t *testing.T) {
	srv := healthServer(t, 0)
	cfg := serviceTestConfig(t, srv.URL)
	useServiceHost(t, fakeServiceHostValue("linux", &fakeRun{}))
	var stdout, stderr bytes.Buffer
	// The fake prints nothing, so systemctl's answer is empty and the service is not active.
	if code := run([]string{"service", "status", "--config", cfg}, &stdout, &stderr, noEnv); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(stdout.String(), srv.URL+"/healthz: ok") {
		t.Fatalf("stdout %q", stdout.String())
	}
}

func TestServiceStatusShowsTheSocket(t *testing.T) {
	for _, tc := range []struct {
		inbaid, socket string
		listens        bool
		code           int
		want           string
	}{
		{"active", "active", true, 0, "/healthz: ok"},
		{"active", "inactive", false, 1, "/healthz: ok"},
		{"inactive", "active", true, 1, "/healthz: not asked"},
		{"activating", "active", true, 1, "/healthz: not asked"},
		{"active", "active", false, 1, "inbaid.socket: active, but not on 127.0.0.1:"},
	} {
		asked := false
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
		defer srv.Close()
		h := fakeServiceHostValue("linux", &fakeRun{output: map[string]string{
			"is-active inbaid.socket": tc.socket + "\n", "is-enabled inbaid": "enabled\n",
		}, exact: map[string]string{
			"systemctl is-active inbaid": tc.inbaid + "\n", showSocket: heldBySystemd(strings.TrimPrefix(srv.URL, "http://")),
		}})
		h.rootListens = func(string) bool { return tc.listens }
		useServiceHost(t, h)
		var stdout, stderr bytes.Buffer
		code := run([]string{"service", "status", "--config", serviceTestConfig(t, srv.URL)}, &stdout, &stderr, noEnv)
		out := stdout.String()
		if code != tc.code || !strings.Contains(out, "inbaid.socket: "+tc.socket) || !strings.Contains(out, tc.want) {
			t.Errorf("%+v: exit %d:\n%s", tc, code, out)
		}
		if asked == strings.Contains(out, "not asked") {
			t.Errorf("%+v: asked inbaid %v:\n%s", tc, asked, out)
		}
	}
}

func TestUnitConfigReadsTheConfigThatExecStartNames(t *testing.T) {
	execLine := func(argv string) string {
		return "ExecStart={ path=/usr/local/bin/inbaid ; argv[]=" + argv + " ; ignore_errors=no ; start_time=[n/a] ; stop_time=[n/a] ; pid=0 ; code=(null) ; status=0/0 }\n"
	}
	for _, tc := range []struct {
		name      string
		installed bool
		shown     string
		want      string
		wantErr   error
	}{
		{
			name: "packaged unit", installed: true,
			shown: "Environment=INBAI_CONFIG=" + fakeConfigPath + "\nEnvironmentFiles=\n" +
				execLine("/usr/local/bin/inbaid serve --config ${INBAI_CONFIG}"),
			want: fakeConfigPath,
		},
		{
			name: "drop-in with --config overrides INBAI_CONFIG", installed: true,
			shown: "Environment=INBAI_CONFIG=" + fakeConfigPath + "\nEnvironmentFiles=\n" +
				execLine("/usr/local/bin/inbaid serve --config /etc/inbai/config.json"),
			want: "/etc/inbai/config.json",
		},
		{
			name: "drop-in with --config= overrides INBAI_CONFIG and EnvironmentFiles", installed: true,
			shown: "Environment=INBAI_CONFIG=" + fakeConfigPath + "\nEnvironmentFiles=/etc/default/inbaid (ignore_errors=no)\n" +
				execLine("/usr/local/bin/inbaid serve --config=/x"),
			want: "/x",
		},
		{
			name: "no --config in ExecStart falls back to INBAI_CONFIG", installed: true,
			shown: "Environment=INBAI_LISTEN_ADDR=127.0.0.1:8787 INBAI_CONFIG=/etc/inbai/config.json\nEnvironmentFiles=\n" +
				execLine("/usr/local/bin/inbaid serve --addr 127.0.0.1:9000"),
			want: "/etc/inbai/config.json",
		},
		{
			name: "multiple ExecStart entries use the last active argv", installed: true,
			shown: "Environment=\nEnvironmentFiles=\n" +
				execLine("/usr/local/bin/inbaid serve --config /etc/inbai/first.json") +
				execLine("/usr/local/bin/inbaid serve --config /etc/inbai/second.json"),
			want: "/etc/inbai/second.json",
		},
		{
			name: "quoted path with space in Environment", installed: true,
			shown: "Environment=\"INBAI_CONFIG=/srv/my mail/config.json\"\nEnvironmentFiles=\n" +
				execLine("/usr/local/bin/inbaid serve --config ${INBAI_CONFIG}"),
			want: "/srv/my mail/config.json",
		},
		{
			name: "quoted path with space in ExecStart", installed: true,
			shown: "Environment=\nEnvironmentFiles=\n" +
				execLine(`/usr/local/bin/inbaid serve --config "/srv/my mail/config.json"`),
			want: "/srv/my mail/config.json",
		},
		{
			name: "escaped space in ExecStart", installed: true,
			shown: "Environment=\nEnvironmentFiles=\n" +
				execLine(`/usr/local/bin/inbaid serve --config=/srv/my\ mail/config.json`),
			want: "/srv/my mail/config.json",
		},
		{
			name: "EnvironmentFiles set without concrete --config", installed: true,
			shown: "Environment=INBAI_CONFIG=" + fakeConfigPath + "\nEnvironmentFiles=/etc/default/inbaid (ignore_errors=no)\n" +
				execLine("/usr/local/bin/inbaid serve --config ${INBAI_CONFIG}"),
			wantErr: errNoUnitConfig,
		},
		{
			name: "no --config and no INBAI_CONFIG", installed: true,
			shown: "Environment=INBAI_LISTEN_ADDR=127.0.0.1:8787\nEnvironmentFiles=\n" +
				execLine("/usr/local/bin/inbaid serve"),
			wantErr: errNoUnitConfig,
		},
		{
			name: "unquoted path with space in Environment", installed: true,
			shown: "Environment=INBAI_CONFIG=/srv/my mail/config.json\nEnvironmentFiles=\n" +
				execLine("/usr/local/bin/inbaid serve --config ${INBAI_CONFIG}"),
			wantErr: errNoUnitConfig,
		},
		{
			name: "unquoted path with space in ExecStart", installed: true,
			shown: "Environment=\nEnvironmentFiles=\n" +
				execLine("/usr/local/bin/inbaid serve --config /srv/my mail/config.json"),
			wantErr: errNoUnitConfig,
		},
		{
			name: "another variable in --config", installed: true,
			shown: "Environment=INBAI_CONFIG=" + fakeConfigPath + "\nEnvironmentFiles=\n" +
				execLine("/usr/local/bin/inbaid serve --config ${OTHER_CONFIG}"),
			wantErr: errNoUnitConfig,
		},
		{
			name:      "no unit",
			installed: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeRun{exact: map[string]string{showConfig: tc.shown}}
			h := fakeServiceHostValue("linux", f)
			h.isFile = func(p string) bool { return tc.installed && p == serviceUnitPath }
			got, err := h.unitConfig(context.Background())
			if !errors.Is(err, tc.wantErr) || got != tc.want {
				t.Fatalf("got (%q, %v), want (%q, %v)", got, err, tc.want, tc.wantErr)
			}
			if !tc.installed && len(f.calls) != 0 {
				t.Fatalf("called %v without a unit", f.calls)
			}
		})
	}
}

func TestInstallServiceListensWhereTheAPIURLSays(t *testing.T) {
	for _, tc := range []struct {
		apiURL   string
		wantAddr string
	}{
		{"http://127.0.0.1:9100", "127.0.0.1:9100"},
		{"http://localhost:9100", "127.0.0.1:9100"},
		{"http://[::1]:9100", "[::1]:9100"},
		{"http://127.0.0.1:8787", ""},
		{"https://api.example.com", ""},
		{"http://10.0.0.5:9100", ""},
		{"http://127.0.0.1", ""},
	} {
		f := &fakeRun{}
		h := fakeServiceHostValue("linux", f)
		useServiceHost(t, h)
		p, err := h.plan(serviceOptions{ConfigPath: serviceTestConfig(t, tc.apiURL)})
		if err != nil {
			t.Fatal(err)
		}
		dropIn, socket := p.Files[1].text, p.Files[3].text
		if got := strings.Contains(dropIn, " --addr "); got != (tc.wantAddr != "") {
			t.Errorf("%s: drop-in:\n%s", tc.apiURL, dropIn)
		}
		if tc.wantAddr != "" && !strings.Contains(dropIn, " serve --config ${INBAI_CONFIG} --addr "+tc.wantAddr+"\n") {
			t.Errorf("%s: drop-in:\n%s", tc.apiURL, dropIn)
		}
		if want := cmp.Or(tc.wantAddr, "127.0.0.1:8787"); !strings.HasSuffix(socket, "\nListenStream=\nListenStream="+want+"\n") {
			t.Errorf("%s: socket drop-in:\n%s", tc.apiURL, socket)
		}
	}
}
