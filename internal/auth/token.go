// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const tokenTTL = 10 * time.Minute

// ErrRejected is returned when a credential or token is not accepted.
var ErrRejected = errors.New("rejected")

// ErrUnavailable is returned when the credential store cannot be read.
// The credential or token is not accepted. The caller may retry.
var ErrUnavailable = errors.New("credential store is unavailable")

// Store is the PostgreSQL state a Directory keeps. *store.Postgres implements it.
// AgentExists is true when a client credential or an agent key names the agent.
type Store interface {
	SaveClient(ctx context.Context, id, agent string, hash []byte, operator bool) error
	Client(ctx context.Context, id string) (agent string, hash []byte, operator bool, ok bool, err error)
	DeleteClient(ctx context.Context, id string) (agent string, ok bool, err error)
	AgentExists(ctx context.Context, agent string) (bool, error)
	SuspendAgent(ctx context.Context, agent string) error
	ResumeAgent(ctx context.Context, agent string) error
	AgentSuspended(ctx context.Context, agent string) (bool, error)
	KeyStore
}

// Directory issues client credentials and agent keys and verifies access tokens and keys.
// A token or a key names the caller. It does not authorize an inbox.
type Directory struct {
	key      []byte
	audience string
	now      func() time.Time

	db Store
	// grants is db as a GrantStore, when it is one. Without it there is no sign-in.
	grants    GrantStore
	mu        sync.Mutex
	clients   map[string]storedClient
	suspended map[string]bool
}

type storedClient struct {
	hash     []byte
	agent    string
	operator bool
}

// claims is an access token's body. A token from a client credential names the issuer as its
// audience, no connection, and the client id it was exchanged for. A token from sign-in names
// the MCP URL as its audience and the connection it was issued for, and never the operator or
// a client id. A token issued before tokens named their client id has none, and is checked as
// before.
type claims struct {
	Subject    string `json:"sub"`
	Audience   string `json:"aud"`
	Expires    int64  `json:"exp"`
	Operator   bool   `json:"op"`
	Connection string `json:"cid,omitempty"`
	Client     string `json:"clt,omitempty"`
}

// NewDirectory returns a directory that signs tokens with key for audience.
func NewDirectory(key []byte, audience string) *Directory {
	copied := append([]byte(nil), key...)
	return &Directory{
		key:       copied,
		audience:  audience,
		now:       time.Now,
		clients:   map[string]storedClient{},
		suspended: map[string]bool{},
	}
}

// SetDB stores client credentials, agent keys, and suspensions in PostgreSQL.
// Without it the directory issues and accepts no agent key. When db is also a GrantStore,
// the directory exchanges authorization codes and refresh tokens.
func (d *Directory) SetDB(db Store) {
	d.db = db
	d.grants, _ = db.(GrantStore)
}

// Create issues a client id and a secret. The secret is returned once.
// The stored value is a hash. agent is the token subject.
func (d *Directory) Create(agent string, operator bool) (string, string, error) {
	if strings.TrimSpace(agent) == "" {
		return "", "", fmt.Errorf("%w: agent name is empty", ErrRejected)
	}
	id, err := randomToken(16)
	if err != nil {
		return "", "", err
	}
	secret, err := randomToken(32)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(secret))
	if d.db != nil {
		if err := d.db.SaveClient(context.Background(), id, agent, sum[:], operator); err != nil {
			return "", "", err
		}
		return id, secret, nil
	}
	d.mu.Lock()
	d.clients[id] = storedClient{hash: sum[:], agent: agent, operator: operator}
	d.mu.Unlock()
	return id, secret, nil
}

// Exchange checks a client secret and returns a signed bearer token.
func (d *Directory) Exchange(id, secret string) (string, int, error) {
	sum := sha256.Sum256([]byte(secret))
	var client storedClient
	var ok bool
	if d.db != nil {
		agent, hash, operator, found, err := d.db.Client(context.Background(), id)
		if err != nil {
			return "", 0, err
		}
		client = storedClient{hash: hash, agent: agent, operator: operator}
		ok = found
	} else {
		d.mu.Lock()
		client, ok = d.clients[id]
		d.mu.Unlock()
	}
	if !ok || !hmac.Equal(sum[:], client.hash) {
		return "", 0, ErrRejected
	}
	suspended, err := d.Suspended(client.agent)
	if err != nil {
		return "", 0, err
	}
	if suspended {
		return "", 0, ErrRejected
	}
	token, err := d.sign(claims{
		Subject:  client.agent,
		Audience: d.audience,
		Expires:  d.now().Add(tokenTTL).Unix(),
		Operator: client.operator,
		Client:   id,
	})
	if err != nil {
		return "", 0, err
	}
	return token, int(tokenTTL.Seconds()), nil
}

