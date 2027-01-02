// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/version"
)

const (
	backupFullUsage  = "inbai backup --full [--dir dir] [--config path] [--json]"
	restoreFullUsage = "inbai restore --full dir [--with-mail] [--yes] [--config path]"

	backupByHand  = `the by-hand steps in docs/guides/backup.md`
	restartBudget = 5 * time.Minute
	// stalwartWait is how long a backup waits for Stalwart to answer before it starts inbaid.
	stalwartWait = time.Minute
)

// The files of a full backup folder.
const (
	manifestName      = "backup.json"
	snapshotName      = "inbai.json"
	stalwartDumpName  = "stalwart.sql"
	volumeArchiveName = "stalwart-volume.tar.gz"
	savedConfigName   = "config.json"
)

// dockerRunner runs docker in dir with its own stdin and stdout, so a dump streams to or from
// a file. What docker writes to stderr is part of the error only.
type dockerRunner func(ctx context.Context, dir string, stdin io.Reader, stdout io.Writer, args ...string) error

// Tests replace these.
var (
	runDocker    dockerRunner = execDocker
	fullSnapshot              = snapshotFile
	fullNow                   = time.Now
	userHomeDir               = os.UserHomeDir
)

func execDocker(ctx context.Context, dir string, stdin io.Reader, stdout io.Writer, args ...string) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

// fullFlags adds the --full flags of backup or restore to fs. The function it returns runs the
// full command after fs is parsed. done is false when the command line asks for --file.
func fullFlags(fs *flag.FlagSet, name string) func(configPath string, asJSON bool, stdout, stderr io.Writer, getenv func(string) string) (code int, done bool) {
	var (
		full     bool
		backup   fullBackupOptions
		restore  fullRestoreOptions
		usage    = backupFullUsage
		onlyFull = []string{"dir"}
	)
	if name == "restore" {
		usage = restoreFullUsage
		onlyFull = []string{"with-mail", "yes"}
		fs.StringVar(&restore.Dir, "full", "", "roll this host back to the full backup in this `dir`")
		fs.BoolVar(&restore.WithMail, "with-mail", false, "with --full, also replace the Stalwart database and config.json; mail since the backup is lost")
		fs.BoolVar(&restore.Yes, "yes", false, "with --full, do not ask for confirmation")
	} else {
		fs.BoolVar(&full, "full", false, "back up everything an upgrade can change: databases, config, stack and programs")
		fs.StringVar(&backup.Dir, "dir", "", "with --full, the folder to write (default ~/inbai-backup-<time>-<version>)")
	}
	return func(configPath string, asJSON bool, stdout, stderr io.Writer, getenv func(string) string) (int, bool) {
		set := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
		if name == "restore" {
			full = set["full"]
		}
		if !full {
			for _, f := range onlyFull {
				if set[f] {
					writef(stderr, "%s: --%s needs --full\nusage: %s\n", name, f, usage)
					return 2, true
				}
			}
			return 0, false
		}
		switch {
		case set["file"]:
			writef(stderr, "%s: use --full or --file, not both\n", name)
			return 2, true
		case fs.NArg() != 0:
			writef(stderr, "usage: %s\n", usage)
			return 2, true
		}
		if name == "restore" {
			if restore.Dir == "" || strings.HasPrefix(restore.Dir, "-") {
				writef(stderr, "restore: --full needs the backup folder\nusage: %s\n", usage)
				return 2, true
			}
			if asJSON {
				writef(stderr, "restore: --json does not work with --full\n")
				return 2, true
			}
			restore.ConfigPath = configPath
			return restoreFullCmd(restore, stdout, stderr, getenv), true
		}
		backup.ConfigPath = configPath
		backup.Progress = stderr
		return backupFullCmd(backup, asJSON, stdout, stderr, getenv), true
	}
}

// fullBackupOptions are the inputs of a full backup.
type fullBackupOptions struct {
	// Dir is the folder to write, or empty for a new one in the home directory.
	Dir string
	// ConfigPath is the --config value, or empty for the default path.
	ConfigPath string
	// Progress gets each host command before it runs. Nil prints nothing.
	Progress io.Writer
}

