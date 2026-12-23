// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package packaging

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func requireSh(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("install.sh needs a POSIX shell")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not found")
	}
}

// runInstall runs install.sh with a minimal environment plus extra variables.
func runInstall(t *testing.T, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{"install.sh"}, args...)...)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallScriptSyntax(t *testing.T) {
	requireSh(t)
	if out, err := exec.Command("sh", "-n", "install.sh").CombinedOutput(); err != nil {
		t.Fatalf("sh -n: %v\n%s", err, out)
	}
}

func TestInstallDryRun(t *testing.T) {
	requireSh(t)
	tests := []struct {
		name    string
		osName  string
		arch    string
		args    []string
		want    []string
		wantErr string
	}{
		{
			name: "linux amd64", osName: "Linux", arch: "x86_64",
			args: []string{"--version", "1.2.3", "--prefix", "/tmp/inbai-dry-run-bin"},
			want: []string{
				"platform: linux/amd64",
				"would download https://github.com/keystonelabs-hub/inbai/releases/download/v1.2.3/inbai_1.2.3_linux_amd64.tar.gz",
				"releases/download/v1.2.3/checksums.txt",
				"would verify the SHA-256",
				"into /tmp/inbai-dry-run-bin",
				"would check for Docker Engine and the Compose plugin",
				"Next: inbai init --public --domain <your-domain>",
			},
		},
		{
			name: "linux arm64 with docker", osName: "Linux", arch: "aarch64",
			args: []string{"--version=v1.2.3", "--prefix=/tmp/inbai-dry-run-bin", "--docker"},
			want: []string{
				"platform: linux/arm64",
				"inbai_1.2.3_linux_arm64.tar.gz",
				"would download https://get.docker.com to a temporary file and run it with sh",
			},
		},
		{
			name: "darwin arm64", osName: "Darwin", arch: "arm64",
			args: []string{"--version", "1.2.3", "--prefix", "/tmp/inbai-dry-run-bin"},
			want: []string{"platform: darwin/arm64", "inbai_1.2.3_darwin_arm64.tar.gz"},
		},
		{
			name: "unsupported os", osName: "FreeBSD", arch: "amd64",
			args:    []string{"--version", "1.2.3", "--prefix", "/tmp/inbai-dry-run-bin"},
			wantErr: "unsupported operating system: FreeBSD",
		},
		{
			name: "unsupported arch", osName: "Linux", arch: "riscv64",
			args:    []string{"--version", "1.2.3", "--prefix", "/tmp/inbai-dry-run-bin"},
			wantErr: "unsupported architecture: riscv64",
		},
		{
			name: "docker on darwin", osName: "Darwin", arch: "arm64",
			args:    []string{"--version", "1.2.3", "--docker"},
			wantErr: "--docker is supported on Linux only",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := []string{"INBAI_OS=" + tt.osName, "INBAI_ARCH=" + tt.arch}
			out, err := runInstall(t, env, append([]string{"--dry-run"}, tt.args...)...)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("want failure, got success:\n%s", out)
				}
				if !strings.Contains(out, tt.wantErr) {
					t.Fatalf("output lacks %q:\n%s", tt.wantErr, out)
				}
				return
			}
			if err != nil {
				t.Fatalf("dry run failed: %v\n%s", err, out)
			}
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
		})
	}
}

