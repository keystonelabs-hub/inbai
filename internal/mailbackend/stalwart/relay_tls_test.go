// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	testRoute    = "x:MtaRoute/set"
	testOutbound = "x:MtaOutboundStrategy/set"
	testStrategy = "x:MtaTlsStrategy/set"
	testReload   = "x:Action/set"
)

func testRelay() Relay {
	return Relay{Host: "smtp.example.com", User: "mailer", Password: "relay-secret"}
}

// strictStrategy is the TLS strategy of a relay with encryption.
func strictStrategy(startTLS string) map[string]map[string]any {
	return map[string]map[string]any{"tls-1": {
		"name": "inbai-relay", "startTls": startTLS, "allowInvalidCerts": false, "dane": "optional", "mtaSts": "optional",
	}}
}

// asStored is a rule as the fake keeps it.
func asStored(t *testing.T, rule expression) map[string]any {
	t.Helper()
	raw, err := json.Marshal(rule)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func adminRule() map[string]any {
	return map[string]any{
		"match": map[string]any{"0": map[string]any{"if": "rcpt_domain == 'partner.example'", "then": "'invalid-tls'"}},
		"else":  "'default'",
	}
}

// relayStartTLS is the startTls value that mail to the relay gets, or "loose"
// when it gets another strategy than the one of inbAI.
func (f *fakeRoutes) relayStartTLS() string {
	rule, _ := f.tlsRule.(map[string]any)
	if rule["else"] != "'inbai-relay'" || f.strategies["tls-1"] == nil || f.strategies["tls-1"]["allowInvalidCerts"] != false {
		return "loose"
	}
	value, _ := f.strategies["tls-1"]["startTls"].(string)
	return value
}

func (f *fakeRoutes) hasLogin() bool {
	auth, _ := f.routes["route-1"]["auth"].(map[string]any)
	return auth["@type"] == "Basic"
}

// changes serves the fake and records each call that changes something. After
// each call, after sees the state that the call left.
func changes(t *testing.T, fake *fakeRoutes, after func(call string)) (*Client, *[]string) {
	t.Helper()
	calls := &[]string{}
	return fake.serve(t, func(name string, args map[string]any) (string, any) {
		if !strings.HasSuffix(name, "/set") {
			return "", nil
		}
		*calls = append(*calls, name)
		answered, payload := fake.answer(name, args)
		if after != nil {
			after(name)
		}
		return answered, payload
	}), calls
}

func TestSetRelayStoresTheTLSStrategyFirst(t *testing.T) {
	fake := &fakeRoutes{}
	client, calls := changes(t, fake, func(call string) {
		if call == testStrategy && len(fake.routes) != 0 {
			t.Error("the relay was stored before its TLS strategy")
		}
		if fake.destination == "'inbai-relay'" && fake.relayStartTLS() != "require" {
			t.Errorf("after %s, mail to the relay has startTls %s", call, fake.relayStartTLS())
		}
	})
	if err := SetRelay(context.Background(), client, testRelay()); err != nil {
		t.Fatal(err)
	}
	if want := []string{testStrategy, testRoute, testOutbound, testReload}; !slices.Equal(*calls, want) {
		t.Errorf("calls %v, want %v", *calls, want)
	}
	if !reflect.DeepEqual(fake.strategies, strictStrategy("require")) {
		t.Errorf("strategy %v", fake.strategies)
	}
	want := map[string]any{
		"match": map[string]any{
			"0": map[string]any{"if": "is_local_domain(rcpt_domain) && retry_num > 0 && last_error == 'tls'", "then": "'invalid-tls'"},
			"1": map[string]any{"if": "is_local_domain(rcpt_domain)", "then": "'default'"},
		},
		"else": "'inbai-relay'",
	}
	if !reflect.DeepEqual(fake.tlsRule, want) {
		t.Errorf("tls rule %v", fake.tlsRule)
	}
}

func TestSetRelayStoresNoPasswordWithoutTheTLSStrategy(t *testing.T) {
	refused := map[string]any{"type": "forbidden", "description": "You are not authorized to perform this action"}
	for _, tc := range []struct {
		name    string
		method  string
		answer  string
		payload map[string]any
		change  func(fake *fakeRoutes)
		want    string
	}{
		{"no permission to list", "x:MtaTlsStrategy/query", "error", refused, nil, "run inbai upgrade, or inbai init again"},
		{"no permission to read", "x:MtaTlsStrategy/get", "error", refused, nil, "run inbai upgrade, or inbai init again"},
		{"no permission to change", testStrategy, "error", refused, nil, "run inbai upgrade, or inbai init again"},
		{"not created", testStrategy, testStrategy, map[string]any{"notCreated": map[string]any{"st": refused}}, nil, "run inbai upgrade, or inbai init again"},
		{"outbound rules not shown", "x:MtaOutboundStrategy/get", "x:MtaOutboundStrategy/get", map[string]any{"list": []any{}}, nil, "did not show"},
		{"missing", "", "", nil, func(fake *fakeRoutes) { fake.strategies = nil }, "as it was given"},
		{"startTls", "", "", nil, func(fake *fakeRoutes) { fake.strategies["tls-1"]["startTls"] = "optional" }, "as it was given"},
		{"allowInvalidCerts", "", "", nil, func(fake *fakeRoutes) { fake.strategies["tls-1"]["allowInvalidCerts"] = true }, "as it was given"},
		{"dane", "", "", nil, func(fake *fakeRoutes) { fake.strategies["tls-1"]["dane"] = "require" }, "as it was given"},
		{"mtaSts", "", "", nil, func(fake *fakeRoutes) { fake.strategies["tls-1"]["mtaSts"] = "disable" }, "as it was given"},
	} {
		for _, routes := range []map[string]map[string]any{nil, oldRoute()} {
			t.Run(tc.name, func(t *testing.T) {
				fake := &fakeRoutes{routes: routes}
				if routes != nil {
					fake.destination = "'inbai-relay'"
				}
				before := fake.destination
				err := SetRelay(context.Background(), fake.serve(t, func(name string, _ map[string]any) (string, any) {
					if name == tc.method {
						return tc.answer, tc.payload
					}
					if name == "x:MtaTlsStrategy/get" && tc.change != nil && fake.strategies != nil {
						tc.change(fake)
					}
					return "", nil
				}), testRelay())
				if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "password were not stored") {
					t.Fatalf("err = %v, want %q", err, tc.want)
				}
				if fake.hasLogin() || fake.destination != before || fake.reloads != 0 {
					t.Errorf("login stored %v, destination %q, %d reloads", fake.hasLogin(), fake.destination, fake.reloads)
				}
			})
		}
	}
}

