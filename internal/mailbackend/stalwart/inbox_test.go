// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

func TestCreateInboxAndReadADeliveredMessage(t *testing.T) {
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("auth %s", r.Header.Get("Authorization"))
		}
		names, args := allCalls(t, r.Body)
		methods = append(methods, names...)
		switch names[0] {
		case "x:Account/set":
			account := args[0]["create"].(map[string]any)["a"].(map[string]any)
			if account["name"] != "alice" || account["domainId"] != "dom" {
				t.Errorf("account %v", account)
			}
			roles := account["roles"].(map[string]any)["roleIds"].(map[string]any)
			if roles["inbox-role"] != true {
				t.Errorf("roles %v", roles)
			}
			writeMethods(w, []any{[]any{"x:Account/set", map[string]any{"created": map[string]any{"a": map[string]any{"id": "alice-id"}}}, "a"}})
		case "Identity/get":
			writeMethods(w, []any{[]any{"Identity/get", map[string]any{"list": []any{map[string]any{"id": "ident", "email": "alice@example.com"}}}, "i"}})
		case "Mailbox/get":
			if args[0]["accountId"] != "alice-id" {
				t.Errorf("mailbox account %v", args[0]["accountId"])
			}
			writeMethods(w, []any{[]any{"Mailbox/get", map[string]any{"list": []any{
				map[string]any{"id": "inbox-box", "role": "inbox"},
				map[string]any{"id": "drafts-box", "role": "drafts"},
				map[string]any{"id": "sent-box", "role": "sent"},
			}}, "m"}})
		case "Mailbox/query":
			if args[0]["accountId"] != "alice-id" {
				t.Errorf("mailbox account %v", args[0]["accountId"])
			}
			writeMethods(w, []any{[]any{"Mailbox/query", map[string]any{"ids": []string{"inbox-box"}}, "q"}})
		case "Email/set":
			if len(names) != 2 || names[1] != "EmailSubmission/set" {
				t.Fatalf("send calls %v", names)
			}
			email := args[0]["create"].(map[string]any)["m"].(map[string]any)
			if email["subject"] != "hello" {
				t.Errorf("subject %v", email["subject"])
			}
			boxes := email["mailboxIds"].(map[string]any)
			if boxes["sent-box"] != true {
				t.Errorf("sent mailboxIds %v", boxes)
			}
			keywords := email["keywords"].(map[string]any)
			if keywords["$seen"] != true || keywords["$draft"] != nil {
				t.Errorf("keywords %v", keywords)
			}
			submission := args[1]["create"].(map[string]any)["s"].(map[string]any)
			if submission["emailId"] != "#m" || submission["identityId"] != "ident" {
				t.Errorf("submission %v", submission)
			}
			writeMethods(w, []any{
				[]any{"Email/set", map[string]any{"created": map[string]any{"m": map[string]any{"id": "msg"}}}, "e"},
				[]any{"EmailSubmission/set", map[string]any{"created": map[string]any{"s": map[string]any{"id": "sub"}}}, "s"},
			})
		case "Email/query":
			filter, _ := args[0]["filter"].(map[string]any)
			if filter["inMailbox"] != "inbox-box" {
				t.Errorf("Email/query filter %#v", filter)
			}
			writeMethods(w, []any{[]any{"Email/query", map[string]any{"ids": []string{"msg"}}, "q"}})
		case "Email/get":
			writeMethods(w, []any{[]any{"Email/get", map[string]any{"list": []any{map[string]any{
				"id": "msg", "subject": "hello", "preview": "from Stalwart",
				"htmlBody":   []any{map[string]any{"partId": "1", "type": "text/plain"}},
				"bodyValues": map[string]any{"1": map[string]any{"value": "body"}},
			}}}, "g"}})
		default:
			t.Errorf("methods %v", names)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	client := &Client{BaseURL: srv.URL, APIKey: "key"}
	id, err := CreateInbox(context.Background(), client, InboxInput{DomainID: "dom", RoleID: "inbox-role", Local: "alice"})
	if err != nil || id != "alice-id" {
		t.Fatalf("create %s %v", id, err)
	}
	if _, err := Deliver(context.Background(), client, Delivery{
		AccountID: id,
		From:      "alice@example.com",
		To:        "bob@example.com",
		Subject:   "hello",
		Body:      "body",
	}); err != nil {
		t.Fatal(err)
	}
	messages, err := ListMessages(context.Background(), client, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].Subject != "hello" || messages[0].Preview != "body" {
		t.Fatalf("messages %+v", messages)
	}
	want := "x:Account/set,Identity/get,Mailbox/get,Email/set,EmailSubmission/set,Mailbox/query,Email/query,Email/get,Email/get"
	if strings.Join(methods, ",") != want {
		t.Fatalf("methods %v", methods)
	}
}

