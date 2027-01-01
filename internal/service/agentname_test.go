// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/auth"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// badAgentNames are names outside the agent name rule.
var badAgentNames = map[string]string{
	"line break":      "ada\nbob",
	"tab":             "ada\tbob",
	"NUL":             "ada\x00bob",
	"space":           "ada bob",
	"space at end":    "ada ",
	"capital":         "Ada",
	"slash":           "ada/bob",
	"leading dash":    "-ada",
	"trailing dot":    "ada.",
	"65 characters":   strings.Repeat("a", 65),
	"non-ASCII":       "adé",
	"zero-width":      "ada\u200b",
	"empty":           "",
	"only a dot":      ".",
	"leading percent": "%61da",
}

// goodAgentNames are names inside the rule.
var goodAgentNames = []string{"ada", "my-agent-1", "a", strings.Repeat("a", 64), "a.b_c-d"}

func TestProvisionAgentFollowsTheNameRule(t *testing.T) {
	svc := New(&fakeMail{})
	ids := &fakeIdentities{known: map[string]bool{}}
	for label, name := range badAgentNames {
		_, _, err := svc.ProvisionAgent(operator, ids, name)
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s %q: %v", label, name, err)
		}
		if name != "" && !strings.Contains(err.Error(), "1 to 64 of a-z, 0-9") {
			t.Fatalf("%s: the error does not state the rule: %v", label, err)
		}
	}
	for _, name := range goodAgentNames {
		if _, _, err := svc.ProvisionAgent(operator, ids, name); err != nil {
			t.Fatalf("%q: %v", name, err)
		}
	}
	rows := auditRows(t, svc)
	if len(rows) != len(goodAgentNames) {
		t.Fatalf("audit has %d rows, want one per accepted name: %+v", len(rows), rows)
	}
}

func TestIssueAgentKeyFollowsTheNameRule(t *testing.T) {
	svc := New(&fakeMail{})
	keys := &fakeKeys{}
	for label, name := range badAgentNames {
		_, key, err := svc.IssueAgentKey(operator, keys, name, "")
		if !errors.Is(err, ErrInvalid) || key != "" {
			t.Fatalf("%s %q: %q %v", label, name, key, err)
		}
	}
	for _, name := range []string{"operator", "anonymous"} {
		if _, _, err := svc.IssueAgentKey(operator, keys, name, ""); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "reserved") {
			t.Fatalf("%q: %v", name, err)
		}
	}
	if len(keys.issued) != 0 {
		t.Fatalf("store was asked to issue %v", keys.issued)
	}
	// A registered agent's generated id gets keys too.
	for _, name := range append(goodAgentNames, "agent-7k2m9x4q1d8f") {
		if _, _, err := svc.IssueAgentKey(operator, keys, name, ""); err != nil {
			t.Fatalf("%q: %v", name, err)
		}
	}
}

func TestAnAgentWithAnOlderNameCanStillBeManaged(t *testing.T) {
	t.Run("memory", func(t *testing.T) { checkOlderAgentName(t, memoryDeleteEnv(&store.Memory{})) })
	t.Run("postgres", func(t *testing.T) { checkOlderAgentName(t, postgresDeleteEnv(t, "")) })
}

// checkOlderAgentName stores an agent whose name is outside the rule, as an older server
// could, and checks that the operator can still grant, suspend, resume, and delete it, but
// cannot give it a new key.
func checkOlderAgentName(t *testing.T, e deleteEnv) {
	t.Helper()
	ctx := context.Background()
	dir := auth.NewDirectory([]byte("signing-key"), "aud")
	if e.svc.db != nil {
		dir.SetDB(e.svc.db)
	}
	old := e.name("Old Ada")
	inbox := e.name("inbox-old")
	// Written below the service, which no longer makes such a name.
	if _, _, err := dir.Create(old, false); err != nil {
		t.Fatal(err)
	}
	if e.svc.db != nil {
		if _, _, err := e.svc.IssueAgentKey(opCaller, dir, old, ""); !errors.Is(err, ErrInvalid) {
			t.Fatalf("a new key for an older name: %v", err)
		}
	}
	if err := e.svc.Grant(ctx, opCaller, dir, old, inbox, PermRead); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if err := e.svc.SuspendAgent(opCaller, dir, old); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if err := e.svc.ResumeAgent(opCaller, dir, old); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if err := e.svc.DeleteAgent(ctx, opCaller, dir, old); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if found, err := dir.Exists(old); err != nil || found {
		t.Fatalf("after the delete the agent exists %v err %v", found, err)
	}
	if err := e.svc.permit(ctx, Caller{Agent: old}, inbox, PermRead); err == nil {
		t.Fatal("the grant outlived the delete")
	}
}

// storedKey is idempotencyKey for a key the test knows is valid.
func storedKey(t *testing.T, caller Caller, inbox, key string) string {
	t.Helper()
	stored, err := idempotencyKey(caller, inbox, key)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

// badIdemKeys hold a control character inside the key.
var badIdemKeys = []string{"k\n1", "k\r1", "k\t1", "k\x001", "k\x7f1", "k\u00851"}

func TestIdempotencyKeyRefusesControlCharacters(t *testing.T) {
	for _, key := range badIdemKeys {
		if stored, err := idempotencyKey(operator, "inbox-a", key); !errors.Is(err, ErrInvalid) || stored != "" {
			t.Fatalf("%q: %q %v", key, stored, err)
		}
	}
	// Spaces around the key are trimmed, as before. A key of spaces only is no key.
	for key, want := range map[string]string{" k1 ": "operator\ninbox-a\nk1", "\n": "", "k 1": "operator\ninbox-a\nk 1"} {
		if stored, err := idempotencyKey(operator, "inbox-a", key); err != nil || stored != want {
			t.Fatalf("%q: %q %v, want %q", key, stored, err, want)
		}
	}
}

func TestEveryKeyedCallRefusesAControlCharacter(t *testing.T) {
	idempotencyBackends(t, func(t *testing.T, open func(mailbackend.Backend) *Service) {
		ctx := context.Background()
		mail := newGateMail()
		svc := open(mail)
		for _, key := range badIdemKeys {
			if _, err := svc.CreateInbox(ctx, operator, mailbackend.InboxSpec{Local: "alice"}, key); !errors.Is(err, ErrInvalid) {
				t.Fatalf("create %q: %v", key, err)
			}
			if _, err := svc.Generate(ctx, operator, generateRequest("u", 2), key); !errors.Is(err, ErrInvalid) {
				t.Fatalf("generate %q: %v", key, err)
			}
			if _, err := svc.Deliver(ctx, operator, outbound("hi"), key); !errors.Is(err, ErrInvalid) {
				t.Fatalf("send %q: %v", key, err)
			}
			if _, err := svc.Reply(ctx, operator, "inbox-a", "m", mailbackend.Outbound{Body: "thanks"}, key); !errors.Is(err, ErrInvalid) {
				t.Fatalf("reply %q: %v", key, err)
			}
		}
		if got := mail.count(); got != 0 {
			t.Fatalf("deliveries = %d, want none", got)
		}
	})
}

func TestOwnedCreateRefusesAControlCharacterInTheKey(t *testing.T) {
	ownBackends(t, func(t *testing.T, env ownEnv) {
		ctx := context.Background()
		ada := env.agent("ada")
		env.grant(t, ada, "*", PermCreate)
		for _, key := range badIdemKeys {
			if _, err := env.svc.CreateInbox(ctx, ada, mailbackend.InboxSpec{Local: "ada-box"}, key); !errors.Is(err, ErrInvalid) {
				t.Fatalf("%q: %v", key, err)
			}
		}
	})
}