func TestSetRelayStopsUsingARelayWithOtherRules(t *testing.T) {
	loose := map[string]any{"match": map[string]any{}, "else": "'default'"}
	for _, tc := range []struct {
		name  string
		inUse bool
		stuck bool
		route string
		want  string
	}{
		{"new relay", false, false, "", "use their MX records instead"},
		{"relay in use", true, false, "", "use their MX records instead"},
		{"another route", false, false, "'other-relay'", "use their MX records instead"},
		{"route cannot change", false, true, "", "inbai domain relay --off"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRoutes{}
			if tc.inUse {
				fake.routes, fake.destination = oldRoute(), "'inbai-relay'"
			}
			sets := 0
			err := SetRelay(context.Background(), fake.serve(t, func(name string, args map[string]any) (string, any) {
				if name != testOutbound {
					return "", nil
				}
				if sets++; sets > 1 && tc.stuck {
					return "error", map[string]any{"type": "serverFail"}
				}
				answered, payload := fake.answer(name, args)
				if tc.route == "" {
					fake.tlsRule = loose
				} else if sets == 1 {
					fake.destination = tc.route
				}
				return answered, payload
			}), testRelay())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if !tc.stuck && fake.destination != "'mx'" {
				t.Errorf("mail still goes to %s", fake.destination)
			}
			if tc.inUse && fake.hasLogin() {
				t.Error("the password was stored before the tls rule was right")
			}
			if tc.name == "another route" && !reflect.DeepEqual(fake.tlsRule, any(asStored(t, defaultTLSRule))) {
				t.Errorf("mail without a relay has the tls rule %v", fake.tlsRule)
			}
			if fake.reloads != 0 {
				t.Error("the settings were reloaded")
			}
		})
	}
}

