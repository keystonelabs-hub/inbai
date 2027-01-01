// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	inboxRoleDescription    = "inbAI inbox"
	serviceRoleDescription  = "inbAI service"
	operatorRoleDescription = "inbAI operator"
	recoveryUser            = "admin"

	// OperatorAccountName and ServiceAccountName are the accounts Bootstrap
	// creates in the domain. They are not inboxes.
	OperatorAccountName = "operator"
	ServiceAccountName  = "service"
)

// Input is the operator's choice for the first boot.
// ResetOperatorPassword sets OperatorPassword on an operator that already exists.
// Without it, a rerun leaves that operator's password alone.
// RenewCertificate replaces the certificate an earlier run created.
type Input struct {
	Domain                string
	Hostname              string
	OperatorPassword      string
	ResetOperatorPassword bool
	CreateAPIKey          bool
	RenewCertificate      bool
}

// ErrAPIKeyRejected means Stalwart answered and refused the API key.
var ErrAPIKeyRejected = errors.New("stalwart rejected the API key")

// Result is what the first boot created or found.
type Result struct {
	DomainID          string
	Hostname          string
	InboxRoleID       string
	ServiceRoleID     string
	ServiceAccountID  string
	OperatorAccountID string
	APIKey            string
	// CertSHA256 is what HTTPClient needs to know this server again.
	CertSHA256 string
}

var inboxPermissions = []string{
	"authenticate",
	"emailReceive",
	"emailSend",
	"jmapMailboxGet",
	"jmapMailboxChanges",
	"jmapMailboxQuery",
	"jmapMailboxQueryChanges",
	"jmapThreadGet",
	"jmapThreadChanges",
	"jmapEmailGet",
	"jmapEmailChanges",
	"jmapEmailQuery",
	"jmapEmailQueryChanges",
	"jmapEmailCreate",
	// jmapEmailDestroy deletes a message: a delete call, the retention sweep,
	// and the stored copy of a send that Stalwart refused.
	"jmapEmailDestroy",
	"jmapEmailSubmissionGet",
	"jmapEmailSubmissionChanges",
	"jmapEmailSubmissionCreate",
	"jmapIdentityGet",
	"jmapIdentityChanges",
}

var servicePermissions = append(append([]string{}, inboxPermissions...),
	"impersonate",
	"sysAccountGet",
	"sysAccountCreate",
	"sysAccountUpdate",
	// sysAccountDestroy deletes an inbox.
	"sysAccountDestroy",
	"sysAccountQuery",
	"sysApiKeyCreate",
	"sysDomainGet",
	"sysDomainCreate",
	"sysDomainQuery",
	"sysRoleGet",
	"sysRoleQuery",
	// inbaid and the CLI sign in as one account for every call. Without this,
	// Stalwart refuses that account's fifth request or fifth upload in flight.
	// It lifts only those counts, not the size of an upload.
	"unlimitedRequests",
)

// The operator can change where outbound mail goes. The service account cannot.
var operatorPermissions = append(append([]string{}, servicePermissions...),
	"sysMtaRouteGet",
	"sysMtaRouteQuery",
	"sysMtaRouteCreate",
	"sysMtaRouteUpdate",
	"sysMtaRouteDestroy",
	"sysMtaOutboundStrategyGet",
	"sysMtaOutboundStrategyUpdate",
	// The connection to a relay has a TLS strategy of its own.
	"sysMtaTlsStrategyGet",
	"sysMtaTlsStrategyQuery",
	"sysMtaTlsStrategyCreate",
	"sysMtaTlsStrategyUpdate",
	"sysMtaTlsStrategyDestroy",
	// A changed route works only after a reload. Stalwart asks for both: the
	// first lets the account start an action, the second names the only one.
	"sysActionCreate",
	"actionReloadSettings",
)

