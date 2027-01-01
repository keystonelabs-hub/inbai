// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// soon is far more than a call that ends at its limit takes, and far less than
// the 60 seconds of idleLimit.
const soon = 30 * time.Second

// upgrade in a script starts TLS on the server side.
const upgrade = "upgrade"

// stallServer sends the first reply of script, then one more for each line it
// reads, with TAG replaced by the tag of that line. After the last one it reads
// on and answers nothing. It calls stalled, if set, when the client has begun to
// send what gets no answer, or at once after a reply that stops inside a line.
func stallServer(t *testing.T, cfg *tls.Config, implicit bool, stalled func(), script ...string) string {
	return listen(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		if implicit {
			conn = tls.Server(conn, cfg)
		}
		serveScript(conn, cfg, stalled, script)
	})
}

func serveScript(conn net.Conn, cfg *tls.Config, stalled func(), script []string) {
	read := bufio.NewReader(conn)
	tag := ""
	for i, reply := range script {
		if reply == upgrade {
			conn = tls.Server(conn, cfg)
			read = bufio.NewReader(conn)
		} else {
			say(conn, "%s", strings.ReplaceAll(reply, "TAG", tag))
		}
		if i+1 < len(script) && script[i+1] == upgrade {
			continue
		}
		if i+1 == len(script) {
			// A TLS handshake has no lines, so the first byte is enough.
			if strings.HasSuffix(reply, "\n") || reply == upgrade {
				_, _ = read.Peek(1)
			}
			break
		}
		line, err := read.ReadString('\n')
		if err != nil {
			return
		}
		tag, _, _ = strings.Cut(line, " ")
	}
	if stalled != nil {
		stalled()
	}
	_, _ = io.Copy(io.Discard, read)
}

type stallCase struct {
	name   string
	mode   Security
	noTLS  bool // the server never answers the TLS handshake
	smtp   bool
	script []string
	step   string // named by the idle limit error
}

// Each script ends where the server goes silent.
var stallCases = []stallCase{
	{name: "imap greeting", script: nil},
	{name: "imap tls handshake", mode: SecurityTLS, noTLS: true},
	{name: "imap starttls handshake", mode: SecurityStartTLS, script: []string{"* OK\r\n", "* CAPABILITY STARTTLS\r\nTAG OK\r\n", "TAG OK\r\n"}},
	{name: "imap login", script: []string{"* OK\r\n"}, step: "LOGIN"},
	{name: "imap login over tls", mode: SecurityTLS, script: []string{"* OK\r\n"}, step: "LOGIN"},
	{name: "imap login after starttls", mode: SecurityStartTLS, step: "LOGIN",
		script: []string{"* OK\r\n", "* CAPABILITY STARTTLS\r\nTAG OK\r\n", "TAG OK\r\n", upgrade, "* CAPABILITY IMAP4rev1\r\nTAG OK\r\n"}},
	{name: "imap command", script: []string{"* OK\r\n", "TAG OK\r\n"}, step: "SELECT"},
	{name: "imap literal", script: []string{"* OK\r\n", "TAG OK\r\n", opened + "TAG OK\r\n", "* 1 FETCH (UID 9 BODY[] {1000}\r\nhalf"}, step: "UID FETCH"},
	{name: "imap literal over tls", mode: SecurityTLS, step: "UID FETCH",
		script: []string{"* OK\r\n", "TAG OK\r\n", opened + "TAG OK\r\n", "* 1 FETCH (UID 9 BODY[] {1000}\r\nhalf"}},
	{name: "smtp greeting", smtp: true},
	{name: "smtp ehlo", smtp: true, script: []string{"220 hi\r\n"}},
	{name: "smtp tls handshake", smtp: true, mode: SecurityTLS, noTLS: true},
	{name: "smtp starttls handshake", smtp: true, mode: SecurityStartTLS, script: []string{"220 hi\r\n", "250-hi\r\n250 STARTTLS\r\n", "220 go\r\n"}},
	{name: "smtp auth after starttls", smtp: true, mode: SecurityStartTLS,
		script: []string{"220 hi\r\n", "250-hi\r\n250 STARTTLS\r\n", "220 go\r\n", upgrade, "250-hi\r\n250 AUTH PLAIN\r\n"}},
	{name: "smtp data command", smtp: true, script: []string{"220 hi\r\n", "250-hi\r\n250 AUTH PLAIN\r\n", "235 ok\r\n", "250 ok\r\n", "250 ok\r\n"}},
	{name: "smtp data command over tls", smtp: true, mode: SecurityTLS,
		script: []string{"220 hi\r\n", "250-hi\r\n250 AUTH PLAIN\r\n", "235 ok\r\n", "250 ok\r\n", "250 ok\r\n"}},
}