func TestSetRelayAgainKeepsEncryptionAllTheWay(t *testing.T) {
	ours := asStored(t, relayTLSRule)
	for _, tc := range []struct {
		name       string
		strategies map[string]map[string]any
		rule       any
		loosen     bool
		calls      []string
	}{
		{"older relay", nil, nil, false, []string{testStrategy, testOutbound, testRoute, testOutbound, testReload}},
		{"same settings", strictStrategy("require"), ours, false, []string{testStrategy, testRoute, testOutbound, testReload}},
		{"strict again", strictStrategy("optional"), ours, false, []string{testStrategy, testRoute, testOutbound, testReload}},
		{"strategy gone", nil, ours, false, []string{testStrategy, testRoute, testOutbound, testReload}},
		{"changed by hand", strictStrategy("optional"), adminRule(), false, []string{testStrategy, testOutbound, testRoute, testOutbound, testReload}},
		{"unencrypted allowed", strictStrategy("require"), ours, true, []string{testStrategy, testRoute, testOutbound, testStrategy, testReload}},
		{"unencrypted allowed, older relay", nil, nil, true, []string{testStrategy, testOutbound, testRoute, testOutbound, testStrategy, testReload}},
		{"unencrypted still allowed", strictStrategy("optional"), ours, true, []string{testStrategy, testRoute, testOutbound, testReload}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRoutes{routes: oldRoute(), destination: "'inbai-relay'", strategies: tc.strategies, tlsRule: tc.rule}
			wasLoose := tc.loosen && fake.relayStartTLS() == "optional"
			client, calls := changes(t, fake, func(call string) {
				if fake.hasLogin() && !wasLoose && call != testStrategy && call != testReload && fake.relayStartTLS() != "require" {
					t.Errorf("after %s, mail to the relay has startTls %s", call, fake.relayStartTLS())
				}
			})
			relay := testRelay()
			relay.AllowUnencrypted = tc.loosen
			if err := SetRelay(context.Background(), client, relay); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(*calls, tc.calls) {
				t.Errorf("calls %v, want %v", *calls, tc.calls)
			}
			want := "require"
			if tc.loosen {
				want = "optional"
			}
			if got := fake.relayStartTLS(); got != want || !fake.hasLogin() {
				t.Errorf("startTls %s, want %s, login stored %v", got, want, fake.hasLogin())
			}
		})
	}
}

func TestAllowUnencryptedStillChecksCertificates(t *testing.T) {
	fake := &fakeRoutes{}
	relay := testRelay()
	relay.AllowUnencrypted = true
	if err := SetRelay(context.Background(), fake.serve(t, nil), relay); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fake.strategies, strictStrategy("optional")) || !reflect.DeepEqual(fake.tlsRule, any(asStored(t, relayTLSRule))) {
		t.Errorf("strategy %v rule %v", fake.strategies, fake.tlsRule)
	}
	if fake.routes["route-1"]["allowInvalidCerts"] != false {
		t.Errorf("route %v", fake.routes["route-1"]["allowInvalidCerts"])
	}
}

func TestAllowInvalidCertsIsStoredOnTheRoute(t *testing.T) {
	fake := &fakeRoutes{}
	relay := testRelay()
	relay.AllowInvalidCerts = true
	if err := SetRelay(context.Background(), fake.serve(t, nil), relay); err != nil {
		t.Fatal(err)
	}
	if fake.routes["route-1"]["allowInvalidCerts"] != true || !reflect.DeepEqual(fake.strategies, strictStrategy("require")) {
		t.Errorf("route %v strategy %v", fake.routes["route-1"]["allowInvalidCerts"], fake.strategies)
	}
}

