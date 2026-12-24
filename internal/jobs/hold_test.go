// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/store"
)

func TestAJobLongerThanItsLeaseRunsOnce(t *testing.T) {
	q := &store.MemoryQueue{}
	ctx := context.Background()
	first, second := New(q), New(q)
	first.lease, second.lease = 200*time.Millisecond, 200*time.Millisecond
	started := make(chan struct{})
	finish := make(chan struct{})
	first.Handle("long.job", func(context.Context, json.RawMessage) error {
		close(started)
		<-finish
		return nil
	})
	var again atomic.Int32
	second.Handle("long.job", func(context.Context, json.RawMessage) error {
		again.Add(1)
		return nil
	})
	if _, _, err := q.Enqueue(ctx, "long.job", "", nil, time.Now().UTC().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := first.RunOnce(ctx)
		done <- err
	}()
	<-started
	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok, err := second.RunOnce(ctx); err != nil || ok {
			t.Fatalf("second worker took the running job: ok %v err %v", ok, err)
		}
	}
	close(finish)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if again.Load() != 0 {
		t.Fatalf("second worker ran the job %d times", again.Load())
	}
	if list := q.Jobs(); !list[0].Done || list[0].Failed || list[0].Attempt != 1 {
		t.Fatalf("job %+v", list[0])
	}
}

func TestAJobTakenOverStopsAndWritesNothing(t *testing.T) {
	q := &store.MemoryQueue{}
	ctx := context.Background()
	worker := New(q)
	worker.lease = 200 * time.Millisecond
	var reported []error
	worker.SetErrorHandler(func(_ string, err error) { reported = append(reported, err) })
	worker.Handle("long.job", func(ctx context.Context, _ json.RawMessage) error {
		// Another worker claims the job as if this one's lease had ended.
		job, ok, err := q.ClaimJob(ctx, time.Now().UTC().Add(time.Hour), time.Hour, store.Kinds{})
		if err != nil || !ok || job.Attempt != 2 {
			t.Errorf("second claim %+v ok %v err %v", job, ok, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
			t.Error("the run went on without its hold")
			return nil
		}
	})
	if _, _, err := q.Enqueue(ctx, "long.job", "", nil, time.Now().UTC().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if ok, err := worker.RunOnce(ctx); err != nil || !ok {
		t.Fatalf("run ok %v err %v", ok, err)
	}
	job := q.Jobs()[0]
	if job.Done || job.Failed || job.Attempt != 2 || job.LastError != "" || job.Next.Before(time.Now().Add(time.Hour)) {
		t.Fatalf("the job of the second worker changed %+v", job)
	}
	if len(reported) != 1 || !errors.Is(reported[0], store.ErrHoldLost) {
		t.Fatalf("reported %v", reported)
	}
}

// noRenewals is a queue that cannot be reached while a job runs.
type noRenewals struct{ *store.MemoryQueue }

func (noRenewals) RenewJob(context.Context, int64, int, time.Time) error {
	return errors.New("no connection")
}

func TestARunStopsBeforeAnUnrenewedLeaseEnds(t *testing.T) {
	q := noRenewals{&store.MemoryQueue{}}
	ctx := context.Background()
	worker := New(q)
	worker.lease = 2 * time.Second
	var ran time.Duration
	worker.Handle("long.job", func(ctx context.Context, _ json.RawMessage) error {
		start := time.Now()
		<-ctx.Done()
		ran = time.Since(start)
		return ctx.Err()
	})
	if _, _, err := q.Enqueue(ctx, "long.job", "", nil, time.Now().UTC().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if ok, err := worker.RunOnce(ctx); err != nil || !ok {
		t.Fatalf("run ok %v err %v", ok, err)
	}
	if ran < worker.lease/4 || ran >= worker.lease {
		t.Fatalf("the run ended after %s, want before the lease of %s ends and after a second try", ran, worker.lease)
	}
	if job := q.Jobs()[0]; job.Done || job.Failed || job.LastError != "" {
		t.Fatalf("job %+v", job)
	}
}

func TestAKindApartDoesNotHoldBackTheOthers(t *testing.T) {
	q := &store.MemoryQueue{}
	ctx, cancel := context.WithCancel(context.Background())
	worker := New(q)
	worker.poll = 5 * time.Millisecond
	started, finish := make(chan struct{}), make(chan struct{})
	worker.Handle("long.job", func(context.Context, json.RawMessage) error {
		close(started)
		<-finish
		return nil
	})
	short := make(chan struct{})
	worker.Handle("short.job", func(context.Context, json.RawMessage) error {
		close(short)
		return nil
	})
	worker.Apart("long.job")
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		worker.Run(ctx)
	}()
	if _, _, err := q.Enqueue(ctx, "long.job", "", nil, time.Now().UTC().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	<-started
	if _, _, err := q.Enqueue(ctx, "short.job", "", nil, time.Now().UTC().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-short:
	case <-time.After(10 * time.Second):
		t.Error("the short job waited for the long one")
	}
	close(finish)
	cancel()
	<-stopped
}
