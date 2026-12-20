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

	"github.com/keystonelabs-hub/inbai/internal/auth"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

func TestRevokeClientCredential(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		dir := auth.NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787")
		checkRevokeCredential(t, New(&fakeMail{}), dir, "ada", "bob")
	})
	t.Run("postgres", func(t *testing.T) {
		dsn := os.Getenv("INBAI_TEST_DATABASE")
		if dsn == "" {
			t.Skip("INBAI_TEST_DATABASE is not set")
		}
		db, err := store.Open(context.Background(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(db.Close)
		svc := New(&fakeMail{})
		svc.SetDB(db)
		dir := auth.NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787")
		dir.SetDB(db)
		// Names unique to this run, so rows left by an earlier run do not match.
		run := strconv.FormatInt(time.Now().UnixNano(), 36)
		checkRevokeCredential(t, svc, dir, "cred-ada-"+run, "cred-bob-"+run)
	})
}

// checkRevokeCredential gives agent two credentials and other one, and revokes through svc.
func checkRevokeCredential(t *testing.T, svc *Service, dir *auth.Directory, agent, other string) {
	t.Helper()
	ctx := context.Background()
	operator := Caller{Operator: true}
	first, firstSecret, err := svc.ProvisionAgent(operator, dir, agent)
	if err != nil {
		t.Fatal(err)
	}
	second, secondSecret, err := svc.ProvisionAgent(operator, dir, agent)
	if err != nil {
		t.Fatal(err)
	}
	otherID, otherSecret, err := svc.ProvisionAgent(operator, dir, other)
	if err != nil {
		t.Fatal(err)
	}
	svc.Allow(agent, "inbox-a", PermRead)
	allowedBefore, err := svc.allowed(ctx, Caller{Agent: agent}, "inbox-a", PermRead)
	if err != nil || !allowedBefore {
		t.Fatalf("grant before %v err %v", allowedBefore, err)
	}

	// An agent is refused, for a credential of its own too, and nothing is removed.
	for name, caller := range map[string]Caller{
		"agent with a token": {Agent: agent},
		"agent with a key":   {Agent: agent, Key: "key-id"},
		"another agent":      {Agent: other},
	} {
		for _, id := range []string{first, otherID, "unknown"} {
			if _, err := svc.RevokeClientCredential(caller, dir, id); !errors.Is(err, ErrForbidden) {
				t.Fatalf("%s revoking %s: %v", name, id, err)
			}
		}
	}
	if _, _, err := dir.Exchange(first, firstSecret); err != nil {
		t.Fatalf("a refused revoke removed the credential: %v", err)
	}
	if _, err := svc.RevokeClientCredential(operator, nil, first); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no directory %v", err)
	}
	if _, err := svc.RevokeClientCredential(operator, dir, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty id %v", err)
	}
	if _, err := svc.RevokeClientCredential(operator, dir, "unknown-"+agent); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id %v", err)
	}

	got, err := svc.RevokeClientCredential(operator, dir, first)
	if err != nil || got != agent {
		t.Fatalf("revoke agent %q err %v", got, err)
	}
	if _, _, err := dir.Exchange(first, firstSecret); !errors.Is(err, auth.ErrRejected) {
		t.Fatalf("revoked credential exchanged: %v", err)
	}
	if _, _, err := dir.Exchange(second, secondSecret); err != nil {
		t.Fatalf("second credential: %v", err)
	}
	if _, _, err := dir.Exchange(otherID, otherSecret); err != nil {
		t.Fatalf("other agent's credential: %v", err)
	}
	allowedAfter, err := svc.allowed(ctx, Caller{Agent: agent}, "inbox-a", PermRead)
	if err != nil || allowedAfter != allowedBefore {
		t.Fatalf("grant after %v err %v", allowedAfter, err)
	}
	if _, err := svc.RevokeClientCredential(operator, dir, first); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second revoke %v", err)
	}

	var revokes []store.AuditRow
	var after int64
	for {
		rows, next, err := svc.Audit(ctx, operator, after, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.Action == "agent.credential.revoke" && (row.Target == agent+" "+first || row.Target == agent+" "+second) {
				revokes = append(revokes, row)
			}
		}
		if next == 0 {
			break
		}
		after = next
	}
	if len(revokes) != 1 || revokes[0].Actor != "operator" || revokes[0].Target != agent+" "+first {
		t.Fatalf("audit %+v", revokes)
	}

	// The last credential may go. The grant stays, and so does the other agent.
	if _, err := svc.RevokeClientCredential(operator, dir, second); err != nil {
		t.Fatal(err)
	}
	if allowed, err := svc.allowed(ctx, Caller{Agent: agent}, "inbox-a", PermRead); err != nil || !allowed {
		t.Fatalf("grant after the last credential %v err %v", allowed, err)
	}
	if _, _, err := dir.Exchange(otherID, otherSecret); err != nil {
		t.Fatalf("other agent after the last revoke: %v", err)
	}
}
