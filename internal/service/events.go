// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// ErrUnavailable is returned when the event log is not configured.
var ErrUnavailable = errorsUnavailable{}

type errorsUnavailable struct{}

func (errorsUnavailable) Error() string { return "event store is not configured" }

// MaxWebhooksPerInbox is how many webhooks one agent may hold on one inbox, disabled ones
// included. Each webhook is one POST per event, so the cap bounds what one agent adds to the
// single delivery loop for one inbox. Ten leaves room for a primary, a fallback, and test
// targets. An operator is not capped.
const MaxWebhooksPerInbox = 10

// errWebhookLimit maps to ErrQuota, which transports answer with 429.
type errWebhookLimit struct{}

func (errWebhookLimit) Error() string {
	return fmt.Sprintf("webhook limit reached: an agent may hold %d webhooks on one inbox; delete one first", MaxWebhooksPerInbox)
}

func (errWebhookLimit) Is(target error) bool { return target == ErrQuota }

// MaxWaitingCalls is how many open calls one agent may have that wait for an event, over all
// inboxes, GET /v1/events and wait_for_message together.
const MaxWaitingCalls = 10

// eventPoll is how often a waiting call asks the feed again. New events reach it this much
// later at most.
const eventPoll = 500 * time.Millisecond

// errWaitLimit maps to ErrQuota, which transports answer with 429.
type errWaitLimit struct{}

func (errWaitLimit) Error() string {
	return fmt.Sprintf("this agent already has %d open waiting calls, the most it may have; wait for one to end, then call again", MaxWaitingCalls)
}

func (errWaitLimit) Is(target error) bool { return target == ErrQuota }

// Suspensions reports whether an agent has been suspended. auth.Directory implements it.
// An error means the state could not be read; the caller must not treat it as not suspended.
type Suspensions interface {
	Suspended(agent string) (bool, error)
}

// SetSuspensions gives the service the same suspension source that verifies tokens, so a
// webhook stops for exactly the agents whose tokens stop. cmd/inbaid passes auth.Directory.
func (s *Service) SetSuspensions(stopped Suspensions) {
	s.stopped = stopped
}

// SetFeed attaches the durable event log. The service becomes the feed's delivery gate,
// so every webhook is checked against the creator's current access before it is sent.
func (s *Service) SetFeed(feed *events.Feed) {
	s.feed = feed
	if feed != nil {
		feed.SetGate(s)
	}
}

// MayDeliver is the check the feed runs before each webhook, and the one Events runs before it
// returns events. A subscription an operator
// created is always delivered. One an agent created is delivered only while that agent is
// not suspended and still holds read on the inbox. A refusal disables the subscription for
// good: a later grant does not turn it back on, and the agent creates a new one.
func (s *Service) MayDeliver(ctx context.Context, agent string, operator bool, inbox string) (bool, string, error) {
	if operator {
		return true, "", nil
	}
	if agent == "" {
		return false, "webhook has no owner", nil
	}
	suspended, err := s.suspended(ctx, agent)
	if err != nil {
		return false, "", err
	}
	if suspended {
		return false, "agent suspended", nil
	}
	ok, err := s.allowed(ctx, Caller{Agent: agent}, inbox, PermRead)
	if err != nil {
		return false, "", err
	}
	if !ok {
		return false, "read grant revoked", nil
	}
	return true, "", nil
}

// suspended reads the source set by SetSuspensions. Without one it reads the database's
// suspension rows, which is what auth.Directory reads when it has a database. With neither
// there is no suspension state, which happens only without a database, and so without a feed.
func (s *Service) suspended(ctx context.Context, agent string) (bool, error) {
	if s.stopped != nil {
		return s.stopped.Suspended(agent)
	}
	if s.db != nil {
		return s.db.AgentSuspended(ctx, agent)
	}
	return false, nil
}

