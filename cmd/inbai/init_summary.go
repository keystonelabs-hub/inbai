// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend/stalwart"
)

// publicHostGuideURL is the guide for a mail server that other servers can reach.
const publicHostGuideURL = "https://github.com/keystonelabs-hub/inbai/blob/main/docs/guides/public-host.md"

// initSummary is what a Docker-mode init prints when it is done.
type initSummary struct {
	domain        string
	mailHost      string
	configPath    string
	stackDir      string
	apiURL        string
	registerURL   string
	retentionDays int
	connect       initConnect

	// The rest is for a public install. publicURL is empty on a local one.
	publicURL string
	apiRecord map[string]string
	// service is nil when init did not run the service step.
	service    *initService
	reverseDNS bool
	mail       mailRecords
	mailOK     bool
	// dnsZone is the DNS zone the table names hosts in. zoneFound is false when the NS
	// lookup found none and dnsZone is the domain itself.
	dnsZone   string
	zoneFound bool

	// switched is true when --local turned a public install back into a local one.
	switched bool
	// local is for a local install whose inbaid can run as a service that an earlier command
	// installed.
	local localService
	// rerun is true when an earlier init set up this same install, so Do next leaves
	// out the steps of a first install.
	rerun bool
}

// summaryWriter writes the groups of the summary, each after a blank line.
type summaryWriter struct{ w io.Writer }

func (s summaryWriter) group(title string) { writef(s.w, "\n%s\n", title) }

func (s summaryWriter) line(format string, args ...any) {
	writef(s.w, "  "+format+"\n", args...)
}

func (s summaryWriter) steps(steps []string) {
	if len(steps) == 0 {
		return
	}
	s.group("Do next")
	for i, step := range steps {
		s.line("%d. %s", i+1, step)
	}
}

// saveNow writes the connect code when init made one. It reports whether it did.
func (s initSummary) saveNow(out summaryWriter) bool {
	if s.connect.code == "" {
		return false
	}
	out.group("Save now")
	out.line("Connect code, shown once: %s", s.connect.code)
	out.line("An agent registers with it at POST %s. %s makes a new one.", s.registerURL, rotateCommand)
	return true
}

// connectLine is the connect code line of Connect agents when init did not show a code.
func (s initSummary) connectLine() string {
	if s.connect.exists {
		return "Connect code: already set, not shown again. " + rotateCommand + " replaces it."
	}
	return "No connect code yet: " + s.connect.reason + "."
}

// connectStep is the Do next step that makes a connect code, or "" when one is set.
func (s initSummary) connectStep() string {
	if s.connect.code != "" || s.connect.exists {
		return ""
	}
	return "After inbaid starts, make a connect code: " + rotateCommand
}

// serveCommand starts inbaid where the CLI looks for it.
func (s initSummary) serveCommand() string {
	if addr, ok := loopbackListenAddr(s.apiURL); ok && addr != inbaidUpstream {
		return "inbaid serve --addr " + addr
	}
	return "inbaid serve"
}

func (s initSummary) server(out summaryWriter) {
	out.group("Server")
	if s.service != nil {
		switch {
		case !s.service.installed:
			out.line("inbaid: not installed as a service: %s", s.service.detail)
		case s.service.healthy:
			out.line("inbaid: systemd service inbaid, healthy, starts at boot")
		default:
			out.line("inbaid: %s", s.service.detail)
		}
	}
	out.line("Config: %s (operator token and password)", s.configPath)
	out.line("Stack:  %s", s.stackDir)
	out.line("        Stop with: docker compose -f \"%s\" down", filepath.Join(s.stackDir, "compose.yaml"))
	if stalwart.Loopback(s.apiURL) {
		out.line("Local API (this host only): %s", s.apiURL)
	} else {
		out.line("API: %s", s.apiURL)
	}
	out.line("Operator login: operator@%s", s.domain)
	if s.retentionDays == 0 {
		out.line("Retention: messages are kept until they are deleted")
	} else {
		out.line("Retention: %d days", s.retentionDays)
	}
}

