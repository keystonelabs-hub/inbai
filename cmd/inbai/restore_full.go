// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/version"
)

// Tests replace these.
var (
	fileOwner                 = statOwner
	restoreInit               = initCmd
	confirmInput    io.Reader = os.Stdin
	confirmTerminal           = func() bool {
		info, err := os.Stdin.Stat()
		return err == nil && info.Mode()&os.ModeCharDevice != 0
	}
	// dirWritable reports whether this user can put a file in dir.
	dirWritable = func(dir string) bool {
		f, err := os.CreateTemp(dir, ".inbai-*.tmp")
		if err != nil {
			return false
		}
		return errors.Join(f.Close(), os.Remove(f.Name())) == nil
	}
)

// fullRestoreOptions are the inputs of a full restore.
type fullRestoreOptions struct {
	Dir string
	// WithMail also replaces the Stalwart database and config.json.
	WithMail bool
	// Yes skips the question.
	Yes bool
	// ConfigPath is the --config value, or empty for the path in backup.json.
	ConfigPath string
}

// fullRestore is a checked restore. The fields under state say how far it got, so a failure
// can tell what the host looks like.
type fullRestore struct {
	fullInstall
	dir      string
	withMail bool
	manifest backupManifest
	// sudoInstall says the program directory needs sudo.
	sudoInstall bool
	// public says the stack publishes its ports, so init runs with --public.
	public bool
	stderr io.Writer
	// lock keeps an inbaid that starts away from the databases.
	lock *config.Lock

	// state
	inbaidState   string
	programsState string
	configState   string
	stalwartState string
	mailState     string
	inbaiState    string
	// noMailDB says the Stalwart database may be gone, which makes the next dropdb fail.
	noMailDB bool
}

func restoreFullCmd(opts fullRestoreOptions, stdout, stderr io.Writer, getenv func(string) string) int {
	r, err := planFullRestore(context.Background(), opts, stderr, getenv)
	if err != nil {
		writef(stderr, "restore: %s\nNothing was changed.\n", err)
		return 1
	}
	// inbai init, which the restore runs, writes the config.
	if problem := configOwnerProblem(r.configPath); problem != "" {
		writef(stderr, "restore: %s\nNothing was changed.\n", problem)
		return 2
	}
	if !opts.Yes && !confirmTerminal() {
		writef(stderr, "restore: standard input is not a terminal, so there is nobody to ask. Pass --yes to restore without a question.\nNothing was changed.\n")
		return 2
	}
	writef(stdout, "%s", r.describe())
	if !opts.Yes && !confirmed(stdout) {
		return 1
	}
	// Only from here on, so Ctrl-C at the question stops the command at once.
	ctx, stop := interruptible(context.Background())
	defer stop()
	if r.lock, err = takeLock(ctx, r.configPath); err != nil {
		writef(stderr, "restore: %s\nNothing was changed.\n", err)
		return 1
	}
	defer r.lock.Release()
	if err := runSteps(ctx, r.steps(ctx)); err != nil {
		writef(stderr, "restore: %s\n%s", err, r.report(restoreCommand(r.dir, opts.WithMail, opts.ConfigPath)))
		if sig, ok := interruption(ctx); ok {
			return sig.exitCode()
		}
		return 1
	}
	if !r.service.installed {
		writef(stdout, "inbaid is not installed as a service. Start inbaid serve now.\n")
	}
	what := "the programs and the inbAI database"
	if r.withMail {
		what = "the programs, config.json, the Stalwart database and the inbAI database"
	}
	writef(stdout, "Restored %s of inbAI %s from %s. Every hosted MCP client must sign in again.\n", what, r.manifest.Version, r.dir)
	return 0
}

// confirmed asks the user to type yes, and says that nothing was changed when they do not.
func confirmed(stdout io.Writer) bool {
	writef(stdout, "Type yes to continue: ")
	answer, _ := bufio.NewReader(confirmInput).ReadString('\n')
	if strings.TrimSpace(answer) != "yes" {
		writef(stdout, "\nNothing was changed.\n")
		return false
	}
	return true
}

