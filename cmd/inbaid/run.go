// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/api"
	"github.com/keystonelabs-hub/inbai/internal/auth"
	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/stalwart"
	"github.com/keystonelabs-hub/inbai/internal/service"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// run dispatches args through the command table in commands.go.
func run(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	return program.Main(args, stdout, stderr, getenv)
}

func serve(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file (default $INBAI_CONFIG, else inbai/config.json in the user config directory)")
	addr := fs.String("addr", "127.0.0.1:8787", "listen address")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	passed, err := passedListener(getenv)
	if err == nil {
		*addr, err = listenAddr(fs, *addr, passed)
	}
	if err != nil {
		writef(stderr, "%s\n", err)
		return 2
	}
	imapMode := getenv != nil && getenv("INBAI_MAIL") == "imap"
	path, err := configPathOf(*configPath, getenv)
	fromEnv := *configPath == "" && getenv != nil && getenv(configEnv) != ""
	if err == nil {
		if fromEnv && !imapMode {
			writef(stderr, "Using the config file in %s: %s\n", configEnv, path)
		}
		// Before the config is read, because a restore can replace it.
		ready, err := waitForLock(path, passed != nil, stderr)
		if err != nil {
			writef(stderr, "%s\n", err)
			return 1
		}
		if !ready {
			return 0
		}
	} else if !imapMode || passed != nil { // IMAP mode reads no config file.
		writef(stderr, "config: %s\n", err)
		return 1
	}
	if imapMode {
		token := strings.TrimSpace(getenv("INBAI_OPERATOR_TOKEN"))
		if token == "" {
			writef(stderr, "INBAI_OPERATOR_TOKEN is required\n")
			return 2
		}
		if err := config.CheckOperatorToken(token); err != nil {
			writef(stderr, "%s\n", err)
			return 2
		}
		return serveIMAP(*addr, passed, stdout, stderr, getenv)
	}
	explicit := *configPath != ""
	cfg, cfgErr := readConfig(path)
	token := resolveToken(cfg, getenv)
	if token == "" {
		if errors.Is(cfgErr, os.ErrNotExist) {
			writef(stderr, "%s, or set INBAI_OPERATOR_TOKEN\n", missingConfigMessage(path, explicit, fromEnv))
			return 2
		}
		writef(stderr, "INBAI_OPERATOR_TOKEN is required\n")
		return 2
	}
	if err := config.CheckOperatorToken(token); err != nil {
		writef(stderr, "%s\n", err)
		return 2
	}
	if err := config.CheckSigningKey([]byte(getenv("INBAI_SIGNING_KEY"))); err != nil {
		writef(stderr, "%s\n", err)
		return 2
	}
	if errors.Is(cfgErr, os.ErrNotExist) {
		writef(stderr, "%s\n", missingConfigMessage(path, explicit, fromEnv))
		return 1
	}
	if cfgErr != nil {
		writef(stderr, "read config: %s\n", cfgErr)
		return 1
	}
	if cfg.APIKey == "" || cfg.StalwartURL == "" || cfg.Domain == "" || cfg.InboxRoleID == "" {
		writef(stderr, "config is missing a service API key. Run inbai init first.\n")
		return 2
	}
	issuer, err := issuerURL(cfg.PublicURL, getenv, *addr)
	if err != nil {
		writef(stderr, "%s\n", err)
		return 2
	}
	cfg, insecure := serverMail(cfg, getenv)
	client := &stalwart.Client{BaseURL: cfg.StalwartURL, APIKey: cfg.APIKey}
	if insecure {
		client.HTTP = insecureHTTP()
	}
	if cfg.DomainID == "" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		cfg.DomainID, err = stalwart.LookupDomainID(ctx, client, cfg.Domain)
		cancel()
		if err != nil {
			writef(stderr, "domain: %s\n", err)
			return 1
		}
	}
	var log *store.Postgres
	if dsn := resolveDatabaseURL(cfg, getenv); dsn != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		log, err = store.Open(ctx, dsn)
		cancel()
		if err != nil {
			writef(stderr, "database: %s\n", err)
			return 1
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	signingKey, ephemeral, err := resolveSigningKey(ctx, log, []byte(getenv("INBAI_SIGNING_KEY")))
	cancel()
	if err != nil {
		writef(stderr, "signing key: %s\n", err)
		return 1
	}
	if ephemeral {
		writef(stderr, "%s\n", ephemeralKeyNotice)
	}
	mail := stalwart.Mail{
		Client:     client,
		AuthservID: strings.TrimSpace(cfg.Hostname),
		DomainID:   cfg.DomainID,
		RoleID:     cfg.InboxRoleID,
	}
	svc := service.New(mail)
	// The worker reads the primary domain, so it is set before the worker starts.
	svc.SetPrimaryDomain(cfg.Domain)
	// Stalwart creates inboxes, so agents may register here. It still needs the database.
	svc.SetRegistration(true)
	reserveAccounts(svc, cfg)
	if err := applySendLimits(svc, getenv); err != nil {
		writef(stderr, "send limits: %s\n", err)
		return 2
	}
	directory := auth.NewDirectory(signingKey, issuer)
	svc.SetSuspensions(directory)
	var clients *auth.Clients
	if log != nil {
		clients, err = newClients(log, getenv)
		if err != nil {
			writef(stderr, "sign-in: %s\n", err)
			return 2
		}
		svc.SetDB(log)
		directory.SetDB(log)
		feed := events.New(log)
		svc.SetFeed(feed)
		if err := applyWebhookPolicy(feed, getenv); err != nil {
			writef(stderr, "webhooks: %s\n", err)
			return 2
		}
		keep, err := pruneRetention(getenv)
		if err != nil {
			writef(stderr, "retention: %s\n", err)
			return 2
		}
		go feed.RunWebhooks(context.Background(), nil)
		go newWorker(log, svc, feed, mail, cfg.RetentionDays, log, keep, stderr).Run(context.Background())
	} else {
		go retainLoop(svc, cfg.RetentionDays, stderr)
	}
	handler := (&api.Server{
		Service:       svc,
		Directory:     directory,
		Clients:       clients,
		Token:         token,
		Issuer:        issuer,
		Domain:        cfg.Domain,
		IngestSecret:  getenv("INBAI_INGEST_SECRET"),
		RetentionDays: cfg.RetentionDays,
		Log:           stderr,
	}).Handler()
	writef(stdout, "listening on %s\n", *addr)
	public, _ := publicURLSetting(cfg.PublicURL, getenv)
	for _, line := range listenWarnings(*addr, public) {
		writef(stderr, "%s\n", line)
	}
	if err := listenAndServe(newHTTPServer(*addr, handler), passed); err != nil {
		writef(stderr, "serve: %s\n", err)
		return 1
	}
	return 0
}

