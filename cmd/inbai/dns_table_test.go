// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend/stalwart"
)

// failingNS answers every NS query with an error. TestMain installs it, so no test asks a
// real name server.
type failingNS struct{}

func (failingNS) LookupNS(context.Context, string) ([]*net.NS, error) {
	return nil, errors.New("no name server in this test")
}

// fakeNS has NS records for the names in zones only. It records every name it is asked for.
type fakeNS struct {
	zones map[string]bool
	asked *[]string
}

func (f fakeNS) LookupNS(_ context.Context, name string) ([]*net.NS, error) {
	*f.asked = append(*f.asked, name)
	if f.zones[name] {
		return []*net.NS{{Host: "ns1.example.net."}}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

// useNS replaces the NS lookup with one that knows zones, and returns the names it was asked.
func useNS(t *testing.T, zones ...string) *[]string {
	t.Helper()
	previous := lookupNS
	t.Cleanup(func() { lookupNS = previous })
	asked := []string{}
	f := fakeNS{zones: map[string]bool{}, asked: &asked}
	for _, zone := range zones {
		f.zones[zone+"."] = true
	}
	lookupNS = f
	return &asked
}

// domainAddConfig serves zone for domain from a fake Stalwart and writes a config for it,
// with DNS that has none of the records.
func domainAddConfig(t *testing.T, domain, hostname, zone string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := methodName(t, r.Body)
		switch name {
		case "x:Domain/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{"dom"}})
		case "x:Domain/get":
			writeInit(w, name, "g", map[string]any{"list": []any{
				map[string]any{"id": "dom", "name": domain, "dnsZoneFile": zone},
			}})
		default:
			t.Errorf("method %s", name)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	path := filepath.Join(t.TempDir(), "config.json")
	raw := []byte(`{"domain":"` + domain + `","hostname":"` + hostname + `","stalwartUrl":"` + srv.URL + `","apiKey":"shown-once"}` + "\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	previous := lookupDNS
	lookupDNS = emptyDNS{}
	t.Cleanup(func() { lookupDNS = previous })
	return path
}

func runDomainAdd(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"domain", "add"}, args...), &stdout, &stderr, noEnv)
	return code, stdout.String(), stderr.String()
}

func TestDomainAddPrintsTheRecordsAsATable(t *testing.T) {
	path := domainAddConfig(t, "example.com", "mail.example.com", stalwartZone)
	useNS(t, "example.com")
	code, stdout, stderr := runDomainAdd(t, "--config", path)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	want := `DNS records for example.com
Add them in the DNS zone example.com. Host is the name without the zone, and @ is the zone itself.

Required
  TYPE  HOST                            PRIORITY  STATUS         VALUE
  MX    @                               10        not published  mail.example.com.
  TXT   @                                         not published  v=spf1 mx -all
  TXT   mail                                      not published  v=spf1 a -all
  TXT   v1-ed25519-20261216._domainkey            not published  v=DKIM1; k=ed25519; h=sha256; p=MCowBQYDK2VwAyEAmadeupmadeupmadeup
  TXT   v1-rsa-20261216._domainkey                not published  v=DKIM1; k=rsa; h=sha256; p=MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAmadeupmadeupmadeupmadeupIDAQAB
  TXT   _dmarc                                    not published  v=DMARC1; p=reject; rua=mailto:postmaster@example.com; ruf=mailto:postmaster@example.com

Optional
  TXT   _smtp._tls                                not published  v=TLSRPTv1; rua=mailto:postmaster@example.com

Type each value as one line, without quotes. Some panels keep MX in a separate mail section.
Not needed on this host: 12 records for mail clients and MTA-STS. inbai domain add --domain example.com --format zone prints every record as a zone file.

6 required records are not published yet. Add them, wait 10 to 30 minutes, then run this command again. inbai doctor --domain example.com runs the full check.
`
	if stdout != want {
		t.Fatalf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	for _, line := range strings.Split(stdout, "\n") {
		if strings.HasSuffix(line, " ") {
			t.Errorf("trailing space: %q", line)
		}
	}
}

func TestDomainAddFindsTheZoneOfASubdomain(t *testing.T) {
	zone := strings.ReplaceAll(stalwartZone, "example.com.", "agents.example.com.")
	path := domainAddConfig(t, "agents.example.com", "mail.agents.example.com", zone)
	asked := useNS(t, "example.com")
	code, stdout, stderr := runDomainAdd(t, "--config", path)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if got := strings.Join(*asked, " "); got != "agents.example.com. example.com." {
		t.Fatalf("asked %s", got)
	}
	for _, want := range []string{
		"Add them in the DNS zone example.com.",
		"\n  MX    agents  ",
		"\n  TXT   mail.agents  ",
		"\n  TXT   v1-rsa-20261216._domainkey.agents  ",
		"\n  TXT   _dmarc.agents  ",
		"  mail.agents.example.com.\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
}

func TestFindDNSZoneNeverAsksForATopLevelName(t *testing.T) {
	asked := useNS(t)
	zone, found := findDNSZone(context.Background(), "Agents.Example.com.")
	if zone != "agents.example.com" || found {
		t.Fatalf("zone %s found %v", zone, found)
	}
	if got := strings.Join(*asked, " "); got != "agents.example.com. example.com." {
		t.Fatalf("asked %s", got)
	}
	asked = useNS(t, "com")
	if zone, found := findDNSZone(context.Background(), "example.com"); zone != "example.com" || found || len(*asked) != 1 {
		t.Fatalf("zone %s found %v asked %v", zone, found, *asked)
	}
}

func TestDomainAddSaysWhenItCannotFindTheZone(t *testing.T) {
	path := domainAddConfig(t, "example.com", "mail.example.com", stalwartZone)
	// TestMain's failingNS answers every NS query with an error.
	code, stdout, stderr := runDomainAdd(t, "--config", path)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	want := "DNS records for example.com\nThe DNS zone of example.com could not be found, so Host is relative to example.com. --dns-zone sets the zone. @ is the zone itself.\n"
	if !strings.HasPrefix(stdout, want) || !strings.Contains(stdout, "\n  MX    @  ") {
		t.Fatalf("stdout:\n%s", stdout)
	}
}

func TestDomainAddDNSZoneFlagSkipsTheLookup(t *testing.T) {
	// The mail host stays mail.example.com, outside the zone of the domain.
	zone := strings.ReplaceAll(strings.ReplaceAll(stalwartZone, "example.com.", "agents.example.com."), "mail.agents.", "mail.")
	path := domainAddConfig(t, "agents.example.com", "mail.example.com", zone)
	asked := useNS(t, "agents.example.com")
	code, stdout, stderr := runDomainAdd(t, "--config", path, "--dns-zone", "EXAMPLE.com.")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if len(*asked) != 0 {
		t.Fatalf("asked %v", *asked)
	}
	if !strings.Contains(stdout, "Add them in the DNS zone example.com.") || !strings.Contains(stdout, "\n  MX    agents  ") {
		t.Fatalf("stdout:\n%s", stdout)
	}
	// The mail host is outside the zone of the domain, so it is printed in full.
	code, stdout, stderr = runDomainAdd(t, "--config", path, "--dns-zone", "agents.example.com")
	if code != 0 || !strings.Contains(stdout, "\n  TXT   mail.example.com.  ") || !strings.Contains(stdout, "\n  MX    @  ") {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
}

func TestDomainAddRefusesABadDNSZoneOrFormat(t *testing.T) {
	path := domainAddConfig(t, "agents.example.com", "mail.example.com", stalwartZone)
	asked := useNS(t, "example.com")
	for _, args := range [][]string{
		{"--dns-zone", "ample.com"},
		{"--dns-zone", "example.org"},
		{"--dns-zone", "mail.agents.example.com"},
		{"--dns-zone", "."},
		{"--format", "csv"},
		{"--format", "csv", "--json"},
	} {
		code, stdout, stderr := runDomainAdd(t, append([]string{"--config", path}, args...)...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, strings.TrimPrefix(args[0], "--")) {
			t.Errorf("%v: exit %d stdout %q stderr %q", args, code, stdout, stderr)
		}
	}
	if len(*asked) != 0 {
		t.Fatalf("asked %v", *asked)
	}
}

func TestDomainAddFormatZoneSkipsTheLookup(t *testing.T) {
	path := domainAddConfig(t, "example.com", "mail.example.com", stalwartZone)
	asked := useNS(t, "example.com")
	code, stdout, stderr := runDomainAdd(t, "--config", path, "--format", "zone")
	if code != 0 || !strings.HasPrefix(stdout, stalwartZone) || len(*asked) != 0 {
		t.Fatalf("exit %d asked %v: %s\n%s", code, *asked, stderr, stdout)
	}
}

func TestDomainAddJSONOnlyAddsFields(t *testing.T) {
	path := domainAddConfig(t, "example.com", "mail.example.com", stalwartZone)
	useNS(t, "example.com")
	for _, extra := range [][]string{nil, {"--format", "zone"}} {
		code, stdout, stderr := runDomainAdd(t, append([]string{"--config", path, "--json"}, extra...)...)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, stderr)
		}
		var printed map[string]any
		if err := json.Unmarshal([]byte(stdout), &printed); err != nil {
			t.Fatalf("json %s", stdout)
		}
		if printed["zone"] != stalwartZone || printed["created"] != false || printed["dnsZone"] != "example.com" || printed["dkimReady"] != true || len(printed) != 5 {
			t.Fatalf("printed %v", printed)
		}
		checks, _ := printed["checks"].([]any)
		if len(checks) != 9 {
			t.Fatalf("checks %v", checks)
		}
		var hosts []string
		for _, item := range checks {
			check, _ := item.(map[string]any)
			for _, key := range []string{"name", "type", "status", "host", "value"} {
				if _, ok := check[key].(string); !ok {
					t.Fatalf("%s in %v", key, check)
				}
			}
			if _, ok := check["required"].(bool); !ok {
				t.Fatalf("required in %v", check)
			}
			_, hasPriority := check["priority"]
			if hasPriority != (check["type"] == "MX") {
				t.Fatalf("priority in %v", check)
			}
			hosts = append(hosts, check["host"].(string))
		}
		mx, _ := checks[0].(map[string]any)
		if mx["name"] != "example.com" || mx["host"] != "@" || mx["priority"] != float64(10) || mx["value"] != "mail.example.com." || mx["required"] != true {
			t.Fatalf("mx %v", mx)
		}
		rsa, _ := checks[4].(map[string]any)
		if rsa["value"] != "v=DKIM1; k=rsa; h=sha256; p=MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAmadeupmadeupmadeupmadeupIDAQAB" {
			t.Fatalf("rsa %v", rsa)
		}
		if tls, _ := checks[6].(map[string]any); tls["required"] != false {
			t.Fatalf("tls %v", tls)
		}
		want := "@ @ mail v1-ed25519-20261216._domainkey v1-rsa-20261216._domainkey _dmarc _smtp._tls _mta-sts _ua-auto-config"
		if strings.Join(hosts, " ") != want {
			t.Fatalf("hosts %v", hosts)
		}
	}
}

// tableFor is the table of zone, where every MX and TXT record has the status status.
func tableFor(t *testing.T, zone string, status func(stalwart.Record) string) string {
	t.Helper()
	records, err := stalwart.ParseZone(zone)
	if err != nil {
		t.Fatal(err)
	}
	m := mailRecords{Zone: zone}
	for _, record := range records {
		m.Findings = append(m.Findings, stalwart.Finding{Name: record.Name, Type: record.Type, Status: status(record)})
	}
	classified, err := m.classify("example.com", "mail.example.com")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	newDNSTable(classified, "example.com", "mail.example.com", "example.com", true).print(&out)
	return out.String()
}

func TestDNSTableClosingLine(t *testing.T) {
	all := tableFor(t, stalwartZone, func(stalwart.Record) string { return "published" })
	if !strings.HasSuffix(all, "\nAll required records are published. inbai doctor --domain example.com runs the full check.\n") {
		t.Errorf("all published:\n%s", all)
	}
	one := tableFor(t, stalwartZone, func(r stalwart.Record) string {
		if r.Type == "MX" {
			return "lookup failed"
		}
		return "published"
	})
	if !strings.HasSuffix(one, "\n1 required record is not published yet. Add it, wait 10 to 30 minutes, then run this command again. inbai doctor --domain example.com runs the full check.\n") {
		t.Errorf("one missing:\n%s", one)
	}
	some := tableFor(t, stalwartZone, func(r stalwart.Record) string {
		if strings.Contains(r.Name, "_domainkey") {
			return "not published"
		}
		return "published"
	})
	if !strings.HasSuffix(some, "\n2 required records are not published yet. Add them, wait 10 to 30 minutes, then run this command again. inbai doctor --domain example.com runs the full check.\n") {
		t.Errorf("two missing:\n%s", some)
	}
	for _, out := range []string{all, one, some} {
		if strings.Contains(out, "DKIM: not ready") || strings.Contains(out, "mismatch") {
			t.Errorf("unexpected line:\n%s", out)
		}
	}
}

func TestDNSTableSaysDKIMIsNotReadyWithoutDomainKeyRecords(t *testing.T) {
	var kept []string
	for _, line := range strings.SplitAfter(stalwartZone, "\n") {
		if !strings.Contains(line, "_domainkey") && !strings.Contains(line, "k=rsa") && !strings.Contains(line, "IDAQAB") && strings.TrimSpace(line) != ")" {
			kept = append(kept, line)
		}
	}
	zone := strings.Join(kept, "")
	out := tableFor(t, zone, func(stalwart.Record) string { return "published" })
	if strings.Contains(out, "_domainkey") || !strings.HasSuffix(out, "\n"+dkimLine("Run this command again in a minute.")+"\n") || strings.Contains(out, "All required records are published") {
		t.Fatalf("stdout:\n%s", out)
	}
	out = tableFor(t, zone, func(stalwart.Record) string { return "not published" })
	if !strings.Contains(out, "4 required records are not published yet.") || !strings.HasSuffix(out, "\n"+dkimLine("Run this command again in a minute.")+"\n") {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestDNSTableExplainsAMismatch(t *testing.T) {
	out := tableFor(t, stalwartZone, func(r stalwart.Record) string {
		if r.Type == "TXT" && r.Name == "example.com" {
			return "mismatch"
		}
		return "published"
	})
	if !strings.Contains(out, "\n  TXT   @                                         mismatch   v=spf1 mx -all\n") || !strings.Contains(out, "\n"+mismatchLine+"\n") {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestZoneHost(t *testing.T) {
	for _, tc := range []struct{ name, zone, want string }{
		{"example.com", "example.com", "@"},
		{"Example.COM.", "example.com.", "@"},
		{"_dmarc.agents.example.com", "example.com", "_dmarc.agents"},
		{"mail.example.com", "agents.example.com", "mail.example.com."},
		{"agents.example.com", "ample.com", "agents.example.com."},
	} {
		if got := zoneHost(tc.name, tc.zone); got != tc.want {
			t.Errorf("zoneHost(%s, %s) = %s, want %s", tc.name, tc.zone, got, tc.want)
		}
	}
}
