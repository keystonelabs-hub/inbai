// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

// fakeRoutes answers the calls of domain relay as Stalwart 1.3.2 does. It
// refuses a method and a route field it does not know. Stalwart itself takes
// authUsername and authSecret without a word and stores no login.
type fakeRoutes struct {
	routes       map[string]map[string]any
	destination  string
	tlsRule      any
	strategies   map[string]map[string]any
	reloads      int
	refuseReload map[string]any
}

func (f *fakeRoutes) answer(name string, args map[string]any) (string, any) {
	switch name {
	case "x:MtaRoute/query":
		ids := []string{}
		for id := range f.routes {
			ids = append(ids, id)
		}
		return name, map[string]any{"ids": ids}
	case "x:MtaRoute/get":
		list := []any{}
		for id, route := range f.routes {
			shown := maps.Clone(route)
			shown["id"] = id
			if auth, _ := route["auth"].(map[string]any); auth["@type"] == "Basic" {
				shown["auth"] = map[string]any{"@type": "Basic", "username": auth["username"], "secret": map[string]any{"@type": "Value", "secret": "****"}}
			}
			list = append(list, shown)
		}
		return name, map[string]any{"list": list}
	case "x:MtaRoute/set":
		return name, f.set(args)
	case "x:MtaOutboundStrategy/set":
		rules := args["update"].(map[string]any)["singleton"].(map[string]any)
		if route, ok := rules["route"].(map[string]any); ok {
			f.destination, _ = route["else"].(string)
		}
		if rule, ok := rules["tls"]; ok {
			f.tlsRule = rule
		}
		return name, map[string]any{"updated": map[string]any{"singleton": nil}}
	case "x:MtaOutboundStrategy/get":
		destination, tlsRule := f.destination, f.tlsRule
		if destination == "" {
			destination = "'mx'"
		}
		if tlsRule == nil {
			tlsRule = stalwartTLSRule()
		}
		return name, map[string]any{"list": []any{map[string]any{
			"route": map[string]any{
				"match": map[string]any{"0": map[string]any{"if": "is_local_domain(rcpt_domain)", "then": "'local'"}},
				"else":  destination,
			},
			"tls": tlsRule,
		}}}
	case "x:MtaTlsStrategy/query":
		ids := []string{}
		for id := range f.strategies {
			ids = append(ids, id)
		}
		return name, map[string]any{"ids": ids}
	case "x:MtaTlsStrategy/get":
		list := []any{map[string]any{"id": "tls-0", "name": "invalid-tls", "startTls": "optional", "allowInvalidCerts": true, "dane": "disable", "mtaSts": "disable"}}
		for id, strategy := range f.strategies {
			shown := maps.Clone(strategy)
			shown["id"] = id
			list = append(list, shown)
		}
		return name, map[string]any{"list": list}
	case "x:MtaTlsStrategy/set":
		return name, f.setStrategy(args)
	case "x:Action/set":
		if f.refuseReload != nil {
			return name, map[string]any{"notCreated": map[string]any{"a": f.refuseReload}}
		}
		if action, _ := args["create"].(map[string]any)["a"].(map[string]any); action["@type"] != "ReloadSettings" {
			return name, map[string]any{"notCreated": map[string]any{"a": map[string]any{"type": "invalidPatch"}}}
		}
		f.reloads++
		return name, map[string]any{"created": map[string]any{"a": map[string]any{"id": "reload-1"}}}
	}
	return "error", map[string]any{"type": "unknownMethod", "description": name}
}

func (f *fakeRoutes) set(args map[string]any) map[string]any {
	create, _ := args["create"].(map[string]any)
	for key, raw := range create {
		route := raw.(map[string]any)
		if problem := routeProblem(route); problem != "" {
			return map[string]any{"notCreated": map[string]any{key: map[string]any{"type": "invalidPatch", "description": problem}}}
		}
		if route["auth"] == nil {
			route["auth"] = map[string]any{"@type": "None"}
		}
		f.routes = map[string]map[string]any{"route-1": route}
		return map[string]any{"created": map[string]any{key: map[string]any{"id": "route-1"}}}
	}
	update, _ := args["update"].(map[string]any)
	for id, raw := range update {
		patch := raw.(map[string]any)
		problem := routeProblem(patch)
		if _, ok := patch["name"]; ok {
			problem = "Cannot modify read-only property"
		}
		if problem != "" || f.routes[id] == nil {
			return map[string]any{"notUpdated": map[string]any{id: map[string]any{"type": "invalidPatch", "description": problem}}}
		}
		maps.Copy(f.routes[id], patch)
		return map[string]any{"updated": map[string]any{id: nil}}
	}
	destroy, _ := args["destroy"].([]any)
	for _, id := range destroy {
		delete(f.routes, id.(string))
	}
	return map[string]any{"destroyed": destroy}
}