func TestInstallDryRunWritesNothing(t *testing.T) {
	requireSh(t)
	prefix := filepath.Join(t.TempDir(), "bin")
	out, err := runInstall(t, []string{"INBAI_OS=Linux", "INBAI_ARCH=x86_64", "INBAI_VERSION=1.2.3", "INBAI_PREFIX=" + prefix}, "--dry-run")
	if err != nil {
		t.Fatalf("dry run failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(prefix); !os.IsNotExist(err) {
		t.Fatalf("dry run created %s", prefix)
	}
}

// fixture writes a release directory v1.2.3 holding a linux/amd64 archive and
// a checksums.txt, and returns the base URL and the archive path.
func fixture(t *testing.T, checksumOf string) (baseURL, archive string) {
	t.Helper()
	base := t.TempDir()
	rel := filepath.Join(base, "v1.2.3")
	if err := os.MkdirAll(rel, 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"inbai", "inbaid"} {
		body := []byte("#!/bin/sh\necho " + name + "\n")
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	const name = "inbai_1.2.3_linux_amd64.tar.gz"
	archive = filepath.Join(rel, name)
	if err := os.WriteFile(archive, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	digest := hex.EncodeToString(sum[:])
	var sums string
	switch checksumOf {
	case "good":
		sums = digest + "  " + name + "\n"
	case "bad":
		sums = strings.Repeat("0", 64) + "  " + name + "\n"
	case "missing":
		sums = digest + "  inbai_1.2.3_linux_arm64.tar.gz\n"
	}
	if err := os.WriteFile(filepath.Join(rel, "checksums.txt"), []byte(sums), 0o644); err != nil {
		t.Fatal(err)
	}
	return "file://" + base, archive
}

func TestInstallFromFixture(t *testing.T) {
	requireInstallTools(t)
	tests := []struct {
		name      string
		checksum  string
		wantErr   string
		wantFiles bool
	}{
		{name: "good checksum", checksum: "good", wantFiles: true},
		{name: "checksum mismatch", checksum: "bad", wantErr: "SHA-256 mismatch"},
		{name: "missing checksum line", checksum: "missing", wantErr: "no line for inbai_1.2.3_linux_amd64.tar.gz"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			baseURL, _ := fixture(t, tt.checksum)
			prefix := filepath.Join(t.TempDir(), "bin")
			tmpdir := t.TempDir()
			env := []string{
				"INBAI_OS=Linux", "INBAI_ARCH=x86_64", "INBAI_VERSION=1.2.3",
				"INBAI_BASE_URL=" + baseURL, "INBAI_PREFIX=" + prefix, "TMPDIR=" + tmpdir,
			}
			out, err := runInstall(t, env)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("want failure, got success:\n%s", out)
				}
				if !strings.Contains(out, tt.wantErr) {
					t.Fatalf("output lacks %q:\n%s", tt.wantErr, out)
				}
			} else if err != nil {
				t.Fatalf("install failed: %v\n%s", err, out)
			}
			for _, bin := range []string{"inbai", "inbaid"} {
				_, statErr := os.Stat(filepath.Join(prefix, bin))
				if tt.wantFiles && statErr != nil {
					t.Errorf("%s not installed: %v", bin, statErr)
				}
				if !tt.wantFiles && statErr == nil {
					t.Errorf("%s installed despite %s", bin, tt.name)
				}
			}
			left, _ := os.ReadDir(tmpdir)
			if len(left) != 0 {
				t.Errorf("temporary directory not removed: %d entries left", len(left))
			}
		})
	}
}

func TestInstallResolvedVersionIsValidated(t *testing.T) {
	requireSh(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl not found")
	}
	tests := []struct {
		name    string
		body    string
		wantErr string
	}{
		{name: "bad tag", body: `[{"tag_name": "v1.2.3/../x"}]`, wantErr: "invalid version"},
		{name: "good tag", body: `[{"tag_name": "v1.2.3"}]`, wantErr: "inbai_1.2.3_linux_amd64.tar.gz"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			api := filepath.Join(dir, "releases.json")
			if err := os.WriteFile(api, []byte(tt.body), 0o644); err != nil {
				t.Fatal(err)
			}
			env := []string{
				"INBAI_OS=Linux", "INBAI_ARCH=x86_64",
				"INBAI_API_URL=file://" + api,
				"INBAI_BASE_URL=file://" + filepath.Join(dir, "missing"),
				"INBAI_PREFIX=" + filepath.Join(dir, "bin"),
			}
			out, err := runInstall(t, env)
			if err == nil {
				t.Fatalf("want failure, got success:\n%s", out)
			}
			if !strings.Contains(out, tt.wantErr) {
				t.Fatalf("output lacks %q:\n%s", tt.wantErr, out)
			}
		})
	}
}