// fullBackupResult describes a finished backup.
type fullBackupResult struct {
	Dir     string `json:"dir"`
	Version string `json:"version"`
	// ServiceRestarted says this run stopped the inbaid service and started it again.
	ServiceRestarted bool `json:"serviceRestarted"`
	// VolumeArchive is the file name of the Stalwart volume archive, when the volume held files.
	VolumeArchive string `json:"volumeArchive,omitempty"`
}

// backupManifest is backup.json. It holds no secret.
type backupManifest struct {
	Version       string    `json:"version"`
	CreatedAt     time.Time `json:"createdAt"`
	ProgramDir    string    `json:"programDir"`
	ConfigPath    string    `json:"configPath"`
	ServiceActive bool      `json:"serviceActive"`
}

func backupFullCmd(opts fullBackupOptions, asJSON bool, stdout, stderr io.Writer, getenv func(string) string) int {
	ctx, stop := interruptible(context.Background())
	defer stop()
	res, err := fullBackup(ctx, opts, getenv)
	if err != nil {
		writef(stderr, "backup: %s\n", err)
		if sig, ok := interruption(ctx); ok {
			return sig.exitCode()
		}
		return 1
	}
	if asJSON {
		emit(stdout, true, "", res)
		return 0
	}
	writef(stdout, "Backed up inbAI %s to %s\n", res.Version, res.Dir)
	if res.VolumeArchive != "" {
		writef(stdout, "The Stalwart volume holds files. They are in %s. inbai restore does not put them back.\n", res.VolumeArchive)
	}
	if res.ServiceRestarted {
		writef(stdout, "Mail was paused during the copy. Stalwart and inbaid are started again.\n")
	} else {
		writef(stdout, "Mail was paused during the copy. Stalwart is started again. inbaid was not running, so it was not started.\n")
	}
	writef(stdout, "Copy the folder off the server. Keep it where only you can read it, as safe as the database password.\n")
	writef(stdout, "To roll back to this backup, run: %s\n", restoreCommand(res.Dir, false, ""))
	return 0
}

// fullInstall is a Docker-mode install that backup --full and restore --full work on.
type fullInstall struct {
	configPath string
	cfg        config.File
	stack      fullStack
	service    inbaidService
	getenv     func(string) string
}

// loadFullInstall reads the config and refuses an install --full cannot handle. It changes
// nothing.
func loadFullInstall(ctx context.Context, configFlag string, progressOut io.Writer, getenv func(string) string) (fullInstall, error) {
	if serviceEnv.goos == "windows" {
		return fullInstall{}, errors.New("--full needs Linux or macOS")
	}
	in, err := loadStackInstall(configFlag, progressOut, getenv)
	if err != nil {
		return fullInstall{}, err
	}
	if in.service, err = findInbaidService(ctx, in.cfg.APIURL); err != nil {
		return fullInstall{}, err
	}
	return in, nil
}

// loadStackInstall is loadFullInstall without the look at the inbaid service.
func loadStackInstall(configFlag string, progressOut io.Writer, getenv func(string) string) (fullInstall, error) {
	path, err := configFilePath(configFlag, progressOut, getenv)
	if err == nil {
		path, err = filepath.Abs(path)
	}
	if err != nil {
		return fullInstall{}, fmt.Errorf("config path: %w", err)
	}
	cfg, err := readFullConfig(path)
	if err != nil {
		return fullInstall{}, err
	}
	in := fullInstall{configPath: path, cfg: cfg, getenv: stackOnlyEnv(getenv)}
	if in.stack, err = newFullStack(cfg, progressOut); err != nil {
		return fullInstall{}, err
	}
	return in, nil
}

// noStackError says that a config file has no stackDir.
type noStackError struct{ path string }

func (e noStackError) Error() string {
	return fmt.Sprintf("%s has no stackDir, so inbai init did not set up the Docker stack of this install. --full works only for that stack. Follow %s", e.path, backupByHand)
}