func TestDeliverFallsBackToInboxWhenSentMailboxIsMissing(t *testing.T) {
	var usedInbox bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		names, args := allCalls(t, r.Body)
		switch names[0] {
		case "Identity/get":
			writeMethods(w, []any{[]any{"Identity/get", map[string]any{"list": []any{map[string]any{"id": "ident", "email": "alice@example.com"}}}, "i"}})
		case "Mailbox/get":
			writeMethods(w, []any{[]any{"Mailbox/get", map[string]any{"list": []any{
				map[string]any{"id": "inbox-box", "role": "inbox"},
			}}, "m"}})
		case "Email/set":
			email := args[0]["create"].(map[string]any)["m"].(map[string]any)
			boxes := email["mailboxIds"].(map[string]any)
			usedInbox = boxes["inbox-box"] == true
			writeMethods(w, []any{
				[]any{"Email/set", map[string]any{"created": map[string]any{"m": map[string]any{"id": "msg"}}}, "e"},
				[]any{"EmailSubmission/set", map[string]any{"created": map[string]any{"s": map[string]any{"id": "sub"}}}, "s"},
			})
		default:
			t.Errorf("methods %v", names)
		}
	}))
	defer srv.Close()
	if _, err := Deliver(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key"}, Delivery{
		AccountID: "alice-id", From: "alice@example.com", To: "bob@example.com", Subject: "hi", Body: "hi",
	}); err != nil {
		t.Fatal(err)
	}
	if !usedInbox {
		t.Fatal("expected fallback to inbox mailbox when sent and drafts are missing")
	}
}

func TestCreateInboxRefusesAnAddressThatExists(t *testing.T) {
	for _, tc := range []struct {
		notCreated map[string]any
		exists     bool
	}{
		// Stalwart 1.1.1 answers a duplicate name this way, with the existing account's id.
		{map[string]any{"type": "primaryKeyViolation", "properties": []string{"email"}, "objectId": map[string]any{"object": "Account", "id": "d"}}, true},
		{map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "d"}}, true},
		{map[string]any{"type": "invalidProperties", "description": "bad name", "objectId": map[string]any{"id": "d"}}, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeMethods(w, []any{[]any{"x:Account/set", map[string]any{"notCreated": map[string]any{"a": tc.notCreated}}, "a"}})
		}))
		id, err := CreateInbox(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key"}, InboxInput{DomainID: "dom", RoleID: "inbox-role", Local: "operator"})
		srv.Close()
		if id != "" || err == nil {
			t.Fatalf("%v: returned id %q err %v, want no id and an error", tc.notCreated["type"], id, err)
		}
		if errors.Is(err, mailbackend.ErrExists) != tc.exists {
			t.Errorf("%v: err %v, ErrExists want %v", tc.notCreated["type"], err, tc.exists)
		}
	}
}

func allCalls(t *testing.T, body io.Reader) ([]string, []map[string]any) {
	t.Helper()
	var req struct {
		MethodCalls [][]json.RawMessage `json:"methodCalls"`
	}
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(req.MethodCalls))
	args := make([]map[string]any, len(req.MethodCalls))
	for i, call := range req.MethodCalls {
		if err := json.Unmarshal(call[0], &names[i]); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(call[1], &args[i]); err != nil {
			t.Fatal(err)
		}
	}
	return names, args
}

