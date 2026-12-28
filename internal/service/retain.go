// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

const retentionServer = "server"

// MaxRetentionDays is the longest period, about 100 years. Without a maximum, a very large
// number of days gives a date that does not fit, and new mail would count as old.
const MaxRetentionDays = 36500

// SetRetention stores how many days an inbox keeps mail.
// An empty inbox sets the server default. Zero keeps mail, and days above MaxRetentionDays are
// ErrInvalid. Only an operator may do this.
// A named inbox the mail server does not have is ErrNotFound.
func (s *Service) SetRetention(ctx context.Context, caller Caller, inbox string, days int) error {
	if !caller.Operator {
		return ErrForbidden
	}
	if days < 0 || days > MaxRetentionDays {
		return fmt.Errorf("%w: retention days must be from 0 to %d", ErrInvalid, MaxRetentionDays)
	}
	if inbox != "" {
		if err := s.inboxExists(ctx, inbox); err != nil {
			return err
		}
	}
	scope := retentionScope(inbox)
	if s.db != nil {
		if err := s.db.SaveRetention(ctx, scope, days); err != nil {
			return err
		}
	} else {
		s.mu.Lock()
		if s.keep == nil {
			s.keep = map[string]int{}
		}
		s.keep[scope] = days
		s.mu.Unlock()
	}
	target := scope
	return s.record(ctx, caller, "retention.set", fmt.Sprintf("%s %d", target, days))
}

// RetentionDays returns the days stored for an inbox, or the server default when the inbox has no row.
// set reports whether a row exists for that scope.
func (s *Service) RetentionDays(caller Caller, inbox string) (int, bool, error) {
	if !caller.Operator {
		return 0, false, ErrForbidden
	}
	return s.policy(context.Background(), retentionScope(inbox))
}

// Sweep deletes mail older than the retention period. fallback is the server period when none is stored.
// Zero keeps mail, and a longer period than MaxRetentionDays, from a config file or an earlier
// version, counts as MaxRetentionDays. A message with no received time is kept. An inbox deleted during the sweep is skipped.
// A failure on one inbox does not stop the others. Sweep returns every failure, each naming its
// inbox, with the number of messages it deleted. The number and the audit rows cover an inbox
// that failed halfway too. A message that is gone when it is deleted fails its inbox, and the
// error is not mailbackend.ErrNotFound, because the caller named no message. When the inbox list cannot be read to its end, it sweeps the inboxes
// it did read. It stops early when ctx ends and when it cannot read the store.
// A run that ctx ended saves the last inbox it finished, so the next run begins with the inbox
// it stopped in, which then has the whole run. When the run finished none, it saves the inbox
// it stopped in, so the next run begins after that one. No inbox therefore keeps another
// waiting for ever.
// Only an operator may run it.
func (s *Service) Sweep(ctx context.Context, caller Caller, fallback int) (int, error) {
	if !caller.Operator {
		return 0, ErrForbidden
	}
	if fallback < 0 {
		return 0, fmt.Errorf("%w: retention days must be zero or greater", ErrInvalid)
	}
	serverDays, set, err := s.policy(ctx, retentionServer)
	if err != nil {
		return 0, err
	}
	if !set {
		serverDays = fallback
	}
	if serverDays == 0 && !s.hasInboxRetention(ctx) {
		return 0, nil
	}
	place, err := s.sweptUntil(ctx)
	if err != nil {
		return 0, err
	}
	var errs []error
	inboxes, err := s.inboxesAfter(ctx, place)
	if err != nil {
		errs = append(errs, err)
	}
	deleted, last := 0, ""
	for _, inbox := range inboxes {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		days, ok, err := s.policy(ctx, retentionScope(inbox))
		if err != nil {
			errs = append(errs, err)
			break
		}
		if !ok {
			days = serverDays
		}
		if days <= 0 {
			continue
		}
		n, err := s.expire(ctx, inbox, s.now().UTC().AddDate(0, 0, -min(days, MaxRetentionDays)))
		deleted += n
		if errors.Is(err, mailbackend.ErrNoInbox) {
			// The inbox was deleted after the list was read. Nothing is left to sweep there.
			err = nil
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("inbox %s: %w", inbox, err))
		}
		if n > 0 {
			// The messages are gone, so the row is written also when ctx has ended.
			if err := s.record(context.WithoutCancel(ctx), caller, "retention", fmt.Sprintf("%s %d", inbox, n)); err != nil {
				errs = append(errs, err)
				break
			}
		}
		if err != nil && ctx.Err() != nil {
			last = cmp.Or(last, inbox)
			break
		}
		last = inbox
	}
	if ctx.Err() != nil && last != "" {
		if err := s.saveSweptUntil(context.WithoutCancel(ctx), last); err != nil {
			errs = append(errs, err)
		}
	}
	return deleted, errors.Join(errs...)
}

