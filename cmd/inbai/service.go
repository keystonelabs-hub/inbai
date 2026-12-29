// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/packaging/systemd"
)

const (
	serviceName    = "inbaid"
	socketName     = serviceName + ".socket"
	serviceUnitDir = "/etc/systemd/system"
	// defaultInbaidPath is the ExecStart path the packaged unit already has.
	defaultInbaidPath = "/usr/local/bin/inbaid"
	// serviceLogCommand reads the service's log.
	serviceLogCommand = "journalctl -u inbaid -e"
	// serviceInstallCommand is the command init points to when it did not install the service.
	serviceInstallCommand = "inbai service install"
)

var (
	serviceUnitPath  = serviceUnitDir + "/" + serviceName + ".service"
	serviceDropInDir = serviceUnitPath + ".d"
	serviceDropIn    = serviceDropInDir + "/10-inbai.conf"

	socketUnitPath  = serviceUnitDir + "/" + socketName
	socketDropInDir = socketUnitPath + ".d"
	socketDropIn    = socketDropInDir + "/10-inbai.conf"
)

// serviceHost is everything the service commands ask of the machine. Tests replace
// serviceEnv, so no test runs a command or looks at the real host.
type serviceHost struct {
	goos string
	// hasSystemd reports whether systemd runs as the init system.
	hasSystemd func() bool
	// euid is the effective user id, or -1 where there is none.
	euid       func() int
	userName   func() (string, error)
	executable func() (string, error)
	lookPath   func(string) (string, error)
	abs        func(string) (string, error)
	// realPath follows every symbolic link in a path.
	realPath func(string) (string, error)
	// readLink returns what a symbolic link names, and an error for anything else.
	readLink func(string) (string, error)
	homeDir  func() (string, error)
	isFile   func(string) bool
	readFile func(string) ([]byte, error)
	// portTaken reports whether a program listens on addr.
	portTaken func(addr string) bool
	// rootListens reports whether a socket that root opened listens on addr. When this user is
	// root, systemd must have it open.
	rootListens func(addr string) bool
	// run runs a command with its output, and with the terminal on stdin so sudo can prompt.
	run func(ctx context.Context, out io.Writer, name string, args ...string) error

	healthTimeout  time.Duration
	healthInterval time.Duration
}

var serviceEnv = defaultServiceHost()

func defaultServiceHost() serviceHost {
	return serviceHost{
		goos: runtime.GOOS,
		hasSystemd: func() bool {
			info, err := os.Stat("/run/systemd/system")
			return err == nil && info.IsDir()
		},
		euid: os.Geteuid,
		userName: func() (string, error) {
			u, err := user.Current()
			if err != nil {
				return "", err
			}
			return u.Username, nil
		},
		executable: os.Executable,
		lookPath:   exec.LookPath,
		abs:        filepath.Abs,
		realPath:   filepath.EvalSymlinks,
		readLink:   os.Readlink,
		homeDir:    os.UserHomeDir,
		isFile: func(path string) bool {
			info, err := os.Stat(path)
			return err == nil && info.Mode().IsRegular()
		},
		readFile: os.ReadFile,
		portTaken: func(addr string) bool {
			l, err := net.Listen("tcp", addr)
			if err == nil {
				_ = l.Close()
			}
			return errors.Is(err, syscall.EADDRINUSE)
		},
		rootListens: func(addr string) bool { return rootListens(os.ReadFile, "/proc/1/fd", os.Geteuid(), addr) },
		run: func(ctx context.Context, out io.Writer, name string, args ...string) error {
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Stdin = os.Stdin
			cmd.Stdout = out
			cmd.Stderr = out
			return cmd.Run()
		},
		healthTimeout:  30 * time.Second,
		healthInterval: 500 * time.Millisecond,
	}
}

// serviceError is a failure with a one-line reason. extra holds more lines that only
// inbai service install prints. init prints the reason alone.
type serviceError struct {
	reason string
	extra  string
}

func (e *serviceError) Error() string {
	if e.extra == "" {
		return e.reason
	}
	return e.reason + "\n" + e.extra
}

func serviceFail(format string, args ...any) *serviceError {
	return &serviceError{reason: fmt.Sprintf(format, args...)}
}

// serviceOptions are the inputs of an installation.
type serviceOptions struct {
	// ConfigPath is the --config value, or empty for the default path.
	ConfigPath string
	// Inbaid is the --inbaid value, or empty to look for it.
	Inbaid string
	DryRun bool
	// NoPrompt makes the installation skip when sudo would ask for a password.
	NoPrompt bool
}

// serviceStep is one command. Privileged steps get sudo in front when the user is not root.
type serviceStep struct {
	args       []string
	privileged bool
}

// serviceFile is a file an installation writes. name is its staged copy.
type serviceFile struct{ path, name, text string }

// servicePlan is what an installation writes and runs.
type servicePlan struct {
	User   string
	Config string
	Inbaid string
	APIURL string
	// Addr is the address that systemd holds for inbaid.
	Addr  string
	Files []serviceFile
	Root  bool
	// lockFor is the config path as this command opens it, for the lock file.
	lockFor string

	steps []serviceStep
	// move ends the installation when systemd does not hold Addr yet: the socket can only
	// start while inbaid is stopped. restart ends it when systemd does.
	move    []serviceStep
	restart serviceStep
}

// serviceBefore is the install that an installation finds, so it can come back.
type serviceBefore struct {
	files                map[string][]byte // by path
	active, socketActive bool
	disabled             []string // the units that do not start at boot
}

// serviceReport is the result of an installation, as JSON and as the text init summarises.
type serviceReport struct {
	Installed bool     `json:"installed"`
	Healthy   bool     `json:"healthy"`
	DryRun    bool     `json:"dryRun,omitempty"`
	User      string   `json:"user,omitempty"`
	Config    string   `json:"config,omitempty"`
	Inbaid    string   `json:"inbaid,omitempty"`
	Unit      string   `json:"unit,omitempty"`
	DropIn    string   `json:"dropIn,omitempty"`
	Socket    string   `json:"socket,omitempty"`
	APIURL    string   `json:"apiUrl,omitempty"`
	Commands  []string `json:"commands,omitempty"`
	Detail    string   `json:"detail"`

	// files are what the installation writes, for the text of a dry run.
	files []serviceFile
}