func writeMethods(w http.ResponseWriter, responses []any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": responses})
}

// deliverServer fakes Stalwart for Deliver. send answers the Email/set and
// EmailSubmission/set pair. destroy answers a cleanup Email/set destroy;
// destroyed records the ids Deliver asked to remove.
func deliverServer(t *testing.T, send []any, destroy map[string]any, destroyed *[]string) *httptest.Server {
	t.Helper()
	return submissionServer(t, send, nil, destroy, destroyed)
}

// submissionServer is deliverServer that also answers EmailSubmission/get
// with status. A nil status fails the test when Deliver asks for it.
func submissionServer(t *testing.T, send []any, status map[string]any, destroy map[string]any, destroyed *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		names, args := allCalls(t, r.Body)
		switch names[0] {
		case "Identity/get":
			writeMethods(w, []any{[]any{"Identity/get", map[string]any{"list": []any{map[string]any{"id": "ident", "email": "alice@example.com"}}}, "i"}})
		case "Mailbox/get":
			writeMethods(w, []any{[]any{"Mailbox/get", map[string]any{"list": []any{
				map[string]any{"id": "sent-box", "role": "sent"},
			}}, "m"}})
		case "Email/set":
			ids, ok := args[0]["destroy"].([]any)
			if !ok {
				writeMethods(w, send)
				return
			}
			for _, id := range ids {
				*destroyed = append(*destroyed, id.(string))
			}
			writeMethods(w, []any{[]any{"Email/set", destroy, "e"}})
		case "EmailSubmission/get":
			if status == nil {
				t.Errorf("asked for the submission status of a queued send")
			}
			ids, _ := args[0]["ids"].([]any)
			if len(ids) != 1 || ids[0] != "sub" {
				t.Errorf("submission get ids %v", args[0]["ids"])
			}
			writeMethods(w, []any{[]any{"EmailSubmission/get", status, "g"}})
		default:
			t.Errorf("methods %v", names)
		}
	}))
}

func deliverTo(srv *httptest.Server) error {
	_, err := Deliver(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key"}, Delivery{
		AccountID: "alice-id", From: "alice@example.com", To: "bob@example.com", Subject: "hi", Body: "hi",
	})
	return err
}

var destroyedMsg = map[string]any{"destroyed": []string{"msg"}}

func TestDeliverFailsWhenStalwartDoesNotStoreTheMessage(t *testing.T) {
	var destroyed []string
	srv := deliverServer(t, []any{
		[]any{"Email/set", map[string]any{"notCreated": map[string]any{"m": map[string]any{
			"type": "overQuota", "description": "Quota exceeded",
		}}}, "e"},
		[]any{"EmailSubmission/set", map[string]any{"notCreated": map[string]any{"s": map[string]any{
			"type": "invalidProperties", "description": "emailId #m not found",
		}}}, "s"},
	}, destroyedMsg, &destroyed)
	defer srv.Close()
	err := deliverTo(srv)
	if err == nil || !strings.Contains(err.Error(), "overQuota: Quota exceeded") {
		t.Fatalf("deliver error %v", err)
	}
	if refused := (*mailbackend.RefusedError)(nil); !errors.As(err, &refused) || refused.Type != "overQuota" {
		t.Fatalf("deliver error %v is not a refusal of type overQuota", err)
	}
	if len(destroyed) != 0 {
		t.Fatalf("destroyed %v when nothing was stored", destroyed)
	}
}

