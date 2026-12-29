// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

// firstInitMark is a file in the stack folder of a first install that is not finished. Init
// writes it before the first stack file and removes it when the config is stored, so a first
// run that failed or was stopped can be run again. A stack without it is a finished install,
// also when it is from a version that did not write the file.
const firstInitMark = "first-init"

const firstInitMarkText = "The first inbai init of this stack is not finished. Run inbai init again. It removes this file when it is done.\n"

// askDockerTimeout bounds one question that init asks Docker.
const askDockerTimeout = 30 * time.Second

// newInstall is an init run whose config has no domain, so it says nothing of an earlier init.
type newInstall struct {
	configPath string
	stackDir   string
	project    string // COMPOSE_PROJECT_NAME of the environment, or nothing
	external   bool   // the run does not use Docker mode
	service    bool   // the run installs the inbaid service
	allowed    bool   // --new-install
	progress   io.Writer
}

const nothingChanged = "Nothing was written or changed.\n"

// check runs before init writes anything. refusal is not empty when the host has, or may have,
// an install that the config does not describe. A second one in its place would take away the
// API key and the operator password it runs with, or its containers. mark is true when the
// stack is new or its first init is not finished, so that it gets firstInitMark.
func (n newInstall) check(ctx context.Context) (mark bool, refusal string) {
	if n.external {
		service := n.otherServiceConfig(ctx)
		if n.allowed || service == "" {
			return false, ""
		}
		return false, n.refusal("this host has an install", service, "")
	}
	mark, refusal = n.checkStack(ctx)
	if refusal != "" || !n.service || n.allowed {
		return mark, refusal
	}
	// A host has one inbaid service, so this install would take it from another one.
	if service := n.otherServiceConfig(ctx); service != "" {
		return false, "init: this public install would replace the inbaid service of this host.\n" + service +
			"To run init for the install of that service, give its config file with --config or " + configEnv + ".\n" +
			"To replace the service anyway, give --new-install. inbaid then no longer runs for the other install.\n" +
			nothingChanged
	}
	return mark, ""
}

// checkStack is the part of check that looks at the stack folder and at Docker.
func (n newInstall) checkStack(ctx context.Context) (mark bool, refusal string) {
	env := filepath.Join(n.stackDir, ".env")
	_, err := os.ReadFile(env)
	// Without the file init does not know the database password of the stack.
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Sprintf("init: could not read %s: %v.\nRun init as the user that made this stack, or give another folder with --stack-dir.\n", env, err) + nothingChanged
	}
	stack := err == nil
	finished := stack
	if _, err := os.Stat(filepath.Join(n.stackDir, firstInitMark)); err == nil {
		finished = false
	}
	made := readEnvValue(env, "COMPOSE_PROJECT_NAME")
	for _, name := range []struct{ value, from string }{{n.project, "the environment"}, {made, env}} {
		if name.value != "" && !composeProjectName.MatchString(name.value) {
			return false, fmt.Sprintf("init: COMPOSE_PROJECT_NAME in %s is %s.\n%s.\n", name.from, name.value, composeProjectNameRule) + nothingChanged
		}
	}
	made = cmp.Or(made, "inbai")
	project := composeProject(n.project, n.stackDir)
	// Whether the folder has the stack of the project that this run would start.
	own := stack && project == made
	if own && (n.allowed || !finished) {
		// The project can belong to a stack in another folder, and that one has another database
		// password. Volumes do not say which folder made them, so without a container init goes
		// on. No mark for --new-install on a finished stack: if this run fails, the stack is still
		// the earlier install.
		folder, err := n.otherProjectFolder(ctx, project)
		if err != nil && !errors.Is(err, exec.ErrNotFound) {
			return false, fmt.Sprintf("init: could not ask Docker which folder the containers of the project %s belong to: %v.\nRun init again when Docker answers.\n", project, err) + nothingChanged
		}
		if folder != "" {
			what := fmt.Sprintf("the project %s in Docker belongs to the stack in %s, not to the one in %s.", project, folder, n.stackDir)
			if _, err := os.Stat(folder); errors.Is(err, os.ErrNotExist) {
				what += fmt.Sprintf("\nThat folder does not exist any more. If you moved it to %s, remove the old containers with docker compose -p %s down, which keeps the data, and run init again. If you deleted it, do not do that: its database has another password, and the old containers can hold the last copy of it.", n.stackDir, project)
			}
			return false, n.otherStack(ctx, what)
		}
		return !finished, ""
	}
	volumes, err := dockerVolumes(ctx)
	if errors.Is(err, exec.ErrNotFound) {
		return !finished, "" // Without Docker init stops before it writes, and says what to install.
	}
	if !own {
		if err != nil {
			return false, fmt.Sprintf("init: could not ask Docker whether it has data of the project %s: %v.\nRun init again when Docker answers.\n", project, err) + nothingChanged
		}
		if hasProject(volumes, project) {
			return false, n.otherStack(ctx, fmt.Sprintf("Docker already has data of the project %s, but %s has no stack of that project.", project, n.stackDir))
		}
		if !finished || n.allowed {
			return !finished, ""
		}
	}
	found := ""
	if err != nil {
		found = fmt.Sprintf("Init could not ask Docker whether the data of that install still exists: %v.\n", err)
	}
	service := n.otherServiceConfig(ctx)
	if err == nil && !hasProject(volumes, made) {
		// docker compose down -v removes an install but leaves its files.
		if service == "" {
			progress(n.progress, "Docker has no data of the earlier install in %s. Setting up a new one.\n", n.stackDir)
			// No mark, because another Docker than the one of that install may have answered. If
			// this run fails, the next one asks again.
			return false, ""
		}
		found = "Docker on this host has no data of that install.\n"
	}
	return false, n.refusal("the stack in "+n.stackDir+" belongs to an install", found+service,
		"If an earlier inbai init in this folder failed, run it again with --new-install.\n")
}

