// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/keystonelabs-hub/inbai/internal/version"
)

const (
	upgradeUsage     = "inbai upgrade [--version X.Y.Z] [--dry-run] [--yes] [--no-backup] [--config path]"
	upgradeByScript  = "docs/guides/install.md#upgrade-with-the-install-script"
	upgradeChangelog = "https://github.com/keystonelabs-hub/inbai/blob/main/CHANGELOG.md"
	noBackupMade     = "No backup was made, so there is no one-command rollback."
)

// upgradeExec runs one of the new programs with the terminal on stdin. Tests replace it.
var upgradeExec = func(ctx context.Context, env []string, stdout, stderr io.Writer, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// init undoes what it started when it is interrupted, so it is not killed.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	return cmd.Run()
}

type upgradeOptions struct {
	// Version is the --version value without a leading v, or empty for the newest release.
	Version    string
	DryRun     bool
	Yes        bool
	NoBackup   bool
	ConfigPath string
}

// upgrade is a checked upgrade. The fields under state say how far it got, so a failure can
// tell what the host looks like.
type upgrade struct {
	fullInstall
	opts     upgradeOptions
	from, to string
	// programs is the folder of the running inbai and its inbaid.
	programs string
	// sudoInstall says the program folder needs sudo.
	sudoInstall    bool
	public         bool
	stdout, stderr io.Writer

	// state
	state     string
	backupDir string
	replaced  bool // at least one program is the new one, or may be
}

func upgradeCmd(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		writef(stderr, "usage: %s\n", upgradeUsage)
		fs.PrintDefaults()
	}
	var opts upgradeOptions
	fs.StringVar(&opts.Version, "version", "", "release to install, such as 0.2.0 (default is the newest release)")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "print the plan and change nothing")
	fs.BoolVar(&opts.Yes, "yes", false, "do not ask for confirmation")
	fs.BoolVar(&opts.NoBackup, "no-backup", false, "do not make a full backup first; there is no one-command rollback then")
	fs.StringVar(&opts.ConfigPath, "config", "", "config file written by inbai init")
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
	given := opts.Version
	opts.Version = strings.TrimPrefix(given, "v")
	if _, ok := parseSemver(opts.Version); !ok && given != "" {
		writef(stderr, "upgrade: --version %q is not a version such as 0.2.0\nNothing was changed.\n", given)
		return 2
	}
	return runUpgrade(opts, stdout, stderr, getenv)
}

