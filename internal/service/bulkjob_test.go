// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// takenMail answers as a mail server where every address already exists.
type takenMail struct {
	*fakeMail
	calls int
	err   error
}

func (m *takenMail) CreateInboxes(_ context.Context, specs []mailbackend.InboxSpec) ([]string, error) {
	m.calls++
	return make([]string, len(specs)), m.err
}

func TestAFinishedBulkJobKeepsItsResult(t *testing.T) {
	db := openOwnDB(t)
	ctx := context.Background()
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	payload := BulkPayload{JobID: id, Prefix: "k", Domain: "example.com", Count: 1}
	if err := db.SaveJob(ctx, store.JobRow{ID: id, Status: "running", Total: 1}); err != nil {
		t.Fatal(err)
	}
	first := New(&fakeMail{})
	first.SetDB(db)
	if err := first.RunBulkJob(ctx, payload); err != nil {
		t.Fatal(err)
	}
	// The same job runs once more. The addresses of the first run exist now.
	mail := &takenMail{fakeMail: &fakeMail{}}
	second := New(mail)
	second.SetDB(db)
	if err := second.RunBulkJob(ctx, payload); err != nil {
		t.Fatalf("second run err %v, want nil", err)
	}
	if mail.calls != 0 {
		t.Fatalf("second run asked the mail server %d times", mail.calls)
	}
	if err := db.UpdateJob(ctx, store.JobRow{ID: id, Status: "failed", Error: "late"}); err != nil {
		t.Fatal(err)
	}
	job, err := second.Job(ctx, operator, id)
	if err != nil || job.Status != "done" || job.Created != 1 || len(job.Inboxes) != 1 || job.Error != "" {
		t.Fatalf("job %+v err %v", job, err)
	}
}

func TestABulkJobStoppedByItsContextWritesNoResult(t *testing.T) {
	db := openOwnDB(t)
	ctx, stop := context.WithCancel(context.Background())
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveJob(ctx, store.JobRow{ID: id, Status: "running", Total: generateBatch + 1}); err != nil {
		t.Fatal(err)
	}
	mail := &batchMail{fakeMail: &fakeMail{}, afterBatch: stop}
	svc := New(mail)
	svc.SetDB(db)
	err = svc.RunBulkJob(ctx, BulkPayload{JobID: id, Prefix: "k", Domain: "example.com", Count: generateBatch + 1})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want context.Canceled", err)
	}
	if len(mail.batches) != 1 {
		t.Fatalf("batches %v, want the first only", mail.batches)
	}
	row, ok, err := db.Job(context.Background(), id)
	if err != nil || !ok || row.Status != "running" || row.Error != "" {
		t.Fatalf("row %+v ok %v err %v", row, ok, err)
	}
}
