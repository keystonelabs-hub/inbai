// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/doctor"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/stalwart"
)

// doctorProbe is the network access inbai doctor uses. Tests replace it.
var doctorProbe doctor.Probe = doctor.Live()

// doctorRoundTimeout is how long one round of checks may take.
const doctorRoundTimeout = 2 * time.Minute

// doctorLastRoundTimeout is the least time the last round of doctor --wait gets. That round
// starts at the deadline, so without a floor its context would be over before it began. A
// wait can end this much late. Tests shorten it.
var doctorLastRoundTimeout = 30 * time.Second

// These are the clock and the pause between rounds of doctor --wait. Tests replace them, so
// no test sleeps for real.
var (
	doctorInterval = 20 * time.Second
	doctorNow      = time.Now
	doctorSleep    = func(ctx context.Context, d time.Duration) error {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
)

func doctorCmd(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		writef(stderr, "usage: inbai doctor [--domain name] [--config path] [--tls-insecure] [--address ipv4] [--wait duration] [--json]\n")
		fs.PrintDefaults()
	}
	domain := fs.String("domain", "", "domain to check (default is the domain in the config file)")
	configPath := fs.String("config", "", "config file written by inbai init")
	tlsInsecure := fs.Bool("tls-insecure", false, "skip TLS verification for a server that is not on localhost")
	wait := fs.Duration("wait", 0, "keep checking every 20 seconds until every check is ok or this long has passed, such as 30m (0 checks once)")
	asJSON := fs.Bool("json", false, "print JSON")
	address := fs.String("address", "", "this server's public IPv4 address, such as 203.0.113.7, for the Address checks (default is the public IPv4 addresses of this machine's interfaces)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *wait < 0 {
		writef(stderr, "doctor: --wait must not be negative\n")
		return 2
	}
	var given net.IP
	if *address != "" {
		addr, err := netip.ParseAddr(*address)
		if err != nil || !addr.Is4() {
			writef(stderr, "doctor: --address must be an IPv4 address, such as 203.0.113.7\n")
			return 2
		}
		given = net.IP(addr.AsSlice())
	}
	path, err := configFilePath(*configPath, stderr, getenv)
	if err != nil {
		writef(stderr, "config directory: %s\n", err)
		return 1
	}
	cfg, err := readConfig(path)
	if err != nil {
		writef(stderr, "read config: %s\n", err)
		return 1
	}
	if cfg.APIKey == "" || cfg.StalwartURL == "" {
		writef(stderr, "run inbai init before doctor\n")
		return 2
	}
	name := *domain
	if name == "" {
		name = cfg.Domain
	}
	if name == "" {
		writef(stderr, "doctor needs --domain\n")
		return 2
	}
	client := stalwartClient(cfg, *tlsInsecure)
	api := doctorAPI{base: apiBaseURL(cfg.APIURL, stderr), configPath: path, getenv: getenv}
	round := func(ctx context.Context) ([]doctor.Line, error) {
		return doctorRound(ctx, client, cfg, name, doctorServer(given, cfg), api)
	}
	if *wait > 0 {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return doctorWait(ctx, round, *wait, *asJSON, stdout, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), doctorRoundTimeout)
	defer cancel()
	lines, err := round(ctx)
	if err != nil {
		writef(stderr, "doctor: %s\n", err)
		return 1
	}
	printDoctor(stdout, *asJSON, lines)
	if !doctor.Healthy(lines) {
		return 1
	}
	return 0
}

// doctorAPI is where doctor asks inbaid about registration: the base URL, the config
// file it comes from, and the environment the token comes from.
type doctorAPI struct {
	base, configPath string
	getenv           func(string) string
}

// doctorRegistrationTimeout bounds the token exchange and the call to inbaid together, so
// a server that hangs does not hold up the other checks. Tests shorten it.
var doctorRegistrationTimeout = 10 * time.Second

