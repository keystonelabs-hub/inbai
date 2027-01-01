// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// fakeRoutes answers the calls of domain relay as Stalwart 1.3.2 does. It
// refuses a method and a route field it does not know. Stalwart itself takes
// authUsername and authSecret without a word and stores no login.
type fakeRoutes struct {
	routes      map[string]map[string]any
	destination string
	tlsRule     any
	strategies  map[string]map[string]any
	reloads     int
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

// oldRoute is the relay as the command stored it before it sent the login.
func oldRoute() map[string]map[string]any {
	return map[string]map[string]any{"route-1": {
		"@type": "Relay", "name": "inbai-relay", "host": "smtp.example.com", "port": 587, "auth": map[string]any{"@type": "None"},
	}}
}

// serve answers every call of a request. see gets each call first and may
// answer it instead.
func (f *fakeRoutes) serve(t *testing.T, see func(name string, args map[string]any) (string, any)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		f.write(t, w, raw, see)
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, User: "operator@example.com", Password: "pw"}
}

func (f *fakeRoutes) write(t *testing.T, w http.ResponseWriter, raw []byte, see func(name string, args map[string]any) (string, any)) {
	t.Helper()
	var req struct {
		MethodCalls [][]json.RawMessage `json:"methodCalls"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Error(err)
	}
	names, args := allCalls(t, bytes.NewReader(raw))
	responses := make([]any, len(names))
	for i, name := range names {
		var answered string
		var payload any
		if see != nil {
			answered, payload = see(name, args[i])
		}
		if answered == "" {
			answered, payload = f.answer(name, args[i])
		}
		responses[i] = []any{answered, payload, req.MethodCalls[i][2]}
	}
	writeMethods(w, responses)
}

func TestSetRelayCreatesTheRouteAndKeepsLocalMail(t *testing.T) {
	var sawPassword string
	var sawElse string
	fake := &fakeRoutes{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "operator@example.com" || pass != "operator-secret" {
			t.Errorf("basic auth %q %q", user, pass)
		}
		raw, _ := io.ReadAll(r.Body)
		names, args := allCalls(t, bytes.NewReader(raw))
		switch names[0] {
		case "x:MtaRoute/query", "x:Action/set", "x:MtaOutboundStrategy/get", "x:MtaTlsStrategy/query", "x:MtaTlsStrategy/set":
			fake.write(t, w, raw, nil)
		case "x:MtaRoute/set":
			created := args[0]["create"].(map[string]any)["sm"].(map[string]any)
			if created["host"] != "smtp.example.com" || created["port"] != float64(587) || created["implicitTls"] != false {
				t.Errorf("route %v", created)
			}
			auth, _ := created["auth"].(map[string]any)
			if auth["@type"] != "Basic" || auth["username"] != "mailer" {
				t.Errorf("login type %v user %v", auth["@type"], auth["username"])
			}
			secret, _ := auth["secret"].(map[string]any)
			if secret["@type"] != "Value" {
				t.Errorf("secret type %v", secret["@type"])
			}
			sawPassword, _ = secret["secret"].(string)
			strategy := args[1]["update"].(map[string]any)["singleton"].(map[string]any)["route"].(map[string]any)
			sawElse, _ = strategy["else"].(string)
			match := strategy["match"].(map[string]any)["0"].(map[string]any)
			if match["then"] != "'local'" || len(names) != 2 || names[1] != "x:MtaOutboundStrategy/set" {
				t.Errorf("strategy %v methods %v", strategy, names)
			}
			fake.write(t, w, raw, nil)
		default:
			t.Errorf("method %s", names[0])
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	err := SetRelay(context.Background(), &Client{BaseURL: srv.URL, User: "operator@example.com", Password: "operator-secret"}, Relay{
		Host:     "smtp.example.com",
		User:     "mailer",
		Password: "relay-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sawPassword != "relay-secret" || sawElse != "'inbai-relay'" {
		t.Fatalf("password %q else %q", sawPassword, sawElse)
	}
	if fake.reloads != 1 {
		t.Fatalf("%d reloads, want 1", fake.reloads)
	}
}

func TestSetRelayUpdatesAnExistingRoute(t *testing.T) {
	var updated bool
	fake := &fakeRoutes{routes: oldRoute()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		names, args := allCalls(t, bytes.NewReader(raw))
		switch names[0] {
		case "x:MtaRoute/query", "x:Action/set", "x:MtaOutboundStrategy/get", "x:MtaTlsStrategy/query", "x:MtaTlsStrategy/set":
			fake.write(t, w, raw, nil)
		case "x:MtaRoute/set":
			if args[0]["update"].(map[string]any)["route-1"] == nil {
				t.Errorf("update %v", args[0])
			}
			updated = true
			fake.write(t, w, raw, nil)
		default:
			t.Errorf("method %s", names[0])
		}
	}))
	defer srv.Close()
	if err := SetRelay(context.Background(), &Client{BaseURL: srv.URL, User: "operator@example.com", Password: "pw"}, Relay{
		Host: "smtp.example.com", Port: 2525, User: "mailer", Password: "secret", ImplicitTLS: false, AllowInvalidCerts: true,
	}); err != nil {
		t.Fatal(err)
	}
	if !updated {
		t.Fatal("route was not updated")
	}
	auth, _ := fake.routes["route-1"]["auth"].(map[string]any)
	if auth["@type"] != "Basic" || auth["username"] != "mailer" || fake.routes["route-1"]["port"] != float64(2525) {
		t.Fatalf("login type %v user %v port %v", auth["@type"], auth["username"], fake.routes["route-1"]["port"])
	}
	if fake.reloads != 1 {
		t.Fatalf("%d reloads, want 1", fake.reloads)
	}
}

func TestDirectDeliveryRemovesTheRelay(t *testing.T) {
	var sawElse string
	var destroyed bool
	fake := &fakeRoutes{routes: oldRoute()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		names, args := allCalls(t, bytes.NewReader(raw))
		switch names[0] {
		case "x:MtaRoute/query", "x:Action/set", "x:MtaOutboundStrategy/get", "x:MtaTlsStrategy/query", "x:MtaTlsStrategy/set":
			fake.write(t, w, raw, nil)
		case "x:MtaRoute/set":
			destroyed = args[0]["destroy"].([]any)[0] == "route-1"
			sawElse, _ = args[1]["update"].(map[string]any)["singleton"].(map[string]any)["route"].(map[string]any)["else"].(string)
			fake.write(t, w, raw, nil)
		default:
			t.Errorf("method %s", names[0])
		}
	}))
	defer srv.Close()
	if err := DirectDelivery(context.Background(), &Client{BaseURL: srv.URL, User: "operator@example.com", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	if !destroyed || sawElse != "'mx'" {
		t.Fatalf("destroyed %v else %q", destroyed, sawElse)
	}
	if fake.reloads != 1 {
		t.Fatalf("%d reloads, want 1", fake.reloads)
	}
}

func TestSetRelayRejectsAMissingPassword(t *testing.T) {
	err := SetRelay(context.Background(), &Client{}, Relay{Host: "smtp.example.com", User: "mailer"})
	if err == nil || !strings.Contains(err.Error(), "password") {
		t.Fatalf("err = %v", err)
	}
}

func TestRelayBodyIsNotLoggedByTheCaller(t *testing.T) {
	// The secret stays in the JSON body. This guards against putting it on the URL.
	fake := &fakeRoutes{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "x:MtaRoute/set") && !strings.Contains(string(raw), "relay-secret") {
			t.Errorf("set body missing secret")
		}
		if strings.Contains(r.URL.String(), "relay-secret") {
			t.Errorf("secret in url %s", r.URL.String())
		}
		fake.write(t, w, raw, nil)
	}))
	defer srv.Close()
	if err := SetRelay(context.Background(), &Client{BaseURL: srv.URL, User: "op", Password: "pw"}, Relay{
		Host: "smtp.example.com", User: "mailer", Password: "relay-secret",
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRelayReportsAFailedReload(t *testing.T) {
	relay := Relay{Host: "smtp.example.com", User: "mailer", Password: "relay-secret"}
	set := func(c *Client) error { return SetRelay(context.Background(), c, relay) }
	off := func(c *Client) error { return DirectDelivery(context.Background(), c) }
	refused := map[string]any{"type": "forbidden", "description": "Insufficient permissions"}
	for _, tc := range []struct {
		name    string
		do      func(*Client) error
		method  string
		payload map[string]any
		want    []string
	}{
		{"set, notCreated", set, "x:Action/set", map[string]any{"notCreated": map[string]any{"a": refused}}, []string{"stored the relay and its login", "reload", "Insufficient permissions", "inbai init"}},
		{"set, method refused", set, "error", refused, []string{"stored the relay and its login", "reload", "Insufficient permissions", "inbai init"}},
		{"set, no result", set, "x:Action/set", map[string]any{}, []string{"stored the relay and its login", "reload"}},
		{"off, notCreated", off, "x:Action/set", map[string]any{"notCreated": map[string]any{"a": refused}}, []string{"stored the change to MX delivery", "reload", "inbai init"}},
		{"off, method refused", off, "error", refused, []string{"stored the change to MX delivery", "reload", "inbai init"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRoutes{routes: oldRoute()}
			err := tc.do(fake.serve(t, func(name string, _ map[string]any) (string, any) {
				if name == "x:Action/set" {
					return tc.method, tc.payload
				}
				return "", nil
			}))
			if err == nil {
				t.Fatal("a failed reload was reported as done")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q lacks %q", err, want)
				}
			}
			// What the error says is stored is stored.
			auth, _ := fake.routes["route-1"]["auth"].(map[string]any)
			if strings.HasPrefix(tc.name, "set") && (auth["@type"] != "Basic" || fake.destination != "'inbai-relay'") {
				t.Errorf("login type %v destination %s", auth["@type"], fake.destination)
			}
			if strings.HasPrefix(tc.name, "off") && (len(fake.routes) != 0 || fake.destination != "'mx'") {
				t.Errorf("%d routes, destination %s", len(fake.routes), fake.destination)
			}
		})
	}
}

func TestRelaySaysWhenAPartIsStored(t *testing.T) {
	relay := Relay{Host: "smtp.example.com", User: "mailer", Password: "relay-secret"}
	set := func(c *Client) error { return SetRelay(context.Background(), c, relay) }
	off := func(c *Client) error { return DirectDelivery(context.Background(), c) }
	refused := map[string]any{"type": "forbidden", "description": "no"}
	route, strategy := "x:MtaRoute/set", "x:MtaOutboundStrategy/set"
	noRoute := map[string]any{
		"notCreated":   map[string]any{"sm": refused},
		"notUpdated":   map[string]any{"route-1": refused},
		"notDestroyed": map[string]any{"route-1": refused},
	}
	noStrategy := map[string]any{"notUpdated": map[string]any{"singleton": refused}}
	for _, tc := range []struct {
		name    string
		do      func(*Client) error
		routes  map[string]map[string]any
		answers map[string]map[string]any
		partly  bool
	}{
		{"new relay, route refused", set, nil, map[string]map[string]any{route: noRoute}, true},
		{"new relay, strategy refused", set, nil, map[string]map[string]any{strategy: noStrategy}, true},
		{"changed relay, route refused", set, oldRoute(), map[string]map[string]any{route: noRoute}, true},
		{"changed relay, strategy refused", set, oldRoute(), map[string]map[string]any{strategy: noStrategy}, true},
		{"changed relay, method refused", set, oldRoute(), map[string]map[string]any{strategy: nil}, true},
		{"changed relay, both refused", set, oldRoute(), map[string]map[string]any{route: noRoute, strategy: noStrategy}, false},
		{"off, route refused", off, oldRoute(), map[string]map[string]any{route: noRoute}, true},
		{"off, strategy refused", off, oldRoute(), map[string]map[string]any{strategy: noStrategy}, true},
		{"off without a relay, refused", off, nil, map[string]map[string]any{strategy: noStrategy}, false},
		{"off without a relay, method refused", off, nil, map[string]map[string]any{strategy: nil}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRoutes{routes: tc.routes}
			err := tc.do(fake.serve(t, func(name string, _ map[string]any) (string, any) {
				answer, ok := tc.answers[name]
				switch {
				case !ok:
					return "", nil
				case answer == nil:
					return "error", refused
				}
				return name, answer
			}))
			if err == nil || !strings.Contains(err.Error(), "forbidden") {
				t.Fatalf("err = %v, want the refusal", err)
			}
			if strings.Contains(err.Error(), "A part of it may be stored") != tc.partly {
				t.Errorf("error %q, want a part stored: %v", err, tc.partly)
			}
			if fake.reloads != 0 {
				t.Error("the settings were reloaded after a refusal")
			}
		})
	}
}

func TestDirectDeliveryReloadsWithoutARelay(t *testing.T) {
	fake := &fakeRoutes{}
	if err := DirectDelivery(context.Background(), fake.serve(t, nil)); err != nil {
		t.Fatal(err)
	}
	if fake.reloads != 1 || fake.destination != "'mx'" {
		t.Fatalf("%d reloads, destination %s", fake.reloads, fake.destination)
	}
}

func TestSetRelayChecksWhatIsStored(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(route map[string]any)
		want   string
	}{
		{"no login", func(route map[string]any) { route["auth"] = map[string]any{"@type": "None"} }, "without its login"},
		{"another user", func(route map[string]any) { route["auth"].(map[string]any)["username"] = "other" }, "without its login"},
		{"another host", func(route map[string]any) { route["host"] = "other.example.com" }, "host and port"},
		{"another port", func(route map[string]any) { route["port"] = 25 }, "host and port"},
		{"no route", func(route map[string]any) { route["name"] = "other" }, "host and port"},
		{"implicit TLS", func(route map[string]any) { route["implicitTls"] = true }, "the TLS settings of the relay"},
		{"any certificate", func(route map[string]any) { route["allowInvalidCerts"] = true }, "the TLS settings of the relay"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRoutes{}
			err := SetRelay(context.Background(), fake.serve(t, func(name string, _ map[string]any) (string, any) {
				if route := fake.routes["route-1"]; name == "x:MtaRoute/get" && route != nil {
					tc.change(route)
				}
				return "", nil
			}), Relay{Host: "smtp.example.com", User: "mailer", Password: "relay-secret"})
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "when Stalwart restarts") {
				t.Fatalf("err = %v, want %q and what happens at the next restart", err, tc.want)
			}
			if fake.reloads != 0 {
				t.Fatal("the settings were reloaded with a wrong route")
			}
		})
	}
}

func TestRelayErrorsNeverHoldThePassword(t *testing.T) {
	for _, password := range []string{"relay-secret", `re"lay\sec<ret`, " relay-secret "} {
		asJSON, err := json.Marshal(password)
		if err != nil {
			t.Fatal(err)
		}
		for form, echo := range map[string]string{"plain": password, "quoted": strconv.Quote(password), "JSON": string(asJSON)} {
			refused := map[string]any{"type": "invalidPatch", "description": "Invalid value " + echo + " for property"}
			for _, tc := range []struct {
				name    string
				routes  map[string]map[string]any
				method  string
				payload map[string]any
			}{
				{"new route", nil, "x:MtaRoute/set", map[string]any{"notCreated": map[string]any{"sm": refused}}},
				{"changed route", oldRoute(), "x:MtaRoute/set", map[string]any{"notUpdated": map[string]any{"route-1": refused}}},
				{"strategy", nil, "x:MtaOutboundStrategy/set", map[string]any{"notUpdated": map[string]any{"singleton": refused}}},
				{"reload", nil, "x:Action/set", map[string]any{"notCreated": map[string]any{"a": refused}}},
				{"method error", nil, "x:MtaRoute/set", nil},
				{"read back", nil, "x:MtaRoute/get", nil},
			} {
				t.Run(form+"/"+tc.name, func(t *testing.T) {
					fake := &fakeRoutes{routes: tc.routes}
					err := SetRelay(context.Background(), fake.serve(t, func(name string, _ map[string]any) (string, any) {
						switch {
						case name != tc.method, name == "x:MtaRoute/get" && fake.destination == "":
							return "", nil
						case tc.payload == nil:
							return "error", refused
						}
						return name, tc.payload
					}), Relay{Host: "smtp.example.com", User: "mailer", Password: password})
					if err == nil {
						t.Fatal("the refusal was lost")
					}
					if strings.Contains(err.Error(), strings.TrimSpace(echo)) || !strings.Contains(err.Error(), "not shown") {
						t.Fatalf("error %q", err)
					}
				})
			}
		}
	}
}
