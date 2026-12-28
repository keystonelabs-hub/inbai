// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/api"
	"github.com/keystonelabs-hub/inbai/internal/auth"
	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/imap"
	"github.com/keystonelabs-hub/inbai/internal/service"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

func serveIMAP(addr string, passed net.Listener, stdout, stderr io.Writer, getenv func(string) string) int {
	domain := getenv("INBAI_DOMAIN")
	if domain == "" {
		writef(stderr, "INBAI_DOMAIN is required\n")
		return 2
	}
	issuer, err := issuerURL("", getenv, addr)
	if err != nil {
		writef(stderr, "%s\n", err)
		return 2
	}
	retentionDays, err := imapRetentionDays(getenv)
	if err != nil {
		writef(stderr, "retention: %s\n", err)
		return 2
	}
	backend, err := imap.Open(imapConfig(getenv, stderr))
	if err != nil {
		writef(stderr, "imap: %s\n", strings.TrimPrefix(err.Error(), "imap: "))
		var setting *imap.SettingError
		if os.IsNotExist(err) || errors.As(err, &setting) || strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "empty") {
			return 2
		}
		return 1
	}
	if err := config.CheckSigningKey([]byte(getenv("INBAI_SIGNING_KEY"))); err != nil {
		writef(stderr, "%s\n", err)
		return 2
	}
	imapMode, smtpMode := backend.Security()
	writef(stdout, "imap %s uses %s, smtp %s uses %s\n", getenv("INBAI_IMAP_ADDRESS"), imapMode, getenv("INBAI_SMTP_ADDRESS"), smtpMode)
	var log *store.Postgres
	if dsn := getenv("INBAI_DATABASE_URL"); dsn != "" {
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
	// The IMAP backend creates no inboxes, so registration stays off: POST /v1/register is 503.
	svc := service.New(backend)
	svc.SetPrimaryDomain(domain)
	if err := applySendLimits(svc, getenv); err != nil {
		writef(stderr, "send limits: %s\n", err)
		return 2
	}
	directory := auth.NewDirectory(signingKey, issuer)
	svc.SetSuspensions(directory)
	if log != nil {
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
		// A minute, not the 10 seconds above: this writes one row per account.
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		err = watchAccounts(ctx, log, feed, backend, stderr)
		cancel()
		if err != nil {
			writef(stderr, "database: event cursors: %s\n", err)
			return 1
		}
		go feed.RunWebhooks(context.Background(), nil)
		go newWorker(log, svc, feed, backend, retentionDays, log, keep, stderr).Run(context.Background())
	} else {
		go retainLoop(svc, retentionDays, stderr)
	}
	handler := (&api.Server{
		Service:       svc,
		Directory:     directory,
		Token:         getenv("INBAI_OPERATOR_TOKEN"),
		Issuer:        issuer,
		Domain:        domain,
		IngestSecret:  getenv("INBAI_INGEST_SECRET"),
		RetentionDays: retentionDays,
		Log:           stderr,
	}).Handler()
	writef(stdout, "listening on %s\n", addr)
	public, _ := publicURLSetting("", getenv)
	for _, line := range listenWarnings(addr, public) {
		writef(stderr, "%s\n", line)
	}
	if err := listenAndServe(newHTTPServer(addr, handler), passed); err != nil {
		writef(stderr, "serve: %s\n", err)
		return 1
	}
	return 0
}