// readFullConfig reads a config file that inbai init wrote in Docker mode.
func readFullConfig(path string) (config.File, error) {
	if _, err := os.Stat(path); err != nil {
		return config.File{}, fmt.Errorf("read config: %w", err)
	}
	cfg, err := readConfig(path)
	if err != nil {
		// The JSON error can quote the file, which holds secrets.
		return config.File{}, fmt.Errorf("read config %s: it cannot be read as a config file", path)
	}
	if cfg.StackDir == "" {
		return config.File{}, noStackError{path}
	}
	if strings.TrimSpace(cfg.DatabaseURL) == "" || cfg.Domain == "" {
		return config.File{}, fmt.Errorf("%s has no databaseUrl or no domain, so the setup is not finished. Run inbai init again first", path)
	}
	return cfg, nil
}

// stackOnlyEnv hides the variables that point at another database or another Stalwart. --full
// is about the stack in the config file.
func stackOnlyEnv(getenv func(string) string) func(string) string {
	return func(key string) string {
		if getenv == nil || key == "INBAI_DATABASE_URL" || key == recoveryPasswordEnv {
			return ""
		}
		return getenv(key)
	}
}

// inbaidService is the state of the inbaid systemd unit.
type inbaidService struct {
	installed bool
	active    bool
}

// findInbaidService looks for the unit and refuses when inbaid runs without it, because this
// command cannot stop that process.
func findInbaidService(ctx context.Context, apiURL string) (inbaidService, error) {
	s := inbaidServiceState(ctx)
	if s.active {
		return s, nil
	}
	// While systemd holds the port nothing else answers there, and the question below would
	// start inbaid.
	if s.installed && serviceEnv.socketHolds(ctx, socketAddr(apiURL)) {
		return s, nil
	}
	apiURL = apiURLOrDefault(apiURL)
	if checkHealthy(ctx, &http.Client{Timeout: 2 * time.Second}, apiURL) == nil {
		return s, fmt.Errorf("inbaid answers at %s but is not an active systemd service, so this command cannot stop it. Stop inbaid serve, then run this command again", apiURL)
	}
	return s, nil
}

// inbaidServiceState looks for the unit and asks systemd whether it runs.
func inbaidServiceState(ctx context.Context) inbaidService {
	h := serviceEnv
	var s inbaidService
	s.installed = h.checkHost() == nil && h.isFile(serviceUnitPath)
	s.active = s.installed && inbaidActive(ctx)
	return s
}

func apiURLOrDefault(apiURL string) string {
	if apiURL == "" {
		return config.DefaultAPIURL
	}
	return strings.TrimRight(withoutLocalhost(apiURL), "/")
}

// inbaidActive reports whether systemd runs inbaid, or is about to start it again after a crash.
func inbaidActive(ctx context.Context) bool {
	var out bytes.Buffer
	err := serviceEnv.run(ctx, &out, "systemctl", "is-active", serviceName)
	return err == nil || strings.TrimSpace(out.String()) == "activating"
}

// needSudo refuses when a command must run as root and there is no way to do that.
func needSudo() error {
	h := serviceEnv
	if h.euid() == 0 {
		return nil
	}
	if _, err := h.lookPath("sudo"); err != nil {
		return fmt.Errorf("sudo is not installed, and this user is not root. Install sudo, or follow %s as root", backupByHand)
	}
	return nil
}

// hostCommand is the command line for args, with sudo in front when it must run as root.
func hostCommand(privileged bool, args ...string) []string {
	return servicePlan{Root: serviceEnv.euid() == 0}.argv(serviceStep{args: args, privileged: privileged})
}

// runHost prints a host command and runs it.
func runHost(ctx context.Context, out io.Writer, privileged bool, args ...string) error {
	argv := hostCommand(privileged, args...)
	line := strings.Join(argv, " ")
	progress(out, "+ %s\n", line)
	if err := serviceEnv.run(ctx, out, argv[0], argv[1:]...); err != nil {
		return fmt.Errorf("%s failed: %w", line, err)
	}
	return nil
}

// fullStack runs docker for the stack in dir.
type fullStack struct {
	dir string
	dsn string
	// secrets are the passwords and keys in the stack's .env.
	secrets []string
	out     io.Writer
}

