// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

func TestInboxCreateThenListAndSend(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer operator-token" {
			t.Errorf("authorization %q", r.Header.Get("Authorization"))
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		paths = append(paths, r.Method+" "+r.URL.Path)
		defer func() { _ = r.Body.Close() }()
		raw, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/inboxes":
			if !strings.Contains(string(raw), `"localPart":"alice"`) {
				t.Errorf("create body %s", raw)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"alice-id","address":"alice@example.com"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/messages"):
			if !strings.Contains(string(raw), `"subject":"hello"`) {
				t.Errorf("send body %s", raw)
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"submitted"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/inboxes/alice-id/messages":
			_, _ = w.Write([]byte(`{"messages":[{"id":"m","subject":"hello","preview":"body"}]}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	path := writeOperatorConfig(t, srv.URL)
	env := func(key string) string {
		if key == "INBAI_OPERATOR_TOKEN" {
			return "operator-token"
		}
		return ""
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"inbox", "create", "--config", path, "Alice"}, &stdout, &stderr, env); code != 0 {
		t.Fatalf("create exit %d stderr %s", code, stderr.String())
	}
	if stdout.String() != "Created alice@example.com\n" {
		t.Fatalf("stdout %q", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"message", "send", "--config", path, "--from", "alice@example.com", "--to", "bob@example.com", "--subject", "hello", "--body", "body"}, &stdout, &stderr, env); code != 0 {
		t.Fatalf("send exit %d stderr %s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"message", "list", "--config", path, "--json", "alice@example.com"}, &stdout, &stderr, env); code != 0 {
		t.Fatalf("list exit %d stderr %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"subject":"hello"`) {
		t.Fatalf("list stdout %s", stdout.String())
	}
	joined := strings.Join(paths, ",")
	for _, want := range []string{"POST /v1/inboxes", "POST /v1/inboxes/alice-id/messages", "GET /v1/inboxes/alice-id/messages"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("paths %s missing %s", joined, want)
		}
	}
}

func TestInboxGeneratePollsAJob(t *testing.T) {
	var jobs int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/inboxes/generate":
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"jobId":"job-1","status":"running"}`))
		case "/v1/jobs/job-1":
			jobs++
			if jobs == 1 {
				_, _ = w.Write([]byte(`{"id":"job-1","status":"running","total":2,"created":1}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"job-1","status":"done","total":2,"created":2,"inboxes":[{"id":"id-0","address":"u00000@example.com"},{"id":"id-1","address":"u00001@example.com"}]}`))
		default:
			http.Error(w, "unexpected", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	path := writeOperatorConfig(t, srv.URL)
	var stdout, stderr bytes.Buffer
	code := run([]string{"inbox", "generate", "--config", path, "--count", "2"}, &stdout, &stderr, func(key string) string {
		if key == "INBAI_OPERATOR_TOKEN" {
			return "operator-token"
		}
		return ""
	})
	if code != 0 {
		t.Fatalf("exit %d stderr %s stdout %s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "created 1 of 2") || !strings.Contains(stdout.String(), "Created 2 addresses") {
		t.Fatalf("stdout %s", stdout.String())
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "u00000@example.com") {
		t.Fatalf("config %s", saved)
	}
}

func TestMessageCommandsTalkToTheAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/inboxes/alice-id/messages/m":
			_, _ = w.Write([]byte(`{"id":"m","subject":"hello","text":"body","attachments":[{"name":"note.txt","type":"text/plain","size":4}]}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/reply"):
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"submitted"}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.Error(w, "no", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw, err := json.Marshal(map[string]any{
		"apiUrl": srv.URL, "domain": "example.com",
		"inboxes": map[string]string{"alice@example.com": "alice-id"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(string) string { return "operator-token" }
	var stdout, stderr bytes.Buffer
	if code := run([]string{"message", "get", "--config", path, "alice@example.com", "m"}, &stdout, &stderr, env); code != 0 {
		t.Fatalf("get %d %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "hello") || !strings.Contains(stdout.String(), "attachment - note.txt") {
		t.Fatalf("get stdout %s", stdout.String())
	}
	stdout.Reset()
	if code := run([]string{"message", "reply", "--config", path, "--to", "bob@example.com", "--body", "ok", "alice@example.com", "m"}, &stdout, &stderr, env); code != 0 {
		t.Fatalf("reply %d %s", code, stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"message", "delete", "--config", path, "--json", "alice@example.com", "m"}, &stdout, &stderr, env); code != 0 {
		t.Fatalf("delete %d %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"deleted":"m"`) {
		t.Fatalf("delete stdout %s", stdout.String())
	}
}

func TestMessageReplyTakesFlagsBeforeArguments(t *testing.T) {
	var replied bool
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/reply") {
			replied = true
			sent = nil
			if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
				t.Error(err)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"submitted"}`))
			return
		}
		t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		http.Error(w, "no", http.StatusNotFound)
	}))
	defer srv.Close()
	path := writeOperatorConfig(t, srv.URL)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["inboxes"] = map[string]string{"alice@example.com": "alice-id"}
	raw, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(string) string { return "operator-token" }

	var stdout, stderr bytes.Buffer
	args := []string{"message", "reply", "--config", path, "--to", "bob@example.com", "--body", "hi", "alice@example.com", "m"}
	if code := run(args, &stdout, &stderr, env); code != 0 {
		t.Fatalf("reply exit %d stderr %s", code, stderr.String())
	}
	if !replied {
		t.Fatal("reply was not sent to the API")
	}
	if subject, ok := sent["subject"]; ok {
		t.Fatalf("reply without --subject sent subject %q", subject)
	}

	stdout.Reset()
	stderr.Reset()
	args = []string{"message", "reply", "--config", path, "--to", "bob@example.com", "--subject", "Lunch", "--body", "hi", "alice@example.com", "m"}
	if code := run(args, &stdout, &stderr, env); code != 0 {
		t.Fatalf("reply with --subject exit %d stderr %s", code, stderr.String())
	}
	if sent["subject"] != "Lunch" {
		t.Fatalf("reply sent subject %v, want Lunch", sent["subject"])
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"message", "reply", "--config", path, "alice@example.com", "m"}, &stdout, &stderr, env); code != 2 {
		t.Fatalf("reply without --to exit %d, want 2", code)
	}
	want := "usage: inbai message reply --to <address> [--subject <text>] [--body <text>] <address|local-part> <message-id>"
	if !strings.Contains(stderr.String(), want) {
		t.Fatalf("usage stderr %q, want %q", stderr.String(), want)
	}
}

func writeOperatorConfig(t *testing.T, apiURL string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw, err := json.Marshal(map[string]any{"apiUrl": apiURL, "domain": "example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func shortNameServer(t *testing.T, paths *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*paths = append(*paths, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/v1/inboxes/alice-id/messages" {
			_, _ = w.Write([]byte(`{"messages":[{"id":"m","subject":"hello","preview":"body"}]}`))
			return
		}
		http.Error(w, "unexpected", http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func writeShortNameConfig(t *testing.T, apiURL, domain string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	raw, err := json.Marshal(map[string]any{"apiUrl": apiURL, "domain": domain, "inboxes": map[string]string{"alice@example.com": "alice-id"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func shortNameEnv(key string) string {
	if key == "INBAI_OPERATOR_TOKEN" {
		return "operator-token"
	}
	return ""
}

func TestMessageListAcceptsShortAndFullAddress(t *testing.T) {
	for _, arg := range []string{"alice", "Alice", "alice@example.com"} {
		var paths []string
		srv := shortNameServer(t, &paths)
		path := writeShortNameConfig(t, srv.URL, "example.com")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"message", "list", "--config", path, arg}, &stdout, &stderr, shortNameEnv); code != 0 {
			t.Fatalf("%s: exit %d stderr %s", arg, code, stderr.String())
		}
		if len(paths) != 1 || paths[0] != "GET /v1/inboxes/alice-id/messages" {
			t.Fatalf("%s: paths %v", arg, paths)
		}
	}
}

// inboxServer is an API server with these inboxes, two on a page. It keeps the
// path and query of each request, and the last body.
type inboxServer struct {
	*httptest.Server
	inboxes  []apiInbox
	requests []string
	body     string
}

func newInboxServer(t *testing.T, inboxes ...apiInbox) *inboxServer {
	t.Helper()
	s := &inboxServer{inboxes: inboxes}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests = append(s.requests, r.Method+" "+r.URL.RequestURI())
		raw, _ := io.ReadAll(r.Body)
		s.body = string(raw)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/v1/inboxes" {
			var from int
			if cursor := r.URL.Query().Get("cursor"); cursor != "" {
				from, _ = strconv.Atoi(cursor)
			}
			to := min(from+2, len(s.inboxes))
			page := map[string]any{"inboxes": s.inboxes[from:to]}
			if to < len(s.inboxes) {
				page["next"] = strconv.Itoa(to)
			}
			_ = json.NewEncoder(w).Encode(page)
			return
		}
		id, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v1/inboxes/"), "/")
		if !slices.ContainsFunc(s.inboxes, func(inbox apiInbox) bool { return inbox.ID == id }) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":"inbox was not found"}`))
			return
		}
		switch {
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"submitted"}`))
		case rest == "messages":
			_, _ = w.Write([]byte(`{"messages":[{"id":"m","subject":"hello","preview":"body"}]}`))
		case rest == "messages/m":
			_, _ = w.Write([]byte(`{"id":"m","subject":"hello","text":"body"}`))
		default:
			_, _ = w.Write([]byte("file"))
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// threeInboxes has carol on the second page of an inboxServer.
func threeInboxes() []apiInbox {
	return []apiInbox{
		{ID: "alice-id", Address: "alice@example.com"},
		{ID: "bob-id", Address: "bob@example.com"},
		{ID: "carol-id", Address: "carol@example.com"},
	}
}

const (
	firstPage  = "GET /v1/inboxes?limit=100"
	secondPage = "GET /v1/inboxes?cursor=2&limit=100"
)

// inboxCommands is every command that finds an inbox by its address, with the
// request it sends for the inbox carol-id.
func inboxCommands(t *testing.T, arg string) map[string]struct {
	args    []string
	request string
} {
	return map[string]struct {
		args    []string
		request string
	}{
		"message list":       {[]string{arg}, "GET /v1/inboxes/carol-id/messages"},
		"message send":       {[]string{"--from", arg, "--to", "bob@example.net", "--subject", "hello"}, "POST /v1/inboxes/carol-id/messages"},
		"message get":        {[]string{arg, "m"}, "GET /v1/inboxes/carol-id/messages/m"},
		"message reply":      {[]string{"--to", "bob@example.net", arg, "m"}, "POST /v1/inboxes/carol-id/messages/m/reply"},
		"message delete":     {[]string{arg, "m"}, "DELETE /v1/inboxes/carol-id/messages/m"},
		"message attachment": {[]string{"--output", filepath.Join(t.TempDir(), "note.txt"), arg, "m", "blob"}, "GET /v1/inboxes/carol-id/messages/m/attachments/blob"},
		"inbox delete":       {[]string{arg}, "DELETE /v1/inboxes/carol-id"},
	}
}

// readsMail reports whether the command only reads, and so takes an inbox id too.
func readsMail(command string) bool {
	return command == "message list" || command == "message get" || command == "message attachment"
}

// runInbox runs a command such as "message list" with the config at path.
func runInbox(path, command string, args ...string) (code int, stdout, stderr string) {
	var out, errs bytes.Buffer
	all := append(strings.Fields(command), "--config", path)
	code = run(append(all, args...), &out, &errs, shortNameEnv)
	return code, out.String(), errs.String()
}

func TestCommandsFindAnInboxTheConfigDoesNotHave(t *testing.T) {
	for _, arg := range []string{"carol@example.com", "Carol", "carol-id"} {
		for command, tc := range inboxCommands(t, arg) {
			if arg == "carol-id" && !readsMail(command) {
				continue
			}
			t.Run(command+" "+arg, func(t *testing.T) {
				srv := newInboxServer(t, threeInboxes()...)
				path := writeShortNameConfig(t, srv.URL, "example.com")
				before := readFile(t, path)
				if code, _, stderr := runInbox(path, command, tc.args...); code != 0 {
					t.Fatalf("exit %d stderr %s", code, stderr)
				}
				if want := []string{firstPage, secondPage, tc.request}; !slices.Equal(srv.requests, want) {
					t.Fatalf("requests %q, want %q", srv.requests, want)
				}
				if after := readFile(t, path); after != before {
					t.Fatalf("config changed from %s to %s", before, after)
				}
			})
		}
	}
}

func TestCommandsDoNotListInboxesForOneInTheConfig(t *testing.T) {
	for command, tc := range inboxCommands(t, "carol") {
		t.Run(command, func(t *testing.T) {
			srv := newInboxServer(t, threeInboxes()...)
			path := writeOperatorConfig(t, srv.URL)
			if err := writeConfig(path, config.File{
				Domain: "example.com", APIURL: srv.URL, Inboxes: map[string]string{"carol@example.com": "carol-id"},
			}); err != nil {
				t.Fatal(err)
			}
			if code, _, stderr := runInbox(path, command, tc.args...); code != 0 {
				t.Fatalf("exit %d stderr %s", code, stderr)
			}
			if want := []string{tc.request}; !slices.Equal(srv.requests, want) {
				t.Fatalf("requests %q, want %q", srv.requests, want)
			}
		})
	}
}

func TestCommandsNameAStepWhenTheServerHasNoSuchInbox(t *testing.T) {
	for command, tc := range inboxCommands(t, "dave") {
		t.Run(command, func(t *testing.T) {
			srv := newInboxServer(t, threeInboxes()...)
			path := writeShortNameConfig(t, srv.URL, "example.com")
			code, stdout, stderr := runInbox(path, command, tc.args...)
			want := command + ": dave@example.com is not an inbox on this server. See inbai inbox list.\n"
			if code != 1 || stdout != "" || stderr != want {
				t.Fatalf("exit %d stdout %q stderr %q, want %q", code, stdout, stderr, want)
			}
			if want := []string{firstPage, secondPage}; !slices.Equal(srv.requests, want) {
				t.Fatalf("requests %q, want %q", srv.requests, want)
			}
		})
	}
}

func TestCommandsShowWhyTheInboxesCouldNotBeListed(t *testing.T) {
	for command, tc := range inboxCommands(t, "carol") {
		t.Run(command, func(t *testing.T) {
			var requests int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests++
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"detail":"the credential is not valid"}`))
			}))
			defer srv.Close()
			path := writeShortNameConfig(t, srv.URL, "example.com")
			code, _, stderr := runInbox(path, command, tc.args...)
			if want := command + ": the credential is not valid\n"; code != 1 || stderr != want || requests != 1 {
				t.Fatalf("exit %d stderr %q, want %q, after %d requests", code, stderr, want, requests)
			}
			srv.Close()
			code, _, stderr = runInbox(path, command, tc.args...)
			if code != 1 || !strings.HasPrefix(stderr, command+": ") || strings.Contains(stderr, "is not an inbox") {
				t.Fatalf("no server: exit %d stderr %q", code, stderr)
			}
		})
	}
}