func runUpgrade(opts upgradeOptions, stdout, stderr io.Writer, getenv func(string) string) int {
	u, err := planUpgrade(context.Background(), opts, stdout, stderr, getenv)
	if err != nil {
		writef(stderr, "upgrade: %s\nNothing was changed.\n", err)
		return 1
	}
	if u.to == u.from {
		writef(stdout, "inbai %s is already installed. Nothing to do.\n", u.to)
		return 0
	}
	// The new inbai init writes the config. A dry run writes nothing.
	if !opts.DryRun {
		if problem := configOwnerProblem(u.configPath); problem != "" {
			writef(stderr, "upgrade: %s\nNothing was changed.\n", problem)
			return 2
		}
	}
	if !opts.DryRun && !opts.Yes && !confirmTerminal() {
		writef(stderr, "upgrade: standard input is not a terminal, so there is nobody to ask. Pass --yes to upgrade without a question.\nNothing was changed.\n")
		return 2
	}
	writef(stdout, "%s", u.describe())
	if opts.DryRun {
		writef(stdout, "This is a dry run. The release was not downloaded, nothing was written and no step was run.\n")
		return 0
	}
	if !opts.Yes && !confirmed(stdout) {
		return 1
	}
	tmp, err := os.MkdirTemp("", "inbai-upgrade-")
	if err != nil {
		writef(stderr, "upgrade: %s\nNothing was changed.\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	// Only from here on, so Ctrl-C at the question stops the command at once.
	ctx, stop := interruptible(context.Background())
	defer stop()
	if err := runSteps(ctx, u.steps(ctx, tmp, getenv)); err != nil {
		writef(stderr, "upgrade: %s\n%s", err, u.report())
		if sig, ok := interruption(ctx); ok {
			return sig.exitCode()
		}
		return 1
	}
	writef(stdout, "Upgraded inbAI %s to %s.\n%s", u.from, u.to, u.rollback())
	return 0
}

// planUpgrade checks the host and finds the version to install. It changes nothing.
func planUpgrade(ctx context.Context, opts upgradeOptions, stdout, stderr io.Writer, getenv func(string) string) (*upgrade, error) {
	if goos := serviceEnv.goos; goos != "linux" && goos != "darwin" {
		return nil, errors.New("inbai upgrade needs Linux or macOS")
	}
	if upgradeArch != "amd64" && upgradeArch != "arm64" {
		return nil, fmt.Errorf("there is no release for %s. Releases are for amd64 and arm64", upgradeArch)
	}
	in, err := loadStackInstall(opts.ConfigPath, stderr, getenv)
	var noStack noStackError
	if errors.As(err, &noStack) {
		return nil, fmt.Errorf("%s has no stackDir, so this install was made with --url or --no-docker, and inbai upgrade works only for the Docker stack of inbai init. Install the new programs with the install script, then run inbai init with the same --url or --no-docker. See %s", noStack.path, upgradeByScript)
	}
	if err != nil {
		return nil, err
	}
	inbai, _, err := installedPrograms()
	if err != nil {
		return nil, fmt.Errorf("%w. inbai upgrade replaces both programs in one folder. See %s", err, upgradeByScript)
	}
	u := &upgrade{fullInstall: in, opts: opts, from: version.Version, programs: filepath.Dir(inbai), stdout: stdout, stderr: stderr, state: "Nothing was changed."}
	if homebrewPath(inbai) {
		return nil, fmt.Errorf("%s is from Homebrew. Run brew upgrade inbai, then inbai init", inbai)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(u.programs), manifestName)); err == nil {
		return nil, fmt.Errorf("%s is a program in a backup folder. Run the installed inbai", inbai)
	}
	if opts.NoBackup {
		u.service = inbaidServiceState(ctx)
	} else if u.service, err = findInbaidService(ctx, in.cfg.APIURL); err != nil {
		return nil, err
	}
	var unclear bool
	if u.public, unclear = keepsPublic(in.cfg, in.stack.dir); unclear {
		return nil, fmt.Errorf("cannot tell whether this host is public or local: %s has the publicUrl of a public install, but the stack does not publish its ports. Run inbai init with --public or --local first", in.configPath)
	}

	if u.to = opts.Version; u.to == "" {
		if u.to, err = newestRelease(ctx); err != nil {
			return nil, fmt.Errorf("cannot look up the newest release: %w. Try again, or pass --version", err)
		}
	}
	if u.to == u.from {
		return u, nil
	}
	target, _ := parseSemver(u.to)
	if installed, ok := parseSemver(u.from); ok && target.compare(installed) < 0 {
		return nil, fmt.Errorf("%s is older than the installed %s, and inbai upgrade does not go back. To roll back, use inbai restore --full with a backup. See docs/guides/backup.md#roll-back-an-upgrade", u.to, u.from)
	}
	u.sudoInstall = serviceEnv.euid() != 0 && !dirWritable(u.programs)
	if u.sudoInstall || u.service.installed && serviceEnv.euid() != 0 {
		if _, err := serviceEnv.lookPath("sudo"); err != nil {
			why := "restart the inbaid service"
			if u.sudoInstall {
				why = "write to " + u.programs
			}
			return nil, fmt.Errorf("sudo is not installed, and this user cannot %s without it. Install sudo first", why)
		}
	}
	return u, nil
}

// homebrewPath reports whether Homebrew installed the program at path.
func homebrewPath(path string) bool {
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(filepath.Dir(path)), "/"), func(dir string) bool {
		dir = strings.ToLower(strings.TrimPrefix(dir, "."))
		return dir == "cellar" || dir == "homebrew" || dir == "linuxbrew"
	})
}

// describe says what the upgrade does.
func (u *upgrade) describe() string {
	mode, programs := "local trial", u.programs
	if u.public {
		mode = "public host"
	}
	if u.sudoInstall {
		programs += " (with sudo)"
	}
	backup := fmt.Sprintf("a new folder inbai-backup-<time>-%s in your home folder. Mail pauses for a short while during the copy.", u.from)
	if u.opts.NoBackup {
		backup = "no backup (--no-backup)"
	}
	return fmt.Sprintf(`This upgrades inbAI %s to %s.
  Domain:   %s
  Mode:     %s
  Programs: %s
  Config:   %s
  Backup:   %s
It replaces inbai and inbaid and runs the new inbai init, which keeps the stored settings.
Read the Upgrade lines of every version you skip: %s
`, u.from, u.to, u.cfg.Domain, mode, programs, u.configPath, backup, upgradeChangelog)
}

