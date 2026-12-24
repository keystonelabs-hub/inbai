// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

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

// switchedOff is a suspension source with one agent list.
type switchedOff map[string]bool

func (s switchedOff) Suspended(agent string) (bool, error) { return s[agent], nil }

func TestABulkJobStopsWhenItsAgentMayNoLongerCreate(t *testing.T) {
	const domain = "example.com"
	ctx := context.Background()
	// lose takes from agent what the job needs, after the first batch.
	cases := []struct {
		name string
		lose func(svc *Service, off switchedOff, agent string) error
		want string
	}{
		{"suspended", func(_ *Service, off switchedOff, agent string) error {
			off[agent] = true
			return nil
		}, "stopped: the agent is suspended; the inboxes created before that are kept"},
		{"without the grant", func(svc *Service, _ switchedOff, agent string) error {
			// The same permission on one inbox, and another permission on every inbox, are not enough.
			svc.Allow(agent, "alice-id", PermProvision)
			svc.Allow(agent, "*", PermRead)
			return svc.Revoke(operator, agent, "*", PermProvision)
		}, "stopped: the agent no longer has the grant to create inboxes in bulk; the inboxes created before that are kept"},
		{"closed domain", func(svc *Service, _ switchedOff, _ string) error {
			open := false
			_, err := svc.SetDomain(ctx, operator, domain, &open)
			return err
		}, "stopped: the domain is not open to agents; the inboxes created before that are kept"},
	}
	for _, inPostgres := range []bool{false, true} {
		for _, c := range cases {
			t.Run(fmt.Sprintf("%s database %v", c.name, inPostgres), func(t *testing.T) {
				mail := &batchMail{fakeMail: &fakeMail{}}
				svc := New(mail)
				svc.SetPrimaryDomain(domain)
				off := switchedOff{}
				svc.SetSuspensions(off)
				id, err := newID()
				if err != nil {
					t.Fatal(err)
				}
				agent := "bulk-" + id
				job := &Job{ID: id, Status: "running", Total: 2*generateBatch + 1, agent: agent}
				payload := BulkPayload{JobID: id, Prefix: "k", Domain: domain, Count: job.Total}
				specs := make([]mailbackend.InboxSpec, job.Total)
				for i := range specs {
					specs[i] = mailbackend.InboxSpec{Local: fmt.Sprintf("k%05d", i)}
				}
				run := func() error {
					svc.finishJob(job, specs, domain)
					return nil
				}
				if inPostgres {
					svc.SetDB(openOwnDB(t))
					run = func() error { return svc.RunBulkJob(ctx, payload) }
				}
				addListedDomain(t, svc, domain)
				open := true
				if _, err := svc.SetDomain(ctx, operator, domain, &open); err != nil {
					t.Fatal(err)
				}
				svc.Allow(agent, "*", PermProvision)
				if err := svc.putJob(ctx, job, payload); err != nil {
					t.Fatal(err)
				}
				var loseErr error
				mail.afterBatch = func() {
					mail.afterBatch = nil
					loseErr = c.lose(svc, off, agent)
				}
				if err := run(); inPostgres && (err == nil || !strings.HasSuffix(err.Error(), c.want)) {
					t.Fatalf("run err %v, want %q", err, c.want)
				}
				if loseErr != nil {
					t.Fatal(loseErr)
				}
				if len(mail.batches) != 1 {
					t.Fatalf("batches created %v, want the first only", mail.batches)
				}
				got, err := svc.Job(ctx, operator, id)
				if err != nil || got.Status != "failed" || got.Error != c.want || got.Created != generateBatch || len(got.Inboxes) != generateBatch {
					t.Fatalf("job %s created %d listed %d error %q err %v", got.Status, got.Created, len(got.Inboxes), got.Error, err)
				}

				// An operator's job does not depend on any agent or on an open domain.
				mail.batches = nil
				own := &Job{ID: id + "-op", Status: "running", Total: generateBatch + 1}
				if err := svc.putJob(ctx, own, BulkPayload{JobID: own.ID}); err != nil {
					t.Fatal(err)
				}
				if inPostgres {
					err = svc.RunBulkJob(ctx, BulkPayload{JobID: own.ID, Prefix: "o", Domain: domain, Count: own.Total})
				} else {
					svc.finishJob(own, specs[:own.Total], domain)
				}
				if err != nil || len(mail.batches) != 2 {
					t.Fatalf("operator job created batches %v err %v", mail.batches, err)
				}
			})
		}
	}
}

// halfMail creates whole batches until fail is set, and then all but the last address of one.
type halfMail struct {
	*fakeMail
	fail error
}

func (m *halfMail) CreateInboxes(ctx context.Context, specs []mailbackend.InboxSpec) ([]string, error) {
	ids, err := m.fakeMail.CreateInboxes(ctx, specs)
	if err == nil && len(m.batches) == 2 {
		ids[len(ids)-1] = ""
		return ids, m.fail
	}
	return ids, err
}

