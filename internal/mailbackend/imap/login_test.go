// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// loginServer greets, then answers each command with reply. A reply of ""
// hangs up without answering.
func loginServer(t *testing.T, reply func(tag, cmd string) string) *Backend {
	t.Helper()
	addr := listen(t, func(conn net.Conn) { serveReplies(conn, reply) })
	return &Backend{imap: addr, accounts: map[string]Login{"alice": {User: "alice@example.com", Password: "hunter2-secret"}}}
}

func serveReplies(conn net.Conn, reply func(tag, cmd string) string) {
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
	for _, text := range []string{"", " [AUTHENTICATIONFAILED] no", " [EXPIRED] change it", " [LIMIT] too many logins", " service [UNAVAILABLE] now", " UNAVAILABLE"} {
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

func TestARefusedLoginIsRememberedForAShortTime(t *testing.T) {
	var logins atomic.Int32
	backend := loginServer(t, func(tag, cmd string) string {
		if strings.HasPrefix(cmd, "LOGIN") {
			logins.Add(1)
			if strings.Contains(cmd, "bob@example.com") || strings.Contains(cmd, "corrected") {
				return tag + " OK\r\n"
			}
			return tag + " NO [AUTHENTICATIONFAILED] no\r\n"
		}
		return "* STATUS INBOX (UIDVALIDITY 3 UIDNEXT 9)\r\n" + tag + " OK\r\n"
	})
	backend.accounts["bob"] = Login{User: "bob@example.com", Password: "secret"}
	ctx := context.Background()
	check := func(what string, refused bool, want int32) {
		t.Helper()
		_, err := backend.MailState(ctx, "alice")
		if errors.Is(err, mailbackend.ErrLoginRefused) != refused || logins.Load() != want {
			t.Fatalf("%s: err %v after %d logins, want %d", what, err, logins.Load(), want)
		}
		if err != nil {
			checkLoginError(t, err, `account "alice"`)
		}
	}
	check("first read", true, 1)
	check("second read", true, 1)
	if _, _, err := backend.List(ctx, "alice", mailbackend.Page{}); !errors.Is(err, mailbackend.ErrLoginRefused) || logins.Load() != 1 {
		t.Fatalf("list: err %v after %d logins", err, logins.Load())
	}
	if _, err := backend.MailState(ctx, "bob"); err != nil || logins.Load() != 2 {
		t.Fatalf("another account: err %v after %d logins", err, logins.Load())
	}

	last := backend.refused["alice"]
	if wait := time.Until(last.until); wait <= 0 || wait > refusedWait {
		t.Fatalf("remembered for %s", wait)
	}
	last.until = time.Now().Add(-refusedWait) // nothing was sent, so reads wait twice as long
	backend.refused["alice"] = last
	check("after the wait", true, 3)

	backend.accounts["alice"] = Login{User: "alice@example.com", Password: "corrected"}
	check("with a corrected password", false, 4)
	check("again", false, 5)
}

// A mail server counts the refused logins of all accounts together. A common rule is a ban
// at 5 in 10 minutes, or at 100 in a day. Every second try here is a send.
func TestRefusedLoginsStayBelowACommonBan(t *testing.T) {
	for _, tc := range []struct {
		accounts, atMost int
		in               time.Duration
	}{
		{accounts: 4, in: 10 * time.Minute, atMost: 4},
		{accounts: 1, in: 24 * time.Hour, atMost: 99},
	} {
		synctest.Test(t, func(t *testing.T) {
			backend := &Backend{}
			refused := fmt.Errorf("no: %w", mailbackend.ErrLoginRefused)
			start := time.Now()
			var tries []time.Time
			for time.Since(start) < 25*time.Hour {
				for i := range tc.accounts {
					// The accounts do not start at the same time.
					account := strconv.Itoa(i)
					proto := reading
					if len(tries)%2 == 1 {
						proto = sending
					}
					if time.Since(start) < time.Duration(i)*7*time.Minute || backend.refusedBefore(proto, account, Login{User: account}) != nil {
						continue
					}
					tries = append(tries, time.Now())
					backend.noteLogin(proto, account, Login{User: account}, refused)
				}
				if err := backend.refusedBefore(reading, "works", Login{User: "works"}); err != nil {
					t.Fatalf("an account that was not refused waits: %v", err)
				}
				time.Sleep(10 * time.Second)
			}
			for i := range tries {
				if last := i + tc.atMost; last < len(tries) && tries[last].Sub(tries[i]) <= tc.in {
					t.Fatalf("%d accounts: more than %d refused logins in %s", tc.accounts, tc.atMost, tc.in)
				}
			}
		})
	}
}

// Only an answer that counts as a refused login is remembered.
func TestAFailedLoginThatIsNotRefusedIsTriedAgain(t *testing.T) {
	for _, reply := range []string{"BAD syntax", "NO [UNAVAILABLE] later", "NO [INUSE] later", "NO [SERVERBUG] later", ""} {
		var logins atomic.Int32
		backend := loginServer(t, func(tag, _ string) string {
			logins.Add(1)
			if reply == "" {
				return ""
			}
			return tag + " " + reply + "\r\n"
		})
		for range 2 {
			if _, err := backend.MailState(context.Background(), "alice"); err == nil || errors.Is(err, mailbackend.ErrLoginRefused) {
				t.Errorf("%q: err %v", reply, err)
			}
		}
		if logins.Load() != 2 {
			t.Errorf("%q: %d logins, want 2", reply, logins.Load())
		}
	}
}
