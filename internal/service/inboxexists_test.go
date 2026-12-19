// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/store"
)

// writes runs the five writes that name an inbox, as caller, and returns their errors by name.
func (e deleteEnv) writes(caller Caller, inbox string) map[string]error {
	ctx := context.Background()
	_, _, hookErr := e.svc.SubscribeWebhook(ctx, caller, inbox, "http://127.0.0.1:9/"+inbox)
	return map[string]error{
		"grant":     e.svc.Grant(ctx, caller, anyAgent{}, e.name("ada"), inbox, PermRead),
		"share":     e.svc.Share(ctx, caller, anyAgent{}, inbox, e.name("cy"), PermRead),
		"allowlist": e.svc.SetAllowlist(ctx, caller, inbox, []string{"example.org"}),
		"retention": e.svc.SetRetention(ctx, caller, inbox, 7),
		"webhook":   hookErr,
	}
}

// written counts the audit rows the five writes leave for inbox. A webhook writes none.
func (e deleteEnv) written(t *testing.T, inbox string) int {
	t.Helper()
	return e.audits(t, "grant", e.name("ada")+" "+inbox+" read") +
		e.audits(t, "inbox.share", e.name("cy")+" "+inbox+" read") +
		e.audits(t, "allowlist.set", inbox) +
		e.audits(t, "retention.set", "inbox:"+inbox+" 7")
}

func TestWritesRefuseAnInboxThatDoesNotExistInMemory(t *testing.T) {
	checkWritesRefuseAnInboxThatDoesNotExist(t, memoryDeleteEnv(&store.Memory{}))
}

func TestWritesRefuseAnInboxThatDoesNotExistInPostgres(t *testing.T) {
	checkWritesRefuseAnInboxThatDoesNotExist(t, postgresDeleteEnv(t, ""))
}

func checkWritesRefuseAnInboxThatDoesNotExist(t *testing.T, env deleteEnv) {
	ctx := context.Background()
	missing, present := env.name("missing-id"), env.name("present-id")

	env.mail.exists = false
	for name, err := range env.writes(opCaller, missing) {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s on a missing inbox: %v", name, err)
		}
	}
	if got := env.kept(t, missing); got != (kept{}) {
		t.Fatalf("stored for a missing inbox %+v", got)
	}
	if hooks, err := env.svc.ListWebhooks(ctx, opCaller, missing); err != nil || len(hooks) != 0 {
		t.Fatalf("webhooks %v err %v", hooks, err)
	}
	if n := env.written(t, missing); n != 0 {
		t.Fatalf("audit rows for a missing inbox %d", n)
	}

	// A failed check returns its error and stores nothing.
	down := errors.New("mail server down")
	env.mail.checkErr = down
	for name, err := range env.writes(opCaller, missing) {
		if !errors.Is(err, down) {
			t.Errorf("%s with a failed check: %v", name, err)
		}
	}
	env.mail.checkErr = nil
	if got := env.kept(t, missing); got != (kept{}) {
		t.Fatalf("stored after a failed check %+v", got)
	}

	// Removing stays a success for a missing inbox, and so does clearing a list.
	env.mail.exists = true
	hook, _, err := env.svc.SubscribeWebhook(ctx, opCaller, missing, "http://127.0.0.1:9/hook")
	if err != nil {
		t.Fatal(err)
	}
	env.mail.exists = false
	if err := env.svc.SetAllowlist(ctx, opCaller, missing, nil); err != nil {
		t.Fatalf("clear allowlist: %v", err)
	}
	if err := env.svc.Revoke(opCaller, env.name("ada"), missing, PermRead); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := env.svc.Unshare(ctx, opCaller, missing, env.name("cy"), PermRead); err != nil {
		t.Fatalf("unshare: %v", err)
	}
	if err := env.svc.DeleteWebhook(ctx, opCaller, hook); err != nil {
		t.Fatalf("delete webhook: %v", err)
	}

	// An inbox the mail server has is stored as before.
	env.mail.exists = true
	for name, err := range env.writes(opCaller, present) {
		if err != nil {
			t.Errorf("%s on an inbox that exists: %v", name, err)
		}
	}
	got := env.kept(t, present)
	if !got.grants || !got.allowlist || !got.retention || got.webhooks != 1 {
		t.Fatalf("stored %+v", got)
	}
	if n := env.written(t, present); n != 4 {
		t.Fatalf("audit rows %d", n)
	}
}

// The permission check comes before the inbox check, so a caller without the permission
// learns nothing about which ids exist, and the mail server is not asked.
func TestWritesCheckPermissionBeforeTheInboxInMemory(t *testing.T) {
	checkWritesCheckPermissionBeforeTheInbox(t, memoryDeleteEnv(&store.Memory{}))
}

func TestWritesCheckPermissionBeforeTheInboxInPostgres(t *testing.T) {
	checkWritesCheckPermissionBeforeTheInbox(t, postgresDeleteEnv(t, ""))
}