func TestDeliverFailsAndRemovesTheCopyWhenSubmissionIsRefused(t *testing.T) {
	var destroyed []string
	srv := deliverServer(t, []any{
		[]any{"Email/set", map[string]any{"created": map[string]any{"m": map[string]any{"id": "msg"}}}, "e"},
		[]any{"EmailSubmission/set", map[string]any{"notCreated": map[string]any{"s": map[string]any{
			"type": "forbiddenFrom", "description": "Sender not allowed",
		}}}, "s"},
	}, destroyedMsg, &destroyed)
	defer srv.Close()
	err := deliverTo(srv)
	if err == nil || !strings.Contains(err.Error(), "forbiddenFrom: Sender not allowed") {
		t.Fatalf("deliver error %v", err)
	}
	if refused := (*mailbackend.RefusedError)(nil); !errors.As(err, &refused) || refused.Type != "forbiddenFrom" {
		t.Fatalf("deliver error %v is not a refusal of type forbiddenFrom", err)
	}
	if strings.Contains(err.Error(), "not removed") {
		t.Fatalf("deliver error %v reports a cleanup failure", err)
	}
	if strings.Join(destroyed, ",") != "msg" {
		t.Fatalf("destroyed %v, want the stored copy", destroyed)
	}
}

func TestDeliverKeepsTheSubmissionErrorWhenCleanupFails(t *testing.T) {
	var destroyed []string
	srv := deliverServer(t, []any{
		[]any{"Email/set", map[string]any{"created": map[string]any{"m": map[string]any{"id": "msg"}}}, "e"},
		[]any{"EmailSubmission/set", map[string]any{"notCreated": map[string]any{"s": map[string]any{
			"type": "forbiddenToSend",
		}}}, "s"},
	}, map[string]any{"notDestroyed": map[string]any{"msg": map[string]any{"type": "forbidden"}}}, &destroyed)
	defer srv.Close()
	err := deliverTo(srv)
	if err == nil || !strings.Contains(err.Error(), "stalwart s: forbiddenToSend") || !strings.Contains(err.Error(), "msg was not removed") {
		t.Fatalf("deliver error %v", err)
	}
}

func TestDeliverFailsWhenTheSubmissionResultIsMissing(t *testing.T) {
	var destroyed []string
	srv := deliverServer(t, []any{
		[]any{"Email/set", map[string]any{"created": map[string]any{"m": map[string]any{"id": "msg"}}}, "e"},
		[]any{"EmailSubmission/set", map[string]any{}, "s"},
	}, destroyedMsg, &destroyed)
	defer srv.Close()
	if err := deliverTo(srv); !errors.Is(err, mailbackend.ErrUnsure) || !strings.Contains(err.Error(), "missing result") {
		t.Fatalf("deliver error %v, want ErrUnsure for a missing result", err)
	}
	if strings.Join(destroyed, ",") != "msg" {
		t.Fatalf("destroyed %v, want the stored copy", destroyed)
	}
}

func submitted(undoStatus any) []any {
	created := map[string]any{"id": "sub"}
	if undoStatus != nil {
		created["undoStatus"] = undoStatus
	}
	return []any{
		[]any{"Email/set", map[string]any{"created": map[string]any{"m": map[string]any{"id": "msg"}}}, "e"},
		[]any{"EmailSubmission/set", map[string]any{"created": map[string]any{"s": created}}, "s"},
	}
}

func TestDeliverFailsAndRemovesTheCopyWhenNothingWasQueued(t *testing.T) {
	var destroyed []string
	status := map[string]any{"list": []any{map[string]any{"id": "sub", "deliveryStatus": map[string]any{
		"bob@example.com": map[string]any{"smtpReply": "452 4.4.5 Rate limit exceeded, try again later.", "delivered": "no", "displayed": "unknown"},
	}}}}
	srv := submissionServer(t, submitted("final"), status, destroyedMsg, &destroyed)
	defer srv.Close()
	err := deliverTo(srv)
	refused := (*mailbackend.RefusedError)(nil)
	if !errors.As(err, &refused) || refused.Type != "notQueued" || refused.Description != "452 4.4.5 Rate limit exceeded, try again later." {
		t.Fatalf("deliver error %v, want a notQueued refusal with the SMTP reply", err)
	}
	if strings.Join(destroyed, ",") != "msg" {
		t.Fatalf("destroyed %v, want the stored copy", destroyed)
	}
}