// doctorRound runs every check once. An error means the checks could not run at all.
func doctorRound(ctx context.Context, client *stalwart.Client, cfg config.File, name string, server doctor.Server, api doctorAPI) ([]doctor.Line, error) {
	zone, err := stalwart.ZoneFile(ctx, client, name)
	if errors.Is(err, stalwart.ErrDomainNotConfigured) {
		return []doctor.Line{{Text: fmt.Sprintf("Domain %s: domain is not configured in Stalwart; fix: run inbai domain add --domain %s", name, name)}}, nil
	}
	if err != nil {
		return nil, stalwartDownHint(err, cfg)
	}
	entries, err := stalwart.Entries(zone)
	if err != nil {
		return nil, err
	}
	// Required records are checked, optional ones are shown without failing, and records
	// that inbAI does not need get no line.
	mailHost := mailHostName(cfg)
	var records []doctor.Record
	for _, entry := range entries {
		if entry.Type != "MX" && entry.Type != "TXT" {
			continue
		}
		need := classifyRecord(name, mailHost, entry)
		if need == needNotNeeded {
			continue
		}
		records = append(records, doctor.Record{Name: entry.Name, Type: entry.Type, Value: entry.Value, Optional: need == needOptional})
	}
	lines := doctor.Run(ctx, records, cfg.Hostname, cfg.PublicURL, server, doctorProbe)
	if !hasDKIM(entries, name) {
		lines = append(lines, doctor.Line{Text: fmt.Sprintf("DKIM %s: fix: the server has no DKIM key for this domain yet; run inbai doctor again in a minute", name)})
	}
	lines, err = withPlusInboxLine(ctx, client, cfg, lines)
	if err != nil {
		return nil, err
	}
	if line, ok := mailServerLine(cfg); ok {
		lines = append(lines, line)
	}
	return append(lines, registrationLine(ctx, cfg, api)), nil
}

// mailServerLine is a warning on an install whose config was written before init
// stored stalwartCertSha256. It is ok, so it does not change the exit code or hold
// doctor --wait: mail works, and inbaid talks to Stalwart as it did before.
func mailServerLine(cfg config.File) (doctor.Line, bool) {
	if cfg.StalwartCertSha256 != "" || !strings.HasPrefix(cfg.StalwartURL, "https://") || !stalwart.Loopback(cfg.StalwartURL) {
		return doctor.Line{}, false
	}
	return doctor.Line{OK: true, Text: "Mail server: warning: inbaid cannot check that it talks to the mail server it set up. " +
		"Run inbai init again with the same domain and flags, then restart inbaid"}, true
}

// doctorServer returns the addresses the A records must point to: the --address
// value when it is set, else the public IPv4 addresses on this machine's
// interfaces. Those say nothing when doctor runs on another machine, or when the
// public address is not on an interface, as behind NAT. Then the address is not
// checked, so doctor --wait is not held by a fix that can never clear.
func doctorServer(given net.IP, cfg config.File) doctor.Server {
	if given != nil {
		return doctor.Server{IPs: []net.IP{given}}
	}
	const hint = "; name this server's public IPv4 address with --address"
	if !stalwart.Loopback(cfg.StalwartURL) {
		return doctor.Server{Unknown: "doctor is not running on the server" + hint}
	}
	ips, err := preflightHostIPs()
	if err != nil {
		return doctor.Server{Unknown: "the addresses of this machine cannot be listed" + hint}
	}
	var own []net.IP
	for _, ip := range ips {
		if publicIPv4(ip) && !slices.ContainsFunc(own, ip.Equal) {
			own = append(own, ip.To4())
		}
	}
	if len(own) == 0 {
		return doctor.Server{Unknown: "this machine has no public IPv4 address on an interface" + hint}
	}
	return doctor.Server{IPs: own}
}

