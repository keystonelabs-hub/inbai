// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func requireBash(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("check.sh runs on the Linux release runner")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found")
	}
}

// runCheck runs check.sh in dir with a minimal environment.
func runCheck(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	return runCheckEnv(t, dir, nil, args...)
}

// runCheckEnv runs check.sh in dir with a minimal environment plus env.
func runCheckEnv(t *testing.T, dir string, env []string, args ...string) (string, error) {
	t.Helper()
	script, err := filepath.Abs("check.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Dir = dir
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestCheckScriptSyntax(t *testing.T) {
	requireBash(t)
	if out, err := exec.Command("bash", "-n", "check.sh").CombinedOutput(); err != nil {
		t.Fatalf("bash -n: %v\n%s", err, out)
	}
}

func TestCheckVersion(t *testing.T) {
	requireBash(t)
	good := []string{"v0.1.0", "v1.22.333", "v0.1.0-alpha.8", "v0.1.0-beta.2", "v2.0.0-rc.10"}
	bad := []string{
		"", "0.1.0", "v0.1", "v0.1.0.1", "V0.1.0", "v0.1.0-beta", "v0.1.0-beta.", "v0.1.0-gamma.1",
		"v0.1.0-beta.2.1", "v0.1.0+build.1", "v0.1.0 ", " v0.1.0", "v0.1.0\nv0.1.1", "v0.1.0;true", "vx.1.0",
	}
	for _, version := range good {
		if out, err := runCheck(t, ".", "version", version); err != nil {
			t.Errorf("version %q refused: %v\n%s", version, err, out)
		}
	}
	for _, version := range bad {
		out, err := runCheck(t, ".", "version", version)
		if err == nil {
			t.Errorf("version %q accepted", version)
		} else if !strings.Contains(out, "::error::") {
			t.Errorf("version %q: no error annotation in %q", version, out)
		}
	}
}

// changelog is written with CRLF line endings, as a Windows checkout has them.
const changelog = `Status: current

# Changelog

## Unreleased

- Not yet.

## v0.1.0-alpha.10 (2026-12-20)

- Ten.

## v0.1.0-alpha.9

## v0.1.0-alpha.2 (2026-11-24)


### Fixed

- Two.
- Two again.

## v0.1.0-alpha.1 (2026-11-24)
- One.
`

func TestCheckNotes(t *testing.T) {
	requireBash(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "CHANGELOG.md")
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(changelog, "\n", "\r\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		version string
		want    string
		wantErr string
	}{
		{version: "v0.1.0-alpha.10", want: "- Ten.\n"},
		{version: "v0.1.0-alpha.2", want: "### Fixed\n\n- Two.\n- Two again.\n"},
		{version: "v0.1.0-alpha.1", want: "- One.\n"},
		{version: "v0.1.0-alpha.9", wantErr: "section of CHANGELOG.md is empty"},
		{version: "v0.1.0-alpha.3", wantErr: "has no '## v0.1.0-alpha.3' heading"},
		{version: "v0.1.0", wantErr: "has no '## v0.1.0' heading"},
		{version: "Unreleased", wantErr: "is not vMAJOR.MINOR.PATCH"},
	}
	for _, tt := range tests {
		out, err := runCheck(t, dir, "notes", tt.version, "CHANGELOG.md")
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(out, tt.wantErr) {
				t.Errorf("notes %s = %q, %v; want error %q", tt.version, out, err, tt.wantErr)
			}
			continue
		}
		if err != nil || out != tt.want {
			t.Errorf("notes %s = %q, %v; want %q", tt.version, out, err, tt.want)
		}
	}
}

// TestCheckNotesRepositoryChangelog reads a released section of the real
// CHANGELOG.md, so a change to its heading format fails here first.
func TestCheckNotesRepositoryChangelog(t *testing.T) {
	requireBash(t)
	out, err := runCheck(t, ".", "notes", "v0.1.0-alpha.8", "../../CHANGELOG.md")
	if err != nil {
		t.Fatalf("notes: %v\n%s", err, out)
	}
	if !strings.HasPrefix(out, "Pre-alpha release. Changes since `v0.1.0-alpha.7`.") {
		t.Errorf("notes start with %q", firstLine(out))
	}
	if strings.Contains(out, "## v0.1.0-alpha.") {
		t.Errorf("notes hold a version heading:\n%s", out)
	}
}

// gitIn returns a function that runs git in dir and returns its output.
func gitIn(t *testing.T, dir string) func(args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found")
	}
	return func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"), "HOME=" + dir,
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
}

