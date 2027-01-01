// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/textproto"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// loginCounts is the number of logins the two fake servers of an account got.
type loginCounts struct{ imap, smtp atomic.Int32 }

func (c *loginCounts) total() int32 { return c.imap.Load() + c.smtp.Load() }

// twoServers returns a backend for alice and bob. login and auth answer each LOGIN and
// AUTH with the reply, without the tag for a LOGIN. "" hangs up.
func twoServers(t *testing.T, login, auth func(line string) string) (*Backend, *loginCounts) {
	t.Helper()
	counts := &loginCounts{}
	backend := loginServer(t, func(tag, cmd string) string {
		if strings.HasPrefix(cmd, "LOGIN") {
			counts.imap.Add(1)
			if out := login(cmd); out != "" {
				return tag + " " + out + "\r\n"
			}
			return ""
		}
		return "* STATUS INBOX (UIDVALIDITY 3 UIDNEXT 9)\r\n" + tag + " OK\r\n"
	})
	backend.smtp = fakeSMTPTLS(t, nil, fakeOptions{onAuth: func(line string) string {
		counts.smtp.Add(1)
		return auth(line)
	}}, &record{})
	backend.accounts["bob"] = Login{User: "bob@example.com", Password: "hunter2-secret"}
	return backend, counts
}

func always(reply string) func(string) string { return func(string) string { return reply } }

func sendAs(ctx context.Context, backend *Backend, account string) error {
	_, err := backend.Deliver(ctx, mailbackend.Outbound{AccountID: account, To: "carl@example.com", Subject: "Hello", Body: "text"})
	return err
}

func readAs(ctx context.Context, backend *Backend, account string) error {
	_, err := backend.MailState(ctx, account)
	return err
}

// together runs n calls at the same moment and returns their errors.
func together(n int, call func(i int) error) []error {
	errs := make([]error, n)
	var all sync.WaitGroup
	for i := range n {
		all.Go(func() { errs[i] = call(i) })
	}
	all.Wait()
	return errs
}

// endWait ends the time a refused login of alice is remembered, for reading and sending.
func endWait(backend *Backend) {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	last := backend.refused["alice"]
	last.until = time.Now().Add(-refusedWait)
	backend.refused["alice"] = last
}

// later lets d pass for what the backend remembers.
func later(backend *Backend, d time.Duration) {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	for account, last := range backend.refused {
		last.until = last.until.Add(-d)
		backend.refused[account] = last
	}
	for key, good := range backend.good {
		good.at = good.at.Add(-d)
		backend.good[key] = good
	}
}

func setLoginWaitLimit(t *testing.T, limit time.Duration) {
	t.Helper()
	old := loginWaitLimit
	loginWaitLimit = limit
	t.Cleanup(func() { loginWaitLimit = old })
}

func setLeftLoginLimit(t *testing.T, limit time.Duration) {
	t.Helper()
	old := leftLoginLimit
	leftLoginLimit = limit
	t.Cleanup(func() { leftLoginLimit = old })
}

func TestARefusedLoginForSendingIsRemembered(t *testing.T) {
	var good atomic.Bool
	backend, counts := twoServers(t, always("OK"), func(string) string {
		if good.Load() {
			return "235 ok"
		}
		return "535 5.7.8 wrong password"
	})
	ctx := context.Background()
	for range 5 {
		err := sendAs(ctx, backend, "alice")
		checkLoginError(t, err, "AUTH", `account "alice"`, "535 5.7.8 wrong password")
		if !errors.Is(err, mailbackend.ErrLoginRefused) || errors.Is(err, mailbackend.ErrUnsure) {
			t.Fatalf("err %v", err)
		}
	}
	if err := readAs(ctx, backend, "alice"); !errors.Is(err, mailbackend.ErrLoginRefused) {
		t.Fatalf("read after a refused send: %v", err)
	}
	if counts.total() != 1 {
		t.Fatalf("%d logins, want 1", counts.total())
	}
	if err := errors.Join(readAs(ctx, backend, "bob")); err != nil {
		t.Fatalf("another account: %v", err)
	}

	good.Store(true)
	endWait(backend)
	if err := errors.Join(sendAs(ctx, backend, "alice"), readAs(ctx, backend, "alice"), sendAs(ctx, backend, "alice")); err != nil {
		t.Fatalf("after the wait: %v", err)
	}
}

func TestARefusedLoginForReadingHoldsBackASend(t *testing.T) {
	var good atomic.Bool
	backend, counts := twoServers(t, func(string) string {
		if good.Load() {
			return "OK"
		}
		return "NO [AUTHENTICATIONFAILED] no"
	}, always("235 ok"))
	ctx := context.Background()
	if err := readAs(ctx, backend, "alice"); !errors.Is(err, mailbackend.ErrLoginRefused) {
		t.Fatalf("read: %v", err)
	}
	err := sendAs(ctx, backend, "alice")
	checkLoginError(t, err, `account "alice"`, "login not tried again before")
	if !errors.Is(err, mailbackend.ErrLoginRefused) || errors.Is(err, mailbackend.ErrUnsure) || counts.total() != 1 {
		t.Fatalf("err %v after %d logins", err, counts.total())
	}
	good.Store(true)
	endWait(backend)
	if err := errors.Join(readAs(ctx, backend, "alice"), sendAs(ctx, backend, "alice")); err != nil {
		t.Fatalf("after the wait: %v", err)
	}
}

