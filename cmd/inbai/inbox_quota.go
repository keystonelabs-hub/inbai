// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

func inboxQuotaGet(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("inbox quota get", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		writef(stderr, "usage: inbai inbox quota get [--config path] [--json] <inbox-id>\n")
		return 2
	}
	cfg, _, client, code := openAPI(configPath, stderr, getenv)
	if code != 0 {
		return code
	}
	inbox, code := quotaInboxID(cfg, fs.Arg(0), stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	q, err := client.storageQuota(ctx, inbox)
	if err != nil {
		writef(stderr, "inbox quota: %s\n", err)
		return 1
	}
	emit(stdout, *asJSON, formatStorageQuota(q), q)
	return 0
}

func inboxQuotaSet(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("inbox quota set", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		writef(stderr, "usage: inbai inbox quota set [--config path] [--json] <inbox-id> <limit-bytes|unlimited>\n")
		return 2
	}
	// 0 is passed on: the server refuses it and says why.
	limit, err := service.ParseLimit(fs.Arg(1))
	if err != nil {
		writef(stderr, "inbox quota: <limit-bytes> is a whole number of bytes, or unlimited for no cap\n")
		return 2
	}
	cfg, _, client, code := openAPI(configPath, stderr, getenv)
	if code != 0 {
		return code
	}
	inbox, code := quotaInboxID(cfg, fs.Arg(0), stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	q, err := client.setStorageQuota(ctx, inbox, limit)
	if err != nil {
		writef(stderr, "inbox quota: %s\n", err)
		return 1
	}
	emit(stdout, *asJSON, formatStorageQuota(q), q)
	return 0
}

// quotaInboxID turns the argument into the id the server takes. An address
// that is not in the config stops here: the server knows ids only, and would
// answer for it as if it were one. An argument without @ is sent as an id.
func quotaInboxID(cfg config.File, arg string, stderr io.Writer) (string, int) {
	address, id, ok := resolveInbox(cfg, arg)
	if ok {
		return id, 0
	}
	// Test the argument, not the address: resolveInbox adds the config domain to a bare name.
	if strings.Contains(arg, "@") {
		writef(stderr, "inbox quota: %s is not in the config. Use its inbox id from inbai inbox list.\n", address)
		return "", 1
	}
	return arg, 0
}

func formatStorageQuota(q apiStorageQuota) string {
	if q.LimitBytes.IsUnlimited() {
		return fmt.Sprintf("Storage quota: unlimited (%d bytes used)\n", q.UsedBytes)
	}
	return fmt.Sprintf("Storage quota: %d / %d bytes\n", q.UsedBytes, q.LimitBytes.N())
}
