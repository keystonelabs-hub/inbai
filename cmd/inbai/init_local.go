// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

// keepPublicNotice is what init prints when it keeps a public install public without --public.
const keepPublicNotice = "init: this host is a public install and stays public; give --local to switch it back to a local trial\n"

// externalRerunRefusal is init's answer to a Docker-mode run, with or without --domain,
// when the config was made in external mode.
const externalRerunRefusal = "init: this config was made without Docker, so init does not start a Docker stack for it. To run init again, set " + recoveryPasswordEnv + " and give --url or --no-docker. For a new Docker install, use another --config.\nNothing was written or changed.\n"

// What stopCaddy found and did. initDockerStack reports it in dockerInitResult.
const (
	caddyNone    = "none"    // no Caddy container was there
	caddyRemoved = "removed" // the Caddy container is stopped and removed
	caddyFailed  = "failed"  // Docker could not look for it or remove it
)

// localFlagProblem returns the usage error for --local, or "".
func localFlagProblem(local, public, external bool) string {
	switch {
	case !local:
		return ""
	case public:
		return "give --public or --local, not both"
	case external:
		return "--local needs Docker mode, without --url, --no-docker or " + recoveryPasswordEnv
	}
	return ""
}

// initStackDir is the stack directory a Docker-mode init uses.
func initStackDir(flagDir string, existing config.File, configPath string) string {
	switch {
	case flagDir != "":
		return flagDir
	case existing.StackDir != "":
		return existing.StackDir
	}
	return filepath.Join(filepath.Dir(configPath), "stack")
}

// localSwitch is what init --local undoes on a host that is a public install.
// The zero value is an init that switches nothing.
type localSwitch struct {
	active   bool
	stackDir string
	// publicURL is the publicUrl in config.json before this run, and cleared
	// says init --public wrote it, so this run removes it.
	publicURL string
	cleared   bool
	// caddy is what stopCaddy did: caddyNone, caddyRemoved or caddyFailed.
	caddy string
}

// unclearModeRefusal is init's answer to a run without --public and --local when the
// config and the stack disagree about whether the host is public.
const unclearModeRefusal = "init: cannot tell whether this host is public or local: config.json has the publicUrl of a public install, but the stack does not publish its ports. Give --public or --local.\nNothing was written or changed.\n"

// keepsPublic decides what a Docker-mode run without --public and --local does. keep is
// true when the stack publishes its ports: the host stays public. Without it, one forgotten
// flag would move SMTP back to loopback and remove Caddy, and the live server would stop
// taking mail and stop serving the API. The stored stack directory counts too, so a new
// --stack-dir does not turn a public host local. unclear is true when only the publicUrl
// says public: init then asks for --public or --local and changes nothing.
func keepsPublic(existing config.File, stackDir string) (keep, unclear bool) {
	if stackEnvPublic(stackDir) || stackEnvPublic(existing.StackDir) {
		return true, false
	}
	return false, alreadyPublicInstall(existing, stackDir) || alreadyPublicInstall(existing, existing.StackDir)
}

// planLocalSwitch runs before init writes anything. It is the zero value unless --local is
// given on a public install.
func planLocalSwitch(existing config.File, stackDir string, local bool) localSwitch {
	if !local || !alreadyPublicInstall(existing, stackDir) {
		return localSwitch{}
	}
	return localSwitch{
		active:    true,
		stackDir:  stackDir,
		publicURL: existing.PublicURL,
		cleared:   initWrotePublicURL(existing.PublicURL, stackDir),
	}
}

// apply removes the publicUrl that init --public wrote. A publicUrl set by hand,
// for the operator's own reverse proxy, stays.
func (s localSwitch) apply(cfg *config.File) {
	if s.active && s.cleared {
		cfg.PublicURL = ""
	}
}

func (s localSwitch) smtpBind() string {
	return readEnvValue(filepath.Join(s.stackDir, ".env"), "SMTP_BIND")
}

func (s localSwitch) caddyText() string {
	switch s.caddy {
	case caddyRemoved:
		return "The Caddy container is removed, so ports 80 and 443 are free."
	case caddyFailed:
		return "The Caddy container could not be removed and may still hold ports 80 and 443; see the warning above."
	}
	return "No Caddy container was running."
}

func (s localSwitch) publicURLText() string {
	switch {
	case s.publicURL == "":
		return "config.json has no publicUrl."
	case s.cleared:
		return "publicUrl " + s.publicURL + " is removed from config.json."
	}
	return "publicUrl " + s.publicURL + " stays in config.json: init --public did not write it."
}

const localServiceText = "If init --public installed inbaid as a systemd service, it stays installed. Restart it with sudo systemctl restart inbaid so it reads the new config, or remove it with: inbai service uninstall"

// print tells the operator what --local changed.
func (s localSwitch) print(w io.Writer) {
	if !s.active {
		return
	}
	writef(w, "This host is a local trial again:\n")
	writef(w, "  Stalwart's SMTP port is on %s again, so mail from outside no longer arrives.\n", s.smtpBind())
	writef(w, "  %s\n", s.caddyText())
	writef(w, "  %s\n", s.publicURLText())
	writef(w, "  %s\n", localServiceText)
}

// fill puts the same facts in the init --json payload.
func (s localSwitch) fill(payload map[string]any) {
	if !s.active {
		return
	}
	payload["switchedToLocal"] = map[string]any{
		"smtpBind": s.smtpBind(),
		"caddy":    s.caddy,
		"publicUrl": map[string]any{
			"value":   s.publicURL,
			"cleared": s.cleared,
			"detail":  s.publicURLText(),
		},
		"service": map[string]any{"removed": false, "detail": localServiceText},
	}
}

// initWrotePublicURL reports whether publicURL is the one init --public wrote:
// https:// and the host the stack's Caddyfile serves. Only init --public writes
// that Caddyfile, and a run without --public leaves it on disk. A publicUrl set
// by hand for another reverse proxy names a different host, or there is no
// Caddyfile at all.
func initWrotePublicURL(publicURL, stackDir string) bool {
	if publicURL == "" || stackDir == "" {
		return false
	}
	host := caddyfileHost(filepath.Join(stackDir, "Caddyfile"))
	return host != "" && strings.EqualFold(strings.TrimRight(publicURL, "/"), "https://"+host)
}

// caddyfileHost returns the site address of the Caddyfile init --public
// writes: the first line at the left margin that opens a block and is not the
// global options block. It returns "" when there is no such file or line.
func caddyfileHost(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			continue
		}
		site, ok := strings.CutSuffix(strings.TrimSpace(line), "{")
		site = strings.TrimSpace(site)
		if ok && site != "" {
			return site
		}
	}
	return ""
}
