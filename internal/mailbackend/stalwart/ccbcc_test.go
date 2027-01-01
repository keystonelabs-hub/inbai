// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// copied is a message to bob, with cat in cc, and dan and eve in bcc.
var copied = mailbackend.Outbound{
	AccountID: "alice-id", From: "alice@example.com", To: "bob@example.com",
	Cc: []string{"cat@example.com"}, Bcc: []string{"dan@example.com", "Eve@example.com"}, Subject: "hi", Body: "hi",
}

// sendCopied sends msg through a fake Stalwart. get answers EmailSubmission/get.
func sendCopied(t *testing.T, msg mailbackend.Outbound, undoStatus string, get http.HandlerFunc) ([]mailbackend.Refusal, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body bytes.Buffer
		_, _ = body.ReadFrom(r.Body)
		raw := body.String()
		switch {
		case strings.Contains(raw, `"Identity/get"`):
			writeMethods(w, []any{[]any{"Identity/get", map[string]any{"list": []any{map[string]any{"id": "ident", "email": "alice@example.com"}}}, "i"}})
		case strings.Contains(raw, `"Mailbox/get"`):
			writeMethods(w, []any{[]any{"Mailbox/get", map[string]any{"list": []any{map[string]any{"id": "sent-box", "role": "sent"}}}, "m"}})
		case strings.Contains(raw, `"EmailSubmission/set"`):
			writeMethods(w, submitted(undoStatus))
		case strings.Contains(raw, `"EmailSubmission/get"`):
			get(w, r)
		case strings.Contains(raw, `"destroy"`):
			writeMethods(w, []any{[]any{"Email/set", destroyedMsg, "e"}})
		default:
			t.Errorf("unexpected call %s", raw)
		}
	}))
	defer srv.Close()
	return Mail{Client: &Client{BaseURL: srv.URL, APIKey: "key"}}.Deliver(context.Background(), msg)
}

// statusOf answers EmailSubmission/get with the status of each address. undoStatus is what
// Stalwart can say after a send that went out, and must not matter.
func statusOf(status map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeMethods(w, []any{[]any{"EmailSubmission/get", map[string]any{"list": []any{map[string]any{
			"id": "sub", "undoStatus": "final", "deliveryStatus": status,
		}}}, "g"}})
	}
}

func recorded(delivered, reply string) map[string]any {
	return map[string]any{"delivered": delivered, "smtpReply": reply, "displayed": "unknown"}
}

// logs collects what slog's default logger writes during the test.
func logs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &out
}

func TestDeliverPutsBccInTheEnvelopeOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		cc, bcc  []string
		wantCc   any
		envelope []any
	}{
		"both": {copied.Cc, copied.Bcc, emailAddresses(copied.Cc), emailAddresses([]string{"bob@example.com", "cat@example.com", "dan@example.com", "Eve@example.com"})},
		"bcc":  {nil, []string{"dan@example.com"}, nil, emailAddresses([]string{"bob@example.com", "dan@example.com"})},
		"none": {nil, nil, nil, emailAddresses([]string{"bob@example.com"})},
	} {
		t.Run(name, func(t *testing.T) {
			var email, envelope map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				names, args := allCalls(t, r.Body)
				switch names[0] {
				case "Identity/get":
					writeMethods(w, []any{[]any{"Identity/get", map[string]any{"list": []any{map[string]any{"id": "ident", "email": "alice@example.com"}}}, "i"}})
				case "Mailbox/get":
					writeMethods(w, []any{[]any{"Mailbox/get", map[string]any{"list": []any{map[string]any{"id": "sent-box", "role": "sent"}}}, "m"}})
				case "EmailSubmission/get":
					statusOf(nil)(w, r)
				default:
					email = args[0]["create"].(map[string]any)["m"].(map[string]any)
					envelope = args[1]["create"].(map[string]any)["s"].(map[string]any)["envelope"].(map[string]any)
					writeMethods(w, submitted("pending"))
				}
			}))
			defer srv.Close()
			msg := copied
			msg.Cc, msg.Bcc = tc.cc, tc.bcc
			if _, err := (Mail{Client: &Client{BaseURL: srv.URL, APIKey: "key"}}).Deliver(context.Background(), msg); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(envelope["rcptTo"], tc.envelope) {
				t.Errorf("rcptTo %v, want %v", envelope["rcptTo"], tc.envelope)
			}
			if got := email["cc"]; !reflect.DeepEqual(got, tc.wantCc) && (got != nil || tc.wantCc != nil) {
				t.Errorf("cc %v, want %v", got, tc.wantCc)
			}
			raw, err := json.Marshal(email)
			if err != nil {
				t.Fatal(err)
			}
			for _, secret := range append([]string{"bcc"}, tc.bcc...) {
				if strings.Contains(strings.ToLower(string(raw)), strings.ToLower(secret)) {
					t.Errorf("the email holds %q: %s", secret, raw)
				}
			}
		})
	}
}

