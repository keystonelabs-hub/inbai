// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// SaveGrant records one permission. A repeat is the same grant.
func (p *Postgres) SaveGrant(ctx context.Context, agent, inbox, permission string) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO access_grant (agent, inbox, permission) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING`, agent, inbox, permission)
	return err
}

// SaveKnownGrant records one permission while agent still exists, as AgentExists says. The
// check runs under the agent's ownership lock, which DeleteAgent holds, so a delete running at
// the same time either commits first and the result is ErrAgentGone, with nothing written, or
// runs after and removes the grant. A repeat is the same grant.
func (p *Postgres) SaveKnownGrant(ctx context.Context, agent, inbox, permission string) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockKnownAgent(ctx, tx, agent); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO access_grant (agent, inbox, permission) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING`, agent, inbox, permission); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteGrant removes one permission. A missing grant is not an error.
func (p *Postgres) DeleteGrant(ctx context.Context, agent, inbox, permission string) error {
	_, err := p.TakeGrant(ctx, agent, inbox, permission)
	return err
}

// TakeGrant is DeleteGrant, and reports whether there was a grant to remove.
func (p *Postgres) TakeGrant(ctx context.Context, agent, inbox, permission string) (bool, error) {
	tag, err := p.pool.Exec(ctx, `DELETE FROM access_grant WHERE agent = $1 AND inbox = $2 AND permission = $3`, agent, inbox, permission)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) HasGrant(ctx context.Context, agent, inbox, permission string) (bool, error) {
	var ok bool
	err := p.pool.QueryRow(ctx, `
SELECT EXISTS(SELECT 1 FROM access_grant WHERE agent = $1 AND inbox = $2 AND permission = $3)`,
		agent, inbox, permission).Scan(&ok)
	return ok, err
}

// BucketLimit pairs a counter bucket key with its maximum allowed count.
type BucketLimit struct {
	Key   string
	Limit int
	// Count is how many uses are counted or given back at once. 0 means 1.
	Count int
}

// Uses is Count, or 1 when Count is not set.
func (b BucketLimit) Uses() int { return max(b.Count, 1) }

// Consume adds one to both counters when each is still under its limit.
// A rejected consume leaves both counters unchanged.
func (p *Postgres) Consume(ctx context.Context, inboxKey, domainKey string, inboxLimit, domainLimit int) (bool, error) {
	refused, err := p.ConsumeBuckets(ctx, []BucketLimit{
		{Key: inboxKey, Limit: inboxLimit},
		{Key: domainKey, Limit: domainLimit},
	})
	return err == nil && refused < 0, err
}