// stalwartTLSRule is the tls rule of a new Stalwart.
func stalwartTLSRule() map[string]any {
	return map[string]any{
		"match": map[string]any{"0": map[string]any{"if": "retry_num > 0 && last_error == 'tls'", "then": "'invalid-tls'"}},
		"else":  "'default'",
	}
}

// setStrategy creates, changes and removes TLS strategies. The name cannot
// change.
func (f *fakeRoutes) setStrategy(args map[string]any) map[string]any {
	create, _ := args["create"].(map[string]any)
	for key, raw := range create {
		f.strategies = map[string]map[string]any{"tls-1": raw.(map[string]any)}
		return map[string]any{"created": map[string]any{key: map[string]any{"id": "tls-1"}}}
	}
	update, _ := args["update"].(map[string]any)
	for id, raw := range update {
		patch := raw.(map[string]any)
		if _, ok := patch["name"]; ok || f.strategies[id] == nil {
			return map[string]any{"notUpdated": map[string]any{id: map[string]any{"type": "invalidPatch", "description": "Cannot modify read-only property"}}}
		}
		maps.Copy(f.strategies[id], patch)
		return map[string]any{"updated": map[string]any{id: nil}}
	}
	destroy, _ := args["destroy"].([]any)
	for _, id := range destroy {
		delete(f.strategies, id.(string))
	}
	return map[string]any{"destroyed": destroy}
}

// routeProblem is why Stalwart refuses the fields of a route, or "".
func routeProblem(route map[string]any) string {
	for key := range route {
		switch key {
		case "@type", "name", "host", "port", "protocol", "implicitTls", "allowInvalidCerts", "auth":
		default:
			return "Invalid key for object: " + key
		}
	}
	auth, ok := route["auth"].(map[string]any)
	if !ok || auth["@type"] == "None" {
		return ""
	}
	secret, _ := auth["secret"].(map[string]any)
	if text, _ := secret["secret"].(string); auth["@type"] != "Basic" || auth["username"] == nil || secret["@type"] != "Value" || text == "" {
		return "Missing or invalid '@type' property in object"
	}
	return ""
}