func TestInstallDryRunNamesNewestRelease(t *testing.T) {
	requireSh(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl not found")
	}
	const fallback = "could not look up the newest release; the real run needs network access or --version"
	setup := func(t *testing.T, body string) (env []string, prefix string) {
		t.Helper()
		dir := t.TempDir()
		api := filepath.Join(dir, "releases.json")
		if body != "" {
			if err := os.WriteFile(api, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		prefix = filepath.Join(dir, "bin")
		return []string{
			"INBAI_OS=Linux", "INBAI_ARCH=x86_64",
			"INBAI_API_URL=file://" + api,
			"INBAI_BASE_URL=file://" + filepath.Join(dir, "missing"),
			"INBAI_PREFIX=" + prefix,
		}, prefix
	}

	t.Run("names the version", func(t *testing.T) {
		env, prefix := setup(t, `[{"tag_name": "v1.2.3"}]`)
		out, err := runInstall(t, env, "--dry-run")
		if err != nil {
			t.Fatalf("dry run failed: %v\n%s", err, out)
		}
		for _, want := range []string{"newest release: 1.2.3", "inbai_1.2.3_linux_amd64.tar.gz"} {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "<latest>") || strings.Contains(out, fallback) {
			t.Errorf("output has a placeholder or fallback:\n%s", out)
		}
		if _, statErr := os.Stat(prefix); statErr == nil {
			t.Errorf("dry run created %s", prefix)
		}
	})

	t.Run("bad tag", func(t *testing.T) {
		env, _ := setup(t, `[{"tag_name": "v1.2.3/../x"}]`)
		out, err := runInstall(t, env, "--dry-run")
		if err == nil {
			t.Fatalf("want failure, got success:\n%s", out)
		}
		if !strings.Contains(out, "invalid version") {
			t.Errorf("output lacks %q:\n%s", "invalid version", out)
		}
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, "1.2.3/../x") && strings.Contains(line, "://") {
				t.Errorf("bad tag reached a URL: %s", line)
			}
		}
	})

	t.Run("lookup fails", func(t *testing.T) {
		env, _ := setup(t, "")
		out, err := runInstall(t, env, "--dry-run")
		if err != nil {
			t.Fatalf("dry run failed: %v\n%s", err, out)
		}
		if !strings.Contains(out, fallback) || !strings.Contains(out, "<latest>") {
			t.Errorf("output lacks the fallback:\n%s", out)
		}
	})

	t.Run("bad scheme falls back", func(t *testing.T) {
		env, _ := setup(t, "")
		env = append(env, "INBAI_API_URL=http://127.0.0.1:1/releases")
		out, err := runInstall(t, env, "--dry-run")
		if err != nil {
			t.Fatalf("dry run failed: %v\n%s", err, out)
		}
		if !strings.Contains(out, fallback) {
			t.Errorf("output lacks the fallback:\n%s", out)
		}
	})

	t.Run("explicit version skips the lookup", func(t *testing.T) {
		env, _ := setup(t, "")
		out, err := runInstall(t, env, "--dry-run", "--version", "9.9.9")
		if err != nil {
			t.Fatalf("dry run failed: %v\n%s", err, out)
		}
		if strings.Contains(out, fallback) || strings.Contains(out, "newest release") {
			t.Errorf("dry run looked up the version:\n%s", out)
		}
		if !strings.Contains(out, "inbai_9.9.9_linux_amd64.tar.gz") {
			t.Errorf("output lacks the archive name:\n%s", out)
		}
	})
}

// installEnv is the environment of a run that installs the fixture release into prefix.
func installEnv(t *testing.T, prefix string) []string {
	t.Helper()
	baseURL, _ := fixture(t, "good")
	return []string{
		"INBAI_OS=Linux", "INBAI_ARCH=x86_64", "INBAI_VERSION=1.2.3",
		"INBAI_BASE_URL=" + baseURL, "INBAI_PREFIX=" + prefix, "TMPDIR=" + t.TempDir(),
	}
}

func requireInstallTools(t *testing.T) {
	t.Helper()
	requireSh(t)
	for _, tool := range []string{"curl", "tar", "install"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not found", tool)
		}
	}
}