func newFullStack(cfg config.File, out io.Writer) (fullStack, error) {
	dir, err := filepath.Abs(cfg.StackDir)
	if err != nil {
		return fullStack{}, fmt.Errorf("stack folder: %w", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "compose.yaml")); err != nil {
		return fullStack{}, fmt.Errorf("stack folder: %w", err)
	}
	return fullStack{dir: dir, dsn: cfg.DatabaseURL, secrets: envSecrets(filepath.Join(dir, ".env")), out: out}, nil
}

// envSecrets returns the values in an env file whose name says they are secret.
func envSecrets(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var secrets []string
	for line := range strings.Lines(string(raw)) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(key, "#") {
			continue
		}
		// A shorter value is no secret, and hiding it would garble the message.
		if value = strings.TrimSpace(value); len(value) < 6 {
			continue
		}
		for _, word := range []string{"PASSWORD", "SECRET", "TOKEN", "KEY"} {
			if strings.Contains(strings.ToUpper(key), word) {
				secrets = append(secrets, value)
				break
			}
		}
	}
	return secrets
}

// compose prints and runs a docker compose command whose output matters only when it fails.
func (s fullStack) compose(ctx context.Context, args ...string) error {
	args = append([]string{"-f", "compose.yaml"}, args...)
	progress(s.out, "+ docker compose %s\n", strings.Join(args, " "))
	if msg, err := runCompose(ctx, s.dir, nil, nil, args...); err != nil {
		return s.failure("compose "+strings.Join(args, " "), fmt.Errorf("%w: %s", err, bytes.TrimSpace(msg)))
	}
	return nil
}

// stream prints and runs a docker command with its own stdin and stdout.
func (s fullStack) stream(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
	line := strings.Join(args, " ")
	progress(s.out, "+ docker %s\n", line)
	if err := runDocker(ctx, s.dir, stdin, stdout, args...); err != nil {
		return s.failure(line, err)
	}
	return nil
}

// failure describes a failed docker command without the passwords, which Compose can quote
// from .env, and without the row that PostgreSQL quotes from a dump.
func (s fullStack) failure(line string, err error) error {
	msg := err.Error()
	for _, detail := range []string{"\nDETAIL:", "\nCONTEXT:"} {
		msg, _, _ = strings.Cut(msg, detail)
	}
	msg = redactDatabaseURL(msg, s.dsn)
	for _, secret := range s.secrets {
		msg = strings.ReplaceAll(msg, secret, "[redacted]")
	}
	return fmt.Errorf("docker %s failed: %s", line, trimTail(msg, 1000))
}

// fullStep is one step of a full backup or restore. do is what the step does, as a verb phrase.
type fullStep struct {
	do  string
	run func() error
}

// runSteps runs the steps in order and stops at the first that fails, or when ctx is cancelled.
func runSteps(ctx context.Context, steps []fullStep) error {
	for _, s := range steps {
		err := context.Cause(ctx)
		if err == nil {
			err = s.run()
			if cause := context.Cause(ctx); err != nil && cause != nil {
				err = cause
			}
		}
		if err != nil {
			return fmt.Errorf("could not %s: %w", s.do, err)
		}
	}
	return nil
}