func TestDeliverNamesNoReasonWhenTheStatusIsUnreadable(t *testing.T) {
	var destroyed []string
	srv := submissionServer(t, submitted("final"), map[string]any{"list": []any{}}, destroyedMsg, &destroyed)
	defer srv.Close()
	err := deliverTo(srv)
	refused := (*mailbackend.RefusedError)(nil)
	if !errors.As(err, &refused) || refused.Description != "the mail server refused every recipient" {
		t.Fatalf("deliver error %v", err)
	}
	if strings.Join(destroyed, ",") != "msg" {
		t.Fatalf("destroyed %v, want the stored copy", destroyed)
	}
}

func TestDeliverSucceedsWhenTheSubmissionIsQueued(t *testing.T) {
	for _, undo := range []any{"pending", nil} {
		var destroyed []string
		srv := submissionServer(t, submitted(undo), nil, destroyedMsg, &destroyed)
		if err := deliverTo(srv); err != nil {
			t.Errorf("undoStatus %v: deliver error %v", undo, err)
		}
		srv.Close()
		if len(destroyed) != 0 {
			t.Errorf("undoStatus %v: destroyed %v", undo, destroyed)
		}
	}
}

// submitHandler fakes Stalwart up to the submission, which submit answers.
func submitHandler(t *testing.T, submit http.HandlerFunc) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		names, _ := allCalls(t, r.Body)
		switch names[0] {
		case "Identity/get":
			writeMethods(w, []any{[]any{"Identity/get", map[string]any{"list": []any{map[string]any{"id": "ident", "email": "alice@example.com"}}}, "i"}})
		case "Mailbox/get":
			writeMethods(w, []any{[]any{"Mailbox/get", map[string]any{"list": []any{map[string]any{"id": "sent-box", "role": "sent"}}}, "m"}})
		default:
			submit(w, r)
		}
	}
}

func TestDeliverSaysWhenTheMessageMayBeTaken(t *testing.T) {
	problem := func(id, kind string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			writeMethods(w, []any{[]any{"error", map[string]any{"type": kind}, id}})
		}
	}
	// stored answers that the message was stored and the submission failed.
	stored := func(kind string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			writeMethods(w, []any{
				[]any{"Email/set", map[string]any{"created": map[string]any{"m": map[string]any{"id": "e1"}}}, "e"},
				[]any{"error", map[string]any{"type": kind}, "s"},
			})
		}
	}
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}
	cases := []struct {
		name   string
		submit http.HandlerFunc
		unsure bool
	}{
		{"connection closed", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, true},
		{"answer cut off", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			_, _ = io.WriteString(w, "{")
		}, true},
		{"not JSON", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }, true},
		{"server error", status(http.StatusBadGateway), true},
		{"partial failure", problem("s", "serverPartialFail"), true},
		{"submission failed", stored("serverFail"), true},
		{"submission unavailable", stored("serverUnavailable"), true},
		{"submission error without a type", stored(""), true},
		{"store failed in part", problem("e", "serverPartialFail"), true},
		{"store refused", problem("e", "serverFail"), false},
		{"sign-in refused", status(http.StatusUnauthorized), false},
		{"busy", status(http.StatusTooManyRequests), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(submitHandler(t, tc.submit))
			defer srv.Close()
			err := deliverTo(srv)
			if err == nil || errors.Is(err, mailbackend.ErrUnsure) != tc.unsure {
				t.Fatalf("deliver error %v, want ErrUnsure %v", err, tc.unsure)
			}
		})
	}
}

// droppedAt is a transport that cannot connect once the submission starts.
type droppedAt struct{ submit bool }

func (d *droppedAt) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	if strings.Contains(string(body), "EmailSubmission/set") {
		d.submit = true
		return nil, errors.New("connection refused")
	}
	return http.DefaultTransport.RoundTrip(r)
}

