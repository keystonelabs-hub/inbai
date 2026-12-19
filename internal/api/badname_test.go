// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// badNameMail is a mail backend that refuses a name the way the Stalwart
// backend does: with an error that wraps mailbackend.ErrInvalid.
type badNameMail struct {
	*fakeMail
	calls int
}

func badName(local string) error {
	if len(local) > 64 {
		return fmt.Errorf("%w: inbox name is %d bytes long, the limit is 64", mailbackend.ErrInvalid, len(local))
	}
	if strings.HasPrefix(local, ".") {
		return fmt.Errorf("%w: inbox name %q may not start or end with a dot or hold two dots in a row", mailbackend.ErrInvalid, local)
	}
	if strings.ContainsRune(local, '\u200b') {
		return fmt.Errorf("%w: inbox name %q may hold only letters, digits, dots, and the symbols !#$%%&'*+-=?^_{|}~`, not U+200B", mailbackend.ErrInvalid, local)
	}
	return nil
}

func (m *badNameMail) CreateInbox(ctx context.Context, spec mailbackend.InboxSpec) (string, error) {
	m.calls++
	if err := badName(spec.Local); err != nil {
		return "", err
	}
	return m.fakeMail.CreateInbox(ctx, spec)
}

func (m *badNameMail) CreateInboxes(ctx context.Context, specs []mailbackend.InboxSpec) ([]string, error) {
	m.calls++
	for _, spec := range specs {
		if err := badName(spec.Local); err != nil {
			return nil, err
		}
	}
	return m.fakeMail.CreateInboxes(ctx, specs)
}

const dotDetail = `invalid mail backend input: inbox name ".dot" may not start or end with a dot or hold two dots in a row`

type problemBody struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

func badNameServer(mail mailbackend.Backend) *httptest.Server {
	return httptest.NewServer((&Server{
		Service: service.New(mail),
		Token:   "operator-token",
		Domain:  "example.com",
	}).Handler())
}

func TestBadInboxNameIsBadRequestOverRESTAndMCP(t *testing.T) {
	srv := badNameServer(&badNameMail{fakeMail: &fakeMail{id: "id"}})
	defer srv.Close()

	res := operatorJSON(t, srv.URL, http.MethodPost, "/v1/inboxes", `{"localPart":".dot"}`)
	var problem problemBody
	status := res.StatusCode
	mustJSON(t, res, &problem)
	if status != http.StatusBadRequest || problem.Title != "Bad request" || problem.Detail != dotDetail {
		t.Fatalf("create: %d %+v", status, problem)
	}
	text, isErr := callTool(t, srv.URL, "operator-token", "create_inbox", `{"name":".dot"}`)
	if !isErr || text != dotDetail {
		t.Fatalf("create_inbox: error %v text %q", isErr, text)
	}
}

// A refused create gives the Idempotency-Key back, so a repeat is refused
// again and is not "still in progress".
func TestBadInboxNameGivesTheKeyBack(t *testing.T) {
	mail := &badNameMail{fakeMail: &fakeMail{id: "id"}}
	handler := (&Server{Service: service.New(mail), Token: "operator-token", Domain: "example.com"}).Handler()
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/v1/inboxes", strings.NewReader(`{"localPart":".dot"}`))
		req.Header.Set("Authorization", "Bearer operator-token")
		req.Header.Set("Idempotency-Key", "bad-name-key")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var problem problemBody
		if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil || rec.Code != http.StatusBadRequest || problem.Detail != dotDetail {
			t.Fatalf("attempt %d: %d %s", i+1, rec.Code, rec.Body.String())
		}
	}
	if mail.calls != 2 {
		t.Fatalf("the backend was called %d times, want 2", mail.calls)
	}
}

// The service checks a generate prefix for @, / and spaces only. A leading dot
// reaches the backend, whose refusal is a 400.
func TestGenerateWithABadPrefixIsBadRequest(t *testing.T) {
	srv := badNameServer(&badNameMail{fakeMail: &fakeMail{id: "id"}})
	defer srv.Close()
	res := operatorJSON(t, srv.URL, http.MethodPost, "/v1/inboxes/generate", `{"prefix":".a","count":1}`)
	var problem problemBody
	status := res.StatusCode
	mustJSON(t, res, &problem)
	if status != http.StatusBadRequest || problem.Title != "Bad request" || !strings.Contains(problem.Detail, "inbox name") {
		t.Fatalf("generate: %d %+v", status, problem)
	}
}

