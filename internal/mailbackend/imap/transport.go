// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"os"
	"strings"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// Security is how a connection to the IMAP or SMTP server is protected.
type Security string

const (
	// SecurityTLS starts TLS before the first protocol byte (implicit TLS),
	// as on ports 993 and 465.
	SecurityTLS Security = "tls"
	// SecurityStartTLS connects in plaintext and upgrades with STARTTLS before
	// logging in, as on ports 143, 587, and 25. A server that does not offer
	// STARTTLS is an error. The connection never falls back to plaintext.
	SecurityStartTLS Security = "starttls"
	// SecurityNone sends everything, the password included, in plaintext.
	SecurityNone Security = "none"
)

// SettingError is a Config value that Open refuses before connecting.
type SettingError struct{ Msg string }

func (e *SettingError) Error() string { return "imap: " + e.Msg }

var (
	imapPorts = map[string]Security{"993": SecurityTLS, "143": SecurityStartTLS}
	smtpPorts = map[string]Security{"465": SecurityTLS, "587": SecurityStartTLS, "25": SecurityStartTLS}
)

// resolveSecurity returns the mode for addr. An empty setting is the default
// for a well-known port. SecurityNone to a host that is not loopback needs
// allowPlaintext, because the password would cross the network in plaintext.
func resolveSecurity(env, setting, addr string, ports map[string]Security, allowPlaintext bool) (Security, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", &SettingError{Msg: fmt.Sprintf("address %q is not host:port", addr)}
	}
	mode := Security(strings.ToLower(strings.TrimSpace(setting)))
	switch mode {
	case "":
		known, ok := ports[port]
		if !ok {
			return "", &SettingError{Msg: fmt.Sprintf("port %s has no default security; set %s to tls, starttls, or none", port, env)}
		}
		mode = known
	case SecurityTLS, SecurityStartTLS, SecurityNone:
	default:
		return "", &SettingError{Msg: fmt.Sprintf("%s is %q; use tls, starttls, or none", env, setting)}
	}
	if mode == SecurityNone && !loopback(host) && !allowPlaintext {
		return "", &SettingError{Msg: fmt.Sprintf("%s=none would send the mailbox password in plaintext to %s; none is allowed only for localhost, 127.0.0.0/8, and ::1 unless INBAI_ALLOW_PLAINTEXT_AUTH=1", env, host)}
	}
	return mode, nil
}

// loopback reports whether host is localhost, an address in 127.0.0.0/8, or
// ::1. net/smtp PlainAuth also trusts localhost, 127.0.0.1, and ::1 without
// TLS. This rule covers the rest of 127.0.0.0/8 too and applies to IMAP LOGIN.
func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// tlsConfig verifies the server certificate against the system roots for
// host, unless the operator turned verification off.
func (b *Backend) tlsConfig(host string) *tls.Config {
	cfg := &tls.Config{}
	if b.tlsBase != nil {
		cfg = b.tlsBase.Clone()
	}
	cfg.ServerName = host
	cfg.MinVersion = tls.VersionTLS12
	return cfg
}

// idleLimit is how long a mail server may send nothing, or take no data, before
// the call ends. Each read and write starts it again, so a slow transfer that
// moves is not cut. Tests lower it.
var idleLimit = 60 * time.Second

// finalReplyLimit takes the place of idleLimit for the reply to a whole message
// (RFC 5321 section 4.5.3.2.6). A server may scan the message before it answers,
// and giving up on a message it then accepts leads to a second copy. It is for the
// whole reply: a read does not start it again, because the context no longer ends
// the wait. It must stay below idempotencyTakeover in internal/service.
var finalReplyLimit = 10 * time.Minute

// silentError is a connection that idleLimit or finalReplyLimit ended.
type silentError struct {
	addr  string
	what  string
	limit time.Duration
}

func (e *silentError) Error() string {
	return fmt.Sprintf("imap: the mail server %s %s for %gs", e.addr, e.what, e.limit.Seconds())
}

// boundConn is a TCP connection that ends with the context of its call, or when
// the server is silent for idleLimit. It sits under TLS, so it covers the
// handshake too, and net/smtp still sees a *tls.Conn. Only Close, which stops
// watching the context, may run at the same time as another method.
type boundConn struct {
	net.Conn
	ctx     context.Context
	stop    func() bool
	addr    string
	replyBy time.Time // when the final reply must be read, set by commit
	writeBy time.Time // set by crypto/tls, for the alert it sends on Close
	failed  error     // what ended the connection, returned by every later call
}

// bind ties conn to ctx until the returned connection is closed.
func bind(ctx context.Context, conn net.Conn, addr string) *boundConn {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	return &boundConn{Conn: conn, ctx: ctx, stop: stop, addr: addr}
}