func TestCheckOnMain(t *testing.T) {
	requireBash(t)
	dir := t.TempDir()
	git := gitIn(t, dir)
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "one")
	onMain := git("rev-parse", "HEAD")
	git("switch", "-q", "-c", "side")
	git("commit", "-q", "--allow-empty", "-m", "two")
	offMain := git("rev-parse", "HEAD")

	if out, err := runCheck(t, dir, "on-main", onMain, "main"); err != nil {
		t.Errorf("commit on main refused: %v\n%s", err, out)
	}
	if out, err := runCheck(t, dir, "on-main", offMain, "main"); err == nil || !strings.Contains(out, "is not on main") {
		t.Errorf("commit off main = %q, %v; want refusal", out, err)
	}
	if out, err := runCheck(t, dir, "on-main", onMain[:12], "main"); err == nil || !strings.Contains(out, "full 40-character SHA") {
		t.Errorf("short SHA = %q, %v; want refusal", out, err)
	}
	if out, err := runCheck(t, dir, "on-main", onMain); err == nil || !strings.Contains(out, "origin/main not found") {
		t.Errorf("missing origin/main = %q, %v; want refusal", out, err)
	}
}

// fakeGH puts a gh on PATH that prints one reply per call, in order, and
// fails once the replies run out. A \n in a reply is a line break. It
// returns the env for runCheckEnv.
func fakeGH(t *testing.T, replies ...string) []string {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
n=$(cat "$FAKE_GH/count" 2>/dev/null || echo 0)
n=$((n + 1))
echo "$n" > "$FAKE_GH/count"
[ "$n" -le "$(wc -l < "$FAKE_GH/replies")" ] || { echo "gh: no reply" >&2; exit 1; }
printf '%b\n' "$(sed -n "${n}p" "$FAKE_GH/replies")"
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	body := ""
	for _, reply := range replies {
		body += reply + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "replies"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return []string{
		"PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"FAKE_GH=" + dir, "GH_REPO=example/repo", "CI_POLL_SECONDS=0",
	}
}

func TestCheckCI(t *testing.T) {
	requireBash(t)
	sha := strings.Repeat("a", 40)
	tests := []struct {
		name    string
		wait    string
		replies []string
		want    string
		wantErr bool
	}{
		{name: "success", replies: []string{"completed success u"}, want: "passed"},
		{name: "waits for a run", wait: "60", replies: []string{"queued none u", "in_progress none u", "completed success u"}, want: "passed"},
		{name: "failure", replies: []string{"completed failure u"}, want: "ended with failure", wantErr: true},
		{name: "cancelled", replies: []string{"completed cancelled u"}, want: "ended with cancelled", wantErr: true},
		{name: "no run", replies: []string{"none none -"}, want: "has no run", wantErr: true},
		{name: "time limit", wait: "0", replies: []string{"in_progress none u"}, want: "still in_progress after waiting", wantErr: true},
		{name: "gh fails", replies: nil, want: "gh: no reply", wantErr: true},
	}
	for _, tt := range tests {
		env := fakeGH(t, tt.replies...)
		if tt.wait != "" {
			env = append(env, "CI_WAIT_SECONDS="+tt.wait)
		}
		out, err := runCheckEnv(t, ".", env, "ci", sha)
		if (err != nil) != tt.wantErr || !strings.Contains(out, tt.want) {
			t.Errorf("%s: ci = %q, %v; want %q (error %v)", tt.name, out, err, tt.want, tt.wantErr)
		}
	}
	if out, err := runCheckEnv(t, ".", fakeGH(t, "completed success u"), "ci", "abc123"); err == nil {
		t.Errorf("short SHA accepted: %q", out)
	}
}

func TestCheckUnreleased(t *testing.T) {
	requireBash(t)
	remote := t.TempDir()
	gitIn(t, remote)("init", "-q", "--bare")
	dir := t.TempDir()
	git := gitIn(t, dir)
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "one")
	first := git("rev-parse", "HEAD")
	git("tag", "v0.1.0-beta.1")
	git("commit", "-q", "--allow-empty", "-m", "two")
	second := git("rev-parse", "HEAD")
	git("tag", "-a", "-m", "beta 4", "v0.1.0-beta.4")
	git("remote", "add", "origin", remote)
	git("push", "-q", "origin", "main", "v0.1.0-beta.1", "v0.1.0-beta.4")

	releases := "v0.1.0-alpha.8\\nv0.1.0-alpha.8\\nv0.1.0-beta.3\\nSome title"
	tests := []struct {
		name, tag, mode, sha, want string
		wantErr                    bool
	}{
		{name: "new tag", tag: "v0.1.0-beta.2", mode: "new"},
		{name: "new tag with commit", tag: "v0.1.0-beta.2", mode: "new", sha: first},
		{name: "pushed", tag: "v0.1.0-beta.2", mode: "pushed"},
		{name: "pushed tag exists", tag: "v0.1.0-beta.1", mode: "pushed"},
		{name: "tag exists, no commit", tag: "v0.1.0-beta.1", mode: "new", want: "already exists on the remote", wantErr: true},
		{name: "retry at the same commit", tag: "v0.1.0-beta.1", mode: "new", sha: first, want: "exists at " + first + " already"},
		{name: "retry, annotated tag", tag: "v0.1.0-beta.4", mode: "new", sha: second, want: "exists at " + second + " already"},
		{name: "tag at another commit", tag: "v0.1.0-beta.1", mode: "new", sha: second, want: "already exists on the remote", wantErr: true},
		{name: "annotated tag at another commit", tag: "v0.1.0-beta.4", mode: "new", sha: first, want: "already exists on the remote", wantErr: true},
		{name: "short commit", tag: "v0.1.0-beta.1", mode: "new", sha: "abc123", want: "not a full 40-character SHA", wantErr: true},
		{name: "release exists", tag: "v0.1.0-alpha.8", mode: "pushed", want: "GitHub Release named v0.1.0-alpha.8 already exists", wantErr: true},
		{name: "release exists, new", tag: "v0.1.0-beta.3", mode: "new", want: "GitHub Release named v0.1.0-beta.3 already exists", wantErr: true},
		{name: "bad version", tag: "v0.1", mode: "new", want: "is not vMAJOR", wantErr: true},
	}
	for _, tt := range tests {
		args := []string{"unreleased", tt.tag, tt.mode}
		if tt.sha != "" {
			args = append(args, tt.sha)
		}
		out, err := runCheckEnv(t, dir, fakeGH(t, releases), args...)
		if (err != nil) != tt.wantErr || !strings.Contains(out, tt.want) {
			t.Errorf("%s: unreleased %s %s %s = %q, %v; want %q (error %v)", tt.name, tt.tag, tt.mode, tt.sha, out, err, tt.want, tt.wantErr)
		}
	}
	// A release left by an earlier run still stops a retry at the same commit.
	if out, err := runCheckEnv(t, dir, fakeGH(t, "v0.1.0-beta.1"), "unreleased", "v0.1.0-beta.1", "new", first); err == nil {
		t.Errorf("retry with a release accepted: %q", out)
	}
	if out, err := runCheckEnv(t, dir, fakeGH(t), "unreleased", "v0.1.0-beta.2", "pushed"); err == nil {
		t.Errorf("gh failure accepted: %q", out)
	}
}

