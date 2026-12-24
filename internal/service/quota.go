// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// ErrUnsupported is returned when the configured mail backend does not support the operation.
var ErrUnsupported = errors.New("not supported by mail backend")

// unlimitedWord is how a caller writes no limit, in JSON, in a variable, and on the command line.
const unlimitedWord = "unlimited"

// Limit is a limit on a count or a size: a whole number, where 0 is zero, or no limit at all.
// The zero Limit is a limit of 0, so a Limit that nobody set allows nothing and never means no
// limit. In JSON it is a number or the string "unlimited".
type Limit struct {
	n         int64
	unlimited bool
}

// Unlimited is no limit.
var Unlimited = Limit{unlimited: true}

// LimitOf is a limit of n. The functions that take a Limit refuse a negative n.
func LimitOf(n int64) Limit { return Limit{n: n} }

// IsUnlimited reports whether l is no limit.
func (l Limit) IsUnlimited() bool { return l.unlimited }

// N is the number of l. It is 0 for Unlimited, so check IsUnlimited first.
func (l Limit) N() int64 { return l.n }

// String is the number, or unlimited.
func (l Limit) String() string {
	if l.unlimited {
		return unlimitedWord
	}
	return strconv.FormatInt(l.n, 10)
}

// ParseLimit reads a whole number from 0 up, or the word unlimited in any letter case.
// Anything else, the empty string included, is an error: it never becomes no limit.
func ParseLimit(raw string) (Limit, error) {
	raw = strings.TrimSpace(raw)
	if strings.EqualFold(raw, unlimitedWord) {
		return Unlimited, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return Limit{}, fmt.Errorf("%w: a limit is a whole number from 0 up, or unlimited", ErrInvalid)
	}
	return LimitOf(n), nil
}

// MarshalJSON writes the number, or the string "unlimited".
func (l Limit) MarshalJSON() ([]byte, error) {
	if l.unlimited {
		return json.Marshal(unlimitedWord)
	}
	return json.Marshal(l.n)
}

// UnmarshalJSON reads a whole number from 0 up, or the string "unlimited". null, any other
// string, a fraction, and a negative number are ErrInvalid.
func (l *Limit) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	var word string
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &word); err != nil || word != unlimitedWord {
			return fmt.Errorf("%w: a limit is a whole number from 0 up, or \"unlimited\"", ErrInvalid)
		}
		*l = Unlimited
		return nil
	}
	n, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil || n < 0 {
		return fmt.Errorf("%w: a limit is a whole number from 0 up, or \"unlimited\"", ErrInvalid)
	}
	*l = LimitOf(n)
	return nil
}

// StorageQuota is the disk storage cap and use of one inbox, in bytes.
type StorageQuota struct {
	LimitBytes Limit `json:"limitBytes"`
	UsedBytes  int64 `json:"usedBytes"`
}

// SetDefaultStorageQuota sets the storage cap applied to new inboxes when the caller does not
// specify one. Unlimited is no default cap. A cap of 0 bytes is ErrInvalid and changes nothing:
// the mail server reads a cap of 0 as no cap, so it cannot hold one.
func (s *Service) SetDefaultStorageQuota(limit Limit) error {
	n, err := storageBytes(limit)
	if err != nil {
		return err
	}
	s.storageQuota = n
	return nil
}

// defaultStorage is the server's default cap for new inboxes as a Limit.
func (s *Service) defaultStorage() Limit {
	if s.storageQuota == 0 {
		return Unlimited
	}
	return LimitOf(s.storageQuota)
}

// storageBytes is limit in the form the mail backend and s.storageQuota take, where 0 is no cap.
// A limit of 0 bytes, or below, is ErrInvalid.
func storageBytes(limit Limit) (int64, error) {
	if limit.IsUnlimited() {
		return 0, nil
	}
	if limit.N() < 1 {
		return 0, fmt.Errorf("%w: a storage cap is 1 byte or more, or unlimited for no cap", ErrInvalid)
	}
	return limit.N(), nil
}

// GetStorageQuota reads the disk storage cap and usage for one inbox.
// An operator, a read grant, or a manage grant on that inbox may read it.
func (s *Service) GetStorageQuota(ctx context.Context, caller Caller, inbox string) (StorageQuota, error) {
	if inbox == "" || strings.ContainsAny(inbox, " \t") {
		return StorageQuota{}, fmt.Errorf("%w: quota needs an inbox", ErrInvalid)
	}
	if err := s.permitAllowlistRead(ctx, caller, inbox); err != nil {
		return StorageQuota{}, err
	}
	qb, ok := s.mail.(mailbackend.QuotaBackend)
	if !ok {
		return StorageQuota{}, ErrUnsupported
	}
	q, err := qb.GetStorageQuota(ctx, inbox)
	if err != nil {
		return StorageQuota{}, err
	}
	// The mail server reports no cap as 0.
	limit := LimitOf(q.LimitBytes)
	if q.LimitBytes <= 0 {
		limit = Unlimited
	}
	return StorageQuota{LimitBytes: limit, UsedBytes: q.UsedBytes}, nil
}

// SetStorageQuota sets or clears the disk storage cap for one inbox. Unlimited clears the cap.
// A cap of 0 bytes is ErrInvalid. An operator or an agent with manage on that inbox may set it.
// An agent may not clear the cap or raise it above the server default for new inboxes: that is
// ErrForbidden. When the server has no default cap, an agent may set any cap and may clear it.
func (s *Service) SetStorageQuota(ctx context.Context, caller Caller, inbox string, limit Limit) error {
	if inbox == "" || strings.ContainsAny(inbox, " \t") {
		return fmt.Errorf("%w: quota needs an inbox", ErrInvalid)
	}
	limitBytes, err := storageBytes(limit)
	if err != nil {
		return err
	}
	if err := s.permitManage(ctx, caller, inbox); err != nil {
		return err
	}
	if !s.quotaAllowed(caller, limitBytes) {
		return fmt.Errorf("%w: an agent may set a storage cap from 1 to the server default of %d bytes, and may not clear it", ErrForbidden, s.storageQuota)
	}
	qb, ok := s.mail.(mailbackend.QuotaBackend)
	if !ok {
		return ErrUnsupported
	}
	// A cap that is already so needs no change and no audit row. When the read fails, the write
	// below decides the answer.
	if now, err := qb.GetStorageQuota(ctx, inbox); err == nil && max(now.LimitBytes, 0) == limitBytes {
		return nil
	}
	if err := qb.SetStorageQuota(ctx, inbox, limitBytes); err != nil {
		return err
	}
	return s.record(context.WithoutCancel(ctx), caller, "quota.set", inbox)
}
