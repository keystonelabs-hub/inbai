// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"context"
	"errors"
	"fmt"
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

// loginWaitLimit is the longest a call waits for the logins of other calls. A mail server
// may hold a refusal back for some seconds, and this is longer than that. One that takes
// longer does not answer at all, so the calls then log in side by side. Tests lower it.
var loginWaitLimit = 20 * time.Second

// goodKey is an account and what it logged in for. A server may take the password for
// reading and refuse it for sending, so a good login for one says nothing of the other.
type goodKey struct {
	account string
	proto   protocol
}

type goodLogin struct {
	login Login
	at    time.Time
	// checkAgain is set when the login was refused for the other protocol after at.
	checkAgain bool
}

// loginTry is a login that goes alone. err is set before done is closed, and is for the
// calls that waited for it.
type loginTry struct {
	proto protocol
	done  chan struct{}
	err   error
}

// errNoResult is what waiting calls get when a login ended in a panic.
var errNoResult = errors.New("imap: the login did not finish")

// logIn runs try, which connects, logs in, and notes the result with noteLogin. It must
// not do more, because other calls of the account may wait for it.
//
// Right after a good login every call runs try at once. Otherwise the first call goes
// alone, and the calls that come meanwhile wait: when it was good they go on side by side,
// and when it was refused they get that error and do not try the same password again. When
// it failed in another way, for example because the server is silent, the calls for the
// same protocol get its error, so they do not wait for that one after the other.
func (b *Backend) logIn(ctx context.Context, proto protocol, account string, login Login, try func() error) error {
	alone, err := b.waitForLogin(ctx, proto, account, login)
	if err != nil {
		return err
	}
	if alone == nil {
		return try()
	}
	err = errNoResult
	defer func() {
		// The time limit or the cancel of this call is not an answer for another one.
		if !ended(ctx, err) {
			alone.err = err
		}
		b.mu.Lock()
		delete(b.trying, account)
		b.mu.Unlock()
		close(alone.done)
	}()
	err = try()
	return err
}

// waitForLogin returns when the call may log in. The loginTry is not nil when the call goes
// alone. An error means that it must not log in.
func (b *Backend) waitForLogin(ctx context.Context, proto protocol, account string, login Login) (*loginTry, error) {
	var limit <-chan time.Time
	for {
		b.mu.Lock()
		if err := b.remembered(proto, account, login); err != nil {
			b.mu.Unlock()
			return nil, err
		}
		good := b.good[goodKey{account, proto}]
		if good.login == login && !good.checkAgain && time.Since(good.at) < goodLoginFor {
			b.mu.Unlock()
			return nil, nil
		}
		other := b.trying[account]
		if other == nil {
			alone := &loginTry{proto: proto, done: make(chan struct{})}
			if b.trying == nil {
				b.trying = map[string]*loginTry{}
			}
			b.trying[account] = alone
			b.mu.Unlock()
			return alone, nil
		}
		b.mu.Unlock()
		if limit == nil {
			limit = time.After(loginWaitLimit)
		}
		select {
		case <-other.done:
			if other.proto == proto && other.err != nil && !errors.Is(other.err, mailbackend.ErrLoginRefused) {
				return nil, other.err
			}
		case <-ctx.Done():
			return nil, fmt.Errorf("imap: stopped waiting to log in to account %q: %w", account, ctx.Err())
		case <-limit:
			return nil, nil
		}
	}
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