func (u *upgrade) steps(ctx context.Context, tmp string, getenv func(string) string) []fullStep {
	apiURL := apiURLOrDefault(u.cfg.APIURL)
	wasActive := u.service.active
	var oldPID string
	return []fullStep{
		{"download inbAI " + u.to, func() error { return downloadRelease(ctx, tmp, u.to, u.stderr) }},
		{"back up", func() error { return u.backup(ctx, getenv) }},
		{"replace the programs", func() error { return u.replacePrograms(ctx, tmp) }},
		{"check the new inbai", func() error {
			var out bytes.Buffer
			if err := u.runNew(ctx, &out, "version"); err != nil {
				return err
			}
			if got := strings.TrimSpace(out.String()); got != "inbai "+u.to {
				return fmt.Errorf("it says %q, not %q", trimTail(got, 200), "inbai "+u.to)
			}
			return nil
		}},
		{"run inbai init", func() error {
			// The new programs are in place, so an inbaid that starts from here on is the new one.
			if u.service.installed {
				oldPID = inbaidPID(ctx)
			}
			err := u.runNew(ctx, u.stdout, "init", "--config", u.configPath)
			if code, ok := childExit(err); ok {
				err = fmt.Errorf("it stopped with exit code %d", code)
			}
			if err != nil {
				u.state = fmt.Sprintf("The programs in %s are version %s. Fix the cause and run inbai init again.", u.programs, u.to)
				return err
			}
			u.state = fmt.Sprintf("The programs in %s are version %s, and inbai init is done.", u.programs, u.to)
			u.service = inbaidServiceState(ctx)
			return nil
		}},
		// init restarts the service only on a public host, and its own failure to do so does
		// not fail init. Without a restart the old inbaid still runs.
		{"restart inbaid", func() error {
			if oldPID == "" && !wasActive || oldPID != "" && inbaidPID(ctx) != oldPID {
				return nil
			}
			if err := runHost(ctx, u.stderr, true, "systemctl", "restart", serviceName); err != nil {
				return err
			}
			u.service.active = true
			return nil
		}},
		{"check inbaid", func() error {
			if !wasActive && !u.service.active {
				return nil
			}
			// init moves an install without the socket, and its failure to do so does not fail
			// init. Its message is above.
			if err := checkSocket(ctx, apiURL, u.configPath); err != nil {
				return err
			}
			urls := []string{apiURL + "/healthz"}
			// The public API host does not serve readyz.
			if _, ok := loopbackListenAddr(apiURL); ok {
				urls = append(urls, apiURL+"/readyz")
			}
			for _, url := range urls {
				if err := serviceEnv.waitOK(ctx, url); err != nil {
					return fmt.Errorf("%s did not answer 200 within %s (%w). Read the log with: %s", url, serviceEnv.healthTimeout, err, serviceLogCommand)
				}
			}
			u.state = fmt.Sprintf("The programs in %s are version %s, inbai init is done, and inbaid answers.", u.programs, u.to)
			return nil
		}},
		{"run inbai doctor", func() error {
			if !wasActive && !u.service.active {
				start := "If inbaid serve runs, stop it and start it again, so it runs the new version."
				if u.service.installed {
					start = "The inbaid service is stopped. Start it with: " + strings.Join(hostCommand(true, "systemctl", "start", serviceName), " ")
				}
				writef(u.stdout, "%s Then run: inbai doctor\n", start)
				return nil
			}
			err := u.runNew(ctx, u.stdout, "doctor", "--config", u.configPath)
			if context.Cause(ctx) != nil {
				return err
			}
			if _, ok := childExit(err); ok {
				writef(u.stdout, "inbai doctor has open points. They can be older than the upgrade.\n")
			} else if err != nil {
				writef(u.stderr, "inbai doctor did not run: %s\n", err)
			}
			return nil
		}},
	}
}

// backup makes the full backup with the running program, which is the old one.
func (u *upgrade) backup(ctx context.Context, getenv func(string) string) error {
	u.state = fmt.Sprintf("The programs were not replaced. inbAI %s is still installed.", u.from)
	if u.opts.NoBackup {
		writef(u.stdout, "No backup is made (--no-backup).\n")
		return nil
	}
	res, err := fullBackup(ctx, fullBackupOptions{ConfigPath: u.configPath, Progress: u.stderr}, getenv)
	var taken *backupDirTakenError
	if errors.As(err, &taken) {
		return u.backupDirTaken(taken.dir)
	}
	if err != nil {
		if context.Cause(ctx) != nil {
			// The step reports the signal only. This error says what runs again.
			u.state = err.Error() + "\n" + u.state
		}
		return err
	}
	u.backupDir = res.Dir
	writef(u.stdout, "Backed up inbAI %s to %s.\n", res.Version, res.Dir)
	if res.VolumeArchive != "" {
		writef(u.stdout, "The Stalwart volume holds files. They are in %s. inbai restore does not put them back.\n", res.VolumeArchive)
	}
	return nil
}