// Bootstrap creates the domain, the inbox and service roles, the operator, the
// service account, and the certificate inbaid knows the server by. It is safe to
// run again.
func Bootstrap(ctx context.Context, client *Client, in Input) (Result, error) {
	if client == nil {
		return Result{}, fmt.Errorf("missing stalwart client")
	}
	if strings.TrimSpace(in.Domain) == "" || !strings.Contains(in.Domain, ".") || strings.ContainsAny(in.Domain, " /\t") {
		return Result{}, fmt.Errorf("domain %q is not a DNS name", in.Domain)
	}
	if in.OperatorPassword == "" {
		return Result{}, fmt.Errorf("operator password is empty")
	}
	hostname := in.Hostname
	if hostname == "" {
		hostname = "mail." + in.Domain
	}
	if client.User == "" {
		client.User = recoveryUser
	}

	domainID, err := ensureDomain(ctx, client, in.Domain)
	if err != nil {
		return Result{}, err
	}
	if _, err := client.invoke(ctx, "s", "x:SystemSettings/set", map[string]any{
		"update": map[string]any{
			"singleton": map[string]any{
				"defaultHostname": hostname,
				"defaultDomainId": domainID,
			},
		},
	}); err != nil {
		return Result{}, err
	}
	if err := addAuthResultsToAllMail(ctx, client); err != nil {
		return Result{}, err
	}
	if err := exemptSignedInFromSenderThrottle(ctx, client); err != nil {
		return Result{}, err
	}
	if err := ensureLogTargets(ctx, client); err != nil {
		return Result{}, fmt.Errorf("mail server log: %w", err)
	}
	inboxRole, err := ensureRole(ctx, client, "inbox", inboxRoleDescription, permSet(inboxPermissions))
	if err != nil {
		return Result{}, err
	}
	serviceRole, err := ensureRole(ctx, client, "svc", serviceRoleDescription, permSet(servicePermissions))
	if err != nil {
		return Result{}, err
	}
	operatorRole, err := ensureRole(ctx, client, "op", operatorRoleDescription, permSet(operatorPermissions))
	if err != nil {
		return Result{}, err
	}
	serviceSecret, err := randomSecret()
	if err != nil {
		return Result{}, err
	}
	operatorID, serviceID, err := ensureAccounts(ctx, client, domainID, operatorRole, serviceRole, in.OperatorPassword, serviceSecret, in.ResetOperatorPassword)
	if err != nil {
		return Result{}, err
	}
	certSHA256, err := ensureCertificate(ctx, client, hostname, in.RenewCertificate)
	if err != nil {
		return Result{}, fmt.Errorf("mail server certificate: %w", err)
	}
	result := Result{
		DomainID:          domainID,
		Hostname:          hostname,
		InboxRoleID:       inboxRole,
		ServiceRoleID:     serviceRole,
		OperatorAccountID: operatorID,
		ServiceAccountID:  serviceID,
		CertSHA256:        certSHA256,
	}
	if !in.CreateAPIKey {
		return result, nil
	}
	secret, err := CreateAPIKey(ctx, client, serviceID)
	if err != nil {
		return Result{}, err
	}
	result.APIKey = secret
	return result, nil
}

// addAuthResultsToAllMail makes Stalwart add its Authentication-Results field
// to every message it accepts over SMTP. By default it adds one only on port
// 25, so an authenticated submission and a JMAP send carry none, and a field
// the sender wrote with our host name would be the top-most one. Stalwart
// records "none" for those, or uses "localhost" as the authserv-id for a JMAP
// send, so they report no results. See mailbackend.AuthenticationOf.
func addAuthResultsToAllMail(ctx context.Context, client *Client) error {
	raw, err := client.invoke(ctx, "m", "x:MtaStageData/set", map[string]any{
		"update": map[string]any{
			"singleton": map[string]any{
				"addAuthResultsHeader": map[string]any{"match": map[string]any{}, "else": "true"},
			},
		},
	})
	if err != nil {
		return err
	}
	return updatedID(raw, "singleton")
}