// planFullRestore checks the backup folder and the host. It changes nothing.
func planFullRestore(ctx context.Context, opts fullRestoreOptions, stderr io.Writer, getenv func(string) string) (*fullRestore, error) {
	if serviceEnv.goos == "windows" {
		return nil, errors.New("--full needs Linux or macOS")
	}
	dir, err := filepath.Abs(opts.Dir)
	if err == nil {
		dir, err = filepath.EvalSymlinks(dir)
	}
	if err != nil {
		return nil, fmt.Errorf("backup folder: %w", err)
	}
	if err := checkBackupDir(dir, opts.WithMail); err != nil {
		return nil, err
	}
	m, err := readManifest(filepath.Join(dir, manifestName))
	if err != nil {
		return nil, err
	}
	if m.Version != version.Version {
		// init writes the stack files that are built into the running program.
		return nil, fmt.Errorf("the backup is from inbAI %s and this program is %s. Run the one in the backup: %s", m.Version, version.Version, restoreCommand(dir, opts.WithMail, opts.ConfigPath))
	}
	configPath := opts.ConfigPath
	if configPath == "" {
		configPath = m.ConfigPath
	}
	in, err := loadFullInstall(ctx, configPath, stderr, getenv)
	if err != nil {
		return nil, err
	}
	// The stack as it is now decides the mode. init stops when config.json says public and
	// the stack does not, so that is refused here, before anything is replaced.
	public := stackEnvPublic(in.stack.dir)
	if !public && alreadyPublicInstall(in.cfg, in.stack.dir) {
		return nil, fmt.Errorf("cannot tell whether this host is public or local: %s has the publicUrl of a public install, but the stack does not publish its ports. Run inbai init with --public or --local first, then run the restore again", in.configPath)
	}
	if opts.WithMail {
		saved, err := readFullConfig(filepath.Join(dir, savedConfigName))
		if err != nil {
			return nil, err
		}
		if saved.StackDir != in.cfg.StackDir || saved.Domain != in.cfg.Domain {
			return nil, fmt.Errorf("the saved config.json is for another domain or stack folder than %s, so this backup is not from this install", in.configPath)
		}
		if !public && alreadyPublicInstall(saved, in.stack.dir) {
			return nil, errors.New("the backup is from a public install, and this host is a local trial now. Run inbai init --public first, or restore without --with-mail")
		}
	}
	r := &fullRestore{
		fullInstall: in, dir: dir, withMail: opts.WithMail, manifest: m, stderr: stderr, public: public,
		inbaidState:   "inbaid is not running.",
		programsState: "The programs in " + m.ProgramDir + " were not replaced.",
		configState:   "config.json was not replaced.",
		stalwartState: "Stalwart was not stopped.",
		mailState:     "The Stalwart database was not changed.",
		inbaiState:    "The inbAI database was not restored.",
	}
	if in.service.active {
		r.inbaidState = "inbaid was not stopped."
	}
	if info, err := os.Stat(m.ProgramDir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("the programs came from %s, which is not a folder on this host", m.ProgramDir)
	}
	r.sudoInstall = !dirWritable(m.ProgramDir)
	if r.sudoInstall || in.service.installed {
		if err := needSudo(); err != nil {
			return nil, err
		}
	}
	// Reads only. It fails while nothing is stopped when Docker does not answer.
	if err := r.stack.compose(ctx, "ps", "-q"); err != nil {
		return nil, err
	}
	return r, nil
}

// checkBackupDir refuses a folder that is not a complete backup, or that another user could
// have written: the restore installs programs from it.
func checkBackupDir(dir string, withMail bool) error {
	files := []string{manifestName, snapshotName, "bin/inbai", "bin/inbaid"}
	if withMail {
		files = append(files, stalwartDumpName, savedConfigName)
	}
	for _, name := range files {
		info, err := os.Lstat(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s has no %s, so it is not a complete backup made by inbai backup --full", dir, name)
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", filepath.Join(dir, name))
		}
		if info.Size() == 0 {
			return fmt.Errorf("%s is empty, so the backup cannot be restored", filepath.Join(dir, name))
		}
	}
	for _, name := range append([]string{".", "bin"}, files...) {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if uid, ok := fileOwner(info); !ok || uid != serviceEnv.euid() {
			return fmt.Errorf("%s is not owned by the user that runs this command. Run it as the user that made the backup", path)
		}
		if info.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("%s is writable by other users. Check that nobody changed the backup, then run: chmod -R go-w %s", path, shellWord(dir))
		}
	}
	return checkFoldersAbove(dir)
}