// commit is called before the end of a message is sent. An error means that the
// context ended first, and then nothing more is sent. After a nil return the
// context no longer ends the connection, because the server may accept the
// message from here on and only its reply tells.
func (c *boundConn) commit() error {
	if err := c.rebind(context.WithoutCancel(c.ctx)); err != nil {
		return err
	}
	c.replyBy = time.Now().Add(finalReplyLimit)
	return nil
}

// rebind ties the connection to ctx in place of the context it had. An error means that
// the old one ended first.
func (c *boundConn) rebind(ctx context.Context) error {
	if !c.stop() || c.ctx.Err() != nil {
		return c.explain("", 0, c.ctx.Err())
	}
	c.ctx = ctx
	c.stop = context.AfterFunc(ctx, func() { _ = c.Conn.Close() })
	return nil
}

// boundUnder returns the connection that dialMode bound, which may be under TLS.
func boundUnder(conn net.Conn) *boundConn {
	if secure, ok := conn.(*tls.Conn); ok {
		conn = secure.NetConn()
	}
	return conn.(*boundConn)
}

func (c *boundConn) Read(p []byte) (int, error) {
	if c.failed != nil {
		return 0, c.failed
	}
	by, what, limit := time.Now().Add(idleLimit), "sent nothing", idleLimit
	if !c.replyBy.IsZero() {
		by, what, limit = c.replyBy, "gave no full reply", finalReplyLimit
	}
	_ = c.SetReadDeadline(by)
	n, err := c.Conn.Read(p)
	return n, c.explain(what, limit, err)
}

func (c *boundConn) Write(p []byte) (int, error) {
	if c.failed != nil {
		return 0, c.failed
	}
	by := time.Now().Add(idleLimit)
	if !c.writeBy.IsZero() && c.writeBy.Before(by) {
		by = c.writeBy
	}
	_ = c.Conn.SetWriteDeadline(by)
	n, err := c.Conn.Write(p)
	return n, c.explain("took no data", idleLimit, err)
}

// SetWriteDeadline keeps t, so that Write does not extend it. crypto/tls allows
// its closing alert 5 seconds.
func (c *boundConn) SetWriteDeadline(t time.Time) error {
	c.writeBy = t
	return c.Conn.SetWriteDeadline(t)
}

func (c *boundConn) Close() error {
	c.stop()
	return c.Conn.Close()
}

// explain returns the context's error or a silentError in place of the error
// that closing the connection or a deadline gave. Other errors, such as the
// server closing the connection, are returned as they are.
func (c *boundConn) explain(what string, limit time.Duration, err error) error {
	switch {
	case err == nil:
		return nil
	case c.ctx.Err() != nil:
		c.failed = fmt.Errorf("imap: stopped waiting for the mail server %s: %w", c.addr, c.ctx.Err())
	case errors.Is(err, os.ErrDeadlineExceeded):
		c.failed = &silentError{addr: c.addr, what: what, limit: limit}
	default:
		return err
	}
	_ = c.Conn.Close()
	return c.failed
}

// dialMode opens a TCP connection to addr and, for SecurityTLS, completes the
// TLS handshake before returning. The connection ends when ctx does. Closing it
// stops that.
func (b *Backend) dialMode(ctx context.Context, addr string, mode Security) (net.Conn, string, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, "", err
	}
	dial := b.dial
	if dial == nil {
		var dialer net.Dialer
		dial = dialer.DialContext
	}
	raw, err := dial(ctx, "tcp", addr)
	if err != nil {
		return nil, "", err
	}
	conn := bind(ctx, raw, addr)
	if mode != SecurityTLS {
		return conn, host, nil
	}
	secure := tls.Client(conn, b.tlsConfig(host))
	if err := secure.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, "", err
	}
	return secure, host, nil
}

// openIMAP connects, reads the greeting, and runs STARTTLS when the mode
// asks for it. The returned connection is the one to close.
func (b *Backend) openIMAP(ctx context.Context) (net.Conn, *session, error) {
	conn, host, err := b.dialMode(ctx, b.imap, b.imapSecurity)
	if err != nil {
		return nil, nil, err
	}
	s := &session{r: bufio.NewReader(conn), w: conn}
	if err := s.greet(); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	if b.imapSecurity != SecurityStartTLS {
		return conn, s, nil
	}
	secure, s, err := b.startTLS(ctx, conn, host, s)
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	return secure, s, nil
}

