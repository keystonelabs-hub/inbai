// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// mailServer is a TLS server on localhost with a certificate that
// newCertificate made. It counts the requests that reach it.
func mailServer(t *testing.T) (srv *httptest.Server, certSHA256 string, requests *int) {
	t.Helper()
	certPEM, keyPEM, sum, err := newCertificate()
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		t.Fatal(err)
	}
	requests = new(int)
	srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*requests++
		writeMethod(w, "Core/echo", "e", map[string]any{})
	}))
	srv.Config.ErrorLog = quietLog()
	srv.TLS = &tls.Config{GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if hello.ServerName != "" && hello.ServerName != certificateName {
			t.Errorf("asked for %q", hello.ServerName)
		}
		return &pair, nil
	}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, sum, requests
}

func TestHTTPClientChecksTheMailServer(t *testing.T) {
	srv, known, requests := mailServer(t)
	_, other, _ := mailServer(t)

	check := func(certSHA256 string, insecure bool) error {
		return CheckAPIKey(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key", HTTP: HTTPClient(srv.URL, certSHA256, insecure)})
	}
	for _, value := range []string{known, strings.ToUpper(known)} {
		if err := check(value, false); err != nil {
			t.Fatalf("the known server: %v", err)
		}
	}
	if *requests != 2 {
		t.Fatalf("%d requests, want 2", *requests)
	}
	// insecure is about a server that is not on localhost, so it changes nothing here.
	for _, insecure := range []bool{false, true} {
		err := check(other, insecure)
		if !errors.Is(err, ErrOtherServer) || !strings.Contains(err.Error(), srv.URL) {
			t.Fatalf("insecure %v: err = %v, want ErrOtherServer with the address", insecure, err)
		}
	}
	if *requests != 2 {
		t.Fatalf("a request reached a server that is not the known one: %d requests", *requests)
	}
}

func TestHTTPClientWithoutAStoredValue(t *testing.T) {
	srv, _, requests := mailServer(t)
	// A config from an older init: localhost works as before.
	if err := CheckAPIKey(context.Background(), &Client{BaseURL: srv.URL, APIKey: "key", HTTP: HTTPClient(srv.URL, "", false)}); err != nil {
		t.Fatal(err)
	}
	if *requests != 1 {
		t.Fatalf("%d requests", *requests)
	}
}

func TestHTTPClientForAnotherHost(t *testing.T) {
	const address = "https://mail.example.com"
	for _, value := range []string{"", strings.Repeat("a", 64)} {
		if got := HTTPClient(address, value, false); got != http.DefaultClient {
			t.Errorf("value %q: not the client with the normal check", value)
		}
		transport, ok := HTTPClient(address, value, true).Transport.(*http.Transport)
		if !ok || !transport.TLSClientConfig.InsecureSkipVerify || transport.TLSClientConfig.VerifyConnection != nil {
			t.Errorf("value %q: insecure still checks the certificate", value)
		}
	}
}

func TestLoopback(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://127.0.0.1:8443":          true,
		"https://localhost":               true,
		"https://[::1]:8443":              true,
		"https://LOCALHOST:8443":          true,
		"https://localhost.:8443":         false,
		"https://127.0.0.2":               true,
		"https://[::ffff:127.0.0.1]:8443": true,
		"https://mail.example.com":        false,
		"https://localhost.example.com":   false,
		"https://192.0.2.1":               false,
		"https://stalwart":                false,
		"://":                             false,
	} {
		if got := Loopback(raw); got != want {
			t.Errorf("Loopback(%q) = %v", raw, got)
		}
	}
}