// newHTTPServer is the listener for both mail modes.
//
// ReadTimeout bounds reading a whole request, body included, so a client cannot
// hold a connection by sending slowly. It does not cancel the context of a
// request whose handler is already running. Two minutes lets a 16 MiB JSON
// upload arrive at about 1 Mbit/s, and is well over the longest wait, 25 seconds
// on GET /v1/events or an MCP wait.
//
// WriteTimeout runs from the end of the request headers to the end of the
// response. It is longer than ReadTimeout so a 25 MB attachment download to a
// slow client still finishes, and a client that stops reading is let go.
//
// IdleTimeout closes a keep-alive connection that sends no next request.
func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       time.Minute,
	}
}

// reserveAccounts tells the service which Stalwart accounts inbai init made
// for itself: by the names Bootstrap gives them, and by the ids init wrote to
// the config. They are not inboxes, so they are not listed, created, or deleted.
func reserveAccounts(svc *service.Service, cfg config.File) {
	svc.ReserveAccounts(
		[]string{stalwart.OperatorAccountName, stalwart.ServiceAccountName},
		[]string{cfg.OperatorAccountID, cfg.ServiceAccountID},
	)
}

func retainLoop(svc *service.Service, days int, stderr io.Writer) {
	sweep := func() {
		ctx, cancel := context.WithTimeout(context.Background(), sweepLimit)
		defer cancel()
		if _, err := svc.Sweep(ctx, service.Caller{Operator: true}, days); err != nil {
			writef(stderr, "retention: %s\n", err)
		}
		svc.PruneMemory(time.Now())
	}
	sweep()
	ticker := time.NewTicker(time.Hour)
	for range ticker.C {
		sweep()
	}
}

func resolveToken(cfg config.File, getenv func(string) string) string {
	if getenv != nil {
		if token := strings.TrimSpace(getenv("INBAI_OPERATOR_TOKEN")); token != "" {
			return token
		}
	}
	return strings.TrimSpace(cfg.OperatorToken)
}

func resolveDatabaseURL(cfg config.File, getenv func(string) string) string {
	if getenv != nil {
		if dsn := strings.TrimSpace(getenv("INBAI_DATABASE_URL")); dsn != "" {
			return dsn
		}
	}
	return strings.TrimSpace(cfg.DatabaseURL)
}

func serverMail(cfg config.File, getenv func(string) string) (config.File, bool) {
	if getenv != nil {
		if raw := strings.TrimSpace(getenv("INBAI_STALWART_URL")); raw != "" {
			cfg.StalwartURL = raw
		}
		if getenv("INBAI_TLS_INSECURE") == "1" {
			return cfg, true
		}
	}
	if strings.HasPrefix(cfg.StalwartURL, "http://") || loopback(cfg.StalwartURL) {
		return cfg, true
	}
	return cfg, false
}

// configEnv names the config file when --config is not given.
const configEnv = "INBAI_CONFIG"

// configPathOf is the config file serve reads: --config, else the file
// INBAI_CONFIG names, else the one in the user config directory.
func configPathOf(explicit string, getenv func(string) string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if getenv != nil && getenv(configEnv) != "" {
		return getenv(configEnv), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "inbai", "config.json"), nil
}

// missingConfigMessage says the config file is not there and names the path
// that was looked for. A path from --config or INBAI_CONFIG is one the operator
// typed, so the message points at where it came from as well.
func missingConfigMessage(path string, explicit, fromEnv bool) string {
	if explicit {
		return "config file " + path + " does not exist: check --config, or run inbai init to write it"
	}
	if fromEnv {
		return "config file " + path + " does not exist: check " + configEnv + ", or run inbai init to write it"
	}
	return "config file not found at " + path + ": run inbai init to write it"
}

func readConfig(path string) (config.File, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return config.File{}, err
	}
	var cfg config.File
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return config.File{}, err
	}
	return cfg, nil
}

func loopback(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := parsed.Hostname()
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func insecureHTTP() *http.Client {
	return &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // Stalwart's first certificate is self-signed.
	}}
}

func randomKey() ([]byte, error) {
	buf := make([]byte, 32)
	_, err := rand.Read(buf)
	return buf, err
}

func writef(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}
