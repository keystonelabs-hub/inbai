// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package release

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const workflows = "../../.github/workflows"

func readWorkflow(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(workflows, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// jobs splits a workflow into its jobs, by name.
func jobs(t *testing.T, workflow string) map[string]string {
	t.Helper()
	_, body, ok := strings.Cut(workflow, "\njobs:\n")
	if !ok {
		t.Fatal("no jobs in the workflow")
	}
	found := map[string]string{}
	name := ""
	for line := range strings.Lines(body) {
		if key := regexp.MustCompile(`^  ([a-z]+):\n$`).FindStringSubmatch(line); key != nil {
			name = key[1]
		}
		found[name] += line
	}
	return found
}

func TestWorkflowActionsArePinnedToACommit(t *testing.T) {
	files, err := os.ReadDir(workflows)
	if err != nil {
		t.Fatal(err)
	}
	pinned := regexp.MustCompile(`^[a-z0-9-]+/[a-z0-9-]+@[0-9a-f]{40} # v[0-9]+\.[0-9]+\.[0-9]+$`)
	uses := regexp.MustCompile(`(?m)^\s*(?:- )?uses: (.*)$`)
	seen := map[string]string{}
	for _, file := range files {
		for _, use := range uses.FindAllStringSubmatch(readWorkflow(t, file.Name()), -1) {
			if !pinned.MatchString(use[1]) {
				t.Errorf("%s: %q is not a full commit with its version behind it", file.Name(), use[1])
			}
			action, _, _ := strings.Cut(use[1], "@")
			if other, ok := seen[action]; ok && other != use[1] {
				t.Errorf("%s is used as %q and as %q", action, other, use[1])
			}
			seen[action] = use[1]
		}
	}
	if len(seen) == 0 {
		t.Fatal("no action found in the workflows")
	}
}

func TestWorkflowJobPermissions(t *testing.T) {
	for _, file := range []string{"ci.yml", "release.yml"} {
		workflow := readWorkflow(t, file)
		if !strings.Contains(workflow, "\npermissions: {}\n") {
			t.Errorf("%s gives its jobs permissions they do not name", file)
		}
		for name, job := range jobs(t, workflow) {
			if !strings.Contains(job, "\n    permissions:\n") {
				t.Errorf("%s: job %s names no permissions", file, name)
			}
			inRelease := strings.Contains(job, "\n    environment: release\n")
			if strings.Contains(job, ": write") && !inRelease {
				t.Errorf("%s: job %s can write outside the release environment", file, name)
			}
			if strings.Contains(job, "secrets.") && !inRelease {
				t.Errorf("%s: job %s reads a secret outside the release environment", file, name)
			}
			if strings.Contains(job, "go test") && strings.Contains(job, ": write") {
				t.Errorf("%s: job %s runs the tests and can write", file, name)
			}
		}
	}
}

// stepScript returns the run block of a step, without its indentation.
func stepScript(t *testing.T, workflow, step string) string {
	t.Helper()
	_, rest, ok := strings.Cut(workflow, "- name: "+step+"\n")
	if !ok {
		t.Fatalf("no step named %q", step)
	}
	_, rest, ok = strings.Cut(rest, "        run: |\n")
	if !ok {
		t.Fatalf("step %q has no run block", step)
	}
	var script strings.Builder
	for line := range strings.Lines(rest) {
		if line != "\n" && !strings.HasPrefix(line, "          ") {
			break
		}
		script.WriteString(strings.TrimPrefix(line, "          "))
	}
	return script.String()
}

// The step that updates the Homebrew tap gives git the token through its
// environment, for the address of the tap only.
func TestWorkflowTapToken(t *testing.T) {
	requireBash(t)
	const token = "tap-token-for-the-test"
	script := stepScript(t, readWorkflow(t, "release.yml"), "Update Homebrew tap")
	const tapURL = "https://github.com/keystonelabs-hub/homebrew-tap.git"
	header := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))

	for _, test := range []struct {
		name, hasToken, dryRun, token string
		pushes                        bool
		output                        string
	}{
		{"release", "true", "false", token, true, ""},
		{"dry run", "true", "true", "", false, "Dry run"},
		{"no token", "false", "false", "", false, "::warning"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "bin")
			for _, folder := range []string{bin, filepath.Join(dir, "dist"), filepath.Join(dir, "packaging", "release")} {
				if err := os.MkdirAll(folder, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			write := func(path, body string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(dir, "dist", "inbai.rb"), "class Inbai < Formula\n")
			write(filepath.Join(dir, "packaging", "release", "check.sh"), "exit 0\n")
			// This git writes down its arguments, and what the real git reads
			// from the environment for the tap and for another repository.
			real, err := exec.LookPath("git")
			if err != nil {
				t.Skip("git not found")
			}
			log := filepath.Join(dir, "git.log")
			write(filepath.Join(bin, "git"), `#!/bin/sh
echo "args: $*" >> "$GIT_LOG"
case "$1" in
clone)
	echo "tap: $("$REAL_GIT" config --get-urlmatch http.extraheader "$2")" >> "$GIT_LOG"
	echo "other: $("$REAL_GIT" config --get-urlmatch http.extraheader https://github.com/keystonelabs-hub/inbai.git)" >> "$GIT_LOG"
	echo "variable: $HOMEBREW_TAP_TOKEN" >> "$GIT_LOG"
	mkdir -p "$3"
	;;
diff) exit 1 ;;
esac
`)
			cmd := exec.Command("bash", "-c", script)
			cmd.Dir = dir
			cmd.Env = []string{
				"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + dir, "GIT_LOG=" + log, "REAL_GIT=" + real,
				"HOMEBREW_TAP_TOKEN=" + test.token, "HAS_TAP_TOKEN=" + test.hasToken, "DRY_RUN=" + test.dryRun,
				"TAP_REPO=keystonelabs-hub/homebrew-tap", "TAG=v0.1.0", "SHA=" + strings.Repeat("a", 40),
			}
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("step failed: %v\n%s", err, out)
			}
			if !strings.Contains(string(out), test.output) {
				t.Errorf("output %q does not have %q", out, test.output)
			}
			if strings.Contains(string(out), token) {
				t.Errorf("the output shows the token: %s", out)
			}
			b, err := os.ReadFile(log)
			if !test.pushes {
				if err == nil {
					t.Fatalf("git ran: %s", b)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			calls := string(b)
			for _, want := range []string{
				"args: clone " + tapURL + " tap\n", "args: push origin HEAD\n", "tap: " + header + "\n", "other: \n", "variable: \n",
			} {
				if !strings.Contains(calls, want) {
					t.Errorf("git log does not have %q:\n%s", want, calls)
				}
			}
			for line := range strings.Lines(calls) {
				if strings.HasPrefix(line, "args:") && (strings.Contains(line, token) || strings.Contains(line, header)) {
					t.Errorf("an argument of git has the token: %s", line)
				}
			}
		})
	}
}
