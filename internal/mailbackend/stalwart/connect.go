// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// ErrOtherServer means the server that answered is not the one inbai init set up.
var ErrOtherServer = errors.New("this is not the mail server that inbai init set up: see which program listens at that address, and if the mail server was reset or restored, run inbai init again")

// HTTPClient returns the client for calls to the Stalwart at baseURL. inbaid
// and the CLI both use it.
//
// On localhost, Stalwart has no certificate that public clients trust. With
// certSHA256, the stalwartCertSha256 of the config, the client asks for the
// certificate Bootstrap installed and checks that the server has it. Without
// certSHA256, as in a config an older init wrote, it accepts any certificate
// there.
//
// Another host gets the normal check, or none when insecure is set.
func HTTPClient(baseURL, certSHA256 string, insecure bool) *http.Client {
	switch {
	case Loopback(baseURL) && certSHA256 != "":
		return tlsClient(&tls.Config{
			ServerName:         certificateName,
			InsecureSkipVerify: true, //nolint:gosec // VerifyConnection checks the key instead: the certificate is self-signed.
			VerifyConnection: func(state tls.ConnectionState) error {
				if len(state.PeerCertificates) == 0 || !strings.EqualFold(publicKeySHA256(state.PeerCertificates[0]), certSHA256) {
					return ErrOtherServer
				}
				return nil
			},
		})
	case Loopback(baseURL) || insecure:
		return tlsClient(&tls.Config{InsecureSkipVerify: true}) //nolint:gosec // The operator asked for it, or the config has no value to check.
	default:
		return http.DefaultClient
	}
}

func tlsClient(cfg *tls.Config) *http.Client {
	return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}}
}

// Loopback reports whether the host of the URL raw is this machine.
func Loopback(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	// "localhost." is not this machine for certain: Go can ask DNS for it.
	host := strings.ToLower(parsed.Hostname())
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// publicKeySHA256 is the SHA-256 of cert's public key, in hex.
func publicKeySHA256(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}