// run calls Get or Deliver against the case's server and fails when the call
// does not end soon.
func (tc stallCase) run(t *testing.T, ctx context.Context, stalled func()) error {
	t.Helper()
	cfg, roots := testTLS(t)
	addr := stallServer(t, cfg, tc.mode == SecurityTLS && !tc.noTLS, stalled, tc.script...)
	backend := &Backend{imap: addr, smtp: addr, imapSecurity: tc.mode, smtpSecurity: tc.mode, tlsBase: &tls.Config{RootCAs: roots}, accounts: ada}
	start := time.Now()
	var err error
	if tc.smtp {
		_, err = backend.Deliver(ctx, outbound())
	} else {
		_, err = backend.Get(ctx, "ada", "4.9")
	}
	if took := time.Since(start); took > soon {
		t.Errorf("took %s", took)
	}
	settled(t, backend)
	if err == nil {
		t.Fatal("no error from a silent server")
	}
	if strings.Contains(err.Error(), "closed the connection") {
		t.Errorf("blames the server for closing: %v", err)
	}
	return err
}

func TestDeadlineEndsACallToASilentServer(t *testing.T) {
	setLeftLoginLimit(t, 10*time.Millisecond)
	for _, tc := range stallCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			// On a busy computer the time can be up while the client still connects. The
			// error is then the one of package net.
			if err := tc.run(t, ctx, nil); !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("err %v", err)
			}
		})
	}
}

// The context has no deadline here. It is cancelled when the server goes silent.
func TestCancelEndsACallToASilentServer(t *testing.T) {
	setLeftLoginLimit(t, 10*time.Millisecond)
	for _, tc := range stallCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if err := tc.run(t, ctx, cancel); !errors.Is(err, context.Canceled) {
				t.Fatalf("err %v", err)
			}
		})
	}
}

func setIdleLimit(t *testing.T, limit time.Duration) {
	t.Helper()
	old := idleLimit
	idleLimit = limit
	t.Cleanup(func() { idleLimit = old })
}

func setFinalReplyLimit(t *testing.T, limit time.Duration) {
	t.Helper()
	old := finalReplyLimit
	finalReplyLimit = limit
	t.Cleanup(func() { finalReplyLimit = old })
}

func TestIdleLimitEndsACallToASilentServer(t *testing.T) {
	setIdleLimit(t, 2*time.Second)
	for _, tc := range stallCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.run(t, context.Background(), nil)
			want := "sent nothing for 2s"
			if tc.step != "" {
				want += " during " + tc.step
			}
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("err %v, want %q", err, want)
			}
		})
	}
}

// The transfer takes longer than the limit, and no single wait does.
func TestIdleLimitDoesNotCutASlowDownload(t *testing.T) {
	setIdleLimit(t, 2*time.Second)
	cfg, roots := testTLS(t)
	const parts = 25
	body := "Subject: slow\r\n\r\n" + strings.Repeat("x", parts*10)
	addr := listen(t, func(conn net.Conn) {
		conn = tls.Server(conn, cfg)
		defer func() { _ = conn.Close() }()
		read := bufio.NewReader(conn)
		say(conn, "* OK\r\n")
		for {
			line, err := read.ReadString('\n')
			if err != nil {
				return
			}
			tag, cmd, _ := strings.Cut(line, " ")
			if strings.HasPrefix(cmd, "SELECT") {
				say(conn, "%s", opened)
			}
			if strings.HasPrefix(cmd, "UID FETCH 9 (UID BODY.PEEK[]") {
				say(conn, "* 1 FETCH (UID 9 BODY[] {%d}\r\n", len(body))
				for rest := body; rest != ""; {
					n := min(len(rest), 10)
					say(conn, "%s", rest[:n])
					rest = rest[n:]
					time.Sleep(100 * time.Millisecond)
				}
				say(conn, ")\r\n")
			}
			say(conn, "%s OK\r\n", tag)
		}
	})
	backend := &Backend{imap: addr, imapSecurity: SecurityTLS, tlsBase: &tls.Config{RootCAs: roots}, accounts: ada}
	start := time.Now()
	message, err := backend.Get(context.Background(), "ada", "4.9")
	if err != nil || !strings.Contains(message.Text, strings.Repeat("x", parts*10)) {
		t.Fatalf("text %q err %v", message.Text, err)
	}
	if took := time.Since(start); took < idleLimit {
		t.Fatalf("took %s, not longer than the limit", took)
	}
}

