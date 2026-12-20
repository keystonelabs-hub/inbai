// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/keystonelabs-hub/inbai/internal/store"
)

func TestRevokeClientWithoutADatabase(t *testing.T) {
	checkRevokeClient(t, NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787"))
}

func TestRevokeClientWithAStore(t *testing.T) {
	dir := NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787")
	dir.SetDB(newFakeStore())
	checkRevokeClient(t, dir)
}

func TestRevokeClientAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("INBAI_TEST_DATABASE")
	if dsn == "" {
		t.Skip("INBAI_TEST_DATABASE is not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(424242)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(424242)`)
		_ = conn.Close(context.Background())
	})
	db, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := conn.Exec(ctx, `TRUNCATE agent_credential, agent_suspension, agent_key, registered_agent, oauth_connection`); err != nil {
		t.Fatal(err)
	}
	dir := NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787")
	dir.SetDB(db)
	checkRevokeClient(t, dir)
}

// checkRevokeClient revokes one of two credentials of an agent and checks what still works.
func checkRevokeClient(t *testing.T, dir *Directory) {
	t.Helper()
	first, firstSecret := mustCreate(t, dir, "ada", false)
	second, secondSecret := mustCreate(t, dir, "ada", false)
	other, otherSecret := mustCreate(t, dir, "bob", false)
	root, rootSecret := mustCreate(t, dir, "root", true)
	firstToken := mustExchange(t, dir, first, firstSecret)
	secondToken := mustExchange(t, dir, second, secondSecret)
	otherToken := mustExchange(t, dir, other, otherSecret)
	rootToken := mustExchange(t, dir, root, rootSecret)
	// A token issued before tokens named their client id.
	unnamed, err := dir.sign(claims{Subject: "ada", Audience: dir.audience, Expires: dir.now().Add(tokenTTL).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	if body, err := dir.parse(firstToken); err != nil || body.Client != first {
		t.Fatalf("the token does not name its client id: %+v %v", body, err)
	}

	agent, found, err := dir.RevokeClient(first)
	if err != nil || !found || agent != "ada" {
		t.Fatalf("revoke agent %q found %v err %v", agent, found, err)
	}
	if _, _, err := dir.Exchange(first, firstSecret); !errors.Is(err, ErrRejected) {
		t.Fatalf("exchange with the revoked credential: %v", err)
	}
	if _, _, err := dir.Verify(firstToken); !errors.Is(err, ErrRejected) {
		t.Fatalf("token of the revoked credential on /v1: %v", err)
	}
	if _, _, err := dir.VerifyMCP(context.Background(), firstToken); !errors.Is(err, ErrRejected) {
		t.Fatalf("token of the revoked credential on /mcp: %v", err)
	}
	for name, token := range map[string]string{"second credential": secondToken, "other agent": otherToken, "token without a client id": unnamed} {
		if _, _, err := dir.Verify(token); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, _, err := dir.Exchange(second, secondSecret); err != nil {
		t.Fatalf("exchange with the second credential: %v", err)
	}
	if exists, err := dir.Exists("ada"); err != nil || !exists {
		t.Fatalf("ada exists %v err %v", exists, err)
	}
	// A token that names a credential of another agent is refused.
	crossed, err := dir.sign(claims{Subject: "bob", Audience: dir.audience, Expires: dir.now().Add(tokenTTL).Unix(), Client: second})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := dir.Verify(crossed); !errors.Is(err, ErrRejected) {
		t.Fatalf("token naming another agent's credential: %v", err)
	}
	if _, found, err := dir.RevokeClient(first); err != nil || found {
		t.Fatalf("second revoke found %v err %v", found, err)
	}
	if _, found, err := dir.RevokeClient("unknown"); err != nil || found {
		t.Fatalf("unknown id found %v err %v", found, err)
	}

	// An operator credential stops the same way.
	if _, operator, err := dir.Verify(rootToken); err != nil || !operator {
		t.Fatalf("operator token %v %v", operator, err)
	}
	if _, found, err := dir.RevokeClient(root); err != nil || !found {
		t.Fatalf("revoke operator credential found %v err %v", found, err)
	}
	if _, _, err := dir.Verify(rootToken); !errors.Is(err, ErrRejected) {
		t.Fatalf("token of the revoked operator credential: %v", err)
	}

	// Revoking the last credential is allowed, and a new one works.
	if _, found, err := dir.RevokeClient(second); err != nil || !found {
		t.Fatalf("revoke last found %v err %v", found, err)
	}
	if _, _, err := dir.Verify(secondToken); !errors.Is(err, ErrRejected) {
		t.Fatalf("token of the last credential: %v", err)
	}
	third, thirdSecret := mustCreate(t, dir, "ada", false)
	if _, _, err := dir.Verify(mustExchange(t, dir, third, thirdSecret)); err != nil {
		t.Fatalf("new credential: %v", err)
	}
	if _, _, err := dir.Verify(otherToken); err != nil {
		t.Fatalf("other agent after the revokes: %v", err)
	}
}

func TestVerifyFailsClosedWhenTheCredentialCannotBeRead(t *testing.T) {
	db := newFakeStore()
	dir := NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787")
	dir.SetDB(db)
	id, secret := mustCreate(t, dir, "ada", false)
	token := mustExchange(t, dir, id, secret)
	unnamed, err := dir.sign(claims{Subject: "ada", Audience: dir.audience, Expires: dir.now().Add(tokenTTL).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	db.clientErr = errors.New("connection refused")
	subject, _, err := dir.Verify(token)
	if !errors.Is(err, ErrUnavailable) || subject != "" {
		t.Fatalf("verify during a database error: subject %q err %v", subject, err)
	}
	if _, _, err := dir.VerifyMCP(context.Background(), token); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("verify on /mcp during a database error: %v", err)
	}
	// A token without a client id reads only the suspension, as before.
	if _, _, err := dir.Verify(unnamed); err != nil {
		t.Fatalf("token without a client id: %v", err)
	}
}

func TestSignInTokenNamesNoClient(t *testing.T) {
	dir := NewDirectory([]byte("signing-key"), "http://127.0.0.1:8787")
	token, err := dir.sign(claims{Subject: "ada", Audience: dir.Resource(), Expires: dir.now().Add(tokenTTL).Unix(), Connection: "conn", Client: "id"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dir.parse(token); !errors.Is(err, ErrRejected) {
		t.Fatalf("a sign-in token with a client id parsed: %v", err)
	}
}

func mustCreate(t *testing.T, dir *Directory, agent string, operator bool) (string, string) {
	t.Helper()
	id, secret, err := dir.Create(agent, operator)
	if err != nil {
		t.Fatal(err)
	}
	return id, secret
}

func mustExchange(t *testing.T, dir *Directory, id, secret string) string {
	t.Helper()
	token, _, err := dir.Exchange(id, secret)
	if err != nil {
		t.Fatal(err)
	}
	return token
}