func TestMessageSendAndReplyUseTheAddressAsFrom(t *testing.T) {
	for _, arg := range []string{"carol@example.com", "carol"} {
		for _, command := range []string{"message send", "message reply"} {
			srv := newInboxServer(t, threeInboxes()...)
			path := writeShortNameConfig(t, srv.URL, "example.com")
			if code, _, stderr := runInbox(path, command, inboxCommands(t, arg)[command].args...); code != 0 {
				t.Fatalf("%s %s: exit %d stderr %s", command, arg, code, stderr)
			}
			if !strings.Contains(srv.body, `"from":"carol@example.com"`) {
				t.Fatalf("%s %s: body %s", command, arg, srv.body)
			}
		}
	}
}

// refusesInbox checks that each command stops with want after its own name, and
// asks the server for nothing but its inboxes.
func refusesInbox(t *testing.T, domain, arg string, want func(command string) string, inboxes ...apiInbox) {
	t.Helper()
	for command, tc := range inboxCommands(t, arg) {
		text := want(command)
		if text == "" {
			continue
		}
		srv := newInboxServer(t, inboxes...)
		path := writeShortNameConfig(t, srv.URL, domain)
		before := readFile(t, path)
		code, stdout, stderr := runInbox(path, command, tc.args...)
		if code != 1 || stdout != "" || stderr != command+": "+text+"\n" {
			t.Errorf("%s %s: exit %d stdout %q stderr %q, want %q", command, arg, code, stdout, stderr, text)
		}
		for _, request := range srv.requests {
			if !strings.HasPrefix(request, "GET /v1/inboxes?") {
				t.Errorf("%s %s: request %q", command, arg, request)
			}
		}
		if after := readFile(t, path); after != before {
			t.Errorf("%s %s: config changed to %s", command, arg, after)
		}
	}
}

