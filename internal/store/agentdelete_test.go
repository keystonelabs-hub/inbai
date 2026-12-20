// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"
)

func deleteOf(agent string) AgentDelete {
	return AgentDelete{Agent: agent, Owner: "owner", KeyPrefix: agent + "\n"}
}

// seedAgent writes one row of every kind that names agent: a registration with a sign-in
// connection, its used code and refresh token, a client credential, a key, a reconnect code,
// a grant, a webhook, a bulk job, an idempotency key, an audit row, and a suspension.
func seedAgent(t *testing.T, db *Postgres, agent string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	code := signedIn(t, db, agent, "conn-"+agent, at)
	if _, _, _, err := db.RedeemCode(ctx, code, refreshAt("refresh-"+agent, at), always(GrantIssue)); err != nil {
		t.Fatal(err)
	}
	for _, write := range []func() error{
		func() error { return db.SaveClient(ctx, "client-"+agent, agent, []byte("h"), false) },
		func() error {
			return db.SaveAgentKey(ctx, AgentKey{ID: "key-" + agent, Agent: agent, Created: at}, keyHash("key-"+agent), 10)
		},
		func() error {
			return db.IssueReconnectCode(ctx, agent, keyHash("reconnect-"+agent), at.Add(time.Hour), "operator", "agent.reconnect.issue")
		},
		func() error { return db.SaveGrant(ctx, agent, "inbox-shared", "read") },
		func() error {
			return db.Subscribe(ctx, Subscription{ID: "sub-" + agent, Agent: agent, Inbox: "inbox-shared", URL: "https://example.com/" + agent, Secret: "s"}, 0)
		},
		func() error {
			return db.SaveJob(ctx, JobRow{ID: "job-" + agent, Status: "running", Total: 1, Agent: agent})
		},
		func() error { return db.SaveIdempotency(ctx, "send", agent+"\nrequest-1", "{}") },
		func() error { return db.AppendAudit(ctx, "operator", "grant", agent) },
		func() error { return db.SuspendAgent(ctx, agent) },
	} {
		if err := write(); err != nil {
			t.Fatal(err)
		}
	}
}

// agentRows counts the rows of each kind that belong to agent.
func agentRows(t *testing.T, db *Postgres, agent string) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for name, sql := range map[string]string{
		"agent_credential":     `SELECT count(*) FROM agent_credential WHERE agent = $1`,
		"agent_key":            `SELECT count(*) FROM agent_key WHERE agent = $1`,
		"registered_agent":     `SELECT count(*) FROM registered_agent WHERE agent = $1`,
		"oauth_connection":     `SELECT count(*) FROM oauth_connection WHERE agent = $1`,
		"oauth_code":           `SELECT count(*) FROM oauth_code WHERE agent = $1`,
		"oauth_refresh":        `SELECT count(*) FROM oauth_refresh WHERE connection_id = 'conn-' || $1`,
		"reconnect_code":       `SELECT count(*) FROM reconnect_code WHERE agent = $1`,
		"access_grant":         `SELECT count(*) FROM access_grant WHERE agent = $1`,
		"webhook_subscription": `SELECT count(*) FROM webhook_subscription WHERE agent = $1`,
		"webhook_delivery":     `SELECT count(*) FROM webhook_delivery WHERE subscription_id = 'sub-' || $1`,
		"bulk_job":             `SELECT count(*) FROM bulk_job WHERE agent = $1`,
		"idempotency":          `SELECT count(*) FROM idempotency WHERE starts_with(key, $1 || E'\n')`,
		"agent_suspension":     `SELECT count(*) FROM agent_suspension WHERE agent = $1`,
	} {
		var n int
		if err := db.pool.QueryRow(context.Background(), sql, agent).Scan(&n); err != nil {
			t.Fatal(err)
		}
		counts[name] = n
	}
	return counts
}

