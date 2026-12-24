// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// agentWrite is one write that names an agent and can ask for that agent to still exist.
// table is where the write leaves its row.
type agentWrite struct {
	name  string
	table string
	write func(ctx context.Context, db *Postgres, agent string, mustExist bool) error
}

var agentWrites = []agentWrite{
	{"create", "access_grant", func(ctx context.Context, db *Postgres, agent string, mustExist bool) error {
		_, err := db.CreateOwned(ctx, Ownership{
			Agent: agent, Inbox: "inbox-" + agent, Owner: "owner", Perms: []string{"owner", "read"},
			Limit: 5, MustExist: mustExist,
		})
		return err
	}},
	{"share", "access_grant", func(ctx context.Context, db *Postgres, agent string, mustExist bool) error {
		_, err := db.ShareGrant(ctx, "", "owner", agent, "inbox-shared", "read", mustExist)
		return err
	}},
	{"grant", "access_grant", func(ctx context.Context, db *Postgres, agent string, mustExist bool) error {
		if !mustExist {
			return db.SaveGrant(ctx, agent, "*", "inbox:create")
		}
		return db.SaveKnownGrant(ctx, agent, "*", "inbox:create")
	}},
	{"webhook", "webhook_subscription", func(ctx context.Context, db *Postgres, agent string, mustExist bool) error {
		return db.Subscribe(ctx, Subscription{
			ID: "sub-" + agent, Agent: agent, Inbox: "inbox-a", URL: "http://127.0.0.1:9/", Secret: "s",
			MustExist: mustExist,
		}, 10)
	}},
}

func saveTestClient(t *testing.T, db *Postgres, agent string) {
	t.Helper()
	if err := db.SaveClient(context.Background(), "client-"+agent, agent, keyHash(agent), false); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresWritesThatNeedTheAgentWriteNothingWithoutIt(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	for _, w := range agentWrites {
		gone := "gone-" + w.name
		if err := w.write(ctx, db, gone, true); !errors.Is(err, ErrAgentGone) {
			t.Fatalf("%s for an agent that does not exist: %v", w.name, err)
		}
		if rows := agentRows(t, db, gone); rows[w.table] != 0 {
			t.Fatalf("%s wrote %d rows to %s for an agent that does not exist", w.name, rows[w.table], w.table)
		}
		// Without the ask the write is as it was, for callers that check the agent elsewhere.
		if err := w.write(ctx, db, gone, false); err != nil {
			t.Fatalf("%s without the check: %v", w.name, err)
		}
		if rows := agentRows(t, db, gone); rows[w.table] == 0 {
			t.Fatalf("%s without the check wrote nothing", w.name)
		}
		known := "known-" + w.name
		saveTestClient(t, db, known)
		if err := w.write(ctx, db, known, true); err != nil {
			t.Fatalf("%s for an agent that exists: %v", w.name, err)
		}
		if rows := agentRows(t, db, known); rows[w.table] == 0 {
			t.Fatalf("%s for an agent that exists wrote nothing", w.name)
		}
	}
}

// waitForWaiters waits until n statements on this database wait for a lock.
func waitForWaiters(t *testing.T, db *Postgres, n int) {
	t.Helper()
	for range 500 {
		var waiting int
		if err := db.pool.QueryRow(context.Background(), `
SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid
 WHERE NOT l.granted AND a.datname = current_database()`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("fewer than %d statements waited for a lock", n)
}

// A write that starts while a delete of its agent waits for the agent's lock takes its turn
// after the delete, and finds the agent gone.
func TestPostgresWritesThatNeedTheAgentWaitForItsDelete(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	for _, w := range agentWrites {
		t.Run(w.name, func(t *testing.T) {
			agent := "late-" + w.name
			saveTestClient(t, db, agent)
			tx, err := db.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			// Rolling back on a failure lets the waiting statements finish.
			defer func() { _ = tx.Rollback(ctx) }()
			if err := lockOwner(ctx, tx, agent); err != nil {
				t.Fatal(err)
			}
			deleted := make(chan deleteResult, 1)
			go func() {
				_, found, err := db.DeleteAgent(ctx, deleteOf(agent))
				deleted <- deleteResult{found, err}
			}()
			waitForWaiters(t, db, 1)
			wrote := make(chan error, 1)
			go func() { wrote <- w.write(ctx, db, agent, true) }()
			waitForWaiters(t, db, 2)
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if res := <-deleted; res.err != nil || !res.found {
				t.Fatalf("delete found %v err %v", res.found, res.err)
			}
			if err := <-wrote; !errors.Is(err, ErrAgentGone) {
				t.Fatalf("after the delete: %v", err)
			}
			for table, n := range agentRows(t, db, agent) {
				if n != 0 {
					t.Fatalf("%d rows left in %s after the delete", n, table)
				}
			}
		})
	}
}
