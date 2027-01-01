// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

func TestApplySendLimitsFromEnv(t *testing.T) {
	svc := service.New(&stubWorkerMail{})
	env := map[string]string{
		"INBAI_QUOTA_INBOX_DAILY":         "2",
		"INBAI_QUOTA_DOMAIN_DAILY":        "2",
		"INBAI_QUOTA_WORKSPACE_DAILY":     "1",
		"INBAI_RATE_RECIPIENT_PER_MINUTE": "2",
	}
	if err := applySendLimits(svc, func(k string) string { return env[k] }); err != nil {
		t.Fatal(err)
	}
	msg := mailbackend.Outbound{AccountID: "a", From: "a@one.test", To: "x@two.test", Subject: "hi"}
	if _, err := svc.Deliver(context.Background(), service.Caller{Operator: true}, msg, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Deliver(context.Background(), service.Caller{Operator: true}, msg, ""); !errors.Is(err, service.ErrQuota) {
		t.Fatalf("second send err %v", err)
	}
	if err := applySendLimits(svc, func(k string) string {
		if k == "INBAI_RATE_RECIPIENT_PER_MINUTE" {
			return "-1"
		}
		return ""
	}); err == nil {
		t.Fatal("expected error for negative rate limit")
	}
	if err := applySendLimits(svc, func(k string) string {
		if k == "INBAI_STORAGE_QUOTA_BYTES" {
			return "-10"
		}
		return ""
	}); err == nil {
		t.Fatal("expected error for negative storage quota")
	}
	for name, value := range map[string]string{"INBAI_AGENT_INBOX_LIMIT": "-1", "INBAI_OWNER_SENDS": "maybe"} {
		if err := applySendLimits(svc, func(k string) string {
			if k == name {
				return value
			}
			return ""
		}); err == nil {
			t.Fatalf("expected error for %s=%s", name, value)
		}
	}
}

func TestApplyOwnerSettingsFromEnv(t *testing.T) {
	svc := service.New(&stubWorkerMail{})
	env := map[string]string{"INBAI_AGENT_INBOX_LIMIT": "1", "INBAI_OWNER_SENDS": "false"}
	if err := applySendLimits(svc, func(k string) string { return env[k] }); err != nil {
		t.Fatal(err)
	}
	ada := service.Caller{Agent: "ada"}
	if err := svc.Grant(context.Background(), service.Caller{Operator: true}, anyAgent{}, "ada", "*", service.PermCreate); err != nil {
		t.Fatal(err)
	}
	me, err := svc.WhoAmI(context.Background(), ada)
	if err != nil || me.InboxLimit != 1 || !me.CreateInboxes {
		t.Fatalf("me %+v err %v", me, err)
	}
	id, err := svc.CreateInbox(context.Background(), ada, mailbackend.InboxSpec{Local: "ada-box"}, "")
	if err != nil {
		t.Fatal(err)
	}
	inboxes, _, err := svc.ListInboxes(context.Background(), ada, "", mailbackend.Page{})
	if err != nil || len(inboxes) != 1 || inboxes[0].ID != id.ID {
		t.Fatalf("inboxes %+v err %v", inboxes, err)
	}
	for _, perm := range inboxes[0].Permissions {
		if perm == service.PermSend || perm == service.PermReply {
			t.Fatalf("owner got %s with INBAI_OWNER_SENDS=false: %v", perm, inboxes[0].Permissions)
		}
	}
	if _, err := svc.CreateInbox(context.Background(), ada, mailbackend.InboxSpec{Local: "ada-two"}, ""); !errors.Is(err, service.ErrQuota) {
		t.Fatalf("second create err %v", err)
	}
}

var sendLimitNames = []string{
	"INBAI_QUOTA_INBOX_DAILY",
	"INBAI_QUOTA_DOMAIN_DAILY",
	"INBAI_QUOTA_WORKSPACE_DAILY",
	"INBAI_RATE_RECIPIENT_PER_MINUTE",
}

func envOf(env map[string]string) func(string) string {
	return func(k string) string { return env[k] }
}

func sendTo(svc *service.Service, rcpt string) error {
	msg := mailbackend.Outbound{AccountID: "a", From: "a@one.test", To: rcpt, Subject: "hi"}
	_, err := svc.Deliver(context.Background(), service.Caller{Operator: true}, msg, "")
	return err
}

// sameMinute runs a case that counts sends in one UTC minute. The per-minute counter
// resets on the minute, so a case that crossed a minute boundary runs once more.
func sameMinute(t *testing.T, run func() error) {
	t.Helper()
	var err error
	for range 2 {
		start := time.Now().UTC().Format("15:04")
		err = run()
		if time.Now().UTC().Format("15:04") == start {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestSendLimitsAcceptUnlimited(t *testing.T) {
	for _, name := range sendLimitNames {
		for _, value := range []string{"unlimited", "Unlimited", "UNLIMITED", "  unlimited  "} {
			svc := service.New(&stubWorkerMail{})
			if err := applySendLimits(svc, envOf(map[string]string{name: value})); err != nil {
				t.Fatalf("%s=%q: %v", name, value, err)
			}
		}
	}
	svc := service.New(&stubWorkerMail{})
	if err := applySendLimits(svc, envOf(map[string]string{
		"INBAI_QUOTA_INBOX_DAILY": "unlimited", "INBAI_QUOTA_DOMAIN_DAILY": " Unlimited ",
	})); err != nil {
		t.Fatal(err)
	}
	me, err := svc.WhoAmI(context.Background(), service.Caller{Operator: true})
	if err != nil || me.InboxDaily != math.MaxInt32 || me.DomainDaily != math.MaxInt32 {
		t.Fatalf("me %+v err %v", me, err)
	}
}

func TestUnlimitedSendsPassEveryDefault(t *testing.T) {
	svc := service.New(&stubWorkerMail{})
	env := map[string]string{}
	for _, name := range sendLimitNames {
		env[name] = "unlimited"
	}
	if err := applySendLimits(svc, envOf(env)); err != nil {
		t.Fatal(err)
	}
	// More than the workspace default, so every one of the four limits would have stopped it.
	// The per-minute default is the first to bite (at 61), then inbox (501), domain (5001), workspace (20001).
	for i := range service.DefaultWorkspaceDaily + 1 {
		if err := sendTo(svc, "x@two.test"); err != nil {
			t.Fatalf("send %d: %v", i+1, err)
		}
	}
}

func TestSendDefaults(t *testing.T) {
	sameMinute(t, func() error {
		svc := service.New(&stubWorkerMail{})
		if err := applySendLimits(svc, envOf(nil)); err != nil {
			return err
		}
		// The old inbox default was 50, so send 51 is the first that only the new default allows.
		for i := range 60 {
			if err := sendTo(svc, "x@two.test"); err != nil {
				return fmt.Errorf("send %d: %w", i+1, err)
			}
		}
		// The per-minute default is 60, so send 61 to the same recipient domain stops.
		if err := sendTo(svc, "y@two.test"); !errors.Is(err, service.ErrQuota) {
			return fmt.Errorf("send 61 err %v", err)
		}
		return nil
	})
}

func TestSendLimitZeroRefusesEverySend(t *testing.T) {
	for _, name := range sendLimitNames {
		svc := service.New(&stubWorkerMail{})
		if err := applySendLimits(svc, envOf(map[string]string{name: "0"})); err != nil {
			t.Fatal(err)
		}
		if err := sendTo(svc, "x@two.test"); !errors.Is(err, service.ErrQuota) {
			t.Fatalf("%s=0 first send err %v", name, err)
		}
	}
}

func TestBadSendLimitNamesBothForms(t *testing.T) {
	for _, name := range sendLimitNames {
		for _, value := range []string{"-1", "abc", "unlimitedd"} {
			err := applySendLimits(service.New(&stubWorkerMail{}), envOf(map[string]string{name: value}))
			want := name + " must be a non-negative integer or unlimited"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("%s=%q err %v, want %q", name, value, err, want)
			}
		}
	}
}

// The agent inbox limit and the storage cap take the word unlimited, like the send limits.
func TestOtherLimitsAcceptUnlimited(t *testing.T) {
	svc := service.New(&stubWorkerMail{})
	env := map[string]string{"INBAI_AGENT_INBOX_LIMIT": "unlimited", "INBAI_STORAGE_QUOTA_BYTES": "Unlimited"}
	if err := applySendLimits(svc, envOf(env)); err != nil {
		t.Fatal(err)
	}
	me, err := svc.WhoAmI(context.Background(), service.Caller{Operator: true})
	if err != nil {
		t.Fatal(err)
	}
	if !me.StorageQuotaBytes.IsUnlimited() {
		t.Fatalf("storage %v, want unlimited", me.StorageQuotaBytes)
	}
	if err := svc.Grant(context.Background(), service.Caller{Operator: true}, anyAgent{}, "ada", "*", service.PermCreate); err != nil {
		t.Fatal(err)
	}
	if me, err := svc.WhoAmI(context.Background(), service.Caller{Agent: "ada"}); err != nil || me.InboxLimit != service.UnlimitedInboxes {
		t.Fatalf("inbox limit %d err %v", me.InboxLimit, err)
	}
	for i := range service.DefaultInboxLimit + 2 {
		if _, err := svc.CreateInbox(context.Background(), service.Caller{Agent: "ada"}, mailbackend.InboxSpec{Local: fmt.Sprintf("ada-%d", i)}, ""); err != nil {
			t.Fatalf("create %d with no inbox limit: %v", i, err)
		}
	}
}

// Nothing unknown becomes no limit: a bad value stops inbaid and names both forms.
func TestBadOtherLimitsNameBothForms(t *testing.T) {
	for name, want := range map[string]string{
		"INBAI_AGENT_INBOX_LIMIT":   "INBAI_AGENT_INBOX_LIMIT must be a non-negative integer or unlimited",
		"INBAI_STORAGE_QUOTA_BYTES": "INBAI_STORAGE_QUOTA_BYTES must be a whole number of bytes from 1, or unlimited",
	} {
		for _, value := range []string{"-1", "abc", "unlimitedd", "none"} {
			err := applySendLimits(service.New(&stubWorkerMail{}), envOf(map[string]string{name: value}))
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("%s=%q err %v, want %q", name, value, err, want)
			}
		}
	}
}

// anyAgent knows every agent name, for tests that grant as setup.
type anyAgent struct{}

func (anyAgent) Create(string, bool) (string, string, error) { return "id", "secret", nil }
func (anyAgent) Suspend(string) (bool, error)                { return true, nil }
func (anyAgent) Resume(string) (bool, error)                 { return true, nil }
func (anyAgent) Exists(string) (bool, error)                 { return true, nil }
func (anyAgent) Forget(string) error                         { return nil }

// TestZeroOtherLimits pins what the install guide says: INBAI_AGENT_INBOX_LIMIT=0 lets agents
// create no inbox, and INBAI_STORAGE_QUOTA_BYTES=0 stops inbaid with a message that says to
// write unlimited.
func TestZeroOtherLimits(t *testing.T) {
	err := applySendLimits(service.New(&stubWorkerMail{}), envOf(map[string]string{"INBAI_STORAGE_QUOTA_BYTES": "0"}))
	if err == nil || !strings.Contains(err.Error(), "INBAI_STORAGE_QUOTA_BYTES=unlimited") {
		t.Fatalf("INBAI_STORAGE_QUOTA_BYTES=0 err %v", err)
	}
	svc := service.New(&stubWorkerMail{})
	if err := applySendLimits(svc, envOf(map[string]string{"INBAI_AGENT_INBOX_LIMIT": "0"})); err != nil {
		t.Fatal(err)
	}
	if err := svc.Grant(context.Background(), service.Caller{Operator: true}, anyAgent{}, "ada", "*", service.PermCreate); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateInbox(context.Background(), service.Caller{Agent: "ada"}, mailbackend.InboxSpec{Local: "ada-box"}, ""); !errors.Is(err, service.ErrQuota) {
		t.Fatalf("create with limit 0: %v", err)
	}
}