func TestOnlySomeAnswersToAuthAreARefusedLogin(t *testing.T) {
	for reply, refused := range map[string]bool{
		"535 5.7.8 no":                      true,
		"525 5.7.13 account disabled":       true,
		"534 5.7.9 app password needed":     true,
		"538 5.7.11 encryption required":    false,
		"530 5.7.0 must issue STARTTLS":     false,
		"504 5.5.4 mechanism not supported": false,
		"502 5.5.1 not implemented":         false,
		"454 4.7.0 temporary failure":       false,
		"432 4.7.12 transition is needed":   false,
		"421 4.3.0 closing the connection":  false,
		"not a reply":                       false,
		"":                                  false,
	} {
		backend, counts := twoServers(t, always("OK"), always(reply))
		for range 2 {
			err := sendAs(context.Background(), backend, "alice")
			checkLoginError(t, err, `account "alice"`)
			if errors.Is(err, mailbackend.ErrLoginRefused) != refused || errors.Is(err, mailbackend.ErrUnsure) {
				t.Errorf("%q: err %v", reply, err)
			}
		}
		want := int32(2)
		if refused {
			want = 1
		}
		if counts.smtp.Load() != want {
			t.Errorf("%q: %d logins, want %d", reply, counts.smtp.Load(), want)
		}
		if err := readAs(context.Background(), backend, "alice"); (err != nil) != refused {
			t.Errorf("%q: read after it: %v", reply, err)
		}
	}
}

func TestNoTLSIsNotARefusedLogin(t *testing.T) {
	backend, counts := twoServers(t, always("OK"), always("535 no"))
	backend.smtpSecurity = SecurityStartTLS
	for range 2 {
		if err := sendAs(context.Background(), backend, "alice"); err == nil || errors.Is(err, mailbackend.ErrLoginRefused) {
			t.Fatalf("err %v", err)
		}
	}
	if err := readAs(context.Background(), backend, "alice"); err != nil || counts.smtp.Load() != 0 {
		t.Fatalf("read %v after %d SMTP logins", err, counts.smtp.Load())
	}
}

// A server may repeat what it got in its answer.
func TestALoginErrorDoesNotHaveThePassword(t *testing.T) {
	login := Login{User: "alice@example.com", Password: `hunter2"\x`}
	encoded := base64.StdEncoding.EncodeToString([]byte("\x00" + login.User + "\x00" + login.Password))
	echo := func(code string) func(string) string {
		return func(line string) string {
			return code + " got " + strings.TrimSpace(line) + " and " + login.Password + " and " + base64.StdEncoding.EncodeToString([]byte(login.Password))
		}
	}
	for _, codes := range [][2]string{{"NO", "535"}, {"NO [UNAVAILABLE]", "454"}, {"BAD", "what"}} {
		for _, call := range []func(context.Context, *Backend, string) error{readAs, sendAs} {
			backend, _ := twoServers(t, echo(codes[0]), echo(codes[1]))
			backend.accounts["alice"] = login
			for range 2 {
				err := call(context.Background(), backend, "alice")
				checkLoginError(t, err, "repeats a part of the login")
				for _, secret := range []string{encoded, base64.StdEncoding.EncodeToString([]byte(login.Password))} {
					if strings.Contains(err.Error(), secret) {
						t.Errorf("%s: %v", codes, err)
					}
				}
			}
		}
	}
}

func TestTheReplyIsLoggedOnlyWithoutAPartOfThePassword(t *testing.T) {
	long := Login{User: "alice@example.com", Password: "Blue?>~Horse??Lamp42"}
	short := Login{User: "alice@example.com", Password: "Lamp42"}
	sent := []byte("\x00" + long.User + "\x00" + long.Password)
	for _, tc := range []struct {
		name, text string
		login      Login
		hidden     bool
	}{
		{"plain", long.Password, long, true},
		{"upper case", strings.ToUpper(long.Password), long, true},
		{"the start", long.Password[:8], long, true},
		{"the end", long.Password[12:], long, true},
		{"base64", base64.StdEncoding.EncodeToString(sent), long, true},
		{"base64 without padding", base64.RawStdEncoding.EncodeToString(sent), long, true},
		{"base64 for a URL", base64.RawURLEncoding.EncodeToString([]byte(long.Password)), long, true},
		{"the end of base64", base64.RawURLEncoding.EncodeToString(sent)[40:], long, true},
		{"base64 in upper case", strings.ToUpper(base64.StdEncoding.EncodeToString(sent)), long, true},
		{"short password", "lamp42", short, true},
		{"short password in base64", base64.RawStdEncoding.EncodeToString([]byte(short.Password)), short, true},
		{"seven characters of a long one", long.Password[:7], long, false},
		{"a part of a short one", "Lamp4", short, false},
		{"no password", "text", Login{User: "alice@example.com"}, false},
	} {
		for _, err := range []error{
			loginError("alice", tc.login, &statusError{text: "a001 NO got <" + tc.text + ">", no: true}),
			loginError("alice", tc.login, &statusError{text: "a001 BAD got <" + tc.text + ">"}),
			authError("alice", tc.login, &textproto.Error{Code: 535, Msg: "5.7.8 got <" + tc.text + ">"}),
			authError("alice", tc.login, &textproto.Error{Code: 454, Msg: "4.7.0 got <" + tc.text + ">"}),
			authError("alice", tc.login, textproto.ProtocolError("short response: got <"+tc.text+">")),
		} {
			if strings.Contains(err.Error(), "got <") == tc.hidden {
				t.Errorf("%s: %v", tc.name, err)
			}
		}
		got := authError("alice", tc.login, &textproto.Error{Code: 535, Msg: tc.text}).Error()
		if !strings.Contains(got, ": 535 ") {
			t.Errorf("%s: no code in %s", tc.name, got)
		}
	}
}

