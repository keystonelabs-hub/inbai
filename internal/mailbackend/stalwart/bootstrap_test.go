// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestBootstrapCreatesDomainRolesAccountsAndKey(t *testing.T) {
	var methods []string
	var roleCreates []map[string]any
	certificates := &certificateServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jmap/" || r.Method != http.MethodPost {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "admin" || pass != "recovery-secret" {
			t.Errorf("basic auth = %q %q ok=%v", user, pass, ok)
		}
		name, args := oneCall(t, r.Body)
		methods = append(methods, name)
		switch name {
		case "x:Domain/set":
			create := args["create"].(map[string]any)["d1"].(map[string]any)
			if create["name"] != "example.com" {
				t.Errorf("domain name %v", create["name"])
			}
			writeMethod(w, name, "d", map[string]any{"created": map[string]any{"d1": map[string]any{"id": "dom"}}})
		case "x:SystemSettings/set":
			update := args["update"].(map[string]any)["singleton"].(map[string]any)
			if update["defaultHostname"] != "mail.example.com" || update["defaultDomainId"] != "dom" {
				t.Errorf("settings %v", update)
			}
			writeMethod(w, name, "s", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaStageData/set":
			update := args["update"].(map[string]any)["singleton"].(map[string]any)
			want := `{"addAuthResultsHeader":{"else":"true","match":{}}}`
			if got, _ := json.Marshal(update); string(got) != want {
				t.Errorf("mta stage data %s, want %s", got, want)
			}
			writeMethod(w, name, "m", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaInboundThrottle/query":
			writeMethod(w, name, "t", map[string]any{"ids": []string{}})
		case "x:MtaInboundThrottle/set":
			if _, ok := args["create"].(map[string]any)["sender"]; !ok {
				t.Errorf("throttle set %v", args)
			}
			writeMethod(w, name, "tc", map[string]any{"created": map[string]any{
				"sender": map[string]any{"id": "t1"}, "ip": map[string]any{"id": "t2"},
			}})
		case "x:Tracer/query":
			writeMethod(w, name, "l", map[string]any{"ids": []string{}})
		case "x:Tracer/set":
			want := `{"create":{"stdout":{"@type":"Stdout","ansi":false,"enable":true,"level":"info"}}}`
			if got, _ := json.Marshal(args); string(got) != want {
				t.Errorf("tracer set %s, want %s", got, want)
			}
			writeMethod(w, name, "lc", map[string]any{"created": map[string]any{"stdout": map[string]any{"id": "l1"}}})
		case "x:Role/query":
			writeMethod(w, name, "q", map[string]any{"ids": []string{}})
		case "x:Role/set":
			create := args["create"].(map[string]any)
			var key string
			var body map[string]any
			for createKey, value := range create {
				key = createKey
				body = value.(map[string]any)
			}
			roleCreates = append(roleCreates, body)
			id := "inbox-role"
			switch body["description"].(string) {
			case serviceRoleDescription:
				id = "service-role"
			case operatorRoleDescription:
				id = "operator-role"
			}
			writeMethod(w, name, "r", map[string]any{"created": map[string]any{key: map[string]any{"id": id}}})
		case "x:Account/set":
			create := args["create"].(map[string]any)
			for _, key := range []string{"operator", "svc"} {
				account := create[key].(map[string]any)
				if account["domainId"] != "dom" {
					t.Errorf("%s domain %v", key, account["domainId"])
				}
			}
			operatorRoles := create["operator"].(map[string]any)["roles"].(map[string]any)["roleIds"].(map[string]any)
			serviceRoles := create["svc"].(map[string]any)["roles"].(map[string]any)["roleIds"].(map[string]any)
			if operatorRoles["operator-role"] != true || serviceRoles["service-role"] != true || serviceRoles["operator-role"] == true {
				t.Errorf("operator roles %v service roles %v", operatorRoles, serviceRoles)
			}
			writeMethod(w, name, "a", map[string]any{
				"created": map[string]any{
					"operator": map[string]any{"id": "op"},
					"svc":      map[string]any{"id": "svc-id"},
				},
			})
		case "x:ApiKey/query":
			writeMethod(w, name, "q", map[string]any{"accountId": "svc-id", "ids": []string{"key"}})
		case "x:ApiKey/set":
			if args["accountId"] != "svc-id" {
				t.Errorf("api key account %v", args["accountId"])
			}
			writeMethod(w, name, "k", map[string]any{"created": map[string]any{"k1": map[string]any{"id": "key", "secret": "shown-once"}}})
		case "x:Certificate/query", "x:Certificate/get", "x:Certificate/set":
			certificates.answer(t, w, name, args)
		default:
			t.Errorf("unexpected method %s", name)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	result, err := Bootstrap(context.Background(), &Client{
		BaseURL:  srv.URL,
		User:     "admin",
		Password: "recovery-secret",
	}, Input{
		Domain:           "example.com",
		Hostname:         "mail.example.com",
		OperatorPassword: "operator-secret",
		CreateAPIKey:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.DomainID != "dom" || result.ServiceAccountID != "svc-id" || result.OperatorAccountID != "op" || result.APIKey != "shown-once" || len(result.CertSHA256) != 64 {
		t.Fatalf("result %+v", result)
	}
	want := []string{
		"x:Domain/set",
		"x:SystemSettings/set",
		"x:MtaStageData/set",
		"x:MtaInboundThrottle/query",
		"x:MtaInboundThrottle/set",
		"x:Tracer/query",
		"x:Tracer/set",
		"x:Role/query",
		"x:Role/set",
		"x:Role/query",
		"x:Role/set",
		"x:Role/query",
		"x:Role/set",
		"x:Account/set",
		"x:Certificate/query",
		"x:Certificate/set",
		"x:ApiKey/set",
		"x:ApiKey/query",
	}
	if strings.Join(methods, ",") != strings.Join(want, ",") {
		t.Fatalf("methods %v", methods)
	}
	if len(roleCreates) != 3 {
		t.Fatalf("roles %d", len(roleCreates))
	}
	for _, role := range roleCreates {
		perms := role["enabledPermissions"].(map[string]any)
		if perms["emailReceive"] != true || perms["authenticate"] != true {
			t.Errorf("role %v missing inbox permissions", role["description"])
		}
	}
	servicePerms := roleCreates[1]["enabledPermissions"].(map[string]any)
	if servicePerms["impersonate"] != true || servicePerms["sysAccountCreate"] != true {
		t.Errorf("service permissions %v", servicePerms)
	}
	if _, ok := servicePerms["sysMtaRouteCreate"]; ok {
		t.Error("service role can change outbound routes")
	}
	operatorPerms := roleCreates[2]["enabledPermissions"].(map[string]any)
	if operatorPerms["sysMtaRouteCreate"] != true || operatorPerms["sysMtaOutboundStrategyUpdate"] != true {
		t.Errorf("operator permissions %v", operatorPerms)
	}
	for _, name := range []string{
		"sysActionCreate", "actionReloadSettings",
		"sysMtaTlsStrategyGet", "sysMtaTlsStrategyQuery", "sysMtaTlsStrategyCreate", "sysMtaTlsStrategyUpdate", "sysMtaTlsStrategyDestroy",
	} {
		if operatorPerms[name] != true {
			t.Errorf("the operator role lacks %s", name)
		}
		if _, ok := servicePerms[name]; ok {
			t.Errorf("the service role has %s", name)
		}
	}
	inboxPerms := roleCreates[0]["enabledPermissions"].(map[string]any)
	if _, ok := inboxPerms["impersonate"]; ok {
		t.Error("inbox role can impersonate")
	}
	if servicePerms["unlimitedRequests"] != true || operatorPerms["unlimitedRequests"] != true {
		t.Error("the service or operator role lacks unlimitedRequests")
	}
	if _, ok := inboxPerms["unlimitedRequests"]; ok {
		t.Error("the inbox role holds unlimitedRequests")
	}
	// unlimitedUploads lifts the upload size cap, which no role needs.
	for i, role := range roleCreates {
		if _, ok := role["enabledPermissions"].(map[string]any)["unlimitedUploads"]; ok {
			t.Errorf("role %d holds unlimitedUploads", i)
		}
	}
}

func TestBootstrapReusesExistingDomainAndRoles(t *testing.T) {
	var methods []string
	certificates := &certificateServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, args := oneCall(t, r.Body)
		methods = append(methods, name)
		switch name {
		case "x:Domain/set":
			writeMethod(w, name, "d", map[string]any{
				"notCreated": map[string]any{
					"d1": map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "dom"}},
				},
			})
		case "x:SystemSettings/set":
			writeMethod(w, name, "s", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaStageData/set":
			writeMethod(w, name, "m", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaInboundThrottle/query", "x:MtaInboundThrottle/get":
			answerThrottles(w, name, currentThrottles())
		case "x:Tracer/query", "x:Tracer/get":
			answerTracers(w, name, currentTracers())
		case "x:Role/query":
			writeMethod(w, name, "q", map[string]any{"ids": []string{"inbox-role", "service-role"}})
		case "x:Role/get":
			writeMethod(w, name, "g", map[string]any{"list": currentRoles()})
		case "x:Account/set":
			if _, update := args["update"]; update {
				operator := args["update"].(map[string]any)["op"].(map[string]any)
				roles := operator["roles"].(map[string]any)["roleIds"].(map[string]any)
				if roles["operator-role"] != true {
					t.Errorf("rerun roles %v", roles)
				}
				if _, ok := operator["credentials"]; ok {
					t.Error("rerun changed the operator password without being asked")
				}
				writeMethod(w, name, "u", map[string]any{"updated": map[string]any{"op": nil}})
				return
			}
			writeMethod(w, name, "a", map[string]any{
				"notCreated": map[string]any{
					"operator": map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "op"}},
					"svc":      map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "svc-id"}},
				},
			})
		case "x:ApiKey/set", "x:ApiKey/query":
			t.Errorf("%s on a rerun that asked for no new key", name)
		case "x:Certificate/query", "x:Certificate/get", "x:Certificate/set":
			certificates.answer(t, w, name, args)
		default:
			t.Errorf("unexpected method %s", name)
		}
	}))
	defer srv.Close()

	result, err := Bootstrap(context.Background(), &Client{BaseURL: srv.URL, User: "admin", Password: "pw"}, Input{
		Domain:           "example.com",
		OperatorPassword: "operator-secret",
		CreateAPIKey:     false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.DomainID != "dom" || result.APIKey != "" || result.Hostname != "mail.example.com" {
		t.Fatalf("result %+v", result)
	}
	for _, method := range methods {
		if method == "x:Role/set" || method == "x:ApiKey/set" || method == "x:Tracer/set" {
			t.Fatalf("created new objects: %v", methods)
		}
	}
}

// currentRoles is a Role/get list of the three inbAI roles that already hold
// every permission this version grants.
func currentRoles() []map[string]any {
	return []map[string]any{
		{"id": "inbox-role", "description": inboxRoleDescription, "enabledPermissions": permSet(inboxPermissions)},
		{"id": "service-role", "description": serviceRoleDescription, "enabledPermissions": permSet(servicePermissions)},
		{"id": "operator-role", "description": operatorRoleDescription, "enabledPermissions": permSet(operatorPermissions)},
	}
}

func without(names []string, drop ...string) map[string]bool {
	out := permSet(names)
	for _, name := range drop {
		delete(out, name)
	}
	return out
}

func TestRolesGrantDeletePermissions(t *testing.T) {
	inbox, service, operator := permSet(inboxPermissions), permSet(servicePermissions), permSet(operatorPermissions)
	if !inbox["jmapEmailDestroy"] || !service["jmapEmailDestroy"] || !operator["jmapEmailDestroy"] {
		t.Error("a role cannot destroy email, so message delete and retention fail")
	}
	if !service["sysAccountDestroy"] || !operator["sysAccountDestroy"] {
		t.Error("the service role cannot destroy accounts, so inbox delete fails")
	}
	if inbox["sysAccountDestroy"] {
		t.Error("the inbox role can destroy accounts")
	}
}

func TestBootstrapGrantsMissingPermissionsToExistingRoles(t *testing.T) {
	updates := map[string]map[string]any{}
	certificates := &certificateServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, args := oneCall(t, r.Body)
		switch name {
		case "x:Domain/set":
			writeMethod(w, name, "d", map[string]any{"notCreated": map[string]any{
				"d1": map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "dom"}},
			}})
		case "x:SystemSettings/set":
			writeMethod(w, name, "s", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaStageData/set":
			writeMethod(w, name, "m", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaInboundThrottle/query", "x:MtaInboundThrottle/get":
			answerThrottles(w, name, currentThrottles())
		case "x:Tracer/query", "x:Tracer/get":
			answerTracers(w, name, currentTracers())
		case "x:Role/query":
			writeMethod(w, name, "q", map[string]any{"ids": []string{"inbox-role", "service-role", "operator-role"}})
		case "x:Role/get":
			// An install from before this change: no destroy permissions, and
			// one permission an operator added to the inbox role by hand.
			oldInbox := without(inboxPermissions, "jmapEmailDestroy")
			oldInbox["jmapVacationResponseGet"] = true
			writeMethod(w, name, "g", map[string]any{"list": []map[string]any{
				{"id": "inbox-role", "description": inboxRoleDescription, "enabledPermissions": oldInbox},
				{"id": "service-role", "description": serviceRoleDescription, "enabledPermissions": without(servicePermissions, "jmapEmailDestroy", "sysAccountDestroy")},
				{"id": "operator-role", "description": operatorRoleDescription, "enabledPermissions": permSet(operatorPermissions)},
			}})
		case "x:Role/set":
			if _, ok := args["create"]; ok {
				t.Errorf("created a role that exists: %v", args)
			}
			update, _ := args["update"].(map[string]any)
			for id, patch := range update {
				updates[id] = patch.(map[string]any)
				writeMethod(w, name, "p", map[string]any{"updated": map[string]any{id: nil}})
			}
		case "x:Account/set":
			if _, ok := args["update"]; ok {
				writeMethod(w, name, "u", map[string]any{"updated": map[string]any{"op": nil}})
				return
			}
			writeMethod(w, name, "a", map[string]any{"notCreated": map[string]any{
				"operator": map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "op"}},
				"svc":      map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "svc-id"}},
			}})
		case "x:Certificate/query", "x:Certificate/get", "x:Certificate/set":
			certificates.answer(t, w, name, args)
		default:
			t.Errorf("unexpected method %s", name)
		}
	}))
	defer srv.Close()

	result, err := Bootstrap(context.Background(), &Client{BaseURL: srv.URL, User: "admin", Password: "pw"}, Input{
		Domain:           "example.com",
		OperatorPassword: "operator-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.InboxRoleID != "inbox-role" || result.ServiceRoleID != "service-role" {
		t.Fatalf("result %+v", result)
	}
	if len(updates) != 2 || updates["operator-role"] != nil {
		t.Fatalf("updates %v, want the inbox and service roles only", updates)
	}
	for id, want := range map[string][]string{"inbox-role": inboxPermissions, "service-role": servicePermissions} {
		if len(updates[id]) != 1 {
			t.Errorf("%s patch %v changes more than enabledPermissions", id, updates[id])
		}
		perms, _ := updates[id]["enabledPermissions"].(map[string]any)
		for _, name := range want {
			if perms[name] != true {
				t.Errorf("%s update lacks %s", id, name)
			}
		}
	}
	inboxPerms := updates["inbox-role"]["enabledPermissions"].(map[string]any)
	if inboxPerms["jmapVacationResponseGet"] != true {
		t.Error("the update dropped a permission the operator added")
	}
	if len(inboxPerms) != len(inboxPermissions)+1 {
		t.Errorf("inbox role has %d permissions, want %d", len(inboxPerms), len(inboxPermissions)+1)
	}
}

