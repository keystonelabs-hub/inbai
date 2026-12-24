// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// localInit runs a local Docker-mode init with the config at cfgPath. extra are more flags.
func localInit(t *testing.T, cfgPath string, extra ...string) (int, string, string) {
	t.Helper()
	recovery := fakeRecovery(t, &recoveryState{keySecret: "shown-once"})
	https := fakeHTTPS(t, func(string) int { return http.StatusOK }, nil)
	fakeCompose(t, "")
	var stdout, stderr bytes.Buffer
	code := run(dockerInitArgs(cfgPath, recovery, https, extra...), &stdout, &stderr, noEnv)
	return code, stdout.String(), stderr.String()
}

func TestInitLocalPrintsTheSummary(t *testing.T) {
	useConnectCodes(t, "MADE-UP-CODE-0010")
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	code, stdout, stderr := localInit(t, cfgPath)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	stack := filepath.Join(filepath.Dir(cfgPath), "stack")
	want := `
inbAI is set up for example.com on this computer.

Save now
  Connect code, shown once: MADE-UP-CODE-0010
  An agent registers with it at POST http://127.0.0.1:8787/v1/register. inbai connect-code rotate makes a new one.

Do next
  1. Start the server and leave it running: inbaid serve
  2. In a second terminal, create an inbox: inbai inbox create alice
  3. Send a test message: inbai message send --from alice@example.com --to alice@example.com --subject hello --body hello
  4. Read it: inbai message list alice@example.com

Server
  Config: ` + cfgPath + ` (operator token and password)
  Stack:  ` + stack + `
          Stop with: docker compose -f "` + filepath.Join(stack, "compose.yaml") + `" down
  Local API (this host only): http://127.0.0.1:8787
  Operator login: operator@example.com
  Retention: 30 days

This setup is local: it cannot send to or receive from other mail servers. For a real mail server see https://github.com/keystonelabs-hub/inbai/blob/main/docs/guides/public-host.md or run inbai init --public.
`
	if stdout != want {
		t.Fatalf("stdout:\n%s\nwant:\n%s", stdout, want)
	}

	// A second run finds the code and does not show it again.
	code, stdout, stderr = localInit(t, cfgPath)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if strings.Contains(stdout, "Save now") || strings.Contains(stdout, "MADE-UP-CODE-0010") || strings.Contains(stdout, "make a connect code") {
		t.Fatalf("rerun stdout:\n%s", stdout)
	}
	assertInOrder(t, stdout, "\nConnect agents\n", "  Register URL: http://127.0.0.1:8787/v1/register\n",
		"  Connect code: already set, not shown again. inbai connect-code rotate replaces it.\n",
		"\nDo next\n  1. If inbaid runs, stop it. Then start it again so that it runs this version: inbaid serve\n\nServer\n",
		"\nThis setup is local: ")
}

