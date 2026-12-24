// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// loginServer greets, then answers each command with reply. A reply of ""
// hangs up without answering.
func loginServer(t *testing.T, reply func(tag, cmd string) string) *Backend {
	t.Helper()
	addr := listen(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		read := bufio.NewReader(conn)
		say(conn, "* OK ready\r\n")
		for {
			line, err := read.ReadString('\n')
			if err != nil {
				return
			}
			tag, cmd, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
			out := reply(tag, cmd)
			if out == "" {
				return
			}
			say(conn, "%s", out)
		}
	})
	return &Backend{imap: addr, accounts: map[string]Login{"alice": {User: "alice@example.com", Password: "hunter2-secret"}}}
}

func checkLoginError(t *testing.T, err error, want ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Fatalf("error %q lacks %q", err, w)
		}
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("error has the password: %q", err)
	}
	var refused *mailbackend.RefusedError
	if errors.As(err, &refused) {
		t.Fatalf("login failure must stay hidden from the caller: %v", err)
	}
}

func TestServerClosingDuringLoginNamesTheStepAndAccount(t *testing.T) {
	backend := loginServer(t, func(_, _ string) string { return "" })
	_, err := backend.MailState(context.Background(), "alice")
	checkLoginError(t, err, "closed the connection during LOGIN", `account "alice"`, "log in over IMAP")
}

func TestTaggedNoToLoginNamesTheAccountAndServerText(t *testing.T) {
	backend := loginServer(t, func(tag, _ string) string {
		return tag + " NO [AUTHENTICATIONFAILED] mailbox disabled by admin\r\n"
	})
	_, err := backend.MailState(context.Background(), "alice")
	checkLoginError(t, err, "LOGIN", `account "alice"`, "mailbox disabled by admin")
	if !errors.Is(err, mailbackend.ErrLoginRefused) {
		t.Fatalf("a NO to LOGIN is not ErrLoginRefused: %v", err)
	}
}

// The words of the server do not count, only its code.
func TestANoToLoginIsARefusedLoginWithoutATemporaryCode(t *testing.T) {
	for _, text := range []string{"", " [AUTHENTICATIONFAILED] no", " [EXPIRED] change it", " service [UNAVAILABLE] now", " UNAVAILABLE"} {
		_, err := loginServer(t, func(tag, _ string) string { return tag + " NO" + text + "\r\n" }).MailState(context.Background(), "alice")
		if !errors.Is(err, mailbackend.ErrLoginRefused) {
			t.Errorf("NO%s is not ErrLoginRefused: %v", text, err)
		}
	}
}

func TestOnlyANoToLoginIsARefusedLogin(t *testing.T) {
	for name, reply := range map[string]func(tag, cmd string) string{
		"BAD to LOGIN": func(tag, _ string) string { return tag + " BAD syntax\r\n" },
		"hangs up":     func(_, _ string) string { return "" },
		"unavailable":  func(tag, _ string) string { return tag + " NO [UNAVAILABLE] Temporary failure\r\n" },
		"in use":       func(tag, _ string) string { return tag + " no [inuse] try later\r\n" },
		"limit":        func(tag, _ string) string { return tag + " NO [LIMIT] too many connections\r\n" },
		"server bug":   func(tag, _ string) string { return tag + " NO [SERVERBUG] internal error\r\n" },
		"NO to STATUS": func(tag, cmd string) string {
			if strings.HasPrefix(cmd, "LOGIN") {
				return tag + " OK\r\n"
			}
			return tag + " NO try later\r\n"
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loginServer(t, reply).MailState(context.Background(), "alice")
			if err == nil || errors.Is(err, mailbackend.ErrLoginRefused) {
				t.Fatalf("err %v", err)
			}
		})
	}
	refuses := loginServer(t, func(tag, _ string) string { return tag + " NO\r\n" })
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := refuses.MailState(cancelled, "alice"); !errors.Is(err, context.Canceled) || errors.Is(err, mailbackend.ErrLoginRefused) {
		t.Fatalf("cancelled call: %v", err)
	}
	unreachable := &Backend{imap: "127.0.0.1:1", accounts: map[string]Login{"alice": {User: "alice@example.com", Password: "x"}}}
	if _, err := unreachable.MailState(context.Background(), "alice"); err == nil || errors.Is(err, mailbackend.ErrLoginRefused) {
		t.Fatalf("unreachable server: %v", err)
	}
}

func TestServerClosingAfterLoginNamesTheStep(t *testing.T) {
	backend := loginServer(t, func(tag, cmd string) string {
		if strings.HasPrefix(cmd, "LOGIN") {
			return tag + " OK\r\n"
		}
		return ""
	})
	_, err := backend.MailState(context.Background(), "alice")
	if err == nil || !strings.Contains(err.Error(), "closed the connection during STATUS") {
		t.Fatalf("error %v", err)
	}
}
