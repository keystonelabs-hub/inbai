// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func quietLog() *log.Logger { return log.New(io.Discard, "", 0) }

// certificateServer is the part of Stalwart that keeps certificates.
type certificateServer struct {
	stored    []map[string]any
	defaultID any
	refuse    bool
	created   int
	methods   []string
	keyPEM    string
}

func (s *certificateServer) add(id, certPEM string) {
	s.stored = append(s.stored, map[string]any{"id": id, "certificate": map[string]any{"@type": "Text", "value": certPEM}})
}

// addReference adds a certificate that Stalwart reads from a file or an
// environment variable, so its text is not in an answer.
func (s *certificateServer) addReference(id string, source map[string]any, notAfter time.Time, names ...string) {
	has := map[string]any{}
	for _, name := range names {
		has[name] = true
	}
	s.stored = append(s.stored, map[string]any{
		"id": id, "certificate": source,
		"subjectAlternativeNames": has, "notValidAfter": notAfter.UTC().Format(time.RFC3339),
	})
}

func (s *certificateServer) start(t *testing.T) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, args := oneCall(t, r.Body)
		s.methods = append(s.methods, name)
		s.answer(t, w, name, args)
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, User: "admin", Password: "pw"}
}

func (s *certificateServer) answer(t *testing.T, w http.ResponseWriter, name string, args map[string]any) {
	t.Helper()
	switch name {
	case "x:Certificate/query":
		ids := []any{}
		for _, one := range s.stored {
			ids = append(ids, one["id"])
		}
		writeMethod(w, name, "cq", map[string]any{"ids": ids})
	case "x:Certificate/get":
		writeMethod(w, name, "cg", map[string]any{"list": s.stored})
	case "x:Certificate/set":
		if destroy, ok := args["destroy"].([]any); ok {
			if s.refuse {
				writeMethod(w, name, "cx", map[string]any{"notDestroyed": map[string]any{destroy[0].(string): map[string]any{"type": "objectIsLinked"}}})
				return
			}
			s.stored = slices.DeleteFunc(s.stored, func(one map[string]any) bool { return slices.Contains(destroy, one["id"]) })
			writeMethod(w, name, "cx", map[string]any{"destroyed": destroy})
			return
		}
		if s.refuse {
			writeMethod(w, name, "cc", map[string]any{"notCreated": map[string]any{"inbai": map[string]any{"type": "invalidProperties"}}})
			return
		}
		create := args["create"].(map[string]any)["inbai"].(map[string]any)
		s.keyPEM = create["privateKey"].(map[string]any)["secret"].(string)
		s.created++
		id := fmt.Sprintf("new%d", s.created)
		s.add(id, create["certificate"].(map[string]any)["value"].(string))
		writeMethod(w, name, "cc", map[string]any{"created": map[string]any{"inbai": map[string]any{"id": id}}})
	case "x:SystemSettings/get":
		writeMethod(w, name, "cd", map[string]any{"list": []any{map[string]any{"id": "singleton", "defaultCertificateId": s.defaultID}}})
	case "x:SystemSettings/set":
		s.defaultID = args["update"].(map[string]any)["singleton"].(map[string]any)["defaultCertificateId"]
		writeMethod(w, name, "cs", map[string]any{"updated": map[string]any{"singleton": nil}})
	default:
		t.Errorf("unexpected method %s", name)
	}
}

// certificateFor is an operator's certificate for names.
func certificateFor(t *testing.T, notAfter time.Time, names ...string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: names[0]},
		DNSNames:     names[1:],
		NotBefore:    notAfter.AddDate(-10, 0, 0),
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestEnsureCertificateCreatesOneAndFindsItAgain(t *testing.T) {
	server := &certificateServer{}
	client := server.start(t)
	sum, err := ensureCertificate(context.Background(), client, "mail.example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"x:Certificate/query", "x:Certificate/set"}; !slices.Equal(server.methods, want) {
		t.Fatalf("first run called %v, want %v", server.methods, want)
	}
	certPEM := server.stored[0]["certificate"].(map[string]any)["value"].(string)
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(server.keyPEM))
	if err != nil {
		t.Fatalf("the certificate and the key do not belong together: %v", err)
	}
	if len(sum) != 64 || sum != publicKeySHA256(pair.Leaf) {
		t.Fatalf("returned %q for key %q", sum, publicKeySHA256(pair.Leaf))
	}
	if pair.Leaf.Subject.CommonName != certificateName || !slices.Equal(pair.Leaf.DNSNames, []string{certificateName}) {
		t.Fatalf("names %q %q", pair.Leaf.Subject.CommonName, pair.Leaf.DNSNames)
	}
	if pair.Leaf.NotBefore.Year() != 2020 || pair.Leaf.NotAfter.Year() != 4096 {
		t.Fatalf("valid from %s to %s", pair.Leaf.NotBefore, pair.Leaf.NotAfter)
	}

	server.methods = nil
	again, err := ensureCertificate(context.Background(), client, "mail.example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	if again != sum {
		t.Fatalf("second run returned %q, want %q", again, sum)
	}
	if want := []string{"x:Certificate/query", "x:Certificate/get"}; !slices.Equal(server.methods, want) {
		t.Fatalf("second run called %v, want %v", server.methods, want)
	}
}

