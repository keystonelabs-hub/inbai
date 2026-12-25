// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// openTestSchema returns a connection to the test database and an address whose tables live in a
// PostgreSQL schema of the test's own, which is empty.
func openTestSchema(t *testing.T) (*pgx.Conn, string) {
	t.Helper()
	dsn := os.Getenv("INBAI_TEST_DATABASE")
	if dsn == "" {
		t.Skip("INBAI_TEST_DATABASE is not set")
	}
	ctx := context.Background()
	lockTestDB(t, dsn)
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), `DROP SCHEMA IF EXISTS open_test CASCADE`)
		_ = conn.Close(context.Background())
	})
	emptyOpenSchema(t, conn)
	// The tests need no table after a crash, and a start that does not wait for the disk is faster.
	return conn, withParam(withParam(dsn, "search_path", "open_test"), "synchronous_commit", "off")
}

func emptyOpenSchema(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	if _, err := conn.Exec(context.Background(), `DROP SCHEMA IF EXISTS open_test CASCADE; CREATE SCHEMA open_test`); err != nil {
		t.Fatal(err)
	}
}

// openAtOnce calls Open n times at the same moment. Every call must work and find its tables.
func openAtOnce(t *testing.T, dsn string, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			db, err := Open(ctx, dsn)
			if err != nil {
				errs[i] = err
				return
			}
			defer db.Close()
			// The columns are the ones that olderTables takes away.
			_, errs[i] = db.pool.Exec(ctx, `SELECT agent_unlimited, operator, at, started_at, inbox_cursor.workspace_id
FROM connect_code, webhook_subscription, mail_event, bulk_job, inbox_cursor, retention_position`)
		})
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("open %d of %d: %v", i+1, n, err)
		}
	}
}

// olderTables takes away what an older database lacks, and puts back an index it still has.
const olderTables = `SET search_path = open_test;
DROP TABLE retention_position, sender_allowlist;
ALTER TABLE connect_code DROP COLUMN agent_unlimited;
ALTER TABLE webhook_subscription DROP COLUMN operator;
ALTER TABLE mail_event DROP COLUMN at;
ALTER TABLE bulk_job DROP COLUMN started_at;
ALTER TABLE inbox_cursor DROP COLUMN workspace_id;
DROP INDEX idempotency_reserved, webhook_delivery_event, webhook_delivery_next;
CREATE INDEX webhook_delivery_pending ON webhook_delivery (subscription_id, id);
RESET search_path`

func TestOpenManyAtOnce(t *testing.T) {
	conn, dsn := openTestSchema(t)
	for _, n := range []int{2, 4, 8, 8} {
		emptyOpenSchema(t, conn)
		openAtOnce(t, dsn, n)
		openAtOnce(t, dsn, n)
		if _, err := conn.Exec(context.Background(), olderTables); err != nil {
			t.Fatal(err)
		}
		openAtOnce(t, dsn, n)
	}
}

func TestOpenWithOneConnection(t *testing.T) {
	_, dsn := openTestSchema(t)
	openAtOnce(t, withParam(dsn, "pool_max_conns", "1"), 4)
}

// countDB counts the tries of a step. With err set it answers every try with it.
type countDB struct {
	stepDB
	err   error
	tries int
	after func()
}

func (c *countDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	c.tries++
	if c.after != nil {
		defer c.after()
	}
	if c.err != nil {
		return pgconn.CommandTag{}, c.err
	}
	return c.stepDB.Exec(ctx, sql, args...)
}

func TestOpenReturnsARealErrorAtOnce(t *testing.T) {
	conn, dsn := openTestSchema(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// A view with the name of a table and without its columns stops the first step.
	if _, err := conn.Exec(ctx, `CREATE VIEW open_test.job_queue AS SELECT 1 AS id`); err != nil {
		t.Fatal(err)
	}
	const undefinedColumn = "42703"
	var pgErr *pgconn.PgError
	db, err := Open(ctx, dsn)
	if err == nil {
		db.Close()
	}
	if !errors.As(err, &pgErr) || pgErr.Code != undefinedColumn {
		t.Fatalf("open with a view in place of a table: %v", err)
	}
	if _, err := conn.Exec(ctx, `SET search_path = open_test`); err != nil {
		t.Fatal(err)
	}
	count := &countDB{stepDB: conn}
	if err := runStep(ctx, count, schema); !errors.As(err, &pgErr) || pgErr.Code != undefinedColumn || count.tries != 1 {
		t.Fatalf("%d tries, error %v", count.tries, err)
	}
}

func TestRunStepRepeatsOnlyAClash(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		tries int
	}{
		{"a row of the catalog", &pgconn.PgError{Code: "23505", SchemaName: "pg_catalog"}, stepTries},
		{"a table", &pgconn.PgError{Code: "42P07"}, stepTries},
		{"a type", &pgconn.PgError{Code: "42710"}, stepTries},
		{"a row of our own", &pgconn.PgError{Code: "23505", SchemaName: "public"}, 1},
		{"no right to create", &pgconn.PgError{Code: "42501"}, 1},
		{"no connection", errors.New("connection refused"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			count := &countDB{err: tc.err}
			if err := runStep(context.Background(), count, schema); !errors.Is(err, tc.err) || count.tries != tc.tries {
				t.Fatalf("%d tries, want %d, error %v", count.tries, tc.tries, err)
			}
		})
	}
}

func TestRunStepStopsWithTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clash := &pgconn.PgError{Code: "42P07"}
	count := &countDB{err: clash, after: cancel}
	err := runStep(ctx, count, schema)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, clash) || count.tries != 1 {
		t.Fatalf("%d tries, error %v", count.tries, err)
	}
}
