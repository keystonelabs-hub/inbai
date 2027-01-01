// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/jobs"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

type stubWorkerMail struct {
	created [][]mailbackend.InboxSpec
	swept   int
	deleted []string
}

func (s *stubWorkerMail) CreateInbox(context.Context, mailbackend.InboxSpec) (string, error) {
	return "id", nil
}
func (s *stubWorkerMail) CreateInboxes(_ context.Context, specs []mailbackend.InboxSpec) ([]string, error) {
	s.created = append(s.created, specs)
	ids := make([]string, len(specs))
	for i, spec := range specs {
		ids[i] = "id-" + spec.Local
	}
	return ids, nil
}
func (s *stubWorkerMail) Deliver(context.Context, mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	return nil, nil
}
func (s *stubWorkerMail) SenderAddresses(_ context.Context, account string) ([]string, error) {
	return []string{account + "@one.test"}, nil
}
func (s *stubWorkerMail) List(context.Context, string, mailbackend.Page) ([]mailbackend.Message, string, error) {
	return []mailbackend.Message{{ID: "old", ReceivedAt: time.Now().Add(-40 * 24 * time.Hour)}}, "", nil
}
func (s *stubWorkerMail) Search(context.Context, string, string, mailbackend.Page) ([]mailbackend.Message, string, error) {
	return nil, "", nil
}
func (s *stubWorkerMail) Get(context.Context, string, string) (mailbackend.Message, error) {
	return mailbackend.Message{}, nil
}
func (s *stubWorkerMail) Delete(_ context.Context, _, id string) error {
	s.deleted = append(s.deleted, id)
	return nil
}
func (s *stubWorkerMail) ListInboxes(context.Context, mailbackend.Page) ([]mailbackend.Account, string, error) {
	return []mailbackend.Account{{ID: "inbox-a", Local: "ada"}}, "", nil
}
func (s *stubWorkerMail) DeleteInbox(context.Context, string) error { return nil }
func (s *stubWorkerMail) Download(context.Context, string, string) ([]byte, error) {
	return nil, nil
}
func (s *stubWorkerMail) MailState(context.Context, string) (string, error) { return "s0", nil }
func (s *stubWorkerMail) MailChanges(context.Context, string, string) (mailbackend.Delta, error) {
	s.swept++
	return mailbackend.Delta{State: "s1", Created: []string{"m1"}}, nil
}