// fullBackup stops inbaid and Stalwart, copies everything a rollback needs into a new folder,
// and starts them again, also when a step fails. A folder without backup.json is incomplete.
func fullBackup(ctx context.Context, opts fullBackupOptions, getenv func(string) string) (fullBackupResult, error) {
	in, err := loadFullInstall(ctx, opts.ConfigPath, opts.Progress, getenv)
	if err != nil {
		return fullBackupResult{}, err
	}
	if in.service.installed {
		if err := needSudo(); err != nil {
			return fullBackupResult{}, err
		}
	}
	inbai, inbaid, err := installedPrograms()
	if err != nil {
		return fullBackupResult{}, fmt.Errorf("%w. A full backup holds both programs from one folder. Follow %s", err, backupByHand)
	}
	project, err := stackProject(in)
	if err != nil {
		return fullBackupResult{}, err
	}
	// The image of the running stack is on this host, so the volume check pulls nothing.
	image, err := stackImage(ctx, in.stack)
	if err != nil {
		return fullBackupResult{}, err
	}
	lock, err := takeLock(ctx, in.configPath)
	if err != nil {
		return fullBackupResult{}, err
	}
	defer lock.Release()
	created := fullNow()
	dir, err := makeBackupDir(opts.Dir, created)
	if err != nil {
		return fullBackupResult{}, err
	}

	res := fullBackupResult{Dir: dir, Version: version.Version, ServiceRestarted: in.service.active}
	file := func(name string) string { return filepath.Join(dir, name) }
	var stoppedInbaid, stoppedStalwart bool
	err = runSteps(ctx, []fullStep{
		{"stop inbaid", func() error {
			// Also when it did not run a moment ago: a connection to the socket can have
			// started it since.
			if !in.service.installed {
				return nil
			}
			err := runHost(ctx, opts.Progress, true, "systemctl", "stop", serviceName)
			stoppedInbaid = in.service.active && (err == nil || !inbaidActive(context.WithoutCancel(ctx)))
			return err
		}},
		{"stop Stalwart", func() error {
			stoppedStalwart = true
			return in.stack.compose(ctx, "stop", "stalwart")
		}},
		{"write version.txt", func() error {
			return writeNewFile(file("version.txt"), 0o600, strings.NewReader(version.String(version.CLI)+"\n"))
		}},
		{"copy the inbAI database", func() error { return runSnapshot("backup", file(snapshotName), in) }},
		{"copy the Stalwart database", func() error {
			return dumpToFile(file(stalwartDumpName), func(w io.Writer) error {
				return in.stack.stream(ctx, nil, w, "compose", "-f", "compose.yaml", "exec", "-T", "postgres", "pg_dump", "-U", "stalwart", "-d", "stalwart")
			})
		}},
		{"check the Stalwart volume", func() error {
			archived, err := archiveVolume(ctx, in, project, image, file(volumeArchiveName))
			if archived {
				res.VolumeArchive = volumeArchiveName
			}
			return err
		}},
		{"copy config.json", func() error { return copyFile(in.configPath, file(savedConfigName), 0o600) }},
		{"copy the stack folder", func() error { return copyStack(in.stack.dir, dir) }},
		{"copy the programs", func() error {
			if err := os.Mkdir(file("bin"), 0o700); err != nil {
				return err
			}
			if err := copyFile(inbai, file("bin/inbai"), 0o755); err != nil {
				return err
			}
			return copyFile(inbaid, file("bin/inbaid"), 0o755)
		}},
		// Last, so a folder that has it is complete.
		{"write backup.json", func() error {
			raw, err := json.MarshalIndent(backupManifest{
				Version: version.Version, CreatedAt: created.UTC(), ProgramDir: filepath.Dir(inbai),
				ConfigPath: in.configPath, ServiceActive: in.service.active,
			}, "", "  ")
			if err != nil {
				return err
			}
			return writeNewFile(file(manifestName), 0o600, bytes.NewReader(append(raw, '\n')))
		}},
	})
	var noteErr error
	started, slow, startErr := startAgain(ctx, in.stack, in.cfg.StalwartURL, opts.Progress, stoppedStalwart, stoppedInbaid, func(stalwartUp bool) (kept bool) {
		kept, noteErr = in.keepStopped(lock, stalwartUp)
		return kept
	})
	startErr = errors.Join(startErr, noteErr)
	if err == nil && slow == "" && startErr == nil {
		return res, nil
	}
	lines := []string{}
	switch {
	case err == nil && startErr == nil: // all is started, but Stalwart does not answer
		lines = append(lines, "the backup in "+dir+" is complete.")
	case err == nil:
		lines = append(lines, "the backup in "+dir+" is complete, but not everything runs again.")
	default:
		lines = append(lines, err.Error(), "The folder "+dir+" is incomplete. Do not restore from it. Delete it and run the backup again.")
	}
	if started != "" {
		lines = append(lines, started)
	}
	if slow != "" {
		lines = append(lines, slow)
	}
	if startErr != nil {
		lines = append(lines, startErr.Error())
	}
	return fullBackupResult{}, errors.New(strings.Join(lines, "\n"))
}