// An install from before the limit permission gets it on its service and
// operator roles when init runs again. The inbox role is left alone.
func TestBootstrapGrantsTheLimitPermissionOnARerun(t *testing.T) {
	limits := []string{"unlimitedRequests"}
	updates := map[string]map[string]any{}
	certificates := &certificateServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, args := oneCall(t, r.Body)
		switch name {
		case "x:Domain/set":
			writeMethod(w, name, "d", map[string]any{"notCreated": map[string]any{
				"d1": map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "dom"}},
			}})
		case "x:SystemSettings/set":
			writeMethod(w, name, "s", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaStageData/set":
			writeMethod(w, name, "m", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaInboundThrottle/query", "x:MtaInboundThrottle/get":
			answerThrottles(w, name, currentThrottles())
		case "x:Tracer/query", "x:Tracer/get":
			answerTracers(w, name, currentTracers())
		case "x:Role/query":
			writeMethod(w, name, "q", map[string]any{"ids": []string{"inbox-role", "service-role", "operator-role"}})
		case "x:Role/get":
			writeMethod(w, name, "g", map[string]any{"list": []map[string]any{
				{"id": "inbox-role", "description": inboxRoleDescription, "enabledPermissions": permSet(inboxPermissions)},
				{"id": "service-role", "description": serviceRoleDescription, "enabledPermissions": without(servicePermissions, limits...)},
				{"id": "operator-role", "description": operatorRoleDescription, "enabledPermissions": without(operatorPermissions, limits...)},
			}})
		case "x:Role/set":
			update, _ := args["update"].(map[string]any)
			for id, patch := range update {
				updates[id] = patch.(map[string]any)
				writeMethod(w, name, "p", map[string]any{"updated": map[string]any{id: nil}})
			}
		case "x:Account/set":
			if _, ok := args["update"]; ok {
				writeMethod(w, name, "u", map[string]any{"updated": map[string]any{"op": nil}})
				return
			}
			writeMethod(w, name, "a", map[string]any{"notCreated": map[string]any{
				"operator": map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "op"}},
				"svc":      map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "svc-id"}},
			}})
		case "x:Certificate/query", "x:Certificate/get", "x:Certificate/set":
			certificates.answer(t, w, name, args)
		default:
			t.Errorf("unexpected method %s", name)
		}
	}))
	defer srv.Close()

	if _, err := Bootstrap(context.Background(), &Client{BaseURL: srv.URL, User: "admin", Password: "pw"}, Input{
		Domain:           "example.com",
		OperatorPassword: "operator-secret",
	}); err != nil {
		t.Fatal(err)
	}
	if len(updates) != 2 || updates["inbox-role"] != nil {
		t.Fatalf("updates %v, want the service and operator roles only", updates)
	}
	for _, id := range []string{"service-role", "operator-role"} {
		perms, _ := updates[id]["enabledPermissions"].(map[string]any)
		for _, name := range limits {
			if perms[name] != true {
				t.Errorf("%s update lacks %s", id, name)
			}
		}
		if _, ok := perms["unlimitedUploads"]; ok {
			t.Errorf("%s update adds unlimitedUploads", id)
		}
	}
}

func TestBootstrapReportsARefusedRoleUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, _ := oneCall(t, r.Body)
		switch name {
		case "x:Domain/set":
			writeMethod(w, name, "d", map[string]any{"created": map[string]any{"d1": map[string]any{"id": "dom"}}})
		case "x:SystemSettings/set":
			writeMethod(w, name, "s", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaStageData/set":
			writeMethod(w, name, "m", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaInboundThrottle/query", "x:MtaInboundThrottle/get":
			answerThrottles(w, name, currentThrottles())
		case "x:Tracer/query", "x:Tracer/get":
			answerTracers(w, name, currentTracers())
		case "x:Role/query":
			writeMethod(w, name, "q", map[string]any{"ids": []string{"inbox-role"}})
		case "x:Role/get":
			writeMethod(w, name, "g", map[string]any{"list": []map[string]any{
				{"id": "inbox-role", "description": inboxRoleDescription, "enabledPermissions": without(inboxPermissions, "jmapEmailDestroy")},
			}})
		case "x:Role/set":
			writeMethod(w, name, "p", map[string]any{"notUpdated": map[string]any{
				"inbox-role": map[string]any{"type": "invalidProperties", "description": "unknown permission"},
			}})
		default:
			t.Errorf("unexpected method %s", name)
		}
	}))
	defer srv.Close()

	_, err := Bootstrap(context.Background(), &Client{BaseURL: srv.URL, User: "admin", Password: "pw"}, Input{
		Domain:           "example.com",
		OperatorPassword: "operator-secret",
	})
	if err == nil || !strings.Contains(err.Error(), "unknown permission") {
		t.Fatalf("err = %v", err)
	}
}

