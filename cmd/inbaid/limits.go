// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/keystonelabs-hub/inbai/internal/service"
)

func applySendLimits(svc *service.Service, getenv func(string) string) error {
	if getenv == nil {
		return nil
	}
	inbox, err := parseSendLimit(getenv, "INBAI_QUOTA_INBOX_DAILY", service.DefaultInboxDaily)
	if err != nil {
		return err
	}
	domain, err := parseSendLimit(getenv, "INBAI_QUOTA_DOMAIN_DAILY", service.DefaultDomainDaily)
	if err != nil {
		return err
	}
	workspace, err := parseSendLimit(getenv, "INBAI_QUOTA_WORKSPACE_DAILY", service.DefaultWorkspaceDaily)
	if err != nil {
		return err
	}
	rcpt, err := parseSendLimit(getenv, "INBAI_RATE_RECIPIENT_PER_MINUTE", service.DefaultRecipientPerMinute)
	if err != nil {
		return err
	}
	storage, err := parseInt64Limit(getenv, "INBAI_STORAGE_QUOTA_BYTES", service.DefaultStorageQuotaBytes)
	if err != nil {
		return err
	}
	owned, err := parseLimit(getenv, "INBAI_AGENT_INBOX_LIMIT", service.DefaultInboxLimit)
	if err != nil {
		return err
	}
	ownerSends := true
	if raw := strings.TrimSpace(getenv("INBAI_OWNER_SENDS")); raw != "" {
		ownerSends, err = strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("INBAI_OWNER_SENDS must be true or false")
		}
	}
	svc.SetSendLimits(inbox, domain, workspace, rcpt)
	svc.SetDefaultStorageQuota(storage)
	svc.SetInboxLimit(owned)
	svc.SetOwnerSends(ownerSends)
	return nil
}

// unlimitedSends is what the word unlimited means for a send limit. The counter column
// in PostgreSQL is a 32-bit integer, so this is the largest number it can hold.
const unlimitedSends = math.MaxInt32

// parseSendLimit reads a send limit. It takes a whole number from 0 up, or the word unlimited.
func parseSendLimit(getenv func(string) string, name string, fallback int) (int, error) {
	raw := strings.TrimSpace(getenv(name))
	if strings.EqualFold(raw, "unlimited") {
		return unlimitedSends, nil
	}
	n, err := parseLimit(getenv, name, fallback)
	if err != nil {
		return 0, fmt.Errorf("%s must be a non-negative integer or unlimited", name)
	}
	return n, nil
}

func parseLimit(getenv func(string) string, name string, fallback int) (int, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", name)
	}
	return n, nil
}

func parseInt64Limit(getenv func(string) string, name string, fallback int64) (int64, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", name)
	}
	return n, nil
}
