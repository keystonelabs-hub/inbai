// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package config

// DefaultRetentionDays is the retention period inbai init writes.
// Zero keeps mail. The server deletes a message once it is older than the period.
const DefaultRetentionDays = 30

// DefaultAPIURL is where inbaid serve listens unless --addr is set.
const DefaultAPIURL = "http://127.0.0.1:8787"

// File is the operator config inbai init writes.
// It holds the service API key, so the file mode is 0600.
type File struct {
	Domain            string            `json:"domain"`
	DomainID          string            `json:"domainId,omitempty"`
	Hostname          string            `json:"hostname"`
	StalwartURL       string            `json:"stalwartUrl"`
	ServiceAccountID  string            `json:"serviceAccountId"`
	OperatorAccountID string            `json:"operatorAccountId"`
	InboxRoleID       string            `json:"inboxRoleId"`
	ServiceRoleID     string            `json:"serviceRoleId"`
	APIKey            string            `json:"apiKey"`
	APIURL            string            `json:"apiUrl,omitempty"`
	ClientID          string            `json:"clientId,omitempty"`
	ClientSecret      string            `json:"clientSecret,omitempty"`
	OperatorToken     string            `json:"operatorToken,omitempty"`
	DatabaseURL       string            `json:"databaseUrl,omitempty"`
	PublicURL         string            `json:"publicUrl,omitempty"`
	StackDir          string            `json:"stackDir,omitempty"`
	RetentionDays     int               `json:"retentionDays"`
	Inboxes           map[string]string `json:"inboxes,omitempty"`

	// StalwartCertSha256 is the SHA-256 of the public key in the certificate that
	// init installed in Stalwart, in hex. A config from an older init has none.
	StalwartCertSha256 string `json:"stalwartCertSha256,omitempty"`
}
