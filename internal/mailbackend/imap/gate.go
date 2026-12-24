// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// protocol is what a login is for. An account has one user and password for both.
type protocol string

const (
	reading protocol = "IMAP"
	sending protocol = "SMTP"
)

func (p protocol) other() protocol {
	if p == reading {
		return sending
	}
	return reading
}

// goodLoginFor is how long after a good login the logins of an account go side by side.
// It is longer than the 30 seconds between two checks for new mail. After a longer pause
// the password may have changed, and one login finds that out for all.
const goodLoginFor = time.Minute

// loginWaitLimit is the longest a call waits for a login to the other server, which may
// not answer at all. Tests lower it.
var loginWaitLimit = 20 * time.Second

// loginLimit is the longest a login takes, from connecting to the answer to the password.
// A server that sends a little now and then does not reach idleLimit, and the calls that
// wait for the login would wait as long as its caller does. It is longer than idleLimit, so
// that a silent server gets the error that says so. Tests lower it.
var loginLimit = 90 * time.Second

// leftLoginLimit is how long a login goes on after its caller left. Tests lower it.
var leftLoginLimit = 30 * time.Second

// loginKey is an account and what it logged in for. A server may take the password for
// reading and refuse it for sending, so a good login for one says nothing of the other.
type loginKey struct {
	account string
	proto   protocol
}

type goodLogin struct {
	login Login
	at    time.Time
	// checkAgain is set when the login was refused for the other protocol after at.
	checkAgain bool
}

// loginTry is one login. When it is in Backend.trying, other calls wait for it.
type loginTry struct {
	done chan struct{}
	err  error // for the calls that waited, set before done is closed

	// Guarded by Backend.mu.
	sent bool // the password may be on its way
	left bool // the caller left before that
	over bool
}

// logIn connects, runs check, which sends the password and reads the answer, and notes the
// result. When it returns nil, the caller must close what connect opened. Otherwise logIn
// closes it.
//
// Right after a good login every call logs in at once, unless a login goes on whose caller
// left. Otherwise the first call goes alone, and the calls that come meanwhile wait: when
// it was good they go on side by side, and when it was refused they get that error and do
// not try the same password again. When it failed in another way, for example because the
// server is silent, the calls for the same protocol get its error, so they do not wait for
// that one after the other.
//
// When ctx ends, logIn returns at once. A password that was sent by then still gets its
// answer, because the mail server counts a refused one all the same.
func (b *Backend) logIn(ctx context.Context, proto protocol, account string, login Login, connect func(context.Context) (*boundConn, io.Closer, error), check func() error) error {
	try, err := b.waitForLogin(ctx, proto, account, login)
	if err != nil {
		return err
	}
	key := loginKey{account, proto}
	by := time.Now().Add(loginLimit)
	answer, end := context.WithDeadline(context.WithoutCancel(ctx), by)
	var conn *boundConn
	var opened io.Closer
	attempt := func() (err error) {
		// No other guard is on this goroutine.
		defer func() {
			if cause := recover(); cause != nil {
				err = fmt.Errorf("imap: internal error while logging in to account %q: %v", account, cause)
			}
		}()
		connecting, connected := context.WithDeadline(ctx, by)
		defer connected()
		under, closer, err := connect(connecting)
		if err != nil {
			return err
		}
		conn, opened = under, closer
		// Another login may have been refused while this one connected.
		if err := b.refusedBefore(proto, account, login); err != nil {
			return err
		}
		if err := conn.rebind(answer); err != nil {
			return err
		}
		if !b.maySend(try) {
			return ctx.Err()
		}
		err = check()
		b.noteLogin(proto, account, login, err)
		return err
	}
	done, left := make(chan error), make(chan struct{})
	go func() {
		err := attempt()
		// The clock says it for both contexts that end at by. One of them ends first.
		if err != nil && ctx.Err() == nil && !time.Now().Before(by) && !errors.Is(err, mailbackend.ErrLoginRefused) {
			err = fmt.Errorf("imap: the %s login to account %q took longer than %gs", proto, account, loginLimit.Seconds())
		}
		b.endTry(ctx, key, try, err)
		if err != nil && opened != nil {
			_ = opened.Close()
		}
		select {
		case done <- err:
		case <-left:
			if err == nil {
				_ = opened.Close()
			}
			end()
		}
	}()
	select {
	case err := <-done:
		if err == nil {
			err = conn.rebind(ctx)
		}
		end()
		return err
	case <-ctx.Done():
		if b.mayFinish(key, try) {
			time.AfterFunc(leftLoginLimit, end)
		} else {
			end()
		}
		close(left)
		return fmt.Errorf("imap: stopped waiting to log in to account %q: %w", account, ctx.Err())
	}
}

