// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"io"
	"io/fs"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/config"
)

// mailServerName is the name the certificate of the mail server is for.
const mailServerName = "stalwart.inbai.internal"

// mailCertificate is the certificate for mailServerName that a fake Stalwart
// holds. An empty one is a Stalwart without it, until init creates it.
type mailCertificate struct {
	certPEM, keyPEM string
	created         int
}

// installed is the certificate every fake Stalwart holds, unless a test gives it
// another one.
var installed = sync.OnceValue(func() *mailCertificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		DNSNames:     []string{mailServerName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		panic(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		panic(err)
	}
	return &mailCertificate{
		certPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		keyPEM:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})),
	}
})

// answer is the part of Stalwart that keeps certificates.
func (c *mailCertificate) answer(t *testing.T, w http.ResponseWriter, name string, args map[string]any) {
	t.Helper()
	switch name {
	case "x:Certificate/query":
		ids := []string{}
		if c.certPEM != "" {
			ids = append(ids, "cert")
		}
		writeInit(w, name, "cq", map[string]any{"ids": ids})
	case "x:Certificate/get":
		writeInit(w, name, "cg", map[string]any{"list": []any{
			map[string]any{"id": "cert", "certificate": map[string]any{"@type": "Text", "value": c.certPEM}},
		}})
	default:
		if _, ok := args["destroy"]; ok {
			c.certPEM, c.keyPEM = "", ""
			writeInit(w, name, "cx", map[string]any{"destroyed": []string{"cert"}})
			return
		}
		if c.certPEM != "" {
			t.Errorf("init created a second certificate")
		}
		c.created++
		create := args["create"].(map[string]any)["inbai"].(map[string]any)
		c.certPEM = create["certificate"].(map[string]any)["value"].(string)
		c.keyPEM = create["privateKey"].(map[string]any)["secret"].(string)
		writeInit(w, name, "cc", map[string]any{"created": map[string]any{"inbai": map[string]any{"id": "cert"}}})
	}
}

// sha256 is the value init stores for the certificate.
func (c *mailCertificate) sha256(t *testing.T) string {
	t.Helper()
	pair, err := tls.X509KeyPair([]byte(c.certPEM), []byte(c.keyPEM))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(pair.Leaf.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

// newMailServer is a Stalwart in normal mode on localhost that has cert.
func newMailServer(t *testing.T, cert *mailCertificate, handler http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(handler)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		pair, err := tls.X509KeyPair([]byte(cert.certPEM), []byte(cert.keyPEM))
		return &pair, err
	}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func TestInitRerunStoresTheMailServerCertificate(t *testing.T) {
	cert := &mailCertificate{}
	st := &recoveryState{accountsExist: true, certificate: cert}
	recovery := fakeRecovery(t, st)
	keyChecks := 0
	https := newMailServer(t, cert, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer kept-key" {
			keyChecks++
		}
		writeInit(w, "Core/echo", "e", map[string]any{})
	}))
	fakeCompose(t, "")
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	// A config from an inbai that did not store the value.
	writeStored(t, path, storedConfig{File: config.File{
		Domain:        "example.com",
		Hostname:      "mail.example.com",
		StalwartURL:   https.URL,
		APIKey:        "kept-key",
		OperatorToken: "inb_" + strings.Repeat("a", 64),
		StackDir:      filepath.Join(dir, "stack"),
		RetentionDays: 7,
	}, OperatorPassword: "op-secret"})

	var output bytes.Buffer
	for run1 := range 2 {
		if code := run(dockerInitArgs(path, recovery, https), &output, &output, noEnv); code != 0 {
			t.Fatalf("run %d: exit %d\n%s", run1+1, code, output.String())
		}
		stored, err := readStoredConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if stored.StalwartCertSha256 != cert.sha256(t) {
			t.Fatalf("run %d stored %q, want %q", run1+1, stored.StalwartCertSha256, cert.sha256(t))
		}
		if stored.APIKey != "kept-key" || stored.RetentionDays != 7 || stored.OperatorPassword != "op-secret" {
			t.Fatalf("run %d changed another setting: %+v", run1+1, stored)
		}
		if cert.created != 1 || keyChecks != run1+1 {
			t.Fatalf("run %d: %d certificates created, %d key checks", run1+1, cert.created, keyChecks)
		}
	}

	// Without the value, init replaces the certificate, and stores the new one.
	stored, err := readStoredConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	old := stored.StalwartCertSha256
	stored.StalwartCertSha256 = ""
	writeStored(t, path, stored)
	if code := run(dockerInitArgs(path, recovery, https), &output, &output, noEnv); code != 0 {
		t.Fatalf("exit %d\n%s", code, output.String())
	}
	if stored, err = readStoredConfig(path); err != nil {
		t.Fatal(err)
	}
	if now := stored.StalwartCertSha256; now == old || now != cert.sha256(t) || cert.created != 2 {
		t.Fatalf("stored %q after %q, %d certificates created", now, old, cert.created)
	}

	// Only the mail server has the private key.
	block, _ := pem.Decode([]byte(cert.keyPEM))
	line := strings.Split(cert.keyPEM, "\n")[1]
	if block == nil || strings.Contains(output.String(), line) {
		t.Fatal("init printed the private key")
	}
	err = filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(name)
		if bytes.Contains(raw, []byte(line)) || bytes.Contains(raw, block.Bytes) {
			t.Errorf("%s holds the private key", name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCommandsCheckTheMailServer(t *testing.T) {
	requests := 0
	srv := newMailServer(t, installed(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusOK)
	}))
	path := filepath.Join(t.TempDir(), "config.json")
	writeStored(t, path, storedConfig{File: config.File{
		Domain: "example.com", Hostname: "mail.example.com", StalwartURL: srv.URL, APIKey: "k",
		StalwartCertSha256: strings.Repeat("0", 64),
	}, OperatorPassword: "op-secret"})
	relayEnv := func(key string) string {
		if key == relayPasswordEnv {
			return "relay-secret"
		}
		return ""
	}
	for _, args := range [][]string{
		{"doctor"},
		{"doctor", "--tls-insecure"},
		{"domain", "add"},
		{"domain", "relay", "--host", "smtp.example.net", "--user", "mailer"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(append(args, "--config", path), &stdout, &stderr, relayEnv); code != 1 {
			t.Errorf("%v: exit %d %s", args, code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "not the mail server that inbai init set up") || !strings.Contains(stderr.String(), srv.URL) {
			t.Errorf("%v: stderr %s", args, stderr.String())
		}
	}
	if requests != 0 {
		t.Fatalf("%d requests reached a server that init did not set up", requests)
	}
}

func TestDoctorWarnsWhenTheMailServerIsNotChecked(t *testing.T) {
	const value = "0000000000000000000000000000000000000000000000000000000000000000"
	for _, tc := range []struct {
		name, address, value string
		warns                bool
	}{
		{"an older config", "https://127.0.0.1:8443", "", true},
		{"a config with the value", "https://127.0.0.1:8443", value, false},
		{"a mail server on another host", "https://mail.example.com", "", false},
	} {
		line, warns := mailServerLine(config.File{StalwartURL: tc.address, StalwartCertSha256: tc.value})
		if warns != tc.warns {
			t.Errorf("%s: warns = %v", tc.name, warns)
		}
		// The line is ok, so doctor still exits 0 and doctor --wait does not wait for it.
		if warns && (!line.OK || !strings.Contains(line.Text, "warning") || !strings.Contains(line.Text, "inbai init")) {
			t.Errorf("%s: line %+v", tc.name, line)
		}
	}
}
