// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// On PostgreSQL a write that gives an agent something is checked again where the row is
// written, so it cannot leave a grant or a webhook for an agent deleted meanwhile.

func TestCreateByAnAgentDeletedMeanwhileLeavesNoInboxOrGrant(t *testing.T) {
	db := openOwnDB(t)
	env := newOwnEnv(db, "-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	ctx := context.Background()
	ada := env.agent("ada")
	storeAgents(t, env.svc, ada.Agent)
	env.grant(t, ada, "*", PermCreate)
	// The operator deletes ada after the create was let in and the account was made.
	var deleteErr error
	env.mail.onCreate = func() { deleteErr = env.svc.DeleteAgent(ctx, operator, env.ids, ada.Agent) }
	_, err := env.svc.CreateInbox(ctx, ada, mailbackend.InboxSpec{Local: "ada-box"}, "k1")
	if deleteErr != nil {
		t.Fatalf("delete err %v", deleteErr)
	}
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("create err %v, want ErrForbidden", err)
	}
	id := env.mail.prefix + "ada-box"
	if _, accounts, dropped := env.mail.state(); accounts != 0 || len(dropped) != 1 || dropped[0] != id {
		t.Fatalf("accounts %d deleted %v", accounts, dropped)
	}
	granted, err := db.GrantedInboxes(ctx, ada.Agent, "", 100)
	if err != nil || len(granted) != 0 {
		t.Fatalf("grants left for the deleted agent %+v err %v", granted, err)
	}
	if n, err := db.CountGrants(ctx, ada.Agent, string(PermOwner)); err != nil || n != 0 {
		t.Fatalf("owner grants %d err %v", n, err)
	}
	if n := env.audits(t, "inbox.create", ada.Agent, id); n != 0 {
		t.Fatalf("inbox.create rows %d", n)
	}
}