// pipeSMTP returns a backend whose SMTP connection has no buffer, so a write
// waits until the server reads. body reads the message.
func pipeSMTP(t *testing.T, body func(io.Reader)) *Backend {
	t.Helper()
	return &Backend{smtp: "mail.example.com:25", accounts: ada, dial: func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		t.Cleanup(func() { _ = server.Close() })
		go func() {
			read := bufio.NewReaderSize(server, 16)
			for _, reply := range []string{"220 hi", "250-hi\r\n250 AUTH PLAIN", "235 ok", "250 ok", "250 ok"} {
				say(server, "%s\r\n", reply)
				if _, err := read.ReadString('\n'); err != nil {
					return
				}
			}
			say(server, "354 go\r\n")
			body(read)
			say(server, "250 queued\r\n")
		}()
		return client, nil
	}}
}

func TestIdleLimitDoesNotCutASlowUpload(t *testing.T) {
	setIdleLimit(t, 2*time.Second)
	backend := pipeSMTP(t, func(r io.Reader) {
		var got []byte
		buf := make([]byte, 4096)
		for !bytes.HasSuffix(got, []byte("\r\n.\r\n")) {
			n, err := r.Read(buf)
			if err != nil {
				return
			}
			got = append(got, buf[:n]...)
			time.Sleep(100 * time.Millisecond)
		}
	})
	msg := outbound()
	msg.Body = strings.Repeat("x", 25*4096)
	start := time.Now()
	if _, err := backend.Deliver(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took < idleLimit {
		t.Fatalf("took %s, not longer than the limit", took)
	}
}

func TestIdleLimitEndsAnUploadTheServerDoesNotRead(t *testing.T) {
	setIdleLimit(t, 100*time.Millisecond)
	done := make(chan struct{})
	defer close(done)
	backend := pipeSMTP(t, func(io.Reader) { <-done })
	msg := outbound()
	msg.Body = strings.Repeat("x", 25*4096)
	start := time.Now()
	_, err := backend.Deliver(context.Background(), msg)
	if err == nil || !strings.Contains(err.Error(), "mail.example.com:25 took no data for 0.1s") {
		t.Fatalf("err %v", err)
	}
	if took := time.Since(start); took > soon {
		t.Fatalf("took %s", took)
	}
}

// spyConn counts Close calls and calls got with what each Read returned.
type spyConn struct {
	net.Conn
	closes *atomic.Int32
	got    func([]byte)
}

func (c spyConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if c.got != nil {
		c.got(p[:n])
	}
	return n, err
}

func (c spyConn) Close() error {
	c.closes.Add(1)
	return c.Conn.Close()
}

func spyDial(closes *atomic.Int32, got func([]byte)) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		var dialer net.Dialer
		conn, err := dialer.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return spyConn{Conn: conn, closes: closes, got: got}, nil
	}
}

func TestCancelAfterTheFinalReplyIsASuccessfulSend(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var seen record
	var closes atomic.Int32
	backend := &Backend{smtp: fakeSMTPTLS(t, nil, fakeOptions{}, &seen), accounts: ada}
	backend.dial = spyDial(&closes, func(p []byte) {
		if bytes.Contains(p, []byte("250 queued")) {
			cancel()
		}
	})
	if _, err := backend.Deliver(ctx, outbound()); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Fatal("the test did not cancel")
	}
}

// eachSecurity runs test with a backend for each security mode. Its SMTP server
// calls arrived when it has the whole message, and then sends done.
func eachSecurity(t *testing.T, done string, arrived func(), test func(*testing.T, *Backend)) {
	cfg, roots := testTLS(t)
	for _, mode := range []Security{SecurityNone, SecurityTLS, SecurityStartTLS} {
		t.Run(string(mode), func(t *testing.T) {
			var seen record
			opts := fakeOptions{implicit: mode == SecurityTLS, starttls: mode == SecurityStartTLS, done: done, arrived: arrived}
			test(t, &Backend{smtp: fakeSMTPTLS(t, cfg, opts, &seen), smtpSecurity: mode, tlsBase: &tls.Config{RootCAs: roots}, accounts: ada})
		})
	}
}