func checkWritesCheckPermissionBeforeTheInbox(t *testing.T, env deleteEnv) {
	ctx := context.Background()
	ada := Caller{Agent: env.name("ada")}
	held, missing := env.name("held-id"), env.name("missing-id")

	env.mail.exists = false
	for name, err := range env.writes(ada, missing) {
		if !errors.Is(err, ErrForbidden) {
			t.Errorf("%s without a grant: %v", name, err)
		}
	}
	if env.mail.checks != 0 {
		t.Fatalf("checked %d times without a grant", env.mail.checks)
	}

	// Grants on one inbox do not open another.
	env.mail.exists = true
	for _, perm := range []Permission{PermOwner, PermManage, PermRead} {
		if err := env.svc.Grant(ctx, opCaller, anyAgent{}, ada.Agent, held, perm); err != nil {
			t.Fatal(err)
		}
	}
	env.mail.exists, env.mail.checks = false, 0
	for name, err := range env.writes(ada, missing) {
		if !errors.Is(err, ErrForbidden) {
			t.Errorf("%s with grants on another inbox: %v", name, err)
		}
	}
	if env.mail.checks != 0 {
		t.Fatalf("checked %d times with grants on another inbox", env.mail.checks)
	}
	if got := env.kept(t, missing); got != (kept{}) {
		t.Fatalf("stored %+v", got)
	}
}

func TestGrantChecksTheAgentAndNotTheProvisionScopeInMemory(t *testing.T) {
	checkGrantChecksTheAgentAndNotTheProvisionScope(t, memoryDeleteEnv(&store.Memory{}))
}

func TestGrantChecksTheAgentAndNotTheProvisionScopeInPostgres(t *testing.T) {
	checkGrantChecksTheAgentAndNotTheProvisionScope(t, postgresDeleteEnv(t, ""))
}

func checkGrantChecksTheAgentAndNotTheProvisionScope(t *testing.T, env deleteEnv) {
	ctx := context.Background()
	ada, nobody, inbox := env.name("ada"), env.name("nobody"), env.name("inbox-a")

	// * names no inbox, so a grant on it does not ask the mail server.
	env.mail.exists = false
	for _, perm := range []Permission{PermProvision, PermCreate} {
		if err := env.svc.Grant(ctx, opCaller, anyAgent{}, ada, provisionScope, perm); err != nil {
			t.Fatalf("%s: %v", perm, err)
		}
		if !env.can(t, ada, provisionScope, perm) {
			t.Fatalf("%s not stored", perm)
		}
	}
	if env.mail.checks != 0 {
		t.Fatalf("checked %d times for *", env.mail.checks)
	}

	env.mail.exists = true
	known := &fakeIdentities{known: map[string]bool{ada: true}}
	if err := env.svc.Grant(ctx, opCaller, known, nobody, inbox, PermRead); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown agent: %v", err)
	}
	if err := env.svc.Grant(ctx, opCaller, nil, ada, inbox, PermRead); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no identities: %v", err)
	}
	if env.can(t, nobody, inbox, PermRead) || env.can(t, ada, inbox, PermRead) {
		t.Fatal("a refused grant was stored")
	}
	if err := env.svc.Revoke(opCaller, nobody, inbox, PermRead); err != nil {
		t.Fatalf("revoke for an unknown agent: %v", err)
	}
	if err := env.svc.Grant(ctx, opCaller, known, ada, inbox, PermRead); err != nil || !env.can(t, ada, inbox, PermRead) {
		t.Fatalf("known agent: %v", err)
	}
}

// The server default names no inbox, so setting it does not ask the mail server.
// It runs in memory only, so the shared test database keeps its server default.
func TestServerRetentionMakesNoInboxCheck(t *testing.T) {
	env := memoryDeleteEnv(&store.Memory{})
	env.mail.exists = false
	if err := env.svc.SetRetention(context.Background(), opCaller, "", 30); err != nil {
		t.Fatal(err)
	}
	if days, set, err := env.svc.RetentionDays(opCaller, ""); err != nil || !set || days != 30 {
		t.Fatalf("days %d set %v err %v", days, set, err)
	}
	if env.mail.checks != 0 {
		t.Fatalf("checked %d times", env.mail.checks)
	}
}

// A backend that cannot tell whether an inbox exists stores as before.
func TestWritesWithoutAnInboxCheckerStoreAsBefore(t *testing.T) {
	env := memoryDeleteEnv(&store.Memory{})
	env.svc = New(&fakeMail{})
	env.svc.SetFeed(env.feed)
	for name, err := range env.writes(opCaller, "inbox-a") {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	got := env.kept(t, "inbox-a")
	if !got.grants || !got.allowlist || !got.retention || got.webhooks != 1 {
		t.Fatalf("stored %+v", got)
	}
}

// A webhook needs an inbox id. The operator gets ErrInvalid, an agent still gets
// ErrForbidden, the mail server is not asked, and nothing is subscribed.
func TestWebhookWithoutAnInboxIsInvalidInMemory(t *testing.T) {
	checkWebhookWithoutAnInboxIsInvalid(t, memoryDeleteEnv(&store.Memory{}))
}

func TestWebhookWithoutAnInboxIsInvalidInPostgres(t *testing.T) {
	checkWebhookWithoutAnInboxIsInvalid(t, postgresDeleteEnv(t, ""))
}

func checkWebhookWithoutAnInboxIsInvalid(t *testing.T, env deleteEnv) {
	ctx := context.Background()
	if _, _, err := env.svc.SubscribeWebhook(ctx, opCaller, "", "http://127.0.0.1:9/hook"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("operator: %v", err)
	}
	if _, _, err := env.svc.SubscribeWebhook(ctx, Caller{Agent: env.name("ada")}, "", "http://127.0.0.1:9/hook"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("agent: %v", err)
	}
	if env.mail.checks != 0 {
		t.Fatalf("checked %d times", env.mail.checks)
	}
	subs, err := env.log.Subscriptions(ctx, "")
	if err != nil || len(subs) != 0 {
		t.Fatalf("subscriptions %v err %v", subs, err)
	}
}