// ConsumeBuckets atomically adds its Uses to every bucket when all stay within their limits.
// If any bucket would go over its limit, none of the buckets change. It returns -1 when
// every bucket was counted, or else the index of the bucket that refused, so the caller
// can say which limit was hit. A bucket with a limit of 0 or less refuses before any other,
// and then one whose Uses are more than its limit, which no wait can help.
//
// Each bucket locks its row, so a key may be listed once only, and callers that share buckets
// must list them in the same order. Otherwise two of them can wait for each other.
func (p *Postgres) ConsumeBuckets(ctx context.Context, buckets []BucketLimit) (int, error) {
	for i, b := range buckets {
		if b.Limit <= 0 {
			return i, nil
		}
	}
	for i, b := range buckets {
		if b.Uses() > b.Limit {
			return i, nil
		}
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return -1, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for i, b := range buckets {
		ok, err := bump(ctx, tx, b)
		if err != nil {
			return -1, err
		}
		if !ok {
			return i, nil
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return -1, err
	}
	return -1, nil
}

// bump adds the uses of b to its counter when that stays within the limit. The WHERE does not
// cover a counter that has no row yet, so the caller checks first that the uses alone fit. The
// room is worked out here, because used + uses could be too large for the column's type.
func bump(ctx context.Context, tx pgx.Tx, b BucketLimit) (bool, error) {
	var used int
	err := tx.QueryRow(ctx, `
INSERT INTO quota_counter (bucket, used) VALUES ($1, $2)
ON CONFLICT (bucket) DO UPDATE SET used = quota_counter.used + EXCLUDED.used
WHERE quota_counter.used <= $3
RETURNING used`, b.Key, b.Uses(), b.Limit-b.Uses()).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Refund removes one use from each counter. A missing counter stays missing.
func (p *Postgres) Refund(ctx context.Context, inboxKey, domainKey string) error {
	return p.RefundBuckets(ctx, []BucketLimit{{Key: inboxKey}, {Key: domainKey}})
}

// RefundBuckets gives back what ConsumeBuckets counted for the same buckets. No counter goes
// below 0. It locks the rows one by one in the order of the list, as ConsumeBuckets does, so the
// two cannot wait for each other.
func (p *Postgres) RefundBuckets(ctx context.Context, buckets []BucketLimit) error {
	if len(buckets) == 0 {
		return nil
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, b := range buckets {
		if _, err := tx.Exec(ctx, `
UPDATE quota_counter SET used = GREATEST(used - $2, 0) WHERE bucket = $1`, b.Key, b.Uses()); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SaveIdempotency stores the first result for a key. A repeat does not replace it.
func (p *Postgres) SaveIdempotency(ctx context.Context, kind, key, payload string) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO idempotency (kind, key, payload) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING`, kind, key, payload)
	return err
}

// Idempotency returns the stored payload. ok is false when the key is new.
func (p *Postgres) Idempotency(ctx context.Context, kind, key string) (string, bool, error) {
	var payload string
	err := p.pool.QueryRow(ctx, `SELECT payload FROM idempotency WHERE kind = $1 AND key = $2`, kind, key).Scan(&payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return payload, err == nil, err
}

const (
	// IdempotencyInProgress is a key reserved by a request that has not finished.
	IdempotencyInProgress = "in_progress"
	// IdempotencyDone is a key whose request finished. A row written by SaveIdempotency is done.
	IdempotencyDone = "done"
)

// IdempotencyClaim is the row a ReserveIdempotency call found instead of reserving the key.
type IdempotencyClaim struct {
	State       string
	RequestHash string
	Payload     string
	ReservedAt  time.Time
}

// ReserveIdempotency inserts the key as in progress, reserved at at, with the request hash.
// It also takes over an in-progress key with the same hash that was reserved before stale,
// unless NoteIdempotency gave that key a payload.
// reserved is true when this call holds the key. Otherwise found is the row already there.
// The insert is one statement, so two callers cannot both reserve the same key.
func (p *Postgres) ReserveIdempotency(ctx context.Context, kind, key, hash string, at, stale time.Time) (reserved bool, found IdempotencyClaim, err error) {
	for range 3 {
		var one int
		err = p.pool.QueryRow(ctx, `
INSERT INTO idempotency AS i (kind, key, payload, state, request_hash, reserved_at)
VALUES ($1, $2, '', 'in_progress', $3, $4)
ON CONFLICT (kind, key) DO UPDATE SET reserved_at = EXCLUDED.reserved_at, payload = ''
WHERE i.state = 'in_progress' AND i.payload = '' AND i.request_hash = EXCLUDED.request_hash AND i.reserved_at < $5
RETURNING 1`, kind, key, hash, at, stale).Scan(&one)
		if err == nil {
			return true, IdempotencyClaim{}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return false, IdempotencyClaim{}, err
		}
		err = p.pool.QueryRow(ctx, `SELECT state, request_hash, payload, reserved_at FROM idempotency WHERE kind = $1 AND key = $2`, kind, key).
			Scan(&found.State, &found.RequestHash, &found.Payload, &found.ReservedAt)
		if err == nil {
			return false, found, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return false, IdempotencyClaim{}, err
		}
		// The holder released the key between the two statements. Try to reserve it again.
	}
	return false, IdempotencyClaim{}, fmt.Errorf("idempotency key %s was reserved and released repeatedly", kind)
}

// CompleteIdempotency marks a key reserved at at as done with its payload.
// A key another caller has taken over since is left as it is.
func (p *Postgres) CompleteIdempotency(ctx context.Context, kind, key string, at time.Time, payload string) error {
	_, err := p.pool.Exec(ctx, `
UPDATE idempotency SET state = 'done', payload = $4
WHERE kind = $1 AND key = $2 AND state = 'in_progress' AND reserved_at = $3`, kind, key, at, payload)
	return err
}

// NoteIdempotency stores payload on a key reserved at at that is still in progress. A key in
// progress with a payload is not taken over by ReserveIdempotency, and a repeat finds the payload.
// held is false, and nothing is stored, when the key is not held by that reservation any more.
func (p *Postgres) NoteIdempotency(ctx context.Context, kind, key string, at time.Time, payload string) (held bool, err error) {
	tag, err := p.pool.Exec(ctx, `
UPDATE idempotency SET payload = $4
WHERE kind = $1 AND key = $2 AND state = 'in_progress' AND reserved_at = $3`, kind, key, at, payload)
	return tag.RowsAffected() > 0, err
}

// ReleaseIdempotency deletes a key reserved at at that is still in progress, so a retry can run.
// A key another caller has taken over since is left as it is.
func (p *Postgres) ReleaseIdempotency(ctx context.Context, kind, key string, at time.Time) error {
	_, err := p.pool.Exec(ctx, `
DELETE FROM idempotency WHERE kind = $1 AND key = $2 AND state = 'in_progress' AND reserved_at = $3`, kind, key, at)
	return err
}

// JobRow is one bulk-create job stored for another process to read.
// Agent is the agent that started the job. It is empty when an operator started it
// and on a row written before the column existed.
type JobRow struct {
	ID      string
	Status  string
	Total   int
	Created int
	Error   string
	// Reason is why a failed job failed, written for the caller that reads the job. Error is the
	// column an older inbaid writes, with a text that is only for the log.
	Reason  string
	Inboxes []byte
	Agent   string
}

// SaveJob inserts a job. The inboxes value is JSON. Agent is stored once and UpdateJob does not change it.
func (p *Postgres) SaveJob(ctx context.Context, row JobRow) error {
	if row.Inboxes == nil {
		row.Inboxes = []byte("[]")
	}
	_, err := p.pool.Exec(ctx, `
INSERT INTO bulk_job (id, status, total, created, error, reason, inboxes, agent)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, row.ID, row.Status, row.Total, row.Created, row.Error, row.Reason, row.Inboxes, row.Agent)
	return err
}

// QueueBulkJob stores a new bulk job and its job_queue entry together. When row names an agent
// that already has limit jobs waiting or running, ok is false and nothing is stored.
// The count is the open queue entries, so it holds for every inbaid on the database.
func (p *Postgres) QueueBulkJob(ctx context.Context, row JobRow, payload []byte, runAt time.Time, limit int) (ok bool, err error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if row.Agent != "" {
		// Two requests at the same moment must not both see room for one more.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('bulk_job'), hashtext($1))`, row.Agent); err != nil {
			return false, err
		}
		var open int
		if err := tx.QueryRow(ctx, `
SELECT count(*) FROM job_queue
JOIN bulk_job ON bulk_job.id = job_queue.unique_key
WHERE job_queue.kind = 'bulk.generate' AND job_queue.done_at IS NULL AND job_queue.failed_at IS NULL
  AND bulk_job.agent = $1`, row.Agent).Scan(&open); err != nil {
			return false, err
		}
		if open >= limit {
			return false, nil
		}
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO bulk_job (id, status, total, agent) VALUES ($1, $2, $3, $4)`, row.ID, row.Status, row.Total, row.Agent); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO job_queue (kind, unique_key, payload, next_at) VALUES ('bulk.generate', $1, $2, $3)`, row.ID, payload, runAt); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// UpdateJob replaces the status of a job that was already saved and is still running.
// A job that is done or failed keeps its result.
func (p *Postgres) UpdateJob(ctx context.Context, row JobRow) error {
	if row.Inboxes == nil {
		row.Inboxes = []byte("[]")
	}
	_, err := p.pool.Exec(ctx, `
UPDATE bulk_job SET status = $2, created = $3, error = $4, reason = $5, inboxes = $6 WHERE id = $1 AND status = 'running'`,
		row.ID, row.Status, row.Created, row.Error, row.Reason, row.Inboxes)
	return err
}

// Job reads one job. ok is false when the id is unknown.
func (p *Postgres) Job(ctx context.Context, id string) (JobRow, bool, error) {
	var row JobRow
	err := p.pool.QueryRow(ctx, `
SELECT id, status, total, created, error, reason, inboxes, agent FROM bulk_job WHERE id = $1`, id).
		Scan(&row.ID, &row.Status, &row.Total, &row.Created, &row.Error, &row.Reason, &row.Inboxes, &row.Agent)
	if errors.Is(err, pgx.ErrNoRows) {
		return JobRow{}, false, nil
	}
	return row, err == nil, err
}

// SaveClient stores a hashed client secret. The plaintext secret is not stored.
func (p *Postgres) SaveClient(ctx context.Context, id, agent string, hash []byte, operator bool) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO agent_credential (id, agent, secret_hash, operator) VALUES ($1, $2, $3, $4)`, id, agent, hash, operator)
	return err
}

// Client returns one credential. ok is false when the id is unknown.
func (p *Postgres) Client(ctx context.Context, id string) (agent string, hash []byte, operator bool, ok bool, err error) {
	err = p.pool.QueryRow(ctx, `
SELECT agent, secret_hash, operator FROM agent_credential WHERE id = $1`, id).Scan(&agent, &hash, &operator)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, false, false, nil
	}
	return agent, hash, operator, err == nil, err
}

// DeleteClient removes one credential and returns the agent it named. ok is false when the id
// is unknown. The agent's other credentials, keys, grants, and suspension are not touched.
func (p *Postgres) DeleteClient(ctx context.Context, id string) (agent string, ok bool, err error) {
	err = p.pool.QueryRow(ctx, `DELETE FROM agent_credential WHERE id = $1 RETURNING agent`, id).Scan(&agent)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return agent, err == nil, err
}

// AgentExists reports whether a stored client credential, agent key, registration, or sign-in
// connection names the agent. A revoked key or connection still counts, so an agent whose
// keys and connections are all revoked can be resumed.
func (p *Postgres) AgentExists(ctx context.Context, agent string) (bool, error) {
	return agentExists(ctx, p.pool, agent)
}

// rowQuerier is a pool or a transaction.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// agentExists is AgentExists on q, so a transaction can ask it under the locks it holds.
func agentExists(ctx context.Context, q rowQuerier, agent string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `
SELECT EXISTS(SELECT 1 FROM agent_credential WHERE agent = $1)
    OR EXISTS(SELECT 1 FROM agent_key WHERE agent = $1)
    OR EXISTS(SELECT 1 FROM registered_agent WHERE agent = $1)
    OR EXISTS(SELECT 1 FROM oauth_connection WHERE agent = $1)`, agent).Scan(&ok)
	return ok, err
}

// SuspendAgent records that the agent may no longer exchange a secret or use a token.
func (p *Postgres) SuspendAgent(ctx context.Context, agent string) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO agent_suspension (agent) VALUES ($1) ON CONFLICT DO NOTHING`, agent)
	return err
}

// ResumeAgent removes the suspension SuspendAgent recorded. An agent that is not suspended is unchanged.
func (p *Postgres) ResumeAgent(ctx context.Context, agent string) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM agent_suspension WHERE agent = $1`, agent)
	return err
}

// AppendAudit records one operator action. The row does not store secrets.
func (p *Postgres) AppendAudit(ctx context.Context, actor, action, target string) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO audit_event (actor, action, target) VALUES ($1, $2, $3)`, actor, action, target)
	return err
}