func TestGrantAndShareNeedTheAgentInTheDatabase(t *testing.T) {
	db := openOwnDB(t)
	env := newOwnEnv(db, "-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	ctx := context.Background()
	ada := env.agent("ada")
	storeAgents(t, env.svc, ada.Agent)
	env.grant(t, ada, "*", PermCreate)
	box := env.create(t, ada, "ada-box")
	// The credential store still knows ghost, the database has no row for it: ghost was
	// deleted after the service looked it up.
	ghost := env.name("ghost")
	if err := env.svc.Grant(ctx, operator, anyAgent{}, ghost, box, PermRead); !errors.Is(err, ErrNotFound) {
		t.Fatalf("grant err %v, want ErrNotFound", err)
	}
	if err := env.svc.Share(ctx, ada, anyAgent{}, box, ghost, PermRead); !errors.Is(err, ErrNotFound) {
		t.Fatalf("share err %v, want ErrNotFound", err)
	}
	if ok, err := db.HasGrant(ctx, ghost, box, string(PermRead)); err != nil || ok {
		t.Fatalf("ghost holds read %v err %v", ok, err)
	}
	// An agent the database knows still gets both.
	bob := env.name("bob")
	storeAgents(t, env.svc, bob)
	if err := env.svc.Grant(ctx, operator, anyAgent{}, bob, box, PermSend); err != nil {
		t.Fatal(err)
	}
	if err := env.svc.Share(ctx, ada, anyAgent{}, box, bob, PermRead); err != nil {
		t.Fatal(err)
	}
}

func TestWebhookNeedsTheAgentInTheDatabase(t *testing.T) {
	dsn := os.Getenv("INBAI_TEST_DATABASE")
	if dsn == "" {
		t.Skip("INBAI_TEST_DATABASE is not set")
	}
	env := postgresHookEnv(t, dsn)
	ctx := context.Background()
	inbox, ghost := env.name("inbox-a"), env.name("ghost")
	target := newHookTarget(t)
	// Read is seeded without the check, as for an agent deleted after its grant was read.
	env.svc.Allow(ghost, inbox, PermRead)
	if _, _, err := env.svc.SubscribeWebhook(ctx, Caller{Agent: ghost}, inbox, target.srv.URL); !errors.Is(err, ErrForbidden) {
		t.Fatalf("subscribe err %v, want ErrForbidden", err)
	}
	if list := env.hooks(t, opCaller, inbox); len(list) != 0 {
		t.Fatalf("webhooks %+v", list)
	}
	ada := env.name("ada")
	env.grant(t, ada, inbox)
	env.subscribe(t, Caller{Agent: ada}, inbox, target)
}

// Without a database the agent is checked again under the service lock, where the grant is
// written. stepIdentities answers Exists from a list, one answer per call, so the test decides
// what the second check sees.
type stepIdentities struct {
	anyAgent
	answers []error
	calls   int
}

// errGone in answers makes Exists report the agent as unknown.
var errGone = errors.New("gone")

func (f *stepIdentities) Exists(string) (bool, error) {
	answer := f.answers[min(f.calls, len(f.answers)-1)]
	f.calls++
	if errors.Is(answer, errGone) {
		return false, nil
	}
	return answer == nil, answer
}

func TestGrantInMemoryChecksTheAgentWhereItWrites(t *testing.T) {
	ctx := context.Background()
	down := errors.New("credentials down")
	for _, tc := range []struct {
		second error
		want   error
	}{{errGone, ErrNotFound}, {down, down}} {
		svc := New(&checkedMail{fakeMail: &fakeMail{}, exists: true})
		ids := &stepIdentities{answers: []error{nil, tc.second}}
		if err := svc.Grant(ctx, operator, ids, "ada", "inbox-a", PermRead); !errors.Is(err, tc.want) {
			t.Fatalf("grant err %v, want %v", err, tc.want)
		}
		if ids.calls != 2 {
			t.Fatalf("Exists called %d times, want 2", ids.calls)
		}
		if len(svc.grants) != 0 {
			t.Fatalf("grants written %+v", svc.grants)
		}
	}
}

func TestShareInMemoryChecksTheAgentWhereItWrites(t *testing.T) {
	ctx := context.Background()
	down := errors.New("credentials down")
	for _, tc := range []struct {
		second error
		want   error
	}{{errGone, ErrNotFound}, {down, down}} {
		svc := New(&checkedMail{fakeMail: &fakeMail{}, exists: true})
		svc.Allow("ada", "inbox-a", PermOwner)
		svc.Allow("ada", "inbox-a", PermRead)
		ids := &stepIdentities{answers: []error{nil, tc.second}}
		if err := svc.Share(ctx, Caller{Agent: "ada"}, ids, "inbox-a", "bob", PermRead); !errors.Is(err, tc.want) {
			t.Fatalf("share err %v, want %v", err, tc.want)
		}
		if ids.calls != 2 {
			t.Fatalf("Exists called %d times, want 2", ids.calls)
		}
		if err := svc.permit(ctx, Caller{Agent: "bob"}, "inbox-a", PermRead); err == nil {
			t.Fatal("bob holds read")
		}
	}
}

func TestCreateInMemoryByAnAgentDeletedMeanwhileLeavesNoGrant(t *testing.T) {
	env := newOwnEnv(nil, "")
	ctx := context.Background()
	ada := env.agent("ada")
	env.grant(t, ada, "*", PermCreate)
	// The operator deletes ada after the create was let in and the account was made.
	var deleteErr error
	env.mail.onCreate = func() { deleteErr = env.svc.DeleteAgent(ctx, operator, env.ids, ada.Agent) }
	_, err := env.svc.CreateInbox(ctx, ada, mailbackend.InboxSpec{Local: "ada-box"}, "k1")
	if deleteErr != nil {
		t.Fatalf("delete err %v", deleteErr)
	}
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("create err %v, want ErrForbidden", err)
	}
	if _, accounts, dropped := env.mail.state(); accounts != 0 || len(dropped) != 1 {
		t.Fatalf("accounts %d deleted %v", accounts, dropped)
	}
	if len(env.svc.grants) != 0 {
		t.Fatalf("grants left for the deleted agent %+v", env.svc.grants)
	}
}