// BindInbox records the address and stores the mailbox's current JMAP state.
func (s *Service) BindInbox(ctx context.Context, inbox, address string) error {
	if s.feed == nil {
		return nil
	}
	if err := s.feed.Remember(ctx, inbox, address); err != nil {
		return err
	}
	if _, ok := s.mail.(mailbackend.Watcher); !ok {
		return nil
	}
	return s.sync(ctx, inbox)
}

// Ingest is the Stalwart hint. It syncs each recipient this server already knows. One that fails
// does not stop the others. The first error is returned after them.
func (s *Service) Ingest(ctx context.Context, recipients []string) (int, error) {
	if s.feed == nil {
		return 0, fmt.Errorf("%w", ErrUnavailable)
	}
	synced := 0
	var failed error
	seen := map[string]struct{}{}
	for _, recipient := range recipients {
		if ctx.Err() != nil {
			return synced, cmp.Or(failed, ctx.Err())
		}
		inbox, ok, err := s.feed.InboxByAddress(ctx, storableText(recipient))
		if err != nil {
			failed = cmp.Or(failed, err)
			continue
		}
		if !ok {
			continue
		}
		if _, dup := seen[inbox]; dup {
			continue
		}
		seen[inbox] = struct{}{}
		if err := s.sync(ctx, inbox); err != nil {
			failed = cmp.Or(failed, err)
			continue
		}
		synced++
	}
	return synced, failed
}

// Notice is one Stalwart webhook event the server knows how to use.
type Notice struct {
	Type    string
	To      []string
	Details string
}

// Observe applies ingest hints and permanent delivery failures.
// A temporary failure does not suppress the recipient. A notice that fails does not stop the
// others. The first error is returned after them, with the counts of what was done.
func (s *Service) Observe(ctx context.Context, notices []Notice) (int, int, error) {
	if s.feed == nil {
		return 0, 0, fmt.Errorf("%w", ErrUnavailable)
	}
	var recipients []string
	var failed error
	suppressed := 0
	for _, notice := range notices {
		switch {
		case strings.HasPrefix(notice.Type, "message-ingest"):
			recipients = append(recipients, notice.To...)
		case notice.Type == "delivery.dsn-perm-fail":
			reason := bounceReason(notice)
			for _, address := range notice.To {
				if ctx.Err() != nil {
					return 0, suppressed, cmp.Or(failed, ctx.Err())
				}
				added, err := s.suppress(ctx, address, reason)
				failed = cmp.Or(failed, err)
				if added {
					suppressed++
				}
			}
		}
	}
	synced, err := s.Ingest(ctx, recipients)
	return synced, suppressed, cmp.Or(failed, err)
}

// suppress puts one bounced address on the suppression list. It reports false when nothing was
// added: the address is listed already, or it is not one that a send can go to.
func (s *Service) suppress(ctx context.Context, raw, reason string) (bool, error) {
	address, err := plainAddress(raw)
	if err != nil {
		return false, nil //nolint:nilerr // no send can go to it, so there is nothing to stop
	}
	_, already, err := s.feed.Suppressed(ctx, address)
	if err != nil || already {
		return false, err
	}
	if err := s.feed.Suppress(ctx, address, reason); err != nil {
		return false, err
	}
	return true, nil
}

// maxBounceReason is the most bytes of a bounce reason that are stored.
const maxBounceReason = 240

// bounceReason is the type of the notice and the server's text, cut between two letters.
func bounceReason(notice Notice) string {
	reason := notice.Type
	if details := strings.TrimSpace(storableText(notice.Details)); details != "" {
		reason += ": " + details
	}
	if len(reason) > maxBounceReason {
		reason = strings.ToValidUTF8(reason[:maxBounceReason], "")
	}
	return reason
}

// storableText removes what PostgreSQL does not take in a text: NUL and bytes that are not UTF-8.
func storableText(text string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\x00", "")
}

// Suppressions returns the hard-bounce list. Only an operator may read it.
func (s *Service) Suppressions(ctx context.Context, caller Caller) ([]store.Suppression, error) {
	if !caller.Operator {
		return nil, ErrForbidden
	}
	if s.feed == nil {
		return nil, fmt.Errorf("%w", ErrUnavailable)
	}
	list, err := s.feed.Suppressions(ctx)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []store.Suppression{}
	}
	return list, nil
}