func TestSetRelaySaysWhenItReplacesAnotherTLSRule(t *testing.T) {
	for _, tc := range []struct {
		name        string
		rule        any
		destination string
		want        int
	}{
		{"own rule, no relay", adminRule(), "", 1},
		{"own rule, relay in use", adminRule(), "'inbai-relay'", 1},
		{"rule of Stalwart", nil, "", 0},
		{"rule of inbAI", asStored(t, relayTLSRule), "'inbai-relay'", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRoutes{tlsRule: tc.rule, destination: tc.destination}
			var notices []string
			if err := SetRelay(context.Background(), fake.serve(t, nil), testRelay(), func(text string) { notices = append(notices, text) }); err != nil {
				t.Fatal(err)
			}
			if len(notices) != tc.want {
				t.Fatalf("notices %q, want %d", notices, tc.want)
			}
			if tc.want == 1 && (!strings.Contains(notices[0], "replaced") || !strings.Contains(notices[0], "partner.example")) {
				t.Errorf("notice %q does not name the old rule", notices[0])
			}
			if fake.relayStartTLS() != "require" {
				t.Errorf("tls rule %v", fake.tlsRule)
			}
		})
	}
}

func TestSetRelayShowsTheOldTLSRuleWhenAStepFails(t *testing.T) {
	refused := map[string]any{"type": "invalidPatch"}
	for _, tc := range []struct {
		name string
		// inUse is for a relay that mail already takes.
		inUse bool
		// fail answers the call instead of the fake. lost keeps the change of
		// the call and loses the answer.
		fail    string
		payload map[string]any
		lost    bool
		kept    bool
		notice  string
		want    string
	}{
		{"route refused", false, testRoute, map[string]any{"notCreated": map[string]any{"sm": refused}}, false, false, "may have been replaced", "A part of it may be stored"},
		{"both refused", false, testRoute + testOutbound, map[string]any{"notCreated": map[string]any{"sm": refused}, "notUpdated": map[string]any{"singleton": refused}}, false, true, "may have been replaced", "Its TLS settings are stored"},
		{"answer lost", false, testOutbound, nil, true, false, "may have been replaced", "Its TLS settings are stored"},
		{"relay in use, rules refused", true, testOutbound, map[string]any{"notUpdated": map[string]any{"singleton": refused}}, false, true, "may have been replaced", "password were not stored"},
		{"relay in use, answer lost", true, testOutbound, nil, true, false, "may have been replaced", "password were not stored"},
		{"relay in use, route refused", true, testRoute, map[string]any{"notUpdated": map[string]any{"route-1": refused}}, false, false, "was replaced", "A part of it may be stored"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRoutes{tlsRule: adminRule()}
			if tc.inUse {
				fake.routes, fake.destination = oldRoute(), "'inbai-relay'"
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				lost := false
				answer := httptest.NewRecorder()
				fake.write(t, answer, raw, func(name string, _ map[string]any) (string, any) {
					if !strings.Contains(tc.fail, name) {
						return "", nil
					}
					if lost = tc.lost; lost {
						return "", nil
					}
					return name, tc.payload
				})
				if lost {
					http.Error(w, "no answer", http.StatusInternalServerError)
					return
				}
				_, _ = w.Write(answer.Body.Bytes())
			}))
			t.Cleanup(srv.Close)
			var notices []string
			err := SetRelay(context.Background(), &Client{BaseURL: srv.URL, User: "operator@example.com", Password: "pw"}, testRelay(),
				func(text string) { notices = append(notices, text) })
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if len(notices) != 1 || !strings.Contains(notices[0], tc.notice) || !strings.Contains(notices[0], "partner.example") {
				t.Errorf("notices %q, want one that says the old rule %s", notices, tc.notice)
			}
			if kept := reflect.DeepEqual(fake.tlsRule, any(adminRule())); kept != tc.kept {
				t.Errorf("tls rule %v", fake.tlsRule)
			}
			if fake.reloads != 0 {
				t.Error("the settings were reloaded")
			}
		})
	}
}