func TestCallsAtTheSameMomentTryARefusedLoginOnce(t *testing.T) {
	slow := func(reply string) func(string) string {
		return func(string) string {
			time.Sleep(50 * time.Millisecond)
			return reply
		}
	}
	for name, sends := range map[string]func(i int) bool{
		"reads": func(int) bool { return false },
		"sends": func(int) bool { return true },
		"both":  func(i int) bool { return i%2 == 0 },
	} {
		t.Run(name, func(t *testing.T) {
			backend, counts := twoServers(t, slow("NO no"), slow("535 no"))
			call := func(i int) error {
				if sends(i) {
					return sendAs(context.Background(), backend, "alice")
				}
				return readAs(context.Background(), backend, "alice")
			}
			for round := range int32(2) {
				for _, err := range together(16, call) {
					if !errors.Is(err, mailbackend.ErrLoginRefused) {
						t.Errorf("err %v", err)
					}
				}
				if counts.total() != round+1 {
					t.Fatalf("round %d: %d logins", round, counts.total())
				}
				// The first after the wait goes alone too.
				endWait(backend)
			}
		})
	}
}

// Every login waits here until all of them have come, so a queue would not end.
func TestAfterAGoodLoginCallsLogInSideBySide(t *testing.T) {
	const calls = 20
	var hold atomic.Bool
	var arrived sync.WaitGroup
	arrived.Add(calls)
	meet := func(reply string) func(string) string {
		return func(string) string {
			if hold.Load() {
				arrived.Done()
				arrived.Wait()
			}
			return reply
		}
	}
	backend, _ := twoServers(t, meet("OK"), meet("235 ok"))
	ctx, cancel := context.WithTimeout(context.Background(), soon)
	defer cancel()
	if err := errors.Join(readAs(ctx, backend, "alice"), sendAs(ctx, backend, "alice")); err != nil {
		t.Fatal(err)
	}
	hold.Store(true)
	for _, err := range together(calls, func(i int) error {
		if i%2 == 0 {
			return sendAs(ctx, backend, "alice")
		}
		return readAs(ctx, backend, "alice")
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// The first login goes alone, and the calls that waited for it then go together.
func TestCallsThatWaitedForAGoodLoginGoOnTogether(t *testing.T) {
	const calls = 20
	var logins atomic.Int32
	var others sync.WaitGroup
	others.Add(calls - 1)
	backend, _ := twoServers(t, func(string) string {
		if logins.Add(1) == 1 {
			time.Sleep(50 * time.Millisecond)
			if n := logins.Load(); n != 1 {
				t.Errorf("%d logins during the first one", n)
			}
			return "OK"
		}
		others.Done()
		others.Wait()
		return "OK"
	}, always("235 ok"))
	ctx, cancel := context.WithTimeout(context.Background(), soon)
	defer cancel()
	for _, err := range together(calls, func(int) error { return readAs(ctx, backend, "alice") }) {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// The password for sending may be refused while the one for reading works.
func TestAGoodLoginForReadingDoesNotOpenTheWayForSends(t *testing.T) {
	backend, counts := twoServers(t, always("OK"), func(string) string {
		time.Sleep(50 * time.Millisecond)
		return "535 no"
	})
	ctx := context.Background()
	if err := readAs(ctx, backend, "alice"); err != nil {
		t.Fatal(err)
	}
	together(8, func(int) error { return sendAs(ctx, backend, "alice") })
	if counts.smtp.Load() != 1 {
		t.Fatalf("%d SMTP logins, want 1", counts.smtp.Load())
	}
}

// An account may be allowed to read and not to send, or the reverse.
func TestARefusalHoldsBackOnlyItsProtocolWhenTheOtherWorks(t *testing.T) {
	for _, tc := range []struct {
		name, login, auth string
		works, refused    func(context.Context, *Backend, string) error
	}{
		{name: "sends refused", login: "OK", auth: "535 no", works: readAs, refused: sendAs},
		{name: "reads refused", login: "NO no", auth: "235 ok", works: sendAs, refused: readAs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, counts := twoServers(t, always(tc.login), always(tc.auth))
			ctx := context.Background()
			// Calls every 2 minutes for 28 minutes: the refused login is tried at 0 and at 16.
			const rounds = 15
			for i := range rounds {
				if err := tc.works(ctx, backend, "alice"); err != nil {
					t.Fatalf("minute %d: %v", 2*i, err)
				}
				for range 2 {
					if err := tc.refused(ctx, backend, "alice"); !errors.Is(err, mailbackend.ErrLoginRefused) {
						t.Fatalf("minute %d: err %v", 2*i, err)
					}
				}
				later(backend, 2*time.Minute)
			}
			if got := counts.total() - rounds; got != 2 {
				t.Fatalf("%d refused logins, want 2", got)
			}
		})
	}
}

// hour makes the calls once each minute for an hour. It returns the minutes in which each
// one worked, and those in which a login was refused.
func hour(t *testing.T, backend *Backend, counts *loginCounts, calls ...func(context.Context, *Backend, string) error) (worked [][]int, refused []int) {
	t.Helper()
	worked = make([][]int, len(calls))
	for minute := range 60 {
		for i, call := range calls {
			before := counts.total()
			err := call(context.Background(), backend, "alice")
			switch {
			case err == nil:
				worked[i] = append(worked[i], minute)
			case !errors.Is(err, mailbackend.ErrLoginRefused):
				t.Fatalf("minute %d: %v", minute, err)
			case counts.total() != before:
				refused = append(refused, minute)
			}
		}
		later(backend, time.Minute)
	}
	return worked, refused
}

// The refused protocol comes first each minute, and no login was good before.
func TestTheProtocolThatWorksGoesFirstAfterTheWait(t *testing.T) {
	for _, tc := range []struct {
		name, login, auth string
		refused, works    func(context.Context, *Backend, string) error
	}{
		{name: "sends refused", login: "OK", auth: "535 no", refused: sendAs, works: readAs},
		{name: "reads refused", login: "NO no", auth: "235 ok", refused: readAs, works: sendAs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, counts := twoServers(t, always(tc.login), always(tc.auth))
			worked, refused := hour(t, backend, counts, tc.refused, tc.works)
			if len(worked[0]) != 0 || len(worked[1]) != 45 || worked[1][0] != 15 {
				t.Errorf("worked in the minutes %v, want each one from 15 on", worked)
			}
			if want := []int{0, 16, 31, 46}; !slices.Equal(refused, want) {
				t.Errorf("refused logins in the minutes %v, want %v", refused, want)
			}
		})
	}
}

func TestARefusedProtocolIsTriedAgainWhenTheOtherIsNotUsed(t *testing.T) {
	for name, call := range map[string]func(context.Context, *Backend, string) error{"sends": sendAs, "reads": readAs} {
		backend, counts := twoServers(t, always("NO no"), always("535 no"))
		if _, refused := hour(t, backend, counts, call); !slices.Equal(refused, []int{0, 30}) {
			t.Errorf("%s: refused logins in the minutes %v, want 0 and 30", name, refused)
		}
	}
}

func TestAWrongPasswordIsTriedOnceIn15MinutesForBothTogether(t *testing.T) {
	backend, counts := twoServers(t, always("NO no"), always("535 no"))
	if _, refused := hour(t, backend, counts, sendAs, readAs); !slices.Equal(refused, []int{0, 15, 30, 45}) {
		t.Errorf("refused logins in the minutes %v, want 0, 15, 30 and 45", refused)
	}
	if counts.imap.Load() != 2 || counts.smtp.Load() != 2 {
		t.Errorf("%d IMAP and %d SMTP logins, want 2 of each", counts.imap.Load(), counts.smtp.Load())
	}
}

// A good login counts for 15 minutes.
func TestARefusalHoldsBackBothWhenTheLastGoodLoginIsOld(t *testing.T) {
	for age, held := range map[time.Duration]bool{refusedWait - time.Minute: false, refusedWait: true} {
		backend, _ := twoServers(t, always("OK"), always("535 no"))
		ctx := context.Background()
		if err := readAs(ctx, backend, "alice"); err != nil {
			t.Fatal(err)
		}
		later(backend, age)
		_ = sendAs(ctx, backend, "alice")
		if err := readAs(ctx, backend, "alice"); errors.Is(err, mailbackend.ErrLoginRefused) != held {
			t.Errorf("good login %s ago: read err %v", age, err)
		}
	}
}

func TestAGoodLoginWithAnotherPasswordDoesNotCount(t *testing.T) {
	backend, counts := twoServers(t, always("OK"), always("535 no"))
	ctx := context.Background()
	if err := readAs(ctx, backend, "alice"); err != nil {
		t.Fatal(err)
	}
	backend.accounts["alice"] = Login{User: "alice@example.com", Password: "hunter2-new"}
	_ = sendAs(ctx, backend, "alice")
	if err := readAs(ctx, backend, "alice"); !errors.Is(err, mailbackend.ErrLoginRefused) || counts.total() != 2 {
		t.Fatalf("err %v after %d logins", err, counts.total())
	}
}

// Sends that are refused side by side do not hold back reads either.
func TestSeveralRefusedSendsDoNotHoldBackReads(t *testing.T) {
	const calls = 4
	var changed atomic.Bool
	var arrived sync.WaitGroup
	arrived.Add(calls)
	backend, counts := twoServers(t, always("OK"), func(string) string {
		if !changed.Load() {
			return "235 ok"
		}
		arrived.Done()
		arrived.Wait()
		return "535 no"
	})
	ctx, cancel := context.WithTimeout(context.Background(), soon)
	defer cancel()
	if err := errors.Join(readAs(ctx, backend, "alice"), sendAs(ctx, backend, "alice")); err != nil {
		t.Fatal(err)
	}
	changed.Store(true)
	together(calls, func(int) error { return sendAs(ctx, backend, "alice") })
	if err := readAs(ctx, backend, "alice"); err != nil || counts.smtp.Load() != calls+1 {
		t.Fatalf("read err %v after %d SMTP logins", err, counts.smtp.Load())
	}
}

func TestAPasswordChangedOnTheServerIsTriedOnceForEachProtocol(t *testing.T) {
	var changed atomic.Bool
	answer := func(good, refused string) func(string) string {
		return func(string) string {
			if changed.Load() {
				time.Sleep(20 * time.Millisecond)
				return refused
			}
			return good
		}
	}
	for name, calls := range map[string][2]func(context.Context, *Backend, string) error{
		"send first": {sendAs, readAs},
		"read first": {readAs, sendAs},
	} {
		changed.Store(false)
		backend, counts := twoServers(t, answer("OK", "NO no"), answer("235 ok", "535 no"))
		ctx := context.Background()
		if err := errors.Join(readAs(ctx, backend, "alice"), sendAs(ctx, backend, "alice")); err != nil {
			t.Fatal(err)
		}
		changed.Store(true)
		_ = calls[0](ctx, backend, "alice")
		for _, err := range together(8, func(int) error { return calls[1](ctx, backend, "alice") }) {
			if !errors.Is(err, mailbackend.ErrLoginRefused) {
				t.Errorf("%s: err %v", name, err)
			}
		}
		// Both are held back now, and after the wait one try is enough.
		for want := int32(4); want <= 5; want++ {
			for _, call := range []func(context.Context, *Backend, string) error{readAs, sendAs} {
				if err := call(ctx, backend, "alice"); !errors.Is(err, mailbackend.ErrLoginRefused) {
					t.Errorf("%s: err %v", name, err)
				}
			}
			if counts.total() != want {
				t.Errorf("%s: %d logins, want %d", name, counts.total(), want)
			}
			later(backend, refusedWait)
		}
	}
}

// A login that began before the refusal of another one does not end what is remembered.
func TestAnEarlierGoodLoginDoesNotEndARefusal(t *testing.T) {
	reached, answer := make(chan struct{}), make(chan struct{})
	backend, counts := twoServers(t, func(string) string {
		close(reached)
		<-answer
		return "OK"
	}, always("535 no"))
	alice := backend.accounts["alice"]
	backend.noteLogin(reading, "alice", alice, nil)
	backend.noteLogin(sending, "alice", alice, nil)
	ctx := context.Background()
	read := make(chan error, 1)
	go func() { read <- readAs(ctx, backend, "alice") }()
	<-reached
	_ = sendAs(ctx, backend, "alice")
	close(answer)
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	if err := sendAs(ctx, backend, "alice"); !errors.Is(err, mailbackend.ErrLoginRefused) || counts.smtp.Load() != 1 {
		t.Fatalf("err %v after %d SMTP logins", err, counts.smtp.Load())
	}
}

func TestMailboxWorkDoesNotHoldUpAnotherLogin(t *testing.T) {
	working, finish := make(chan struct{}), make(chan struct{})
	var reads atomic.Int32
	backend := loginServer(t, func(tag, cmd string) string {
		if strings.HasPrefix(cmd, "STATUS") && reads.Add(1) == 1 {
			close(working)
			<-finish
		}
		return "* STATUS INBOX (UIDVALIDITY 3 UIDNEXT 9)\r\n" + tag + " OK\r\n"
	})
	ctx, cancel := context.WithTimeout(context.Background(), soon)
	defer cancel()
	first := make(chan error, 1)
	go func() { first <- readAs(ctx, backend, "alice") }()
	<-working
	if err := readAs(ctx, backend, "alice"); err != nil {
		t.Fatal(err)
	}
	close(finish)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

// stuckLogin returns a backend on which alice's first login has begun and gets its answer
// when finish is called. reply answers the later ones.
func stuckLogin(t *testing.T, ctx context.Context, reply string) (backend *Backend, counts *loginCounts, first chan error, finish func()) {
	t.Helper()
	reached, answer := make(chan struct{}), make(chan struct{})
	var logins atomic.Int32
	backend, counts = twoServers(t, func(cmd string) string {
		if strings.Contains(cmd, "alice") && logins.Add(1) == 1 {
			close(reached)
			<-answer
		}
		return reply
	}, always("235 ok"))
	finish = sync.OnceFunc(func() { close(answer) })
	first = make(chan error, 1)
	var call sync.WaitGroup
	call.Go(func() { first <- readAs(ctx, backend, "alice") })
	t.Cleanup(func() {
		finish()
		call.Wait()
	})
	<-reached
	return backend, counts, first, finish
}

func TestAWaitingCallEndsWithItsContext(t *testing.T) {
	backend, counts, first, finish := stuckLogin(t, context.Background(), "OK")
	for _, call := range []func(context.Context, *Backend, string) error{readAs, sendAs} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		start := time.Now()
		err := call(ctx, backend, "alice")
		cancel()
		checkLoginError(t, err, `account "alice"`)
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, mailbackend.ErrUnsure) || time.Since(start) > loginWaitLimit/2 {
			t.Fatalf("err %v after %s", err, time.Since(start))
		}
	}
	if counts.total() != 1 {
		t.Fatalf("%d logins, want 1", counts.total())
	}
	finish()
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

func TestASlowLoginDoesNotHoldUpAnotherAccount(t *testing.T) {
	backend, _, _, _ := stuckLogin(t, context.Background(), "OK")
	start := time.Now()
	if err := errors.Join(readAs(context.Background(), backend, "bob"), sendAs(context.Background(), backend, "bob")); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > loginWaitLimit/2 {
		t.Fatalf("took %s", took)
	}
}

// The other calls get the answer of the server. When it gives none in time, the next call
// goes alone.
func TestACancelledLoginIsNotTheAnswerForAnotherCall(t *testing.T) {
	for name, want := range map[string]int32{"answered": 1, "not answered": 2} {
		t.Run(name, func(t *testing.T) {
			if want == 2 {
				setLeftLoginLimit(t, 50*time.Millisecond)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			backend, counts, first, finish := stuckLogin(t, ctx, "NO no")
			time.AfterFunc(50*time.Millisecond, func() {
				cancel()
				if want == 1 {
					time.Sleep(50 * time.Millisecond)
					finish()
				}
			})
			for _, err := range together(8, func(int) error { return readAs(context.Background(), backend, "alice") }) {
				if !errors.Is(err, mailbackend.ErrLoginRefused) || errors.Is(err, context.Canceled) {
					t.Errorf("err %v", err)
				}
			}
			if err := <-first; !errors.Is(err, context.Canceled) {
				t.Fatalf("first err %v", err)
			}
			if counts.total() != want {
				t.Fatalf("%d logins, want %d", counts.total(), want)
			}
		})
	}
}

// eachKind runs test for reads and for sends.
func eachKind(t *testing.T, test func(t *testing.T, call func(context.Context, *Backend, string) error)) {
	t.Run("reads", func(t *testing.T) { test(t, readAs) })
	t.Run("sends", func(t *testing.T) { test(t, sendAs) })
}

// settled waits until no login of the backend is under way.
func settled(t *testing.T, backend *Backend) {
	t.Helper()
	for start := time.Now(); time.Since(start) < soon; time.Sleep(time.Millisecond) {
		backend.mu.Lock()
		n := len(backend.trying)
		backend.mu.Unlock()
		if n == 0 {
			return
		}
	}
	t.Fatal("a login is still under way")
}

func TestARefusalIsRememberedWhenTheCallerDoesNotWaitForIt(t *testing.T) {
	eachKind(t, func(t *testing.T, call func(context.Context, *Backend, string) error) {
		slow := func(reply string) func(string) string {
			return func(string) string {
				time.Sleep(200 * time.Millisecond)
				return reply
			}
		}
		// For a minute after a good login, calls do not wait for each other.
		for _, before := range []bool{false, true} {
			backend, counts := twoServers(t, slow("NO no"), slow("535 no"))
			if before {
				for _, proto := range []protocol{reading, sending} {
					backend.noteLogin(proto, "alice", backend.accounts["alice"], nil)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
			start := time.Now()
			if err := call(ctx, backend, "alice"); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, mailbackend.ErrUnsure) {
				t.Errorf("err %v", err)
			}
			cancel()
			if took := time.Since(start); took > soon {
				t.Errorf("took %s", took)
			}
			settled(t, backend)
			for range 20 {
				ctx, cancel := context.WithTimeout(context.Background(), soon)
				if err := call(ctx, backend, "alice"); !errors.Is(err, mailbackend.ErrLoginRefused) {
					t.Errorf("err %v", err)
				}
				cancel()
			}
			if counts.total() != 1 {
				t.Errorf("good before %t: %d logins, want 1", before, counts.total())
			}
		}
	})
}

// Calls that go side by side and leave keep one login of the account, not one for each call.
func TestOnlyOneLoginGoesOnAfterItsCallerLeft(t *testing.T) {
	const calls = 8
	// So a connection that nobody closes stays open, and the test sees it.
	setLeftLoginLimit(t, 10*time.Minute)
	eachKind(t, func(t *testing.T, call func(context.Context, *Backend, string) error) {
		answer := make(chan struct{})
		var arrived sync.WaitGroup
		arrived.Add(calls)
		hold := func(reply string) func(string) string {
			return func(string) string {
				arrived.Done()
				<-answer
				return reply
			}
		}
		backend, _ := twoServers(t, hold("OK"), hold("235 ok"))
		finish := sync.OnceFunc(func() { close(answer) })
		defer finish()
		var open, dialed atomic.Int32
		backend.dial = countOpen(&open, &dialed)
		for _, proto := range []protocol{reading, sending} {
			backend.noteLogin(proto, "alice", backend.accounts["alice"], nil)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			arrived.Wait()
			cancel()
		}()
		for _, err := range together(calls, func(int) error { return call(ctx, backend, "alice") }) {
			if !errors.Is(err, context.Canceled) {
				t.Errorf("err %v", err)
			}
		}
		waitFor(t, &open, 1)
		// It is good, so it is closed, and the account can be used.
		finish()
		waitFor(t, &open, 0)
		settled(t, backend)
		if dialed.Load() != calls {
			t.Errorf("%d connections, want %d", dialed.Load(), calls)
		}
	})
}

// openConn counts itself out when it is closed.
type openConn struct {
	net.Conn
	closed func()
}

func (c openConn) Close() error {
	c.closed()
	return c.Conn.Close()
}

// countOpen counts in open the connections that are not closed, and in dialed all of them.
func countOpen(open, dialed *atomic.Int32) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		var dialer net.Dialer
		conn, err := dialer.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		open.Add(1)
		dialed.Add(1)
		return openConn{Conn: conn, closed: sync.OnceFunc(func() { open.Add(-1) })}, nil
	}
}

func waitFor(t *testing.T, n *atomic.Int32, want int32) {
	t.Helper()
	for start := time.Now(); n.Load() != want; time.Sleep(time.Millisecond) {
		if time.Since(start) > soon {
			t.Fatalf("%d, want %d", n.Load(), want)
		}
	}
}

func TestAMessageIsNotSentWhenTheCallerLeftDuringTheLogin(t *testing.T) {
	// So a connection that nobody closes stays open, and the test sees it.
	setLeftLoginLimit(t, 10*time.Minute)
	reached, answer := make(chan struct{}), make(chan struct{})
	var seen record
	backend := &Backend{accounts: ada, smtp: fakeSMTPTLS(t, nil, fakeOptions{onAuth: func(string) string {
		close(reached)
		<-answer
		return "235 ok"
	}}, &seen)}
	var open, dialed atomic.Int32
	backend.dial = countOpen(&open, &dialed)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-reached
		cancel()
	}()
	if _, err := backend.Deliver(ctx, outbound()); !errors.Is(err, context.Canceled) || errors.Is(err, mailbackend.ErrUnsure) {
		t.Fatalf("err %v", err)
	}
	close(answer)
	settled(t, backend)
	waitFor(t, &open, 0)
	if strings.Contains(seen.String(), "MAIL") || backend.good[loginKey{"ada", sending}].at.IsZero() {
		t.Fatalf("the server got %s, good logins %v", seen.String(), backend.good)
	}
}

// The refusal takes longer than the wait for the login to the other server.
func TestCallsDoNotLogInTogetherWhenTheFirstLoginIsSlow(t *testing.T) {
	setLoginWaitLimit(t, 50*time.Millisecond)
	for _, tc := range []struct{ login, auth string }{{"NO no", "535 no"}, {"OK", "235 ok"}} {
		var now, most atomic.Int32
		slow := func(reply string) func(string) string {
			return func(string) string {
				if n := now.Add(1); n > most.Load() {
					most.Store(n)
				}
				time.Sleep(300 * time.Millisecond)
				now.Add(-1)
				return reply
			}
		}
		eachKind(t, func(t *testing.T, call func(context.Context, *Backend, string) error) {
			backend, counts := twoServers(t, slow(tc.login), slow(tc.auth))
			errs := together(20, func(int) error { return call(context.Background(), backend, "alice") })
			for _, err := range errs {
				if tc.login == "OK" && err != nil || tc.login != "OK" && !errors.Is(err, mailbackend.ErrLoginRefused) {
					t.Errorf("err %v", err)
				}
			}
			if tc.login != "OK" && counts.total() != 1 {
				t.Errorf("%d refused logins, want 1", counts.total())
			}
		})
		if tc.login == "OK" {
			continue
		}
		// Reads and sends together: one login to each server.
		backend, counts := twoServers(t, slow(tc.login), slow(tc.auth))
		together(20, func(i int) error {
			if i%2 == 0 {
				return sendAs(context.Background(), backend, "alice")
			}
			return readAs(context.Background(), backend, "alice")
		})
		if counts.imap.Load() > 1 || counts.smtp.Load() > 1 {
			t.Errorf("%d IMAP and %d SMTP logins, want at most 1 of each", counts.imap.Load(), counts.smtp.Load())
		}
	}
}

// Two logins go side by side, and the one that began first gets a good answer last.
func TestAnEarlierGoodLoginDoesNotEndARefusalOfTheSameKind(t *testing.T) {
	eachKind(t, func(t *testing.T, call func(context.Context, *Backend, string) error) {
		reached, answer := make(chan struct{}), make(chan struct{})
		var logins atomic.Int32
		reply := func(good, refused string) func(string) string {
			return func(string) string {
				if logins.Add(1) > 1 {
					return refused
				}
				close(reached)
				<-answer
				return good
			}
		}
		backend, counts := twoServers(t, reply("OK", "NO no"), reply("235 ok", "535 no"))
		for _, proto := range []protocol{reading, sending} {
			backend.noteLogin(proto, "alice", backend.accounts["alice"], nil)
		}
		ctx := context.Background()
		first := make(chan error, 1)
		go func() { first <- call(ctx, backend, "alice") }()
		<-reached
		if err := call(ctx, backend, "alice"); !errors.Is(err, mailbackend.ErrLoginRefused) {
			t.Errorf("second err %v", err)
		}
		close(answer)
		if err := <-first; err != nil {
			t.Errorf("first err %v", err)
		}
		if err := call(ctx, backend, "alice"); !errors.Is(err, mailbackend.ErrLoginRefused) || counts.total() != 2 {
			t.Errorf("err %v after %d logins, want 2", err, counts.total())
		}
	})
}

func TestACallThatConnectsDuringARefusalDoesNotTryThePassword(t *testing.T) {
	eachKind(t, func(t *testing.T, call func(context.Context, *Backend, string) error) {
		backend, counts := twoServers(t, always("NO no"), always("535 no"))
		for _, proto := range []protocol{reading, sending} {
			backend.noteLogin(proto, "alice", backend.accounts["alice"], nil)
		}
		connecting, goOn := make(chan struct{}), make(chan struct{})
		var dials, open, dialed atomic.Int32
		dial := countOpen(&open, &dialed)
		backend.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if dials.Add(1) == 1 {
				close(connecting)
				<-goOn
			}
			return dial(ctx, network, addr)
		}
		slow := make(chan error, 1)
		go func() { slow <- call(context.Background(), backend, "alice") }()
		<-connecting
		_ = call(context.Background(), backend, "alice")
		close(goOn)
		if err := <-slow; !errors.Is(err, mailbackend.ErrLoginRefused) || counts.total() != 1 {
			t.Errorf("err %v after %d logins, want 1", err, counts.total())
		}
		waitFor(t, &open, 0)
	})
}

// The calls that wait do not go one after the other, for the full limit each.
func TestAServerThatDoesNotAnswerHoldsTheCallsOnce(t *testing.T) {
	const calls = 8
	hang := func(conn net.Conn) { _, _ = io.Copy(io.Discard, conn) }
	run := func(t *testing.T, most time.Duration) {
		backend := &Backend{imap: listen(t, hang), accounts: map[string]Login{"alice": {User: "alice@example.com", Password: "x"}}}
		start := time.Now()
		for _, err := range together(calls, func(int) error { return readAs(context.Background(), backend, "alice") }) {
			if err == nil || !strings.Contains(err.Error(), "sent nothing for") {
				t.Errorf("err %v", err)
			}
		}
		if took := time.Since(start); took > most {
			t.Errorf("took %s", took)
		}
	}
	t.Run("within the wait", func(t *testing.T) {
		setIdleLimit(t, time.Second)
		run(t, 3*time.Second)
	})
	t.Run("longer than the wait", func(t *testing.T) {
		setIdleLimit(t, time.Second)
		setLoginWaitLimit(t, 100*time.Millisecond)
		run(t, 3*time.Second)
	})
}

func TestAServerThatHangsForSendingDoesNotStopReads(t *testing.T) {
	setLoginWaitLimit(t, 100*time.Millisecond)
	reached, finish := make(chan struct{}), make(chan struct{})
	backend, _ := twoServers(t, always("OK"), func(string) string {
		close(reached)
		<-finish
		return "454 later"
	})
	sent := make(chan error, 1)
	go func() { sent <- sendAs(context.Background(), backend, "alice") }()
	<-reached
	if err := readAs(context.Background(), backend, "alice"); err != nil {
		t.Fatal(err)
	}
	close(finish)
	if err := <-sent; err == nil {
		t.Fatal("no error")
	}
}

func TestAPanicDuringALoginLetsTheNextCallIn(t *testing.T) {
	backend, _ := twoServers(t, always("OK"), always("235 ok"))
	backend.dial = func(context.Context, string, string) (net.Conn, error) { panic("no") }
	if err := readAs(context.Background(), backend, "alice"); err == nil {
		t.Fatal("no error")
	}
	backend.dial = nil
	start := time.Now()
	if err := readAs(context.Background(), backend, "alice"); err != nil || time.Since(start) > loginWaitLimit/2 {
		t.Fatalf("err %v after %s", err, time.Since(start))
	}
}

// Every line starts idleLimit again, so only loginLimit ends such a login.
func TestAServerThatIsSlowWithEveryLineHoldsTheCallsOnce(t *testing.T) {
	const calls = 8
	old := loginLimit
	loginLimit = 500 * time.Millisecond
	t.Cleanup(func() { loginLimit = old })
	trickle := func(first, line string) string {
		return listen(t, func(conn net.Conn) {
			_, _ = io.WriteString(conn, first)
			for {
				if _, err := io.WriteString(conn, line); err != nil {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
	for name, first := range map[string]string{"greeting": "", "login": "* OK ready\r\n"} {
		t.Run(name, func(t *testing.T) {
			backend := &Backend{accounts: map[string]Login{"alice": {User: "alice@example.com", Password: "x"}}}
			backend.imap = trickle(first, "* 1 EXISTS\r\n")
			backend.smtp = trickle(strings.ReplaceAll(first, "* OK", "220"), "220-wait\r\n")
			eachKind(t, func(t *testing.T, call func(context.Context, *Backend, string) error) {
				start := time.Now()
				for _, err := range together(calls, func(int) error { return call(context.Background(), backend, "alice") }) {
					if err == nil || !strings.Contains(err.Error(), "took longer than 0.5s") || errors.Is(err, context.DeadlineExceeded) {
						t.Errorf("err %v", err)
					}
				}
				if took := time.Since(start); took > 3*time.Second {
					t.Errorf("took %s", took)
				}
			})
		})
	}
}

// The password changed right after a good login, and no caller waits for the answer.
func TestCallsThatLeaveDoNotAllTryAPasswordThatChanged(t *testing.T) {
	const calls = 5
	refuse := func(reply string) func(string) string {
		return func(string) string {
			time.Sleep(200 * time.Millisecond)
			return reply
		}
	}
	backend, counts := twoServers(t, refuse("NO no"), refuse("535 no"))
	// Some calls still connect when they leave, and others have sent the password.
	var dials atomic.Int32
	backend.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		time.Sleep(time.Duration(dials.Add(1)%5) * 15 * time.Millisecond)
		var dialer net.Dialer
		return dialer.DialContext(ctx, network, addr)
	}
	for _, proto := range []protocol{reading, sending} {
		backend.noteLogin(proto, "alice", backend.accounts["alice"], nil)
	}
	for range 10 {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
		together(2*calls, func(i int) error {
			if i%2 == 0 {
				return readAs(ctx, backend, "alice")
			}
			return sendAs(ctx, backend, "alice")
		})
		cancel()
	}
	settled(t, backend)
	// Only the calls of the first round went side by side.
	if imap, smtp := counts.imap.Load(), counts.smtp.Load(); imap > calls || smtp > calls {
		t.Errorf("%d and %d logins, want at most %d each", imap, smtp, calls)
	}
}

// A login that still connects when its caller leaves teaches nothing, so it must not take
// the place of one that has sent the password.
func TestALoginThatStillConnectsDoesNotEndOneThatSentThePassword(t *testing.T) {
	eachKind(t, func(t *testing.T, call func(context.Context, *Backend, string) error) {
		reached, answer := make(chan struct{}), make(chan struct{})
		hold := func(reply string) func(string) string {
			var once sync.Once
			return func(string) string {
				once.Do(func() { close(reached) })
				<-answer
				return reply
			}
		}
		backend, counts := twoServers(t, hold("NO no"), hold("535 no"))
		finish := sync.OnceFunc(func() { close(answer) })
		defer finish()
		for _, proto := range []protocol{reading, sending} {
			backend.noteLogin(proto, "alice", backend.accounts["alice"], nil)
		}
		var dials atomic.Int32
		connecting, release := make(chan struct{}), make(chan struct{})
		letGo := sync.OnceFunc(func() { close(release) })
		defer letGo()
		backend.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if dials.Add(1) == 2 {
				close(connecting)
				<-release // it goes on after ctx, as a slow lookup can
				return nil, ctx.Err()
			}
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, addr)
		}
		leave := make([]context.CancelFunc, 2)
		left := make([]chan error, 2)
		for i, ready := range []chan struct{}{reached, connecting} {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			leave[i], left[i] = cancel, make(chan error, 1)
			go func() { left[i] <- call(ctx, backend, "alice") }()
			<-ready
		}
		for _, i := range []int{1, 0} {
			leave[i]()
			if err := <-left[i]; !errors.Is(err, context.Canceled) {
				t.Errorf("err %v", err)
			}
		}
		letGo()
		finish()
		settled(t, backend)
		if err := call(context.Background(), backend, "alice"); !errors.Is(err, mailbackend.ErrLoginRefused) {
			t.Errorf("err %v, want the refusal", err)
		}
		if n := counts.total(); n != 1 {
			t.Errorf("%d logins, want 1", n)
		}
	})
}

// Two contexts end at the limit, and either can be the first.
func TestALoginThatTakesTooLongAlwaysSaysSo(t *testing.T) {
	old := loginLimit
	loginLimit = time.Millisecond
	t.Cleanup(func() { loginLimit = old })
	backend := &Backend{}
	untilTheLimit := func(ctx context.Context) (*boundConn, io.Closer, error) {
		<-ctx.Done()
		return nil, nil, ctx.Err()
	}
	for range 1000 {
		err := backend.logIn(context.Background(), reading, "alice", Login{}, untilTheLimit, nil)
		if err == nil || !strings.Contains(err.Error(), "took longer than") || errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err %v", err)
		}
	}
}
