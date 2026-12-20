// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestSchemaDefaultAgentLimitIsTheConstant(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	if err := db.SetConnectEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	state, err := db.ConnectState(ctx)
	if err != nil || state.AgentLimit != DefaultAgentLimit {
		t.Fatalf("the schema default limit is %d, not %d (err %v)", state.AgentLimit, DefaultAgentLimit, err)
	}
}

func TestPostgresConnectStateWithoutARow(t *testing.T) {
	db := openKeyDB(t)
	state, err := db.ConnectState(context.Background())
	if err != nil || !state.Enabled || state.Hash != nil || state.AgentLimit != DefaultAgentLimit || !state.RotatedAt.IsZero() || state.Failures != 0 || state.Agents != 0 {
		t.Fatalf("state %+v err %v", state, err)
	}
}

func TestPostgresFirstConnectCodeWritesOnce(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	// A refusal before any code makes the row without a hash; the first code still lands.
	if _, err := db.ConnectFailure(ctx, at, "anonymous", "connect-code.refused"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetConnectEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	created, err := db.FirstConnectCode(ctx, keyHash("first"), at, "operator", "connect-code.rotate", "connect code")
	if err != nil || !created {
		t.Fatalf("first created %v err %v", created, err)
	}
	created, err = db.FirstConnectCode(ctx, keyHash("second"), at.Add(time.Hour), "operator", "connect-code.rotate", "connect code")
	if err != nil || created {
		t.Fatalf("second created %v err %v", created, err)
	}
	state, err := db.ConnectState(ctx)
	if err != nil || !bytes.Equal(state.Hash, keyHash("first")) || !state.RotatedAt.Equal(at) || state.Enabled || state.Failures != 1 {
		t.Fatalf("state %+v err %v", state, err)
	}
	audits, err := db.AuditSince(ctx, 0, 10)
	if err != nil || len(audits) != 2 || audits[1].Action != "connect-code.rotate" {
		t.Fatalf("audits %+v err %v", audits, err)
	}
	if err := db.RotateConnectCode(ctx, keyHash("third"), at.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	state, err = db.ConnectState(ctx)
	if err != nil || !bytes.Equal(state.Hash, keyHash("third")) || state.Enabled {
		t.Fatalf("rotation changed more than the code: %+v err %v", state, err)
	}
}

func TestPostgresConnectFailureLogsTheFirstOfEachMinute(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 12, 0, 10, 0, time.UTC)
	steps := []struct {
		at     time.Time
		logged bool
	}{
		{at, true},
		{at.Add(20 * time.Second), false},
		{at.Add(-time.Minute), false}, // a process whose clock is behind
		{at.Add(50 * time.Second), true},
		{at.Add(55 * time.Second), false},
		{at.Add(5 * time.Minute), true},
	}
	for i, step := range steps {
		logged, err := db.ConnectFailure(ctx, step.at, "anonymous", "connect-code.refused")
		if err != nil || logged != step.logged {
			t.Fatalf("step %d logged %v err %v", i, logged, err)
		}
	}
	state, err := db.ConnectState(ctx)
	if err != nil || state.Failures != int64(len(steps)) {
		t.Fatalf("failures %d err %v", state.Failures, err)
	}
	audits, err := db.AuditSince(ctx, 0, 10)
	if err != nil || len(audits) != 3 || audits[2].Target != "6 refused in total" {
		t.Fatalf("audits %+v err %v", audits, err)
	}
}

func TestPostgresRegisterAgent(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	reg := func(agent string, code []byte) error {
		return db.RegisterAgent(ctx, Registration{Agent: agent, Label: "l " + agent, InboxLimit: 7, CodeHash: code, GrantInbox: "*", GrantPermission: "inbox:create", At: at})
	}
	if err := reg("agent-a", keyHash("code")); !errors.Is(err, ErrCodeChanged) {
		t.Fatalf("no code yet: %v", err)
	}
	if err := db.RotateConnectCode(ctx, keyHash("code"), at); err != nil {
		t.Fatal(err)
	}
	if err := reg("agent-a", keyHash("other")); !errors.Is(err, ErrCodeChanged) {
		t.Fatalf("another code: %v", err)
	}
	if err := reg("agent-a", keyHash("code")); err != nil {
		t.Fatal(err)
	}
	if exists, err := db.AgentExists(ctx, "agent-a"); err != nil || !exists {
		t.Fatalf("a registered agent does not exist: %v err %v", exists, err)
	}
	if granted, err := db.HasGrant(ctx, "agent-a", "*", "inbox:create"); err != nil || !granted {
		t.Fatalf("grant %v err %v", granted, err)
	}
	got, found, err := db.RegisteredAgent(ctx, "agent-a")
	if err != nil || !found || got.Label != "l agent-a" || got.InboxLimit != 7 || !got.Created.Equal(at) {
		t.Fatalf("registration %+v found %v err %v", got, found, err)
	}
	for _, taken := range []func() error{
		func() error { return db.SaveGrant(ctx, "agent-g", "inbox", "read") },
		func() error { return db.SuspendAgent(ctx, "agent-s") },
		func() error { return db.SaveClient(ctx, "client-c", "agent-c", []byte("h"), false) },
		func() error {
			return db.SaveAgentKey(ctx, AgentKey{ID: "k", Agent: "agent-k", Created: at}, keyHash("k"), 10)
		},
	} {
		if err := taken(); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"agent-a", "agent-g", "agent-s", "agent-c", "agent-k"} {
		if err := reg(name, keyHash("code")); !errors.Is(err, ErrNameTaken) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := db.SetConnectEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := reg("agent-b", keyHash("code")); !errors.Is(err, ErrCodeChanged) {
		t.Fatalf("registration off: %v", err)
	}
	if err := db.SetConnectEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAgentLimit(ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	if err := reg("agent-b", keyHash("code")); !errors.Is(err, ErrAgentLimit) {
		t.Fatalf("limit: %v", err)
	}
	// 0 lets no agent register; unlimited lets any number register.
	if err := db.SetAgentLimit(ctx, 0, false); err != nil {
		t.Fatal(err)
	}
	if err := reg("agent-b", keyHash("code")); !errors.Is(err, ErrAgentLimit) {
		t.Fatalf("limit 0: %v", err)
	}
	if err := db.SetAgentLimit(ctx, 0, true); err != nil {
		t.Fatal(err)
	}
	if state, err := db.ConnectState(ctx); err != nil || !state.AgentUnlimited {
		t.Fatalf("state %+v err %v", state, err)
	}
	if err := reg("agent-u", keyHash("code")); err != nil {
		t.Fatalf("unlimited: %v", err)
	}
	if err := db.SetAgentLimit(ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	if err := db.ForgetRegistration(ctx, "agent-u"); err != nil {
		t.Fatal(err)
	}
	if err := db.ForgetRegistration(ctx, "agent-a"); err != nil {
		t.Fatal(err)
	}
	if granted, err := db.HasGrant(ctx, "agent-a", "*", "inbox:create"); err != nil || granted {
		t.Fatalf("forgotten registration kept its grant %v err %v", granted, err)
	}
	if err := reg("agent-b", keyHash("code")); err != nil {
		t.Fatalf("a forgotten registration still counts: %v", err)
	}
}

func TestPostgresBackupKeepsRegistrations(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	if err := db.RotateConnectCode(ctx, keyHash("code"), at); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAgentLimit(ctx, 5, false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ConnectFailure(ctx, at, "anonymous", "connect-code.refused"); err != nil {
		t.Fatal(err)
	}
	if err := db.RegisterAgent(ctx, Registration{Agent: "agent-a", Label: "laptop", InboxLimit: 3, CodeHash: keyHash("code"), GrantInbox: "*", GrantPermission: "inbox:create", At: at}); err != nil {
		t.Fatal(err)
	}
	snap, err := db.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Encode(snap)
	if err != nil {
		t.Fatal(err)
	}
	if err := reset(ctx, db); err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Import(ctx, decoded); err != nil {
		t.Fatal(err)
	}
	got, found, err := db.RegisteredAgent(ctx, "agent-a")
	if err != nil || !found || got.Label != "laptop" || got.InboxLimit != 3 || !got.Created.Equal(at) {
		t.Fatalf("registration %+v found %v err %v", got, found, err)
	}
	state, err := db.ConnectState(ctx)
	if err != nil || !bytes.Equal(state.Hash, keyHash("code")) || !state.Enabled || state.AgentLimit != 5 || !state.RotatedAt.Equal(at) || state.Failures != 1 || state.Agents != 1 {
		t.Fatalf("state %+v err %v", state, err)
	}
}

func TestSnapshotChecksRegistrations(t *testing.T) {
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for name, change := range map[string]func(*Snapshot){
		"no agent": func(s *Snapshot) { s.Registrations = []RegisteredAgent{{Created: at}} },
		"no time":  func(s *Snapshot) { s.Registrations = []RegisteredAgent{{Agent: "a"}} },
		"negative": func(s *Snapshot) { s.Registrations = []RegisteredAgent{{Agent: "a", Created: at, InboxLimit: -1}} },
		"duplicate": func(s *Snapshot) {
			s.Registrations = []RegisteredAgent{{Agent: "a", Created: at}, {Agent: "a", Created: at}}
		},
		"short hash":    func(s *Snapshot) { s.ConnectCode = &ConnectCodeRow{Hash: []byte("short")} },
		"limit":         func(s *Snapshot) { s.ConnectCode = &ConnectCodeRow{AgentLimit: -1} },
		"failure count": func(s *Snapshot) { s.ConnectCode = &ConnectCodeRow{Failures: -1} },
	} {
		snap := emptySnapshot()
		change(&snap)
		raw, err := Encode(snap)
		if err == nil {
			_, err = Decode(raw)
		}
		if err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}

// An install from before the agent_unlimited column stored 0 for no limit. The upgrade reads
// that 0 as unlimited once; a 0 written after the upgrade is zero.
func TestStoredZeroAgentLimitBecomesUnlimitedOnce(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	for _, stmt := range []string{
		`ALTER TABLE connect_code DROP COLUMN agent_unlimited`,
		`INSERT INTO connect_code (id, enabled, agent_limit) VALUES (1, true, 0)`,
	} {
		if _, err := db.pool.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	upgraded, err := Open(ctx, os.Getenv("INBAI_TEST_DATABASE"))
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	if state, err := upgraded.ConnectState(ctx); err != nil || !state.AgentUnlimited || state.AgentLimit != 0 {
		t.Fatalf("after the upgrade %+v err %v", state, err)
	}
	if err := upgraded.SetAgentLimit(ctx, 0, false); err != nil {
		t.Fatal(err)
	}
	again, err := Open(ctx, os.Getenv("INBAI_TEST_DATABASE"))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if state, err := again.ConnectState(ctx); err != nil || state.AgentUnlimited || state.AgentLimit != 0 {
		t.Fatalf("a second start loosened limit 0: %+v err %v", state, err)
	}
}

// An upgrade with a stored limit other than 0 keeps that limit.
func TestStoredAgentLimitStaysOnUpgrade(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	for _, stmt := range []string{
		`ALTER TABLE connect_code DROP COLUMN agent_unlimited`,
		`INSERT INTO connect_code (id, enabled, agent_limit) VALUES (1, true, 4)`,
	} {
		if _, err := db.pool.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	upgraded, err := Open(ctx, os.Getenv("INBAI_TEST_DATABASE"))
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	if state, err := upgraded.ConnectState(ctx); err != nil || state.AgentUnlimited || state.AgentLimit != 4 {
		t.Fatalf("after the upgrade %+v err %v", state, err)
	}
}

// A backup file from before agentUnlimited stored 0 for no limit, and restores as unlimited.
// A new backup keeps 0 and unlimited apart.
func TestBackupKeepsZeroAndUnlimitedApart(t *testing.T) {
	db := openKeyDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	no, yes := false, true
	for _, tc := range []struct {
		name      string
		row       ConnectCodeRow
		unlimited bool
	}{
		{"old file with 0", ConnectCodeRow{Hash: keyHash("code"), Enabled: true, RotatedAt: at}, true},
		{"old file with 3", ConnectCodeRow{Hash: keyHash("code"), Enabled: true, AgentLimit: 3, RotatedAt: at}, false},
		{"new file with 0", ConnectCodeRow{Hash: keyHash("code"), Enabled: true, AgentUnlimited: &no, RotatedAt: at}, false},
		{"new file unlimited", ConnectCodeRow{Hash: keyHash("code"), Enabled: true, AgentUnlimited: &yes, RotatedAt: at}, true},
	} {
		if err := reset(ctx, db); err != nil {
			t.Fatal(err)
		}
		snap := emptySnapshot()
		row := tc.row
		snap.ConnectCode = &row
		raw, err := Encode(snap)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Import(ctx, decoded); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		state, err := db.ConnectState(ctx)
		if err != nil || state.AgentUnlimited != tc.unlimited || state.AgentLimit != tc.row.AgentLimit {
			t.Fatalf("%s: state %+v err %v", tc.name, state, err)
		}
		exported, err := db.Export(ctx)
		if err != nil || exported.ConnectCode == nil || exported.ConnectCode.unlimited() != tc.unlimited {
			t.Fatalf("%s: export %+v err %v", tc.name, exported.ConnectCode, err)
		}
	}
}