func TestDomainRelayUsesTheOperatorAndHidesThePassword(t *testing.T) {
	fake := &fakeRoutes{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "operator@example.com" || pass != "operator-secret" {
			t.Errorf("basic auth %q %q", user, pass)
		}
		if r.Header.Get("Authorization") == "Bearer shown-once" {
			t.Error("relay used the service API key")
		}
		var req struct {
			MethodCalls [][]json.RawMessage `json:"methodCalls"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		responses := make([]any, 0, len(req.MethodCalls))
		for _, call := range req.MethodCalls {
			var name, id string
			if err := json.Unmarshal(call[0], &name); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(call[2], &id); err != nil {
				t.Fatal(err)
			}
			var args map[string]any
			if err := json.Unmarshal(call[1], &args); err != nil {
				t.Fatal(err)
			}
			answered, payload := fake.answer(name, args)
			if answered == "error" {
				t.Errorf("method %s", name)
			}
			responses = append(responses, []any{answered, payload, id})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": responses})
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "config.json")
	raw := []byte(`{"domain":"example.com","stalwartUrl":"` + srv.URL + `","apiKey":"shown-once"}` + "\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(key string) string {
		switch key {
		case "INBAI_OPERATOR_PASSWORD":
			return "operator-secret"
		case "INBAI_RELAY_PASSWORD":
			return "relay-secret"
		default:
			return ""
		}
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"domain", "relay", "--host", "smtp.example.com", "--user", "mailer", "--config", path}, &stdout, &stderr, env)
	if code != 0 {
		t.Fatalf("exit %d stderr %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "relay-secret") || strings.Contains(stderr.String(), "relay-secret") {
		t.Fatalf("password leaked stdout %s stderr %s", stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "smtp.example.com:587 as mailer") {
		t.Fatalf("stdout %s", stdout.String())
	}
	if auth, _ := fake.routes["route-1"]["auth"].(map[string]any); auth["@type"] != "Basic" || auth["username"] != "mailer" || fake.reloads != 1 {
		t.Fatalf("login type %v user %v, %d reloads", auth["@type"], auth["username"], fake.reloads)
	}

	stdout.Reset()
	code = run([]string{"domain", "relay", "--json", "--host", "smtp.example.com", "--user", "mailer", "--config", path}, &stdout, &stderr, env)
	if code != 0 {
		t.Fatalf("json exit %d stderr %s", code, stderr.String())
	}
	var printed struct {
		Mode string `json:"mode"`
		Host string `json:"host"`
		User string `json:"user"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &printed); err != nil {
		t.Fatalf("json %s", stdout.String())
	}
	if printed.Mode != "relay" || printed.Host != "smtp.example.com" || printed.User != "mailer" || strings.Contains(stdout.String(), "relay-secret") {
		t.Fatalf("printed %+v %s", printed, stdout.String())
	}
}

func TestDomainRelayRequiresThePasswords(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join(t.TempDir(), "config.json")
	code := run([]string{"domain", "relay", "--host", "smtp.example.com", "--user", "mailer", "--config", path}, &stdout, &stderr, func(string) string { return "" })
	if code != 2 || !strings.Contains(stderr.String(), "INBAI_OPERATOR_PASSWORD") {
		t.Fatalf("exit %d stderr %s", code, stderr.String())
	}
}

func TestDomainRelayPrefersTheEnvironmentOverTheStoredPassword(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  string
		want string
	}{
		{"stored", "", "stored-secret"},
		{"environment", "env-secret", "env-secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			srv := fakeHTTPS(t, func(string) int { return http.StatusOK }, func(_, pass string) { got = pass })
			path := filepath.Join(t.TempDir(), "config.json")
			writeStored(t, path, storedConfig{
				File:             config.File{Domain: "example.com", StalwartURL: srv.URL},
				OperatorPassword: "stored-secret",
			})
			env := func(key string) string {
				switch key {
				case operatorPasswordEnv:
					return tc.env
				case relayPasswordEnv:
					return "relay-secret"
				}
				return ""
			}
			var stdout, stderr bytes.Buffer
			if code := run([]string{"domain", "relay", "--host", "smtp.example.net", "--user", "mailer", "--config", path}, &stdout, &stderr, env); code != 0 {
				t.Fatalf("exit %d stderr %s", code, stderr.String())
			}
			if got != tc.want {
				t.Fatalf("signed in with %q, want %q", got, tc.want)
			}
			if strings.Contains(stdout.String()+stderr.String(), "stored-secret") {
				t.Fatalf("printed the stored password: %s %s", stdout.String(), stderr.String())
			}
		})
	}
}

func TestDomainRelayReportsAFailedReload(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"set", []string{"--host", "smtp.example.net", "--user", "mailer"}, "stored the relay and its login"},
		{"set as JSON", []string{"--json", "--host", "smtp.example.net", "--user", "mailer"}, "stored the relay and its login"},
		{"off", []string{"--off"}, "stored the change to MX delivery"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRoutes{refuseReload: map[string]any{"type": "forbidden", "description": "relay-secret is refused"}}
			srv := fakeHTTPSRoutes(t, func(string) int { return http.StatusOK }, nil, fake)
			path := filepath.Join(t.TempDir(), "config.json")
			writeStored(t, path, storedConfig{
				File:             config.File{Domain: "example.com", StalwartURL: srv.URL},
				OperatorPassword: "stored-secret",
			})
			env := func(key string) string {
				if key == relayPasswordEnv {
					return "relay-secret"
				}
				return ""
			}
			args := append([]string{"domain", "relay", "--config", path}, tc.args...)
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr, env); code != 1 {
				t.Fatalf("exit %d stdout %s stderr %s", code, stdout.String(), stderr.String())
			}
			if stdout.Len() != 0 || !strings.Contains(stderr.String(), tc.want) || !strings.Contains(stderr.String(), "reload") {
				t.Fatalf("stdout %s stderr %s", stdout.String(), stderr.String())
			}
			if tc.name != "off" && strings.Contains(stderr.String(), "relay-secret") {
				t.Fatalf("printed the relay password: %s", stderr.String())
			}

			fake.refuseReload = nil
			stdout.Reset()
			if code := run(args, &stdout, &stderr, env); code != 0 || stdout.Len() == 0 || fake.reloads != 1 {
				t.Fatalf("exit %d, %d reloads, stdout %s", code, fake.reloads, stdout.String())
			}
		})
	}
}