// writeOldInbai puts a shell script in place of an installed inbai.
func writeOldInbai(t *testing.T, prefix, body string) string {
	t.Helper()
	path := filepath.Join(prefix, "inbai")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

const (
	firstInstallEnd = "Next: inbai init --public --domain <your-domain>\n" +
		"To run inbaid as a service, see docs/guides/install.md.\n"
	upgradeEnd = "Next: inbai init (applies this version's settings)\n" +
		"On a public host, init also restarts the inbaid service. On any other install, restart inbaid yourself.\n"
	upgradeEndDarwin = "Next: inbai init (applies this version's settings)\n" +
		"If inbaid serve is running, stop it and start it again.\n"
)

func TestInstallFirstInstallLines(t *testing.T) {
	requireInstallTools(t)
	prefix := filepath.Join(t.TempDir(), "bin")
	env := installEnv(t, prefix)
	for _, tt := range []struct {
		args []string
		end  string
	}{
		{[]string{"--dry-run"}, "\n\ndry run complete.\n" + firstInstallEnd},
		{nil, "\n\ninstalled inbai and inbaid 1.2.3 in " + prefix + "\n" + firstInstallEnd},
	} {
		out, err := runInstall(t, env, tt.args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", tt.args, err, out)
		}
		if !strings.HasSuffix(out, tt.end) {
			t.Errorf("%v: output does not end with %q:\n%s", tt.args, tt.end, out)
		}
		if strings.Contains(strings.ToLower(out), "upgrad") {
			t.Errorf("%v: a first install mentions an upgrade:\n%s", tt.args, out)
		}
	}
}

func TestInstallUpgradeLines(t *testing.T) {
	requireInstallTools(t)
	prefix := t.TempDir()
	env := installEnv(t, prefix)
	// The script fails when it is not called as "inbai version".
	old := writeOldInbai(t, prefix, `[ "$*" = version ] && echo "inbai 0.1.0-beta.3"`)
	was, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	const start = "upgrading inbai 0.1.0-beta.3 to 1.2.3\n"

	for osName, end := range map[string]string{"Linux": upgradeEnd, "Darwin": upgradeEndDarwin} {
		out, err := runInstall(t, append(env, "INBAI_OS="+osName), "--dry-run")
		if err != nil {
			t.Fatalf("dry run: %v\n%s", err, out)
		}
		if i := strings.Index(out, start); i < 0 || i > strings.Index(out, "would download") {
			t.Errorf("dry run does not print %q before the download:\n%s", start, out)
		}
		if !strings.HasSuffix(out, "\n\ndry run complete.\n"+end) || strings.Contains(out, "Upgraded") {
			t.Errorf("%s dry run ends wrong:\n%s", osName, out)
		}
	}
	entries, err := os.ReadDir(prefix)
	if err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(old); !bytes.Equal(now, was) || len(entries) != 1 {
		t.Fatal("dry run changed the install directory")
	}

	out, err := runInstall(t, env)
	if err != nil {
		t.Fatalf("upgrade: %v\n%s", err, out)
	}
	if i := strings.Index(out, start); i < 0 || i > strings.Index(out, "downloading") {
		t.Errorf("upgrade does not print %q before the download:\n%s", start, out)
	}
	if !strings.HasSuffix(out, "\n\nUpgraded inbai and inbaid from 0.1.0-beta.3 to 1.2.3.\n"+upgradeEnd) {
		t.Errorf("upgrade ends wrong:\n%s", out)
	}
	if now, _ := os.ReadFile(old); bytes.Equal(now, was) {
		t.Error("the upgrade did not replace inbai")
	}
}

// The same version again is not an upgrade, but init is still the next step.
func TestInstallSameVersionLines(t *testing.T) {
	requireInstallTools(t)
	prefix := t.TempDir()
	env := installEnv(t, prefix)
	writeOldInbai(t, prefix, `echo "inbai 1.2.3"`)
	for _, tt := range []struct {
		args []string
		end  string
	}{
		{[]string{"--dry-run"}, "\n\ndry run complete.\n" + upgradeEnd},
		{nil, "\n\nReinstalled inbai and inbaid 1.2.3.\n" + upgradeEnd},
	} {
		out, err := runInstall(t, env, tt.args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", tt.args, err, out)
		}
		if !strings.Contains(out, "reinstalling inbai 1.2.3\n") || !strings.HasSuffix(out, tt.end) {
			t.Errorf("%v: output is wrong:\n%s", tt.args, out)
		}
		if strings.Contains(strings.ToLower(out), "upgrad") {
			t.Errorf("%v: the same version is called an upgrade:\n%s", tt.args, out)
		}
	}
}

func TestInstallUpgradeFromAnUnknownVersion(t *testing.T) {
	requireInstallTools(t)
	for name, body := range map[string]string{
		"control characters":   `printf 'inbai 1.0\033[31m\007\n'`,
		"null byte":            `printf 'inbai \000\033[2J\n'`,
		"second line":          `printf 'inbai 1.0\njunk\n'`,
		"other program":        `echo "SHOULD-NOT-SHOW 1.0"`,
		"not a version":        `echo "inbai SHOULD-NOT-SHOW"`,
		"no output":            `:`,
		"fails":                `echo "inbai 1.0"; echo SHOULD-NOT-SHOW >&2; exit 1`,
		"reads standard input": `cat; exit 1`,
	} {
		t.Run(name, func(t *testing.T) {
			prefix := t.TempDir()
			env := installEnv(t, prefix)
			writeOldInbai(t, prefix, body)
			for _, args := range [][]string{{"--dry-run"}, nil} {
				out, err := runInstall(t, env, args...)
				if err != nil {
					t.Fatalf("%v: %v\n%s", args, err, out)
				}
				want := []string{"upgrading inbai (unknown version) to 1.2.3\n", upgradeEnd}
				if args == nil {
					want = append(want, "Upgraded inbai and inbaid from (unknown version) to 1.2.3.\n")
				}
				for _, w := range want {
					if !strings.Contains(out, w) {
						t.Errorf("%v: output lacks %q:\n%s", args, w, out)
					}
				}
				if strings.Contains(out, "SHOULD-NOT-SHOW") || strings.Contains(out, "junk") {
					t.Errorf("%v: output shows what the old program printed:\n%s", args, out)
				}
				for _, r := range out {
					if r != '\n' && (r < ' ' || r == 0x7f) {
						t.Fatalf("%v: control character %q in %q", args, r, out)
					}
				}
			}
		})
	}
}
