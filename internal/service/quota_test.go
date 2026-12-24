// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

type quotaMail struct {
	fakeMail
	lastSpec mailbackend.InboxSpec
	quotas   map[string]mailbackend.StorageQuota
}

func (q *quotaMail) CreateInbox(ctx context.Context, spec mailbackend.InboxSpec) (string, error) {
	q.lastSpec = spec
	return q.fakeMail.CreateInbox(ctx, spec)
}

func (q *quotaMail) GetStorageQuota(_ context.Context, id string) (mailbackend.StorageQuota, error) {
	if q.quotas == nil {
		return mailbackend.StorageQuota{}, nil
	}
	return q.quotas[id], nil
}

func (q *quotaMail) SetStorageQuota(_ context.Context, id string, limitBytes int64) error {
	if q.quotas == nil {
		q.quotas = map[string]mailbackend.StorageQuota{}
	}
	cur := q.quotas[id]
	cur.LimitBytes = limitBytes
	q.quotas[id] = cur
	return nil
}

func TestStorageQuotaDefaultsAndGrants(t *testing.T) {
	ctx := context.Background()
	mail := &quotaMail{quotas: map[string]mailbackend.StorageQuota{
		"inbox-a": {LimitBytes: DefaultStorageQuotaBytes, UsedBytes: 1234},
	}}
	svc := New(mail)
	svc.Allow("reader", "inbox-a", PermRead)
	svc.Allow("manager", "inbox-a", PermManage)

	if _, err := svc.CreateInbox(ctx, Caller{Operator: true}, mailbackend.InboxSpec{Local: "a"}, ""); err != nil {
		t.Fatal(err)
	}
	if mail.lastSpec.QuotaBytes != DefaultStorageQuotaBytes {
		t.Fatalf("default quota = %d, want %d", mail.lastSpec.QuotaBytes, DefaultStorageQuotaBytes)
	}
	if _, err := svc.CreateInbox(ctx, Caller{Operator: true}, mailbackend.InboxSpec{Local: "b", QuotaBytes: 4096}, ""); err != nil {
		t.Fatal(err)
	}
	if mail.lastSpec.QuotaBytes != 4096 {
		t.Fatalf("explicit quota = %d, want 4096", mail.lastSpec.QuotaBytes)
	}
	if _, err := svc.CreateInbox(ctx, Caller{Operator: true}, mailbackend.InboxSpec{Local: "c", QuotaBytes: -1}, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative quota err = %v", err)
	}

	// Strangers cannot read or set quota.
	if _, err := svc.GetStorageQuota(ctx, Caller{Agent: "stranger"}, "inbox-a"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("stranger get err = %v", err)
	}
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "stranger"}, "inbox-a", LimitOf(1024)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("stranger set err = %v", err)
	}

	// Read grant can inspect quota but cannot change it.
	got, err := svc.GetStorageQuota(ctx, Caller{Agent: "reader"}, "inbox-a")
	if err != nil || got.LimitBytes != LimitOf(DefaultStorageQuotaBytes) || got.UsedBytes != 1234 {
		t.Fatalf("reader get = %+v err %v", got, err)
	}
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "reader"}, "inbox-a", LimitOf(1024)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("reader set err = %v", err)
	}

	// Manage grant and operator can change quota; negative is rejected.
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "manager"}, "inbox-a", LimitOf(-5)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative set err = %v", err)
	}
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "manager"}, "inbox-a", LimitOf(2048)); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.GetStorageQuota(ctx, Caller{Operator: true}, "inbox-a"); got.LimitBytes != LimitOf(2048) {
		t.Fatalf("after manage set = %+v", got)
	}
	// An agent with manage may not clear the cap or raise it above the server default.
	// The operator may do both.
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "manager"}, "inbox-a", Unlimited); !errors.Is(err, ErrForbidden) {
		t.Fatalf("manage clear err = %v", err)
	}
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "manager"}, "inbox-a", LimitOf(DefaultStorageQuotaBytes+1)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("manage raise err = %v", err)
	}
	if got, _ := svc.GetStorageQuota(ctx, Caller{Operator: true}, "inbox-a"); got.LimitBytes != LimitOf(2048) {
		t.Fatalf("refused set changed the cap: %+v", got)
	}
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "manager"}, "inbox-a", LimitOf(DefaultStorageQuotaBytes)); err != nil {
		t.Fatalf("manage set to the default: %v", err)
	}
	if err := svc.SetStorageQuota(ctx, Caller{Operator: true}, "inbox-a", LimitOf(DefaultStorageQuotaBytes*10)); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetStorageQuota(ctx, Caller{Operator: true}, "inbox-a", Unlimited); err != nil {
		t.Fatal(err)
	}
	// With no default cap, nothing an agent sets is above it.
	if err := svc.SetDefaultStorageQuota(Unlimited); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "manager"}, "inbox-a", LimitOf(DefaultStorageQuotaBytes*10)); err != nil {
		t.Fatalf("manage set without a default: %v", err)
	}
	if err := svc.SetDefaultStorageQuota(LimitOf(DefaultStorageQuotaBytes)); err != nil {
		t.Fatal(err)
	}
	// Manage on inbox-a cannot touch inbox-b.
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "manager"}, "inbox-b", LimitOf(2048)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cross-inbox set err = %v", err)
	}
	// Backends without QuotaBackend return ErrUnsupported.
	plain := New(&fakeMail{})
	if _, err := plain.GetStorageQuota(ctx, Caller{Operator: true}, "inbox-a"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("unsupported get err = %v", err)
	}
	if err := plain.SetStorageQuota(ctx, Caller{Operator: true}, "inbox-a", LimitOf(1024)); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("unsupported set err = %v", err)
	}
}

