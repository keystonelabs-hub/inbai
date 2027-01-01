// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend/stalwart"
)

const (
	operatorPasswordEnv = "INBAI_OPERATOR_PASSWORD"
	relayPasswordEnv    = "INBAI_RELAY_PASSWORD"
)

func domainRelay(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("domain relay", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		writef(stderr, "usage: inbai domain relay --host name --user name [--port n] [--config path] [--json]\n")
		writef(stderr, "usage: inbai domain relay --off [--config path] [--json]\n")
		fs.PrintDefaults()
	}
	host := fs.String("host", "", "SMTP relay host name")
	port := fs.Int("port", 587, "SMTP relay port")
	user := fs.String("user", "", "SMTP relay user name")
	off := fs.Bool("off", false, "deliver other domains by MX instead of a relay")
	implicitTLS := fs.Bool("implicit-tls", false, "use TLS from the first byte, as on port 465")
	allowInvalid := fs.Bool("allow-invalid-certs", false, "accept a relay certificate that does not validate")
	allowUnencrypted := fs.Bool("allow-unencrypted", false, "send mail and password unencrypted when the relay offers no STARTTLS")
	configPath := fs.String("config", "", "config file written by inbai init")
	tlsInsecure := fs.Bool("tls-insecure", false, "skip TLS verification for a server that is not on localhost")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(fs.Args()) != 0 {
		writef(stderr, "usage: inbai domain relay --host name --user name [--port n] [--config path] [--json]\n")
		return 2
	}
	if *off && (*host != "" || *user != "") {
		writef(stderr, "domain relay --off does not take --host or --user\n")
		return 2
	}
	if !*off && (*host == "" || *user == "") {
		writef(stderr, "usage: inbai domain relay --host name --user name [--port n] [--config path] [--json]\n")
		return 2
	}
	if *off && *allowUnencrypted {
		writef(stderr, "domain relay --off does not take --allow-unencrypted\n")
		return 2
	}
	if *implicitTLS && *allowUnencrypted {
		writef(stderr, "domain relay takes --implicit-tls or --allow-unencrypted, not both: with --implicit-tls the connection is always encrypted\n")
		return 2
	}
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	path, err := configFilePath(*configPath, stderr, getenv)
	if err != nil {
		writef(stderr, "config directory: %s\n", err)
		return 1
	}
	cfg, err := readStoredConfig(path)
	if err != nil {
		writef(stderr, "read config: %s\n", err)
		return 1
	}
	// The environment wins. Docker-mode init stores the operator password in
	// the config file. External-mode init used the recovery password.
	password := getenv(operatorPasswordEnv)
	if password == "" {
		password = cfg.OperatorPassword
	}
	if password == "" {
		password = getenv(recoveryPasswordEnv)
	}
	if password == "" {
		writef(stderr, "domain relay needs %s\n", operatorPasswordEnv)
		return 2
	}
	relayPassword := ""
	if !*off {
		relayPassword = getenv(relayPasswordEnv)
		if relayPassword == "" {
			writef(stderr, "domain relay needs %s\n", relayPasswordEnv)
			return 2
		}
	}
	if cfg.Domain == "" || cfg.StalwartURL == "" {
		writef(stderr, "run inbai init before domain relay\n")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client := &stalwart.Client{
		BaseURL:  cfg.StalwartURL,
		User:     "operator@" + cfg.Domain,
		Password: password,
		HTTP:     stalwart.HTTPClient(cfg.StalwartURL, cfg.StalwartCertSha256, *tlsInsecure),
	}
	var notices []string
	notice := func(text string) { notices = append(notices, text) }
	fail := func(err error) int {
		for _, text := range notices {
			writef(stderr, "%s\n", text)
		}
		writef(stderr, "domain relay: %s\n", err)
		return 1
	}
	done := func(text string, result map[string]any) int {
		if len(notices) > 0 {
			result["notices"] = notices
			text += strings.Join(notices, "\n") + "\n"
		}
		emit(stdout, *asJSON, text, result)
		return 0
	}
	if *off {
		if err := stalwart.DirectDelivery(ctx, client, notice); err != nil {
			return fail(err)
		}
		return done("Outbound mail for other domains uses their MX records.\n", map[string]any{"mode": "direct"})
	}
	if err := stalwart.SetRelay(ctx, client, stalwart.Relay{
		Host:              *host,
		Port:              *port,
		User:              *user,
		Password:          relayPassword,
		ImplicitTLS:       *implicitTLS,
		AllowInvalidCerts: *allowInvalid,
		AllowUnencrypted:  *allowUnencrypted,
	}, notice); err != nil {
		return fail(err)
	}
	return done(fmt.Sprintf("Outbound mail for other domains uses %s:%d as %s.\n%s\nLocal domains stay on this server.\n", *host, *port, *user, relayEncryption(*allowUnencrypted, *allowInvalid)), map[string]any{
		"mode":              "relay",
		"host":              *host,
		"port":              *port,
		"user":              *user,
		"requireEncryption": !*allowUnencrypted,
		"verifyCertificate": !*allowInvalid,
	})
}

// relayEncryption says what the connection to the relay must have.
func relayEncryption(allowUnencrypted, allowInvalid bool) string {
	switch {
	case allowUnencrypted && allowInvalid:
		return "The connection to the relay is encrypted only when the relay offers it, and any certificate is accepted."
	case allowUnencrypted:
		return "The connection to the relay is encrypted only when the relay offers it. It must then have a valid certificate."
	case allowInvalid:
		return "The connection to the relay must be encrypted, and any certificate is accepted."
	}
	return "The connection to the relay must be encrypted, with a valid certificate."
}