func TestCreateInMemoryKeepsItsGrantsWhenInboxCreateIsRevokedMeanwhile(t *testing.T) {
	env := newOwnEnv(nil, "")
	ctx := context.Background()
	ada := env.agent("ada")
	env.grant(t, ada, "*", PermCreate)
	// The operator revokes inbox:create after the create was let in and the account was made.
	// The agent still exists, so the create ends as on PostgreSQL: ada owns the inbox.
	var revokeErr error
	env.mail.onCreate = func() { revokeErr = env.svc.Revoke(operator, ada.Agent, "*", PermCreate) }
	got, err := env.svc.CreateInbox(ctx, ada, mailbackend.InboxSpec{Local: "ada-box"}, "k1")
	if revokeErr != nil {
		t.Fatalf("revoke err %v", revokeErr)
	}
	if err != nil {
		t.Fatalf("create err %v", err)
	}
	if _, accounts, dropped := env.mail.state(); accounts != 1 || len(dropped) != 0 {
		t.Fatalf("accounts %d deleted %v", accounts, dropped)
	}
	if ok, err := env.svc.allowed(ctx, ada, got.ID, PermOwner); err != nil || !ok {
		t.Fatalf("ada owns %s: %v %v", got.ID, ok, err)
	}
}

// batchMail is fakeMail that calls afterBatch once each batch of addresses is created.
type batchMail struct {
	*fakeMail
	afterBatch func()
}

func (m *batchMail) CreateInboxes(ctx context.Context, specs []mailbackend.InboxSpec) ([]string, error) {
	ids, err := m.fakeMail.CreateInboxes(ctx, specs)
	if m.afterBatch != nil {
		m.afterBatch()
	}
	return ids, err
}

// agentJob puts a running bulk job of agent in svc and returns it with the specs Generate
// would hand finishJob.
func agentJob(t *testing.T, svc *Service, agent string, count int) (*Job, []mailbackend.InboxSpec) {
	t.Helper()
	svc.SetPrimaryDomain("example.com")
	job := &Job{ID: "job-" + agent, Status: "running", Total: count, agent: agent}
	if err := svc.putJob(context.Background(), job, BulkPayload{}); err != nil {
		t.Fatal(err)
	}
	specs := make([]mailbackend.InboxSpec, count)
	for i := range specs {
		specs[i] = mailbackend.InboxSpec{Local: fmt.Sprintf("q%05d", i)}
	}
	return job, specs
}

func TestBulkJobInMemoryOfADeletedAgentCreatesNothing(t *testing.T) {
	ctx := context.Background()
	mail := &batchMail{fakeMail: &fakeMail{}}
	svc := New(mail)
	svc.Allow("ada", "*", PermProvision)
	job, specs := agentJob(t, svc, "ada", 2)
	if err := svc.DeleteAgent(ctx, operator, anyAgent{}, "ada"); err != nil {
		t.Fatal(err)
	}
	svc.finishJob(job, specs, "example.com")
	if len(mail.batches) != 0 {
		t.Fatalf("batches created %v", mail.batches)
	}
	if job.Status != "running" || job.Created != 0 || len(job.Inboxes) != 0 {
		t.Fatalf("a result was written into the removed job %+v", job)
	}
}

func TestBulkJobInMemoryStopsAtTheNextBatchWhenItsAgentIsDeleted(t *testing.T) {
	ctx := context.Background()
	mail := &batchMail{fakeMail: &fakeMail{}}
	svc := New(mail)
	svc.Allow("ada", "*", PermProvision)
	job, specs := agentJob(t, svc, "ada", generateBatch+1)
	var deleteErr error
	mail.afterBatch = func() {
		mail.afterBatch = nil
		deleteErr = svc.DeleteAgent(ctx, operator, anyAgent{}, "ada")
	}
	svc.finishJob(job, specs, "example.com")
	if deleteErr != nil {
		t.Fatal(deleteErr)
	}
	if len(mail.batches) != 1 || mail.batches[0] != generateBatch {
		t.Fatalf("batches created %v, want the first only", mail.batches)
	}
	if job.Status != "running" {
		t.Fatalf("a result was written into the removed job %+v", job)
	}
}