// signedOutOnly is a throttle match that applies to SMTP sessions that did
// not sign in, such as mail from the internet on port 25.
var signedOutOnly = map[string]any{"match": map[string]any{}, "else": "is_empty(authenticated_as)"}

// alwaysOn is the match Stalwart gives its default throttles.
var alwaysOn = map[string]any{"match": map[string]any{}, "else": "true"}

type throttleMatch struct {
	Match map[string]any `json:"match"`
	Else  string         `json:"else"`
}

// Stalwart's default lets one sender domain send 25 messages an hour to one
// recipient. An agent inbox that a busy system mails needs more, so inbAI
// writes 100. A stored 25 is raised only while it is still the default.
const (
	senderRatePerHour    = 100
	oldSenderRatePerHour = 25
	senderRatePeriod     = 3600000 // one hour in milliseconds
)

type throttleRate struct {
	Count  float64 `json:"count"`
	Period float64 `json:"period"`
}

// exemptSignedInFromSenderThrottle stops Stalwart's default limit per sender
// domain and recipient from refusing inbAI's own sends. A JMAP send is a
// signed-in session, and Stalwart refuses a send over the limit but still
// reports the submission as created. Mail from the internet keeps the limit,
// raised from 25 to 100 an hour. Only a throttle whose match is Stalwart's
// default or the one inbAI wrote, and whose rate is still 25 an hour, is
// changed. An operator's edit stays and a rerun sends nothing.
//
// Stalwart adds its two default throttles at the first start outside
// recovery mode, when none exist. On a new install Bootstrap runs before
// that, so it creates the same two, with signed-in sessions exempt from the
// sender one.
func exemptSignedInFromSenderThrottle(ctx context.Context, client *Client) error {
	raw, err := client.invoke(ctx, "t", "x:MtaInboundThrottle/query", map[string]any{})
	if err != nil {
		return err
	}
	var query struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(raw, &query); err != nil {
		return err
	}
	if len(query.IDs) == 0 {
		return createDefaultThrottles(ctx, client)
	}
	got, err := client.invoke(ctx, "tg", "x:MtaInboundThrottle/get", map[string]any{
		"ids":        query.IDs,
		"properties": []string{"id", "key", "match", "rate"},
	})
	if err != nil {
		return err
	}
	var list struct {
		List []struct {
			ID    string          `json:"id"`
			Key   map[string]bool `json:"key"`
			Match throttleMatch   `json:"match"`
			Rate  throttleRate    `json:"rate"`
		} `json:"list"`
	}
	if err := json.Unmarshal(got, &list); err != nil {
		return err
	}
	for _, throttle := range list.List {
		if !senderToRecipient(throttle.Key) {
			continue
		}
		isDefault := unedited(throttle.Match)
		if !isDefault && !isSignedOutOnly(throttle.Match) {
			continue
		}
		change := map[string]any{}
		if isDefault {
			change["match"] = signedOutOnly
		}
		if throttle.Rate.Count == oldSenderRatePerHour && throttle.Rate.Period == senderRatePeriod {
			change["rate"] = map[string]any{"count": senderRatePerHour, "period": senderRatePeriod}
		}
		if len(change) == 0 {
			continue
		}
		raw, err := client.invoke(ctx, "tu", "x:MtaInboundThrottle/set", map[string]any{
			"update": map[string]any{throttle.ID: change},
		})
		if err != nil {
			return err
		}
		if err := updatedID(raw, throttle.ID); err != nil {
			return err
		}
	}
	return nil
}

func createDefaultThrottles(ctx context.Context, client *Client) error {
	raw, err := client.invoke(ctx, "tc", "x:MtaInboundThrottle/set", map[string]any{
		"create": map[string]any{
			"sender": map[string]any{
				"enable":      true,
				"description": "Sender address to recipient throttle",
				"key":         map[string]bool{"senderDomain": true, "rcpt": true},
				"match":       signedOutOnly,
				"rate":        map[string]any{"count": senderRatePerHour, "period": senderRatePeriod},
			},
			"ip": map[string]any{
				"enable":      true,
				"description": "Sender IP throttle",
				"key":         map[string]bool{"remoteIp": true},
				"match":       alwaysOn,
				"rate":        map[string]any{"count": 5, "period": 1000},
			},
		},
	})
	if err != nil {
		return err
	}
	for _, key := range []string{"sender", "ip"} {
		if _, err := createdOnly(raw, key); err != nil {
			return fmt.Errorf("inbound throttle: %w", err)
		}
	}
	return nil
}