func TestDirectDeliveryRemovesOnlyItsOwnTLSSettings(t *testing.T) {
	ours := asStored(t, relayTLSRule)
	namesOurs := map[string]any{"match": map[string]any{}, "else": "'inbai-relay'"}
	forbidden := map[string]any{"type": "forbidden", "description": "no"}
	for _, tc := range []struct {
		name       string
		strategies map[string]map[string]any
		rule       any
		forbid     bool
		wantRule   any
		kept       bool
		notices    int
		calls      []string
	}{
		{"ours", strictStrategy("require"), ours, false, stalwartTLSRule(), false, 0, []string{testRoute, testOutbound, testStrategy, testReload}},
		{"own rule of the operator", strictStrategy("require"), adminRule(), false, adminRule(), false, 0, []string{testRoute, testOutbound, testStrategy, testReload}},
		{"own rule that names the strategy", strictStrategy("require"), namesOurs, false, namesOurs, true, 1, []string{testRoute, testOutbound, testReload}},
		{"older relay", nil, nil, false, nil, false, 0, []string{testRoute, testOutbound, testReload}},
		{"older relay and role", nil, nil, true, nil, false, 0, []string{testRoute, testOutbound, testReload}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRoutes{routes: oldRoute(), destination: "'inbai-relay'", strategies: tc.strategies, tlsRule: tc.rule}
			var calls, notices []string
			client := fake.serve(t, func(name string, _ map[string]any) (string, any) {
				if strings.HasSuffix(name, "/set") {
					calls = append(calls, name)
				}
				if name == testStrategy && strings.Contains(toText(t, fake.tlsRule), "inbai-relay") {
					t.Error("the strategy was removed while a rule named it")
				}
				if tc.forbid && strings.HasPrefix(name, "x:MtaTlsStrategy/") {
					return "error", forbidden
				}
				return "", nil
			})
			if err := DirectDelivery(context.Background(), client, func(text string) { notices = append(notices, text) }); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(fake.tlsRule, tc.wantRule) {
				t.Errorf("tls rule %v, want %v", fake.tlsRule, tc.wantRule)
			}
			if (len(fake.strategies) == 1) != tc.kept || len(notices) != tc.notices {
				t.Errorf("strategies %v notices %q", fake.strategies, notices)
			}
			if !slices.Equal(calls, tc.calls) || fake.destination != "'mx'" || len(fake.routes) != 0 {
				t.Errorf("calls %v destination %s routes %d", calls, fake.destination, len(fake.routes))
			}
		})
	}
}

func toText(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestDirectDeliverySaysWhenTheStrategyIsLeft(t *testing.T) {
	fake := &fakeRoutes{routes: oldRoute(), destination: "'inbai-relay'", strategies: strictStrategy("require"), tlsRule: asStored(t, relayTLSRule)}
	err := DirectDelivery(context.Background(), fake.serve(t, func(name string, _ map[string]any) (string, any) {
		if name == testStrategy {
			return name, map[string]any{"notDestroyed": map[string]any{"tls-1": map[string]any{"type": "forbidden"}}}
		}
		return "", nil
	}))
	if err == nil || !strings.Contains(err.Error(), "uses their MX records") || !strings.Contains(err.Error(), "was not removed") {
		t.Fatalf("err = %v", err)
	}
	if fake.reloads != 1 || fake.destination != "'mx'" {
		t.Fatalf("%d reloads, destination %s", fake.reloads, fake.destination)
	}
}

// The password is refused in the middle of a run that loosens the strategy.
func TestSetRelayStaysStrictWhenTheRelayIsRefused(t *testing.T) {
	fake := &fakeRoutes{routes: oldRoute(), destination: "'inbai-relay'", strategies: strictStrategy("require"), tlsRule: asStored(t, relayTLSRule)}
	relay := testRelay()
	relay.AllowUnencrypted = true
	err := SetRelay(context.Background(), fake.serve(t, func(name string, _ map[string]any) (string, any) {
		if name == testRoute {
			return name, map[string]any{"notUpdated": map[string]any{"route-1": map[string]any{"type": "invalidPatch"}}}
		}
		return "", nil
	}), relay)
	if err == nil || fake.relayStartTLS() != "require" {
		t.Fatalf("err = %v, startTls %s", err, fake.relayStartTLS())
	}
}