func TestBulkJobInMemoryDeletedDuringItsLastBatchGetsNoResult(t *testing.T) {
	ctx := context.Background()
	mail := &batchMail{fakeMail: &fakeMail{}}
	svc := New(mail)
	svc.Allow("ada", "*", PermProvision)
	job, specs := agentJob(t, svc, "ada", 2)
	var deleteErr error
	mail.afterBatch = func() { deleteErr = svc.DeleteAgent(ctx, operator, anyAgent{}, "ada") }
	svc.finishJob(job, specs, "example.com")
	if deleteErr != nil {
		t.Fatal(deleteErr)
	}
	if job.Status != "running" || job.Created != 0 || len(job.Inboxes) != 0 {
		t.Fatalf("a result was written into the removed job %+v", job)
	}
}

func TestBulkJobInPostgresOfADeletedAgentCreatesNothing(t *testing.T) {
	env := postgresDeleteEnv(t, "")
	ctx := context.Background()
	db := env.svc.db
	if _, err := env.pool.Exec(ctx, `TRUNCATE job_queue, bulk_job`); err != nil {
		t.Fatal(err)
	}
	ada := env.name("ada")
	env.svc.SetPrimaryDomain("example.com")
	env.svc.SetSyncLimit(1)
	if err := env.svc.Grant(ctx, operator, anyAgent{}, ada, "*", PermProvision); err != nil {
		t.Fatal(err)
	}
	queue := func(count int) BulkPayload {
		t.Helper()
		got, err := env.svc.Generate(ctx, Caller{Agent: ada}, GenerateRequest{Prefix: "q", Domain: "example.com", Count: count}, "")
		if err != nil || got.JobID == "" {
			t.Fatalf("generate %+v err %v", got, err)
		}
		claimed, ok, err := db.ClaimJob(ctx, time.Now().UTC().Add(time.Second), time.Minute, store.Kinds{})
		if err != nil || !ok || claimed.UniqueKey != got.JobID {
			t.Fatalf("claim %+v ok %v err %v", claimed, ok, err)
		}
		var payload BulkPayload
		if err := json.Unmarshal(claimed.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		return payload
	}
	queued := func() int {
		t.Helper()
		var n int
		if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM job_queue WHERE kind = 'bulk.generate'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// A worker claimed the job before the delete and runs it after.
	payload := queue(2)
	if err := env.svc.DeleteAgent(ctx, operator, anyAgent{}, ada); err != nil {
		t.Fatal(err)
	}
	if n := queued(); n != 0 {
		t.Fatalf("%d bulk.generate entries left after the delete", n)
	}
	worker := &batchMail{fakeMail: &fakeMail{}}
	second := New(worker)
	second.SetDB(db)
	second.SetPrimaryDomain("example.com")
	if err := second.RunBulkJob(ctx, payload); err != nil {
		t.Fatalf("run err %v, want nil", err)
	}
	if len(worker.batches) != 0 {
		t.Fatalf("batches created %v", worker.batches)
	}

	// The delete lands while the worker creates the first batch.
	storeAgents(t, env.svc, ada)
	if err := env.svc.Grant(ctx, operator, anyAgent{}, ada, "*", PermProvision); err != nil {
		t.Fatal(err)
	}
	payload = queue(generateBatch + 1)
	var deleteErr error
	worker.afterBatch = func() {
		worker.afterBatch = nil
		deleteErr = env.svc.DeleteAgent(ctx, operator, anyAgent{}, ada)
	}
	if err := second.RunBulkJob(ctx, payload); err != nil {
		t.Fatalf("run err %v, want nil", err)
	}
	if deleteErr != nil {
		t.Fatal(deleteErr)
	}
	if len(worker.batches) != 1 || worker.batches[0] != generateBatch {
		t.Fatalf("batches created %v, want the first only", worker.batches)
	}
}