// The server has the whole message when the context ends. What it answers after
// that is the result, and so is a connection it drops.
func TestCancelDoesNotEndTheWaitForTheFinalReply(t *testing.T) {
	cases := []struct {
		name, done string
		drop       bool
		check      func(error) bool
	}{
		{name: "accepted", done: "250 queued", check: func(err error) bool { return err == nil }},
		{name: "refused", done: "554 5.7.1 spam", check: func(err error) bool {
			var refusal *mailbackend.RefusedError
			return errors.As(err, &refusal) && refusal.Type == "554"
		}},
		{name: "dropped", drop: true, check: func(err error) bool { return connectionEnded(err) && !errors.Is(err, context.Canceled) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var cancel context.CancelFunc
			arrived := func() {
				cancel()
				time.Sleep(20 * time.Millisecond) // time for a wrong close
				if tc.drop {
					runtime.Goexit() // the server's deferred Close runs
				}
			}
			eachSecurity(t, tc.done, arrived, func(t *testing.T, backend *Backend) {
				var ctx context.Context
				ctx, cancel = context.WithCancel(context.Background())
				defer cancel()
				if _, err := backend.Deliver(ctx, outbound()); !tc.check(err) {
					t.Fatalf("err %v", err)
				}
				if ctx.Err() == nil {
					t.Fatal("the test did not cancel")
				}
			})
		})
	}
}

func TestFinalReplyLimitEndsTheWaitForASilentServer(t *testing.T) {
	setFinalReplyLimit(t, 100*time.Millisecond)
	done := make(chan struct{})
	defer close(done)
	eachSecurity(t, "", func() { <-done }, func(t *testing.T, backend *Backend) {
		start := time.Now()
		_, err := backend.Deliver(context.Background(), outbound())
		if err == nil || !strings.Contains(err.Error(), "gave no full reply for 0.1s") {
			t.Fatalf("err %v", err)
		}
		if took := time.Since(start); took > soon {
			t.Fatalf("took %s", took)
		}
	})
}

// A server that keeps sending lines of an unfinished reply does not extend the limit.
func TestFinalReplyLimitIsForTheWholeReply(t *testing.T) {
	setFinalReplyLimit(t, 200*time.Millisecond)
	for _, mode := range []Security{SecurityTLS, SecurityNone} {
		t.Run(string(mode), func(t *testing.T) {
			cfg, roots := testTLS(t)
			var lines atomic.Int32
			opts := fakeOptions{implicit: mode == SecurityTLS, drip: func() bool {
				lines.Add(1)
				time.Sleep(20 * time.Millisecond)
				return true
			}}
			var seen record
			backend := &Backend{smtp: fakeSMTPTLS(t, cfg, opts, &seen), smtpSecurity: mode, tlsBase: &tls.Config{RootCAs: roots}, accounts: ada}
			start := time.Now()
			_, err := backend.Deliver(context.Background(), outbound())
			if err == nil || !strings.Contains(err.Error(), "gave no full reply for 0.2s") {
				t.Fatalf("err %v", err)
			}
			if took := time.Since(start); took > soon {
				t.Fatalf("took %s", took)
			}
			if lines.Load() < 2 {
				t.Fatalf("the server sent %d lines, so the test shows nothing", lines.Load())
			}
		})
	}
}

func TestIdleLimitDoesNotCutTheWaitForTheFinalReply(t *testing.T) {
	setIdleLimit(t, time.Second)
	eachSecurity(t, "", func() { time.Sleep(1200 * time.Millisecond) }, func(t *testing.T, backend *Backend) {
		if _, err := backend.Deliver(context.Background(), outbound()); err != nil {
			t.Fatal(err)
		}
	})
}

// A context that ends before the final dot leaves a message the server cannot
// accept, both when all of it is still in the client's buffer and when some of
// it is sent.
func TestCancelBeforeTheFinalDotDoesNotSend(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int
	}{{"short", 10}, {"long", 25 * 4096}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			got := make(chan []byte, 1)
			long := tc.size > 4096
			backend := pipeSMTP(t, func(r io.Reader) {
				var start []byte
				if long {
					start = make([]byte, 5000)
					_, _ = io.ReadFull(r, start)
					cancel()
				}
				rest, _ := io.ReadAll(r)
				got <- append(start, rest...)
			})
			var closes atomic.Int32
			dial := backend.dial
			backend.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
				conn, err := dial(ctx, network, addr)
				return spyConn{Conn: conn, closes: &closes, got: func(p []byte) {
					if !long && bytes.Contains(p, []byte("354 go")) {
						cancel()
					}
				}}, err
			}
			msg := outbound()
			msg.Body = strings.Repeat("x", tc.size)
			if _, err := backend.Deliver(ctx, msg); !errors.Is(err, context.Canceled) {
				t.Fatalf("err %v", err)
			}
			if body := <-got; bytes.Contains(body, []byte("\r\n.\r\n")) || (len(body) > 0) != long {
				t.Fatalf("the server got %d bytes: %q", len(body), body[max(0, len(body)-100):])
			}
		})
	}
}

