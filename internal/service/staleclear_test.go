// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// createPath is one of the three ways a create gets an id from the mail server. run creates
// one inbox that the mail server gives the id stale, with key, and returns the id. calls
// counts the mail server's create calls, so a repeat that answers from its key is visible.
type createPath struct {
	name  string
	run   func(t *testing.T, env deleteEnv, stale, key string) (string, error)
	calls func(env deleteEnv) int
	// owner is the agent the path makes the owner. It is empty when the inbox has none.
	owner func(env deleteEnv) string
}

// staleID is the id the mail server gives the new inbox. Generate names an inbox prefix
// plus five digits, and this fake backend uses the name as the id.
func staleID(env deleteEnv) string {
	return env.name("stale") + "00000"
}

var createPaths = []createPath{
	{
		name: "operator",
		run: func(_ *testing.T, env deleteEnv, stale, key string) (string, error) {
			env.mail.created = stale
			got, err := env.svc.CreateInbox(context.Background(), opCaller, mailbackend.InboxSpec{Local: env.name("fresh")}, key)
			return got.ID, err
		},
		calls: func(env deleteEnv) int { return env.mail.creates },
		owner: func(deleteEnv) string { return "" },
	},
	{
		name: "owner",
		run: func(t *testing.T, env deleteEnv, stale, key string) (string, error) {
			t.Helper()
			creator := env.name("maker")
			// On PostgreSQL the owner grants are written only for an agent the store knows.
			storeAgents(t, env.svc, creator)
			if err := env.svc.Grant(context.Background(), opCaller, anyAgent{}, creator, provisionScope, PermCreate); err != nil {
				t.Fatal(err)
			}
			env.mail.created = stale
			got, err := env.svc.CreateInbox(context.Background(), Caller{Agent: creator}, mailbackend.InboxSpec{Local: env.name("fresh")}, key)
			return got.ID, err
		},
		calls: func(env deleteEnv) int { return env.mail.creates },
		owner: func(env deleteEnv) string { return env.name("maker") },
	},
	{
		name: "generate",
		run: func(_ *testing.T, env deleteEnv, stale, key string) (string, error) {
			env.svc.SetPrimaryDomain("example.com")
			req := GenerateRequest{Prefix: strings.TrimSuffix(stale, "00000"), Count: 1, Wait: true}
			got, err := env.svc.Generate(context.Background(), opCaller, req, key)
			if err != nil {
				return "", err
			}
			if len(got.Inboxes) != 1 {
				return "", errors.New("generate made no inbox")
			}
			return got.Inboxes[0].ID, nil
		},
		calls: func(env deleteEnv) int { return len(env.mail.batches) },
		owner: func(deleteEnv) string { return "" },
	},
}

// startedEmpty is what a new inbox holds. Generate binds the new inbox's own address,
// which is the address fill gave the old cursor, so only that path has a cursor.
func startedEmpty(path createPath) kept {
	if path.name == "generate" {
		return kept{cursor: true, events: 1}
	}
	return gone
}

func TestNewInboxStartsWithNothingStoredForItsIdInMemory(t *testing.T) {
	for _, path := range createPaths {
		t.Run(path.name, func(t *testing.T) {
			checkNewInboxStartsEmpty(t, memoryDeleteEnv(&store.Memory{}), path)
		})
	}
}

func TestNewInboxStartsWithNothingStoredForItsIdInPostgres(t *testing.T) {
	for _, path := range createPaths {
		t.Run(path.name, func(t *testing.T) {
			checkNewInboxStartsEmpty(t, postgresDeleteEnv(t, ""), path)
		})
	}
}