func TestAFailedBulkJobListsTheInboxesItCreated(t *testing.T) {
	const count = 3 * generateBatch
	ctx := context.Background()
	for _, inPostgres := range []bool{false, true} {
		t.Run(fmt.Sprintf("database %v", inPostgres), func(t *testing.T) {
			mail := &halfMail{fakeMail: &fakeMail{taken: map[string]bool{"k00001": true}}, fail: mailbackend.ErrBusy}
			svc := New(mail)
			svc.SetPrimaryDomain("example.com")
			if inPostgres {
				svc.SetDB(openOwnDB(t))
			}
			id, err := newID()
			if err != nil {
				t.Fatal(err)
			}
			job := &Job{ID: id, Status: "running", Total: count}
			payload := BulkPayload{JobID: id, Prefix: "k", Domain: "example.com", Count: count}
			if err := svc.putJob(ctx, job, payload); err != nil {
				t.Fatal(err)
			}
			// What an earlier inbox left under an id is cleared, also in the batch that failed.
			left := fmt.Sprintf("k%05d", generateBatch)
			svc.Allow("ada", left, PermRead)
			if inPostgres {
				if err := svc.RunBulkJob(ctx, payload); !errors.Is(err, mailbackend.ErrBusy) {
					t.Fatalf("run err %v, want ErrBusy", err)
				}
			} else {
				specs := make([]mailbackend.InboxSpec, count)
				for i := range specs {
					specs[i].Local = fmt.Sprintf("k%05d", i)
				}
				svc.finishJob(job, specs, "example.com")
			}
			got, err := svc.Job(ctx, operator, id)
			if err != nil {
				t.Fatal(err)
			}
			// One address of the first batch was taken, and one of the second was not created.
			want := 2*generateBatch - 2
			if got.Status != "failed" || got.Error != mailbackend.ErrBusy.Error() || got.Created != want || len(got.Inboxes) != want {
				t.Fatalf("job %s created %d listed %d error %q, want %d", got.Status, got.Created, len(got.Inboxes), got.Error, want)
			}
			if len(got.Existing) != 1 || got.Existing[0] != "k00001@example.com" {
				t.Fatalf("existing %v, want only the taken address", got.Existing)
			}
			if len(mail.batches) != 2 {
				t.Fatalf("batches %v, want none after the failed one", mail.batches)
			}
			if ok, err := svc.allowed(ctx, Caller{Agent: "ada"}, left, PermRead); err != nil || ok {
				t.Fatalf("the grant on the id of an earlier inbox is still there: %v %v", ok, err)
			}
		})
	}
}

// heldMail keeps every create waiting until release is closed.
type heldMail struct {
	*fakeMail
	release chan struct{}
}

func (m *heldMail) CreateInboxes(_ context.Context, specs []mailbackend.InboxSpec) ([]string, error) {
	<-m.release
	return make([]string, len(specs)), nil
}

func TestAnAgentHasALimitedNumberOfOpenBulkJobs(t *testing.T) {
	for _, inPostgres := range []bool{false, true} {
		t.Run(fmt.Sprintf("database %v", inPostgres), func(t *testing.T) {
			ctx := context.Background()
			mail := &heldMail{fakeMail: &fakeMail{}, release: make(chan struct{})}
			svc := New(mail)
			svc.SetPrimaryDomain("example.com")
			svc.SetSyncLimit(1)
			var db *store.Postgres
			if inPostgres {
				db = openOwnDB(t)
				svc.SetDB(db)
			}
			suffix, err := newID()
			if err != nil {
				t.Fatal(err)
			}
			ada, bob := "ada-"+suffix, "bob-"+suffix
			svc.Allow(ada, "*", PermProvision)
			svc.Allow(bob, "*", PermProvision)
			ask := func(caller Caller, key string) (GenerateResult, error) {
				return svc.Generate(ctx, caller, GenerateRequest{Prefix: "k", Count: 2}, key)
			}

			// Many requests at the same moment do not get past the limit.
			var wg sync.WaitGroup
			var mu sync.Mutex
			var open []string
			refused := 0
			for range MaxOpenJobs + 4 {
				wg.Go(func() {
					got, err := ask(Caller{Agent: ada}, "")
					mu.Lock()
					defer mu.Unlock()
					switch {
					case err == nil && got.JobID != "":
						open = append(open, got.JobID)
					case errors.Is(err, ErrQuota) && strings.Contains(err.Error(), "job limit reached"):
						refused++
					default:
						t.Errorf("generate %+v err %v", got, err)
					}
				})
			}
			wg.Wait()
			if len(open) != MaxOpenJobs || refused != 4 {
				t.Fatalf("%d jobs open and %d refused, want %d and 4", len(open), refused, MaxOpenJobs)
			}
			if _, err := ask(Caller{Agent: ada}, "later"); !errors.Is(err, ErrQuota) {
				t.Fatalf("one more err %v, want ErrQuota", err)
			}
			// Another agent and the operator are not held back by it.
			if _, err := ask(Caller{Agent: bob}, ""); err != nil {
				t.Fatal(err)
			}
			for range MaxOpenJobs + 1 {
				if _, err := ask(operator, ""); err != nil {
					t.Fatal(err)
				}
			}

			// When a job ends, there is room for one more, also with the key that was refused.
			if inPostgres {
				for {
					claimed, ok, err := db.ClaimJob(ctx, time.Now().UTC().Add(time.Second), time.Minute, store.Kinds{})
					if err != nil || !ok {
						t.Fatalf("claim ok %v err %v", ok, err)
					}
					var payload BulkPayload
					if err := json.Unmarshal(claimed.Payload, &payload); err != nil {
						t.Fatal(err)
					}
					if err := db.AckJob(ctx, claimed.ID, claimed.Attempt, time.Now().UTC()); err != nil {
						t.Fatal(err)
					}
					if payload.JobID == open[0] {
						break
					}
				}
			}
			close(mail.release)
			deadline := time.Now().Add(5 * time.Second)
			for {
				_, err := ask(Caller{Agent: ada}, "later")
				if err == nil {
					break
				}
				if !errors.Is(err, ErrQuota) || time.Now().After(deadline) {
					t.Fatalf("after a job ended err %v", err)
				}
				time.Sleep(time.Millisecond)
			}
		})
	}
}

