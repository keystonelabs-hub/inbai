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
}

// SetRelay sends mail for other domains through one authenticated SMTP relay.
// Mail for a domain this server hosts stays local. An error never holds the
// relay password.
func SetRelay(ctx context.Context, client *Client, relay Relay) error {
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
	if partly, err := applyRoute(ctx, client, route, relayRouteName); err != nil {
		return applyError(partly, withoutSecret(err, relay.Password))
	}
	stored, err := relayRoute(ctx, client)
	if err != nil {
		return fmt.Errorf("stalwart took the relay, but reading it back failed, and %s: %w", notReloaded, withoutSecret(err, relay.Password))
	}
	if !strings.EqualFold(stored.Host, relay.Host) || stored.Port != relay.Port {
		return errors.New("stalwart did not store the host and port of the relay as they were given, and " + notReloaded)
	}
	// Stalwart shows the user name and masks the password.
	if stored.Auth.Type != "Basic" || stored.Auth.Username != relay.User {
		return errors.New("stalwart stored the relay without its login, and " + notReloaded)
	}
	if err := reloadSettings(ctx, client); err != nil {
		return reloadError("the relay and its login", withoutSecret(err, relay.Password))
	}
	return nil
}

// DirectDelivery sends mail for other domains to their MX hosts.
func DirectDelivery(ctx context.Context, client *Client) error {
	if client == nil {
		return fmt.Errorf("missing stalwart client")
	}
	if partly, err := applyRoute(ctx, client, nil, "mx"); err != nil {
		return applyError(partly, err)
	}
	if err := reloadSettings(ctx, client); err != nil {
		return reloadError("the change to MX delivery", err)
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

// applyRoute stores the route, or removes it when route is nil, and sends mail
// for other domains to destination. Stalwart does these one by one: partly is
// true when it refused one of them and may have stored the other.
func applyRoute(ctx context.Context, client *Client, route map[string]any, destination string) (partly bool, err error) {
	old, err := relayRoute(ctx, client)
	if err != nil {
		return false, err
	}
	id := old.ID
	calls := []jmapCall{{
		Name: "x:MtaOutboundStrategy/set",
		Args: map[string]any{"update": map[string]any{"singleton": map[string]any{"route": routeExpression(destination)}}},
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

func routeExpression(destination string) map[string]any {
	return map[string]any{
		"match": map[string]any{
			"0": map[string]any{"if": "is_local_domain(rcpt_domain)", "then": "'local'"},
		},
		"else": "'" + destination + "'",
	}
}

// storedRoute is a route as Stalwart shows it. The masked password is left out.
type storedRoute struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Host string `json:"host"`
	Port int    `json:"port"`
	Auth struct {
		Type     string `json:"@type"`
		Username string `json:"username"`
	} `json:"auth"`
}

// relayRoute returns the stored relay, or an empty route when there is none.
func relayRoute(ctx context.Context, client *Client) (storedRoute, error) {
	found, err := client.invokeMany(ctx, []jmapCall{
		{Name: "x:MtaRoute/query", Args: map[string]any{}, ID: "q"},
		{Name: "x:MtaRoute/get", Args: map[string]any{
			"properties": []string{"id", "name", "host", "port", "auth"},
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
