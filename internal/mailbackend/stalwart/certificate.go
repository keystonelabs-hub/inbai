// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"slices"
	"strings"
	"time"
)

// certificateName is the only name in the certificate inbaid and the CLI ask
// for. No DNS has it, so no other client asks for it.
const certificateName = "stalwart.inbai.internal"

// The certificate is meant to last as long as the install. A client compares its
// key and not its dates, but Stalwart leaves out a certificate that is not valid
// at its start, so the dates also hold on a server whose clock is wrong.
var (
	certificateNotBefore = time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	certificateNotAfter  = time.Date(4096, time.January, 1, 0, 0, 0, 0, time.UTC)
)

// storedCertificate is a certificate Stalwart holds.
type storedCertificate struct {
	id   string
	leaf *x509.Certificate
}

// covers reports whether the certificate has host as a name, or a wildcard for
// it. Like Stalwart, it also reads the common name.
func (c storedCertificate) covers(host string) bool {
	_, parent, _ := strings.Cut(host, ".")
	return slices.ContainsFunc(append([]string{c.leaf.Subject.CommonName}, c.leaf.DNSNames...), func(name string) bool {
		return strings.EqualFold(name, host) || parent != "" && strings.EqualFold(name, "*."+parent)
	})
}

// ensureCertificate returns the SHA-256 of the public key of the certificate
// that Stalwart serves for certificateName, and creates that certificate when
// there is none. Stalwart keeps the private key; nothing here stores it.
// A rerun, also after a restore, finds the certificate and creates nothing.
// Stalwart serves a new certificate from its next start.
func ensureCertificate(ctx context.Context, client *Client, hostname string) (string, error) {
	stored, err := listCertificates(ctx, client)
	if err != nil {
		return "", err
	}
	// When several certificates have the name, Stalwart serves the one that
	// expires last.
	if found, ok := lastToExpire(stored, certificateName); ok {
		return publicKeySHA256(found.leaf), nil
	}
	if err := keepDefaultCertificate(ctx, client, stored, hostname); err != nil {
		return "", err
	}
	certPEM, keyPEM, sha256Hex, err := newCertificate()
	if err != nil {
		return "", err
	}
	raw, err := client.invoke(ctx, "cc", "x:Certificate/set", map[string]any{
		"create": map[string]any{
			"inbai": map[string]any{
				"certificate": map[string]any{"@type": "Text", "value": certPEM},
				"privateKey":  map[string]any{"@type": "Text", "secret": keyPEM},
			},
		},
	})
	if err != nil {
		return "", err
	}
	if _, err := createdOnly(raw, "inbai"); err != nil {
		return "", err
	}
	return sha256Hex, nil
}

// keepDefaultCertificate makes sure a client that names no host, or one
// Stalwart has no certificate for, still gets the certificate it got before
// inbAI adds its own. Stalwart gives such a client the default certificate, else
// the one for the default host name, else any. In that last case this makes one
// of the operator's certificates the default. A default that is set stays.
func keepDefaultCertificate(ctx context.Context, client *Client, stored []storedCertificate, hostname string) error {
	other, ok := lastToExpire(stored, "")
	if !ok {
		return nil
	}
	if _, ok := lastToExpire(stored, hostname); ok {
		return nil
	}
	raw, err := client.invoke(ctx, "cd", "x:SystemSettings/get", map[string]any{
		"ids":        []string{"singleton"},
		"properties": []string{"defaultCertificateId"},
	})
	if err != nil {
		return err
	}
	var settings struct {
		List []struct {
			DefaultCertificateID string `json:"defaultCertificateId"`
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return err
	}
	if len(settings.List) == 0 || settings.List[0].DefaultCertificateID != "" {
		return nil
	}
	raw, err = client.invoke(ctx, "cs", "x:SystemSettings/set", map[string]any{
		"update": map[string]any{"singleton": map[string]any{"defaultCertificateId": other.id}},
	})
	if err != nil {
		return err
	}
	return updatedID(raw, "singleton")
}

// lastToExpire returns the certificate for host that expires last. An empty
// host matches every certificate.
func lastToExpire(stored []storedCertificate, host string) (storedCertificate, bool) {
	var last storedCertificate
	for _, one := range stored {
		if host != "" && !one.covers(host) {
			continue
		}
		if last.leaf == nil || one.leaf.NotAfter.After(last.leaf.NotAfter) {
			last = one
		}
	}
	return last, last.leaf != nil
}

// listCertificates returns the certificates Stalwart holds that are valid now.
// It leaves out one it cannot read.
func listCertificates(ctx context.Context, client *Client) ([]storedCertificate, error) {
	raw, err := client.invoke(ctx, "cq", "x:Certificate/query", map[string]any{})
	if err != nil {
		return nil, err
	}
	var query struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(raw, &query); err != nil {
		return nil, err
	}
	if len(query.IDs) == 0 {
		return nil, nil
	}
	raw, err = client.invoke(ctx, "cg", "x:Certificate/get", map[string]any{
		"ids":        query.IDs,
		"properties": []string{"id", "certificate"},
	})
	if err != nil {
		return nil, err
	}
	var list struct {
		List []struct {
			ID          string `json:"id"`
			Certificate struct {
				Value string `json:"value"`
			} `json:"certificate"`
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	var stored []storedCertificate
	now := time.Now()
	for _, one := range list.List {
		block, _ := pem.Decode([]byte(one.Certificate.Value))
		if block == nil {
			continue
		}
		leaf, err := x509.ParseCertificate(block.Bytes)
		if err != nil || now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
			continue
		}
		stored = append(stored, storedCertificate{id: one.ID, leaf: leaf})
	}
	return stored, nil
}

// newCertificate makes a self-signed certificate for certificateName. It returns
// the certificate, its private key, and the SHA-256 of its public key.
func newCertificate() (certPEM, keyPEM, sha256Hex string, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return "", "", "", err
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		// Stalwart counts the common name as a name of the certificate.
		Subject:               pkix.Name{CommonName: certificateName},
		DNSNames:              []string{certificateName},
		NotBefore:             certificateNotBefore,
		NotAfter:              certificateNotAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return "", "", "", err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return "", "", "", err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", "", err
	}
	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	return certPEM, keyPEM, publicKeySHA256(cert), nil
}