func TestCheckTagAt(t *testing.T) {
	requireBash(t)
	remote := t.TempDir()
	gitIn(t, remote)("init", "-q", "--bare")
	dir := t.TempDir()
	git := gitIn(t, dir)
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "one")
	first := git("rev-parse", "HEAD")
	git("commit", "-q", "--allow-empty", "-m", "two")
	second := git("rev-parse", "HEAD")
	git("tag", "v0.1.0-beta.1", first)
	git("tag", "-a", "-m", "annotated", "v0.1.0-beta.2", second)
	git("remote", "add", "origin", remote)
	git("push", "-q", "origin", "main", "v0.1.0-beta.1", "v0.1.0-beta.2")

	tests := []struct {
		name, tag, sha, want string
		wantErr              bool
	}{
		{name: "lightweight tag", tag: "v0.1.0-beta.1", sha: first, want: "points at " + first},
		{name: "annotated tag", tag: "v0.1.0-beta.2", sha: second, want: "points at " + second},
		{name: "tag on another commit", tag: "v0.1.0-beta.1", sha: second, want: "not at the checked commit", wantErr: true},
		{name: "annotated tag on another commit", tag: "v0.1.0-beta.2", sha: first, want: "not at the checked commit", wantErr: true},
		{name: "no such tag", tag: "v0.1.0-beta.3", sha: first, want: "does not exist on the remote", wantErr: true},
		{name: "short SHA", tag: "v0.1.0-beta.1", sha: first[:12], want: "full 40-character SHA", wantErr: true},
		{name: "bad version", tag: "v0.1", sha: first, want: "is not vMAJOR", wantErr: true},
	}
	for _, tt := range tests {
		out, err := runCheck(t, dir, "tag-at", tt.tag, tt.sha)
		if (err != nil) != tt.wantErr || !strings.Contains(out, tt.want) {
			t.Errorf("%s: tag-at = %q, %v; want %q (error %v)", tt.name, out, err, tt.want, tt.wantErr)
		}
	}

	// A tag moved after the check is refused.
	git("tag", "-f", "v0.1.0-beta.1", second)
	git("push", "-q", "-f", "origin", "v0.1.0-beta.1")
	if out, err := runCheck(t, dir, "tag-at", "v0.1.0-beta.1", first); err == nil {
		t.Errorf("moved tag accepted: %q", out)
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