// waitForLogin returns when the call may log in. An error means that it must not.
//
// It waits for a login to the same server until that one ends, because a second login
// there would not get its answer sooner. A login to the other server holds it up for
// loginWaitLimit at most, so that a server that hangs does not stop the one that works.
func (b *Backend) waitForLogin(ctx context.Context, proto protocol, account string, login Login) (*loginTry, error) {
	key := loginKey{account, proto}
	try := &loginTry{done: make(chan struct{})}
	var limit <-chan time.Time
	waited := false
	for {
		b.mu.Lock()
		if err := b.remembered(proto, account, login); err != nil {
			b.mu.Unlock()
			return nil, err
		}
		good := b.good[key]
		same := b.trying[key]
		if same == nil && good.login == login && !good.checkAgain && time.Since(good.at) < goodLoginFor {
			b.mu.Unlock()
			return try, nil
		}
		first := same
		if first == nil && !waited {
			first = b.trying[loginKey{account, proto.other()}]
		}
		if first == nil {
			b.hold(key, try)
			b.mu.Unlock()
			return try, nil
		}
		b.mu.Unlock()
		if limit == nil {
			limit = time.After(loginWaitLimit)
		}
		select {
		case <-first.done:
			if first == same && first.err != nil && !errors.Is(first.err, mailbackend.ErrLoginRefused) {
				return nil, first.err
			}
		case <-ctx.Done():
			return nil, fmt.Errorf("imap: stopped waiting to log in to account %q: %w", account, ctx.Err())
		case <-limit:
			waited = true
		}
	}
}

// hold makes other calls wait for try. The caller holds mu.
func (b *Backend) hold(key loginKey, try *loginTry) {
	if b.trying == nil {
		b.trying = map[loginKey]*loginTry{}
	}
	b.trying[key] = try
}

// maySend reports whether try may send the password. It may not when its caller has left.
func (b *Backend) maySend(try *loginTry) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	try.sent = !try.left
	return try.sent
}

// mayFinish reports whether try goes on after its caller left. Of the logins that go side
// by side and have sent the password, one of an account does for each protocol. That is
// enough to learn that the password is refused.
func (b *Backend) mayFinish(key loginKey, try *loginTry) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !try.sent {
		try.left = true
		return false
	}
	if !try.over && b.trying[key] == nil {
		b.hold(key, try)
	}
	return b.trying[key] == try
}

// endTry lets the calls that waited for try go on.
func (b *Backend) endTry(ctx context.Context, key loginKey, try *loginTry, err error) {
	// The time limit or the cancel of one call is not an answer for another one.
	if !ended(ctx, err) {
		try.err = err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	try.over = true
	if b.trying[key] == try {
		delete(b.trying, key)
	}
	close(try.done)
}

// ended reports whether err came because ctx ended. Package net can see the deadline a
// moment before ctx does.
func ended(ctx context.Context, err error) bool {
	if err == nil {
		return false
	}
	deadline, ok := ctx.Deadline()
	return ctx.Err() != nil || ok && errors.Is(err, os.ErrDeadlineExceeded) && !time.Now().Before(deadline)
}
