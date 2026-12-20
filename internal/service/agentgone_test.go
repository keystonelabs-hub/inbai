// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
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