func auditRows(t *testing.T, db *Postgres, target string) int {
	t.Helper()
	var n int
	if err := db.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_event WHERE target = $1`, target).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPostgresDeleteAgentRemovesEveryRowOfTheAgent(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	seedAgent(t, db, "ada", at)
	seedAgent(t, db, "bob", at)
	if err := db.Subscribe(ctx, Subscription{ID: "sub-operator", Inbox: "inbox-shared", URL: "https://example.com/op", Secret: "s", Operator: true}, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.Put(ctx, "inbox-shared", "shared@example.com", "s1", []Record{{MessageID: "m1", Kind: "received"}}); err != nil {
		t.Fatal(err)
	}
	for agent, rows := range map[string]map[string]int{"ada": agentRows(t, db, "ada"), "bob": agentRows(t, db, "bob")} {
		for name, n := range rows {
			if n == 0 {
				t.Fatalf("seed wrote no %s row for %s", name, agent)
			}
		}
	}
	bobBefore := agentRows(t, db, "bob")
	audit := auditRows(t, db, "ada")

	owned, found, err := db.DeleteAgent(ctx, deleteOf("ada"))
	if err != nil || !found || len(owned) != 0 {
		t.Fatalf("delete owned %v found %v err %v", owned, found, err)
	}
	for name, n := range agentRows(t, db, "ada") {
		if n != 0 {
			t.Errorf("%d %s rows of the deleted agent are left", n, name)
		}
	}
	if got := agentRows(t, db, "bob"); !maps.Equal(got, bobBefore) {
		t.Errorf("the other agent's rows changed: %v, was %v", got, bobBefore)
	}
	var operatorRows int
	if err := db.pool.QueryRow(ctx, `
SELECT (SELECT count(*) FROM webhook_subscription WHERE id = 'sub-operator')
     + (SELECT count(*) FROM webhook_delivery WHERE subscription_id = 'sub-operator')`).Scan(&operatorRows); err != nil {
		t.Fatal(err)
	}
	if operatorRows != 2 {
		t.Errorf("the operator's webhook and its delivery: %d rows, want 2", operatorRows)
	}
	if got := auditRows(t, db, "ada"); got != audit {
		t.Errorf("audit rows for the agent %d, was %d", got, audit)
	}

	// Nothing that was issued to the agent works any more.
	if exists, err := db.AgentExists(ctx, "ada"); err != nil || exists {
		t.Errorf("agent exists %v err %v", exists, err)
	}
	if _, ok, err := db.AgentKeyByHash(ctx, keyHash("key-ada")); err != nil || ok {
		t.Errorf("key found %v err %v", ok, err)
	}
	if _, _, _, ok, err := db.Client(ctx, "client-ada"); err != nil || ok {
		t.Errorf("client found %v err %v", ok, err)
	}
	if _, _, found, err := db.RedeemCode(ctx, keyHash("auth conn-ada"), refreshAt("again-1", at), always(GrantIssue)); err != nil || found {
		t.Errorf("authorization code found %v err %v", found, err)
	}
	if _, _, found, err := db.RotateRefresh(ctx, keyHash("refresh-ada"), refreshAt("again-2", at), rotateAlways(GrantIssue)); err != nil || found {
		t.Errorf("refresh token found %v err %v", found, err)
	}
	use := reconnectKey("again-3", at)
	use.Hash = keyHash("reconnect-ada")
	if _, err := db.UseReconnectCode(ctx, use); !errors.Is(err, ErrReconnectRefused) {
		t.Errorf("reconnect code: %v", err)
	}

	if owned, found, err := db.DeleteAgent(ctx, deleteOf("ada")); err != nil || found || owned != nil {
		t.Fatalf("second delete owned %v found %v err %v", owned, found, err)
	}
}

func TestPostgresDeleteAgentRefusesAnOwner(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	for _, grant := range [][2]string{{"inbox-b", "owner"}, {"inbox-a", "owner"}, {"inbox-c", "read"}} {
		if err := db.SaveGrant(ctx, "ada", grant[0], grant[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveClient(ctx, "client-ada", "ada", []byte("h"), false); err != nil {
		t.Fatal(err)
	}
	owned, found, err := db.DeleteAgent(ctx, deleteOf("ada"))
	if err != nil || !found || !slices.Equal(owned, []string{"inbox-a", "inbox-b"}) {
		t.Fatalf("owned %v found %v err %v", owned, found, err)
	}
	rows := agentRows(t, db, "ada")
	if rows["access_grant"] != 3 || rows["agent_credential"] != 1 {
		t.Fatalf("a refused delete removed rows: %v", rows)
	}
}

func TestPostgresDeleteAgentFindsAnAgentByAnyRow(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	if err := db.SaveGrant(ctx, "gina", "inbox-a", "read"); err != nil {
		t.Fatal(err)
	}
	if err := db.SuspendAgent(ctx, "sam"); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"gina", "sam"} {
		if _, found, err := db.DeleteAgent(ctx, deleteOf(agent)); err != nil || !found {
			t.Fatalf("%s found %v err %v", agent, found, err)
		}
		for name, n := range agentRows(t, db, agent) {
			if n != 0 {
				t.Fatalf("%s: %d %s rows left", agent, n, name)
			}
		}
	}
	if _, found, err := db.DeleteAgent(ctx, deleteOf("nobody")); err != nil || found {
		t.Fatalf("unknown agent found %v err %v", found, err)
	}
	if _, _, err := db.DeleteAgent(ctx, AgentDelete{Agent: "gina", Owner: "owner"}); err == nil {
		t.Fatal("a delete without a key prefix ran")
	}
}

func TestPostgresDeleteAgentFreesItsPlaceUnderTheLimit(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	if err := db.RotateConnectCode(ctx, keyHash("code"), at); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAgentLimit(ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	reg := func(agent string) error {
		return db.RegisterAgent(ctx, Registration{Agent: agent, InboxLimit: 1, CodeHash: keyHash("code"), GrantInbox: "*", GrantPermission: "inbox:create", At: at})
	}
	if err := reg("agent-a"); err != nil {
		t.Fatal(err)
	}
	if err := reg("agent-b"); !errors.Is(err, ErrAgentLimit) {
		t.Fatalf("at the limit: %v", err)
	}
	if _, found, err := db.DeleteAgent(ctx, deleteOf("agent-a")); err != nil || !found {
		t.Fatalf("delete found %v err %v", found, err)
	}
	if err := reg("agent-b"); err != nil {
		t.Fatalf("the deleted agent still counts: %v", err)
	}
}

// waitForBlockedQuery waits until a statement on this database waits for a lock. Other
// databases on the same server do not count.
func waitForBlockedQuery(t *testing.T, db *Postgres) {
	t.Helper()
	for range 500 {
		var waiting bool
		if err := db.pool.QueryRow(context.Background(), `
SELECT EXISTS(SELECT 1 FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid
               WHERE NOT l.granted AND a.datname = current_database())`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no statement waited for a lock")
}

type deleteResult struct {
	found bool
	err   error
}

// TestPostgresDeleteAgentWaitsForAReconnectInFlight holds a reconnect code the way
// UseReconnectCode does, and writes its key while the delete waits. The key is deleted too.
func TestPostgresDeleteAgentWaitsForAReconnectInFlight(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	at := time.Now().UTC()
	if err := db.SaveAgentKey(ctx, AgentKey{ID: "k0", Agent: "ada", Created: at}, keyHash("k0"), 10); err != nil {
		t.Fatal(err)
	}
	if err := db.IssueReconnectCode(ctx, "ada", keyHash("code"), at.Add(time.Hour), "operator", "agent.reconnect.issue"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE reconnect_code SET used_at = $2 WHERE code_hash = $1`, keyHash("code"), at); err != nil {
		t.Fatal(err)
	}
	done := make(chan deleteResult, 1)
	go func() {
		_, found, err := db.DeleteAgent(ctx, deleteOf("ada"))
		done <- deleteResult{found, err}
	}()
	waitForBlockedQuery(t, db)
	if err := saveAgentKey(ctx, tx, AgentKey{ID: "k1", Agent: "ada", Created: at}, keyHash("k1"), 10); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if res := <-done; res.err != nil || !res.found {
		t.Fatalf("delete found %v err %v", res.found, res.err)
	}
	if rows := agentRows(t, db, "ada"); rows["agent_key"] != 0 || rows["reconnect_code"] != 0 {
		t.Fatalf("rows left after the delete: %v", rows)
	}
}

// TestPostgresDeleteAgentWaitsForARefreshInFlight holds a connection the way RotateRefresh
// does, and writes its next refresh token while the delete waits. The token is deleted too.
func TestPostgresDeleteAgentWaitsForARefreshInFlight(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	at := time.Now().UTC()
	signedIn(t, db, "ada", "conn-ada", at)
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, _, err := lockConnection(ctx, tx, "conn-ada"); err != nil {
		t.Fatal(err)
	}
	done := make(chan deleteResult, 1)
	go func() {
		_, found, err := db.DeleteAgent(ctx, deleteOf("ada"))
		done <- deleteResult{found, err}
	}()
	waitForBlockedQuery(t, db)
	if _, err := tx.Exec(ctx, `INSERT INTO oauth_refresh (token_hash, connection_id, issued_at, expires_at) VALUES ($1, 'conn-ada', $2, $3)`,
		keyHash("late"), at, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if res := <-done; res.err != nil || !res.found {
		t.Fatalf("delete found %v err %v", res.found, res.err)
	}
	if rows := agentRows(t, db, "ada"); rows["oauth_refresh"] != 0 || rows["oauth_connection"] != 0 {
		t.Fatalf("rows left after the delete: %v", rows)
	}
}