// inboxesAfter returns the ids of all inboxes in order, beginning with the first one after
// place and ending with place. That inbox may be gone. With an error it returns the ids
// it read before that.
func (s *Service) inboxesAfter(ctx context.Context, place string) ([]string, error) {
	var ids []string
	var failed error
	for after := ""; ; {
		accounts, next, err := s.mail.ListInboxes(ctx, mailbackend.Page{After: after, Limit: mailbackend.MaxLimit})
		if err != nil {
			failed = err
			break
		}
		for _, account := range accounts {
			ids = append(ids, account.ID)
		}
		if next == "" || next == after {
			break
		}
		after = next
	}
	slices.Sort(ids)
	first, found := slices.BinarySearch(ids, place)
	if found {
		first++
	}
	return append(ids[first:len(ids):len(ids)], ids[:first]...), failed
}

// sweptUntil returns the inbox after which the next sweep begins, or an empty string.
// Without a database it is forgotten when the process ends.
func (s *Service) sweptUntil(ctx context.Context) (string, error) {
	if s.db != nil {
		return s.db.RetentionPosition(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.swept, nil
}

func (s *Service) saveSweptUntil(ctx context.Context, inbox string) error {
	if s.db != nil {
		return s.db.SaveRetentionPosition(ctx, inbox)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.swept = inbox
	return nil
}

// expire deletes the messages received before cutoff. It returns how many it deleted, also with an error.
// It deletes page by page, so a run that is stopped in a large inbox leaves less for the next one.
func (s *Service) expire(ctx context.Context, accountID string, cutoff time.Time) (int, error) {
	list := s.mail.List
	if old, ok := s.mail.(mailbackend.OldLister); ok {
		list = func(ctx context.Context, account string, page mailbackend.Page) ([]mailbackend.Message, string, error) {
			return old.ListBefore(ctx, account, cutoff, page)
		}
	}
	deleted, after := 0, ""
	messages, next, err := list(ctx, accountID, mailbackend.Page{Limit: mailbackend.MaxLimit})
	if err != nil {
		return 0, err
	}
	for {
		var following []mailbackend.Message
		var cursor string
		more := next != "" && next != after
		if more {
			// The next page begins after the last message of this one, so it is read while
			// that message is still there.
			following, cursor, err = list(ctx, accountID, mailbackend.Page{After: next, Limit: mailbackend.MaxLimit})
			if err != nil {
				return deleted, err
			}
		}
		for _, message := range messages {
			if message.ReceivedAt.IsZero() || !message.ReceivedAt.Before(cutoff) {
				continue
			}
			if err := s.mail.Delete(ctx, accountID, message.ID); err != nil {
				if errors.Is(err, mailbackend.ErrNotFound) {
					// The caller asked for a sweep and named no message, so this is not theirs
					// to correct. Only the text is kept.
					err = errors.New(err.Error())
				}
				return deleted, err
			}
			deleted++
		}
		if !more {
			return deleted, nil
		}
		messages, after, next = following, next, cursor
	}
}

func (s *Service) hasInboxRetention(ctx context.Context) bool {
	if s.db != nil {
		rows, err := s.db.ListRetention(ctx)
		if err != nil {
			return true
		}
		for _, row := range rows {
			if row.Scope != retentionServer && row.Days > 0 {
				return true
			}
		}
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for scope, days := range s.keep {
		if scope != retentionServer && days > 0 {
			return true
		}
	}
	return false
}

func (s *Service) policy(ctx context.Context, scope string) (int, bool, error) {
	if s.db != nil {
		return s.db.Retention(ctx, scope)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	days, ok := s.keep[scope]
	return days, ok, nil
}

func retentionScope(inbox string) string {
	if inbox == "" {
		return retentionServer
	}
	return "inbox:" + inbox
}