// Events returns the feed for one inbox after a consumer cursor.
// An agent needs a read grant. The log is not read when the grant is missing. The grant is read
// again right before events are returned, and so is the suspension: a caller that lost access
// while it waited gets ErrForbidden and no events.
// An agent may have MaxWaitingCalls that wait at the same time; the next is ErrQuota. The count
// is kept by this process. An operator is not capped, as with webhooks: it already may do
// everything on this server.
func (s *Service) Events(ctx context.Context, caller Caller, inbox string, after int64, timeout time.Duration) ([]store.Record, error) {
	if err := s.permit(ctx, caller, inbox, PermRead); err != nil {
		return nil, err
	}
	if s.feed == nil {
		return nil, fmt.Errorf("%w", ErrUnavailable)
	}
	if timeout < 0 {
		timeout = 0
	}
	if timeout > 25*time.Second {
		timeout = 25 * time.Second
	}
	deadline := s.now().Add(timeout)
	for waiting := false; ; {
		records, err := s.feed.Since(ctx, inbox, after, 50)
		if err != nil {
			return nil, err
		}
		if len(records) > 0 {
			ok, _, err := s.MayDeliver(ctx, caller.Agent, caller.Operator, inbox)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, ErrForbidden
			}
			return records, nil
		}
		left := deadline.Sub(s.now())
		if left <= 0 {
			return []store.Record{}, nil
		}
		if !waiting && !caller.Operator {
			if !s.startWaiting(caller.Agent) {
				return nil, errWaitLimit{}
			}
			defer s.stopWaiting(caller.Agent)
		}
		waiting = true
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(min(left, eventPoll)):
		}
	}
}

// startWaiting counts one more waiting call of the agent. It reports false, and counts
// nothing, when the agent already has MaxWaitingCalls.
func (s *Service) startWaiting(agent string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting[agent] >= MaxWaitingCalls {
		return false
	}
	s.waiting[agent]++
	return true
}

func (s *Service) stopWaiting(agent string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting[agent]--; s.waiting[agent] <= 0 {
		delete(s.waiting, agent)
	}
}

// EventHead returns the id of the newest event for one inbox, or 0 when it has none.
// A consumer that passes it to Events as after waits for events recorded from now on.
// It needs the same read grant as Events. The log is not read when the grant is missing.
func (s *Service) EventHead(ctx context.Context, caller Caller, inbox string) (int64, error) {
	if err := s.permit(ctx, caller, inbox, PermRead); err != nil {
		return 0, err
	}
	if s.feed == nil {
		return 0, fmt.Errorf("%w", ErrUnavailable)
	}
	return s.feed.Head(ctx, inbox)
}

// SubscribeWebhook registers a signed webhook for one inbox. The subscription records who
// created it. An agent may hold MaxWebhooksPerInbox on one inbox; the next is ErrQuota.
// An inbox the mail server does not have is ErrNotFound.
func (s *Service) SubscribeWebhook(ctx context.Context, caller Caller, inbox, rawURL string) (string, string, error) {
	if err := s.permit(ctx, caller, inbox, PermRead); err != nil {
		return "", "", err
	}
	if s.feed == nil {
		return "", "", fmt.Errorf("%w", ErrUnavailable)
	}
	if err := events.CheckWebhookURL(ctx, rawURL, s.feed.AllowPrivate(), nil); err != nil {
		return "", "", fmt.Errorf("%w: %s", ErrInvalid, err)
	}
	if err := s.inboxExists(ctx, inbox); err != nil {
		return "", "", err
	}
	// MustExist: on PostgreSQL the agent is checked again where the row is written, so a
	// webhook cannot outlive a delete of the agent that runs at the same time.
	sub := store.Subscription{Agent: caller.Agent, Inbox: inbox, URL: rawURL, MustExist: true}
	limit := MaxWebhooksPerInbox
	if caller.Operator {
		sub.Agent, sub.Operator, sub.MustExist, limit = "operator", true, false, 0
	}
	id, secret, err := s.feed.Subscribe(ctx, sub, limit)
	if errors.Is(err, store.ErrSubscriptionLimit) {
		return "", "", errWebhookLimit{}
	}
	if errors.Is(err, store.ErrAgentGone) {
		return "", "", ErrForbidden
	}
	return id, secret, err
}

