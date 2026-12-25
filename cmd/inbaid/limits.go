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
	storage, err := parseStorageLimit(getenv, "INBAI_STORAGE_QUOTA_BYTES", service.DefaultStorageQuotaBytes)
	if err != nil {
		return err
	}
	owned, err := parseCountLimit(getenv, "INBAI_AGENT_INBOX_LIMIT", service.DefaultInboxLimit, service.UnlimitedInboxes)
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
	if err := svc.SetDefaultStorageQuota(storage); err != nil {
		return err
	}
	svc.SetSendLimits(inbox, domain, workspace, rcpt)
	svc.SetInboxLimit(owned)
	svc.SetOwnerSends(ownerSends)
	return nil
}

// unlimitedSends is what the word unlimited means for a send limit. The counter column
// in PostgreSQL is a 32-bit integer, so this is the largest number it can hold.
const unlimitedSends = math.MaxInt32

// parseSendLimit reads a send limit. It takes a whole number from 0 up, or the word unlimited.
func parseSendLimit(getenv func(string) string, name string, fallback int) (int, error) {
	return parseCountLimit(getenv, name, fallback, unlimitedSends)
}

// parseCountLimit reads a limit on a count: a whole number from 0 up, where 0 is zero, or the
// word unlimited, which is the number unlimited. Empty is fallback.
func parseCountLimit(getenv func(string) string, name string, fallback, unlimited int) (int, error) {
	raw := strings.TrimSpace(getenv(name))
	if strings.EqualFold(raw, "unlimited") {
		return unlimited, nil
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

// parseDays reads how many days something is kept: a whole number from 0 up to
// service.MaxRetentionDays. Empty is fallback.
func parseDays(getenv func(string) string, name string, fallback int) (int, error) {
	n, err := parseLimit(getenv, name, fallback)
	if err != nil || n > service.MaxRetentionDays {
		return 0, fmt.Errorf("%s must be a whole number of days from 0 to %d", name, service.MaxRetentionDays)
	}
	return n, nil
}

// parseStorageLimit reads a storage cap in bytes: a whole number from 1 up, or the word
// unlimited for no cap. Empty is fallback. 0 is refused: it meant no cap before, and the mail
// server cannot hold a cap of 0 bytes.
func parseStorageLimit(getenv func(string) string, name string, fallback int64) (service.Limit, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return service.LimitOf(fallback), nil
	}
	limit, err := service.ParseLimit(raw)
	if err != nil {
		return service.Limit{}, fmt.Errorf("%s must be a whole number of bytes from 1, or unlimited", name)
	}
	if !limit.IsUnlimited() && limit.N() == 0 {
		return service.Limit{}, fmt.Errorf("%s=0 no longer means no cap; write %s=unlimited for no cap, or a number of bytes from 1", name, name)
	}
	return limit, nil
}