func TestAFailedBulkJobShowsOnlyTextWrittenForItsReader(t *testing.T) {
	ctx := context.Background()
	const hidden = "internal error, see the server log for job "
	for _, c := range []struct {
		name string
		err  error
		want string // empty is the general text with the job id
	}{
		{"connection", errors.New("dial tcp 10.0.0.7:8080: connection refused"), ""},
		{"refusal", fmt.Errorf("create on mail.internal: %w", &mailbackend.RefusedError{Type: "overQuota", Description: "too many accounts"}),
			"mail server refused the request: overQuota: too many accounts"},
		{"busy", fmt.Errorf("%w: maxConcurrentRequests is 4", mailbackend.ErrBusy), "the mail server is busy, try again"},
		{"bad name", fmt.Errorf("%w: the name is longer than 64 bytes", mailbackend.ErrInvalid), mailbackend.ErrInvalid.Error() + ": the name is longer than 64 bytes"},
		{"all taken", nil, "conflict: all 2 addresses already exist, none was created"},
	} {
		for _, inPostgres := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s database %v", c.name, inPostgres), func(t *testing.T) {
				mail := &takenMail{fakeMail: &fakeMail{}, err: c.err}
				svc := New(mail)
				svc.SetPrimaryDomain("example.com")
				var log bytes.Buffer
				svc.notices = slog.New(slog.NewTextHandler(&log, nil))
				id, err := newID()
				if err != nil {
					t.Fatal(err)
				}
				agent := "ada-" + id
				if inPostgres {
					svc.SetDB(openOwnDB(t))
				}
				svc.Allow(agent, "*", PermProvision)
				job := &Job{ID: id, Status: "running", Total: 2, agent: agent}
				payload := BulkPayload{JobID: id, Prefix: "k", Domain: "example.com", Count: 2}
				if err := svc.putJob(ctx, job, payload); err != nil {
					t.Fatal(err)
				}
				logged := ""
				if inPostgres {
					err := svc.RunBulkJob(ctx, payload)
					if err == nil {
						t.Fatal("run err nil")
					}
					logged = err.Error()
				} else {
					svc.finishJob(job, make([]mailbackend.InboxSpec, 2), "example.com")
					logged = log.String()
				}
				want := c.want
				if want == "" {
					want = hidden + id
				}
				for _, caller := range []Caller{operator, {Agent: agent}} {
					got, err := svc.Job(ctx, caller, id)
					if err != nil || got.Status != "failed" || got.Error != want {
						t.Fatalf("%+v reads %+v err %v, want %q", caller, got, err, want)
					}
				}
				if got, err := svc.Job(ctx, Caller{Agent: "bob-" + id}, id); !errors.Is(err, ErrNotFound) || got.Error != "" {
					t.Fatalf("another agent reads %+v err %v", got, err)
				}
				if !strings.Contains(logged, id) || c.err != nil && !strings.Contains(logged, c.err.Error()) {
					t.Fatalf("logged %q, want the job id and the full text", logged)
				}
			})
		}
	}
}

func TestAFailedBulkJobOfAnOlderServerShowsTheGeneralText(t *testing.T) {
	ctx := context.Background()
	db := openOwnDB(t)
	svc := New(&fakeMail{})
	svc.SetDB(db)
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveJob(ctx, store.JobRow{ID: id, Status: "failed", Total: 1, Error: "dial tcp 10.0.0.7:8080: connection refused"}); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.Job(ctx, operator, id); err != nil || got.Error != "internal error, see the server log for job "+id {
		t.Fatalf("job %+v err %v", got, err)
	}
}