// AuditSince returns actions with an id greater than after, in order.
// limit is the page size. The caller asks for one extra row when it needs to know that another page remains.
func (p *Postgres) AuditSince(ctx context.Context, after int64, limit int) ([]AuditRow, error) {
	rows, err := p.pool.Query(ctx, `
SELECT id, at, actor, action, target FROM audit_event WHERE id > $1 ORDER BY id LIMIT $2`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditRow
	for rows.Next() {
		var row AuditRow
		if err := rows.Scan(&row.ID, &row.At, &row.Actor, &row.Action, &row.Target); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// AgentSuspended reports whether SuspendAgent has been recorded.
func (p *Postgres) AgentSuspended(ctx context.Context, agent string) (bool, error) {
	var ok bool
	err := p.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agent_suspension WHERE agent = $1)`, agent).Scan(&ok)
	return ok, err
}

// SaveRetention stores how many days a scope keeps mail. Zero disables deletion.
func (p *Postgres) SaveRetention(ctx context.Context, scope string, days int) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO retention_policy (scope, days) VALUES ($1, $2)
ON CONFLICT (scope) DO UPDATE SET days = EXCLUDED.days`, scope, days)
	return err
}

// Retention returns the stored days. ok is false when the scope has no row.
func (p *Postgres) Retention(ctx context.Context, scope string) (int, bool, error) {
	var days int
	err := p.pool.QueryRow(ctx, `SELECT days FROM retention_policy WHERE scope = $1`, scope).Scan(&days)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return days, err == nil, err
}

// ListRetention returns every stored retention row.
func (p *Postgres) ListRetention(ctx context.Context) ([]RetentionRow, error) {
	rows, err := p.pool.Query(ctx, `SELECT scope, days FROM retention_policy ORDER BY scope`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RetentionRow
	for rows.Next() {
		var row RetentionRow
		if err := rows.Scan(&row.Scope, &row.Days); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// SaveRetentionPosition stores the inbox after which the next deletion of old mail begins. A
// backup does not have it: without it, the next run begins with the first inbox.
func (p *Postgres) SaveRetentionPosition(ctx context.Context, inbox string) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO retention_position (id, inbox) VALUES (1, $1)
ON CONFLICT (id) DO UPDATE SET inbox = EXCLUDED.inbox`, inbox)
	return err
}

// RetentionPosition returns the inbox after which the next deletion of old mail begins, or an
// empty string when none is stored.
func (p *Postgres) RetentionPosition(ctx context.Context) (string, error) {
	var inbox string
	err := p.pool.QueryRow(ctx, `SELECT inbox FROM retention_position WHERE id = 1`).Scan(&inbox)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return inbox, err
}

// AddDomain puts a mail domain on the list as operator-only. A domain already on the list
// is left as it is, so its open flag stays.
func (p *Postgres) AddDomain(ctx context.Context, name string) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO mail_domain (name) VALUES ($1) ON CONFLICT (name) DO NOTHING`, name)
	return err
}

// SaveDomain puts a mail domain on the list, or updates it, with open as given.
func (p *Postgres) SaveDomain(ctx context.Context, name string, open bool) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO mail_domain (name, open) VALUES ($1, $2)
ON CONFLICT (name) DO UPDATE SET open = EXCLUDED.open`, name, open)
	return err
}

// Domain returns whether a mail domain is open to agents. ok is false when it is not on the list.
func (p *Postgres) Domain(ctx context.Context, name string) (open, ok bool, err error) {
	err = p.pool.QueryRow(ctx, `SELECT open FROM mail_domain WHERE name = $1`, name).Scan(&open)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, nil
	}
	return open, err == nil, err
}

// ListDomains returns every mail domain on the list, by name.
func (p *Postgres) ListDomains(ctx context.Context) ([]DomainRow, error) {
	rows, err := p.pool.Query(ctx, `SELECT name, open, created_at FROM mail_domain ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DomainRow
	for rows.Next() {
		var row DomainRow
		if err := rows.Scan(&row.Name, &row.Open, &row.Created); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
