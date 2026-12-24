// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ErrLimit is returned by CreateOwned when the agent already owns as many inboxes as its limit.
var ErrLimit = errors.New("owned inbox limit reached")

// ErrNotHeld is returned by ShareGrant when the sharing agent does not hold the owner permission
// or the permission it shares.
var ErrNotHeld = errors.New("grant not held")

// ErrAgentGone is returned by a write that asked for its agent to exist when no credential,
// key, registration, or sign-in connection names that agent any more. Nothing is written.
var ErrAgentGone = errors.New("agent does not exist")

// Ownership is the set of grants that make an agent the owner of a new inbox.
// Owner is the permission that marks ownership. Perms are written with it.
// Kind and Key name the idempotency key of the create, or are empty when it had none.
// MustExist makes CreateOwned write nothing, and return ErrAgentGone, once Agent no longer
// exists. The service sets it. Tests that own inboxes for agents without credentials leave it off.
type Ownership struct {
	Agent     string
	Inbox     string
	Owner     string
	Perms     []string
	Limit     int
	Kind      string
	Key       string
	MustExist bool
}

// lockOwner serializes the ownership writes of one agent, so two creates cannot both pass its
// limit. DeleteAgent holds it too, so a write that checks the agent exists under it sees the
// state before or after a delete, never between.
//
// Lock order: an inbox's grant lock comes before an agent's ownership lock, never after.
// ShareGrant takes both, in that order. CreateOwned, SaveKnownGrant, and DeleteAgent take only
// the agent's, and Subscribe takes the agent's before its webhook lock. No path takes an
// inbox's grant lock while it holds an agent's.
func lockOwner(ctx context.Context, tx pgx.Tx, agent string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('inbox_owner'), hashtext($1))`, agent)
	return err
}

// lockKnownAgent takes the agent's ownership lock and then checks that the agent still exists,
// as AgentExists says. ErrAgentGone means it does not.
func lockKnownAgent(ctx context.Context, tx pgx.Tx, agent string) error {
	if err := lockOwner(ctx, tx, agent); err != nil {
		return err
	}
	return requireAgent(ctx, tx, agent)
}

// requireAgent is the check in lockKnownAgent, for a caller that already holds the lock.
func requireAgent(ctx context.Context, tx pgx.Tx, agent string) error {
	ok, err := agentExists(ctx, tx, agent)
	if err != nil {
		return err
	}
	if !ok {
		return ErrAgentGone
	}
	return nil
}

// lockInboxGrants serializes grant writes on one inbox with ForgetInbox, so a share cannot land
// on an inbox whose grants are being removed.
func lockInboxGrants(ctx context.Context, tx pgx.Tx, inbox string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('access_grant'), hashtext($1))`, inbox)
	return err
}

// CreateOwned writes the grants that make own.Agent the owner of own.Inbox, in one transaction,
// and marks the create's idempotency key done in the same transaction.
// When the agent already holds own.Owner on the inbox nothing is written and wrote is false:
// the grants were written by an earlier call, and grants an operator revoked since stay revoked.
// Otherwise the agent must own fewer than own.Limit inboxes, or the result is ErrLimit.
// With own.MustExist the agent must still exist, or the result is ErrAgentGone.
// A lock per agent makes concurrent calls for one agent take turns.
func (p *Postgres) CreateOwned(ctx context.Context, own Ownership) (wrote bool, err error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockOwner(ctx, tx, own.Agent); err != nil {
		return false, err
	}
	if own.MustExist {
		if err := requireAgent(ctx, tx, own.Agent); err != nil {
			return false, err
		}
	}
	var held bool
	if err := tx.QueryRow(ctx, `
SELECT EXISTS(SELECT 1 FROM access_grant WHERE agent = $1 AND inbox = $2 AND permission = $3)`,
		own.Agent, own.Inbox, own.Owner).Scan(&held); err != nil {
		return false, err
	}
	if !held {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM access_grant WHERE agent = $1 AND permission = $2`,
			own.Agent, own.Owner).Scan(&count); err != nil {
			return false, err
		}
		if count >= own.Limit {
			return false, ErrLimit
		}
		for _, perm := range own.Perms {
			if _, err := tx.Exec(ctx, `
INSERT INTO access_grant (agent, inbox, permission) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING`, own.Agent, own.Inbox, perm); err != nil {
				return false, err
			}
		}
	}
	if own.Key != "" {
		if _, err := tx.Exec(ctx, `
UPDATE idempotency SET state = 'done'
WHERE kind = $1 AND key = $2 AND state = 'in_progress' AND payload = $3`, own.Kind, own.Key, own.Inbox); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return !held, nil
}

// ShareGrant records one grant for agent on inbox while owner still holds both ownerPerm and
// perm on that inbox, checked inside the transaction. An empty owner skips that check.
// ErrNotHeld means owner does not hold one of them. With mustExist, agent must still exist,
// checked under its ownership lock, or the result is ErrAgentGone. A repeat is the same grant.
func (p *Postgres) ShareGrant(ctx context.Context, owner, ownerPerm, agent, inbox, perm string, mustExist bool) (added bool, err error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockInboxGrants(ctx, tx, inbox); err != nil {
		return false, err
	}
	if owner != "" {
		var held bool
		if err := tx.QueryRow(ctx, `
SELECT EXISTS(SELECT 1 FROM access_grant WHERE agent = $1 AND inbox = $2 AND permission = $3)
   AND EXISTS(SELECT 1 FROM access_grant WHERE agent = $1 AND inbox = $2 AND permission = $4)`,
			owner, inbox, ownerPerm, perm).Scan(&held); err != nil {
			return false, err
		}
		if !held {
			return false, ErrNotHeld
		}
	}
	if mustExist {
		if err := lockKnownAgent(ctx, tx, agent); err != nil {
			return false, err
		}
	}
	tag, err := tx.Exec(ctx, `
INSERT INTO access_grant (agent, inbox, permission) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING`, agent, inbox, perm)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, tx.Commit(ctx)
}

// CountGrants returns how many grants of one permission the agent holds.
func (p *Postgres) CountGrants(ctx context.Context, agent, permission string) (int, error) {
	var n int
	err := p.pool.QueryRow(ctx, `SELECT count(*) FROM access_grant WHERE agent = $1 AND permission = $2`,
		agent, permission).Scan(&n)
	return n, err
}

// GrantedInbox is one inbox an agent holds a grant on, with its permissions in order.
// Address is the address BindInbox stored, or empty.
type GrantedInbox struct {
	Inbox       string
	Address     string
	Permissions []string
}

// GrantedInboxes returns the inboxes agent holds a grant on, ordered by inbox id, after the id
// after, at most limit of them. Grants on * are not inboxes and are left out.
func (p *Postgres) GrantedInboxes(ctx context.Context, agent, after string, limit int) ([]GrantedInbox, error) {
	rows, err := p.pool.Query(ctx, `
SELECT g.inbox, coalesce(max(c.address), ''), array_agg(g.permission ORDER BY g.permission)
FROM access_grant g LEFT JOIN inbox_cursor c ON c.inbox = g.inbox
WHERE g.agent = $1 AND g.inbox <> '*' AND g.inbox > $2
GROUP BY g.inbox ORDER BY g.inbox LIMIT $3`, agent, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (GrantedInbox, error) {
		var item GrantedInbox
		err := row.Scan(&item.Inbox, &item.Address, &item.Permissions)
		return item, err
	})
}