// stdoutLog is the log target Bootstrap creates: Stalwart writes info lines to
// the container log, which docker compose logs reads.
var stdoutLog = map[string]any{"@type": "Stdout", "enable": true, "level": "info", "ansi": false}

// Stalwart's default file log: it stores this target at its first start. The
// image has no such folder and does not run as root, so the file can never be
// made and the stdout log would print that failure on every start.
const (
	defaultLogPath   = "/var/log/stalwart"
	defaultLogPrefix = "stalwart.log"
)

// ensureLogTargets makes Stalwart write its log to standard output and turns
// off its default file log. Without a stored log target Stalwart only adds a
// file log, and the image has no folder for it, so the container log stays
// empty. Any stdout target that exists is left alone, whatever its level or
// state, so an operator's choice stays. The default file target is turned off,
// not deleted, on every run; a file target with another path or prefix is left
// alone, so a rerun sends nothing. Stalwart reads log targets when it starts
// outside recovery mode.
func ensureLogTargets(ctx context.Context, client *Client) error {
	raw, err := client.invoke(ctx, "l", "x:Tracer/query", map[string]any{})
	if err != nil {
		return err
	}
	var query struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(raw, &query); err != nil {
		return err
	}
	hasStdout := false
	var defaultFiles []string
	if len(query.IDs) > 0 {
		got, err := client.invoke(ctx, "lg", "x:Tracer/get", map[string]any{"ids": query.IDs})
		if err != nil {
			return err
		}
		var list struct {
			List []struct {
				ID     string `json:"id"`
				Type   string `json:"@type"`
				Enable bool   `json:"enable"`
				Path   string `json:"path"`
				Prefix string `json:"prefix"`
			} `json:"list"`
		}
		if err := json.Unmarshal(got, &list); err != nil {
			return err
		}
		for _, tracer := range list.List {
			switch {
			case tracer.Type == "Stdout":
				hasStdout = true
			case tracer.Type == "Log" && tracer.Enable && tracer.Prefix == defaultLogPrefix &&
				strings.TrimSuffix(tracer.Path, "/") == defaultLogPath:
				defaultFiles = append(defaultFiles, tracer.ID)
			}
		}
	}
	if len(defaultFiles) > 0 {
		update := map[string]any{}
		for _, id := range defaultFiles {
			update[id] = map[string]any{"enable": false}
		}
		raw, err := client.invoke(ctx, "lu", "x:Tracer/set", map[string]any{"update": update})
		if err != nil {
			return err
		}
		for _, id := range defaultFiles {
			if err := updatedID(raw, id); err != nil {
				return err
			}
		}
	}
	if hasStdout {
		return nil
	}
	raw, err = client.invoke(ctx, "lc", "x:Tracer/set", map[string]any{
		"create": map[string]any{"stdout": stdoutLog},
	})
	if err != nil {
		return err
	}
	_, err = createdOnly(raw, "stdout")
	return err
}

// senderToRecipient reports whether key is exactly sender domain and recipient.
func senderToRecipient(key map[string]bool) bool {
	return len(key) == 2 && key["senderDomain"] && key["rcpt"]
}

// unedited reports whether match applies to every session, as Stalwart's
// default does.
func unedited(match throttleMatch) bool {
	return len(match.Match) == 0 && (match.Else == "" || match.Else == "true")
}

// isSignedOutOnly reports whether match is exactly the one inbAI wrote.
func isSignedOutOnly(match throttleMatch) bool {
	return len(match.Match) == 0 && match.Else == "is_empty(authenticated_as)"
}