func TestBootstrapResetsAnExistingOperatorPassword(t *testing.T) {
	var update map[string]any
	certificates := &certificateServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, args := oneCall(t, r.Body)
		switch name {
		case "x:Domain/set":
			writeMethod(w, name, "d", map[string]any{"created": map[string]any{"d1": map[string]any{"id": "dom"}}})
		case "x:SystemSettings/set":
			writeMethod(w, name, "s", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaStageData/set":
			writeMethod(w, name, "m", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaInboundThrottle/query", "x:MtaInboundThrottle/get":
			answerThrottles(w, name, currentThrottles())
		case "x:Tracer/query", "x:Tracer/get":
			answerTracers(w, name, currentTracers())
		case "x:Role/query":
			writeMethod(w, name, "q", map[string]any{"ids": []string{"r"}})
		case "x:Role/get":
			writeMethod(w, name, "g", map[string]any{"list": currentRoles()})
		case "x:Account/set":
			if raw, ok := args["update"]; ok {
				update = raw.(map[string]any)["op"].(map[string]any)
				writeMethod(w, name, "u", map[string]any{"updated": map[string]any{"op": nil}})
				return
			}
			writeMethod(w, name, "a", map[string]any{"notCreated": map[string]any{
				"operator": map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "op"}},
				"svc":      map[string]any{"type": "alreadyExists", "objectId": map[string]any{"id": "svc-id"}},
			}})
		case "x:Certificate/query", "x:Certificate/get", "x:Certificate/set":
			certificates.answer(t, w, name, args)
		default:
			t.Errorf("unexpected method %s", name)
		}
	}))
	defer srv.Close()

	_, err := Bootstrap(context.Background(), &Client{BaseURL: srv.URL, User: "admin", Password: "pw"}, Input{
		Domain:                "example.com",
		OperatorPassword:      "new-operator-secret",
		ResetOperatorPassword: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	creds, _ := update["credentials"].(map[string]any)
	first, _ := creds["0"].(map[string]any)
	if first["@type"] != "Password" || first["secret"] != "new-operator-secret" || len(creds) != 1 {
		t.Fatalf("operator update %v", update)
	}
	roles := update["roles"].(map[string]any)["roleIds"].(map[string]any)
	if roles["operator-role"] != true {
		t.Fatalf("roles %v", roles)
	}
}

func TestCheckAPIKeyTellsRejectedFromUnchecked(t *testing.T) {
	for _, tc := range []struct {
		status   int
		ok       bool
		rejected bool
	}{
		{http.StatusOK, true, false},
		{http.StatusUnauthorized, false, true},
		{http.StatusForbidden, false, true},
		{http.StatusInternalServerError, false, false},
		{http.StatusServiceUnavailable, false, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/jmap/" || r.Header.Get("Authorization") != "Bearer the-key" {
				t.Errorf("request %s %s %q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
			}
			if name, _ := oneCall(t, r.Body); name != "Core/echo" {
				t.Errorf("method %s", name)
			}
			w.WriteHeader(tc.status)
		}))
		err := CheckAPIKey(context.Background(), &Client{BaseURL: srv.URL, APIKey: "the-key"})
		srv.Close()
		if (err == nil) != tc.ok || errors.Is(err, ErrAPIKeyRejected) != tc.rejected {
			t.Errorf("HTTP %d: err %v", tc.status, err)
		}
	}

	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	err := CheckAPIKey(context.Background(), &Client{BaseURL: url, APIKey: "the-key"})
	if err == nil || errors.Is(err, ErrAPIKeyRejected) {
		t.Fatalf("unreachable server: err %v", err)
	}
}