// relayRun runs domain relay against fake and returns its exit code and output.
func relayRun(t *testing.T, fake *fakeRoutes, args ...string) (int, string, string) {
	t.Helper()
	srv := fakeHTTPSRoutes(t, func(string) int { return http.StatusOK }, nil, fake)
	path := filepath.Join(t.TempDir(), "config.json")
	writeStored(t, path, storedConfig{
		File:             config.File{Domain: "example.com", StalwartURL: srv.URL},
		OperatorPassword: "stored-secret",
	})
	env := func(key string) string {
		if key == relayPasswordEnv {
			return "relay-secret"
		}
		return ""
	}
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"domain", "relay", "--config", path}, args...), &stdout, &stderr, env)
	return code, stdout.String(), stderr.String()
}

func TestDomainRelayEncryptionFlags(t *testing.T) {
	relay := []string{"--host", "smtp.example.net", "--user", "mailer"}
	for _, tc := range []struct {
		name     string
		flags    []string
		startTLS string
		invalid  bool
		want     string
	}{
		{"default", nil, "require", false, "must be encrypted, with a valid certificate"},
		{"implicit TLS", []string{"--implicit-tls", "--port", "465"}, "require", false, "must be encrypted, with a valid certificate"},
		{"any certificate", []string{"--allow-invalid-certs"}, "require", true, "must be encrypted, and any certificate is accepted"},
		{"unencrypted", []string{"--allow-unencrypted"}, "optional", false, "must then have a valid certificate"},
		{"unencrypted, any certificate", []string{"--allow-unencrypted", "--allow-invalid-certs"}, "optional", true, "only when the relay offers it, and any certificate is accepted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRoutes{}
			args := append(append([]string{}, relay...), tc.flags...)
			code, stdout, stderr := relayRun(t, fake, args...)
			if code != 0 || !strings.Contains(stdout, tc.want) {
				t.Fatalf("exit %d stdout %s stderr %s", code, stdout, stderr)
			}
			strategy := fake.strategies["tls-1"]
			if strategy["startTls"] != tc.startTLS || strategy["allowInvalidCerts"] != false || fake.routes["route-1"]["allowInvalidCerts"] != tc.invalid {
				t.Errorf("strategy %v, route accepts any certificate %v", strategy, fake.routes["route-1"]["allowInvalidCerts"])
			}
			_, stdout, _ = relayRun(t, fake, append([]string{"--json"}, args...)...)
			var printed map[string]any
			if err := json.Unmarshal([]byte(stdout), &printed); err != nil {
				t.Fatal(err)
			}
			if printed["requireEncryption"] != (tc.startTLS == "require") || printed["verifyCertificate"] != !tc.invalid {
				t.Errorf("printed %s", stdout)
			}
		})
	}
}

func TestDomainRelayRefusesFlagsThatContradict(t *testing.T) {
	for _, args := range [][]string{
		{"--host", "smtp.example.net", "--user", "mailer", "--implicit-tls", "--allow-unencrypted"},
		{"--off", "--allow-unencrypted"},
	} {
		fake := &fakeRoutes{}
		code, _, stderr := relayRun(t, fake, args...)
		if code != 2 || !strings.Contains(stderr, "--allow-unencrypted") || len(fake.strategies) != 0 || fake.destination != "" {
			t.Errorf("%v: exit %d stderr %s", args, code, stderr)
		}
	}
}

func TestDomainRelayNamesTheTLSRuleItReplaces(t *testing.T) {
	rule := func() map[string]any {
		return map[string]any{"match": map[string]any{}, "else": "'partner-tls'"}
	}
	relay := []string{"--host", "smtp.example.net", "--user", "mailer"}
	_, stdout, _ := relayRun(t, &fakeRoutes{tlsRule: rule()}, relay...)
	if !strings.Contains(stdout, "replaced") || !strings.Contains(stdout, "'partner-tls'") {
		t.Errorf("stdout %s", stdout)
	}
	_, stdout, _ = relayRun(t, &fakeRoutes{tlsRule: rule()}, append([]string{"--json"}, relay...)...)
	var printed struct {
		Notices []string `json:"notices"`
	}
	if err := json.Unmarshal([]byte(stdout), &printed); err != nil || len(printed.Notices) != 1 || !strings.Contains(printed.Notices[0], "'partner-tls'") {
		t.Errorf("err %v stdout %s", err, stdout)
	}
	fake := &fakeRoutes{tlsRule: rule(), refuseReload: map[string]any{"type": "forbidden"}}
	code, _, stderr := relayRun(t, fake, relay...)
	if code != 1 || !strings.Contains(stderr, "'partner-tls'") {
		t.Errorf("exit %d stderr %s", code, stderr)
	}
}
