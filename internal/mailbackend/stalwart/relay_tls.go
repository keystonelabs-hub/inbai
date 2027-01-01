// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
)

// relayTLSName is the TLS strategy for the connection to the relay. Stalwart
// gives no error for a rule that names a strategy it does not have, and then
// uses its defaults, so the strategy is stored and checked before the rule.
const relayTLSName = "inbai-relay"

// The values of startTls that inbAI writes.
const (
	startTLSRequire  = "require"
	startTLSOptional = "optional"
)

// expression is a rule of Stalwart's outbound strategy. Stalwart takes the
// first match in the order of the keys "0", "1" and so on.
type expression struct {
	Match map[string]condition `json:"match"`
	Else  string               `json:"else"`
}

type condition struct {
	If   string `json:"if"`
	Then string `json:"then"`
}

// defaultTLSRule is the tls rule Stalwart has on a new install.
var defaultTLSRule = expression{
	Match: map[string]condition{
		"0": {If: "retry_num > 0 && last_error == 'tls'", Then: "'invalid-tls'"},
	},
	Else: "'default'",
}

// relayTLSRule uses relayTLSName for the mail that routeExpression sends to
// the relay, on every try, and Stalwart's own rule for the rest.
var relayTLSRule = expression{
	Match: map[string]condition{
		"0": {If: "is_local_domain(rcpt_domain) && " + defaultTLSRule.Match["0"].If, Then: defaultTLSRule.Match["0"].Then},
		"1": {If: "is_local_domain(rcpt_domain)", Then: defaultTLSRule.Else},
	},
	Else: "'" + relayTLSName + "'",
}

// storedRules are the route and tls rules as Stalwart shows them.
type storedRules struct {
	Route json.RawMessage `json:"route"`
	TLS   json.RawMessage `json:"tls"`
}

// toRelay says whether mail takes the relay with these rules.
func (r storedRules) toRelay() bool {
	return strings.Contains(string(r.Route), relayRouteName)
}

// ownTLSRule returns a tls rule that neither Stalwart nor inbAI wrote, or "".
func (r storedRules) ownTLSRule() string {
	if len(r.TLS) == 0 || string(r.TLS) == "null" || sameRule(r.TLS, defaultTLSRule) || sameRule(r.TLS, relayTLSRule) {
		return ""
	}
	return string(r.TLS)
}

func sameRule(raw json.RawMessage, want expression) bool {
	var got expression
	if err := json.Unmarshal(raw, &got); err != nil {
		return false
	}
	return got.Else == want.Else && maps.Equal(got.Match, want.Match)
}

