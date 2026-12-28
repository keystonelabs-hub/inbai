// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/api"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/imap"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// The address inbox list shows for an IMAP account in another domain than the
// server's is the one send and reply take.
func TestIMAPSendAndReplyWithTheListedAddress(t *testing.T) {
	senders := make(chan string, 2)
	imapAddr := serveLines(t, "* OK ready", func(line string, _ *bufio.Reader, say func(string)) {
		tag, cmd, _ := strings.Cut(line, " ")
		if strings.HasPrefix(cmd, "UID FETCH") {
			header := "From: bob@example.net\r\nSubject: Hello\r\n\r\n"
			say(fmt.Sprintf("* 1 FETCH (UID 8 BODY[] {%d}\r\n%s)", len(header), header))
		}
		if strings.HasPrefix(cmd, "SELECT") {
			say("* OK [UIDVALIDITY 1] UIDs valid")
		}
		say(tag + " OK")
	})
	smtpAddr := serveLines(t, "220 ready", func(line string, read *bufio.Reader, say func(string)) {
		switch {
		case strings.HasPrefix(line, "EHLO"):
			say("250-localhost\r\n250 AUTH PLAIN")
		case strings.HasPrefix(line, "AUTH"):
			say("235 ok")
		case strings.HasPrefix(line, "MAIL FROM:"):
			sender, _, _ := strings.Cut(strings.TrimPrefix(line, "MAIL FROM:<"), ">")
			senders <- sender
			say("250 ok")
		case line == "DATA":
			say("354 go")
			for {
				part, err := read.ReadString('\n')
				if err != nil || part == ".\r\n" {
					break
				}
			}
			say("250 ok")
		default:
			say("250 ok")
		}
	})
	accounts := filepath.Join(t.TempDir(), "accounts.json")
	if err := os.WriteFile(accounts, []byte(`{"ada":{"user":"ada@home.example","password":"secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	backend, err := imap.Open(imap.Config{
		IMAP: imapAddr, SMTP: smtpAddr, IMAPSecurity: "none", SMTPSecurity: "none",
		Accounts: accounts, Domain: "work.example",
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer((&api.Server{Service: service.New(backend), Token: "operator-token", Domain: "work.example"}).Handler())
	t.Cleanup(srv.Close)
	path := writeShortNameConfig(t, srv.URL, "work.example")

	code, listed, stderr := runInbox(path, "inbox list")
	if code != 0 || !strings.Contains(listed, "ada@home.example") {
		t.Fatalf("inbox list: exit %d stdout %q stderr %q", code, listed, stderr)
	}
	for command, args := range map[string][]string{
		"message send":  {"--from", "ada@home.example", "--to", "bob@example.net", "--subject", "hello"},
		"message reply": {"--to", "bob@example.net", "ada@home.example", "1.8"},
	} {
		if code, _, stderr := runInbox(path, command, args...); code != 0 {
			t.Fatalf("%s: exit %d stderr %q", command, code, stderr)
		}
		if got := <-senders; got != "ada@home.example" {
			t.Fatalf("%s: sent as %q", command, got)
		}
	}
}

// serveLines is a mail server on loopback. It greets, and hands each line to answer.
func serveLines(t *testing.T, greeting string, answer func(line string, read *bufio.Reader, say func(string))) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				read := bufio.NewReader(conn)
				say := func(text string) { _, _ = io.WriteString(conn, text+"\r\n") }
				say(greeting)
				for {
					line, err := read.ReadString('\n')
					if err != nil {
						return
					}
					answer(strings.TrimRight(line, "\r\n"), read, say)
				}
			}()
		}
	}()
	return ln.Addr().String()
}
