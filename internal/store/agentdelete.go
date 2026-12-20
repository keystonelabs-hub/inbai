// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// AgentDelete names the agent DeleteAgent removes. Owner is the permission that marks an
// inbox the agent owns. KeyPrefix starts the idempotency key of every request the agent made.
type AgentDelete struct {
	Agent     string
	Owner     string
	KeyPrefix string
}

// DeleteAgent removes every row that names del.Agent, in one transaction: client credentials,
// keys, the registration, sign-in connections with their codes and refresh tokens, reconnect
// codes, grants, the agent's webhooks with their deliveries, bulk jobs with their job_queue
// entries, idempotency keys, and the suspension. Audit rows stay. found is false when no credential, key, registration,
// connection, grant, or suspension names the agent. When the agent holds del.Owner on any
// inbox, owned lists those inboxes in order and nothing is deleted.
//
// The agent's ownership lock and reconnect lock are held to the end. A write that checks under
// one of them that the agent exists either commits first and is removed here, or runs after
// and finds the agent gone: CreateOwned with MustExist, ShareGrant with mustExist,
// SaveKnownGrant, Subscribe with MustExist, and IssueReconnectCode. SaveGrant, SaveAgentKey,
// and SuspendAgent do not check: one of those that runs after writes its row for the name.
// The rows that can make a new credential go first: reconnect codes, then
// authorization codes, then connections, then their refresh tokens. That is the order
// UseReconnectCode, RedeemCode, and RotateRefresh lock them in, so one of those that is
// running is waited for, and each later statement here sees the key, connection, or token it
// wrote.
//
// A queue entry that a worker already claimed is not locked, so it is deleted too. The
// worker's AckJob, RetryJob, or FailJob then changes no row. The worker reads the bulk_job
// row before each batch and stops when it is gone. See service.RunBulkJob.
func (p *Postgres) DeleteAgent(ctx context.Context, del AgentDelete) (owned []string, found bool, err error) {
	if del.Agent == "" || del.Owner == "" || del.KeyPrefix == "" {
		return nil, false, errors.New("delete agent: agent, owner permission, and key prefix are required")
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockOwner(ctx, tx, del.Agent); err != nil {
		return nil, false, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('reconnect_code'), hashtext($1))`, del.Agent); err != nil {
		return nil, false, err
	}
	err = tx.QueryRow(ctx, `
SELECT EXISTS(SELECT 1 FROM agent_credential WHERE agent = $1)
    OR EXISTS(SELECT 1 FROM agent_key WHERE agent = $1)
    OR EXISTS(SELECT 1 FROM registered_agent WHERE agent = $1)
    OR EXISTS(SELECT 1 FROM oauth_connection WHERE agent = $1)
    OR EXISTS(SELECT 1 FROM access_grant WHERE agent = $1)
    OR EXISTS(SELECT 1 FROM agent_suspension WHERE agent = $1)`, del.Agent).Scan(&found)
	if err != nil || !found {
		return nil, false, err
	}
	rows, err := tx.Query(ctx, `
SELECT inbox FROM access_grant WHERE agent = $1 AND permission = $2 ORDER BY inbox`, del.Agent, del.Owner)
	if err != nil {
		return nil, false, err
	}
	owned, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(owned) > 0 {
		return owned, true, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM reconnect_code WHERE agent = $1`, del.Agent); err != nil {
		return nil, false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM oauth_code WHERE agent = $1`, del.Agent); err != nil {
		return nil, false, err
	}
	rows, err = tx.Query(ctx, `DELETE FROM oauth_connection WHERE agent = $1 RETURNING id`, del.Agent)
	if err != nil {
		return nil, false, err
	}
	connections, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, false, err
	}
	if len(connections) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM oauth_refresh WHERE connection_id = ANY($1)`, connections); err != nil {
			return nil, false, err
		}
	}
	// The subscriptions are deleted before their deliveries for the reason Unsubscribe gives.
	// An operator's webhook is the operator's, not the agent's.
	rows, err = tx.Query(ctx, `DELETE FROM webhook_subscription WHERE agent = $1 AND NOT operator RETURNING id`, del.Agent)
	if err != nil {
		return nil, false, err
	}
	subs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, false, err
	}
	if len(subs) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM webhook_delivery WHERE subscription_id = ANY($1)`, subs); err != nil {
			return nil, false, err
		}
	}
	for _, stmt := range []struct {
		sql string
		arg string
	}{
		{`DELETE FROM agent_key WHERE agent = $1`, del.Agent},
		{`DELETE FROM agent_credential WHERE agent = $1`, del.Agent},
		{`DELETE FROM registered_agent WHERE agent = $1`, del.Agent},
		{`DELETE FROM access_grant WHERE agent = $1`, del.Agent},
		{`DELETE FROM job_queue WHERE kind = 'bulk.generate' AND unique_key IN (SELECT id FROM bulk_job WHERE agent = $1)`, del.Agent},
		{`DELETE FROM bulk_job WHERE agent = $1`, del.Agent},
		{`DELETE FROM idempotency WHERE starts_with(key, $1)`, del.KeyPrefix},
		{`DELETE FROM agent_suspension WHERE agent = $1`, del.Agent},
	} {
		if _, err := tx.Exec(ctx, stmt.sql, stmt.arg); err != nil {
			return nil, false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	return nil, true, nil
}