// apiKeyServer is Stalwart's API key calls. The service account svc-id has two
// earlier keys and the new key key-new. Another account has key-other, which
// Stalwart does not list for svc-id. It records the account and ids of each
// destroy call. With destroyFails it refuses them.
func apiKeyServer(t *testing.T, destroyFails bool) (*httptest.Server, *[]string, *[]string) {
	t.Helper()
	var methods, destroyed []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, args := oneCall(t, r.Body)
		methods = append(methods, name)
		switch name {
		case "x:ApiKey/query":
			ids := []string{"key-other"}
			if args["accountId"] == "svc-id" {
				ids = []string{"key-old-1", "key-new", "key-old-2"}
			}
			writeMethod(w, name, "q", map[string]any{"accountId": args["accountId"], "ids": ids})
		case "x:ApiKey/set":
			if _, ok := args["create"]; ok {
				writeMethod(w, name, "k", map[string]any{"created": map[string]any{"k1": map[string]any{"id": "key-new", "secret": "shown-once"}}})
				return
			}
			if args["accountId"] != "svc-id" {
				t.Errorf("destroy for account %v", args["accountId"])
			}
			ids, _ := args["destroy"].([]any)
			for _, id := range ids {
				destroyed = append(destroyed, id.(string))
			}
			if destroyFails {
				writeMethod(w, name, "d", map[string]any{"notDestroyed": map[string]any{"key-old-1": map[string]any{"type": "forbidden"}}})
				return
			}
			writeMethod(w, name, "d", map[string]any{"destroyed": ids})
		default:
			t.Errorf("unexpected method %s", name)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &destroyed, &methods
}

func TestCreateAPIKeyRemovesTheServiceAccountsEarlierKeys(t *testing.T) {
	srv, destroyed, methods := apiKeyServer(t, false)
	secret, err := CreateAPIKey(context.Background(), &Client{BaseURL: srv.URL, User: "admin", Password: "pw"}, "svc-id")
	if err != nil || secret != "shown-once" {
		t.Fatalf("secret %q, err %v", secret, err)
	}
	if got := strings.Join(*destroyed, ","); got != "key-old-1,key-old-2" {
		t.Fatalf("destroyed %q, want the two earlier keys of the service account only", got)
	}
	if got := strings.Join(*methods, ","); got != "x:ApiKey/set,x:ApiKey/query,x:ApiKey/set" {
		t.Fatalf("methods %s: the new key is created before the others are removed", got)
	}
}

func TestCreateAPIKeyFailsWhenAnEarlierKeyStaysAndGivesNoSecret(t *testing.T) {
	srv, _, _ := apiKeyServer(t, true)
	secret, err := CreateAPIKey(context.Background(), &Client{BaseURL: srv.URL, User: "admin", Password: "pw"}, "svc-id")
	if err == nil || !strings.Contains(err.Error(), "earlier keys of the service account could not be removed") ||
		!strings.Contains(err.Error(), "Run init again") {
		t.Fatalf("err = %v", err)
	}
	if secret != "" {
		t.Fatal("a secret came back with the error")
	}
}

func TestBootstrapRejectsAFailedCreate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeMethod(w, "x:Domain/set", "d", map[string]any{
			"notCreated": map[string]any{
				"d1": map[string]any{"type": "invalidProperties", "description": "bad name"},
			},
		})
	}))
	defer srv.Close()

	_, err := Bootstrap(context.Background(), &Client{BaseURL: srv.URL, User: "admin", Password: "pw"}, Input{
		Domain:           "example.com",
		OperatorPassword: "operator-secret",
		CreateAPIKey:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "invalidProperties") {
		t.Fatalf("err = %v", err)
	}
}

func TestBootstrapStopsWhenTheAuthResultsSettingIsRefused(t *testing.T) {
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, _ := oneCall(t, r.Body)
		methods = append(methods, name)
		switch name {
		case "x:Domain/set":
			writeMethod(w, name, "d", map[string]any{"created": map[string]any{"d1": map[string]any{"id": "dom"}}})
		case "x:SystemSettings/set":
			writeMethod(w, name, "s", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaStageData/set":
			writeMethod(w, name, "m", map[string]any{"notUpdated": map[string]any{
				"singleton": map[string]any{"type": "invalidProperties", "description": "addAuthResultsHeader"},
			}})
		default:
			t.Errorf("went on to %s after the setting was refused", name)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	_, err := Bootstrap(context.Background(), &Client{BaseURL: srv.URL, User: "admin", Password: "pw"}, Input{
		Domain:           "example.com",
		OperatorPassword: "operator-secret",
	})
	if err == nil || !strings.Contains(err.Error(), "addAuthResultsHeader") {
		t.Fatalf("err = %v, methods %v", err, methods)
	}
}

// stalwartThrottles is the throttle list Stalwart 1.x has after its first
// start outside recovery mode, as the real server returned it.
func stalwartThrottles() []map[string]any {
	return []map[string]any{
		{"id": "sender-t", "description": "Sender address to recipient throttle", "enable": true,
			"key": map[string]any{"senderDomain": true, "rcpt": true}, "match": map[string]any{"match": map[string]any{}, "else": "true"},
			"rate": map[string]any{"count": 25, "period": 3600000}},
		{"id": "ip-t", "description": "Sender IP throttle", "enable": true,
			"key": map[string]any{"remoteIp": true}, "match": map[string]any{"match": map[string]any{}, "else": "true"},
			"rate": map[string]any{"count": 5, "period": 1000}},
	}
}

// currentThrottles is the list after Bootstrap changed it, so a rerun sends no update.
func currentThrottles() []map[string]any {
	list := stalwartThrottles()
	list[0]["match"] = signedOutOnly
	list[0]["rate"] = map[string]any{"count": 100, "period": 3600000}
	return list
}

func answerThrottles(w http.ResponseWriter, name string, list []map[string]any) {
	if name == "x:MtaInboundThrottle/query" {
		ids := []string{}
		for _, one := range list {
			ids = append(ids, one["id"].(string))
		}
		writeMethod(w, name, "t", map[string]any{"ids": ids})
		return
	}
	writeMethod(w, name, "tg", map[string]any{"list": list})
}

// throttleServer answers the throttle calls from list and records each set.
func throttleServer(t *testing.T, list []map[string]any, sets *[]map[string]any) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, args := oneCall(t, r.Body)
		switch name {
		case "x:MtaInboundThrottle/query", "x:MtaInboundThrottle/get":
			answerThrottles(w, name, list)
		case "x:MtaInboundThrottle/set":
			*sets = append(*sets, args)
			if update, ok := args["update"].(map[string]any); ok {
				updated := map[string]any{}
				for id := range update {
					updated[id] = nil
				}
				writeMethod(w, name, "tu", map[string]any{"updated": updated})
				return
			}
			writeMethod(w, name, "tc", map[string]any{"created": map[string]any{
				"sender": map[string]any{"id": "t1"}, "ip": map[string]any{"id": "t2"},
			}})
		default:
			t.Errorf("unexpected method %s", name)
		}
	}))
}

