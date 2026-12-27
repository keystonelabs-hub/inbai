// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/doctor"
)

func TestDoctorRequiresConfig(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"doctor", "--config", filepath.Join(t.TempDir(), "missing.json")}, &stdout, &stderr, func(string) string { return "" })
	if code != 2 || !strings.Contains(stderr.String(), "init") {
		t.Fatalf("exit %d stderr %s", code, stderr.String())
	}
}

func TestDoctorPrintsFixesAndExitsUnhealthy(t *testing.T) {
	const zone = "example.com. MX 10 mail.example.com.\nexample.com. TXT \"v=spf1 mx -all\"\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := methodName(t, r.Body)
		switch name {
		case "x:Domain/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{"dom"}})
		case "x:Account/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{}})
		case "x:Domain/get":
			writeInit(w, name, "g", map[string]any{"list": []any{
				map[string]any{"id": "dom", "name": "example.com", "dnsZoneFile": zone},
			}})
		default:
			t.Errorf("method %s", name)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "config.json")
	raw := []byte(`{"domain":"example.com","hostname":"mail.example.com","stalwartUrl":"` + srv.URL + `","apiKey":"shown-once"}` + "\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	previous := doctorProbe
	doctorProbe = refusedProbe{}
	t.Cleanup(func() { doctorProbe = previous })

	var stdout, stderr bytes.Buffer
	code := run([]string{"doctor", "--config", path}, &stdout, &stderr, func(string) string { return "" })
	if code != 1 {
		t.Fatalf("exit %d stderr %s\n%s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "Port 25 mail.example.com: fix: allow inbound TCP from the internet") {
		t.Fatalf("stdout %s", stdout.String())
	}
	stdout.Reset()
	code = run([]string{"doctor", "--json", "--config", path}, &stdout, &stderr, func(string) string { return "" })
	if code != 1 {
		t.Fatalf("json exit %d %s", code, stdout.String())
	}
	var printed struct {
		Healthy bool `json:"healthy"`
		Checks  []struct {
			OK   bool   `json:"ok"`
			Text string `json:"text"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &printed); err != nil {
		t.Fatalf("json %s", stdout.String())
	}
	if printed.Healthy {
		t.Fatal("json reported a healthy host")
	}
	found := false
	for _, check := range printed.Checks {
		if strings.Contains(check.Text, "Port 25") {
			found = true
		}
	}
	if !found {
		t.Fatalf("printed %+v", printed)
	}
}

func TestDoctorChecksThePublicURLFromTheConfig(t *testing.T) {
	const zone = "example.com. MX 10 mail.example.com.\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := methodName(t, r.Body)
		switch name {
		case "x:Domain/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{"dom"}})
		case "x:Account/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{}})
		case "x:Domain/get":
			writeInit(w, name, "g", map[string]any{"list": []any{
				map[string]any{"id": "dom", "name": "example.com", "dnsZoneFile": zone},
			}})
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "config.json")
	raw := []byte(`{"domain":"example.com","hostname":"mail.example.com","stalwartUrl":"` + srv.URL + `","apiKey":"k","publicUrl":"https://api.example.com"}` + "\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	previous := doctorProbe
	doctorProbe = refusedProbe{}
	t.Cleanup(func() { doctorProbe = previous })

	var stdout, stderr bytes.Buffer
	if code := run([]string{"doctor", "--config", path}, &stdout, &stderr, noEnv); code != 1 {
		t.Fatalf("exit %d stderr %s\n%s", code, stderr.String(), stdout.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "API address api.example.com: fix: publish an A record") || !strings.Contains(out, "TLS api.example.com:443: ok") {
		t.Fatalf("stdout %s", out)
	}
	if strings.Contains(out, "TLS mail.example.com:443") {
		t.Fatalf("doctor checked Stalwart's port 443: %s", out)
	}
}

type refusedProbe struct{}

func (refusedProbe) LookupMX(context.Context, string) ([]*net.MX, error) {
	return []*net.MX{{Host: "mail.example.com.", Pref: 10}}, nil
}

func (refusedProbe) LookupTXT(context.Context, string) ([]string, error) {
	return []string{"v=spf1 mx -all"}, nil
}

func (refusedProbe) LookupIP(_ context.Context, host string) ([]net.IP, error) {
	if host == "mail.example.com" {
		return []net.IP{net.ParseIP("203.0.113.10")}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func (refusedProbe) LookupAddr(context.Context, string) ([]string, error) {
	return []string{"mail.example.com."}, nil
}

func (refusedProbe) Dial(context.Context, string) error { return errRefused{} }

func (refusedProbe) TLS(context.Context, string, string) error { return nil }

type errRefused struct{}

func (errRefused) Error() string { return "connection refused" }

func TestDoctorReportsAMissingDomainWithoutCreatingIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := methodName(t, r.Body)
		if name != "x:Domain/query" {
			t.Errorf("doctor called %s", name)
			http.Error(w, "unexpected", http.StatusBadRequest)
			return
		}
		writeInit(w, name, "q", map[string]any{"ids": []string{}})
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "config.json")
	raw := []byte(`{"domain":"example.com","hostname":"mail.example.com","stalwartUrl":"` + srv.URL + `","apiKey":"shown-once"}` + "\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"doctor", "--domain", "gmail.com", "--config", path}, &stdout, &stderr, func(string) string { return "" })
	if code != 1 {
		t.Fatalf("exit %d stderr %s", code, stderr.String())
	}
	want := "domain is not configured in Stalwart; fix: run inbai domain add --domain gmail.com"
	if !strings.Contains(stdout.String(), want) {
		t.Fatalf("stdout %s", stdout.String())
	}
}

// openProbe is refusedProbe with port 25 open, so every check passes.
type openProbe struct{ refusedProbe }

func (openProbe) Dial(context.Context, string) error { return nil }

func TestDoctorReportsRegistration(t *testing.T) {
	const zone = "example.com. MX 10 mail.example.com.\nexample.com. TXT \"v=spf1 mx -all\"\nrsa._domainkey.example.com. TXT \"v=spf1 mx -all\"\n"
	stalwartSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := methodName(t, r.Body)
		switch name {
		case "x:Domain/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{"dom"}})
		case "x:Account/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{}})
		case "x:Domain/get":
			writeInit(w, name, "g", map[string]any{"list": []any{
				map[string]any{"id": "dom", "name": "example.com", "dnsZoneFile": zone},
			}})
		}
	}))
	defer stalwartSrv.Close()
	previous := doctorProbe
	doctorProbe = openProbe{}
	t.Cleanup(func() { doctorProbe = previous })

	answer := func(status int, body string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method+" "+r.URL.Path != "GET /v1/connect-code" || r.Header.Get("Authorization") != "Bearer operator-token" {
				t.Errorf("unexpected %s %s %s", r.Method, r.URL.Path, r.Header.Get("Authorization"))
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	token := func(k string) string {
		if k == "INBAI_OPERATOR_TOKEN" {
			return "operator-token"
		}
		return ""
	}
	on := answer(http.StatusOK, `{"enabled":true,"codeSet":true,"agentLimit":100,"agents":3,"refusedCodes":0}`)
	noLimit := answer(http.StatusOK, `{"enabled":true,"codeSet":true,"agentLimit":"unlimited","agents":3,"refusedCodes":0}`)
	zero := answer(http.StatusOK, `{"enabled":true,"codeSet":true,"agentLimit":0,"agents":3,"refusedCodes":0}`)
	off := answer(http.StatusOK, `{"enabled":false,"codeSet":true,"agentLimit":100,"agents":3,"refusedCodes":0}`)
	refused := answer(http.StatusUnauthorized, `{"detail":"bad token"}`)
	unavailable := answer(http.StatusServiceUnavailable, `{"detail":"registration needs PostgreSQL"}`)
	// Closed last, so none of the servers above can get its port.
	stopped := httptest.NewServer(http.NotFoundHandler())
	stoppedURL := stopped.URL
	stopped.Close()
	cases := []struct {
		name, apiURL string
		env          func(string) string
		want         string
	}{
		{"on", on, token, "Registration: on. Anyone with the connect code can register an agent (3 of 100 registered). Turn it off with: inbai connect-code off"},
		{"on without limit", noLimit, token, "Registration: on. Anyone with the connect code can register an agent (3 registered, no limit). Turn it off with: inbai connect-code off"},
		{"on with limit 0", zero, token, "Registration: on. Anyone with the connect code can register an agent (3 of 0 registered). Turn it off with: inbai connect-code off"},
		{"off", off, token, "Registration: off"},
		{"401", refused, token, "Registration: not checked (inbaid at " + refused + " refused the token)"},
		{"503", unavailable, token, "Registration: not checked (inbaid at " + unavailable + " answered 503)"},
		{"not running", stoppedURL, token, "Registration: not checked (inbaid does not answer at " + stoppedURL + ")"},
		{"no token", on, noEnv, "Registration: not checked (no operator token or client credentials)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			raw, err := json.Marshal(map[string]any{
				"domain": "example.com", "hostname": "mail.example.com",
				"stalwartUrl": stalwartSrv.URL, "apiKey": "k", "apiUrl": tc.apiURL,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			if code := run([]string{"doctor", "--config", path}, &stdout, &stderr, tc.env); code != 0 {
				t.Fatalf("exit %d stderr %s\n%s", code, stderr.String(), stdout.String())
			}
			if !strings.Contains(stdout.String(), tc.want+"\n") {
				t.Fatalf("stdout %s\nwant %s", stdout.String(), tc.want)
			}
			if stderr.Len() != 0 {
				t.Fatalf("stderr %q", stderr.String())
			}
			stdout.Reset()
			if code := run([]string{"doctor", "--json", "--config", path}, &stdout, &stderr, tc.env); code != 0 {
				t.Fatalf("json exit %d stderr %s", code, stderr.String())
			}
			var printed struct {
				Healthy bool `json:"healthy"`
				Checks  []struct {
					OK   bool   `json:"ok"`
					Text string `json:"text"`
				} `json:"checks"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &printed); err != nil {
				t.Fatalf("json %s", stdout.String())
			}
			last := printed.Checks[len(printed.Checks)-1]
			if !printed.Healthy || !last.OK || last.Text != tc.want {
				t.Fatalf("printed %+v", printed)
			}
		})
	}
}