// checkSystemdValue refuses a value that systemd would read differently from how it is
// written here. It does not escape: a path with these characters is not supported.
func checkSystemdValue(what, value string) error {
	if value == "" {
		return fmt.Errorf("%s is empty", what)
	}
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("%$\"'`\\", r) {
			return fmt.Errorf("%s %q contains %q, which systemd reads as more than text and this command does not escape; use one without whitespace, %%, $, quotes, or backslashes", what, value, r)
		}
	}
	return nil
}

// serviceAccess is what inbaid needs on this host that the packaged unit does not allow.
type serviceAccess struct {
	// Files are the files to show inbaid in the folders the unit empties.
	Files []string
	// UnixSocket is true when PostgreSQL listens on a Unix socket.
	UnixSocket bool
}

// renderDropIn is the drop-in that sets what the packaged unit leaves to the host. An
// addr that is empty or inbaid's default adds no --addr.
func renderDropIn(userName, configPath, inbaid, addr string, access serviceAccess) string {
	if addr == inbaidUpstream {
		addr = ""
	}
	var b strings.Builder
	b.WriteString("# Written by inbai service install. Running it again replaces this file.\n")
	b.WriteString("[Service]\n")
	fmt.Fprintf(&b, "User=%s\n", userName)
	fmt.Fprintf(&b, "Environment=INBAI_CONFIG=%s\n", configPath)
	// An empty BindReadOnlyPaths= clears the unit's. A colon separates the source
	// from the target there, so one in a path gets a backslash. The dash lets
	// inbaid start, and say what is missing, when a file is not there.
	b.WriteString("BindReadOnlyPaths=\n")
	for _, file := range access.Files {
		fmt.Fprintf(&b, "BindReadOnlyPaths=-%s\n", strings.ReplaceAll(file, ":", `\:`))
	}
	if access.UnixSocket {
		b.WriteString("RestrictAddressFamilies=AF_UNIX\n")
	}
	if inbaid != defaultInbaidPath || addr != "" {
		// An empty ExecStart= clears the unit's, then the next line sets ours.
		b.WriteString("ExecStart=\n")
		fmt.Fprintf(&b, "ExecStart=%s serve --config ${INBAI_CONFIG}", inbaid)
		if addr != "" {
			fmt.Fprintf(&b, " --addr %s", addr)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// renderSocketDropIn is the drop-in that sets the address systemd holds. An empty
// ListenStream= clears the unit's.
func renderSocketDropIn(addr string) string {
	return "# Written by inbai service install. Running it again replaces this file.\n" +
		"[Socket]\nListenStream=\nListenStream=" + addr + "\n"
}

// checkHost fails when this host cannot run the service.
func (h serviceHost) checkHost() error {
	if h.goos != "linux" {
		return serviceFail("the inbaid service needs Linux with systemd; this host is %s. Run inbaid serve in a terminal or under your own supervisor", h.goos)
	}
	if !h.hasSystemd() {
		return serviceFail("this Linux host does not run systemd (no /run/systemd/system). Run inbaid serve under your own supervisor")
	}
	return nil
}

// findInbaid returns the absolute path of inbaid: the flag, else the file next to this
// program, else the one on PATH.
func (h serviceHost) findInbaid(flagValue string) (string, error) {
	if flagValue != "" {
		p, err := h.abs(flagValue)
		if err != nil {
			return "", serviceFail("--inbaid %s: %v", flagValue, err)
		}
		if !h.isFile(p) {
			return "", serviceFail("--inbaid %s is not a file", p)
		}
		return p, nil
	}
	if exe, err := h.executable(); err == nil {
		if sibling := path.Join(path.Dir(exe), serviceName); h.isFile(sibling) {
			return sibling, nil
		}
	}
	if found, err := h.lookPath(serviceName); err == nil {
		p, err := h.abs(found)
		if err != nil {
			return "", serviceFail("inbaid at %s: %v", found, err)
		}
		return p, nil
	}
	return "", serviceFail("inbaid was not found next to inbai or on PATH. Install it, or pass --inbaid with its path")
}

// serviceHiddenDirs are the folders the packaged unit shows empty to inbaid, by
// ProtectHome=tmpfs.
var serviceHiddenDirs = []string{"/home", "/root", "/run/user"}

// databaseFileParam finds the files a PostgreSQL address names, in both forms of address.
var databaseFileParam = regexp.MustCompile(`(?:^|[\s?&])(?:sslrootcert|sslcert|sslkey|passfile|servicefile)\s*=\s*'?([^\s&']+)`)

// access works out what inbaid needs beside the packaged unit: its config and the lock file
// next to it, its own program, and what the database address asks for.
func (h serviceHost) access(configPath, inbaid string, cfg config.File) serviceAccess {
	files := []string{configPath, config.LockPath(configPath), inbaid}
	var access serviceAccess
	// The database of init's own stack needs a TCP connection and nothing else.
	if dsn := strings.TrimSpace(cfg.DatabaseURL); dsn != "" && cfg.StackDir == "" {
		access.UnixSocket = usesUnixSocket(dsn)
		for _, m := range databaseFileParam.FindAllStringSubmatch(dsn, -1) {
			name := m[1]
			if unescaped, err := url.PathUnescape(name); err == nil && strings.Contains(dsn, "://") {
				name = unescaped
			}
			files = append(files, name)
		}
		// The driver reads these by itself when they exist.
		if home, err := h.homeDir(); err == nil {
			for _, name := range []string{".pgpass", ".pg_service.conf", ".postgresql/root.crt", ".postgresql/postgresql.crt", ".postgresql/postgresql.key"} {
				if file := path.Join(home, name); h.isFile(file) {
					files = append(files, file)
				}
			}
		}
	}
	for _, file := range files {
		if file = h.hiddenFile(file); file != "" && !slices.Contains(access.Files, file) {
			access.Files = append(access.Files, file)
		}
	}
	return access
}

// hiddenFile returns the path to show inbaid so that it can open file, or "" when the unit
// does not hide it. It follows the links on the way to file, one at a time, and stops at the
// first step in a hidden folder. systemd follows the rest when it shows that path, so a link
// such as a "current" folder can move to a new version without a new drop-in.
//
// The path starts with the folder as the unit names it. When /home is a link to /data/home,
// systemd empties /home after it has shown a path that starts with /data/home.
func (h serviceHost) hiddenFile(file string) string {
	if !path.IsAbs(file) {
		return ""
	}
	split := func(name string) []string { return strings.Split(strings.Trim(path.Clean(name), "/"), "/") }
	at, rest := "/", split(file)
	// The limit ends a loop of links. Linux itself follows at most 40.
	for links := 0; len(rest) > 0 && links <= 40; {
		if rest[0] == ".." {
			at, rest = path.Dir(at), rest[1:]
			continue
		}
		next := path.Join(at, rest[0])
		rest = rest[1:]
		for _, dir := range serviceHiddenDirs {
			target, err := h.realPath(dir)
			if len(rest) > 0 && (next == dir || err == nil && next == target) {
				return path.Join(dir, path.Join(rest...))
			}
		}
		target, err := h.readLink(next)
		if err != nil {
			at = next
			continue
		}
		links++
		if path.IsAbs(target) {
			at = "/"
		}
		rest = append(split(target), rest...)
	}
	return ""
}

// usesUnixSocket reports whether a PostgreSQL address leads to a Unix socket. An address
// the driver cannot read counts as one, so the unit does not stand in its way.
func usesUnixSocket(dsn string) bool {
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return true
	}
	hosts := []string{cfg.Host}
	for _, f := range cfg.Fallbacks {
		hosts = append(hosts, f.Host)
	}
	return slices.ContainsFunc(hosts, func(host string) bool {
		return strings.HasPrefix(host, "/") || strings.HasPrefix(host, "@")
	})
}

// plan works out what to write and run. It reads the host and the config path and changes
// nothing.
func (h serviceHost) plan(opts serviceOptions) (servicePlan, error) {
	if err := h.checkHost(); err != nil {
		return servicePlan{}, err
	}
	path, err := configFilePath(opts.ConfigPath, nil, nil)
	if err != nil {
		return servicePlan{}, serviceFail("config directory: %v", err)
	}
	lockFor := path
	cfg, _ := readConfig(path)
	apiURL := apiURLOrDefault(cfg.APIURL)
	// inbaid listens where the API URL says, so the CLI and Caddy reach it.
	listenAddr := socketAddr(apiURL)
	if path, err = h.abs(path); err != nil {
		return servicePlan{}, serviceFail("config path: %v", err)
	}
	if !h.isFile(path) {
		return servicePlan{}, serviceFail("there is no config file at %s: run inbai init first, or pass --config", path)
	}
	inbaid, err := h.findInbaid(opts.Inbaid)
	if err != nil {
		return servicePlan{}, err
	}
	name, err := h.userName()
	if err != nil {
		return servicePlan{}, serviceFail("cannot tell the current user: %v", err)
	}
	access := h.access(path, inbaid, cfg)
	values := []struct{ what, value string }{{"user name", name}, {"config path", path}, {"inbaid path", inbaid}}
	for _, file := range access.Files {
		values = append(values, struct{ what, value string }{"path", file})
	}
	for _, v := range values {
		if err := checkSystemdValue(v.what, v.value); err != nil {
			return servicePlan{}, &serviceError{reason: err.Error()}
		}
	}
	return servicePlan{
		User:   name,
		Config: path,
		Inbaid: inbaid,
		APIURL: apiURL,
		Addr:   listenAddr,
		Files: []serviceFile{
			{serviceUnitPath, "inbaid.service", string(systemd.Unit)},
			{serviceDropIn, "10-inbai.conf", renderDropIn(name, path, inbaid, listenAddr, access)},
			{socketUnitPath, "inbaid.socket", string(systemd.Socket)},
			{socketDropIn, "10-inbai-socket.conf", renderSocketDropIn(listenAddr)},
		},
		Root:    h.euid() == 0,
		lockFor: lockFor,
	}, nil
}

// buildSteps fills in the commands. dir holds the staged files.
func (p *servicePlan) buildSteps(dir string) {
	p.steps = nil
	for _, f := range p.Files {
		p.steps = append(p.steps, installFileStep(dir+"/"+f.name, f.path))
	}
	p.steps = append(p.steps, systemctlStep("daemon-reload"), systemctlStep("enable", socketName, serviceName))
	p.move = []serviceStep{systemctlStep("stop", serviceName), systemctlStep("restart", socketName), systemctlStep("start", serviceName)}
	p.restart = systemctlStep("restart", serviceName)
}

func installFileStep(src, dst string) serviceStep {
	return serviceStep{args: []string{"install", "-D", "-m", "0644", src, dst}, privileged: true}
}

func systemctlStep(args ...string) serviceStep {
	return serviceStep{args: append([]string{"systemctl"}, args...), privileged: true}
}

func (p servicePlan) argv(s serviceStep) []string {
	if s.privileged && !p.Root {
		return append([]string{"sudo"}, s.args...)
	}
	return s.args
}

// sudoPresent checks, when the user is not root, that sudo exists. When it does not, the
// error holds the exact commands to run as root, with the files already staged.
func (h serviceHost) sudoPresent(p *servicePlan) error {
	if p.Root {
		return nil
	}
	if _, err := h.lookPath("sudo"); err == nil {
		return nil
	}
	dir, err := os.MkdirTemp("", "inbai-service-")
	if err != nil {
		return serviceFail("sudo is not installed, and the files could not be staged: %v", err)
	}
	if err := stageServiceFiles(dir, *p); err != nil {
		return serviceFail("sudo is not installed, and the files could not be staged: %v", err)
	}
	// The unit needs the lock file, and this user can make it.
	lock, err := config.TakeLock(p.lockFor)
	if err != nil {
		return serviceFail("lock file %s: %v", config.LockPath(p.lockFor), err)
	}
	lock.Release()
	p.buildSteps(dir)
	var b strings.Builder
	b.WriteString("Run these as root. The files are in " + dir + ":\n")
	for _, s := range append(p.steps, p.move...) {
		b.WriteString("  " + strings.Join(s.args, " ") + "\n")
	}
	return &serviceError{reason: "sudo is not installed, and this user is not root", extra: strings.TrimRight(b.String(), "\n")}
}

func stageServiceFiles(dir string, p servicePlan) error {
	for _, f := range p.Files {
		if err := os.WriteFile(filepath.Join(dir, f.name), []byte(f.text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// installService installs and starts the inbaid service and its socket, and waits for inbaid
// to answer. Its output goes to out. The report says whether the service is installed and
// answering.
func installService(ctx context.Context, opts serviceOptions, out io.Writer) (serviceReport, error) {
	h := serviceEnv
	p, err := h.plan(opts)
	if err != nil {
		return serviceReport{}, err
	}
	rep := serviceReport{
		DryRun: opts.DryRun, User: p.User, Config: p.Config, Inbaid: p.Inbaid,
		Unit: serviceUnitPath, DropIn: serviceDropIn, Socket: socketUnitPath, APIURL: p.APIURL,
		files: p.Files,
	}
	if opts.DryRun {
		p.buildSteps("<tmp>")
		for _, s := range append(p.steps, p.move...) {
			rep.Commands = append(rep.Commands, strings.Join(p.argv(s), " "))
		}
		rep.Detail = "dry run: nothing was changed"
		return rep, nil
	}
	if !p.Root {
		if _, err := h.lookPath("sudo"); err != nil {
			return serviceReport{}, h.sudoPresent(&p)
		}
		if opts.NoPrompt {
			if err := h.run(ctx, io.Discard, "sudo", "-n", "true"); err != nil {
				return serviceReport{}, serviceFail("sudo needs a password and this run cannot ask for one")
			}
		}
	}
	// Read before anything changes. With the socket in place inbaid only restarts, so systemd
	// holds the port all the time.
	holds := h.socketHolds(ctx, p.Addr)
	wasActive := inbaidActive(ctx)
	if !holds && !wasActive && h.portTaken(p.Addr) {
		return serviceReport{}, serviceFail("%s. Nothing was changed", portTakenText(p.Addr))
	}
	// It makes the lock file, which the unit shows inbaid from the start.
	lock, err := config.TakeLock(p.lockFor)
	if err != nil {
		return serviceReport{}, serviceFail("lock file %s: %v", config.LockPath(p.lockFor), err)
	}
	defer lock.Release()
	dir, err := os.MkdirTemp("", "inbai-service-")
	if err != nil {
		return serviceReport{}, serviceFail("stage the unit files: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := stageServiceFiles(dir, p); err != nil {
		return serviceReport{}, serviceFail("stage the unit files: %v", err)
	}
	p.buildSteps(dir)
	before := serviceBefore{
		files: map[string][]byte{}, active: wasActive, socketActive: h.unitState(ctx, "is-active", socketName) == "active",
	}
	for _, f := range p.Files {
		if raw, err := h.readFile(f.path); err == nil {
			before.files[f.path] = raw
		}
	}
	for _, unit := range []string{socketName, serviceName} {
		if h.unitState(ctx, "is-enabled", unit) == "disabled" {
			before.disabled = append(before.disabled, unit)
		}
	}
	if err := h.apply(ctx, p, lock, before, holds, dir, out); err != nil {
		return serviceReport{}, err
	}
	lock.Release()
	if old, ok := before.files[socketDropIn]; ok && string(old) != p.Files[3].text {
		progress(out, "inbaid has a new address. Restart every running inbai mcp serve, so it uses %s.\n", p.APIURL)
	}
	rep.Installed = true
	progress(out, "Waiting for %s/healthz...\n", p.APIURL)
	if err := h.waitHealthy(ctx, p.APIURL); err != nil {
		rep.Detail = fmt.Sprintf("inbaid is installed as the systemd service %s and enabled at boot, but %s/healthz did not answer 200 within %s (%v). Read the log with: %s", serviceName, p.APIURL, h.healthTimeout, err, serviceLogCommand)
		return rep, nil
	}
	rep.Healthy = true
	rep.Detail = fmt.Sprintf("inbaid runs as the systemd service %s and starts at boot", serviceName)
	return rep, nil
}

// apply runs the commands of an install, and puts the install from before back when a file
// cannot be written, a move to the socket fails or Ctrl-C ends it.
func (h serviceHost) apply(ctx context.Context, p servicePlan, lock *config.Lock, before serviceBefore, holds bool, dir string, out io.Writer) error {
	steps := append(slices.Clone(p.steps), p.move...)
	if holds {
		steps = append(slices.Clone(p.steps), p.restart)
	}
	// Ctrl-C or a closed terminal ends the step that runs, and not this command before it has
	// cleaned up.
	signals, stop := interruptible(ctx, syscall.SIGHUP)
	defer stop()
	// Ctrl-C ends a tee that reads the output too. The next write then fails, and does not end
	// this command, because it handles SIGPIPE.
	pipe := make(chan os.Signal, 1)
	signal.Notify(pipe, syscall.SIGPIPE)
	defer signal.Stop(pipe)
	for i, s := range steps {
		err := context.Cause(signals)
		if err == nil && i == len(steps)-1 {
			// The user asks for a running inbaid, so nothing that a command left keeps it stopped.
			err = lock.SetNote("")
		}
		if err == nil {
			err = h.runStep(ctx, p, s, out)
		}
		if err == nil {
			continue
		}
		if sig, ok := interruption(signals); ok {
			err = sig
		} else if !holds && s.args[1] == "restart" && h.portTaken(p.Addr) {
			err = errors.New(portTakenText(p.Addr))
		}
		onlyFiles := s.args[0] == "install"
		if holds && !onlyFiles {
			return serviceFail("%v", err)
		}
		return serviceFail("%v. %s.", err, h.undo(ctx, p, before, onlyFiles, dir, out))
	}
	return nil
}

// runStep prints a step and runs it.
func (h serviceHost) runStep(ctx context.Context, p servicePlan, s serviceStep, out io.Writer) error {
	argv := p.argv(s)
	progress(out, "+ %s\n", strings.Join(argv, " "))
	if err := h.run(ctx, out, argv[0], argv[1:]...); err != nil {
		return fmt.Errorf("%s failed: %w", strings.Join(argv, " "), err)
	}
	return nil
}

func portTakenText(addr string) string {
	return fmt.Sprintf("another program listens on %s, so systemd cannot hold that address for inbaid. Stop that program, for example inbaid serve in a terminal, and run %s again", addr, serviceInstallCommand)
}

// undo puts the install from before back, and says what it did. With onlyFiles systemd has not
// read the new files, so inbaid and its socket run on. A first install has nothing to put back.
func (h serviceHost) undo(ctx context.Context, p servicePlan, before serviceBefore, onlyFiles bool, dir string, out io.Writer) string {
	if _, ok := before.files[serviceUnitPath]; !ok {
		return "The new files stay, but the install is not finished"
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), restartBudget)
	defer cancel()
	_, hadSocket := before.files[socketUnitPath]
	// inbaid can run again by now, and systemd does not start a socket while its service runs.
	stop := systemctlStep("stop", serviceName)
	var steps []serviceStep
	if !hadSocket && !onlyFiles {
		steps = append(steps, systemctlStep("disable", "--now", socketName), stop)
	}
	for _, f := range p.Files {
		raw, ok := before.files[f.path]
		if !ok {
			steps = append(steps, serviceStep{args: []string{"rm", "-f", f.path}, privileged: true})
			continue
		}
		staged := filepath.Join(dir, f.name)
		if err := os.WriteFile(staged, raw, 0o644); err != nil {
			return fmt.Sprintf("The files from before could not be put back: %v. inbaid may be stopped", err)
		}
		steps = append(steps, installFileStep(staged, f.path))
	}
	steps = append(steps, systemctlStep("daemon-reload"))
	if !onlyFiles {
		if len(before.disabled) > 0 {
			steps = append(steps, systemctlStep(append([]string{"disable"}, before.disabled...)...))
		}
		if before.socketActive {
			steps = append(steps, stop, systemctlStep("restart", socketName))
		} else if hadSocket {
			steps = append(steps, systemctlStep("stop", socketName, serviceName))
		}
		if before.active {
			steps = append(steps, systemctlStep("start", serviceName))
		}
	}
	var failed []string
	for _, s := range steps {
		err := h.runStep(ctx, p, s, out)
		if err != nil {
			err = h.runStep(ctx, p, s, out) // A second Ctrl-C can have ended it.
		}
		if err != nil {
			failed = append(failed, err.Error())
		}
	}
	switch {
	case len(failed) > 0:
		return "The units from before are not back completely, and inbaid may be stopped: " + strings.Join(failed, "; ")
	case onlyFiles:
		return "The files from before are back, and nothing was stopped or started"
	case before.active:
		return "The units from before are back, and inbaid is started with them. If it needs the same address, it answers once that is free"
	}
	return "The units from before are back. inbaid did not run, and it is not started"
}

// unitState returns the one word that systemctl is-active or is-enabled answers.
func (h serviceHost) unitState(ctx context.Context, verb, unit string) string {
	var out bytes.Buffer
	_ = h.run(ctx, &out, "systemctl", verb, unit)
	return strings.TrimSpace(out.String())
}

// socketHolds reports whether systemd holds addr for inbaid now.
func (h serviceHost) socketHolds(ctx context.Context, addr string) bool {
	// The answer names the address in the unit. After a daemon-reload with another address
	// nothing is open there until the socket starts again.
	return slices.Contains(h.socketAddrs(ctx), addr) && h.rootListens(addr)
}

// socketAddrs returns the addresses in the socket unit of inbaid, or nothing when it is not active.
func (h serviceHost) socketAddrs(ctx context.Context) []string {
	var out bytes.Buffer
	if err := h.run(ctx, &out, "systemctl", "show", "--property=ActiveState,Listen", socketName); err != nil {
		return nil
	}
	var active bool
	var addrs []string
	for line := range strings.Lines(out.String()) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch {
		case key == "ActiveState":
			active = value == "active"
		case strings.HasPrefix(key, "Listen"):
			at, _, _ := strings.Cut(value, " ")
			addrs = append(addrs, at)
		}
	}
	if !active {
		return nil
	}
	return addrs
}

// rootListens looks in the kernel's list for a socket that listens on addr and that root opened.
// An inbaid that runs as root opens its port as root too, so for root it must also be one of
// systemdFiles, the open files of process 1. Other users cannot read those.
func rootListens(readFile func(string) ([]byte, error), systemdFiles string, euid int, addr string) bool {
	at, err := netip.ParseAddrPort(addr)
	if err != nil {
		return false
	}
	table, ip := "/proc/net/tcp", at.Addr().AsSlice()
	if at.Addr().Is6() {
		table += "6"
	}
	raw, err := readFile(table)
	if err != nil {
		return false
	}
	var local string
	for ; len(ip) > 0; ip = ip[4:] { // The kernel prints each 4 bytes as one number of this machine.
		local += fmt.Sprintf("%08X", binary.NativeEndian.Uint32(ip))
	}
	local += fmt.Sprintf(":%04X", at.Port())
	for line := range strings.Lines(string(raw)) {
		// Number, local address, remote address, state (0A listens), two queues, timer, retries,
		// user id, timeout, inode.
		f := strings.Fields(line)
		if len(f) > 9 && f[1] == local && f[3] == "0A" && f[7] == "0" && (euid != 0 || hasSocketOpen(systemdFiles, f[9])) {
			return true
		}
	}
	return false
}

// hasSocketOpen reports whether a folder of open files in /proc has the socket with this inode.
func hasSocketOpen(dir, inode string) bool {
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	return slices.ContainsFunc(files, func(file string) bool {
		to, _ := os.Readlink(file)
		return to == "socket:["+inode+"]"
	})
}

// socketAddr is the address that systemd holds for the API URL in a config.
func socketAddr(apiURL string) string {
	if addr, ok := loopbackListenAddr(apiURL); ok {
		return addr
	}
	return inbaidUpstream
}

// installedConfig returns the config file of the inbaid service, or nothing when there is no
// service or this user cannot see that file.
func (h serviceHost) installedConfig(ctx context.Context) string {
	if path, err := h.unitConfig(ctx); err == nil && h.isFile(path) {
		return path
	}
	return ""
}

// errNoUnitConfig says that the unit of the inbaid service is there, but does not name its config
// in a way that inbai reads.
var errNoUnitConfig = errors.New("its unit sets no INBAI_CONFIG that inbai can read")

const unitConfigProperties = "Environment,EnvironmentFiles,ExecStart"

// unitConfig returns the config path that the unit of the inbaid service gives inbaid, from
// --config in ExecStart= or from INBAI_CONFIG in Environment=, also when this user cannot see that
// file. It is empty without an error only when there is no service. When the unit uses
// EnvironmentFile=, leaves inbaid to its default path, or names the config in a way that cannot be
// read with certainty, it returns errNoUnitConfig.
func (h serviceHost) unitConfig(ctx context.Context) (string, error) {
	if !h.isFile(serviceUnitPath) {
		return "", nil
	}
	var out bytes.Buffer
	if err := h.run(ctx, &out, "systemctl", "show", "--property="+unitConfigProperties, serviceName); err != nil {
		return "", fmt.Errorf("systemctl show: %w: %s", err, strings.TrimSpace(out.String()))
	}
	return parseUnitConfig(out.String())
}

// parseUnitConfig reads the output of systemctl show for Environment, EnvironmentFiles and
// ExecStart, and returns the config path that inbaid receives.
func parseUnitConfig(shown string) (string, error) {
	var envLines, execLines []string
	hasEnvFiles := false
	for _, line := range strings.Split(strings.ReplaceAll(shown, "\r\n", "\n"), "\n") {
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return "", errNoUnitConfig
		}
		switch key {
		case "Environment":
			envLines = append(envLines, value)
		case "EnvironmentFiles":
			if strings.TrimSpace(value) != "" {
				hasEnvFiles = true
			}
		case "ExecStart":
			if strings.TrimSpace(value) == "" {
				execLines = nil
			} else {
				execLines = append(execLines, value)
			}
		default:
			return "", errNoUnitConfig
		}
	}

	var execConfig string
	if len(execLines) > 0 {
		var execPath, argvRaw string
		for _, raw := range execLines {
			var ok bool
			execPath, argvRaw, ok = parseExecStartEntry(raw)
			if !ok {
				return "", errNoUnitConfig
			}
		}
		var ok bool
		execConfig, ok = parseInbaidConfigArg(execPath, argvRaw)
		if !ok {
			return "", errNoUnitConfig
		}
	}

	if execConfig != "" && execConfig != "${"+configEnv+"}" && execConfig != "$"+configEnv {
		if strings.Contains(execConfig, "$") {
			return "", errNoUnitConfig
		}
		return execConfig, nil
	}
	if hasEnvFiles {
		return "", errNoUnitConfig
	}
	envConfig, ok := parseEnvConfig(envLines)
	if !ok || envConfig == "" {
		return "", errNoUnitConfig
	}
	// In ExecStart=, $INBAI_CONFIG without braces is split on whitespace by systemd.
	if execConfig == "$"+configEnv && strings.ContainsAny(envConfig, " \t") {
		return "", errNoUnitConfig
	}
	return envConfig, nil
}

// parseExecStartEntry reads one "{ path=... ; argv[]=... ; ... }" block from systemctl show.
func parseExecStartEntry(raw string) (execPath, argvRaw string, ok bool) {
	s := strings.TrimSpace(raw)
	s, ok = strings.CutPrefix(s, "{")
	if !ok {
		return "", "", false
	}
	s, ok = strings.CutSuffix(s, "}")
	if !ok {
		return "", "", false
	}
	fields, ok := splitExecFields(strings.TrimSpace(s))
	if !ok {
		return "", "", false
	}
	hasArgv := false
	for _, field := range fields {
		k, v, hasEq := strings.Cut(field, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !hasEq || !isExecFieldKey(k) {
			return "", "", false
		}
		switch k {
		case "path":
			execPath = v
		case "argv[]":
			if hasArgv || v == "" {
				return "", "", false
			}
			argvRaw, hasArgv = v, true
		}
	}
	return execPath, argvRaw, hasArgv
}

// splitExecFields splits the " ; "-separated fields inside an ExecStart={ ... } block, keeping
// quoted or backslash-escaped semicolons inside their field.
func splitExecFields(s string) ([]string, bool) {
	var fields []string
	start := 0
	inSingle, inDouble := false, false
	for i := 0; i < len(s); i++ {
		switch ch := s[i]; {
		case inSingle:
			if ch == '\'' {
				inSingle = false
			}
		case inDouble:
			switch ch {
			case '\\':
				i++
				if i >= len(s) {
					return nil, false
				}
			case '"':
				inDouble = false
			}
		case ch == '\\':
			i++
			if i >= len(s) {
				return nil, false
			}
		case ch == '\'':
			inSingle = true
		case ch == '"':
			inDouble = true
		case strings.HasPrefix(s[i:], " ; "):
			fields = append(fields, s[start:i])
			i += 2
			start = i + 1
		}
	}
	if inSingle || inDouble {
		return nil, false
	}
	return append(fields, s[start:]), true
}

func isExecFieldKey(k string) bool {
	k = strings.TrimSuffix(k, "[]")
	if k == "" {
		return false
	}
	for i := 0; i < len(k); i++ {
		if (k[i] < 'a' || k[i] > 'z') && k[i] != '_' {
			return false
		}
	}
	return true
}

// parseInbaidConfigArg extracts the --config value from an inbaid command line in argv[]. It
// returns ok=false when an argument is unrecognized or ambiguous, such as an unquoted path with a
// space.
func parseInbaidConfigArg(execPath, argvRaw string) (cfgPath string, ok bool) {
	var args []string
	if execPath != "" && (argvRaw == execPath || strings.HasPrefix(argvRaw, execPath+" ")) {
		args, ok = splitSystemdWords(strings.TrimSpace(strings.TrimPrefix(argvRaw, execPath)))
		if !ok {
			return "", false
		}
	} else {
		words, ok := splitSystemdWords(argvRaw)
		if !ok || len(words) == 0 {
			return "", false
		}
		args = words[1:]
	}
	if len(args) > 0 && args[0] == "serve" {
		args = args[1:]
	}
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--config" || a == "-config":
			if i+1 >= len(args) || args[i+1] == "" {
				return "", false
			}
			cfgPath = args[i+1]
			i++
		case strings.HasPrefix(a, "--config=") || strings.HasPrefix(a, "-config="):
			_, v, _ := strings.Cut(a, "=")
			if v == "" {
				return "", false
			}
			cfgPath = v
		case a == "--addr" || a == "-addr":
			if i+1 >= len(args) || args[i+1] == "" {
				return "", false
			}
			i++
		case strings.HasPrefix(a, "--addr=") || strings.HasPrefix(a, "-addr="):
			if _, v, _ := strings.Cut(a, "="); v == "" {
				return "", false
			}
		default:
			return "", false
		}
	}
	return cfgPath, true
}

// parseEnvConfig reads Environment= lines and returns the last INBAI_CONFIG value. Any word
// without an "=" marks an unquoted space in an environment value, so ok is false.
func parseEnvConfig(lines []string) (string, bool) {
	var value string
	found := false
	for _, line := range lines {
		words, ok := splitSystemdWords(line)
		if !ok {
			return "", false
		}
		for _, w := range words {
			k, v, hasEq := strings.Cut(w, "=")
			if !hasEq || k == "" {
				return "", false
			}
			if k == configEnv {
				value, found = v, true
			}
		}
	}
	return value, found
}

// splitSystemdWords splits a systemctl show line into words, unquoting single and double quotes
// and backslash escapes.
func splitSystemdWords(s string) ([]string, bool) {
	var words []string
	for i := 0; i < len(s); {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		var word strings.Builder
		inSingle, inDouble := false, false
		for i < len(s) {
			ch := s[i]
			switch {
			case inSingle:
				if ch == '\'' {
					inSingle = false
				} else {
					word.WriteByte(ch)
				}
				i++
			case inDouble:
				if ch == '"' {
					inDouble = false
					i++
					continue
				}
				if ch == '\\' {
					i++
					if i >= len(s) {
						return nil, false
					}
					switch s[i] {
					case '\\', '"', '\'', '`', '$', ' ':
						word.WriteByte(s[i])
						i++
					default:
						return nil, false
					}
					continue
				}
				word.WriteByte(ch)
				i++
			case ch == ' ' || ch == '\t':
				goto nextWord
			case ch == '\'':
				inSingle = true
				i++
			case ch == '"':
				inDouble = true
				i++
			case ch == '\\':
				if i+1 >= len(s) {
					return nil, false
				}
				switch s[i+1] {
				case ' ', '\t', '"', '\'', '\\':
					word.WriteByte(s[i+1])
					i += 2
				default:
					word.WriteByte(ch)
					i++
				}
			default:
				word.WriteByte(ch)
				i++
			}
		}
	nextWord:
		if inSingle || inDouble {
			return nil, false
		}
		words = append(words, word.String())
	}
	return words, true
}

// usesConfig reports whether the inbaid service of this host runs with the config at path.
// known is false when there is no service or this user cannot see its config.
func (h serviceHost) usesConfig(ctx context.Context, path string) (uses, known bool) {
	service, err := os.Stat(h.installedConfig(ctx))
	if err != nil {
		return false, false
	}
	// A path can have two names, so compare the files.
	this, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, true
	}
	return err == nil && os.SameFile(service, this), err == nil
}

// checkSocket returns an error when this host has the inbaid service, base is a plain http
// address of this host, and systemd does not hold it for inbaid. Commands ask before they
// send a token or a client secret there. configPath is the config file that base comes from, or
// nothing. It changes only what the error says to do: for the config of the service that is to
// install the service again, which would harm the service when another config is in use.
func checkSocket(ctx context.Context, base, configPath string) error {
	h := serviceEnv
	if u, err := url.Parse(base); err != nil || u.Scheme != "http" || plainRemoteHTTP(base) || h.checkHost() != nil || !h.isFile(serviceUnitPath) {
		return nil
	}
	if addr, ok := loopbackListenAddr(base); ok && h.socketHolds(ctx, addr) {
		return nil
	}
	text := fmt.Sprintf("the inbaid service is installed on this host, but systemd does not hold the address of %s for it (%s). Nothing was sent there. ", base, socketName)
	uses, known := h.usesConfig(ctx, configPath)
	if uses {
		return errors.New(text + "Run " + serviceInstallCommand + ". If the service is not in use any more, run inbai service uninstall")
	}
	switch addrs := h.socketAddrs(ctx); {
	case len(addrs) == 0:
		text += "The socket of the service is not active. If you want the inbaid of the service, run inbai service status to see its state. "
	case h.rootListens(addrs[0]):
		text += "The service uses " + addrs[0] + ". "
	}
	text += "To use another inbaid, give its https address, or run it and inbai on a host without this service"
	if !known {
		text += ". If you changed apiUrl of the service, run " + serviceInstallCommand
	}
	return errors.New(text)
}

// waitHealthy polls GET <apiURL>/healthz until it answers 200 or healthTimeout passes.
func (h serviceHost) waitHealthy(ctx context.Context, apiURL string) error {
	return h.waitOK(ctx, apiURL+"/healthz")
}

// waitOK polls GET url until it answers 200 or healthTimeout passes.
func (h serviceHost) waitOK(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, h.healthTimeout)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second}
	var last error
	for {
		last = checkOK(ctx, client, url)
		if last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return last
		case <-time.After(h.healthInterval):
		}
	}
}