// withPlusInboxLine adds one failing line that names every inbox, on any domain,
// with a + before the @. Such an inbox was created before + was refused in names.
// Mail for name+tag is delivered to name, so it never gets its own mail. Nothing
// is deleted. With no such inbox it adds nothing.
func withPlusInboxLine(ctx context.Context, client *stalwart.Client, cfg config.File, lines []doctor.Line) ([]doctor.Line, error) {
	mail := stalwart.Mail{Client: client}
	var found []string
	page := mailbackend.Page{Limit: mailbackend.MaxLimit}
	for {
		accounts, next, err := mail.ListInboxes(ctx, page)
		if err != nil {
			return nil, stalwartDownHint(err, cfg)
		}
		for _, account := range accounts {
			local, _, _ := strings.Cut(account.Local, "@")
			if strings.Contains(local, "+") {
				found = append(found, account.Local)
			}
		}
		if next == "" {
			break
		}
		page.After = next
	}
	if len(found) == 0 {
		return lines, nil
	}
	slices.Sort(found)
	return append(lines, doctor.Line{Text: fmt.Sprintf(`Inbox names: fix: these inboxes have "+" in the name and never get their own mail: %s; delete each one and create it under another name`, strings.Join(found, ", "))}), nil
}

// registrationLine says whether agents can register with the connect code. It is always
// ok: registration is on by default, so it informs and never changes the exit code. It
// prints nothing to stderr when it cannot ask inbaid.
func registrationLine(ctx context.Context, cfg config.File, api doctorAPI) doctor.Line {
	notChecked := func(why string) doctor.Line {
		return doctor.Line{OK: true, Text: "Registration: not checked (" + why + ")"}
	}
	ctx, cancel := context.WithTimeout(ctx, doctorRegistrationTimeout)
	defer cancel()
	token, code, _ := lookupAPIToken(ctx, api.base, api.configPath, cfg, api.getenv)
	switch code {
	case 0:
	case 2:
		return notChecked("no operator token or client credentials")
	default:
		if err := checkSocket(ctx, api.base, api.configPath); err != nil {
			return notChecked(err.Error())
		}
		return notChecked("no token from inbaid at " + api.base)
	}
	var state apiConnectCode
	status, err := apiClient{base: api.base, configPath: api.configPath, token: token}.call(ctx, http.MethodGet, "/v1/connect-code", nil, &state)
	switch {
	case err == nil:
	case status == http.StatusUnauthorized:
		return notChecked("inbaid at " + api.base + " refused the token")
	case status != 0:
		return notChecked(fmt.Sprintf("inbaid at %s answered %d", api.base, status))
	default:
		return notChecked("inbaid does not answer at " + api.base)
	}
	if !state.Enabled {
		return doctor.Line{OK: true, Text: "Registration: off"}
	}
	count := fmt.Sprintf("%d of %d registered", state.Agents, state.AgentLimit.N())
	if state.AgentLimit.IsUnlimited() {
		count = fmt.Sprintf("%d registered, no limit", state.Agents)
	}
	return doctor.Line{OK: true, Text: "Registration: on. Anyone with the connect code can register an agent (" + count + "). Turn it off with: inbai connect-code off"}
}

// stalwartDownHint adds the next step when nothing answers at Stalwart's URL in
// Docker mode. A stopped container looks like that, and so does one that an
// interrupted inbai init left in recovery mode.
func stalwartDownHint(err error, cfg config.File) error {
	var dial *net.OpError
	if cfg.StackDir == "" || !errors.As(err, &dial) || dial.Op != "dial" {
		return err
	}
	return fmt.Errorf("%w\nStalwart does not answer at %s. See the stack's state with: docker compose -f \"%s\" ps -a\n"+
		"If Stalwart is stopped or inbai init was interrupted, run inbai init again with the same domain and flags", err, cfg.StalwartURL, filepath.Join(cfg.StackDir, "compose.yaml"))
}

func countOpen(lines []doctor.Line) int {
	n := 0
	for _, line := range lines {
		if !line.OK {
			n++
		}
	}
	return n
}