func TestBootstrapExemptsSignedInSendsFromTheSenderThrottle(t *testing.T) {
	var sets []map[string]any
	srv := throttleServer(t, stalwartThrottles(), &sets)
	defer srv.Close()
	if err := exemptSignedInFromSenderThrottle(context.Background(), &Client{BaseURL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	if len(sets) != 1 {
		t.Fatalf("throttle sets %v, want one", sets)
	}
	got, _ := json.Marshal(sets[0])
	want := `{"update":{"sender-t":{"match":{"else":"is_empty(authenticated_as)","match":{}},"rate":{"count":100,"period":3600000}}}}`
	if string(got) != want {
		t.Fatalf("throttle set %s, want %s", got, want)
	}
}

func TestBootstrapLeavesThrottlesAlone(t *testing.T) {
	edited := stalwartThrottles()
	edited[0]["match"] = map[string]any{"match": map[string]any{"0": map[string]any{"if": "is_local_domain(sender_domain)", "then": "false"}}, "else": "true"}
	ipOnly := stalwartThrottles()[1:]
	for name, list := range map[string][]map[string]any{
		"rerun":              currentThrottles(),
		"operator edit":      edited,
		"no sender throttle": ipOnly,
		"wider key":          {{"id": "x", "key": map[string]any{"senderDomain": true, "rcpt": true, "remoteIp": true}, "match": map[string]any{"match": map[string]any{}, "else": "true"}}},
	} {
		var sets []map[string]any
		srv := throttleServer(t, list, &sets)
		if err := exemptSignedInFromSenderThrottle(context.Background(), &Client{BaseURL: srv.URL}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		srv.Close()
		if len(sets) != 0 {
			t.Errorf("%s: throttle sets %v, want none", name, sets)
		}
	}
}

func TestBootstrapRaisesTheSenderRateOnAnInitialisedInstall(t *testing.T) {
	signedOut := func(rate map[string]any) []map[string]any {
		list := stalwartThrottles()
		list[0]["match"] = signedOutOnly
		list[0]["rate"] = rate
		return list
	}
	operatorMatch := map[string]any{"match": map[string]any{"0": map[string]any{"if": "is_local_domain(sender_domain)", "then": "false"}}, "else": "true"}
	otherKey := signedOut(map[string]any{"count": 25, "period": 3600000})
	otherKey[0]["key"] = map[string]any{"senderDomain": true}
	ownMatch := stalwartThrottles()
	ownMatch[0]["match"] = operatorMatch
	otherPeriod := signedOut(map[string]any{"count": 25, "period": 1000})
	for name, tc := range map[string]struct {
		list []map[string]any
		want string
	}{
		"signed-out match, 25": {signedOut(map[string]any{"count": 25, "period": 3600000}),
			`{"update":{"sender-t":{"rate":{"count":100,"period":3600000}}}}`},
		"signed-out match, 25.0": {signedOut(map[string]any{"count": 25.0, "period": 3600000.0}),
			`{"update":{"sender-t":{"rate":{"count":100,"period":3600000}}}}`},
		"operator rate of 50":   {signedOut(map[string]any{"count": 50, "period": 3600000}), ""},
		"operator period":       {otherPeriod, ""},
		"operator match, 25":    {ownMatch, ""},
		"other key, 25":         {otherKey, ""},
		"rerun at 100":          {currentThrottles(), ""},
		"no rate in the answer": {signedOut(nil), ""},
	} {
		var sets []map[string]any
		srv := throttleServer(t, tc.list, &sets)
		if err := exemptSignedInFromSenderThrottle(context.Background(), &Client{BaseURL: srv.URL}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		srv.Close()
		if tc.want == "" {
			if len(sets) != 0 {
				t.Errorf("%s: throttle sets %v, want none", name, sets)
			}
			continue
		}
		if len(sets) != 1 {
			t.Errorf("%s: throttle sets %v, want one", name, sets)
			continue
		}
		if got, _ := json.Marshal(sets[0]); string(got) != tc.want {
			t.Errorf("%s: throttle set %s, want %s", name, got, tc.want)
		}
	}
}

func TestIsSignedOutOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		match throttleMatch
		want  bool
	}{
		"inbAI's match": {throttleMatch{Match: map[string]any{}, Else: "is_empty(authenticated_as)"}, true},
		"no match map":  {throttleMatch{Else: "is_empty(authenticated_as)"}, true},
		"default":       {throttleMatch{Match: map[string]any{}, Else: "true"}, false},
		"other else":    {throttleMatch{Match: map[string]any{}, Else: "false"}, false},
		"has a rule":    {throttleMatch{Match: map[string]any{"0": map[string]any{"if": "x", "then": "y"}}, Else: "is_empty(authenticated_as)"}, false},
	} {
		if got := isSignedOutOnly(tc.match); got != tc.want {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func TestBootstrapCreatesTheThrottlesOnANewInstall(t *testing.T) {
	var sets []map[string]any
	srv := throttleServer(t, nil, &sets)
	defer srv.Close()
	if err := exemptSignedInFromSenderThrottle(context.Background(), &Client{BaseURL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	if len(sets) != 1 {
		t.Fatalf("throttle sets %v, want one create", sets)
	}
	create, _ := sets[0]["create"].(map[string]any)
	sender, _ := create["sender"].(map[string]any)
	ip, _ := create["ip"].(map[string]any)
	if len(create) != 2 || sender == nil || ip == nil {
		t.Fatalf("create %v, want the sender and IP throttles", create)
	}
	for name, check := range map[string]struct {
		body  map[string]any
		match string
	}{
		"sender": {sender, `{"else":"is_empty(authenticated_as)","match":{}}`},
		"ip":     {ip, `{"else":"true","match":{}}`},
	} {
		if got, _ := json.Marshal(check.body["match"]); string(got) != check.match {
			t.Errorf("%s match %s, want %s", name, got, check.match)
		}
		if check.body["enable"] != true {
			t.Errorf("%s is not enabled: %v", name, check.body)
		}
	}
	if got, _ := json.Marshal(sender["rate"]); string(got) != `{"count":100,"period":3600000}` {
		t.Errorf("sender rate %s", got)
	}
	if got, _ := json.Marshal(ip["rate"]); string(got) != `{"count":5,"period":1000}` {
		t.Errorf("ip rate %s", got)
	}
}

func TestBootstrapStopsWhenTheThrottleUpdateIsRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, _ := oneCall(t, r.Body)
		switch name {
		case "x:MtaInboundThrottle/query", "x:MtaInboundThrottle/get":
			answerThrottles(w, name, stalwartThrottles())
		case "x:MtaInboundThrottle/set":
			writeMethod(w, name, "tu", map[string]any{"notUpdated": map[string]any{
				"sender-t": map[string]any{"type": "invalidProperties", "description": "match"},
			}})
		default:
			t.Errorf("unexpected method %s", name)
		}
	}))
	defer srv.Close()
	err := exemptSignedInFromSenderThrottle(context.Background(), &Client{BaseURL: srv.URL})
	if err == nil || !strings.Contains(err.Error(), "invalidProperties") {
		t.Fatalf("err = %v", err)
	}
}

// fileTracer is the file log Stalwart adds at its first start outside
// recovery mode when no log target is stored.
func fileTracer() map[string]any {
	return map[string]any{"id": "file-l", "@type": "Log", "enable": true, "level": "info",
		"path": "/var/log/stalwart", "prefix": "stalwart.log", "rotate": "daily"}
}

// currentTracers is the list after Bootstrap created the stdout log, so a
// rerun sends no create.
func currentTracers() []map[string]any {
	return []map[string]any{{"id": "stdout-l", "@type": "Stdout", "enable": true, "level": "info", "ansi": false}}
}

func answerTracers(w http.ResponseWriter, name string, list []map[string]any) {
	if name == "x:Tracer/query" {
		ids := []string{}
		for _, one := range list {
			ids = append(ids, one["id"].(string))
		}
		writeMethod(w, name, "l", map[string]any{"ids": ids})
		return
	}
	writeMethod(w, name, "lg", map[string]any{"list": list})
}

// tracerServer answers the tracer calls from list and records each set. A
// created tracer joins the list and an update changes one, so a rerun finds
// the result. A tracer named in refuse is not updated.
func tracerServer(t *testing.T, list []map[string]any, sets *[]map[string]any, refuse ...string) *httptest.Server {
	t.Helper()
	list = append([]map[string]any{}, list...)
	for i, one := range list {
		list[i] = maps.Clone(one)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, args := oneCall(t, r.Body)
		switch name {
		case "x:Tracer/query", "x:Tracer/get":
			answerTracers(w, name, list)
		case "x:Tracer/set":
			*sets = append(*sets, args)
			if update, ok := args["update"].(map[string]any); ok {
				updated := map[string]any{}
				notUpdated := map[string]any{}
				for id, change := range update {
					if slices.Contains(refuse, id) {
						notUpdated[id] = map[string]any{"type": "invalidProperties", "description": "enable"}
						continue
					}
					updated[id] = nil
					for _, one := range list {
						if one["id"] == id {
							maps.Copy(one, change.(map[string]any))
						}
					}
				}
				writeMethod(w, name, "lu", map[string]any{"updated": updated, "notUpdated": notUpdated})
				return
			}
			created := map[string]any{"id": "l1"}
			for key, value := range args["create"].(map[string]any)["stdout"].(map[string]any) {
				created[key] = value
			}
			list = append(list, created)
			writeMethod(w, name, "lc", map[string]any{"created": map[string]any{"stdout": map[string]any{"id": "l1"}}})
		default:
			t.Errorf("unexpected method %s", name)
		}
	}))
}

// fileTracerWith is the default file log with some properties changed.
func fileTracerWith(change map[string]any) map[string]any {
	one := fileTracer()
	maps.Copy(one, change)
	return one
}

const (
	turnOffFile  = `{"update":{"file-l":{"enable":false}}}`
	createStdout = `{"create":{"stdout":{"@type":"Stdout","ansi":false,"enable":true,"level":"info"}}}`
)

func TestBootstrapCreatesTheStdoutLog(t *testing.T) {
	for name, tc := range map[string]struct {
		list []map[string]any
		want []string
	}{
		"no log target": {nil, []string{createStdout}},
		"file log only": {[]map[string]any{fileTracer()}, []string{turnOffFile, createStdout}},
	} {
		var sets []map[string]any
		srv := tracerServer(t, tc.list, &sets)
		// The second run is a rerun of init: it finds what the first made.
		for range 2 {
			if err := ensureLogTargets(context.Background(), &Client{BaseURL: srv.URL}); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
		srv.Close()
		var got []string
		for _, set := range sets {
			one, _ := json.Marshal(set)
			got = append(got, string(one))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: tracer sets %v, want %v", name, got, tc.want)
		}
	}
}

func TestBootstrapTurnsOffTheDefaultFileLogOnEveryRun(t *testing.T) {
	for name, list := range map[string][]map[string]any{
		"with stdout log": append([]map[string]any{fileTracer()}, currentTracers()...),
		"trailing slash":  append([]map[string]any{fileTracerWith(map[string]any{"path": "/var/log/stalwart/"})}, currentTracers()...),
	} {
		var sets []map[string]any
		srv := tracerServer(t, list, &sets)
		for range 2 {
			if err := ensureLogTargets(context.Background(), &Client{BaseURL: srv.URL}); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
		srv.Close()
		var got []string
		for _, set := range sets {
			if _, ok := set["update"]; ok {
				one, _ := json.Marshal(set)
				got = append(got, string(one))
			} else {
				t.Errorf("%s: tracer set %v, want an update only", name, set)
			}
		}
		if !slices.Equal(got, []string{turnOffFile}) {
			t.Errorf("%s: tracer sets %v, want one update", name, got)
		}
	}
}

func TestBootstrapLeavesOtherFileLogsAlone(t *testing.T) {
	for name, file := range map[string]map[string]any{
		"other path":   fileTracerWith(map[string]any{"path": "/data/logs"}),
		"other prefix": fileTracerWith(map[string]any{"prefix": "mail.log"}),
		"already off":  fileTracerWith(map[string]any{"enable": false}),
	} {
		var sets []map[string]any
		srv := tracerServer(t, append([]map[string]any{file}, currentTracers()...), &sets)
		if err := ensureLogTargets(context.Background(), &Client{BaseURL: srv.URL}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		srv.Close()
		if len(sets) != 0 {
			t.Errorf("%s: tracer sets %v, want none", name, sets)
		}
	}
}

func TestBootstrapStopsWhenTheFileLogUpdateIsRefused(t *testing.T) {
	var sets []map[string]any
	srv := tracerServer(t, []map[string]any{fileTracer()}, &sets, "file-l")
	defer srv.Close()
	err := ensureLogTargets(context.Background(), &Client{BaseURL: srv.URL})
	if err == nil || !strings.Contains(err.Error(), "invalidProperties") {
		t.Fatalf("err = %v", err)
	}
	if len(sets) != 1 {
		t.Errorf("tracer sets %v, want only the refused update", sets)
	}
}

func TestBootstrapLeavesAStdoutLogAlone(t *testing.T) {
	debug := currentTracers()
	debug[0]["level"] = "debug"
	disabled := currentTracers()
	disabled[0]["enable"] = false
	for name, list := range map[string][]map[string]any{
		"rerun":       currentTracers(),
		"other level": debug,
		"disabled":    disabled,
	} {
		var sets []map[string]any
		srv := tracerServer(t, list, &sets)
		if err := ensureLogTargets(context.Background(), &Client{BaseURL: srv.URL}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		srv.Close()
		if len(sets) != 0 {
			t.Errorf("%s: tracer sets %v, want none", name, sets)
		}
	}
}

func TestBootstrapStopsWhenTheStdoutLogIsRefused(t *testing.T) {
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, _ := oneCall(t, r.Body)
		methods = append(methods, name)
		switch name {
		case "x:Domain/set":
			writeMethod(w, name, "d", map[string]any{"created": map[string]any{"d1": map[string]any{"id": "dom"}}})
		case "x:SystemSettings/set":
			writeMethod(w, name, "s", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaStageData/set":
			writeMethod(w, name, "m", map[string]any{"updated": map[string]any{"singleton": nil}})
		case "x:MtaInboundThrottle/query", "x:MtaInboundThrottle/get":
			answerThrottles(w, name, currentThrottles())
		case "x:Tracer/query":
			writeMethod(w, name, "l", map[string]any{"ids": []string{}})
		case "x:Tracer/set":
			writeMethod(w, name, "lc", map[string]any{"notCreated": map[string]any{
				"stdout": map[string]any{"type": "invalidProperties", "description": "level"},
			}})
		default:
			t.Errorf("went on to %s after the log target was refused", name)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	_, err := Bootstrap(context.Background(), &Client{BaseURL: srv.URL, User: "admin", Password: "pw"}, Input{
		Domain:           "example.com",
		OperatorPassword: "operator-secret",
	})
	if err == nil || !strings.Contains(err.Error(), "mail server log") || !strings.Contains(err.Error(), "invalidProperties") {
		t.Fatalf("err = %v, methods %v", err, methods)
	}
}

func oneCall(t *testing.T, body io.Reader) (string, map[string]any) {
	t.Helper()
	var req struct {
		MethodCalls [][]json.RawMessage `json:"methodCalls"`
	}
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		t.Fatal(err)
	}
	if len(req.MethodCalls) != 1 || len(req.MethodCalls[0]) < 2 {
		t.Fatalf("calls %+v", req.MethodCalls)
	}
	var name string
	if err := json.Unmarshal(req.MethodCalls[0][0], &name); err != nil {
		t.Fatal(err)
	}
	var args map[string]any
	if err := json.Unmarshal(req.MethodCalls[0][1], &args); err != nil {
		t.Fatal(err)
	}
	return name, args
}

func writeMethod(w http.ResponseWriter, name, id string, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"methodResponses": []any{[]any{name, payload, id}},
	})
}