func TestDeliverIsSureWhenItCannotConnect(t *testing.T) {
	srv := httptest.NewServer(submitHandler(t, func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	dropped := &droppedAt{}
	_, err := Deliver(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key", HTTP: &http.Client{Transport: dropped}}, Delivery{
		AccountID: "alice-id", From: "alice@example.com", To: "bob@example.com", Subject: "hi", Body: "hi",
	})
	if !dropped.submit || err == nil || errors.Is(err, mailbackend.ErrUnsure) {
		t.Fatalf("submission tried %v, deliver error %v, want an error that is not ErrUnsure", dropped.submit, err)
	}
}

func TestDeliverStopsWaitingForTheSubmission(t *testing.T) {
	old := submitTimeout
	submitTimeout = 50 * time.Millisecond
	defer func() { submitTimeout = old }()
	release := make(chan struct{})
	srv := httptest.NewServer(submitHandler(t, func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	if err := deliverTo(srv); !errors.Is(err, mailbackend.ErrUnsure) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deliver error %v, want ErrUnsure after the time limit", err)
	}
}

func TestCreateInboxRefusesABadNameWithoutCallingTheServer(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, args := allCalls(t, r.Body)
		create := args[0]["create"].(map[string]any)["a"].(map[string]any)
		writeMethods(w, []any{[]any{"x:Account/set", map[string]any{"created": map[string]any{"a": map[string]any{"id": "id-" + create["name"].(string)}}}, "a"}})
	}))
	defer srv.Close()
	client := &Client{BaseURL: srv.URL, APIKey: "key"}
	for _, name := range []string{"alice@example.com", "", "  ", "a b", "a/b", "a\tb", "a\nb", "a\x00b", ".dot", "dot.", "a..b", "a\u200bb", "a+b", "+a", "a+"} {
		_, err := CreateInbox(context.Background(), client, InboxInput{DomainID: "dom", RoleID: "role", Local: name})
		if !errors.Is(err, mailbackend.ErrInvalid) {
			t.Errorf("name %q: error %v, want mailbackend.ErrInvalid", name, err)
		}
	}
	if requests != 0 {
		t.Fatalf("%d requests for refused names, want 0", requests)
	}
	for name, want := range map[string]string{"a.b": "id-a.b", "a-b": "id-a-b", "a!b": "id-a!b", "a'b": "id-a'b", "a`b": "id-a`b", "ü": "id-ü", "jörg": "id-jörg", "борис": "id-борис", "名前": "id-名前", "٣٤": "id-٣٤", "UPPER": "id-upper"} {
		id, err := CreateInbox(context.Background(), client, InboxInput{DomainID: "dom", RoleID: "role", Local: name})
		if err != nil || id != want {
			t.Errorf("name %q: id %q error %v, want %q", name, id, err, want)
		}
	}
}

func TestCreateInboxRefusesANameOver64Bytes(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, args := allCalls(t, r.Body)
		create := args[0]["create"].(map[string]any)["a"].(map[string]any)
		writeMethods(w, []any{[]any{"x:Account/set", map[string]any{"created": map[string]any{"a": map[string]any{"id": "id-" + create["name"].(string)}}}, "a"}})
	}))
	defer srv.Close()
	client := &Client{BaseURL: srv.URL, APIKey: "key"}
	for _, name := range []string{strings.Repeat("a", 64), strings.Repeat("ü", 32)} {
		if _, err := CreateInbox(context.Background(), client, InboxInput{DomainID: "dom", RoleID: "role", Local: name}); err != nil {
			t.Errorf("%d-byte name: %v", len(name), err)
		}
	}
	if requests != 2 {
		t.Fatalf("%d requests for allowed names, want 2", requests)
	}
	for _, name := range []string{strings.Repeat("a", 65), strings.Repeat("ü", 33)} {
		_, err := CreateInbox(context.Background(), client, InboxInput{DomainID: "dom", RoleID: "role", Local: name})
		if !errors.Is(err, mailbackend.ErrInvalid) {
			t.Errorf("%d-byte name: error %v, want mailbackend.ErrInvalid", len(name), err)
		}
	}
	if requests != 2 {
		t.Fatalf("%d requests after refused names, want 2", requests-2)
	}
}