// A short name and an inbox id can be the same word. The address is on the
// second page here, after the inbox with that id.
func TestAShortNameThatIsTheIDOfAnotherInboxIsRefused(t *testing.T) {
	inboxes := []apiInbox{
		{ID: "carol", Address: "erin@example.com"},
		{ID: "bob-id", Address: "bob@example.com"},
		{ID: "carol-id", Address: "carol@example.com"},
	}
	refusesInbox(t, "example.com", "carol", func(string) string {
		return "carol is the id of erin@example.com and the name in carol@example.com. Give the full address."
	}, inboxes...)

	srv := newInboxServer(t, inboxes...)
	path := writeShortNameConfig(t, srv.URL, "example.com")
	code, stdout, stderr := runInbox(path, "inbox delete", "carol@example.com")
	if code != 0 || stdout != "Deleted carol@example.com\n" {
		t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	if want := []string{firstPage, secondPage, "DELETE /v1/inboxes/carol-id"}; !slices.Equal(srv.requests, want) {
		t.Fatalf("requests %q, want %q", srv.requests, want)
	}
}

func TestAShortNameCanBeTheIDOfTheSameInbox(t *testing.T) {
	srv := newInboxServer(t, apiInbox{ID: "carol", Address: "carol@example.com"})
	path := writeShortNameConfig(t, srv.URL, "example.com")
	code, stdout, stderr := runInbox(path, "inbox delete", "carol")
	if code != 0 || stdout != "Deleted carol@example.com\n" {
		t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
	}
}

// A script can run twice, or the name can be gone for another reason. The word
// must not then stand for the inbox that has it as its id.
func TestCommandsThatChangeOrSendRefuseAnInboxID(t *testing.T) {
	for _, domain := range []string{"", "example.com"} {
		refusesInbox(t, domain, "carol", func(command string) string {
			if readsMail(command) {
				return ""
			}
			return "carol is not the name of an inbox, but the id of erin@example.com. Give the full address."
		}, apiInbox{ID: "carol", Address: "erin@example.com"})
		refusesInbox(t, domain, "carol", func(command string) string {
			if readsMail(command) {
				return ""
			}
			return "carol is the id of an inbox without an address, and the command needs an address."
		}, apiInbox{ID: "carol"})
	}
	// The config has alice under her address, so her id is looked up on the server.
	refusesInbox(t, "example.com", "alice-id", func(command string) string {
		if readsMail(command) {
			return ""
		}
		return "alice-id is not the name of an inbox, but the id of alice@example.com. Give the full address."
	}, threeInboxes()...)
}

// In IMAP mode two accounts can be listed with one address. The second is on
// the second page here.
func TestTwoInboxesWithOneAddress(t *testing.T) {
	twins := []apiInbox{
		{ID: "home", Address: "carol@example.com"},
		{ID: "bob-id", Address: "bob@example.com"},
		{ID: "carol-id", Address: "carol@example.com"},
	}
	for _, arg := range []string{"carol", "carol@example.com"} {
		refusesInbox(t, "example.com", arg, func(command string) string {
			if readsMail(command) {
				return "carol@example.com is the address of two inboxes. Give the id, such as home or carol-id."
			}
			return "carol@example.com is the address of two inboxes, and the command cannot tell them apart."
		}, twins...)
	}
	refusesInbox(t, "example.com", "carol-id", func(command string) string {
		if readsMail(command) {
			return ""
		}
		return "carol-id is not the name of an inbox, but the id of carol@example.com. Give the full address."
	}, twins...)

	// The id works, also when it is the short name of both, in the config domain or another domain.
	twins[2].ID = "carol"
	for _, cfgDomain := range []string{"example.com", "other.example", ""} {
		for arg, id := range map[string]string{"home": "home", "carol": "carol", "carol@example.com": "carol"} {
			for command, tc := range inboxCommands(t, arg) {
				if !readsMail(command) {
					continue
				}
				srv := newInboxServer(t, twins...)
				path := writeShortNameConfig(t, srv.URL, cfgDomain)
				if code, _, stderr := runInbox(path, command, tc.args...); code != 0 {
					t.Fatalf("domain %q %s %s: exit %d stderr %q", cfgDomain, command, arg, code, stderr)
				}
				want := strings.Replace(tc.request, "carol-id", id, 1)
				if got := srv.requests[len(srv.requests)-1]; got != want {
					t.Fatalf("domain %q %s %s: request %q, want %q", cfgDomain, command, arg, got, want)
				}
			}
		}
		// The commands that send or delete stop, given the word or the address.
		for _, arg := range []string{"carol", "carol@example.com"} {
			refusesInbox(t, cfgDomain, arg, func(command string) string {
				if readsMail(command) {
					return ""
				}
				return "carol@example.com is the address of two inboxes, and the command cannot tell them apart."
			}, twins...)
		}
		refusesInbox(t, cfgDomain, "home", func(command string) string {
			if readsMail(command) {
				return ""
			}
			return "home is not the name of an inbox, but the id of carol@example.com. Give the full address."
		}, twins...)
	}
}

func TestSharedAddressDisambiguationStopsWhenAnotherDomainHasTheSameName(t *testing.T) {
	// Even when two inboxes share ada@home.example (with id "ada" and "x"), a third inbox
	// ada@two.example makes "ada" ambiguous across two different addresses, regardless of order.
	sets := [][]apiInbox{
		{
			{ID: "ada", Address: "ada@one.example"},
			{ID: "other", Address: "ada@two.example"},
		},
		{
			{ID: "ada", Address: "ada@home.example"},
			{ID: "third", Address: "ada@two.example"},
			{ID: "x", Address: "ada@home.example"},
		},
		{
			{ID: "x", Address: "ada@home.example"},
			{ID: "third", Address: "ada@two.example"},
			{ID: "ada", Address: "ada@home.example"},
		},
	}
	for i, inboxes := range sets {
		for _, cfgDomain := range []string{"home.example", "two.example", "work.example", ""} {
			idAddr := "ada@home.example"
			if i == 0 {
				idAddr = "ada@one.example"
			}
			t.Run(strconv.Itoa(i)+"-"+cfgDomain, func(t *testing.T) {
				refusesInbox(t, cfgDomain, "ada", func(string) string {
					return "ada is the id of " + idAddr + " and the name in ada@two.example. Give the full address."
				}, inboxes...)
			})
		}
	}
}

// The id of one of the two can be the name part of their address. The commands
// that read then take that one, by the id and by the address. The domain of the
// config makes no difference.
func TestTwoInboxesWithOneAddressAndItsNameAsAnID(t *testing.T) {
	twins := []apiInbox{
		{ID: "ada", Address: "ada@home.example"},
		{ID: "bob-id", Address: "bob@home.example"},
		{ID: "work", Address: "Ada@home.example"},
	}
	for _, domain := range []string{"", "example.com", "home.example"} {
		for _, arg := range []string{"ada", "ada@home.example", "Ada@Home.Example"} {
			srv := newInboxServer(t, twins...)
			path := writeShortNameConfig(t, srv.URL, domain)
			if code, _, stderr := runInbox(path, "message list", arg); code != 0 {
				t.Fatalf("domain %q, %s: exit %d stderr %q", domain, arg, code, stderr)
			}
			if got, want := srv.requests[len(srv.requests)-1], "GET /v1/inboxes/ada/messages"; got != want {
				t.Fatalf("domain %q, %s: request %q, want %q", domain, arg, got, want)
			}

			srv = newInboxServer(t, twins...)
			path = writeShortNameConfig(t, srv.URL, domain)
			code, stdout, stderr := runInbox(path, "inbox delete", arg)
			// Without the domain of the two, the short name stands for no address.
			want := "inbox delete: ada@home.example is the address of two inboxes, and the command cannot tell them apart.\n"
			if code != 1 || stdout != "" || stderr != want {
				t.Fatalf("domain %q, %s: exit %d stdout %q stderr %q", domain, arg, code, stdout, stderr)
			}
			if want := []string{firstPage, secondPage}; !slices.Equal(srv.requests, want) {
				t.Fatalf("domain %q, %s: requests %q, want %q", domain, arg, srv.requests, want)
			}
		}
	}
}

// A third inbox with the name in a further domain can be meant, so the word is
// refused, wherever that inbox is listed.
func TestAnInboxIDWithOneTwinAndANameInAnotherDomainIsRefused(t *testing.T) {
	twin := apiInbox{ID: "work", Address: "ada@home.example"}
	other := apiInbox{ID: "third", Address: "ada@other.example"}
	for _, pair := range [][2]apiInbox{{twin, other}, {other, twin}} {
		srv := newInboxServer(t, apiInbox{ID: "ada", Address: "ada@home.example"}, pair[0], pair[1])
		path := writeShortNameConfig(t, srv.URL, "example.com")
		code, stdout, stderr := runInbox(path, "message list", "ada")
		want := "message list: ada is the id of ada@home.example and the name in ada@other.example. Give the full address.\n"
		if code != 1 || stdout != "" || stderr != want {
			t.Fatalf("%s first: exit %d stdout %q stderr %q", pair[0].ID, code, stdout, stderr)
		}
	}
}

// The name can also be in a domain the short form does not stand for. Then it
// is not clear which of the two inboxes is meant, and the command uses neither.
func TestAnInboxIDThatIsAlsoANameInAnotherDomainIsRefused(t *testing.T) {
	for _, domain := range []string{"", "example.com"} {
		srv := newInboxServer(t,
			apiInbox{ID: "carol", Address: "erin@example.com"},
			apiInbox{ID: "bob-id", Address: "bob@example.com"},
			apiInbox{ID: "carol-id", Address: "carol@example.org"},
		)
		path := writeShortNameConfig(t, srv.URL, domain)
		code, stdout, stderr := runInbox(path, "inbox delete", "carol")
		want := "inbox delete: carol is the id of erin@example.com and the name in carol@example.org. Give the full address.\n"
		if code != 1 || stdout != "" || stderr != want {
			t.Fatalf("domain %q: exit %d stdout %q stderr %q", domain, code, stdout, stderr)
		}
		if want := []string{firstPage, secondPage}; !slices.Equal(srv.requests, want) {
			t.Fatalf("domain %q: requests %q, want %q", domain, srv.requests, want)
		}
	}
}

func TestAnArgumentWithAnAtSignIsNeverAnInboxID(t *testing.T) {
	srv := newInboxServer(t, apiInbox{ID: "carol@example.com", Address: "erin@example.com"})
	path := writeShortNameConfig(t, srv.URL, "example.com")
	code, _, stderr := runInbox(path, "inbox delete", "carol@example.com")
	if code != 1 || !strings.Contains(stderr, "carol@example.com is not an inbox on this server.") {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
}

func TestInboxDeleteKeepsAStaleConfigEntry(t *testing.T) {
	srv := newInboxServer(t, apiInbox{ID: "new-id", Address: "alice@example.com"})
	path := writeShortNameConfig(t, srv.URL, "example.com")
	before := readFile(t, path)
	code, stdout, stderr := runInbox(path, "inbox delete", "alice")
	if code != 1 || stdout != "" || stderr != "inbox delete: inbox was not found\n" {
		t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	if want := []string{"DELETE /v1/inboxes/alice-id"}; !slices.Equal(srv.requests, want) {
		t.Fatalf("requests %q, want %q", srv.requests, want)
	}
	if after := readFile(t, path); after != before {
		t.Fatalf("config changed to %s", after)
	}
}

// Without a domain in the config, as after inbai login on another machine, a
// short name stands for no address.
func TestMessageListWithoutADomainInTheConfig(t *testing.T) {
	srv := newInboxServer(t, threeInboxes()...)
	path := writeShortNameConfig(t, srv.URL, "")
	code, _, stderr := runInbox(path, "message list", "carol")
	if want := "message list: carol is not an inbox on this server. See inbai inbox list.\n"; code != 1 || stderr != want {
		t.Fatalf("exit %d stderr %q, want %q", code, stderr, want)
	}
	if code, _, stderr := runInbox(path, "message list", "carol@example.com"); code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
}

func TestAnEmptyArgumentNamesNoInbox(t *testing.T) {
	srv := newInboxServer(t, apiInbox{ID: "carol-id"})
	path := writeShortNameConfig(t, srv.URL, "")
	code, _, stderr := runInbox(path, "inbox delete", "")
	if want := []string{firstPage}; code != 1 || !slices.Equal(srv.requests, want) {
		t.Fatalf("exit %d stderr %q requests %q", code, stderr, srv.requests)
	}
}
