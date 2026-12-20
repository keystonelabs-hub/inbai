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
)

func TestDomainAddRequiresConfig(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"domain", "add", "--config", filepath.Join(t.TempDir(), "missing.json")}, &stdout, &stderr, func(string) string { return "" })
	if code != 2 {
		t.Fatalf("exit %d stderr %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "init") {
		t.Fatalf("stderr %s", stderr.String())
	}
}

func TestDomainAddPrintsZoneAndChecksDNS(t *testing.T) {
	const zone = "example.com. MX 10 mail.example.com.\nexample.com. TXT \"v=spf1 mx -all\"\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer shown-once" {
			t.Errorf("authorization %s", r.Header.Get("Authorization"))
		}
		name := methodName(t, r.Body)
		switch name {
		case "x:Domain/query":
			writeInit(w, name, "q", map[string]any{"ids": []string{"dom"}})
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

	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw := []byte(`{"domain":"example.com","hostname":"mail.example.com","stalwartUrl":"` + srv.URL + `","apiKey":"shown-once","retentionDays":30}` + "\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	previous := lookupDNS
	lookupDNS = emptyDNS{}
	t.Cleanup(func() { lookupDNS = previous })

	var stdout, stderr bytes.Buffer
	code := run([]string{"domain", "add", "--config", path}, &stdout, &stderr, func(string) string { return "" })
	if code != 0 {
		t.Fatalf("exit %d stderr %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "\n  MX    @     10        not published  mail.example.com.\n") {
		t.Fatalf("stdout %s", stdout.String())
	}
	stdout.Reset()
	code = run([]string{"domain", "add", "--json", "--config", path}, &stdout, &stderr, func(string) string { return "" })
	if code != 0 {
		t.Fatalf("json exit %d stderr %s", code, stderr.String())
	}
	var printed struct {
		Zone   string `json:"zone"`
		Checks []struct {
			Status string `json:"status"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &printed); err != nil {
		t.Fatalf("json %s", stdout.String())
	}
	found := false
	for _, check := range printed.Checks {
		if strings.Contains(check.Status, "not published") {
			found = true
		}
	}
	if !strings.Contains(printed.Zone, "MX 10 mail.example.com.") || !found {
		t.Fatalf("printed %+v", printed)
	}
}

type emptyDNS struct{}

func (emptyDNS) LookupMX(context.Context, string) ([]*net.MX, error) {
	return nil, &net.DNSError{Err: "no such host", IsNotFound: true}
}

func (emptyDNS) LookupTXT(context.Context, string) ([]string, error) {
	return nil, &net.DNSError{Err: "no such host", IsNotFound: true}
}

func TestDomainAddCreatesAMissingDomainAndSaysSo(t *testing.T) {
	countDKIMPauses(t)
	const zone = "example.com. MX 10 mail.example.com.\n"
	exists := false
	sets := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := methodName(t, r.Body)
		switch name {
		case "x:Domain/query":
			ids := []string{}
			if exists {
				ids = []string{"dom"}
			}
			writeInit(w, name, "q", map[string]any{"ids": ids})
		case "x:Domain/set":
			sets++
			exists = true
			writeInit(w, name, "d", map[string]any{"created": map[string]any{"d1": map[string]any{"id": "dom"}}})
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
	previous := lookupDNS
	lookupDNS = emptyDNS{}
	t.Cleanup(func() { lookupDNS = previous })

	var stdout, stderr bytes.Buffer
	code := run([]string{"domain", "add", "--config", path}, &stdout, &stderr, func(string) string { return "" })
	if code != 0 || sets != 1 {
		t.Fatalf("exit %d sets %d stderr %s", code, sets, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Created domain example.com in Stalwart.") {
		t.Fatalf("stdout %s", stdout.String())
	}
	stdout.Reset()
	code = run([]string{"domain", "add", "--config", path}, &stdout, &stderr, func(string) string { return "" })
	if code != 0 || sets != 1 || strings.Contains(stdout.String(), "Created domain") {
		t.Fatalf("second run exit %d sets %d stdout %s", code, sets, stdout.String())
	}
}

const (
	zoneNoDKIM   = "example.com. MX 10 mail.example.com.\n"
	zoneWithDKIM = zoneNoDKIM + "v1-rsa._domainkey.example.com. TXT \"v=DKIM1; k=rsa; p=abc\"\n"
)

// countDKIMPauses replaces the pause of the DKIM wait and returns how often it ran.
func countDKIMPauses(t *testing.T) *int {
	t.Helper()
	previous := dkimWaitPause
	t.Cleanup(func() { dkimWaitPause = previous })
	pauses := 0
	dkimWaitPause = func(context.Context, time.Duration) error { pauses++; return nil }
	return &pauses
}

// domainSequenceConfig serves a fake Stalwart. The domain exists from the start when exists
// is true, and otherwise after the first create. The nth zone read (one domain query, then its get) answers zones[n], and the
// last zone for every read after that. It returns the config path and the number of zone reads.
func domainSequenceConfig(t *testing.T, exists bool, zones ...string) (string, *int) {
	t.Helper()
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := methodName(t, r.Body)
		switch name {
		case "x:Domain/query":
			reads++
			ids := []string{}
			if exists {
				ids = []string{"dom"}
			}
			writeInit(w, name, "q", map[string]any{"ids": ids})
		case "x:Domain/set":
			exists = true
			writeInit(w, name, "d", map[string]any{"created": map[string]any{"d1": map[string]any{"id": "dom"}}})
		case "x:Domain/get":
			zone := zones[min(reads-1, len(zones)-1)]
			writeInit(w, name, "g", map[string]any{"list": []any{
				map[string]any{"id": "dom", "name": "example.com", "dnsZoneFile": zone},
			}})
		default:
			t.Errorf("method %s", name)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	path := filepath.Join(t.TempDir(), "config.json")
	raw := []byte(`{"domain":"example.com","hostname":"mail.example.com","stalwartUrl":"` + srv.URL + `","apiKey":"shown-once"}` + "\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	previous := lookupDNS
	lookupDNS = emptyDNS{}
	t.Cleanup(func() { lookupDNS = previous })
	return path, &reads
}

func TestDomainAddWaitsForTheDKIMKeysOfANewDomain(t *testing.T) {
	pauses := countDKIMPauses(t)
	// Read 0 finds no domain, read 1 follows the create, read 2 is the first retry.
	path, _ := domainSequenceConfig(t, false, zoneNoDKIM, zoneNoDKIM, zoneWithDKIM)
	code, stdout, stderr := runDomainAdd(t, "--config", path)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if *pauses != 1 || !strings.Contains(stdout, "_domainkey") || strings.Contains(stdout, "DKIM: not ready") {
		t.Fatalf("pauses %d stdout:\n%s", *pauses, stdout)
	}
	if !strings.Contains(stderr, "Waiting for the DKIM keys...") {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestDomainAddStopsWaitingForTheDKIMKeysAtTheLimit(t *testing.T) {
	pauses := countDKIMPauses(t)
	previous := dkimWaitReads
	t.Cleanup(func() { dkimWaitReads = previous })
	dkimWaitReads = 5
	path, _ := domainSequenceConfig(t, false, zoneNoDKIM)
	code, stdout, stderr := runDomainAdd(t, "--config", path)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if *pauses != 5 || !strings.Contains(stdout, dkimLine("Run this command again in a minute.")) {
		t.Fatalf("pauses %d stdout:\n%s", *pauses, stdout)
	}
}

func TestDomainAddDoesNotWaitForAnExistingDomain(t *testing.T) {
	pauses := countDKIMPauses(t)
	path, reads := domainSequenceConfig(t, true, zoneNoDKIM)
	code, stdout, stderr := runDomainAdd(t, "--config", path)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if *pauses != 0 || *reads != 1 || strings.Contains(stderr, "Waiting") || !strings.Contains(stdout, "DKIM: not ready") {
		t.Fatalf("pauses %d reads %d stderr %q stdout:\n%s", *pauses, *reads, stderr, stdout)
	}
}

func TestDomainAddZoneFormatHintsAboutMissingKeysOnStderr(t *testing.T) {
	countDKIMPauses(t)
	hint := dkimLine("Run this command again in a minute.") + "\n"
	path, _ := domainSequenceConfig(t, true, zoneNoDKIM)
	code, stdout, stderr := runDomainAdd(t, "--config", path, "--format", "zone")
	if code != 0 || stdout != zoneNoDKIM+"\n"+"example.com MX: not published\n" || stderr != hint {
		t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	path, _ = domainSequenceConfig(t, true, zoneWithDKIM)
	code, stdout, stderr = runDomainAdd(t, "--config", path, "--format", "zone")
	if code != 0 || strings.Contains(stdout, "DKIM: not ready") || stderr != "" {
		t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
	}
}

func TestDomainAddJSONSaysWhetherTheDKIMKeysAreReady(t *testing.T) {
	countDKIMPauses(t)
	for zone, want := range map[string]bool{zoneNoDKIM: false, zoneWithDKIM: true} {
		path, _ := domainSequenceConfig(t, true, zone)
		code, stdout, stderr := runDomainAdd(t, "--config", path, "--json")
		var printed map[string]any
		if err := json.Unmarshal([]byte(stdout), &printed); code != 0 || err != nil {
			t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
		}
		if printed["dkimReady"] != want {
			t.Errorf("dkimReady %v, want %v", printed["dkimReady"], want)
		}
	}
}