// A storage cap of 0 bytes is refused, for the operator too, and leaves the cap as it was:
// 0 never clears a cap. Unlimited clears it, and reads back as Unlimited.
func TestStorageQuotaZeroIsRefusedAndUnlimitedClears(t *testing.T) {
	ctx := context.Background()
	mail := &quotaMail{quotas: map[string]mailbackend.StorageQuota{"inbox-a": {LimitBytes: 2048}}}
	svc := New(mail)
	svc.Allow("manager", "inbox-a", PermManage)
	for _, caller := range []Caller{{Operator: true}, {Agent: "manager"}} {
		for _, limit := range []Limit{LimitOf(0), {}} {
			if err := svc.SetStorageQuota(ctx, caller, "inbox-a", limit); !errors.Is(err, ErrInvalid) {
				t.Fatalf("%+v set %v err = %v", caller, limit, err)
			}
		}
	}
	if got := mail.quotas["inbox-a"].LimitBytes; got != 2048 {
		t.Fatalf("a refused 0 changed the cap to %d", got)
	}
	if err := svc.SetStorageQuota(ctx, Caller{Operator: true}, "inbox-a", Unlimited); err != nil {
		t.Fatal(err)
	}
	if got := mail.quotas["inbox-a"].LimitBytes; got != 0 {
		t.Fatalf("unlimited sent %d to the mail server, want 0", got)
	}
	got, err := svc.GetStorageQuota(ctx, Caller{Operator: true}, "inbox-a")
	if err != nil || !got.LimitBytes.IsUnlimited() {
		t.Fatalf("after unlimited = %+v err %v", got, err)
	}
}