func TestWorkerRunsBulkCursorAndRetentionJobs(t *testing.T) {
	ctx := context.Background()
	memLog := &store.Memory{}
	if err := memLog.Put(ctx, "inbox-a", "ada@example.com", "s0", nil); err != nil {
		t.Fatal(err)
	}
	mail := &stubWorkerMail{}
	svc := service.New(mail)
	feed := events.New(memLog)
	q := &store.MemoryQueue{}
	var stderr bytes.Buffer
	worker := newWorker(q, svc, feed, mail, 30, nil, store.Retention{}, &stderr)

	bulkRaw, err := json.Marshal(service.BulkPayload{
		JobID: "j1", Prefix: "u", Domain: "example.com", Count: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Add(-time.Second)
	for _, item := range []struct {
		kind    string
		key     string
		payload []byte
	}{
		{jobs.KindBulkGenerate, "j1", bulkRaw},
		{jobs.KindCursorSweep, "singleton", []byte(`{}`)},
		{jobs.KindRetentionSweep, "singleton", []byte(`{}`)},
	} {
		if _, ok, err := q.Enqueue(ctx, item.kind, item.key, item.payload, now); err != nil || !ok {
			t.Fatalf("enqueue %s ok=%v err=%v", item.kind, ok, err)
		}
	}

	for range 3 {
		if ok, err := worker.RunOnce(ctx); err != nil || !ok {
			t.Fatalf("run ok=%v err=%v stderr=%s", ok, err, stderr.String())
		}
	}
	if len(mail.created) != 1 || len(mail.created[0]) != 2 {
		t.Fatalf("bulk created %+v", mail.created)
	}
	if mail.swept != 1 {
		t.Fatalf("cursor swept %d", mail.swept)
	}
	if len(mail.deleted) != 1 || mail.deleted[0] != "old" {
		t.Fatalf("retention deleted %+v", mail.deleted)
	}
	for _, job := range q.Jobs() {
		if !job.Done || job.Failed {
			t.Fatalf("job not done %+v", job)
		}
	}
}

type recordingPruner struct {
	calls []store.Retention
}

func (p *recordingPruner) Prune(_ context.Context, _ time.Time, keep store.Retention) (store.Pruned, error) {
	p.calls = append(p.calls, keep)
	return store.Pruned{}, nil
}

func TestWorkerRunsThePruneJob(t *testing.T) {
	ctx := context.Background()
	q := &store.MemoryQueue{}
	pruner := &recordingPruner{}
	keep := store.Retention{DoneJobs: time.Hour, Events: 2 * time.Hour}
	worker := newWorker(q, service.New(&stubWorkerMail{}), nil, nil, 0, pruner, keep, nil)
	if _, ok, err := q.Enqueue(ctx, jobs.KindPrune, "singleton", nil, time.Now().UTC().Add(-time.Second)); err != nil || !ok {
		t.Fatalf("enqueue ok %v err %v", ok, err)
	}
	if ok, err := worker.RunOnce(ctx); err != nil || !ok {
		t.Fatalf("run ok %v err %v", ok, err)
	}
	if len(pruner.calls) != 1 || pruner.calls[0] != keep {
		t.Fatalf("prune calls %+v", pruner.calls)
	}
}

// blockingMail holds a bulk create until release is closed.
type blockingMail struct {
	stubWorkerMail
	started chan struct{}
	release chan struct{}
}

func (m *blockingMail) CreateInboxes(ctx context.Context, specs []mailbackend.InboxSpec) ([]string, error) {
	close(m.started)
	<-m.release
	return m.stubWorkerMail.CreateInboxes(ctx, specs)
}

type signalPruner struct{ called chan struct{} }

func (p signalPruner) Prune(context.Context, time.Time, store.Retention) (store.Pruned, error) {
	close(p.called)
	return store.Pruned{}, nil
}

func TestABulkJobDoesNotHoldBackThePrune(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	q := &store.MemoryQueue{}
	mail := &blockingMail{started: make(chan struct{}), release: make(chan struct{})}
	pruner := signalPruner{called: make(chan struct{})}
	worker := newWorker(q, service.New(mail), nil, nil, 0, pruner, store.Retention{}, nil)
	raw, err := json.Marshal(service.BulkPayload{JobID: "j1", Prefix: "u", Domain: "example.com", Count: 2})
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	if _, _, err := q.Enqueue(ctx, jobs.KindBulkGenerate, "j1", raw, past); err != nil {
		t.Fatal(err)
	}
	// Run enqueues the prune at once, after the bulk job.
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		worker.Run(ctx)
	}()
	<-mail.started
	select {
	case <-pruner.called:
	case <-time.After(20 * time.Second):
		t.Error("the prune waited for the bulk job")
	}
	close(mail.release)
	cancel()
	<-stopped
}

// silentMail is a mail server that never answers: a call returns when its context ends.
type silentMail struct {
	stubWorkerMail
	asked    int
	deadline time.Time
}

func (m *silentMail) ListInboxes(ctx context.Context, _ mailbackend.Page) ([]mailbackend.Account, string, error) {
	m.asked++
	m.deadline, _ = ctx.Deadline()
	if m.deadline.IsZero() {
		return nil, "", errors.New("the call has no time limit")
	}
	if time.Until(m.deadline) > time.Minute {
		return nil, "", nil
	}
	<-ctx.Done()
	return nil, "", ctx.Err()
}

func TestTheRetentionJobHasATimeLimit(t *testing.T) {
	ctx := context.Background()
	q := &store.MemoryQueue{}
	mail := &silentMail{}
	worker := newWorker(q, service.New(mail), nil, nil, 30, nil, store.Retention{}, nil)
	if _, _, err := q.Enqueue(ctx, jobs.KindRetentionSweep, "singleton", nil, time.Now().UTC().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	if ok, err := worker.RunOnce(ctx); err != nil || !ok {
		t.Fatalf("run ok %v err %v", ok, err)
	}
	if job := q.Jobs()[0]; !job.Done {
		t.Fatalf("job %+v", job)
	}
	if left := mail.deadline.Sub(before); left < sweepLimit || left > sweepLimit+time.Minute {
		t.Fatalf("the run may take %s, want %s", left, sweepLimit)
	}
}

func TestARetentionJobThatHitItsLimitWaitsForTheNextHour(t *testing.T) {
	ctx := context.Background()
	q := &store.MemoryQueue{}
	mail := &silentMail{}
	worker := jobs.New(q)
	worker.Handle(jobs.KindRetentionSweep, sweepJob(service.New(mail), 30, 50*time.Millisecond))
	if _, _, err := q.Enqueue(ctx, jobs.KindRetentionSweep, "singleton", nil, time.Now().UTC().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if ok, err := worker.RunOnce(ctx); err != nil || !ok {
		t.Fatalf("run ok %v err %v", ok, err)
	}
	if job := q.Jobs()[0]; !job.Failed || job.Attempt != 1 || mail.asked != 1 {
		t.Fatalf("job %+v after %d calls, want failed after one try", job, mail.asked)
	}
	// The next hourly run is a new job.
	if _, added, err := q.Enqueue(ctx, jobs.KindRetentionSweep, "singleton", nil, time.Now().UTC()); err != nil || !added {
		t.Fatalf("next run added %v err %v", added, err)
	}
}