// takeLock takes the lock that inbaid waits for, so a connection to the socket cannot start
// it in the middle of the work. The lock file is next to the config path of the service, which
// can be another name for the same file. When this user cannot see where that is, inbaid would
// not wait for the lock, so that is an error.
func takeLock(ctx context.Context, configPath string) (*config.Lock, error) {
	var path string
	var err error
	if serviceEnv.checkHost() == nil { // otherwise no service can start inbaid
		path, err = serviceEnv.unitConfig(ctx)
	}
	if errors.Is(err, errNoUnitConfig) {
		return nil, fmt.Errorf("could not find out which config the inbaid service uses, so nothing would keep it stopped: %w. Set Environment=INBAI_CONFIG=%s in the unit, or follow %s", err, configPath, backupByHand)
	}
	if err != nil {
		return nil, fmt.Errorf("could not find out which config the inbaid service uses, so nothing would keep it stopped: %w", err)
	}
	if path != "" {
		switch _, err := os.Stat(path); {
		case err == nil:
			configPath = path
		case !errors.Is(err, os.ErrNotExist):
			return nil, fmt.Errorf("the inbaid service uses %s, and this user cannot look at it, so nothing would keep the service stopped: %w. Run this command as the user that the config belongs to", path, err)
		}
	}
	lock, err := config.TakeLock(configPath)
	if errors.Is(err, config.ErrLocked) {
		return nil, fmt.Errorf("%w (it holds %s). Wait until it is done", err, config.LockPath(configPath))
	}
	if err != nil {
		return nil, fmt.Errorf("lock file: %w", err)
	}
	return lock, nil
}

// stalwartNote is the note that keeps inbaid stopped after a backup that could not start
// Stalwart again.
const stalwartNote = "a backup could not start Stalwart again. When Stalwart runs, run: " + serviceInstallCommand

// keepStopped writes the note that keeps the inbaid service stopped after this command has
// ended, because the next connection to the socket would start it. When Stalwart runs, it
// takes away the note of an earlier backup. kept says whether the service stays stopped.
func (in fullInstall) keepStopped(lock *config.Lock, stalwartUp bool) (kept bool, err error) {
	if !stalwartUp && in.service.installed {
		return true, lock.SetNote(stalwartNote)
	}
	note, err := lock.Note()
	if err == nil && stalwartUp && note == stalwartNote {
		err = lock.SetNote("")
	}
	return false, err
}

// startAgain starts what a backup stopped. It runs after a failure and after Ctrl-C too, so
// it does not stop when ctx is cancelled. inbaid needs Stalwart, so without Stalwart it stays
// stopped. note is called before inbaid starts, with false when Stalwart did not start, and
// says whether the service is kept stopped. inbaid starts after Stalwart answers at stalwartURL,
// or after stalwartWait, and then slow says that it did not answer. slow is empty otherwise.
func startAgain(ctx context.Context, stack fullStack, stalwartURL string, out io.Writer, stalwart, inbaid bool, note func(bool) bool) (line, slow string, err error) {
	base := context.WithoutCancel(ctx)
	ctx, cancel := context.WithTimeout(base, restartBudget)
	defer cancel()
	var started, failed []string
	startInbaid := strings.Join(hostCommand(true, "systemctl", "start", serviceName), " ")
	if stalwart {
		if err := stack.compose(ctx, "start", "stalwart"); err != nil {
			failed = append(failed, fmt.Sprintf("Stalwart is stopped: %s\nIf another program uses its port, stop that program first. Then start Stalwart by hand. In %s, run: docker compose start stalwart", err, stack.dir))
			// Also when inbaid did not run before, because the next connection would start it.
			if note(false) {
				failed = append(failed, "inbaid is stopped too, because it needs Stalwart, and it stays stopped. When Stalwart runs, start inbaid again with: "+serviceInstallCommand)
			}
			inbaid = false
		} else {
			note(true)
			started = append(started, "Stalwart")
			if stalwartURL != "" {
				progress(out, "Waiting for Stalwart to answer...\n")
				waitCtx, stopWait := context.WithTimeout(base, stalwartWait)
				defer stopWait()
				if err := waitForURL(waitCtx, strings.TrimRight(stalwartURL, "/")+"/jmap/", true); err != nil {
					slow = fmt.Sprintf("Stalwart was started, but it did not answer within %s: %s\nRead its log. In %s, run: docker compose logs stalwart", stalwartWait, err, stack.dir)
				}
			}
		}
	}
	if inbaid {
		// Its own time, which the wait for Stalwart does not use up.
		ctx, cancel := context.WithTimeout(base, restartBudget)
		defer cancel()
		if err := runHost(ctx, out, true, "systemctl", "start", serviceName); err != nil {
			failed = append(failed, fmt.Sprintf("inbaid is stopped: %s\nStart it by hand: %s", err, startInbaid))
		} else {
			started = append(started, serviceName)
		}
	}
	switch len(started) {
	case 1:
		line = started[0] + " is started again."
	case 2:
		line = strings.Join(started, " and ") + " are started again."
	}
	if len(failed) > 0 {
		return line, slow, errors.New(strings.Join(failed, "\n"))
	}
	return line, slow, nil
}

