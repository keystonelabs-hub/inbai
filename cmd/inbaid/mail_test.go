// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/stalwart"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

func TestServeReservesTheAccountsInitCreated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Stalwart called for a reserved account: %s %s", r.Method, r.URL.Path)
		http.Error(w, "no", http.StatusInternalServerError)
	}))
	defer srv.Close()
	svc := service.New(stalwart.Mail{Client: &stalwart.Client{BaseURL: srv.URL, APIKey: "key"}})
	reserveAccounts(svc, config.File{OperatorAccountID: "op-id", ServiceAccountID: "svc-id"})
	operator := service.Caller{Operator: true}
	for _, id := range []string{"op-id", "svc-id"} {
		if err := svc.DeleteInbox(context.Background(), operator, id); !errors.Is(err, service.ErrConflict) {
			t.Errorf("delete %s err %v", id, err)
		}
	}
	for _, local := range []string{stalwart.OperatorAccountName, stalwart.ServiceAccountName} {
		spec := mailbackend.InboxSpec{Local: local}
		if _, err := svc.CreateInbox(context.Background(), operator, spec, ""); !errors.Is(err, service.ErrConflict) {
			t.Errorf("create %s err %v", local, err)
		}
	}
}

func TestServerMailUsesTheComposeAddress(t *testing.T) {
	cfg := config.File{StalwartURL: "https://127.0.0.1", StalwartCertSha256: "0a"}
	got, insecure := serverMail(cfg, func(key string) string {
		switch key {
		case "INBAI_STALWART_URL":
			return " https://stalwart "
		case "INBAI_TLS_INSECURE":
			return "1"
		default:
			return ""
		}
	})
	if got.StalwartURL != "https://stalwart" || got.StalwartCertSha256 != "" || !insecure {
		t.Fatalf("url %s insecure %v", got.StalwartURL, insecure)
	}
	got, insecure = serverMail(config.File{StalwartURL: "https://mail.example.com"}, func(string) string { return "" })
	if got.StalwartURL != "https://mail.example.com" || insecure {
		t.Fatalf("public url %s insecure %v", got.StalwartURL, insecure)
	}
	got, insecure = serverMail(cfg, func(string) string { return "" })
	if got.StalwartURL != cfg.StalwartURL || got.StalwartCertSha256 != cfg.StalwartCertSha256 || insecure {
		t.Fatalf("local url %s value %q insecure %v", got.StalwartURL, got.StalwartCertSha256, insecure)
	}
}

func TestServeChecksTheMailServer(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("a server that init did not set up got %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "config.json")
	// Without a domainId, serve asks the mail server for it at the start.
	raw := `{"domain":"example.com","stalwartUrl":"` + srv.URL + `","apiKey":"k","inboxRoleId":"r","operatorToken":"inb_` + strings.Repeat("a", 64) + `","stalwartCertSha256":"` + strings.Repeat("0", 64) + `"}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"serve", "--addr", "127.0.0.1:0", "--config", path}, &stdout, &stderr, func(string) string { return "" })
	if code != 1 || !strings.Contains(stderr.String(), stalwart.ErrOtherServer.Error()) {
		t.Fatalf("exit %d stderr %s", code, stderr.String())
	}
}

func TestServeSaysWhenItDoesNotCheckTheMailServer(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	const line = "INBAI_TLS_INSECURE=1: the certificate of the mail server is not checked.\n"
	for _, tc := range []struct {
		name, value, insecure string
		says                  bool
	}{
		{"set", strings.Repeat("0", 64), "1", true},
		{"not set", strings.Repeat("0", 64), "", false},
		{"a config without the value", "", "1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			// Without a domainId, serve asks the mail server for it, and stops at the answer.
			raw := `{"domain":"example.com","stalwartUrl":"` + srv.URL + `","apiKey":"k","inboxRoleId":"r","operatorToken":"inb_` + strings.Repeat("a", 64) + `","stalwartCertSha256":"` + tc.value + `"}`
			if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			getenv := func(key string) string {
				if key == "INBAI_TLS_INSECURE" {
					return tc.insecure
				}
				return ""
			}
			var stdout, stderr bytes.Buffer
			if code := run([]string{"serve", "--addr", "127.0.0.1:0", "--config", path}, &stdout, &stderr, getenv); code != 1 {
				t.Fatalf("exit %d stderr %s", code, stderr.String())
			}
			if strings.Contains(stderr.String(), line) != tc.says {
				t.Fatalf("stderr %s", stderr.String())
			}
		})
	}
}