func TestCleanLocalSaysWhy(t *testing.T) {
	for name, want := range map[string]string{
		"alice@example.com":      `inbox name "alice@example.com" may not hold @, /, a space, or a control character`,
		"":                       "inbox name may not be empty",
		".dot":                   `inbox name ".dot" may not start or end with a dot or hold two dots in a row`,
		"a\nb":                   `inbox name "a\nb" may not hold @, /, a space, or a control character`,
		"a\u200bb":               `inbox name "a\u200bb" may hold only letters, digits, dots, and the symbols !#$%&'*-=?^_{|}~` + "`, not U+200B",
		"a\ufeffb":               `inbox name "a\ufeffb" may hold only letters, digits, dots, and the symbols !#$%&'*-=?^_{|}~` + "`, not U+FEFF",
		"a\u00adb":               `inbox name "a\u00adb" may hold only letters, digits, dots, and the symbols !#$%&'*-=?^_{|}~` + "`, not U+00AD",
		`a"b`:                    `inbox name "a\"b" may hold only letters, digits, dots, and the symbols !#$%&'*-=?^_{|}~` + "`, not U+0022",
		"a+b":                    `inbox name "a+b" may hold only letters, digits, dots, and the symbols !#$%&'*-=?^_{|}~` + "`, not U+002B",
		"a,b":                    `inbox name "a,b" may hold only letters, digits, dots, and the symbols !#$%&'*-=?^_{|}~` + "`, not U+002C",
		"a\U0001F600b":           `inbox name "a😀b" may hold only letters, digits, dots, and the symbols !#$%&'*-=?^_{|}~` + "`, not U+1F600",
		"\u0301":                 `inbox name "́" may hold only letters, digits, dots, and the symbols !#$%&'*-=?^_{|}~` + "`, not U+0301",
		strings.Repeat("a", 300): "inbox name is 300 bytes long, the limit is 64",
		strings.Repeat("ü", 33):  "inbox name is 66 bytes long, the limit is 64",
	} {
		_, err := cleanLocal(name)
		if err == nil || !strings.HasSuffix(err.Error(), want) || !errors.Is(err, mailbackend.ErrInvalid) {
			t.Errorf("name %q: error %v, want ending %q wrapping ErrInvalid", name, err, want)
		}
	}
	for name, want := range map[string]string{"UPPER": "upper", "a.b": "a.b", "a`b": "a`b", "ü": "ü"} {
		got, err := cleanLocal(name)
		if err != nil || got != want {
			t.Errorf("name %q: %q, %v, want %q", name, got, err, want)
		}
	}
}

// A refusal as invalidPatch is a bad name, 400 for the caller. A refusal of
// another type stays a RefusedError.
func TestCreateInboxMapsAnInvalidPatchRefusalToErrInvalid(t *testing.T) {
	for _, tc := range []struct {
		typ     string
		invalid bool
	}{{"invalidPatch", true}, {"forbidden", false}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeMethods(w, []any{[]any{"x:Account/set", map[string]any{"notCreated": map[string]any{"a": map[string]any{"type": tc.typ, "description": "Invalid email local part"}}}, "a"}})
		}))
		_, err := CreateInbox(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key"}, InboxInput{DomainID: "dom", RoleID: "role", Local: "alice"})
		srv.Close()
		var refused *mailbackend.RefusedError
		if errors.Is(err, mailbackend.ErrInvalid) != tc.invalid || errors.As(err, &refused) == tc.invalid {
			t.Errorf("%s: err %v, ErrInvalid want %v", tc.typ, err, tc.invalid)
		}
		if tc.invalid && !strings.Contains(err.Error(), "invalidPatch: Invalid email local part") {
			t.Errorf("%s: err %v lost the server's reason", tc.typ, err)
		}
	}
}
