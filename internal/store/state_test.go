// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"math"
	"os"
	"reflect"
	"testing"
)

func TestPostgresKeepsGrantsQuotaAndCredentials(t *testing.T) {
	dsn := os.Getenv("INBAI_TEST_DATABASE")
	if dsn == "" {
		t.Skip("INBAI_TEST_DATABASE is not set")
	}
	ctx := context.Background()
	lockTestDB(t, dsn)
	first, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err := reset(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := first.SaveGrant(ctx, "ada", "inbox-a", "read"); err != nil {
		t.Fatal(err)
	}
	ok, err := first.Consume(ctx, "inbox", "domain", 1, 1)
	if err != nil || !ok {
		t.Fatalf("consume ok %v err %v", ok, err)
	}
	ok, err = first.Consume(ctx, "inbox", "domain", 1, 1)
	if err != nil || ok {
		t.Fatalf("second consume ok %v err %v", ok, err)
	}
	if err := first.SaveIdempotency(ctx, "sent", "k", ""); err != nil {
		t.Fatal(err)
	}
	if err := first.SaveJob(ctx, JobRow{ID: "job", Status: "running", Total: 2}); err != nil {
		t.Fatal(err)
	}
	if err := first.SaveClient(ctx, "client", "ada", []byte("hash"), false); err != nil {
		t.Fatal(err)
	}

	second, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	granted, err := second.HasGrant(ctx, "ada", "inbox-a", "read")
	if err != nil || !granted {
		t.Fatalf("grant %v err %v", granted, err)
	}
	payload, found, err := second.Idempotency(ctx, "sent", "k")
	if err != nil || !found || payload != "" {
		t.Fatalf("idempotency %q found %v err %v", payload, found, err)
	}
	job, found, err := second.Job(ctx, "job")
	if err != nil || !found || job.Status != "running" || job.Total != 2 {
		t.Fatalf("job %+v found %v err %v", job, found, err)
	}
	agent, hash, operator, found, err := second.Client(ctx, "client")
	if err != nil || !found || agent != "ada" || string(hash) != "hash" || operator {
		t.Fatalf("client %s %q op %v found %v err %v", agent, hash, operator, found, err)
	}
	exists, err := second.AgentExists(ctx, "ada")
	if err != nil || !exists {
		t.Fatalf("ada exists %v err %v", exists, err)
	}
	exists, err = second.AgentExists(ctx, "bob")
	if err != nil || exists {
		t.Fatalf("bob exists %v err %v", exists, err)
	}
	if err := second.SuspendAgent(ctx, "ada"); err != nil {
		t.Fatal(err)
	}
	stopped, err := second.AgentSuspended(ctx, "ada")
	if err != nil || !stopped {
		t.Fatalf("suspended %v err %v", stopped, err)
	}
	if err := first.ResumeAgent(ctx, "ada"); err != nil {
		t.Fatal(err)
	}
	stopped, err = second.AgentSuspended(ctx, "ada")
	if err != nil || stopped {
		t.Fatalf("suspended after resume %v err %v", stopped, err)
	}
	if err := first.ResumeAgent(ctx, "ada"); err != nil {
		t.Fatalf("resume when not suspended %v", err)
	}
}

func TestJobKeepsTheAgentThatStartedIt(t *testing.T) {
	dsn := os.Getenv("INBAI_TEST_DATABASE")
	if dsn == "" {
		t.Skip("INBAI_TEST_DATABASE is not set")
	}
	ctx := context.Background()
	lockTestDB(t, dsn)
	db, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := reset(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveJob(ctx, JobRow{ID: "agent-job", Status: "running", Total: 2, Agent: "ada"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveJob(ctx, JobRow{ID: "operator-job", Status: "running", Total: 2}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateJob(ctx, JobRow{ID: "agent-job", Status: "done", Total: 2, Created: 2, Inboxes: []byte(`[]`)}); err != nil {
		t.Fatal(err)
	}
	job, found, err := db.Job(ctx, "agent-job")
	if err != nil || !found || job.Agent != "ada" || job.Status != "done" {
		t.Fatalf("agent job %+v found %v err %v", job, found, err)
	}
	job, found, err = db.Job(ctx, "operator-job")
	if err != nil || !found || job.Agent != "" {
		t.Fatalf("operator job %+v found %v err %v", job, found, err)
	}
}

func TestOlderJobTableGainsItsNewColumns(t *testing.T) {
	dsn := os.Getenv("INBAI_TEST_DATABASE")
	if dsn == "" {
		t.Skip("INBAI_TEST_DATABASE is not set")
	}
	ctx := context.Background()
	lockTestDB(t, dsn)
	opened, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := reset(ctx, opened); err != nil {
		opened.Close()
		t.Fatal(err)
	}
	// Recreate the table as an older release left it, with a job already in it.
	if _, err := opened.pool.Exec(ctx, `ALTER TABLE bulk_job DROP COLUMN agent, DROP COLUMN reason`); err != nil {
		opened.Close()
		t.Fatal(err)
	}
	if _, err := opened.pool.Exec(ctx, `INSERT INTO bulk_job (id, status, total, error) VALUES ('old-job', 'failed', 1, 'log text')`); err != nil {
		opened.Close()
		t.Fatal(err)
	}
	opened.Close()

	db, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	job, found, err := db.Job(ctx, "old-job")
	if err != nil || !found || job.Status != "failed" || job.Agent != "" || job.Error != "log text" || job.Reason != "" {
		t.Fatalf("old job %+v found %v err %v", job, found, err)
	}
	if err := db.SaveJob(ctx, JobRow{ID: "new-job", Status: "running", Total: 1, Agent: "ada"}); err != nil {
		t.Fatal(err)
	}
	job, found, err = db.Job(ctx, "new-job")
	if err != nil || !found || job.Agent != "ada" {
		t.Fatalf("new job %+v found %v err %v", job, found, err)
	}
}

func TestPostgresConsumeAtTheLargestLimit(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	buckets := []BucketLimit{{Key: "inbox\nbig\n2026-12-19", Limit: math.MaxInt32}}
	for want := 1; want <= 2; want++ {
		if refused, err := db.ConsumeBuckets(ctx, buckets); err != nil || refused != -1 {
			t.Fatalf("consume %d refused %d err %v", want, refused, err)
		}
		snap, err := db.Export(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Quotas) != 1 || snap.Quotas[0].Used != want {
			t.Fatalf("after consume %d quotas %+v", want, snap.Quotas)
		}
	}
}

func TestPostgresConsumeNamesTheBucketThatRefused(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	buckets := []BucketLimit{{Key: "a", Limit: 5}, {Key: "b", Limit: 1}, {Key: "c", Limit: 5}}
	used := func() map[string]int {
		snap, err := db.Export(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int{}
		for _, row := range snap.Quotas {
			got[row.Bucket] = row.Used
		}
		return got
	}
	want := map[string]int{"a": 1, "b": 1, "c": 1}
	if refused, err := db.ConsumeBuckets(ctx, buckets); err != nil || refused != -1 {
		t.Fatalf("first consume refused %d err %v", refused, err)
	}
	if refused, err := db.ConsumeBuckets(ctx, buckets); err != nil || refused != 1 {
		t.Fatalf("full bucket refused %d err %v", refused, err)
	}
	if got := used(); !reflect.DeepEqual(got, want) {
		t.Fatalf("a refusal changed a counter: %v", got)
	}
	// A limit of 0 refuses before a full bucket earlier in the list is read.
	buckets[2].Limit = 0
	if refused, err := db.ConsumeBuckets(ctx, buckets); err != nil || refused != 2 {
		t.Fatalf("zero limit refused %d err %v", refused, err)
	}
	if got := used(); !reflect.DeepEqual(got, want) {
		t.Fatalf("a zero limit changed a counter: %v", got)
	}
}

func TestPostgresConsumeAndRefundCountEveryRecipient(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	check := func(step string, want map[string]int) {
		t.Helper()
		snap, err := db.Export(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int{}
		for _, row := range snap.Quotas {
			got[row.Bucket] = row.Used
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: counters %v, want %v", step, got, want)
		}
	}
	consume := func(step string, want int, buckets ...BucketLimit) {
		t.Helper()
		if refused, err := db.ConsumeBuckets(ctx, buckets); err != nil || refused != want {
			t.Errorf("%s: refused %d err %v, want %d", step, refused, err, want)
		}
	}
	// More than the limit is refused on a counter that has no row yet, and on one that does.
	consume("over an empty bucket", 1, BucketLimit{Key: "a", Limit: 9, Count: 2}, BucketLimit{Key: "b", Limit: 3, Count: 4})
	check("over an empty bucket", map[string]int{})
	consume("first", -1, BucketLimit{Key: "a", Limit: 9, Count: 2}, BucketLimit{Key: "b", Limit: 3, Count: 2}, BucketLimit{Key: "c", Limit: 9})
	check("first", map[string]int{"a": 2, "b": 2, "c": 1})
	consume("one too many", 1, BucketLimit{Key: "a", Limit: 9, Count: 2}, BucketLimit{Key: "b", Limit: 3, Count: 2})
	check("one too many", map[string]int{"a": 2, "b": 2, "c": 1})
	consume("up to the limit", -1, BucketLimit{Key: "b", Limit: 3, Count: 1})
	check("up to the limit", map[string]int{"a": 2, "b": 3, "c": 1})
	// used plus the count is over the largest integer of the column.
	consume("near the largest integer", -1, BucketLimit{Key: "big", Limit: math.MaxInt32, Count: math.MaxInt32 - 1})
	consume("over the largest integer", 0, BucketLimit{Key: "big", Limit: math.MaxInt32, Count: 2})

	if err := db.RefundBuckets(ctx, []BucketLimit{{Key: "a", Limit: 9, Count: 1}, {Key: "b", Limit: 3, Count: 5}, {Key: "c", Limit: 9}, {Key: "gone", Limit: 9, Count: 2}}); err != nil {
		t.Fatal(err)
	}
	check("refund", map[string]int{"a": 1, "b": 0, "c": 0, "big": math.MaxInt32 - 1})
}

func TestDeleteClientRemovesOnlyThatCredential(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, row := range []struct{ id, agent string }{{"ada-1", "ada"}, {"ada-2", "ada"}, {"bob-1", "bob"}} {
		if err := db.SaveClient(ctx, row.id, row.agent, []byte("hash-"+row.id), false); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveGrant(ctx, "ada", "inbox-a", "read"); err != nil {
		t.Fatal(err)
	}
	if err := db.SuspendAgent(ctx, "ada"); err != nil {
		t.Fatal(err)
	}
	agent, ok, err := db.DeleteClient(ctx, "ada-1")
	if err != nil || !ok || agent != "ada" {
		t.Fatalf("delete agent %q ok %v err %v", agent, ok, err)
	}
	if _, _, _, found, err := db.Client(ctx, "ada-1"); err != nil || found {
		t.Fatalf("the row is still there: found %v err %v", found, err)
	}
	for _, id := range []string{"ada-2", "bob-1"} {
		if _, _, _, found, err := db.Client(ctx, id); err != nil || !found {
			t.Fatalf("%s is gone: found %v err %v", id, found, err)
		}
	}
	if granted, err := db.HasGrant(ctx, "ada", "inbox-a", "read"); err != nil || !granted {
		t.Fatalf("grant %v err %v", granted, err)
	}
	if suspended, err := db.AgentSuspended(ctx, "ada"); err != nil || !suspended {
		t.Fatalf("suspension %v err %v", suspended, err)
	}
	if agent, ok, err := db.DeleteClient(ctx, "ada-1"); err != nil || ok || agent != "" {
		t.Fatalf("second delete agent %q ok %v err %v", agent, ok, err)
	}
	if _, ok, err := db.DeleteClient(ctx, "unknown"); err != nil || ok {
		t.Fatalf("unknown ok %v err %v", ok, err)
	}
}
