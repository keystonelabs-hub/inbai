// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/auth"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

func TestDeleteAgentInMemory(t *testing.T) {
	checkDeleteAgent(t, memoryDeleteEnv(&store.Memory{}))
}

func TestDeleteAgentInPostgres(t *testing.T) {
	checkDeleteAgent(t, postgresDeleteEnv(t, ""))
}

// agentState is what one agent holds: whether it reads the inbox, its idempotency key, and
// its bulk job.
type agentState struct {
	reads, key, job bool
}

// checkDeleteAgent deletes one of two agents that share an inbox, on one backend, and checks
// that only the operator may, that an owner is refused, that every credential of the deleted
// agent stops, and that the other agent and the operator's webhook are untouched.
func checkDeleteAgent(t *testing.T, e deleteEnv) {
	t.Helper()
	ctx := context.Background()
	db := e.svc.db
	dir := auth.NewDirectory([]byte("signing-key"), "aud")
	if db != nil {
		dir.SetDB(db)
	}
	ada, cy, inbox := e.name("ada"), e.name("cy"), e.name("inbox-a")
	provision := func(agent string) (string, string, string) {
		t.Helper()
		id, secret, err := e.svc.ProvisionAgent(opCaller, dir, agent)
		if err != nil {
			t.Fatal(err)
		}
		token, _, err := dir.Exchange(id, secret)
		if err != nil {
			t.Fatal(err)
		}
		return id, secret, token
	}
	adaID, adaSecret, adaToken := provision(ada)
	_, _, cyToken := provision(cy)
	e.fill(t, inbox)
	var adaKey string
	for _, agent := range []string{ada, cy} {
		key := "create\n" + idempotencyKey(Caller{Agent: agent}, inbox, "k1")
		job := &Job{ID: e.name("job-" + agent), Status: "running", Total: 1, agent: agent}
		if db == nil {
			e.svc.idem[key] = idemEntry{done: true, payload: "{}"}
			if e.svc.jobs == nil {
				e.svc.jobs = map[string]*Job{}
			}
			e.svc.jobs[job.ID] = job
			continue
		}
		kind, id, _ := strings.Cut(key, "\n")
		if err := db.SaveIdempotency(ctx, kind, id, "{}"); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveJob(ctx, store.JobRow{ID: job.ID, Status: job.Status, Total: job.Total, Agent: agent}); err != nil {
			t.Fatal(err)
		}
		if agent == ada {
			var err error
			if _, adaKey, err = dir.IssueKey(ada, "laptop", 10); err != nil {
				t.Fatal(err)
			}
		}
	}
	state := func(agent string) agentState {
		t.Helper()
		key := "create\n" + idempotencyKey(Caller{Agent: agent}, inbox, "k1")
		jobID := e.name("job-" + agent)
		got := agentState{reads: e.svc.permit(ctx, Caller{Agent: agent}, inbox, PermRead) == nil}
		if db == nil {
			_, got.key = e.svc.idem[key]
			_, got.job = e.svc.jobs[jobID]
			return got
		}
		kind, id, _ := strings.Cut(key, "\n")
		var err error
		if _, got.key, err = db.Idempotency(ctx, kind, id); err != nil {
			t.Fatal(err)
		}
		if _, got.job, err = db.Job(ctx, jobID); err != nil {
			t.Fatal(err)
		}
		return got
	}
	whole := agentState{reads: true, key: true, job: true}
	if got := state(ada); got != whole {
		t.Fatalf("before the delete ada holds %+v", got)
	}

	for _, caller := range []Caller{{Agent: ada}, {Agent: ada, Key: "key-1"}, {Agent: cy}} {
		if err := e.svc.DeleteAgent(ctx, caller, dir, ada); !errors.Is(err, ErrForbidden) {
			t.Fatalf("%+v deletes ada: %v", caller, err)
		}
	}
	if err := e.svc.DeleteAgent(ctx, opCaller, dir, e.name("nobody")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown agent: %v", err)
	}
	if err := e.svc.DeleteAgent(ctx, opCaller, dir, operatorActor); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the operator's name: %v", err)
	}
	owned := e.name("inbox-owned")
	e.svc.Allow(ada, owned, PermOwner)
	if err := e.svc.DeleteAgent(ctx, opCaller, dir, ada); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), owned) {
		t.Fatalf("an owner is deleted: %v", err)
	}
	if _, _, err := dir.Verify(adaToken); err != nil {
		t.Fatalf("a refused delete stopped the token: %v", err)
	}
	if got := state(ada); got != whole {
		t.Fatalf("a refused delete removed %+v", got)
	}
	if err := e.svc.Revoke(opCaller, ada, owned, PermOwner); err != nil {
		t.Fatal(err)
	}

	if err := e.svc.DeleteAgent(ctx, opCaller, dir, ada); err != nil {
		t.Fatal(err)
	}
	if got := state(ada); got != (agentState{}) {
		t.Fatalf("after the delete ada holds %+v", got)
	}
	if got := state(cy); got != whole {
		t.Fatalf("after the delete cy holds %+v", got)
	}
	if _, _, err := dir.Verify(adaToken); !errors.Is(err, auth.ErrRejected) {
		t.Fatalf("a token from before the delete: %v", err)
	}
	if _, _, err := dir.Exchange(adaID, adaSecret); err == nil {
		t.Fatal("the deleted agent's credential still gets a token")
	}
	if adaKey != "" {
		if _, _, err := dir.VerifyKey(adaKey); err == nil {
			t.Fatal("the deleted agent's key still works")
		}
	}
	if _, _, err := dir.Verify(cyToken); err != nil {
		t.Fatalf("the other agent's token: %v", err)
	}
	hooks, err := e.svc.ListWebhooks(ctx, opCaller, inbox)
	if err != nil || len(hooks) != 1 || hooks[0].Agent != operatorActor {
		t.Fatalf("webhooks after the delete %+v err %v", hooks, err)
	}
	if n := e.pending(t); n != 1 {
		t.Fatalf("%d deliveries queued, want the operator's only", n)
	}
	var logged, kept bool
	if e.pool != nil {
		// The database holds audit rows of earlier tests too, more than one page.
		if err := e.pool.QueryRow(ctx, `
SELECT EXISTS(SELECT 1 FROM audit_event WHERE action = 'agent.delete' AND target = $1 AND actor = $2),
       EXISTS(SELECT 1 FROM audit_event WHERE action = 'agent.create' AND target = $1)`, ada, operatorActor).Scan(&logged, &kept); err != nil {
			t.Fatal(err)
		}
	} else {
		rows, _, err := e.svc.Audit(ctx, opCaller, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			logged = logged || (row.Action == "agent.delete" && row.Target == ada && row.Actor == operatorActor)
			kept = kept || (row.Action == "agent.create" && row.Target == ada)
		}
	}
	if !logged || !kept {
		t.Fatalf("audit has agent.delete %v, kept agent.create %v", logged, kept)
	}
	if err := e.svc.DeleteAgent(ctx, opCaller, dir, ada); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}

	// A new agent with the same name starts with nothing.
	_, _, fresh := provision(ada)
	if _, _, err := dir.Verify(fresh); err != nil {
		t.Fatalf("the new agent's token: %v", err)
	}
	if got := state(ada); got != (agentState{}) {
		t.Fatalf("the new agent inherited %+v", got)
	}
	if hooks, err := e.svc.ListWebhooks(ctx, Caller{Agent: ada}, inbox); err != nil || len(hooks) != 0 {
		t.Fatalf("the new agent inherited webhooks %+v err %v", hooks, err)
	}
	if db != nil {
		if keys, err := dir.Keys(ada); err != nil || len(keys) != 0 {
			t.Fatalf("the new agent inherited keys %+v err %v", keys, err)
		}
	}
}

func TestDeleteAgentNeedsCredentials(t *testing.T) {
	svc := New(&fakeMail{})
	if err := svc.DeleteAgent(context.Background(), opCaller, nil, "ada"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no identities: %v", err)
	}
	if err := svc.DeleteAgent(context.Background(), opCaller, anyAgent{}, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no name: %v", err)
	}
}

func TestDeleteAgentStopsWhenTheCredentialsCannotBeForgotten(t *testing.T) {
	svc := New(&fakeMail{})
	svc.Allow("ada", "inbox-a", PermRead)
	// The grant names the agent, so Forget is the first call that reaches the identities.
	ids := &fakeIdentities{known: map[string]bool{"ada": true}, err: errors.New("down")}
	if err := svc.DeleteAgent(context.Background(), opCaller, ids, "ada"); err == nil {
		t.Fatal("the delete went on without forgetting the credentials")
	}
	if err := svc.permit(context.Background(), Caller{Agent: "ada"}, "inbox-a", PermRead); err != nil {
		t.Fatalf("a failed delete removed the grant: %v", err)
	}
}
