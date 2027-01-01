// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// readDeployCompose reads a file of the hand-run stack in deploy/compose. The
// test lives here, next to caddyfile, so the two can be compared.
func readDeployCompose(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "deploy", "compose", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func deployService(t *testing.T, compose, name string) string {
	t.Helper()
	svc := regexp.MustCompile(`(?s)\n  ` + name + `:\n.*?(\n  \S|\n\S|\z)`).FindString(compose)
	if svc == "" {
		t.Fatalf("deploy/compose/compose.yaml has no %s service", name)
	}
	return svc
}

// Stalwart's own HTTPS serves its JMAP and management API. The hand-run stack
// keeps it on the loopback address unless the operator chooses another bind.
func TestDeployComposeStalwartHTTPSNotPublic(t *testing.T) {
	svc := deployService(t, readDeployCompose(t, "compose.yaml"), "stalwart")
	if !strings.Contains(svc, `- "${HTTPS_BIND:-127.0.0.1:8443}:443"`) {
		t.Errorf("stalwart does not bind its HTTPS to loopback through HTTPS_BIND:\n%s", svc)
	}
	for _, line := range strings.Split(svc, "\n") {
		trimmed := strings.Trim(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "-")), `"`)
		if trimmed == "443:443" {
			t.Errorf("stalwart publishes port 443 on all interfaces: %q", line)
		}
	}
}

// INBAI_PUBLIC_URL must reach inbaid, or sign-in by URL has no https issuer.
// It defaults to empty, which inbaid reads as unset.
func TestDeployComposePassesPublicURL(t *testing.T) {
	svc := deployService(t, readDeployCompose(t, "compose.yaml"), "inbaid")
	if !strings.Contains(svc, "      INBAI_PUBLIC_URL: ${INBAI_PUBLIC_URL:-}\n") {
		t.Errorf("inbaid does not receive INBAI_PUBLIC_URL:\n%s", svc)
	}
}

// .dockerignore leaves out .git, so the commit reaches the image only as a build
// argument. An ARG of the build stage does not reach the last stage.
func TestDeployComposeImageRecordsTheCommit(t *testing.T) {
	dockerfile := readDeployCompose(t, "Dockerfile")
	last := dockerfile[strings.LastIndex(dockerfile, "\nFROM ")+1:]
	_, afterARG, ok := strings.Cut(last, "\nARG INBAI_COMMIT=\"\"\n")
	if !ok {
		t.Fatalf("the last stage does not declare ARG INBAI_COMMIT with an empty default:\n%s", last)
	}
	if !strings.Contains("\n"+afterARG, "\nLABEL org.opencontainers.image.revision=\"$INBAI_COMMIT\"\n") {
		t.Errorf("the last stage does not label the image with INBAI_COMMIT after the ARG:\n%s", last)
	}
}

func TestDeployComposePassesTheCommit(t *testing.T) {
	svc := deployService(t, readDeployCompose(t, "compose.yaml"), "inbaid")
	if !strings.Contains(svc, "\n      args:\n        INBAI_COMMIT: ${INBAI_COMMIT:-}\n") {
		t.Errorf("the inbaid build does not receive INBAI_COMMIT with an empty default:\n%s", svc)
	}
}

// The caddy service runs only with the public profile, proxies over the
// Compose network, and takes its host name from the environment.
func TestDeployComposeCaddyService(t *testing.T) {
	compose := readDeployCompose(t, "compose.yaml")
	svc := deployService(t, compose, "caddy")
	for _, want := range []string{
		"    restart: unless-stopped\n",
		`    profiles: ["public"]` + "\n",
		"      API_HOST: ${API_HOST:-}\n",
		"      - ./Caddyfile:/etc/caddy/Caddyfile:ro\n",
		"      - caddy:/data\n",
	} {
		if !strings.Contains(svc, want) {
			t.Errorf("caddy service lacks %q:\n%s", want, svc)
		}
	}
	if strings.Contains(svc, "network_mode") {
		t.Errorf("caddy must use the Compose network:\n%s", svc)
	}
	if !regexp.MustCompile(`(?m)^volumes:\n(  \w+:\n)*  caddy:$`).MatchString(compose) {
		t.Error("compose.yaml does not declare the caddy volume")
	}
}