// startTLS runs the RFC 3501 STARTTLS command and returns a session over the
// TLS connection. Capabilities read before TLS are discarded and read again.
func (b *Backend) startTLS(ctx context.Context, conn net.Conn, host string, s *session) (net.Conn, *session, error) {
	caps, err := s.capabilities()
	if err != nil {
		return nil, nil, err
	}
	if !caps["STARTTLS"] {
		return nil, nil, fmt.Errorf("imap: %s does not offer STARTTLS; the password was not sent", b.imap)
	}
	if _, err := s.command("STARTTLS"); err != nil {
		return nil, nil, err
	}
	if s.r.Buffered() > 0 {
		return nil, nil, errors.New("imap: server sent data after STARTTLS before the TLS handshake")
	}
	secure := tls.Client(conn, b.tlsConfig(host))
	if err := secure.HandshakeContext(ctx); err != nil {
		return nil, nil, err
	}
	upgraded := &session{r: bufio.NewReader(secure), w: secure, seq: s.seq}
	caps, err = upgraded.capabilities()
	if err != nil {
		return nil, nil, err
	}
	if caps["LOGINDISABLED"] {
		return nil, nil, fmt.Errorf("imap: %s disables LOGIN after STARTTLS", b.imap)
	}
	return secure, upgraded, nil
}

// capabilities runs CAPABILITY and returns the upper-case capability names.
func (s *session) capabilities() (map[string]bool, error) {
	items, err := s.command("CAPABILITY")
	if err != nil {
		return nil, err
	}
	caps := map[string]bool{}
	for _, item := range items {
		fields := strings.Fields(item.text)
		if len(fields) < 2 || fields[0] != "*" || !strings.EqualFold(fields[1], "CAPABILITY") {
			continue
		}
		for _, name := range fields[2:] {
			caps[strings.ToUpper(name)] = true
		}
	}
	return caps, nil
}

// openSMTP connects, says EHLO, runs STARTTLS when the mode asks for it, and
// returns a client ready to authenticate, with the connection under its TLS.
func (b *Backend) openSMTP(ctx context.Context) (*smtp.Client, *boundConn, string, error) {
	conn, host, err := b.dialMode(ctx, b.smtp, b.smtpSecurity)
	if err != nil {
		return nil, nil, "", err
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return nil, nil, "", err
	}
	if err := client.Hello("inbai"); err != nil {
		_ = client.Close()
		return nil, nil, "", err
	}
	if b.smtpSecurity == SecurityStartTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			_ = client.Close()
			return nil, nil, "", fmt.Errorf("imap: smtp %s does not offer STARTTLS; the password was not sent", b.smtp)
		}
		if err := client.StartTLS(b.tlsConfig(host)); err != nil {
			_ = client.Close()
			return nil, nil, "", err
		}
	}
	return client, boundUnder(conn), host, nil
}

// smtpAuth is AUTH PLAIN. Over TLS it is net/smtp PlainAuth. With
// SecurityNone, Open has already applied the loopback rule, so it is a PLAIN
// exchange that does not repeat net/smtp's narrower localhost check.
func (b *Backend) smtpAuth(login Login, host string) smtp.Auth {
	if b.smtpSecurity == SecurityNone || b.smtpSecurity == "" {
		return plaintextAuth{user: login.User, password: login.Password}
	}
	return smtp.PlainAuth("", login.User, login.Password, host)
}

type plaintextAuth struct{ user, password string }

func (a plaintextAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.user + "\x00" + a.password), nil
}

func (a plaintextAuth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, errors.New("imap: unexpected smtp auth challenge")
	}
	return nil, nil
}

// refused turns a 4xx or 5xx SMTP reply into a mailbackend.RefusedError, so
// the caller sees the mail server's reason. Other errors are returned as they
// are.
func refused(step string, err error) error {
	var reply *textproto.Error
	if errors.As(err, &reply) && reply.Code >= 400 && reply.Code < 600 {
		return fmt.Errorf("smtp %s: %w", step, &mailbackend.RefusedError{Type: fmt.Sprint(reply.Code), Description: reply.Msg})
	}
	return err
}

// refusedSend is refused for a step after the server was given recipients. With more than one,
// the text the server wrote stays out of the error's own text, which goes to the log: it can
// hold the address of a Bcc recipient. The caller still gets it, from Reason.
func refusedSend(step string, err error, recipients int) error {
	err = refused(step, err)
	if recipients == 1 {
		return err
	}
	var refusal *mailbackend.RefusedError
	var reply *textproto.Error
	var broken textproto.ProtocolError
	switch {
	case errors.As(err, &refusal):
		refusal.Recipients = recipients
		return fmt.Errorf("smtp %s: %w", step, refusal)
	case errors.As(err, &reply):
		return fmt.Errorf("smtp %s: unexpected reply %d, for an email to %d recipients", step, reply.Code, recipients)
	case errors.As(err, &broken):
		return fmt.Errorf("smtp %s: a reply that could not be read, for an email to %d recipients", step, recipients)
	}
	return err
}