// CreateAPIKey issues a new API key for the service account, removes the
// account's earlier keys, and returns the new secret.
// Stalwart shows the secret once. The client must be the recovery administrator.
// When the removal fails the new key is not returned, so the caller does not
// store it. The next run issues a key again and removes every other one.
func CreateAPIKey(ctx context.Context, client *Client, serviceAccountID string) (string, error) {
	if client == nil {
		return "", fmt.Errorf("missing stalwart client")
	}
	if client.User == "" {
		client.User = recoveryUser
	}
	raw, err := client.invoke(ctx, "k", "x:ApiKey/set", map[string]any{
		"accountId": serviceAccountID,
		"create": map[string]any{
			"k1": map[string]any{
				"description": "inbAI",
				"permissions": map[string]any{"@type": "Inherit"},
				"allowedIps":  map[string]any{},
			},
		},
	})
	if err != nil {
		return "", err
	}
	keyID, err := createdID(raw, "k1")
	if err != nil {
		return "", err
	}
	secret, err := createdSecret(raw, "k1")
	if err != nil {
		return "", err
	}
	if err := removeOtherAPIKeys(ctx, client, serviceAccountID, keyID); err != nil {
		return "", fmt.Errorf("a new API key was issued but the earlier keys of the service account could not be removed, so it was not saved: %w. Run init again", err)
	}
	return secret, nil
}