func TestEnsureCertificateReplacesItsOwn(t *testing.T) {
	ctx, until := context.Background(), time.Now().AddDate(1, 0, 0)
	for _, tc := range []struct {
		name  string
		own   int
		renew bool
		kept  bool // the certificate that is there stays
	}{
		{"one, and no renewal", 1, false, true},
		{"one", 1, true, false},
		{"none, as after a run that stopped halfway", 0, true, false},
		{"two", 2, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := &certificateServer{}
			client := server.start(t)
			server.add("mail", certificateFor(t, until, "mail.example.com"))
			server.addReference("file", map[string]any{"@type": "File", "filePath": "/certs/www.pem"}, until, "www.example.com")
			var before string
			for range tc.own {
				certPEM, _, sum, err := newCertificate()
				if err != nil {
					t.Fatal(err)
				}
				server.add(fmt.Sprintf("own%d", len(server.stored)), certPEM)
				before = sum
			}
			sum, err := ensureCertificate(ctx, client, "mail.example.com", tc.renew)
			if err != nil {
				t.Fatal(err)
			}
			if (sum == before) != tc.kept {
				t.Fatalf("returned %q, the one before was %q", sum, before)
			}
			stored, err := listCertificates(ctx, client)
			if err != nil {
				t.Fatal(err)
			}
			if len(stored) != 3 || stored[0].id != "mail" || stored[1].id != "file" || stored[2].keySHA256 != sum || !stored[2].own() {
				t.Fatalf("returned %q for %+v", sum, stored)
			}
		})
	}
}

// The certificate that a renewal deletes expires last, and still does not become
// the default.
func TestEnsureCertificateRenewalMakesTheOperatorsTheDefault(t *testing.T) {
	server := &certificateServer{}
	server.add("operator", certificateFor(t, time.Now().AddDate(1, 0, 0), "www.example.com"))
	certPEM, _, _, err := newCertificate()
	if err != nil {
		t.Fatal(err)
	}
	server.add("own", certPEM)
	if _, err := ensureCertificate(context.Background(), server.start(t), "mail.example.com", true); err != nil {
		t.Fatal(err)
	}
	if server.defaultID != "operator" || server.created != 1 {
		t.Fatalf("default certificate %v, %d created", server.defaultID, server.created)
	}
}

func TestEnsureCertificateReportsACertificateItCannotReplace(t *testing.T) {
	server := &certificateServer{refuse: true}
	certPEM, _, _, err := newCertificate()
	if err != nil {
		t.Fatal(err)
	}
	server.add("own", certPEM)
	_, err = ensureCertificate(context.Background(), server.start(t), "mail.example.com", true)
	if err == nil || !strings.Contains(err.Error(), "objectIsLinked") || len(server.stored) != 1 {
		t.Fatalf("err = %v, stored %v", err, server.stored)
	}
}

func TestEnsureCertificateReportsARefusal(t *testing.T) {
	server := &certificateServer{refuse: true}
	if _, err := ensureCertificate(context.Background(), server.start(t), "mail.example.com", false); err == nil || !strings.Contains(err.Error(), "invalidProperties") {
		t.Fatalf("err = %v", err)
	}
}

func TestEnsureCertificateKeepsTheOneOtherClientsGet(t *testing.T) {
	soon, later := time.Now().AddDate(1, 0, 0), time.Now().AddDate(2, 0, 0)
	tests := []struct {
		name      string
		certs     map[string][]string // names by id; "later" expires last
		defaultID any
		want      any
	}{
		{"no certificate", nil, nil, nil},
		{"one for the mail host", map[string][]string{"soon": {"mail.example.com"}}, nil, nil},
		{"one for the mail host and others", map[string][]string{"soon": {"other.example.net", "mail.example.com"}, "later": {"old.example.com"}}, nil, nil},
		{"a wildcard for the mail host", map[string][]string{"soon": {"*.example.com"}}, nil, nil},
		{"one for another name", map[string][]string{"soon": {"old.example.com"}}, nil, "soon"},
		{"two for other names", map[string][]string{"soon": {"old.example.com"}, "later": {"mail.example.net"}}, nil, "later"},
		{"the operator set a default", map[string][]string{"soon": {"old.example.com"}, "later": {"mail.example.net"}}, "soon", "soon"},
		{"only one that has expired", map[string][]string{"expired": {"old.example.com"}}, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := &certificateServer{defaultID: tc.defaultID}
			for id, names := range tc.certs {
				until := map[string]time.Time{"soon": soon, "later": later, "expired": time.Now().AddDate(0, 0, -1)}[id]
				server.add(id, certificateFor(t, until, names...))
			}
			if _, err := ensureCertificate(context.Background(), server.start(t), "mail.example.com", false); err != nil {
				t.Fatal(err)
			}
			if server.defaultID != tc.want {
				t.Fatalf("default certificate %v, want %v", server.defaultID, tc.want)
			}
			if !slices.Contains(server.methods, "x:Certificate/set") {
				t.Fatal("no certificate was created")
			}
		})
	}
}

func TestEnsureCertificateReadsTheNamesOfAReference(t *testing.T) {
	soon, later := time.Now().AddDate(1, 0, 0), time.Now().AddDate(2, 0, 0)
	for _, source := range []map[string]any{
		{"@type": "File", "filePath": "/certs/mail.pem"},
		{"@type": "EnvironmentVariable", "variableName": "MAIL_CERTIFICATE"},
	} {
		for _, tc := range []struct {
			name  string
			names []string
			want  any
		}{
			{"for the mail host", []string{"mail.example.com", "www.example.com"}, nil},
			{"for another name", []string{"www.example.com"}, "reference"},
			{"that Stalwart could not read", nil, "text"},
		} {
			t.Run(source["@type"].(string)+" "+tc.name, func(t *testing.T) {
				server := &certificateServer{}
				server.add("text", certificateFor(t, soon, "old.example.com"))
				server.addReference("reference", source, later, tc.names...)
				if _, err := ensureCertificate(context.Background(), server.start(t), "mail.example.com", false); err != nil {
					t.Fatal(err)
				}
				if server.defaultID != tc.want {
					t.Fatalf("default certificate %v, want %v", server.defaultID, tc.want)
				}
			})
		}
	}
}
