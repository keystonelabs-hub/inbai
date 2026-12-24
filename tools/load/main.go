// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

// Command load measures one run against a running inbaid and prints the result.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/load"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

func run(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("load", flag.ContinueOnError)
	fs.SetOutput(stderr)
	urlFlag := fs.String("url", "http://127.0.0.1:8787", "inbaid base URL")
	prefixFlag := fs.String("prefix", "load", "local-part prefix")
	inboxesFlag := fs.Int("inboxes", 10, "addresses to provision")
	messagesFlag := fs.Int("messages", 1, "messages to send to each address")
	concurrencyFlag := fs.Int("concurrency", 4, "calls in flight")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	// The token has no flag, as in inbai: the help prints the defaults of the
	// flags, and other users of the computer can see the arguments of a command.
	token := getenv("INBAI_OPERATOR_TOKEN")
	if token == "" {
		writef(stderr, "INBAI_OPERATOR_TOKEN is required\n")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	report, err := load.Run(ctx, load.Options{
		BaseURL: *urlFlag, Token: token, Prefix: *prefixFlag,
		Inboxes: *inboxesFlag, Messages: *messagesFlag, Concurrency: *concurrencyFlag,
		Client: &http.Client{Timeout: 30 * time.Second},
	})
	if err != nil {
		writef(stderr, "%s\n", err)
		return 1
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		writef(stderr, "%s\n", err)
		return 1
	}
	if report.Errors > 0 {
		return 1
	}
	return 0
}

func writef(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}