// Webhook is a subscription as its creator or an operator sees it. The secret is not included.
// Agent is the agent that created it, or "operator". Active is false once a delivery was
// refused because that agent lost read or was suspended; DisabledReason says which.
type Webhook struct {
	ID             string `json:"id"`
	Inbox          string `json:"inbox"`
	URL            string `json:"url"`
	Agent          string `json:"agent"`
	Active         bool   `json:"active"`
	DisabledReason string `json:"disabledReason,omitempty"`
}

// ListWebhooks returns the caller's webhooks on one inbox. An operator sees every webhook.
// An agent sees only those it created, and still sees them after losing read on the inbox,
// so it can delete them. It needs no grant because the list holds nothing from the inbox.
func (s *Service) ListWebhooks(ctx context.Context, caller Caller, inbox string) ([]Webhook, error) {
	if !caller.Operator && caller.Agent == "" {
		return nil, ErrForbidden
	}
	if inbox == "" {
		return nil, fmt.Errorf("%w: inbox is required", ErrInvalid)
	}
	if s.feed == nil {
		return nil, fmt.Errorf("%w", ErrUnavailable)
	}
	subs, err := s.feed.Subscriptions(ctx, inbox)
	if err != nil {
		return nil, err
	}
	out := []Webhook{}
	for _, sub := range subs {
		if !ownsWebhook(caller, sub) {
			continue
		}
		out = append(out, Webhook{
			ID: sub.ID, Inbox: sub.Inbox, URL: sub.URL, Agent: sub.Agent,
			Active: sub.Disabled == "", DisabledReason: sub.Disabled,
		})
	}
	return out, nil
}

// DeleteWebhook removes one webhook and the deliveries still queued for it.
// The agent that created it or an operator may do that. Anyone else gets ErrNotFound,
// so an id does not reveal that another agent's webhook exists.
func (s *Service) DeleteWebhook(ctx context.Context, caller Caller, id string) error {
	if !caller.Operator && caller.Agent == "" {
		return ErrForbidden
	}
	if s.feed == nil {
		return fmt.Errorf("%w", ErrUnavailable)
	}
	sub, ok, err := s.feed.Subscription(ctx, id)
	if err != nil {
		return err
	}
	if !ok || !ownsWebhook(caller, sub) {
		return ErrNotFound
	}
	return s.feed.Unsubscribe(ctx, id)
}

func ownsWebhook(caller Caller, sub store.Subscription) bool {
	if caller.Operator {
		return true
	}
	return !sub.Operator && caller.Agent != "" && sub.Agent == caller.Agent
}

// HasFeed reports whether a durable event log is attached.
func (s *Service) HasFeed() bool {
	return s.feed != nil
}

// Ready pings the event log when one is configured.
func (s *Service) Ready(ctx context.Context) error {
	if s.feed == nil {
		return nil
	}
	return s.feed.Ping(ctx)
}

// Metrics returns Prometheus text for the event feed.
func (s *Service) Metrics() string {
	var appended, posted int64
	if s.feed != nil {
		appended, posted = s.feed.Counters()
	}
	return fmt.Sprintf(`# TYPE inbai_events_appended_total counter
inbai_events_appended_total %d
# TYPE inbai_webhooks_delivered_total counter
inbai_webhooks_delivered_total %d
`, appended, posted)
}

func (s *Service) sync(ctx context.Context, inbox string) error {
	watch, ok := s.mail.(mailbackend.Watcher)
	if !ok {
		return fmt.Errorf("mail backend has no changes")
	}
	return s.feed.Sync(ctx, watch, inbox)
}