func outboundRules(ctx context.Context, client *Client) (storedRules, error) {
	raw, err := client.invoke(ctx, "og", "x:MtaOutboundStrategy/get", map[string]any{
		"ids":        []string{"singleton"},
		"properties": []string{"route", "tls"},
	})
	if err != nil {
		return storedRules{}, err
	}
	var list struct {
		List []storedRules `json:"list"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return storedRules{}, err
	}
	if len(list.List) != 1 {
		return storedRules{}, errors.New("stalwart did not show its outbound strategy")
	}
	return list.List[0], nil
}

// relayRules are the rules that send mail to the relay with relayTLSName.
func relayRules() map[string]any {
	return map[string]any{"route": routeExpression(relayRouteName), "tls": relayTLSRule}
}

func setOutboundRules(ctx context.Context, client *Client, rules map[string]any) error {
	raw, err := client.invoke(ctx, "o", "x:MtaOutboundStrategy/set", map[string]any{
		"update": map[string]any{"singleton": rules},
	})
	if err != nil {
		return err
	}
	return updatedID(raw, "singleton")
}

// checkRelayRules reads the two rules back. When Stalwart holds other ones, it
// takes the relay out of use, and its tls rule too.
func checkRelayRules(ctx context.Context, client *Client) error {
	rules, err := outboundRules(ctx, client)
	if err != nil {
		return fmt.Errorf("stalwart took the rules for the relay, but reading them back failed, and %s: %w", notReloaded, err)
	}
	if sameRule(rules.Route, routeExpression(relayRouteName)) && sameRule(rules.TLS, relayTLSRule) {
		return nil
	}
	direct := map[string]any{"route": routeExpression("mx")}
	if sameRule(rules.TLS, relayTLSRule) {
		direct["tls"] = defaultTLSRule
	}
	if err := setOutboundRules(ctx, client, direct); err != nil {
		return fmt.Errorf("stalwart did not store the rules for the relay as they were given, and taking the relay out of use failed too: %w. Run inbai domain relay --off", err)
	}
	return errors.New("stalwart did not store the rules for the relay as they were given. Mail for other domains is set to use their MX records instead, and " + notReloaded)
}

// storedTLS is a TLS strategy as Stalwart shows it.
type storedTLS struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	StartTLS          string `json:"startTls"`
	AllowInvalidCerts bool   `json:"allowInvalidCerts"`
	Dane              string `json:"dane"`
	MtaSts            string `json:"mtaSts"`
}

// relayTLS returns the stored TLS strategy, or an empty one when there is none.
func relayTLS(ctx context.Context, client *Client) (storedTLS, error) {
	found, err := client.invokeMany(ctx, []jmapCall{
		{Name: "x:MtaTlsStrategy/query", Args: map[string]any{}, ID: "sq"},
		{Name: "x:MtaTlsStrategy/get", Args: map[string]any{
			"properties": []string{"id", "name", "startTls", "allowInvalidCerts", "dane", "mtaSts"},
			"#ids":       map[string]any{"resultOf": "sq", "name": "x:MtaTlsStrategy/query", "path": "/ids"},
		}, ID: "sg"},
	})
	if err != nil {
		return storedTLS{}, err
	}
	var list struct {
		List []storedTLS `json:"list"`
	}
	if err := json.Unmarshal(found["sg"], &list); err != nil {
		return storedTLS{}, err
	}
	for _, strategy := range list.List {
		if strategy.Name == relayTLSName {
			return strategy, nil
		}
	}
	return storedTLS{}, nil
}

// storeRelayTLS creates the TLS strategy, or changes the one with id, and
// reads it back. dane is never "require": Stalwart cannot use that with a relay.
func storeRelayTLS(ctx context.Context, client *Client, id, startTLS string) error {
	strategy := map[string]any{
		"startTls":          startTLS,
		"allowInvalidCerts": false,
		"dane":              "optional",
		"mtaSts":            "optional",
	}
	args := map[string]any{"update": map[string]any{id: strategy}}
	if id == "" {
		strategy["name"] = relayTLSName
		args = map[string]any{"create": map[string]any{"st": strategy}}
	}
	raw, err := client.invoke(ctx, "s", "x:MtaTlsStrategy/set", args)
	if err != nil {
		return err
	}
	if id == "" {
		_, err = createdID(raw, "st")
	} else {
		err = updatedID(raw, id)
	}
	if err != nil {
		return err
	}
	stored, err := relayTLS(ctx, client)
	if err != nil {
		return fmt.Errorf("reading the TLS strategy back failed: %w", err)
	}
	want := storedTLS{ID: stored.ID, Name: relayTLSName, StartTLS: startTLS, Dane: "optional", MtaSts: "optional"}
	if stored.ID == "" || stored != want {
		return errors.New("stalwart did not store the TLS strategy as it was given")
	}
	return nil
}

// removeRelayTLS removes the TLS strategy when no rule names it. wasUsed says
// that the tls rule was the one of inbAI.
func removeRelayTLS(ctx context.Context, client *Client, wasUsed bool, notice func(string)) error {
	rules, err := outboundRules(ctx, client)
	if err != nil {
		return err
	}
	if strings.Contains(string(rules.TLS), relayTLSName) {
		if wasUsed {
			return errors.New("the tls rule still names it")
		}
		notice("Stalwart has a tls rule for outbound mail that is not from this command and names the TLS strategy " + relayTLSName + ". Both were left as they are: " + string(rules.TLS))
		return nil
	}
	stored, err := relayTLS(ctx, client)
	if err != nil {
		// A role from before the TLS strategy never stored one.
		if !wasUsed && strings.Contains(err.Error(), "forbidden") {
			return nil
		}
		return err
	}
	if stored.ID == "" {
		return nil
	}
	raw, err := client.invoke(ctx, "sd", "x:MtaTlsStrategy/set", map[string]any{"destroy": []string{stored.ID}})
	if err != nil {
		return err
	}
	return destroyedID(raw, stored.ID)
}

// relayTLSError says that the relay and its password were not stored.
func relayTLSError(err error) error {
	hint := ""
	if strings.Contains(err.Error(), "forbidden") {
		hint = ". The operator role may lack the permission for TLS strategies: run inbai upgrade, or inbai init again, then this command"
	}
	return fmt.Errorf("stalwart did not take the TLS settings of the relay, so the relay and its password were not stored: %w%s", err, hint)
}