// RevokeClient deletes one client credential by its client id. The next exchange with it is
// refused, and so is the next request with an access token issued for it. found is false when
// no credential has the id. The agent, its other credentials, keys, and suspension are unchanged.
func (d *Directory) RevokeClient(id string) (agent string, found bool, err error) {
	if d.db != nil {
		return d.db.DeleteClient(context.Background(), id)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	client, ok := d.clients[id]
	if !ok {
		return "", false, nil
	}
	delete(d.clients, id)
	return client.agent, true, nil
}

// Suspend stops an agent from exchanging a secret or using an existing token or key.
// found is false when no client credential or agent key names the agent. Nothing is stored then.
// The suspension is stored when err is nil and found is true.
func (d *Directory) Suspend(agent string) (found bool, err error) {
	if d.db != nil {
		ctx := context.Background()
		found, err := d.db.AgentExists(ctx, agent)
		if err != nil || !found {
			return false, err
		}
		if err := d.db.SuspendAgent(ctx, agent); err != nil {
			return false, err
		}
		return true, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, client := range d.clients {
		if client.agent == agent {
			d.suspended[agent] = true
			return true, nil
		}
	}
	return false, nil
}

// Resume lifts a suspension, so the agent can exchange its secret again.
// An access token issued before the suspension is accepted again until it expires:
// a suspension blocks tokens, it does not revoke them.
// found is false when no credential names the agent. Nothing is changed then.
// The suspension is removed when err is nil and found is true. An agent that is not
// suspended is found and left as it is.
func (d *Directory) Resume(agent string) (found bool, err error) {
	if d.db != nil {
		ctx := context.Background()
		found, err := d.db.AgentExists(ctx, agent)
		if err != nil || !found {
			return false, err
		}
		if err := d.db.ResumeAgent(ctx, agent); err != nil {
			return false, err
		}
		return true, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, client := range d.clients {
		if client.agent == agent {
			delete(d.suspended, agent)
			return true, nil
		}
	}
	return false, nil
}

// Exists reports whether a credential names the agent.
func (d *Directory) Exists(agent string) (bool, error) {
	if d.db != nil {
		return d.db.AgentExists(context.Background(), agent)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, client := range d.clients {
		if client.agent == agent {
			return true, nil
		}
	}
	return false, nil
}

// Suspended reports whether the agent is stopped.
// err wraps ErrUnavailable when the suspension state cannot be read.
func (d *Directory) Suspended(agent string) (bool, error) {
	if d.db != nil {
		ok, err := d.db.AgentSuspended(context.Background(), agent)
		if err != nil {
			return false, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		return ok, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.suspended[agent], nil
}

// Forget removes the agent's client credentials and suspension from a directory without a
// database. With one, the store removes those rows when the agent is deleted, and Forget does
// nothing.
func (d *Directory) Forget(agent string) error {
	if d.db != nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, client := range d.clients {
		if client.agent == agent {
			delete(d.clients, id)
		}
	}
	delete(d.suspended, agent)
	return nil
}

// Verify checks the signature, audience, expiry, and suspension of an access token for the
// REST API, and that its agent still exists, so a token issued before the agent was deleted
// is rejected. The audience must be the issuer: a token from sign-in, whose audience is the
// MCP URL, is rejected. A token that names a client credential that no longer exists is
// rejected. A token is not accepted when its agent's state or its credential cannot be read. err
// wraps ErrUnavailable then.
func (d *Directory) Verify(token string) (subject string, operator bool, err error) {
	body, err := d.parse(token)
	if err != nil {
		return "", false, err
	}
	if body.Audience != d.audience {
		return "", false, ErrRejected
	}
	return d.verified(body)
}

// verified checks that a token's agent still exists and is not suspended, for a token whose
// audience is the issuer, and that the client credential the token names still exists for
// that agent. err wraps ErrUnavailable when any of these cannot be read.
func (d *Directory) verified(body claims) (subject string, operator bool, err error) {
	exists, err := d.Exists(body.Subject)
	if err != nil {
		return "", false, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if !exists {
		return "", false, ErrRejected
	}
	suspended, err := d.Suspended(body.Subject)
	if err != nil {
		return "", false, err
	}
	if suspended {
		return "", false, ErrRejected
	}
	if body.Client != "" {
		ok, err := d.clientOf(body.Client, body.Subject)
		if err != nil {
			return "", false, err
		}
		if !ok {
			return "", false, ErrRejected
		}
	}
	return body.Subject, body.Operator, nil
}

// clientOf reports whether the client credential id exists and names agent.
// err wraps ErrUnavailable when the credential cannot be read.
func (d *Directory) clientOf(id, agent string) (bool, error) {
	if d.db != nil {
		owner, _, _, found, err := d.db.Client(context.Background(), id)
		if err != nil {
			return false, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		return found && owner == agent, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	client, found := d.clients[id]
	return found && client.agent == agent, nil
}

func (d *Directory) sign(body claims) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, d.key)
	_, _ = mac.Write([]byte(payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func (d *Directory) parse(token string) (claims, error) {
	payload, sig, ok := strings.Cut(token, ".")
	if !ok || payload == "" || sig == "" {
		return claims{}, ErrRejected
	}
	mac := hmac.New(sha256.New, d.key)
	_, _ = mac.Write([]byte(payload))
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, mac.Sum(nil)) {
		return claims{}, ErrRejected
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return claims{}, ErrRejected
	}
	var body claims
	if err := json.Unmarshal(raw, &body); err != nil {
		return claims{}, ErrRejected
	}
	if body.Subject == "" || body.Expires <= d.now().Unix() {
		return claims{}, ErrRejected
	}
	// Each audience has its one shape: the issuer with no connection, or the MCP URL with a
	// connection and never the operator or a client id.
	switch body.Audience {
	case d.audience:
		if body.Connection != "" {
			return claims{}, ErrRejected
		}
	case d.Resource():
		if body.Connection == "" || body.Operator || body.Client != "" {
			return claims{}, ErrRejected
		}
	default:
		return claims{}, ErrRejected
	}
	return body, nil
}

func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