// checkFoldersAbove refuses a backup folder that another user could swap for their own while
// the restore runs: every folder above it must belong to this user or to root, and only its
// owner may write to it, unless it is sticky like /tmp.
func checkFoldersAbove(dir string) error {
	const move = "Move the backup to a folder that only you can write to, such as your home folder"
	for parent := filepath.Dir(dir); ; parent = filepath.Dir(parent) {
		info, err := os.Lstat(parent)
		if err != nil {
			return err
		}
		if uid, ok := fileOwner(info); !ok || (uid != 0 && uid != serviceEnv.euid()) {
			return fmt.Errorf("%s, a folder above the backup, belongs to another user, who could swap the backup while the restore runs. %s", parent, move)
		}
		if info.Mode().Perm()&0o022 != 0 && info.Mode()&os.ModeSticky == 0 {
			return fmt.Errorf("%s, a folder above the backup, is writable by other users, who could swap the backup while the restore runs. %s", parent, move)
		}
		if parent == filepath.Dir(parent) {
			return nil
		}
	}
}

func readManifest(path string) (backupManifest, error) {
	var m backupManifest
	raw, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("%s: %w", path, err)
	}
	if m.Version == "" || !filepath.IsAbs(m.ProgramDir) || !filepath.IsAbs(m.ConfigPath) {
		return m, fmt.Errorf("%s lacks the version, the program folder or the config path", path)
	}
	return m, nil
}

// describe says what the restore replaces and what is lost.
func (r *fullRestore) describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "This rolls this host back to inbAI %s, from the backup made at %s.\n", r.manifest.Version, r.manifest.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"))
	fmt.Fprintf(&b, "  Backup:   %s\n  Programs: %s\n  Config:   %s\n", r.dir, r.manifest.ProgramDir, r.configPath)
	b.WriteString("It replaces the programs and the inbAI database. Agents, keys, grants and events made after the backup are lost.\n")
	if r.withMail {
		b.WriteString("It also replaces config.json and the Stalwart database. All mail and inboxes that came after the backup are lost.\n")
	} else {
		b.WriteString("It does not replace the Stalwart database, so mail and inboxes stay.\n")
	}
	b.WriteString("Keys, tokens and secrets that you revoked or replaced after the backup work again. If one of them had leaked, replace it again after the restore.\n")
	b.WriteString("inbaid is stopped while it runs, and Stalwart restarts.\n")
	return b.String()
}

func (r *fullRestore) steps(ctx context.Context) []fullStep {
	file := func(name string) string { return filepath.Join(r.dir, name) }
	steps := []fullStep{
		{"stop inbaid", func() error {
			// Also when it did not run a moment ago: a connection to the socket can have
			// started it since.
			if !r.service.installed {
				return nil
			}
			r.inbaidState = "inbaid may be stopped."
			if err := runHost(ctx, r.stderr, true, "systemctl", "stop", serviceName); err != nil {
				return err
			}
			// The lock ends with this command. After a restore that did not finish, this note
			// keeps the next connection from starting inbaid on databases that are half replaced.
			r.inbaidState = "inbaid is stopped, and stays stopped until a restore finishes or you run " + serviceInstallCommand + "."
			return r.lock.SetNote("a restore did not finish. Run it again: " + restoreCommand(r.dir, r.withMail, r.configPath))
		}},
		{"put the programs back", func() error {
			r.programsState = "The programs in " + r.manifest.ProgramDir + " may be partly replaced."
			for _, name := range []string{"inbai", "inbaid"} {
				if err := runHost(ctx, r.stderr, r.sudoInstall, "install", "-m", "0755", file("bin/"+name), filepath.Join(r.manifest.ProgramDir, name)); err != nil {
					return err
				}
			}
			r.programsState = "The programs in " + r.manifest.ProgramDir + " are the ones from the backup."
			return nil
		}},
	}
	if r.withMail {
		steps = append(steps, r.mailSteps(ctx)...)
	}
	return append(steps,
		fullStep{"run inbai init", func() error { return r.runInit() }},
		fullStep{"restore the inbAI database", func() error {
			if err := runSnapshot("restore", file(snapshotName), r.fullInstall); err != nil {
				return err
			}
			r.inbaiState = "The inbAI database is restored."
			return nil
		}},
		fullStep{"start inbaid", func() error {
			if !r.service.installed {
				return nil
			}
			if err := r.lock.SetNote(""); err != nil {
				return err
			}
			r.inbaidState = "inbaid may be stopped."
			// Not start: a connection can have started the inbaid from before, which waits.
			if err := runHost(ctx, r.stderr, true, "systemctl", "restart", serviceName); err != nil {
				return err
			}
			r.lock.Release()
			r.inbaidState = "inbaid was started."
			apiURL := apiURLOrDefault(r.cfg.APIURL)
			if err := serviceEnv.waitHealthy(ctx, apiURL); err != nil {
				return fmt.Errorf("%s/healthz did not answer 200 within %s (%w). Read the log with: %s", apiURL, serviceEnv.healthTimeout, err, serviceLogCommand)
			}
			return nil
		}},
	)
}

