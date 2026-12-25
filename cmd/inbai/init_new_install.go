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
	"path/filepath"
	"strings"
	"time"
)

// firstInitMark is a file in the stack folder of a first install that is not finished. Init
// writes it before the first stack file and removes it when the config is stored, so a first
// run that failed or was stopped can be run again. A stack without it is a finished install,
// also when it is from a version that did not write the file.
const firstInitMark = "first-init"

const firstInitMarkText = "The first inbai init of this stack is not finished. Run inbai init again. It removes this file when it is done.\n"

// askDockerTimeout bounds the question which volumes exist.
const askDockerTimeout = 30 * time.Second

// newInstall is an init run whose config has no domain, so it says nothing of an earlier init.
type newInstall struct {
	configPath string
	stackDir   string
	project    string // COMPOSE_PROJECT_NAME of the environment, or nothing
	external   bool   // the run does not use Docker mode
	allowed    bool   // --new-install
}

// check runs before init writes anything. refusal is not empty when the host has an install
// that the config does not describe: a second one in its place would take away the API key
// and the operator password it runs with. mark is true when the stack is new or its first
// init is not finished, so that it gets firstInitMark.
func (n newInstall) check(ctx context.Context) (mark bool, refusal string) {
	if n.external {
		service := n.otherServiceConfig(ctx)
		if n.allowed || service == "" {
			return false, ""
		}
		return false, n.refusal("this host has an install", service, "")
	}
	env := filepath.Join(n.stackDir, ".env")
	_, envErr := os.ReadFile(env)
	if errors.Is(envErr, os.ErrNotExist) {
		return true, ""
	}
	if _, err := os.Stat(filepath.Join(n.stackDir, firstInitMark)); err == nil {
		return true, ""
	}
	// No mark for --new-install here. If this run fails, the stack is still the earlier install.
	if n.allowed {
		return false, ""
	}
	doubt := ""
	if envErr != nil {
		doubt = fmt.Sprintf("Init could not read %s: %v.\n", env, envErr)
	} else {
		// docker compose down -v removes an install but leaves its files.
		exists, err := n.volumeExists(ctx, cmp.Or(readEnvValue(env, "COMPOSE_PROJECT_NAME"), "inbai"))
		if err == nil && !exists {
			return true, ""
		}
		if err != nil {
			doubt = fmt.Sprintf("Init could not ask Docker whether the data of that install still exists: %v.\n", err)
		}
	}
	return false, n.refusal("the stack in "+n.stackDir+" belongs to an install", n.otherServiceConfig(ctx), doubt)
}

// refusal is what init prints before it stops. service is the config file of the installed
// inbaid service, or nothing. doubt says what init could not find out, or is empty.
func (n newInstall) refusal(what, service, doubt string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "init: %s that %s does not describe.\n%s", what, n.configPath, doubt)
	if service != "" {
		fmt.Fprintf(&b, "The inbaid service of this host uses %s.\n", service)
	}
	fmt.Fprintf(&b, "To run init for that install, give its config file with --config or %s.\n", configEnv)
	b.WriteString("To set up a new install anyway, give --new-install. A new install in the same Stalwart replaces the API key and the operator password, so the earlier config stops working.\n")
	b.WriteString("Nothing was written or changed.\n")
	return b.String()
}

// volumeExists reports whether Docker has the Stalwart or the PostgreSQL volume of the project
// the stack was made with, or of the project this run would use. The mail is in PostgreSQL, so
// an install that lost only its Stalwart volume still counts.
func (n newInstall) volumeExists(ctx context.Context, made string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, askDockerTimeout)
	defer cancel()
	var out bytes.Buffer
	if err := runDocker(ctx, "", nil, &out, "volume", "ls", "--quiet"); err != nil {
		return false, err
	}
	for name := range strings.FieldsSeq(out.String()) {
		for _, project := range []string{made, cmp.Or(n.project, made)} {
			if name == project+"_stalwart" || name == project+"_postgres" {
				return true, nil
			}
		}
	}
	return false, nil
}

// otherServiceConfig returns the config file of the installed inbaid service when that is
// another file than the config of this run, or nothing.
func (n newInstall) otherServiceConfig(ctx context.Context) string {
	if serviceEnv.checkHost() != nil {
		return ""
	}
	if uses, known := serviceEnv.usesConfig(ctx, n.configPath); uses || !known {
		return ""
	}
	return serviceEnv.installedConfig(ctx)
}

// markFirstInit writes firstInitMark before the stack has any other file.
func markFirstInit(stackDir string) error {
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stackDir, firstInitMark), []byte(firstInitMarkText), 0o644)
}

// clearFirstInitMark runs when the config is stored. A mark that stays would let a later init
// without the config take this install for an unfinished one, so the operator hears of it.
func clearFirstInitMark(stackDir string, stderr io.Writer) {
	mark := filepath.Join(stackDir, firstInitMark)
	if err := os.Remove(mark); err != nil && !errors.Is(err, os.ErrNotExist) {
		writef(stderr, "init: could not remove %s, which says that setup is not finished: %v. Setup is finished, so remove the file yourself.\n", mark, err)
	}
}