// watchAccounts gives every account in the account file a cursor row, because the
// sweep asks for changes only in inboxes that have one. IMAP mode creates no
// inboxes, so nothing else makes the row. It does not connect to the mail server:
// the first sweep stores the cursor.
//
// It also drops the cursor of an account that is no longer in the file, which
// would otherwise fail every sweep. Only a cursor IMAP mode wrote is dropped. The
// database may also hold the inboxes of Stalwart mode, and their rows are made
// only when an inbox is created, so without them switching back would stop their
// events for good.
//
// For the same reason an account whose id is already the id of a Stalwart inbox is
// left alone: its row keeps its address, and the account gets no events.
func watchAccounts(ctx context.Context, log store.Log, feed *events.Feed, backend *imap.Backend, stderr io.Writer) error {
	inFile := map[string]bool{}
	page := mailbackend.Page{Limit: mailbackend.MaxLimit}
	for {
		accounts, next, err := backend.ListInboxes(ctx, page)
		if err != nil {
			return err
		}
		for _, account := range accounts {
			inFile[account.ID] = true
			state, read, err := log.State(ctx, account.ID)
			if err != nil {
				return err
			}
			if read && !isIMAPCursor(state) {
				writef(stderr, "imap: account %q gets no events: this database already has a Stalwart inbox with that id. Use another id in the account file, or another database.\n", account.ID)
				continue
			}
			// The only error is a login that is not an email address. That account
			// has no address to bind. Remember trims and lowercases the address.
			address := ""
			if addresses, err := backend.SenderAddresses(ctx, account.ID); err == nil {
				address = addresses[0]
			}
			if err := feed.Remember(ctx, account.ID, address); err != nil {
				return err
			}
		}
		if next == "" {
			break
		}
		page.After = next
	}
	inboxes, err := log.Inboxes(ctx)
	if err != nil {
		return err
	}
	for _, inbox := range inboxes {
		if inFile[inbox] {
			continue
		}
		state, _, err := log.State(ctx, inbox)
		if err != nil {
			return err
		}
		if !isIMAPCursor(state) {
			continue
		}
		if err := feed.Forget(ctx, inbox); err != nil {
			return err
		}
	}
	return nil
}

// isIMAPCursor reports whether a stored state is uidvalidity:uidnext, which the
// IMAP backend writes. A JMAP state from Stalwart has no colon. An empty state,
// of an inbox that was never read, does not tell which mode made the row.
func isIMAPCursor(state string) bool {
	validity, next, ok := strings.Cut(state, ":")
	if !ok {
		return false
	}
	_, validityErr := strconv.ParseUint(validity, 10, 64)
	_, nextErr := strconv.ParseUint(next, 10, 64)
	return validityErr == nil && nextErr == nil
}

// imapConfig reads the IMAP backend settings. INBAI_IMAP_TLS=1 is the old
// single switch for implicit TLS on both connections. It still means that,
// for each protocol whose own setting is empty, and it is reported as
// deprecated.
func imapConfig(getenv func(string) string, stderr io.Writer) imap.Config {
	cfg := imap.Config{
		IMAP:           getenv("INBAI_IMAP_ADDRESS"),
		SMTP:           getenv("INBAI_SMTP_ADDRESS"),
		IMAPSecurity:   getenv("INBAI_IMAP_SECURITY"),
		SMTPSecurity:   getenv("INBAI_SMTP_SECURITY"),
		AllowPlaintext: getenv("INBAI_ALLOW_PLAINTEXT_AUTH") == "1",
		InsecureTLS:    getenv("INBAI_IMAP_TLS_INSECURE") == "1",
		Accounts:       getenv("INBAI_IMAP_ACCOUNTS"),
		AuthservID:     getenv("INBAI_AUTHSERV_ID"),
		Domain:         getenv("INBAI_DOMAIN"),
	}
	if getenv("INBAI_IMAP_TLS") == "1" {
		writef(stderr, "INBAI_IMAP_TLS=1 is deprecated. It means INBAI_IMAP_SECURITY=tls and INBAI_SMTP_SECURITY=tls where those are unset. Implicit TLS fails on a STARTTLS port such as 587. Set INBAI_IMAP_SECURITY and INBAI_SMTP_SECURITY instead.\n")
		if cfg.IMAPSecurity == "" {
			cfg.IMAPSecurity = string(imap.SecurityTLS)
		}
		if cfg.SMTPSecurity == "" {
			cfg.SMTPSecurity = string(imap.SecurityTLS)
		}
	}
	if cfg.InsecureTLS {
		writef(stderr, "INBAI_IMAP_TLS_INSECURE=1: IMAP and SMTP server certificates are not verified.\n")
	}
	if getenv("INBAI_TLS_INSECURE") != "" {
		writef(stderr, "INBAI_TLS_INSECURE applies to Stalwart mode only and is ignored with INBAI_MAIL=imap. Use INBAI_IMAP_TLS_INSECURE=1 to skip IMAP and SMTP certificate checks.\n")
	}
	return cfg
}

// imapRetentionDays is the server retention period in IMAP mode. The mailboxes
// already exist and hold mail inbAI did not create, so the fallback is zero
// (keep mail). INBAI_RETENTION_DAYS opts in. A period stored with
// inbai retention --days still overrides it.
func imapRetentionDays(getenv func(string) string) (int, error) {
	return parseDays(getenv, "INBAI_RETENTION_DAYS", 0)
}