// installedPrograms returns the running inbai and the inbaid next to it.
func installedPrograms() (inbai, inbaid string, err error) {
	if inbai, err = serviceEnv.executable(); err == nil {
		// A package manager can put a link on PATH. The folder of the real file is the one a
		// restore writes to, so it never replaces a link.
		inbai, err = filepath.EvalSymlinks(inbai)
	}
	if err != nil {
		return "", "", fmt.Errorf("cannot tell where inbai is installed: %w", err)
	}
	if inbaid, err = serviceEnv.findInbaid(""); err == nil {
		inbaid, err = filepath.EvalSymlinks(inbaid)
	}
	if err != nil || filepath.Dir(inbaid) != filepath.Dir(inbai) {
		return "", "", fmt.Errorf("there is no inbaid next to %s", inbai)
	}
	return inbai, inbaid, nil
}

// stackImage returns the image id of the stack's postgres container.
func stackImage(ctx context.Context, stack fullStack) (string, error) {
	var out bytes.Buffer
	if err := stack.stream(ctx, nil, &out, "compose", "-f", "compose.yaml", "images", "-q", "postgres"); err != nil {
		return "", err
	}
	ids := strings.Fields(out.String())
	if len(ids) == 0 {
		return "", fmt.Errorf("the stack in %s has no postgres container. Start the stack first: docker compose up -d", stack.dir)
	}
	return ids[0], nil
}

// backupDirTakenError says that the backup folder holds files already.
type backupDirTakenError struct{ dir string }

func (e *backupDirTakenError) Error() string {
	return e.dir + " already exists and is not empty. Choose another folder with --dir"
}