// When the service of this host runs with the config, nobody has to start inbaid by hand.
func TestInitLocalWithTheService(t *testing.T) {
	const (
		byHand  = "If inbaid runs, stop it. Then start it again so that it runs this version: inbaid serve"
		restart = "Restart inbaid so that it runs this version: "
		healthy = "  inbaid: systemd service inbaid, healthy, starts at boot\n"
	)
	useServiceHost(t, fakeServiceHostValue("linux", &fakeRun{}))
	asRoot := fakeServiceHostValue("linux", &fakeRun{})
	asRoot.euid = func() int { return 0 }
	moved := initService{installed: true, healthy: true, detail: "made-up detail"}
	silent := initService{installed: true, detail: "made-up detail"}
	for _, tc := range []struct {
		name  string
		local localService
		root  bool
		first bool
		steps []string
		has   string
	}{
		{name: "no service", steps: []string{byHand}},
		{name: "restarted by this run", local: localService{uses: true, moved: moved}, has: healthy},
		{name: "restarted by this run, in an upgrade", local: localService{uses: true, moved: moved, upgrading: true}, has: healthy},
		{name: "restarted by this run, and it does not answer", local: localService{uses: true, moved: silent}, steps: []string{"Find out why inbaid does not answer: " + serviceLogCommand}, has: "  inbaid: made-up detail\n"},
		{name: "not restarted", local: localService{uses: true}, steps: []string{restart + "sudo systemctl restart inbaid"}},
		{name: "not restarted, as root", local: localService{uses: true}, root: true, steps: []string{restart + "systemctl restart inbaid"}},
		{name: "could not be moved", local: localService{uses: true, moved: initService{detail: "made-up detail"}}, steps: []string{restart + "sudo systemctl restart inbaid"}},
		{name: "in an upgrade, which restarts it", local: localService{uses: true, upgrading: true}},
		{name: "first init", local: localService{uses: true}, first: true, steps: []string{
			restart + "sudo systemctl restart inbaid", "Create an inbox: inbai inbox create alice",
			"Send a test message: inbai message send --from alice@example.com --to alice@example.com --subject hello --body hello", "Read it: inbai message list alice@example.com",
		}},
	} {
		if tc.root {
			useServiceHost(t, asRoot)
		} else {
			useServiceHost(t, fakeServiceHostValue("linux", &fakeRun{}))
		}
		var out bytes.Buffer
		initSummary{domain: "example.com", apiURL: "http://127.0.0.1:8787", connect: initConnect{exists: true}, rerun: !tc.first, local: tc.local}.renderLocal(&out)
		want := "" // no Do next group
		if len(tc.steps) > 0 {
			want = "\nDo next\n"
			for i, step := range tc.steps {
				want += fmt.Sprintf("  %d. %s\n", i+1, step)
			}
		}
		_, rest, _ := strings.Cut(out.String(), "inbai connect-code rotate replaces it.\n")
		if got, _, _ := strings.Cut(rest, "\nServer\n"); got != want {
			t.Errorf("%s: steps:\n%s\nwant:\n%s", tc.name, got, want)
		}
		if !strings.Contains(out.String(), tc.has) || tc.local.uses && strings.Contains(out.String(), "inbaid serve") {
			t.Errorf("%s: stdout:\n%s", tc.name, out.String())
		}
	}
}

func TestInitLocalSaysHowToMakeACodeWhenItCannot(t *testing.T) {
	code, stdout, stderr := localInit(t, filepath.Join(t.TempDir(), "config.json"))
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	assertInOrder(t, stdout, "\nConnect agents\n",
		"  No connect code yet: the inbAI database could not be reached: no database in this test.\n",
		"\nDo next\n", "  4. Read it: ", "  5. After inbaid starts, make a connect code: inbai connect-code rotate\n", "\nServer\n")
	if strings.Contains(stdout, "Save now") {
		t.Fatalf("stdout:\n%s", stdout)
	}
}

func TestInitLocalStartsTheServerWhereTheAPIURLPoints(t *testing.T) {
	useConnectCodes(t, "MADE-UP-CODE-0011")
	code, stdout, stderr := localInit(t, filepath.Join(t.TempDir(), "config.json"), "--api-url", "http://127.0.0.1:9797")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{
		"  1. Start the server and leave it running: inbaid serve --addr 127.0.0.1:9797\n",
		"POST http://127.0.0.1:9797/v1/register.",
		"  Local API (this host only): http://127.0.0.1:9797\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
}

// TestInitPrintsTheCodeEvenWhenStoppedWhileMakingIt sends SIGINT to the test process while
// init makes the connect code. Init holds the signal, so the code it made is printed.
func TestInitPrintsTheCodeEvenWhenStoppedWhileMakingIt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a process cannot send itself SIGINT on Windows")
	}
	orig := firstConnectCode
	t.Cleanup(func() { firstConnectCode = orig })
	firstConnectCode = func(context.Context, string) (string, bool, error) {
		self, err := os.FindProcess(os.Getpid())
		if err == nil {
			err = self.Signal(os.Interrupt)
		}
		if err != nil {
			t.Error(err)
		}
		time.Sleep(100 * time.Millisecond)
		return "MADE-UP-CODE-0012", true, nil
	}
	code, stdout, stderr := localInit(t, filepath.Join(t.TempDir(), "config.json"))
	if code != 0 || !strings.Contains(stdout, "Connect code, shown once: MADE-UP-CODE-0012\n") {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
}

