// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const relayRouteName = "inbai-relay"

// Relay is an authenticated SMTP server that receives mail for other domains.
type Relay struct {
	Host              string
	Port              int
	User              string
	Password          string
	ImplicitTLS       bool
	AllowInvalidCerts bool
	// AllowUnencrypted sends mail and password also when the relay does not
	// offer STARTTLS.
	AllowUnencrypted bool
}

// SetRelay sends mail for other domains through one authenticated SMTP relay.
// Mail for a domain this server hosts stays local. The connection to the relay
// must be encrypted unless relay allows otherwise. An error never holds the
// relay password. notice gets what the operator should know about a change
// that was made, also when a later step fails.
//
// The TLS strategy is stored and checked before the password, and a relay that
// is already in use gets the TLS rule before anything else about it changes.
func SetRelay(ctx context.Context, client *Client, relay Relay, notice ...func(string)) error {
	if client == nil {
		return fmt.Errorf("missing stalwart client")
	}
	relay.Host = strings.TrimSpace(relay.Host)
	relay.User = strings.TrimSpace(relay.User)
	if relay.Host == "" || strings.ContainsAny(relay.Host, " /\t") || strings.Contains(relay.Host, "://") {
		return fmt.Errorf("relay host %q is not a host name", relay.Host)
	}
	if relay.Port == 0 {
		relay.Port = 587
	}
	if relay.Port < 1 || relay.Port > 65535 {
		return fmt.Errorf("relay port %d is outside 1-65535", relay.Port)
	}
	if relay.User == "" || relay.Password == "" {
		return fmt.Errorf("relay user and password are required")
	}
	route := map[string]any{
		"@type":             "Relay",
		"name":              relayRouteName,
		"host":              relay.Host,
		"port":              relay.Port,
		"protocol":          "smtp",
		"implicitTls":       relay.ImplicitTLS,
		"allowInvalidCerts": relay.AllowInvalidCerts,
		"auth": map[string]any{
			"@type":    "Basic",
			"username": relay.User,
			"secret":   map[string]any{"@type": "Value", "secret": relay.Password},
		},
	}
	rules, err := outboundRules(ctx, client)
	if err != nil {
		return relayTLSError(withoutSecret(err, relay.Password))
	}
	strategy, err := relayTLS(ctx, client)
	if err != nil {
		return relayTLSError(withoutSecret(err, relay.Password))
	}
	inUse, ruleSet := rules.toRelay(), sameRule(rules.TLS, relayTLSRule)
	startTLS := startTLSRequire
	// A relay in use stays strict until its host is the new one.
	loosenLast := relay.AllowUnencrypted && inUse && (!ruleSet || strategy.StartTLS != startTLSOptional)
	if relay.AllowUnencrypted && !loosenLast {
		startTLS = startTLSOptional
	}
	if err := storeRelayTLS(ctx, client, strategy.ID, startTLS); err != nil {
		return relayTLSError(withoutSecret(err, relay.Password))
	}
	replaced := func(how string) {
		if own := rules.ownTLSRule(); own != "" {
			notify(notice)("Stalwart had a tls rule for outbound mail that is not from inbAI. It " + how + " replaced. The old rule: " + own)
		}
	}
	if inUse && !ruleSet {
		if err := setOutboundRules(ctx, client, relayRules()); err != nil {
			replaced("may have been")
			return relayTLSError(withoutSecret(err, relay.Password))
		}
		replaced("was")
		if err := checkRelayRules(ctx, client); err != nil {
			return withoutSecret(err, relay.Password)
		}
	}
	partly, err := applyRoute(ctx, client, route, relayRules())
	if err != nil {
		if !inUse {
			replaced("may have been")
		}
		err = withoutSecret(err, relay.Password)
		if !partly {
			return fmt.Errorf("stalwart did not confirm the relay. Its TLS settings are stored, but %s: %w", notReloaded, err)
		}
		return applyError(partly, err)
	}
	if !inUse {
		replaced("was")
	}
	if err := checkRelayRules(ctx, client); err != nil {
		return withoutSecret(err, relay.Password)
	}
	stored, err := relayRoute(ctx, client)
	if err != nil {
		return fmt.Errorf("stalwart took the relay, but reading it back failed, and %s: %w", notReloaded, withoutSecret(err, relay.Password))
	}
	if !strings.EqualFold(stored.Host, relay.Host) || stored.Port != relay.Port {
		return errors.New("stalwart did not store the host and port of the relay as they were given, and " + notReloaded)
	}
	if stored.ImplicitTLS != relay.ImplicitTLS || stored.AllowInvalidCerts != relay.AllowInvalidCerts {
		return errors.New("stalwart did not store the TLS settings of the relay as they were given, and " + notReloaded)
	}
	// Stalwart shows the user name and masks the password.
	if stored.Auth.Type != "Basic" || stored.Auth.Username != relay.User {
		return errors.New("stalwart stored the relay without its login, and " + notReloaded)
	}
	if loosenLast {
		id, err := relayTLS(ctx, client)
		if err == nil {
			err = storeRelayTLS(ctx, client, id.ID, startTLSOptional)
		}
		if err != nil {
			return fmt.Errorf("stalwart stored the relay, but its connection must still be encrypted, and %s: %w", notReloaded, withoutSecret(err, relay.Password))
		}
	}
	if err := reloadSettings(ctx, client); err != nil {
		return reloadError("the relay and its login", withoutSecret(err, relay.Password))
	}
	return nil
}