// makeBackupDir creates the backup folder, or takes an empty one, with mode 0700.
func makeBackupDir(dir string, now time.Time) (string, error) {
	if dir == "" {
		home, err := userHomeDir()
		if err != nil {
			return "", fmt.Errorf("home directory: %w. Pass --dir", err)
		}
		dir = filepath.Join(home, "inbai-backup-"+now.Format("20060102-1504")+"-"+version.Version)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("backup folder: %w", err)
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return "", &backupDirTakenError{dir}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("backup folder: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("backup folder: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", fmt.Errorf("backup folder: %w", err)
	}
	return dir, nil
}

// runSnapshot runs the --file backup or restore for the database of the stack. Its error is
// what that command prints, which never holds the database address.
func runSnapshot(name, file string, in fullInstall) error {
	var stderr bytes.Buffer
	if code := fullSnapshot(name, file, in.configPath, false, io.Discard, &stderr, in.getenv); code != 0 {
		return errors.New(strings.TrimPrefix(strings.TrimSpace(stderr.String()), name+": "))
	}
	return nil
}

// stackProject returns the Compose project name of the stack, which starts the name of its
// volumes.
func stackProject(in fullInstall) (string, error) {
	// Compose takes the project name from the environment first, then from .env.
	project := strings.TrimSpace(in.getenv("COMPOSE_PROJECT_NAME"))
	if project == "" {
		project = readEnvValue(filepath.Join(in.stack.dir, ".env"), "COMPOSE_PROJECT_NAME")
	}
	if project == "" {
		return "", fmt.Errorf("there is no COMPOSE_PROJECT_NAME in %s", filepath.Join(in.stack.dir, ".env"))
	}
	// The name becomes part of a docker argument.
	if !composeProjectName.MatchString(project) {
		return "", errors.New(composeProjectNameRule)
	}
	return project, nil
}

// composeProjectName matches the project names that Compose allows.
var composeProjectName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

const composeProjectNameRule = "COMPOSE_PROJECT_NAME may hold only lowercase letters, digits, - and _, and must start with a letter or a digit"

// archiveVolume copies the Stalwart volume to file when the volume holds files. Stalwart keeps
// its data in PostgreSQL in this stack, so the volume is normally empty.
func archiveVolume(ctx context.Context, in fullInstall, project, image, file string) (bool, error) {
	run := func(w io.Writer, program string, args ...string) error {
		argv := []string{"run", "--rm", "--pull", "never", "--network", "none", "-v", project + "_stalwart:/data:ro", "--entrypoint", program, image}
		return in.stack.stream(ctx, nil, w, append(argv, args...)...)
	}
	var list bytes.Buffer
	if err := run(&list, "ls", "-A", "/data"); err != nil {
		return false, err
	}
	if strings.TrimSpace(list.String()) == "" {
		return false, nil
	}
	err := dumpToFile(file, func(w io.Writer) error { return run(w, "tar", "-czf", "-", "-C", "/data", ".") })
	return err == nil, err
}

// dumpToFile writes what dump produces to a new file with mode 0600. No output is a failure.
func dumpToFile(path string, dump func(io.Writer) error) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = dump(f)
	info, statErr := f.Stat()
	if err = errors.Join(err, statErr, f.Close()); err != nil {
		return err
	}
	if info.Size() == 0 {
		return fmt.Errorf("%s is empty", filepath.Base(path))
	}
	return nil
}

// writeNewFile writes a new file with exactly mode, whatever the umask is.
func writeNewFile(path string, mode os.FileMode, r io.Reader) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close(), os.Chmod(path, mode))
}

func copyFile(src, dst string, mode os.FileMode) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return writeNewFile(dst, mode, f)
}

// copyStack copies the stack folder to stack in the backup folder, and closes .env.
func copyStack(stackDir, backupDir string) error {
	// A backup folder inside the stack folder must not copy itself.
	skip, err := os.Stat(backupDir)
	if err != nil {
		return err
	}
	dst := filepath.Join(backupDir, "stack")
	if err := copyTree(stackDir, dst, skip); err != nil {
		return err
	}
	return os.Chmod(filepath.Join(dst, ".env"), 0o600)
}

// copyTree copies a directory with the modes of its files and folders.
func copyTree(src, dst string, skip os.FileInfo) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.Mkdir(dst, 0o700); err != nil {
		return err
	}
	for _, e := range entries {
		from, to := filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())
		fi, err := e.Info()
		if err != nil {
			return err
		}
		switch {
		case os.SameFile(fi, skip):
			continue
		case fi.IsDir():
			err = copyTree(from, to, skip)
		case fi.Mode()&os.ModeSymlink != 0:
			var target string
			if target, err = os.Readlink(from); err == nil {
				err = os.Symlink(target, to)
			}
		case fi.Mode().IsRegular():
			err = copyFile(from, to, fi.Mode().Perm())
		default:
			err = fmt.Errorf("%s is not a regular file", from)
		}
		if err != nil {
			return err
		}
	}
	return os.Chmod(dst, info.Mode().Perm())
}

// restoreCommand is the command line that restores the backup in dir.
func restoreCommand(dir string, withMail bool, configPath string) string {
	line := shellWord(filepath.Join(dir, "bin", "inbai")) + " restore --full " + shellWord(dir)
	if withMail {
		line += " --with-mail"
	}
	if configPath != "" {
		line += " --config " + shellWord(configPath)
	}
	return line
}

// shellWord quotes s for a command the user copies, when it needs quotes.
func shellWord(s string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+:@", r)
	}
	if s != "" && strings.IndexFunc(s, func(r rune) bool { return !plain(r) }) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