// renderPublic writes the summary of a public install.
func (s initSummary) renderPublic(w io.Writer) {
	out := summaryWriter{w}
	writef(w, "\ninbAI is installed for %s.\n", s.domain)
	saved := s.saveNow(out)

	out.group("Connect agents")
	out.line("MCP URL:      %s/mcp", s.publicURL)
	out.line("Register URL: %s", s.registerURL)
	if !saved {
		out.line("%s", s.connectLine())
	}

	var steps []string
	if !s.rerun {
		steps = append(steps, "Publish the required DNS records below at your DNS provider.")
		if s.reverseDNS {
			steps = append(steps, fmt.Sprintf("Point %s at this server with an A record, and set the server's reverse DNS (PTR) to %s at your VPS provider.", s.mailHost, s.mailHost))
		}
		steps = append(steps, "Open inbound TCP ports 25, 80 and 443.")
	}
	switch {
	case s.service == nil || !s.service.installed:
		steps = append(steps, "Start the server. Run "+serviceInstallCommand+", or run "+s.serveCommand()+" and leave it running.")
	case !s.service.healthy:
		steps = append(steps, "Find out why inbaid does not answer: "+serviceLogCommand)
	}
	if step := s.connectStep(); step != "" {
		steps = append(steps, step)
	}
	if s.rerun {
		steps = append(steps, "Run inbai doctor. It checks DNS, reverse DNS, port 25, TLS and blocklists, and says what to fix.")
	} else {
		steps = append(steps, "Run: inbai doctor --wait 30m")
	}
	out.steps(steps)

	s.dnsRecords(out)
	s.server(out)
}

// dnsRecords writes the records the operator must publish as the table of domain add, then
// the optional ones and how many are not needed.
func (s initSummary) dnsRecords(out summaryWriter) {
	out.group("Required DNS records")
	t := dnsTable{domain: dnsName(s.domain), zone: s.dnsZone, zoneFound: s.zoneFound, dkim: true}
	if t.zone == "" {
		t.zone = t.domain
	}
	ok := s.mailOK
	var records []zoneRecord
	if ok {
		var err error
		records, err = s.mail.classify(s.domain, s.mailHost)
		ok = err == nil
	}
	if ok {
		t = newDNSTable(records, s.domain, s.mailHost, t.zone, t.zoneFound)
	}
	api := dnsRow{Type: s.apiRecord["type"], Host: zoneHost(s.apiRecord["name"], t.zone), Status: "not checked", Value: s.apiRecord["value"]}
	rows := append([]dnsRow{api}, t.required...)
	cols := columnsFor(rows)
	out.line("%s", t.zoneLine("inbai domain add --dns-zone sets the zone."))
	cols.write(out.w, dnsHeader)
	for _, row := range rows {
		cols.write(out.w, row)
	}
	addCommand := "inbai domain add --domain " + s.domain
	if !ok {
		writef(out.w, "The mail DNS records could not be read yet. Run %s to see them.\n", addCommand)
		return
	}
	writef(out.w, "%s\n", valuesLine)
	if !t.dkim {
		writef(out.w, "%s\n", dkimLine("Run "+addCommand+" in a minute to see them."))
	}
	if t.mismatch {
		writef(out.w, "%s\n", mismatchLine)
	}
	var optional []string
	for _, record := range records {
		if record.need != needOptional {
			continue
		}
		item := record.entry.Name + ". " + record.entry.Type
		if record.entry.Name == "_smtp._tls."+dnsName(s.domain) {
			item += " (TLS reports only)"
		}
		optional = append(optional, item)
	}
	if len(optional) > 0 {
		writef(out.w, "Optional: %s.\n", strings.Join(optional, ", "))
	}
	full := addCommand + " --format zone prints the full zone."
	if text := notNeededText(t.notNeeded); text != "" {
		full = text + " " + full
	}
	writef(out.w, "%s\n", full)
}

// renderLocal writes the summary of an install on this computer.
func (s initSummary) renderLocal(w io.Writer) {
	out := summaryWriter{w}
	writef(w, "\ninbAI is set up for %s on this computer.\n", s.domain)
	if !s.saveNow(out) {
		out.group("Connect agents")
		out.line("Register URL: %s", s.registerURL)
		out.line("%s", s.connectLine())
	}
	if s.local.moved.installed {
		s.service = &s.local.moved
	}
	if !s.switched {
		inbox := "alice@" + s.domain
		steps := []string{
			"Start the server and leave it running: " + s.serveCommand(),
			"In a second terminal, create an inbox: inbai inbox create alice",
			fmt.Sprintf("Send a test message: inbai message send --from %s --to %s --subject hello --body hello", inbox, inbox),
			"Read it: inbai message list " + inbox,
		}
		if s.rerun {
			steps = []string{"If inbaid runs, stop it. Then start it again so that it runs this version: " + s.serveCommand()}
		}
		if s.local.uses {
			// systemd runs inbaid, so the first step, which starts it by hand, is not right.
			steps = steps[1:]
			if !s.rerun {
				steps[0] = "Create an inbox: inbai inbox create alice"
			}
			if step := s.local.step(); step != "" {
				steps = append([]string{step}, steps...)
			}
		}
		if step := s.connectStep(); step != "" {
			steps = append(steps, step)
		}
		out.steps(steps)
	}
	s.server(out)
	if !s.switched {
		writef(w, "\nThis setup is local: it cannot send to or receive from other mail servers. For a real mail server see %s or run inbai init --public.\n", publicHostGuideURL)
	}
}