// A token exchange that hangs must end with the registration timeout, not with the longer
// timeout a normal command gives the exchange.
func TestDoctorRegistrationTimeoutBoundsTokenExchange(t *testing.T) {
	const zone = "example.com. MX 10 mail.example.com.\nexample.com. TXT \"v=spf1 mx -all\"\nrsa._domainkey.example.com. TXT \"v=spf1 mx -all\"\n"
	stalwartSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := methodName(t, r.Body)
		switch name {
		case "x:Domain/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{"dom"}})
		case "x:Account/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{}})
		case "x:Domain/get":
			writeInit(w, name, "g", map[string]any{"list": []any{
				map[string]any{"id": "dom", "name": "example.com", "dnsZoneFile": zone},
			}})
		}
	}))
	defer stalwartSrv.Close()
	previousProbe := doctorProbe
	doctorProbe = openProbe{}
	previousTimeout := doctorRegistrationTimeout
	doctorRegistrationTimeout = 100 * time.Millisecond
	t.Cleanup(func() {
		doctorProbe = previousProbe
		doctorRegistrationTimeout = previousTimeout
	})

	release := make(chan struct{})
	hanging := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oauth/token" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() {
		close(release)
		hanging.Close()
	})

	fromEnv := func(k string) string {
		switch k {
		case "INBAI_CLIENT_ID":
			return "client"
		case "INBAI_CLIENT_SECRET":
			return "secret"
		}
		return ""
	}
	cases := []struct {
		name   string
		env    func(string) string
		config map[string]any
	}{
		{"credentials from the environment", fromEnv, nil},
		{"credentials from the config", noEnv, map[string]any{"clientId": "client", "clientSecret": "secret"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := map[string]any{
				"domain": "example.com", "hostname": "mail.example.com",
				"stalwartUrl": stalwartSrv.URL, "apiKey": "k", "apiUrl": hanging.URL,
			}
			for k, v := range tc.config {
				file[k] = v
			}
			raw, err := json.Marshal(file)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			start := time.Now()
			if code := run([]string{"doctor", "--config", path}, &stdout, &stderr, tc.env); code != 0 {
				t.Fatalf("exit %d stderr %s\n%s", code, stderr.String(), stdout.String())
			}
			if elapsed := time.Since(start); elapsed > 10*time.Second {
				t.Fatalf("doctor took %s, want the registration timeout to end the token exchange", elapsed)
			}
			want := "Registration: not checked (no token from inbaid at " + hanging.URL + ")\n"
			if !strings.Contains(stdout.String(), want) {
				t.Fatalf("stdout %s\nwant %s", stdout.String(), want)
			}
			if stderr.Len() != 0 {
				t.Fatalf("stderr %q", stderr.String())
			}
		})
	}
}