// doctorWait runs round until every line is ok or wait has passed. It prints the first list in
// full, then only the lines that were not in the previous round. With asJSON it prints
// nothing until the end. A round that fails is reported once and tried again.
func doctorWait(ctx context.Context, round func(context.Context) ([]doctor.Line, error), wait time.Duration, asJSON bool, stdout, stderr io.Writer) int {
	deadline := doctorNow().Add(wait)
	var (
		lines     []doctor.Line
		seen      = map[string]bool{}
		lastErr   string
		haveRun   bool
		announced bool
	)
	for first := true; ; first = false {
		timeout := doctorRoundTimeout
		if remaining := deadline.Sub(doctorNow()); !first && remaining < timeout {
			timeout = min(max(remaining, doctorLastRoundTimeout), doctorRoundTimeout)
		}
		rctx, cancel := context.WithTimeout(ctx, timeout)
		got, err := round(rctx)
		cancel()
		if err != nil {
			if ctx.Err() == nil && err.Error() != lastErr {
				writef(stderr, "doctor: %s\n", err)
			}
			lastErr = err.Error()
		} else {
			lastErr = ""
			haveRun = true
			lines = got
			next := map[string]bool{}
			for _, line := range got {
				if !asJSON && !seen[line.Text] {
					writef(stdout, "%s\n", line.Text)
				}
				next[line.Text] = true
			}
			seen = next
			if doctor.Healthy(lines) {
				if asJSON {
					printDoctor(stdout, true, lines)
				} else {
					writef(stdout, "All %d checks pass.\n", len(lines))
				}
				return 0
			}
		}
		if ctx.Err() != nil || !doctorNow().Before(deadline) {
			return doctorWaitEnd(ctx, haveRun, lines, lastErr, wait, asJSON, stdout, stderr)
		}
		if haveRun && !announced && !asJSON {
			announced = true
			writef(stdout, "%d checks still open. Waiting up to %s, checking every %s.\n", countOpen(lines), wait, doctorInterval)
		}
		pause := doctorInterval
		if remaining := deadline.Sub(doctorNow()); remaining < pause {
			pause = remaining
		}
		if doctorSleep(ctx, pause) != nil {
			return doctorWaitEnd(ctx, haveRun, lines, lastErr, wait, asJSON, stdout, stderr)
		}
	}
}

// doctorWaitEnd reports a wait that ended with checks still open, or with no round that ran.
func doctorWaitEnd(ctx context.Context, haveRun bool, lines []doctor.Line, lastErr string, wait time.Duration, asJSON bool, stdout, stderr io.Writer) int {
	if lastErr != "" && ctx.Err() == nil {
		// The last round failed, and it was reported only if it was a new error.
		writef(stderr, "doctor: last round failed: %s\n", lastErr)
	}
	if !haveRun {
		if ctx.Err() != nil {
			writef(stderr, "doctor: stopped before any check ran\n")
		}
		return 1
	}
	if asJSON {
		printDoctor(stdout, true, lines)
		return 1
	}
	why := fmt.Sprintf("Time ran out after %s", wait)
	if ctx.Err() != nil {
		why = "Stopped"
	}
	writef(stdout, "%s with %d checks still open:\n", why, countOpen(lines))
	for _, line := range lines {
		if !line.OK {
			writef(stdout, "%s\n", line.Text)
		}
	}
	return 1
}

func printDoctor(stdout io.Writer, asJSON bool, lines []doctor.Line) {
	if asJSON {
		checks := make([]map[string]any, len(lines))
		for i, line := range lines {
			checks[i] = map[string]any{"ok": line.OK, "text": line.Text}
			if line.Optional {
				checks[i]["optional"] = true
			}
		}
		emit(stdout, true, "", map[string]any{"healthy": doctor.Healthy(lines), "checks": checks})
	} else {
		for _, line := range lines {
			writef(stdout, "%s\n", line.Text)
		}
	}
}