// The answer is complete when LOGOUT is sent, so a cancel then only ends the wait.
func TestCancelDuringLogoutKeepsTheAnswer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr := stallServer(t, nil, false, cancel, "* OK\r\n", "TAG OK\r\n", "* STATUS INBOX (UIDVALIDITY 4 UIDNEXT 9)\r\nTAG OK\r\n")
	backend := &Backend{imap: addr, accounts: ada}
	start := time.Now()
	state, err := backend.MailState(ctx, "ada")
	if err != nil || state != "4:9" {
		t.Fatalf("state %q err %v", state, err)
	}
	if took := time.Since(start); took > soon {
		t.Fatalf("took %s", took)
	}
}

// A cancel after the call must find nothing left to close, whether the call
// worked or failed.
func TestNothingWatchesTheContextAfterTheCall(t *testing.T) {
	cfg, roots := testTLS(t)
	trusted := &tls.Config{RootCAs: roots}
	var seen record
	good := fakeOptions{starttls: true}
	implicit := fakeOptions{implicit: true}
	cases := []struct {
		name    string
		backend *Backend
		smtp    bool
		fails   bool
	}{
		{name: "imap", backend: &Backend{imap: fakeIMAPTLS(t, cfg, good, &seen)}},
		{name: "imap tls", backend: &Backend{imap: fakeIMAPTLS(t, cfg, implicit, &seen), imapSecurity: SecurityTLS, tlsBase: trusted}},
		{name: "imap starttls", backend: &Backend{imap: fakeIMAPTLS(t, cfg, good, &seen), imapSecurity: SecurityStartTLS, tlsBase: trusted}},
		{name: "imap untrusted", backend: &Backend{imap: fakeIMAPTLS(t, cfg, implicit, &seen), imapSecurity: SecurityTLS}, fails: true},
		{name: "imap starttls untrusted", backend: &Backend{imap: fakeIMAPTLS(t, cfg, good, &seen), imapSecurity: SecurityStartTLS}, fails: true},
		{name: "imap greeting", backend: &Backend{imap: stallServer(t, nil, false, nil, "BAD\r\n")}, fails: true},
		{name: "smtp", backend: &Backend{smtp: fakeSMTPTLS(t, cfg, good, &seen)}, smtp: true},
		{name: "smtp tls", backend: &Backend{smtp: fakeSMTPTLS(t, cfg, implicit, &seen), smtpSecurity: SecurityTLS, tlsBase: trusted}, smtp: true},
		{name: "smtp starttls", backend: &Backend{smtp: fakeSMTPTLS(t, cfg, good, &seen), smtpSecurity: SecurityStartTLS, tlsBase: trusted}, smtp: true},
		{name: "smtp starttls untrusted", backend: &Backend{smtp: fakeSMTPTLS(t, cfg, good, &seen), smtpSecurity: SecurityStartTLS}, smtp: true, fails: true},
		{name: "smtp no starttls", backend: &Backend{smtp: fakeSMTPTLS(t, cfg, fakeOptions{}, &seen), smtpSecurity: SecurityStartTLS}, smtp: true, fails: true},
		{name: "smtp greeting", backend: &Backend{smtp: stallServer(t, nil, false, nil, "554 no\r\n")}, smtp: true, fails: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var closes atomic.Int32
			tc.backend.accounts, tc.backend.dial = ada, spyDial(&closes, nil)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var err error
			if tc.smtp {
				_, err = tc.backend.Deliver(ctx, outbound())
			} else {
				_, err = tc.backend.MailState(ctx, "ada")
			}
			if (err != nil) != tc.fails {
				t.Fatalf("err %v", err)
			}
			before := closes.Load()
			cancel()
			time.Sleep(10 * time.Millisecond)
			if after := closes.Load(); before == 0 || after != before {
				t.Fatalf("closed %d times by the call and %d after the cancel", before, after-before)
			}
		})
	}
}

// crypto/tls gives its closing alert a short deadline of its own. A server that
// reads nothing must not make Close wait for idleLimit.
func TestWriteKeepsAShorterDeadline(t *testing.T) {
	client, server := net.Pipe()
	defer func() { _ = server.Close() }()
	conn := bind(context.Background(), client, "mail.example.com:993")
	defer func() { _ = conn.Close() }()
	if err := conn.SetWriteDeadline(time.Now().Add(20 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := conn.Write([]byte("alert")); err == nil {
		t.Fatal("wrote to a server that does not read")
	}
	if took := time.Since(start); took > soon {
		t.Fatalf("took %s", took)
	}
}