// plusInboxServer is a Stalwart fake with the given accounts, a name and a domain id each.
func plusInboxServer(t *testing.T, accounts []map[string]any) *httptest.Server {
	t.Helper()
	// A DKIM record is there, with the TXT value refusedProbe answers, so only the inbox
	// names decide the plus line.
	const zone = "example.com. MX 10 mail.example.com.\n" +
		"rsa._domainkey.example.com. TXT \"v=spf1 mx -all\"\n"
	ids := make([]string, len(accounts))
	for i, account := range accounts {
		ids[i] = account["id"].(string)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := methodName(t, r.Body)
		switch name {
		case "x:Domain/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{"dom"}})
		case "x:Account/query":
			writeInit(w, name, "q", map[string]any{"ids": ids})
		case "x:Account/get":
			writeInit(w, name, "g", map[string]any{"list": accounts})
		case "x:Domain/get":
			writeInit(w, name, "g", map[string]any{"list": []any{
				map[string]any{"id": "dom", "name": "example.com", "dnsZoneFile": zone},
				map[string]any{"id": "dom2", "name": "other.test"},
			}})
		default:
			t.Errorf("method %s", name)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runDoctorJSON(t *testing.T, srv *httptest.Server) (int, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	raw := []byte(`{"domain":"example.com","hostname":"mail.example.com","stalwartUrl":"` + srv.URL + `","apiKey":"shown-once"}` + "\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	previous := doctorProbe
	doctorProbe = openProbe{}
	t.Cleanup(func() { doctorProbe = previous })
	var stdout, stderr bytes.Buffer
	code := run([]string{"doctor", "--json", "--config", path}, &stdout, &stderr, func(string) string { return "" })
	return code, stdout.String()
}

func TestDoctorNamesInboxesWithAPlus(t *testing.T) {
	srv := plusInboxServer(t, []map[string]any{
		{"id": "u1", "name": "fine", "domainId": "dom"},
		{"id": "u2", "name": "c+d", "domainId": "dom2"},
		{"id": "u3", "name": "a+b", "domainId": "dom"},
	})
	code, out := runDoctorJSON(t, srv)
	if code != 1 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	var printed struct {
		Healthy bool `json:"healthy"`
		Checks  []struct {
			OK   bool   `json:"ok"`
			Text string `json:"text"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(out), &printed); err != nil {
		t.Fatalf("json %s", out)
	}
	const want = `Inbox names: fix: these inboxes have "+" in the name and never get their own mail: a+b@example.com, c+d@other.test; delete each one and create it under another name`
	found := false
	for _, check := range printed.Checks {
		if check.Text == want && !check.OK {
			found = true
		}
	}
	if !found || printed.Healthy {
		t.Fatalf("want the line %q in %s", want, out)
	}
}

func TestDoctorSaysNothingAboutInboxNamesWithoutAPlus(t *testing.T) {
	srv := plusInboxServer(t, []map[string]any{{"id": "u1", "name": "fine", "domainId": "dom"}})
	code, out := runDoctorJSON(t, srv)
	if code != 0 || strings.Contains(out, "Inbox names") || !strings.Contains(out, `"healthy":true`) {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

// zoneProbe publishes the DNS records in its maps. Everything else passes, so only the DNS rows
// decide a doctor run.
type zoneProbe struct {
	refusedProbe
	mx  map[string][]*net.MX
	txt map[string][]string
}

func (p zoneProbe) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if hosts, ok := p.mx[name]; ok {
		return hosts, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (p zoneProbe) LookupTXT(_ context.Context, name string) ([]string, error) {
	if values, ok := p.txt[name]; ok {
		return values, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (zoneProbe) Dial(context.Context, string) error { return nil }

// The six required rows, then the three that are optional or not needed.
const doctorZone = `example.com. MX 10 mail.example.com.
example.com. TXT "v=spf1 mx -all"
mail.example.com. TXT "v=spf1 a -all"
rsa._domainkey.example.com. TXT "v=DKIM1; k=rsa; p=abc"
ed._domainkey.example.com. TXT "v=DKIM1; k=ed25519; p=abc"
_dmarc.example.com. TXT "v=DMARC1; p=reject"
_mta-sts.example.com. TXT "v=STSv1; id=1"
_smtp._tls.example.com. TXT "v=TLSRPTv1; rua=mailto:a@example.com"
_ua-auto-config.example.com. TXT "v=UAAC1; a=b"
`

// requiredZone is the DNS the six required rows publish.
func requiredZone() zoneProbe {
	return zoneProbe{
		mx: map[string][]*net.MX{"example.com": {{Host: "mail.example.com.", Pref: 10}}},
		txt: map[string][]string{
			"example.com":                {"v=spf1 mx -all"},
			"mail.example.com":           {"v=spf1 a -all"},
			"rsa._domainkey.example.com": {"v=DKIM1; k=rsa; p=abc"},
			"ed._domainkey.example.com":  {"v=DKIM1; k=ed25519; p=abc"},
			"_dmarc.example.com":         {"v=DMARC1; p=reject"},
		},
	}
}

// doctorWithZone runs inbai doctor --json against a Stalwart that serves zone.
func doctorWithZone(t *testing.T, zone, hostname string, probe doctor.Probe) (int, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := methodName(t, r.Body)
		switch name {
		case "x:Domain/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{"dom"}})
		case "x:Account/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{}})
		case "x:Domain/get":
			writeInit(w, name, "g", map[string]any{"list": []any{
				map[string]any{"id": "dom", "name": "example.com", "dnsZoneFile": zone},
			}})
		}
	}))
	defer srv.Close()
	host := ""
	if hostname != "" {
		host = `"hostname":"` + hostname + `",`
	}
	path := filepath.Join(t.TempDir(), "config.json")
	raw := []byte(`{"domain":"example.com",` + host + `"stalwartUrl":"` + srv.URL + `","apiKey":"k"}` + "\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	previous := doctorProbe
	doctorProbe = probe
	t.Cleanup(func() { doctorProbe = previous })
	var stdout, stderr bytes.Buffer
	code := run([]string{"doctor", "--json", "--config", path}, &stdout, &stderr, noEnv)
	return code, stdout.String()
}

func TestDoctorChecksOnlyTheRequiredRows(t *testing.T) {
	for _, hostname := range []string{"mail.example.com", ""} {
		code, out := doctorWithZone(t, doctorZone, hostname, requiredZone())
		var printed struct {
			Healthy bool `json:"healthy"`
			Checks  []struct {
				OK       bool   `json:"ok"`
				Optional bool   `json:"optional"`
				Text     string `json:"text"`
			} `json:"checks"`
		}
		if err := json.Unmarshal([]byte(out), &printed); err != nil {
			t.Fatalf("json %s", out)
		}
		if code != 0 || !printed.Healthy {
			t.Fatalf("hostname %q: exit %d\n%s", hostname, code, out)
		}
		if strings.Contains(out, "_mta-sts") || strings.Contains(out, "_ua-auto-config") {
			t.Fatalf("a not-needed row got a line:\n%s", out)
		}
		optional := 0
		for _, check := range printed.Checks {
			if check.Optional {
				optional++
				if !check.OK || !strings.Contains(check.Text, "_smtp._tls.example.com TXT: optional, not published") || strings.Contains(check.Text, "fix:") {
					t.Fatalf("optional check %+v", check)
				}
			}
		}
		if optional != 1 {
			t.Fatalf("%d optional lines:\n%s", optional, out)
		}
	}
}

func TestDoctorStillFailsWhenARequiredRowIsMissing(t *testing.T) {
	cases := []struct {
		name string
		drop string
		mx   bool
	}{
		{"MX", "example.com", true},
		{"SPF of the domain", "example.com", false},
		{"SPF of the mail host", "mail.example.com", false},
		{"DKIM rsa", "rsa._domainkey.example.com", false},
		{"DKIM ed25519", "ed._domainkey.example.com", false},
		{"DMARC", "_dmarc.example.com", false},
	}
	for _, hostname := range []string{"mail.example.com", ""} {
		for _, tc := range cases {
			probe := requiredZone()
			if tc.mx {
				delete(probe.mx, tc.drop)
			} else {
				delete(probe.txt, tc.drop)
			}
			code, out := doctorWithZone(t, doctorZone, hostname, probe)
			if code != 1 || !strings.Contains(out, `"healthy":false`) || !strings.Contains(out, "fix: publish") {
				t.Errorf("%s, hostname %q: exit %d\n%s", tc.name, hostname, code, out)
			}
		}
	}
}

// doctorAddress runs inbai doctor with args against a healthy fake host whose mail host
// resolves to 203.0.113.10. hostIPs are the addresses on this machine's interfaces.
func doctorAddress(t *testing.T, hostIPs []net.IP, args ...string) (int, string, string) {
	t.Helper()
	srv := plusInboxServer(t, nil)
	path := filepath.Join(t.TempDir(), "config.json")
	raw := []byte(`{"domain":"example.com","hostname":"mail.example.com","stalwartUrl":"` + srv.URL + `","apiKey":"k"}` + "\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	previous, previousIPs := doctorProbe, preflightHostIPs
	doctorProbe = openProbe{}
	preflightHostIPs = func() ([]net.IP, error) { return hostIPs, nil }
	t.Cleanup(func() { doctorProbe, preflightHostIPs = previous, previousIPs })
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"doctor", "--config", path}, args...), &stdout, &stderr, noEnv)
	return code, stdout.String(), stderr.String()
}

func TestDoctorComparesTheMailHostWithThisServer(t *testing.T) {
	const stray = "Address mail.example.com: fix: the A record points to 203.0.113.10, and this server's address is 198.51.100.7; change the A record to this server's address\n"
	cases := []struct {
		name     string
		hostIPs  []net.IP
		args     []string
		wantCode int
		want     string
	}{
		{"on an interface", []net.IP{net.ParseIP("10.0.0.5"), net.ParseIP("203.0.113.10"), net.ParseIP("2001:db8::10")}, nil, 0, "Address mail.example.com: ok\n"},
		{"another public address on the interface", []net.IP{net.ParseIP("10.0.0.5"), net.ParseIP("198.51.100.7")}, nil, 1, stray},
		{"no public address on an interface", []net.IP{net.ParseIP("10.0.0.5"), net.ParseIP("100.64.0.9")}, nil, 0,
			"Address mail.example.com: not checked (this machine has no public IPv4 address on an interface; name this server's public IPv4 address with --address)\n"},
		{"--address matches", nil, []string{"--address", "203.0.113.10"}, 0, "Address mail.example.com: ok\n"},
		{"--address differs", nil, []string{"--address", "198.51.100.7"}, 1, stray},
		{"--address wins over the interfaces", []net.IP{net.ParseIP("203.0.113.10")}, []string{"--address", "198.51.100.7"}, 1, stray},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := doctorAddress(t, tc.hostIPs, tc.args...)
			if code != tc.wantCode || !strings.Contains(out, tc.want) {
				t.Fatalf("exit %d stderr %s\nstdout:\n%s\nwant %q", code, errOut, out, tc.want)
			}
		})
	}
}

func TestDoctorAddressIsNotCheckedOffTheServer(t *testing.T) {
	cfg := configFile(t, "https://stalwart.example.net")
	// The interfaces of another machine say nothing about the server.
	previous := preflightHostIPs
	preflightHostIPs = func() ([]net.IP, error) { return []net.IP{net.ParseIP("203.0.113.10")}, nil }
	t.Cleanup(func() { preflightHostIPs = previous })
	server := doctorServer(nil, cfg)
	if len(server.IPs) != 0 || server.Unknown != "doctor is not running on the server; name this server's public IPv4 address with --address" {
		t.Fatalf("server %+v", server)
	}
	server = doctorServer(net.ParseIP("198.51.100.7"), cfg)
	if len(server.IPs) != 1 || !server.IPs[0].Equal(net.ParseIP("198.51.100.7")) {
		t.Fatalf("--address off the server: %+v", server)
	}
	probe := requiredZone()
	lines := doctor.Run(context.Background(), nil, "mail.example.com", "", server, probe)
	if !strings.Contains(joinLines(lines), "Address mail.example.com: fix: the A record points to 203.0.113.10") || doctor.Healthy(lines) {
		t.Fatalf("lines:\n%s", joinLines(lines))
	}
}

func configFile(t *testing.T, stalwartURL string) config.File {
	t.Helper()
	return config.File{Domain: "example.com", Hostname: "mail.example.com", StalwartURL: stalwartURL, APIKey: "k"}
}

func joinLines(lines []doctor.Line) string {
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(line.Text + "\n")
	}
	return b.String()
}

func TestDoctorRefusesAnAddressThatIsNotIPv4(t *testing.T) {
	for _, value := range []string{"mail.example.com", "2001:db8::10", "::ffff:203.0.113.10", "203.0.113.300", "203.0.113.10/32"} {
		var stdout, stderr bytes.Buffer
		code := run([]string{"doctor", "--address", value, "--config", filepath.Join(t.TempDir(), "missing.json")}, &stdout, &stderr, noEnv)
		if code != 2 || !strings.Contains(stderr.String(), "--address must be an IPv4 address") {
			t.Fatalf("%s: exit %d stderr %s", value, code, stderr.String())
		}
	}
}

func TestDoctorWaitIsNotHeldByAnAddressThatIsNotChecked(t *testing.T) {
	pauses := useFakeClock(t)
	code, out, errOut := doctorAddress(t, nil, "--wait", "30m")
	if code != 0 || *pauses != 0 || !strings.Contains(out, "Address mail.example.com: not checked (") || !strings.Contains(out, "checks pass.\n") {
		t.Fatalf("exit %d after %d pauses, stderr %s\n%s", code, *pauses, errOut, out)
	}
}

func TestDoctorJSONHasTheAddressCheck(t *testing.T) {
	for _, args := range [][]string{{"--json", "--address", "203.0.113.10"}, {"--json", "--wait", "1m", "--address", "198.51.100.7"}} {
		useFakeClock(t)
		_, out, _ := doctorAddress(t, nil, args...)
		var printed struct {
			Healthy bool `json:"healthy"`
			Checks  []struct {
				OK   bool   `json:"ok"`
				Text string `json:"text"`
			} `json:"checks"`
		}
		if err := json.Unmarshal([]byte(out), &printed); err != nil {
			t.Fatalf("json %s", out)
		}
		want := args[len(args)-1] == "203.0.113.10"
		found := false
		for _, check := range printed.Checks {
			if strings.HasPrefix(check.Text, "Address mail.example.com: ") {
				found = check.OK == want
			}
		}
		if !found || printed.Healthy != want {
			t.Fatalf("%v: %s", args, out)
		}
	}
}

func TestDoctorFailsWithoutADKIMRecordInTheZone(t *testing.T) {
	const dkimLineText = "DKIM example.com: fix: the server has no DKIM key for this domain yet; run inbai doctor again in a minute"
	code, out := doctorWithZone(t, doctorZone, "mail.example.com", requiredZone())
	if code != 0 || strings.Contains(out, "DKIM example.com") {
		t.Fatalf("with DKIM: exit %d\n%s", code, out)
	}
	var kept []string
	for _, line := range strings.SplitAfter(doctorZone, "\n") {
		if !strings.Contains(line, "_domainkey") {
			kept = append(kept, line)
		}
	}
	code, out = doctorWithZone(t, strings.Join(kept, ""), "mail.example.com", requiredZone())
	if code != 1 || !strings.Contains(out, dkimLineText) || !strings.Contains(out, `"healthy":false`) {
		t.Fatalf("without DKIM: exit %d\n%s", code, out)
	}
}