// refusal is what init prints before it stops when --new-install lets it go on. found is what
// init knows about the install, and more is what else to say about the flag, in whole lines.
func (n newInstall) refusal(what, found, more string) string {
	return fmt.Sprintf("init: %s that %s does not describe.\n%s", what, n.configPath, found) +
		"To run init for that install, give its config file with --config or " + configEnv + ".\n" +
		"To set up a new install anyway, give --new-install. A new install in the same Stalwart replaces the API key and the operator password, so the earlier config stops working.\n" +
		more +
		fmt.Sprintf("The new config keeps mail for %d days, and inbaid deletes older mail as soon as it starts with it. ", config.DefaultRetentionDays) +
		"To keep older mail, stop the inbaid service and its socket if this host has them, give --no-service too, and change retentionDays in the new config before you start inbaid. 0 keeps all mail.\n" +
		nothingChanged
}

// otherStack is what init prints when Docker has the project, but not from the stack in this
// folder. what says how init knows. The database there has another password, so --new-install
// does not help.
func (n newInstall) otherStack(ctx context.Context, what string) string {
	return "init: " + what + "\n" + n.otherServiceConfig(ctx) +
		"To run init for the install that has the data, give its config file with --config or " + configEnv + ", or its stack folder with --stack-dir.\n" +
		"To set up a second install, set COMPOSE_PROJECT_NAME to another name and give it ports that are free.\n" +
		nothingChanged
}

// dockerVolumes lists the names of the volumes that Docker has.
func dockerVolumes(ctx context.Context) ([]string, error) {
	out, err := askDocker(ctx, "", "volume", "ls", "--quiet")
	return strings.Fields(out), err
}

// otherProjectFolder returns a stack folder other than this one that containers of the Compose
// project were started from, also containers that are stopped. It is empty when there is none.
func (n newInstall) otherProjectFolder(ctx context.Context, project string) (string, error) {
	out, err := askDocker(ctx, "", "ps", "--all", "--filter", "label=com.docker.compose.project="+project,
		"--format", `{{.Label "com.docker.compose.project.working_dir"}}`)
	if err != nil {
		return "", err
	}
	this, err := os.Stat(n.stackDir)
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(out) {
		folder := strings.TrimRight(line, "\r\n")
		if folder == "" {
			continue
		}
		// A folder can have two names, so compare the folders.
		if info, err := os.Stat(folder); err != nil || !os.SameFile(info, this) {
			return folder, nil
		}
	}
	return "", nil
}