func TestLongInboxNameIsBadRequestOverRESTAndMCP(t *testing.T) {
	srv := badNameServer(&badNameMail{fakeMail: &fakeMail{id: "id"}})
	defer srv.Close()
	const want = "invalid mail backend input: inbox name is 70 bytes long, the limit is 64"
	name := strings.Repeat("a", 70)
	res := operatorJSON(t, srv.URL, http.MethodPost, "/v1/inboxes", `{"localPart":"`+name+`"}`)
	var problem problemBody
	status := res.StatusCode
	mustJSON(t, res, &problem)
	if status != http.StatusBadRequest || problem.Title != "Bad request" || problem.Detail != want {
		t.Fatalf("create: %d %+v", status, problem)
	}
	text, isErr := callTool(t, srv.URL, "operator-token", "create_inbox", `{"name":"`+name+`"}`)
	if !isErr || text != want {
		t.Fatalf("create_inbox: error %v text %q", isErr, text)
	}
}

// The name of a generated inbox is the prefix plus five digits.
func TestGenerateWithALongPrefixIsBadRequest(t *testing.T) {
	srv := badNameServer(&badNameMail{fakeMail: &fakeMail{id: "id"}})
	defer srv.Close()
	res := operatorJSON(t, srv.URL, http.MethodPost, "/v1/inboxes/generate", `{"prefix":"`+strings.Repeat("a", 60)+`","count":1}`)
	var problem problemBody
	status := res.StatusCode
	mustJSON(t, res, &problem)
	const want = "invalid mail backend input: inbox name is 65 bytes long, the limit is 64"
	if status != http.StatusBadRequest || problem.Detail != want {
		t.Fatalf("generate: %d %+v", status, problem)
	}
}

// A search query with a line break is refused by the IMAP backend with
// mailbackend.ErrInvalid, which is now a 400.
type badQueryMail struct{ *fakeMail }

func (badQueryMail) Search(context.Context, string, string, mailbackend.Page) ([]mailbackend.Message, string, error) {
	return nil, "", fmt.Errorf("%w: imap argument holds a line break or NUL", mailbackend.ErrInvalid)
}

func TestSearchQueryTheBackendRefusesIsBadRequest(t *testing.T) {
	srv := badNameServer(badQueryMail{&fakeMail{id: "id"}})
	defer srv.Close()
	res := operatorJSON(t, srv.URL, http.MethodGet, "/v1/inboxes/alice-id/messages?q=a%0Ab", "")
	var problem problemBody
	status := res.StatusCode
	mustJSON(t, res, &problem)
	if status != http.StatusBadRequest || problem.Detail != "invalid mail backend input: imap argument holds a line break or NUL" {
		t.Fatalf("search: %d %+v", status, problem)
	}
}

// A zero-width space in a name is a 400 with the reason, on create and on
// generate. The service passes it on and the backend refuses it.
func TestZeroWidthInboxNameIsBadRequest(t *testing.T) {
	srv := badNameServer(&badNameMail{fakeMail: &fakeMail{id: "id"}})
	defer srv.Close()
	for path, body := range map[string]string{
		"/v1/inboxes":          `{"localPart":"a\u200bb"}`,
		"/v1/inboxes/generate": `{"prefix":"a\u200bb","count":1}`,
	} {
		res := operatorJSON(t, srv.URL, http.MethodPost, path, body)
		var problem problemBody
		status := res.StatusCode
		mustJSON(t, res, &problem)
		if status != http.StatusBadRequest || problem.Title != "Bad request" || !strings.Contains(problem.Detail, `not U+200B`) || !strings.Contains(problem.Detail, `\u200b`) {
			t.Errorf("%s: %d %+v", path, status, problem)
		}
	}
}
