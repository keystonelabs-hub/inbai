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
)

func TestPostgresQueueSkipLockedAndUnique(t *testing.T) {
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
	now := time.Now().UTC().Truncate(time.Second)

	id1, added, err := db.Enqueue(ctx, "cursor.sweep", "singleton", []byte(`{}`), now)
	if err != nil || !added || id1 == 0 {
		t.Fatalf("first enqueue id=%d added=%v err=%v", id1, added, err)
	}
	_, dup, err := db.Enqueue(ctx, "cursor.sweep", "singleton", []byte(`{}`), now)
	if err != nil || dup {
		t.Fatalf("duplicate open unique job added=%v err=%v", dup, err)
	}

	const count = 8
	for i := range count {
		if _, ok, err := db.Enqueue(ctx, "bulk.generate", "", []byte(`{"n":1}`), now); err != nil || !ok {
			t.Fatalf("enqueue %d ok=%v err=%v", i, ok, err)
		}
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	claimed := map[int64]int{}
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				job, ok, err := db.ClaimJob(ctx, now, time.Minute, Kinds{})
				if err != nil {
					t.Errorf("claim: %v", err)
					return
				}
				if !ok {
					return
				}
				mu.Lock()
				claimed[job.ID]++
				mu.Unlock()
				if err := db.AckJob(ctx, job.ID, job.Attempt, now); err != nil {
					t.Errorf("ack %d: %v", job.ID, err)
				}
			}
		}()
	}
	wg.Wait()

	if len(claimed) != count+1 {
		t.Fatalf("claimed %d jobs, want %d", len(claimed), count+1)
	}
	for id, seen := range claimed {
		if seen != 1 {
			t.Fatalf("job %d claimed %d times", id, seen)
		}
	}

	// Once acknowledged, the same unique key can be enqueued again.
	id2, added, err := db.Enqueue(ctx, "cursor.sweep", "singleton", []byte(`{}`), now)
	if err != nil || !added || id2 == id1 {
		t.Fatalf("reenqueue id=%d added=%v err=%v", id2, added, err)
	}
	job, ok, err := db.ClaimJob(ctx, now, time.Minute, Kinds{})
	if err != nil || !ok || job.ID != id2 || job.Attempt != 1 {
		t.Fatalf("claim retry job=%+v ok=%v err=%v", job, ok, err)
	}
	if err := db.RetryJob(ctx, job.ID, job.Attempt, now.Add(10*time.Second), "temporary"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := db.ClaimJob(ctx, now.Add(5*time.Second), time.Minute, Kinds{}); err != nil || ok {
		t.Fatalf("claimed early ok=%v err=%v", ok, err)
	}
	job, ok, err = db.ClaimJob(ctx, now.Add(10*time.Second), time.Minute, Kinds{})
	if err != nil || !ok || job.ID != id2 || job.Attempt != 2 || job.LastError != "temporary" {
		t.Fatalf("second claim job=%+v ok=%v err=%v", job, ok, err)
	}
	if err := db.FailJob(ctx, job.ID, job.Attempt, now.Add(10*time.Second), "permanent"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := db.ClaimJob(ctx, now.Add(time.Hour), time.Minute, Kinds{}); err != nil || ok {
		t.Fatalf("claimed failed job ok=%v err=%v", ok, err)
	}
}

// eachQueue runs test on the queue in memory and on the one in PostgreSQL.
func eachQueue(t *testing.T, test func(t *testing.T, q Queue)) {
	t.Run("memory", func(t *testing.T) { test(t, &MemoryQueue{}) })
	t.Run("postgres", func(t *testing.T) {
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
		t.Cleanup(db.Close)
		if err := reset(ctx, db); err != nil {
			t.Fatal(err)
		}
		test(t, db)
	})
}

func TestOnlyTheCurrentHoldChangesAJob(t *testing.T) {
	eachQueue(t, func(t *testing.T, q Queue) {
		ctx := context.Background()
		now := time.Now().UTC().Truncate(time.Second)
		if _, _, err := q.Enqueue(ctx, "bulk.generate", "a", nil, now); err != nil {
			t.Fatal(err)
		}
		first, ok, err := q.ClaimJob(ctx, now, time.Minute, Kinds{})
		if err != nil || !ok {
			t.Fatalf("claim ok %v err %v", ok, err)
		}
		// A renewed job is not due when its first lease would have ended.
		if err := q.RenewJob(ctx, first.ID, first.Attempt, now.Add(2*time.Minute)); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := q.ClaimJob(ctx, now.Add(90*time.Second), time.Minute, Kinds{}); err != nil || ok {
			t.Fatalf("claimed a renewed job ok %v err %v", ok, err)
		}
		now = now.Add(2 * time.Minute)
		second, ok, err := q.ClaimJob(ctx, now, time.Minute, Kinds{})
		if err != nil || !ok || second.ID != first.ID || second.Attempt == first.Attempt {
			t.Fatalf("second claim %+v ok %v err %v", second, ok, err)
		}
		writes := func(job QueueJob) map[string]error {
			return map[string]error{
				"renew": q.RenewJob(ctx, job.ID, job.Attempt, now.Add(time.Hour)),
				"retry": q.RetryJob(ctx, job.ID, job.Attempt, now, "old"),
				"fail":  q.FailJob(ctx, job.ID, job.Attempt, now, "old"),
				"ack":   q.AckJob(ctx, job.ID, job.Attempt, now),
			}
		}
		for name, err := range writes(first) {
			if !errors.Is(err, ErrHoldLost) {
				t.Errorf("%s with the first hold: %v, want ErrHoldLost", name, err)
			}
		}
		if _, ok, err := q.ClaimJob(ctx, now, time.Minute, Kinds{}); err != nil || ok {
			t.Fatalf("the first hold freed the job ok %v err %v", ok, err)
		}
		if err := q.AckJob(ctx, second.ID, second.Attempt, now); err != nil {
			t.Fatal(err)
		}
		for name, err := range writes(second) {
			if !errors.Is(err, ErrHoldLost) {
				t.Errorf("%s of a finished job: %v, want ErrHoldLost", name, err)
			}
		}
	})
}

func TestClaimTakesOnlyTheAskedKinds(t *testing.T) {
	eachQueue(t, func(t *testing.T, q Queue) {
		ctx := context.Background()
		now := time.Now().UTC().Truncate(time.Second)
		for i, kind := range []string{"bulk.generate", "cursor.sweep", "store.prune"} {
			if _, _, err := q.Enqueue(ctx, kind, "a", nil, now.Add(time.Duration(i-10)*time.Second)); err != nil {
				t.Fatal(err)
			}
		}
		for _, step := range []struct {
			kinds Kinds
			want  string
		}{
			{Kinds{Except: []string{"bulk.generate"}}, "cursor.sweep"},
			{Kinds{Except: []string{"bulk.generate"}}, "store.prune"},
			{Kinds{Except: []string{"bulk.generate"}}, ""},
			{Kinds{Only: []string{"cursor.sweep"}}, ""},
			{Kinds{Only: []string{"bulk.generate"}}, "bulk.generate"},
		} {
			job, ok, err := q.ClaimJob(ctx, now, time.Minute, step.kinds)
			if err != nil || ok != (step.want != "") || job.Kind != step.want {
				t.Fatalf("claim %+v got %q ok %v err %v, want %q", step.kinds, job.Kind, ok, err, step.want)
			}
		}
	})
}