func TestDeliverReturnsTheRecipientsTheServerRefused(t *testing.T) {
	out := logs(t)
	refused, err := sendCopied(t, copied, "pending", statusOf(map[string]any{
		"eve@example.com":     recorded("no", "550 5.1.1 Mailbox does not exist.\r\nSee\x00 \u2028https://example.com"),
		"dan@example.com":     recorded("queued", "250 2.1.5 Queued"),
		"cat@example.com":     recorded("no", strings.Repeat("å", 400)),
		"bob@example.com":     recorded("yes", "250 2.1.5 Delivered"),
		"mallory@example.com": recorded("no", "550 not one of ours"),
	}))
	if err != nil || len(refused) != 2 || refused[0].Address != "cat@example.com" ||
		refused[1] != (mailbackend.Refusal{Address: "Eve@example.com", Reason: "550 5.1.1 Mailbox does not exist. See https://example.com"}) {
		t.Fatalf("refused %q err %v", refused, err)
	}
	if reason := refused[0].Reason; !utf8.ValidString(reason) || !strings.HasSuffix(reason, "å...") || len(reason) > 303 {
		t.Errorf("long reason %q", reason)
	}
	if refused, err := sendCopied(t, copied, "pending", statusOf(map[string]any{
		"bob@example.com": recorded("no", ""), "cat@example.com": recorded("queued", "250"), "dan@example.com": recorded("unknown", "250"), "eve@example.com": recorded("yes", "250"),
	})); err != nil || len(refused) != 1 || refused[0] != (mailbackend.Refusal{Address: "bob@example.com", Reason: "the mail server gave no reason"}) {
		t.Errorf("without a reply: refused %q err %v", refused, err)
	}
	if out.Len() != 0 {
		t.Errorf("logged %s", out)
	}
}

func TestDeliverToOneRecipientDoesNotAskForTheStatus(t *testing.T) {
	msg := copied
	msg.Cc, msg.Bcc = nil, nil
	refused, err := sendCopied(t, msg, "pending", func(http.ResponseWriter, *http.Request) {
		t.Error("asked for the status of a send to one recipient")
	})
	if err != nil || refused != nil {
		t.Fatalf("refused %v err %v", refused, err)
	}
}

func TestDeliverIsASuccessWhenTheStatusIsUnclear(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	list := func(value any) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			writeMethods(w, []any{[]any{"EmailSubmission/get", map[string]any{"list": value}, "g"}})
		}
	}
	for name, tc := range map[string]struct {
		get  http.HandlerFunc
		want int // recipients known to be refused all the same
	}{
		"connection closed": {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, 0},
		"server error":      {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }, 0},
		"busy":              {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }, 0},
		"method error": {func(w http.ResponseWriter, _ *http.Request) {
			writeMethods(w, []any{[]any{"error", map[string]any{"type": "serverFail", "description": "dan@example.com failed"}, "g"}})
		}, 0},
		"no answer": {func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}, 0},
		"no submission":   {list([]any{}), 0},
		"no status":       {statusOf(nil), 0},
		"another shape":   {list([]any{map[string]any{"deliveryStatus": map[string]any{"dan@example.com": map[string]any{"delivered": 1}}}}), 0},
		"one is missing":  {statusOf(map[string]any{"bob@example.com": recorded("queued", "250"), "cat@example.com": recorded("queued", "250"), "dan@example.com": recorded("no", "550")}), 1},
		"no delivered":    {statusOf(map[string]any{"bob@example.com": map[string]any{}, "cat@example.com": map[string]any{}, "dan@example.com": map[string]any{}, "eve@example.com": map[string]any{}}), 0},
		"other addresses": {statusOf(map[string]any{"mallory@example.com": recorded("no", "550")}), 0},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "no answer" {
				old := statusTimeout
				statusTimeout = 50 * time.Millisecond
				defer func() { statusTimeout = old }()
			}
			out := logs(t)
			start := time.Now()
			refused, err := sendCopied(t, copied, "pending", tc.get)
			if err != nil || len(refused) != tc.want {
				t.Fatalf("refused %v err %v, want a success with %d", refused, err, tc.want)
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("took %v", took)
			}
			if got := out.String(); strings.Count(got, "level=WARN") != 1 || !strings.Contains(got, "inbox=alice-id") || strings.Contains(got, "@") {
				t.Errorf("logged %q, want one warning without an address", got)
			}
		})
	}
}

func TestDeliverNamesEveryRecipientWhenAllAreRefused(t *testing.T) {
	refused, err := sendCopied(t, copied, "final", statusOf(map[string]any{
		"eve@example.com": recorded("no", "550 4"), "dan@example.com": recorded("no", "550 3"),
		"bob@example.com": recorded("no", "550 1"), "cat@example.com": recorded("no", "550 2"),
	}))
	refusal := (*mailbackend.RefusedError)(nil)
	if refused != nil || !errors.As(err, &refusal) || errors.Is(err, mailbackend.ErrUnsure) || strings.Contains(err.Error(), "not removed") {
		t.Fatalf("refused %v err %v", refused, err)
	}
	if want := "notQueued: bob@example.com: 550 1; cat@example.com: 550 2; dan@example.com: 550 3; Eve@example.com: 550 4"; refusal.Reason() != want {
		t.Errorf("reason %q, want %q", refusal.Reason(), want)
	}
	if want := "stalwart did not queue the message: notQueued (550), for an email to 4 recipients"; err.Error() != want {
		t.Errorf("error %q, want %q", err, want)
	}
}

func TestNotQueuedReasonIsBounded(t *testing.T) {
	var statuses []recipientStatus
	for i := range 50 {
		statuses = append(statuses, recipientStatus{fmt.Sprintf("r%d@example.com", i), "no", strings.Repeat("x", 2000)})
	}
	got := notQueued(statuses, len(statuses)).Reason()
	if !strings.HasPrefix(got, "notQueued: r0@example.com: xxx") || !strings.HasSuffix(got, "; and 45 more") || len(got) > 2000 {
		t.Errorf("%d bytes: %s", len(got), got)
	}
}