// notify calls each notice.
func notify(notice []func(string)) func(string) {
	return func(text string) {
		for _, tell := range notice {
			tell(text)
		}
	}
}

// DirectDelivery sends mail for other domains to their MX hosts. It puts
// Stalwart's own tls rule back, unless the operator changed the rule since.
func DirectDelivery(ctx context.Context, client *Client, notice ...func(string)) error {
	if client == nil {
		return fmt.Errorf("missing stalwart client")
	}
	rules, err := outboundRules(ctx, client)
	if err != nil {
		return err
	}
	direct := map[string]any{"route": routeExpression("mx")}
	ruleSet := sameRule(rules.TLS, relayTLSRule)
	if ruleSet {
		direct["tls"] = defaultTLSRule
	}
	if partly, err := applyRoute(ctx, client, nil, direct); err != nil {
		return applyError(partly, err)
	}
	// A strategy that stays is not in use, so the reload goes on without it.
	removeErr := removeRelayTLS(ctx, client, ruleSet, notify(notice))
	if err := reloadSettings(ctx, client); err != nil {
		return reloadError("the change to MX delivery", err)
	}
	if removeErr != nil {
		return fmt.Errorf("mail for other domains uses their MX records, but the TLS strategy %s was not removed. Run the command again: %w", relayTLSName, removeErr)
	}
	return nil
}

// reloadSettings makes the running Stalwart use the stored settings. Without
// it a changed route waits for the next restart.
func reloadSettings(ctx context.Context, client *Client) error {
	raw, err := client.invoke(ctx, "z", "x:Action/set", map[string]any{
		"create": map[string]any{"a": map[string]any{"@type": "ReloadSettings"}},
	})
	if err != nil {
		return err
	}
	_, err = createdID(raw, "a")
	return err
}

// notReloaded ends an error about a stored relay that is not in use yet.
const notReloaded = "the settings were not reloaded, so what is stored takes effect when Stalwart restarts. Run the command again, or use --off"

// applyError says when Stalwart may hold one part of a change without the other.
func applyError(partly bool, err error) error {
	if !partly {
		return err
	}
	return fmt.Errorf("stalwart did not take the whole change. A part of it may be stored, and takes effect when Stalwart restarts. Fix the cause and run the command again: %w", err)
}

// reloadError says what is stored when the reload after it failed.
func reloadError(stored string, err error) error {
	hint := ""
	if strings.Contains(err.Error(), "forbidden") {
		hint = ". The operator role may lack the permission to reload: run inbai init again, then this command"
	}
	return fmt.Errorf("stalwart stored %s, but the reload of its settings failed, so it may deliver as before until it restarts: %w%s", stored, err, hint)
}

// withoutSecret returns err, or an error without its text when that holds
// secret, as it is or with the escapes of a quoted string.
func withoutSecret(err error, secret string) error {
	secret = strings.TrimSpace(secret)
	asJSON, _ := json.Marshal(secret)
	for _, quoted := range []string{`"` + secret + `"`, string(asJSON), strconv.Quote(secret)} {
		form := quoted[1 : len(quoted)-1]
		if form != "" && strings.Contains(err.Error(), form) {
			return errors.New("the answer is not shown because it holds the relay password")
		}
	}
	return err
}