func checkHealthy(ctx context.Context, client *http.Client, apiURL string) error {
	return checkOK(ctx, client, apiURL+"/healthz")
}

func checkOK(ctx context.Context, client *http.Client, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", res.StatusCode)
	}
	return nil
}

// serviceCmd runs one subcommand: install, status, or uninstall.
func serviceCmd(name string, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("service "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file written by inbai init")
	asJSON := fs.Bool("json", false, "print JSON")
	var inbaid *string
	var dryRun *bool
	if name == "install" {
		inbaid = fs.String("inbaid", "", "path of inbaid (default: next to inbai, else on PATH)")
	}
	if name != "status" {
		dryRun = fs.Bool("dry-run", false, "print the files and commands and change nothing")
	}
	fs.Usage = func() {
		writef(stderr, "usage: %s\n", serviceUsage[name])
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return 2
	}
	opts := serviceOptions{ConfigPath: *configPath}
	// uninstall reads no config file.
	if opts.ConfigPath == "" && name != "uninstall" {
		opts.ConfigPath = envConfigPath(stderr, getenv)
	}
	if inbaid != nil {
		opts.Inbaid = *inbaid
	}
	if dryRun != nil {
		opts.DryRun = *dryRun
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	switch name {
	case "install":
		return serviceInstallCmd(ctx, opts, *asJSON, stdout, stderr)
	case "status":
		return serviceStatusCmd(ctx, opts, *asJSON, stdout, stderr)
	default:
		return serviceUninstallCmd(ctx, opts, *asJSON, stdout, stderr)
	}
}

var serviceUsage = map[string]string{
	"install":   "inbai service install [--config path] [--inbaid path] [--dry-run] [--json]",
	"status":    "inbai service status [--config path] [--json]",
	"uninstall": "inbai service uninstall [--dry-run] [--json]",
}

func serviceInstallCmd(ctx context.Context, opts serviceOptions, asJSON bool, stdout, stderr io.Writer) int {
	// The unit would be set to run as root, not as the user that owns the config.
	if path, err := configFilePath(opts.ConfigPath, nil, nil); err == nil && !opts.DryRun {
		if problem := configOwnerProblem(path); problem != "" {
			writef(stderr, "service install: %s\n", problem)
			return 2
		}
	}
	rep, err := installService(ctx, opts, stderr)
	if err != nil {
		writef(stderr, "service install: %s\n", err)
		return 1
	}
	if asJSON {
		emit(stdout, true, "", rep)
	} else if rep.DryRun {
		writef(stdout, "Dry run. Nothing is changed.\n\n")
		for i, f := range rep.files {
			note := ""
			if i%2 == 0 {
				note = " (the packaged unit, unchanged)"
			}
			writef(stdout, "Write %s%s:\n%s\n", f.path, note, f.text)
		}
		writef(stdout, "Run, with <tmp> the staged copies of the files:\n")
		for _, c := range rep.Commands {
			writef(stdout, "  %s\n", c)
		}
		writef(stdout, "When systemd holds the port already, the last three are one: systemctl restart inbaid\n")
		writef(stdout, "Then wait up to %s for GET %s/healthz.\n", serviceEnv.healthTimeout, rep.APIURL)
	} else if rep.Healthy {
		writef(stdout, "Installed %s and %s.\n", serviceUnitPath, socketUnitPath)
		writef(stdout, "The service runs as user %s with config %s.\n", rep.User, rep.Config)
		writef(stdout, "%s answers at %s/healthz.\n", serviceName, rep.APIURL)
		writef(stdout, "%s.\n", rep.Detail)
	} else {
		writef(stdout, "Installed %s and %s.\n", serviceUnitPath, socketUnitPath)
	}
	if rep.Installed && !rep.Healthy {
		writef(stderr, "service install: %s\n", rep.Detail)
		return 1
	}
	return 0
}

func serviceStatusCmd(ctx context.Context, opts serviceOptions, asJSON bool, stdout, stderr io.Writer) int {
	h := serviceEnv
	if err := h.checkHost(); err != nil {
		writef(stderr, "service status: %s\n", err)
		return 1
	}
	apiURL := config.DefaultAPIURL
	if path, err := configFilePath(opts.ConfigPath, nil, nil); err == nil {
		if cfg, err := readConfig(path); err == nil && cfg.APIURL != "" {
			apiURL = apiURLOrDefault(cfg.APIURL)
		}
	}
	active, enabled, socket := h.unitState(ctx, "is-active", serviceName), h.unitState(ctx, "is-enabled", serviceName), h.unitState(ctx, "is-active", socketName)
	if addr := socketAddr(apiURL); socket == "active" && !h.socketHolds(ctx, addr) {
		socket = "active, but not on " + addr + ". Run " + serviceInstallCommand
	}
	// A question to a stopped inbaid with a socket would start it.
	asleep := active != "active" && socket == "active"
	healthy := !asleep && checkHealthy(ctx, &http.Client{Timeout: 2 * time.Second}, apiURL) == nil
	if asJSON {
		emit(stdout, true, "", map[string]any{"active": active, "enabled": enabled, "socket": socket, "healthy": healthy, "apiUrl": apiURL})
	} else {
		writef(stdout, "%s service: %s, %s\n", serviceName, active, enabled)
		writef(stdout, "%s: %s\n", socketName, socket)
		if healthy {
			writef(stdout, "%s/healthz: ok\n", apiURL)
		} else if asleep {
			writef(stdout, "%s/healthz: not asked, because that would start inbaid\n", apiURL)
		} else {
			writef(stdout, "%s/healthz: no answer. Read the log with: %s\n", apiURL, serviceLogCommand)
		}
	}
	if active != "active" || socket != "active" || !healthy {
		return 1
	}
	return 0
}

func serviceUninstallCmd(ctx context.Context, opts serviceOptions, asJSON bool, stdout, stderr io.Writer) int {
	h := serviceEnv
	if err := h.checkHost(); err != nil {
		writef(stderr, "service uninstall: %s\n", err)
		return 1
	}
	p := servicePlan{Root: h.euid() == 0}
	units, dirs := []string{serviceName}, []string{serviceDropInDir}
	hasService, hasSocket := h.isFile(serviceUnitPath), h.isFile(socketUnitPath)
	if hasSocket {
		units = []string{socketName, serviceName}
		if !hasService {
			units, dirs = units[:1], nil
		}
	}
	if h.isFile(socketDropIn) {
		dirs = append(dirs, socketDropInDir)
	}
	steps := []serviceStep{
		systemctlStep(append([]string{"disable", "--now"}, units...)...),
		{args: []string{"rm", "-f", serviceDropIn, serviceUnitPath, socketDropIn, socketUnitPath}, privileged: true},
	}
	if len(dirs) > 0 {
		steps = append(steps, serviceStep{args: append([]string{"rmdir", "--ignore-fail-on-non-empty"}, dirs...), privileged: true})
	}
	steps = append(steps, systemctlStep("daemon-reload"))
	var commands []string
	for _, s := range steps {
		commands = append(commands, strings.Join(p.argv(s), " "))
	}
	if opts.DryRun {
		if asJSON {
			emit(stdout, true, "", map[string]any{"dryRun": true, "commands": commands})
			return 0
		}
		writef(stdout, "Dry run. Nothing is changed. Would run:\n")
		for _, c := range commands {
			writef(stdout, "  %s\n", c)
		}
		return 0
	}
	if !hasService && !hasSocket {
		if asJSON {
			emit(stdout, true, "", map[string]any{"removed": false, "detail": "the service is not installed"})
		} else {
			writef(stdout, "The service is not installed: there is no %s.\n", serviceUnitPath)
		}
		return 0
	}
	if !p.Root {
		if _, err := h.lookPath("sudo"); err != nil {
			writef(stderr, "service uninstall: sudo is not installed, and this user is not root. Run as root:\n")
			for _, s := range steps {
				writef(stderr, "  %s\n", strings.Join(s.args, " "))
			}
			return 1
		}
	}
	for _, s := range steps {
		if err := h.runStep(ctx, p, s, stderr); err != nil {
			writef(stderr, "service uninstall: %v\n", err)
			return 1
		}
	}
	if asJSON {
		emit(stdout, true, "", map[string]any{"removed": true, "detail": "the service is stopped, disabled, and removed"})
	} else {
		writef(stdout, "Stopped, disabled, and removed the %s service and its socket. config.json and the containers are untouched.\n", serviceName)
	}
	return 0
}