// checkNewInboxStartsEmpty stores grants, settings, and webhooks for an id, then creates an
// inbox the mail server gives that id.
func checkNewInboxStartsEmpty(t *testing.T, env deleteEnv, path createPath) {
	ctx := context.Background()
	stale := staleID(env)
	env.fill(t, stale)
	if got := env.kept(t, stale); got != filled {
		t.Fatalf("filled %+v", got)
	}
	got, err := path.run(t, env, stale, env.name("key"))
	if err != nil || got != stale {
		t.Fatalf("create %q %v", got, err)
	}
	if got := env.kept(t, stale); got != startedEmpty(path) {
		t.Fatalf("new inbox starts with %+v", got)
	}
	if _, _, err := env.svc.List(ctx, Caller{Agent: env.name("ada")}, stale, mailbackend.Page{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("list by an agent with no grant on the new inbox: %v", err)
	}
	if owner := path.owner(env); owner != "" {
		for _, perm := range []Permission{PermOwner, PermRead, PermManage} {
			if !env.can(t, owner, stale, perm) {
				t.Fatalf("creator lacks %s", perm)
			}
		}
	}
	if got := env.pending(t); got != 0 {
		t.Fatalf("pending deliveries %d", got)
	}
	// The create's own key still answers, without another call to the mail server.
	calls := path.calls(env)
	again, err := path.run(t, env, stale, env.name("key"))
	if err != nil || again != stale || path.calls(env) != calls {
		t.Fatalf("repeat %q %v, mail server calls %d", again, err, path.calls(env)-calls)
	}
	if warnings := env.warnings.String(); warnings != "" {
		t.Fatalf("warnings %s", warnings)
	}
}

// droppedMail records the ids DeleteInbox is called with.
type droppedMail struct {
	*checkedMail
	dropped []string
}

func (d *droppedMail) DeleteInbox(ctx context.Context, id string) error {
	d.dropped = append(d.dropped, id)
	return d.checkedMail.DeleteInbox(ctx, id)
}

func recordDrops(env deleteEnv) *droppedMail {
	mail := &droppedMail{checkedMail: env.mail}
	env.svc.mail = mail
	return mail
}

func TestCreateFailsAndDeletesTheInboxWhenClearingFailsInMemory(t *testing.T) {
	for _, path := range createPaths {
		t.Run(path.name, func(t *testing.T) {
			log := &flakyForget{Log: &store.Memory{}}
			env := memoryDeleteEnv(log)
			stale := staleID(env)
			env.fill(t, stale)
			log.fail = true
			checkCreateFailsAndDeletes(t, env, path, stale, "database down", func() { log.fail = false })
		})
	}
}

func TestCreateFailsAndDeletesTheInboxWhenClearingFailsInPostgres(t *testing.T) {
	for _, path := range createPaths {
		t.Run(path.name, func(t *testing.T) {
			env := postgresDeleteEnv(t, "lock_timeout=200")
			ctx := context.Background()
			stale := staleID(env)
			env.fill(t, stale)
			// store.ForgetInbox deletes from sender_allowlist after the grants.
			lock, err := env.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = lock.Rollback(ctx) })
			if _, err := lock.Exec(ctx, `LOCK TABLE sender_allowlist IN ACCESS EXCLUSIVE MODE`); err != nil {
				t.Fatal(err)
			}
			checkCreateFailsAndDeletes(t, env, path, stale, "lock timeout", func() {
				_ = lock.Rollback(ctx)
				// One transaction: nothing was removed.
				if got := env.kept(t, stale); got != filled {
					t.Fatalf("after the failed clear %+v", got)
				}
			})
		})
	}
}

// checkCreateFailsAndDeletes creates while clearing fails with cause, then calls heal and
// creates again with the same key.
func checkCreateFailsAndDeletes(t *testing.T, env deleteEnv, path createPath, stale, cause string, heal func()) {
	t.Helper()
	mail := recordDrops(env)
	got, err := path.run(t, env, stale, env.name("key"))
	if err == nil || !strings.Contains(err.Error(), cause) {
		t.Fatalf("create %q %v, want an error with %q", got, err, cause)
	}
	if !slices.Equal(mail.dropped, []string{stale}) {
		t.Fatalf("deleted %v, want the new inbox", mail.dropped)
	}
	if owner := path.owner(env); owner != "" && env.can(t, owner, stale, PermOwner) {
		t.Fatal("the failed create wrote owner grants")
	}
	if env.audits(t, "inbox.create", stale) != 0 {
		t.Fatal("the failed create was audited")
	}
	heal()
	// The key was released, so the same request runs again and succeeds.
	calls := path.calls(env)
	got, err = path.run(t, env, stale, env.name("key"))
	if err != nil || got != stale || path.calls(env) != calls+1 {
		t.Fatalf("retry %q %v, mail server calls %d", got, err, path.calls(env)-calls)
	}
	if got := env.kept(t, stale); got != startedEmpty(path) {
		t.Fatalf("after the retry %+v", got)
	}
}

// When the new inbox cannot be deleted either, the create still fails and a warning names it.
func TestCreateWarnsWhenTheInboxCannotBeDeletedAgain(t *testing.T) {
	for _, path := range createPaths {
		t.Run(path.name, func(t *testing.T) {
			log := &flakyForget{Log: &store.Memory{}, fail: true}
			env := memoryDeleteEnv(log)
			env.mail.dropErr = errors.New("account still there")
			stale := staleID(env)
			if _, err := path.run(t, env, stale, env.name("key")); err == nil {
				t.Fatal("create succeeded")
			}
			checkWarned(t, env, stale, "account still there")
		})
	}
}

// A bulk create deletes every new inbox of the batch when clearing one id fails, also the
// ones it has not cleared yet.
func TestGenerateDeletesTheWholeBatchWhenClearingFails(t *testing.T) {
	log := &flakyForget{Log: &store.Memory{}, fail: true}
	env := memoryDeleteEnv(log)
	env.svc.SetPrimaryDomain("example.com")
	env.mail.taken = map[string]bool{"bulk00001": true}
	mail := recordDrops(env)
	req := GenerateRequest{Prefix: "bulk", Count: 3, Wait: true}
	if _, err := env.svc.Generate(context.Background(), opCaller, req, "key"); err == nil || !strings.Contains(err.Error(), "database down") {
		t.Fatalf("generate %v", err)
	}
	if !slices.Equal(mail.dropped, []string{"bulk00000", "bulk00002"}) {
		t.Fatalf("deleted %v, want the two new inboxes", mail.dropped)
	}
}