// removeOtherAPIKeys destroys every API key of the service account except keepID.
// Stalwart scopes the calls to the account in accountId, so keys of other
// accounts are not in the answer. The answer names its account, and a mismatch
// stops the removal.
func removeOtherAPIKeys(ctx context.Context, client *Client, serviceAccountID, keepID string) error {
	raw, err := client.invoke(ctx, "q", "x:ApiKey/query", map[string]any{"accountId": serviceAccountID})
	if err != nil {
		return err
	}
	var query struct {
		AccountID string   `json:"accountId"`
		IDs       []string `json:"ids"`
	}
	if err := json.Unmarshal(raw, &query); err != nil {
		return err
	}
	if query.AccountID != serviceAccountID {
		return fmt.Errorf("stalwart answered for account %q, not the service account", query.AccountID)
	}
	var doomed []string
	for _, id := range query.IDs {
		if id != keepID {
			doomed = append(doomed, id)
		}
	}
	if len(doomed) == 0 {
		return nil
	}
	raw, err = client.invoke(ctx, "d", "x:ApiKey/set", map[string]any{"accountId": serviceAccountID, "destroy": doomed})
	if err != nil {
		return err
	}
	var result struct {
		Destroyed    []string                   `json:"destroyed"`
		NotDestroyed map[string]json.RawMessage `json:"notDestroyed"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if len(result.NotDestroyed) > 0 || len(result.Destroyed) != len(doomed) {
		return fmt.Errorf("stalwart refused to destroy %d of %d API keys", len(doomed)-len(result.Destroyed), len(doomed))
	}
	return nil
}

// CheckAPIKey makes one authenticated JMAP call with client.APIKey.
// It returns ErrAPIKeyRejected when Stalwart answers 401 or 403.
// Any other failure, such as a network error or a 5xx, is returned as is:
// the key was not checked, so the caller must not treat it as bad.
func CheckAPIKey(ctx context.Context, client *Client) error {
	if client == nil || client.APIKey == "" {
		return fmt.Errorf("missing stalwart API key")
	}
	payload, err := json.Marshal(map[string]any{
		"using":       []string{"urn:ietf:params:jmap:core"},
		"methodCalls": []jmapCall{{Name: "Core/echo", Args: map[string]any{}, ID: "e"}},
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(client.BaseURL, "/")+jmapPath, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+client.APIKey)
	httpClient := client.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	_ = resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w (HTTP %d)", ErrAPIKeyRejected, resp.StatusCode)
	default:
		return fmt.Errorf("stalwart Core/echo returned HTTP %d", resp.StatusCode)
	}
}

func ensureDomain(ctx context.Context, client *Client, name string) (string, error) {
	raw, err := client.invoke(ctx, "d", "x:Domain/set", map[string]any{
		"create": map[string]any{
			"d1": map[string]any{
				"name":                  name,
				"certificateManagement": map[string]any{"@type": "Manual"},
				"dkimManagement":        map[string]any{"@type": "Automatic"},
				"dnsManagement":         map[string]any{"@type": "Manual"},
				// Mail for name+tag is delivered to name. Inbox names may not hold a +
				// for that reason (see localSymbols).
				"subAddressing": map[string]any{"@type": "Enabled"},
			},
		},
	})
	if err != nil {
		return "", err
	}
	return createdID(raw, "d1")
}

// ensureRole returns the id of the role with this description and creates it
// when there is none. An existing role gets every permission in perms it lacks,
// so rerunning init gives an older install the permissions this version needs.
// Permissions an operator added by hand stay, and disabledPermissions is not changed.
func ensureRole(ctx context.Context, client *Client, createKey, description string, perms map[string]bool) (string, error) {
	raw, err := client.invoke(ctx, "q", "x:Role/query", map[string]any{})
	if err != nil {
		return "", err
	}
	var query struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(raw, &query); err != nil {
		return "", err
	}
	if len(query.IDs) > 0 {
		got, err := client.invoke(ctx, "g", "x:Role/get", map[string]any{"ids": query.IDs})
		if err != nil {
			return "", err
		}
		var list struct {
			List []struct {
				ID                 string          `json:"id"`
				Description        string          `json:"description"`
				EnabledPermissions map[string]bool `json:"enabledPermissions"`
			} `json:"list"`
		}
		if err := json.Unmarshal(got, &list); err != nil {
			return "", err
		}
		for _, role := range list.List {
			if role.Description == description {
				if err := grantMissing(ctx, client, role.ID, role.EnabledPermissions, perms); err != nil {
					return "", err
				}
				return role.ID, nil
			}
		}
	}
	raw, err = client.invoke(ctx, "r", "x:Role/set", map[string]any{
		"create": map[string]any{
			createKey: map[string]any{
				"description":         description,
				"enabledPermissions":  perms,
				"disabledPermissions": map[string]any{},
				"roleIds":             map[string]any{},
			},
		},
	})
	if err != nil {
		return "", err
	}
	return createdID(raw, createKey)
}

// grantMissing sets the role's enabledPermissions to have plus each permission
// in want that have lacks. It sends nothing when none is missing.
func grantMissing(ctx context.Context, client *Client, roleID string, have, want map[string]bool) error {
	merged := make(map[string]bool, len(have)+len(want))
	for name, on := range have {
		if on {
			merged[name] = true
		}
	}
	missing := false
	for name := range want {
		if !merged[name] {
			merged[name] = true
			missing = true
		}
	}
	if !missing {
		return nil
	}
	raw, err := client.invoke(ctx, "p", "x:Role/set", map[string]any{
		"update": map[string]any{
			roleID: map[string]any{"enabledPermissions": merged},
		},
	})
	if err != nil {
		return err
	}
	return updatedID(raw, roleID)
}

func ensureAccounts(ctx context.Context, client *Client, domainID, operatorRole, serviceRole, operatorPassword, servicePassword string, resetOperatorPassword bool) (string, string, error) {
	raw, err := client.invoke(ctx, "a", "x:Account/set", map[string]any{
		"create": map[string]any{
			"operator": account(OperatorAccountName, domainID, operatorRole, operatorPassword),
			"svc":      account(ServiceAccountName, domainID, serviceRole, servicePassword),
		},
	})
	if err != nil {
		return "", "", err
	}
	operatorID, err := createdID(raw, "operator")
	if err != nil {
		return "", "", err
	}
	serviceID, err := createdID(raw, "svc")
	if err != nil {
		return "", "", err
	}
	var body setResult
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", "", err
	}
	if _, existed := body.NotCreated["operator"]; existed {
		patch := map[string]any{
			"roles": map[string]any{
				"@type":   "Custom",
				"roleIds": map[string]bool{operatorRole: true},
			},
		}
		if resetOperatorPassword {
			patch["credentials"] = passwordCredentials(operatorPassword)
		}
		updated, err := client.invoke(ctx, "u", "x:Account/set", map[string]any{
			"update": map[string]any{operatorID: patch},
		})
		if err != nil {
			return "", "", err
		}
		if err := updatedID(updated, operatorID); err != nil {
			return "", "", err
		}
	}
	return operatorID, serviceID, nil
}

func account(name, domainID, roleID, secret string) map[string]any {
	return map[string]any{
		"@type":       "User",
		"name":        name,
		"domainId":    domainID,
		"credentials": passwordCredentials(secret),
		"roles": map[string]any{
			"@type":   "Custom",
			"roleIds": map[string]bool{roleID: true},
		},
		"permissions":      map[string]any{"@type": "Inherit"},
		"encryptionAtRest": map[string]any{"@type": "Disabled"},
	}
}

// passwordCredentials is an account's credential list with one password.
// On an update it replaces the account's credentials.
func passwordCredentials(secret string) map[string]any {
	return map[string]any{
		"0": map[string]any{"@type": "Password", "secret": secret},
	}
}

func permSet(names []string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, name := range names {
		out[name] = true
	}
	return out
}

type setResult struct {
	Created map[string]struct {
		ID     string `json:"id"`
		Secret string `json:"secret"`
	} `json:"created"`
	NotCreated map[string]struct {
		Type        string `json:"type"`
		Description string `json:"description"`
		ObjectID    struct {
			ID string `json:"id"`
		} `json:"objectId"`
	} `json:"notCreated"`
}

func createdID(raw json.RawMessage, key string) (string, error) {
	item, err := lookupSetItem(raw, key)
	if err != nil {
		return "", err
	}
	if item.ID != "" {
		return item.ID, nil
	}
	return "", fmt.Errorf("stalwart %s: missing id", key)
}

func updatedID(raw json.RawMessage, id string) error {
	var body struct {
		Updated    map[string]json.RawMessage `json:"updated"`
		NotUpdated map[string]struct {
			Type        string `json:"type"`
			Description string `json:"description"`
		} `json:"notUpdated"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return err
	}
	if missing, ok := body.NotUpdated[id]; ok {
		detail := missing.Type
		if missing.Description != "" {
			detail = missing.Type + ": " + missing.Description
		}
		return fmt.Errorf("stalwart %s: %s", id, detail)
	}
	if _, ok := body.Updated[id]; !ok {
		return fmt.Errorf("stalwart %s: missing update", id)
	}
	return nil
}

func createdSecret(raw json.RawMessage, key string) (string, error) {
	item, err := lookupSetItem(raw, key)
	if err != nil {
		return "", err
	}
	if item.Secret == "" {
		return "", fmt.Errorf("stalwart %s: missing secret", key)
	}
	return item.Secret, nil
}

type setItem struct {
	ID     string
	Secret string
}

func lookupSetItem(raw json.RawMessage, key string) (setItem, error) {
	var body setResult
	if err := json.Unmarshal(raw, &body); err != nil {
		return setItem{}, err
	}
	if created, ok := body.Created[key]; ok {
		return setItem{ID: created.ID, Secret: created.Secret}, nil
	}
	missing, ok := body.NotCreated[key]
	if !ok {
		return setItem{}, fmt.Errorf("stalwart %s: missing result", key)
	}
	if missing.ObjectID.ID != "" {
		return setItem{ID: missing.ObjectID.ID}, nil
	}
	detail := missing.Type
	if missing.Description != "" {
		detail = missing.Type + ": " + missing.Description
	}
	return setItem{}, fmt.Errorf("stalwart %s: %s", key, detail)
}

func randomSecret() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