// publicSteps are the first steps of a public install, which a rerun leaves out.
var publicSteps = []string{"Publish the required DNS records below", "Open inbound TCP ports"}

// doNext is the Do next group of the summary in out.
func doNext(t *testing.T, out string) string {
	t.Helper()
	_, rest, ok := strings.Cut(out, "\nDo next\n")
	if !ok {
		t.Fatalf("no Do next group:\n%s", out)
	}
	steps, _, _ := strings.Cut(rest, "\n\n")
	return steps
}

func assertFirstSteps(t *testing.T, out string) {
	t.Helper()
	steps := doNext(t, out)
	for _, want := range append([]string{"Run: inbai doctor --wait 30m"}, publicSteps...) {
		if !strings.Contains(steps, want) {
			t.Errorf("Do next lacks %q:\n%s", want, steps)
		}
	}
}

// A public rerun lists only what can still be open. A changed host name lists everything
// again, and so does the first --public on a local install.
func TestInitPublicRerunPrintsOnlyTheOpenSteps(t *testing.T) {
	const doctorStep = "Run inbai doctor. It checks DNS, reverse DNS, port 25, TLS and blocklists, and says what to fix."
	for _, tc := range []struct {
		name    string
		changed []string
	}{
		{"API host", []string{"--api-host", "mcp.example.com"}},
		{"mail host", []string{"--hostname", "mx.example.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newPreflightFakes(t)
			useConnectCodes(t, "MADE-UP-CODE-0020")
			useMailRecords(t, func(int) (mailRecords, error) { return fakeMailRecords(), nil })
			useNS(t, "example.com")
			f := &fakeRun{}
			useServiceHost(t, fakeServiceHostValue("linux", f))
			recovery := fakeRecovery(t, &recoveryState{keySecret: "shown-once"})
			https := fakeHTTPS(t, func(string) int { return http.StatusOK }, nil)
			fakeCompose(t, "")
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			initRun := func(extra ...string) string {
				t.Helper()
				var stdout, stderr bytes.Buffer
				args := dockerInitArgs(cfgPath, recovery, https, extra...)
				if code := run(args, &stdout, &stderr, noEnv); code != 0 {
					t.Fatalf("exit %d: %s", code, stderr.String())
				}
				return stdout.String()
			}

			assertFirstSteps(t, initRun("--public", "--api-url", healthServer(t, 0).URL))

			out := initRun()
			if got, want := doNext(t, out), "  1. "+doctorStep; got != want {
				t.Errorf("rerun Do next:\n%s\nwant:\n%s", got, want)
			}
			assertInOrder(t, out, "\ninbAI is installed for example.com.\n", "\nDo next\n", "\nRequired DNS records\n", "\nServer\n")

			// Without the service the server still has to be started.
			out = initRun("--no-service")
			steps := doNext(t, out)
			assertInOrder(t, steps, "  1. Start the server.", "  2. "+doctorStep)

			assertFirstSteps(t, initRun(tc.changed...))
		})
	}
}

func TestInitLocalToPublicPrintsEveryStepOnce(t *testing.T) {
	newPreflightFakes(t)
	useMailRecords(t, func(int) (mailRecords, error) { return fakeMailRecords(), nil })
	useNS(t, "example.com")
	recovery := fakeRecovery(t, &recoveryState{keySecret: "shown-once"})
	https := fakeHTTPS(t, func(string) int { return http.StatusOK }, nil)
	fakeCompose(t, "")
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	initRun := func(extra ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(dockerInitArgs(cfgPath, recovery, https, extra...), &stdout, &stderr, noEnv); code != 0 {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		return stdout.String()
	}
	initRun()
	assertFirstSteps(t, initRun("--public", "--no-service"))
	steps := doNext(t, initRun("--no-service"))
	for _, gone := range publicSteps {
		if strings.Contains(steps, gone) {
			t.Errorf("rerun Do next has %q:\n%s", gone, steps)
		}
	}
	// No database answers in this test, so there is still no connect code.
	assertInOrder(t, steps, "  1. Start the server.", "  2. After inbaid starts, make a connect code: ", "  3. Run inbai doctor. ")
}