// Every service restarts after a reboot, as in the embedded stack.
func TestDeployComposeServicesRestart(t *testing.T) {
	compose := readDeployCompose(t, "compose.yaml")
	for _, name := range []string{"postgres", "stalwart", "inbaid", "caddy"} {
		if !strings.Contains(deployService(t, compose, name), "    restart: unless-stopped\n") {
			t.Errorf("service %s has no restart: unless-stopped", name)
		}
	}
}

// caddyShape reduces a Caddyfile to the lines that decide what is proxied:
// comments, blank lines, the site address, and the upstream are dropped.
func caddyShape(t *testing.T, caddyfile string) []string {
	t.Helper()
	var out []string
	for _, line := range strings.Split(caddyfile, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
		case strings.HasPrefix(trimmed, "reverse_proxy "):
			out = append(out, "reverse_proxy")
		case strings.HasSuffix(trimmed, " {") && !strings.HasPrefix(trimmed, "handle") && !strings.HasPrefix(trimmed, "@"):
			out = append(out, "SITE {")
		default:
			out = append(out, trimmed)
		}
	}
	return out
}

// The route allow-list in deploy/compose must equal the one that inbai init
// --public writes, so the two stacks cannot drift apart.
func TestDeployCaddyfileMatchesInit(t *testing.T) {
	got := caddyShape(t, readDeployCompose(t, "Caddyfile"))
	want := caddyShape(t, caddyfile("api.example.com"))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("deploy/compose/Caddyfile differs from caddyfile():\ngot:\n%s\nwant:\n%s",
			strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	raw := readDeployCompose(t, "Caddyfile")
	if !strings.Contains(raw, "\n{$API_HOST} {\n") {
		t.Error("the site address is not {$API_HOST}")
	}
	if !strings.Contains(raw, "\treverse_proxy inbaid:8787\n") {
		t.Error("the Caddyfile does not proxy to the inbaid container")
	}
}

// Both Caddyfiles write an access log for the API host. caddyShape keeps the log line, so
// TestDeployCaddyfileMatchesInit also compares it.
func TestCaddyfilesWriteAnAccessLog(t *testing.T) {
	site := regexp.MustCompile(`(?s)\n(api\.example\.com|\{\$API_HOST\}) \{\n.*\n\}\n`)
	for name, text := range map[string]string{
		"caddyfile()":              caddyfile("api.example.com"),
		"deploy/compose/Caddyfile": readDeployCompose(t, "Caddyfile"),
	} {
		block := site.FindString(text)
		if !strings.Contains(block, "\n\tlog\n") {
			t.Errorf("%s has no log line in its site block:\n%s", name, text)
		}
	}
}

// The access log goes to the caddy container's log, so both Compose files cap that log.
func TestComposeCapsTheCaddyAndStalwartLogs(t *testing.T) {
	want := "    logging:\n      driver: json-file\n      options:\n        max-size: 10m\n        max-file: \"5\"\n"
	for _, service := range []string{"caddy", "stalwart"} {
		for name, svc := range map[string]string{
			"cmd/inbai/stack/compose.yaml": deployService(t, string(stackCompose), service),
			"deploy/compose/compose.yaml":  deployService(t, readDeployCompose(t, "compose.yaml"), service),
		} {
			if !strings.Contains(svc, want) {
				t.Errorf("%s: the %s service does not cap its log:\n%s", name, service, svc)
			}
		}
	}
}

// Both stacks run the same images, at an exact version. A moving tag such as
// caddy:2 is fetched once and never again, and lets two installs of one release
// run different servers. CI tests against the same PostgreSQL.
func TestComposeStacksPinTheSameImages(t *testing.T) {
	ci, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	image := regexp.MustCompile(`(?m)^ +image: (\S+)\r?$`)
	for service, exact := range map[string]*regexp.Regexp{
		"stalwart": regexp.MustCompile(`^stalwartlabs/stalwart:v\d+\.\d+\.\d+$`),
		"postgres": regexp.MustCompile(`^postgres:16\.\d+-alpine$`),
		"caddy":    regexp.MustCompile(`^caddy:2\.\d+\.\d+$`),
	} {
		files := map[string]string{
			"cmd/inbai/stack/compose.yaml": deployService(t, string(stackCompose), service),
			"deploy/compose/compose.yaml":  deployService(t, readDeployCompose(t, "compose.yaml"), service),
		}
		if service == "postgres" {
			files[".github/workflows/ci.yml"] = string(ci)
		}
		got := map[string]string{}
		for name, text := range files {
			m := image.FindStringSubmatch(text)
			if m == nil {
				t.Fatalf("%s: the %s service has no image", name, service)
			}
			if !exact.MatchString(m[1]) {
				t.Errorf("%s: %s image %q is not at an exact version", name, service, m[1])
			}
			got[m[1]] = name
		}
		if len(got) != 1 {
			t.Errorf("%s has different images: %v", service, got)
		}
	}
}

// inbaid runs as its own user in the container, with a copy of the config that
// only that user can read. The container itself starts as root, because the
// config on the host is readable only for its owner.
func TestDeployComposeRunsInbaidAsItsOwnUser(t *testing.T) {
	dockerfile := readDeployCompose(t, "Dockerfile")
	if !strings.Contains(dockerfile, "useradd --system --uid 10001 ") {
		t.Error("the Dockerfile does not make the inbaid user with a fixed uid")
	}
	if regexp.MustCompile(`(?m)^USER `).MatchString(dockerfile) {
		t.Error("a USER line stops the entrypoint from reading a config.json that belongs to another user")
	}
	if svc := deployService(t, readDeployCompose(t, "compose.yaml"), "inbaid"); !strings.Contains(svc, "    tmpfs:\n      - /run/inbaid:mode=0711\n") {
		t.Errorf("the copy of the config is not kept in memory:\n%s", svc)
	}
	entrypoint := readDeployCompose(t, "inbaid-entrypoint.sh")
	_, asRoot, ok := strings.Cut(entrypoint, "\nfi\n")
	if !ok {
		t.Fatal("the entrypoint does not handle a container that starts as another user")
	}
	for _, want := range []string{
		`install -m 0400 -o inbaid -g inbaid "$config" /run/inbaid/config.json`,
		"exec setpriv --reuid=inbaid --regid=inbaid --clear-groups --inh-caps=-all --no-new-privs \\\n" +
			"\t/usr/local/bin/inbaid serve --config /run/inbaid/config.json --addr 0.0.0.0:8787\n",
	} {
		if !strings.Contains(asRoot, want) {
			t.Errorf("the entrypoint lacks %q", want)
		}
	}
	if n := strings.Count(asRoot, "/usr/local/bin/inbaid"); n != 1 {
		t.Errorf("the entrypoint starts inbaid %d times as root, want one start through setpriv", n)
	}
}

// On an empty volume the postgres image first runs a set-up server that listens on the Unix
// socket only, before the inbai database exists. The health check asks over TCP, so it passes
// only for the server that stays.
func TestComposeStacksCheckPostgresOverTCP(t *testing.T) {
	for file, svc := range map[string]string{
		"cmd/inbai/stack/compose.yaml": deployService(t, string(stackCompose), "postgres"),
		"deploy/compose/compose.yaml":  deployService(t, readDeployCompose(t, "compose.yaml"), "postgres"),
	} {
		if !strings.Contains(svc, `test: ["CMD-SHELL", "pg_isready -h 127.0.0.1 -U stalwart -d stalwart"]`) {
			t.Errorf("%s does not check PostgreSQL over TCP:\n%s", file, svc)
		}
	}
}