// mailSteps put config.json and the Stalwart database back.
func (r *fullRestore) mailSteps(ctx context.Context) []fullStep {
	return []fullStep{
		{"put config.json back", func() error {
			saved := filepath.Join(r.dir, savedConfigName)
			cfg, err := readFullConfig(saved)
			if err != nil {
				return err
			}
			tmp := r.configPath + ".restore.tmp"
			_ = os.Remove(tmp) // left by a restore that was killed
			if err := copyFile(saved, tmp, 0o600); err != nil {
				_ = os.Remove(tmp)
				return err
			}
			if err := os.Rename(tmp, r.configPath); err != nil {
				_ = os.Remove(tmp)
				return err
			}
			r.cfg = cfg
			r.configState = "config.json is the one from the backup."
			return nil
		}},
		{"start PostgreSQL", func() error { return r.stack.compose(ctx, "up", "-d", "--wait", "postgres") }},
		{"stop Stalwart", func() error {
			r.stalwartState = "Stalwart may be stopped."
			if err := r.stack.compose(ctx, "stop", "stalwart"); err != nil {
				return err
			}
			r.stalwartState = "Stalwart is stopped."
			return nil
		}},
		{"drop the Stalwart database", func() error {
			r.noMailDB = true
			r.mailState = "The Stalwart database may be dropped."
			if err := r.stack.compose(ctx, "exec", "-T", "postgres", "dropdb", "-U", "stalwart", "stalwart"); err != nil {
				return err
			}
			r.mailState = "The Stalwart database is dropped. Its copy is " + filepath.Join(r.dir, stalwartDumpName) + "."
			return nil
		}},
		{"create the Stalwart database", func() error {
			if err := r.stack.compose(ctx, "exec", "-T", "postgres", "createdb", "-U", "stalwart", "stalwart"); err != nil {
				return err
			}
			r.noMailDB = false
			r.mailState = "The Stalwart database is not loaded completely. Its copy is " + filepath.Join(r.dir, stalwartDumpName) + "."
			return nil
		}},
		{"load the Stalwart database", func() error {
			dump, err := os.Open(filepath.Join(r.dir, stalwartDumpName))
			if err != nil {
				return err
			}
			defer func() { _ = dump.Close() }()
			if err := r.stack.stream(ctx, dump, io.Discard, "compose", "-f", "compose.yaml", "exec", "-T", "postgres", "psql", "-U", "stalwart", "-d", "stalwart", "-v", "ON_ERROR_STOP=1", "-q"); err != nil {
				return err
			}
			r.mailState = "The Stalwart database is the one from the backup."
			return nil
		}},
	}
}

// runInit runs inbai init with the stored settings. Its summary is not shown: the connect code
// in it stops working when the inbAI database is restored.
func (r *fullRestore) runInit() error {
	args := []string{"--domain", r.cfg.Domain, "--config", r.configPath, "--no-service"}
	if r.public {
		args = append(args, "--public")
	}
	progress(r.stderr, "+ inbai init %s\n", strings.Join(args, " "))
	r.stalwartState = "Stalwart may be stopped or not set up completely."
	if code := restoreInit(args, io.Discard, r.stderr, r.getenv); code != 0 {
		return fmt.Errorf("it stopped with exit code %d. Its message is above", code)
	}
	r.stalwartState = "Stalwart is started."
	return nil
}

// report says what state a failed restore left the host in, and what to run next.
func (r *fullRestore) report(again string) string {
	lines := []string{"The restore did not finish. Nothing is undone. This is the state of the host:"}
	for _, s := range []string{r.inbaidState, r.programsState, r.configState, r.stalwartState, r.mailState, r.inbaiState} {
		lines = append(lines, "  "+s)
	}
	if r.noMailDB {
		lines = append(lines, "If there is no database named stalwart, first run this in "+r.stack.dir+":", "  docker compose exec -T postgres createdb -U stalwart stalwart")
	}
	lines = append(lines, "Fix the cause, then run the restore again:", "  "+again)
	return strings.Join(lines, "\n") + "\n"
}