// applyRoute stores the route, or removes it when route is nil, and sets the
// rules of the outbound strategy. Stalwart does these one by one: partly is
// true when it refused one of them and may have stored the other.
func applyRoute(ctx context.Context, client *Client, route, rules map[string]any) (partly bool, err error) {
	old, err := relayRoute(ctx, client)
	if err != nil {
		return false, err
	}
	id := old.ID
	calls := []jmapCall{{
		Name: "x:MtaOutboundStrategy/set",
		Args: map[string]any{"update": map[string]any{"singleton": rules}},
		ID:   "o",
	}}
	switch {
	case route == nil && id != "":
		calls = append([]jmapCall{{Name: "x:MtaRoute/set", Args: map[string]any{"destroy": []string{id}}, ID: "r"}}, calls...)
	case route != nil && id == "":
		calls = append([]jmapCall{{Name: "x:MtaRoute/set", Args: map[string]any{"create": map[string]any{"sm": route}}, ID: "r"}}, calls...)
	case route != nil:
		// Stalwart refuses an update that holds the name, also an unchanged one.
		delete(route, "name")
		calls = append([]jmapCall{{Name: "x:MtaRoute/set", Args: map[string]any{"update": map[string]any{id: route}}, ID: "r"}}, calls...)
	}
	found, err := client.invokeMany(ctx, calls)
	if err != nil {
		var refused *methodError
		return len(calls) > 1 && errors.As(err, &refused), err
	}
	var routeErr error
	switch {
	case route == nil && id != "":
		routeErr = destroyedID(found["r"], id)
	case route != nil && id == "":
		_, routeErr = createdID(found["r"], "sm")
	case route != nil:
		routeErr = updatedID(found["r"], id)
	}
	destinationErr := updatedID(found["o"], "singleton")
	if routeErr != nil {
		return destinationErr == nil, routeErr
	}
	return len(calls) > 1 && destinationErr != nil, destinationErr
}

func routeExpression(destination string) expression {
	return expression{
		Match: map[string]condition{"0": {If: "is_local_domain(rcpt_domain)", Then: "'local'"}},
		Else:  "'" + destination + "'",
	}
}

// storedRoute is a route as Stalwart shows it. The masked password is left out.
type storedRoute struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Host              string `json:"host"`
	Port              int    `json:"port"`
	ImplicitTLS       bool   `json:"implicitTls"`
	AllowInvalidCerts bool   `json:"allowInvalidCerts"`
	Auth              struct {
		Type     string `json:"@type"`
		Username string `json:"username"`
	} `json:"auth"`
}

// relayRoute returns the stored relay, or an empty route when there is none.
func relayRoute(ctx context.Context, client *Client) (storedRoute, error) {
	found, err := client.invokeMany(ctx, []jmapCall{
		{Name: "x:MtaRoute/query", Args: map[string]any{}, ID: "q"},
		{Name: "x:MtaRoute/get", Args: map[string]any{
			"properties": []string{"id", "name", "host", "port", "implicitTls", "allowInvalidCerts", "auth"},
			"#ids":       map[string]any{"resultOf": "q", "name": "x:MtaRoute/query", "path": "/ids"},
		}, ID: "g"},
	})
	if err != nil {
		return storedRoute{}, err
	}
	var list struct {
		List []storedRoute `json:"list"`
	}
	if err := json.Unmarshal(found["g"], &list); err != nil {
		return storedRoute{}, err
	}
	for _, route := range list.List {
		if route.Name == relayRouteName {
			return route, nil
		}
	}
	return storedRoute{}, nil
}

func destroyedID(raw json.RawMessage, id string) error {
	var body struct {
		Destroyed    []string `json:"destroyed"`
		NotDestroyed map[string]struct {
			Type        string `json:"type"`
			Description string `json:"description"`
		} `json:"notDestroyed"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return err
	}
	if missing, ok := body.NotDestroyed[id]; ok {
		detail := missing.Type
		if missing.Description != "" {
			detail = missing.Type + ": " + missing.Description
		}
		return fmt.Errorf("stalwart %s: %s", id, detail)
	}
	for _, destroyed := range body.Destroyed {
		if destroyed == id {
			return nil
		}
	}
	return fmt.Errorf("stalwart %s: missing destroy", id)
}