// askDocker runs one docker command in dir that only asks, and returns what it prints.
func askDocker(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, askDockerTimeout)
	defer cancel()
	var out bytes.Buffer
	err := runDocker(ctx, dir, nil, &out, args...)
	if err != nil && ctx.Err() != nil {
		return "", fmt.Errorf("no answer in %s: %w", askDockerTimeout, err)
	}
	return out.String(), err
}

// hasProject reports whether volumes has the Stalwart or the PostgreSQL volume of the project.
// The mail is in PostgreSQL, so an install that lost only its Stalwart volume still counts.
func hasProject(volumes []string, project string) bool {
	return slices.Contains(volumes, project+"_stalwart") || slices.Contains(volumes, project+"_postgres")
}

// otherServiceConfig returns a line about the inbaid service of this host when it uses another
// config file than this run, or when init cannot tell. It is empty when there is no service, or
// when the file its unit names does not exist.
func (n newInstall) otherServiceConfig(ctx context.Context) string {
	if serviceEnv.checkHost() != nil {
		return ""
	}
	path, err := serviceEnv.unitConfig(ctx)
	if err != nil {
		return fmt.Sprintf("Init could not find out which config the inbaid service of this host uses: %v.\n", err)
	}
	if path == "" {
		return ""
	}
	service, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		return fmt.Sprintf("The inbaid service of this host uses %s, which init cannot look at: %v.\n", path, err)
	}
	// A path can have two names, so compare the files.
	if this, err := os.Stat(n.configPath); err == nil && os.SameFile(service, this) {
		return ""
	}
	return fmt.Sprintf("The inbaid service of this host uses %s.\n", path)
}

// markFirstInit writes firstInitMark before the stack has any other file.
func markFirstInit(stackDir string) error {
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stackDir, firstInitMark), []byte(firstInitMarkText), 0o644)
}

// checkExistingStackDir checks --stack-dir on a rerun whose config already has a domain. When
// stackPath is another folder than existing.StackDir and already has a .env file, it must be the
// same install moved to stackPath (same PG_PASSWORD as existing.DatabaseURL), or init stops.
func checkExistingStackDir(configPath string, existing config.File, stackPath string) string {
	if existing.StackDir == "" || samePath(stackPath, existing.StackDir) {
		return ""
	}
	envPath := filepath.Join(stackPath, ".env")
	if _, err := os.ReadFile(envPath); errors.Is(err, os.ErrNotExist) {
		return ""
	} else if err != nil {
		return fmt.Sprintf("init: could not read %s: %v.\nRun init as the user that made this stack, or give another folder with --stack-dir.\n", envPath, err) + nothingChanged
	}
	if pw := passwordFromDatabaseURL(existing.DatabaseURL); pw != "" && readEnvValue(envPath, "PG_PASSWORD") == pw {
		return ""
	}
	return fmt.Sprintf("init: %s belongs to the stack in %s, and %s already holds another stack.\n", configPath, existing.StackDir, stackPath) +
		"To run init for the install in " + stackPath + ", give its config file with --config or " + configEnv + ".\n" +
		"To run init for " + configPath + ", leave out --stack-dir.\n" +
		nothingChanged
}

// samePath reports whether a and b refer to the same file or folder. When either does not exist
// yet, it compares their cleaned absolute paths.
func samePath(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(infoA, infoB)
	}
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA == nil && errB == nil {
		return absA == absB
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// clearFirstInitMark runs when the config is stored. A mark that stays would let a later init
// without the config take this install for an unfinished one, so the operator hears of it.
func clearFirstInitMark(stackDir string, stderr io.Writer) {
	mark := filepath.Join(stackDir, firstInitMark)
	if err := os.Remove(mark); err != nil && !errors.Is(err, os.ErrNotExist) {
		writef(stderr, "init: could not remove %s, which says that setup is not finished: %v. Setup is finished, so remove the file yourself.\n", mark, err)
	}
}