// backupDirTaken is the error for a backup folder that a run in the same minute left. The
// folder name holds the minute, and inbai upgrade has no flag for another folder.
func (u *upgrade) backupDirTaken(dir string) error {
	// An earlier run can have replaced a program, so this says only what this run did.
	u.state = "This run changed nothing."
	if _, err := os.Stat(filepath.Join(dir, manifestName)); err != nil {
		return fmt.Errorf("%s is left from a run in this same minute and is not a complete backup. Delete that folder, or run inbai upgrade again in a minute", dir)
	}
	return fmt.Errorf("%s already holds a full backup from a run in this same minute. Run inbai upgrade again in a minute. To go back to that backup instead: %s", dir, u.restoreLine(dir))
}

// replacePrograms puts the new inbaid and inbai in the program folder. inbai is last, so
// inbai upgrade can run again when only inbaid was replaced.
func (u *upgrade) replacePrograms(ctx context.Context, tmp string) error {
	u.replaced = true
	u.state = fmt.Sprintf("inbaid and inbai in %s are still version %s.", u.programs, u.from)
	for _, name := range []string{"inbaid", "inbai"} {
		src, dst := filepath.Join(tmp, name), filepath.Join(u.programs, name)
		var err error
		if u.sudoInstall {
			err = runHost(ctx, u.stderr, true, "install", "-m", "0755", src, dst)
		} else {
			err = replaceFile(src, dst)
		}
		if err != nil {
			if u.sudoInstall {
				u.state += fmt.Sprintf(" The %s there may be incomplete.", name)
			}
			return err
		}
		u.state = fmt.Sprintf("In %s, inbaid is version %s and inbai is still version %s.", u.programs, u.to, u.from)
	}
	u.state = fmt.Sprintf("The programs in %s are version %s. inbai init did not run yet.", u.programs, u.to)
	return nil
}

// replaceFile copies src next to dst and renames it over dst, so a running program is never
// written in place.
func replaceFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.CreateTemp(filepath.Dir(dst), ".inbai-*.tmp")
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Chmod(0o755), out.Sync(), out.Close()); err == nil {
		err = os.Rename(out.Name(), dst)
	}
	if err != nil {
		_ = os.Remove(out.Name())
	}
	return err
}

// runNew prints and runs the installed inbai, which is the new one after the replacement.
func (u *upgrade) runNew(ctx context.Context, stdout io.Writer, args ...string) error {
	program := filepath.Join(u.programs, "inbai")
	progress(u.stderr, "+ %s %s\n", program, strings.Join(args, " "))
	env := upgradeChildEnv()
	if args[0] == "init" {
		env = append(env, upgradeRunsInitEnv+"=1")
	}
	return upgradeExec(ctx, env, stdout, u.stderr, program, args...)
}

// upgradeRunsInitEnv tells init that inbai upgrade runs it. Upgrade restarts the service after
// init, or says how to start a stopped one, so init leaves out its step for that. It is not a setting.
const upgradeRunsInitEnv = "INBAI_INTERNAL_UPGRADE_RUNS_INIT"

// upgradeChildEnv is the environment without the variables that point init at another
// database or another Stalwart than the ones in the config file.
func upgradeChildEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return key == "INBAI_DATABASE_URL" || key == recoveryPasswordEnv || key == upgradeRunsInitEnv
	})
}

// childExit returns the exit code of a program that ran and failed.
func childExit(err error) (int, bool) {
	var e interface{ ExitCode() int }
	if !errors.As(err, &e) || e.ExitCode() < 0 {
		return 0, false
	}
	return e.ExitCode(), true
}

// inbaidPID returns the process id of the inbaid service, or nothing when systemd has none.
func inbaidPID(ctx context.Context) string {
	var out bytes.Buffer
	if err := serviceEnv.run(ctx, &out, "systemctl", "show", "--property=MainPID", serviceName); err != nil {
		return ""
	}
	pid := strings.TrimPrefix(strings.TrimSpace(out.String()), "MainPID=")
	if pid == "0" {
		return ""
	}
	return pid
}

// report says what state the host is in after a failure.
func (u *upgrade) report() string {
	s := u.state + "\n"
	if u.replaced || u.backupDir != "" {
		s += u.rollback()
	}
	return s
}

// rollback says where the backup is and how to go back to it.
func (u *upgrade) rollback() string {
	if u.backupDir == "" {
		return noBackupMade + "\n"
	}
	return fmt.Sprintf("Backup: %s\nRoll back with: %s\n", u.backupDir, u.restoreLine(u.backupDir))
}

// restoreLine is the command that goes back to the backup in dir.
func (u *upgrade) restoreLine(dir string) string {
	configFlag := ""
	if u.opts.ConfigPath != "" {
		configFlag = u.configPath
	}
	return restoreCommand(dir, false, configFlag)
}