// The default cap for new inboxes: 0 is refused and keeps the default, so new inboxes keep a
// cap. Unlimited gives new inboxes no cap and lets an agent clear one.
func TestDefaultStorageQuotaZeroAndUnlimited(t *testing.T) {
	ctx := context.Background()
	mail := &quotaMail{}
	svc := New(mail)
	svc.Allow("manager", "inbox-a", PermManage)
	for _, limit := range []Limit{LimitOf(0), {}, LimitOf(-1)} {
		if err := svc.SetDefaultStorageQuota(limit); !errors.Is(err, ErrInvalid) {
			t.Fatalf("default %v err = %v", limit, err)
		}
	}
	if _, err := svc.CreateInbox(ctx, Caller{Operator: true}, mailbackend.InboxSpec{Local: "a"}, ""); err != nil {
		t.Fatal(err)
	}
	if mail.lastSpec.QuotaBytes != DefaultStorageQuotaBytes {
		t.Fatalf("after a refused 0 the default is %d, want %d", mail.lastSpec.QuotaBytes, DefaultStorageQuotaBytes)
	}
	if me, err := svc.WhoAmI(ctx, Caller{Operator: true}); err != nil || me.StorageQuotaBytes != LimitOf(DefaultStorageQuotaBytes) {
		t.Fatalf("me %+v err %v", me, err)
	}
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "manager"}, "inbox-a", Unlimited); !errors.Is(err, ErrForbidden) {
		t.Fatalf("agent clear under a default err = %v", err)
	}

	if err := svc.SetDefaultStorageQuota(Unlimited); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateInbox(ctx, Caller{Operator: true}, mailbackend.InboxSpec{Local: "b"}, ""); err != nil {
		t.Fatal(err)
	}
	if mail.lastSpec.QuotaBytes != 0 {
		t.Fatalf("with no default cap a new inbox got %d", mail.lastSpec.QuotaBytes)
	}
	if me, err := svc.WhoAmI(ctx, Caller{Operator: true}); err != nil || !me.StorageQuotaBytes.IsUnlimited() {
		t.Fatalf("me %+v err %v", me, err)
	}
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "manager"}, "inbox-a", Unlimited); err != nil {
		t.Fatalf("agent clear with no default: %v", err)
	}
}

func TestLimitParseAndJSON(t *testing.T) {
	for raw, want := range map[string]Limit{"0": LimitOf(0), "25": LimitOf(25), "unlimited": Unlimited, " Unlimited ": Unlimited} {
		got, err := ParseLimit(raw)
		if err != nil || got != want {
			t.Fatalf("ParseLimit(%q) = %v, %v", raw, got, err)
		}
	}
	// Nothing unknown or empty becomes no limit.
	for _, raw := range []string{"", " ", "-1", "abc", "unlimitedd", "1.5", "none"} {
		if got, err := ParseLimit(raw); !errors.Is(err, ErrInvalid) || got.IsUnlimited() {
			t.Fatalf("ParseLimit(%q) = %v, %v", raw, got, err)
		}
	}
	for in, want := range map[string]Limit{`0`: LimitOf(0), `7`: LimitOf(7), `"unlimited"`: Unlimited} {
		var got Limit
		if err := json.Unmarshal([]byte(in), &got); err != nil || got != want {
			t.Fatalf("unmarshal %s = %v, %v", in, got, err)
		}
		out, err := json.Marshal(got)
		if err != nil || string(out) != in {
			t.Fatalf("marshal %v = %s, %v", got, out, err)
		}
	}
	for _, in := range []string{`null`, `""`, `"0"`, `"Unlimited"`, `"none"`, `-1`, `1.5`, `true`, `{}`} {
		got := LimitOf(3)
		if err := json.Unmarshal([]byte(in), &got); err == nil || got.IsUnlimited() {
			t.Fatalf("unmarshal %s = %v, %v", in, got, err)
		}
	}
}

func TestSettingTheSameStorageCapWritesNoAuditRow(t *testing.T) {
	ctx := context.Background()
	mail := &quotaMail{quotas: map[string]mailbackend.StorageQuota{"inbox-a": {}, "inbox-b": {LimitBytes: 2048}}}
	svc := New(mail)
	if err := svc.SetDefaultStorageQuota(Unlimited); err != nil {
		t.Fatal(err)
	}
	svc.Allow("manager", "inbox-a", PermManage)
	for i, step := range []struct {
		limit Limit
		rows  int
	}{{Unlimited, 0}, {LimitOf(2048), 1}, {LimitOf(2048), 1}, {LimitOf(4096), 2}, {Unlimited, 3}, {Unlimited, 3}} {
		if err := svc.SetStorageQuota(ctx, Caller{Agent: "manager"}, "inbox-a", step.limit); err != nil {
			t.Fatal(err)
		}
		rows, _, err := svc.Audit(ctx, Caller{Operator: true}, 0, mailbackend.MaxLimit)
		if err != nil || len(rows) != step.rows {
			t.Fatalf("step %d: %d rows err %v, want %d", i, len(rows), err, step.rows)
		}
	}
	// The grant is checked first, on this inbox, also when the call would change nothing.
	if err := svc.SetStorageQuota(ctx, Caller{Agent: "manager"}, "inbox-b", LimitOf(2048)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a cap on another inbox: err %v", err)
	}
}
