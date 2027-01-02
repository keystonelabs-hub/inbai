// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// Permission is one action a grant allows on one inbox.
type Permission string

const (
	PermRead      Permission = "read"
	PermSend      Permission = "send"
	PermReply     Permission = "reply"
	PermDelete    Permission = "delete"
	PermManage    Permission = "manage"
	PermProvision Permission = "inbox:provision"
	// PermCreate, granted on *, lets an agent create an inbox it then owns. See CreateInbox.
	PermCreate Permission = "inbox:create"
	// PermOwner marks the agent that created an inbox through PermCreate. It allows deleting
	// and sharing that inbox and nothing else: every other action still needs its own grant.
	PermOwner Permission = "owner"

	// provisionScope is the inbox id for a grant that creates inboxes.
	provisionScope = "*"
)

// ErrForbidden is returned when the caller has no grant for the action.
var ErrForbidden = errors.New("forbidden")

// ErrQuota is returned when a send quota or recipient-domain rate limit is exceeded.
var ErrQuota = errors.New("send quota exceeded")

// ErrSuppressed is returned when a recipient is on the hard-bounce list.
var ErrSuppressed = errors.New("recipient is suppressed")

// ErrConflict is returned when an address is already taken, or when a delete
// names an account that is not an inbox.
var ErrConflict = errors.New("conflict")

const (
	// DefaultInboxDaily is the default daily send cap per inbox.
	DefaultInboxDaily = 500
	// DefaultDomainDaily is the default daily send cap per sender domain.
	DefaultDomainDaily = 5000
	// DefaultWorkspaceDaily is the default daily send cap across the workspace.
	DefaultWorkspaceDaily = 20000
	// DefaultRecipientPerMinute is the default per-minute send rate limit per recipient domain.
	DefaultRecipientPerMinute = 60
	// DefaultStorageQuotaBytes is the default per-inbox disk storage cap (100 MiB).
	DefaultStorageQuotaBytes int64 = 100 * 1024 * 1024
)

// Caller is who is asking. An operator is the human running the CLI.
// An agent is named and may act only where a grant allows it.
// Key is the id of the agent key the request carried, and empty for any other credential.
// It changes no grant: an agent is the same caller with a key or with an access token.
type Caller struct {
	Operator bool
	Agent    string
	Key      string
}

type grant struct {
	agent string
	inbox string
	perm  Permission
}

// Service is the isolation boundary. Transports call this and do not check grants themselves.
type Service struct {
	mail               mailbackend.Backend
	grants             []grant
	inboxDaily         int
	domainDaily        int
	workspaceDaily     int
	recipientPerMinute int
	storageQuota       int64
	now                func() time.Time
	syncLimit          int
	// primary is the config domain. See SetPrimaryDomain. domainList is nil without a database.
	primary        string
	domainList     domainStore
	reservedLocals map[string]bool
	reservedIDs    map[string]bool
	inboxLimit     int
	ownerSends     bool
	// registers is true when this process registers agents with the connect code. See SetRegistration.
	registers bool

	mu   sync.Mutex
	sent map[string]int
	idem map[string]idemEntry
	jobs map[string]*Job
	// deletes counts, per agent name, the deletes DeleteAgent ran without a database.
	deletes map[string]uint64
	// waiting counts, per agent name, the open calls that wait for an event. See Events.
	waiting   map[string]int
	keep      map[string]int
	allow     map[string][]string
	feed      *events.Feed
	stopped   Suspensions
	db        *store.Postgres
	audit     []store.AuditRow
	nextAudit int64
	// notices receives warnings that do not fail a request. Nil means slog.Default().
	notices *slog.Logger
	// swept is the inbox after which the next sweep begins. mu guards it. See Sweep.
	swept string
}

// New returns a service over a mail backend.
// Product default send limits are 50/inbox/day, 500/domain/day, 5000/workspace/day,
// and 30/recipient-domain/minute.
func New(mail mailbackend.Backend) *Service {
	return &Service{
		mail:               mail,
		inboxDaily:         DefaultInboxDaily,
		domainDaily:        DefaultDomainDaily,
		workspaceDaily:     DefaultWorkspaceDaily,
		recipientPerMinute: DefaultRecipientPerMinute,
		storageQuota:       DefaultStorageQuotaBytes,
		inboxLimit:         DefaultInboxLimit,
		ownerSends:         true,
		now:                time.Now,
		sent:               map[string]int{},
		idem:               map[string]idemEntry{},
		waiting:            map[string]int{},
	}
}

// SetQuota replaces the daily inbox and domain send limits. Zero rejects every send.
func (s *Service) SetQuota(inboxDaily, domainDaily int) {
	s.inboxDaily = inboxDaily
	s.domainDaily = domainDaily
}

// SetSendLimits replaces all send quotas and the per-recipient-domain per-minute rate limit.
// Zero on any limit rejects every send.
func (s *Service) SetSendLimits(inboxDaily, domainDaily, workspaceDaily, recipientPerMinute int) {
	s.inboxDaily = inboxDaily
	s.domainDaily = domainDaily
	s.workspaceDaily = workspaceDaily
	s.recipientPerMinute = recipientPerMinute
}

// ReserveAccounts names mail accounts that are not inboxes, such as the
// operator and service accounts inbai init creates. locals are their account
// names and ids their account ids. ListInboxes leaves them out, CreateInbox
// refuses a reserved local part, and DeleteInbox refuses a reserved id.
// Empty values are ignored. Call it before the service handles requests.
func (s *Service) ReserveAccounts(locals, ids []string) {
	s.reservedLocals = map[string]bool{}
	s.reservedIDs = map[string]bool{}
	for _, local := range locals {
		if local = strings.ToLower(strings.TrimSpace(local)); local != "" {
			s.reservedLocals[local] = true
		}
	}
	for _, id := range ids {
		if id != "" {
			s.reservedIDs[id] = true
		}
	}
}

// reserved reports whether the account is one ReserveAccounts named.
// name may be a bare local part or an address in domain.
func (s *Service) reserved(id, name, domain string) bool {
	if s.reservedIDs[id] {
		return true
	}
	name = strings.ToLower(name)
	if local, at, ok := strings.Cut(name, "@"); ok {
		if !strings.EqualFold(at, domain) {
			return false
		}
		name = local
	}
	return s.reservedLocals[name]
}

// Identities creates, suspends, and resumes agent credentials. The token still only names the caller.
// Suspend and Resume report found as false when no client credential, agent key, or registration names the agent.
// Exists reports whether a client credential, agent key, or registration names the agent.
// Forget removes the credentials and suspension it keeps for an agent that is deleted.
type Identities interface {
	Create(agent string, operator bool) (id, secret string, err error)
	Suspend(agent string) (found bool, err error)
	Resume(agent string) (found bool, err error)
	Exists(agent string) (bool, error)
	Forget(agent string) error
}

// SetDB stores grants, quotas, idempotency keys, jobs, and the domain list in PostgreSQL.
// A second process that opens the same database sees them.
func (s *Service) SetDB(db *store.Postgres) {
	s.db = db
	s.domainList = nil
	if db != nil {
		s.domainList = db
	}
}

// Allow records one grant.
func (s *Service) Allow(agent, inbox string, perm Permission) {
	if s.db != nil {
		_ = s.db.SaveGrant(context.Background(), agent, inbox, string(perm))
		return
	}
	s.mu.Lock()
	s.grants = append(s.grants, grant{agent: agent, inbox: inbox, perm: perm})
	s.mu.Unlock()
}

// Grant records a permission. Only an operator may do that.
// agent must be an agent that a credential names, and inbox must be an inbox the mail
// server has, else ErrNotFound and nothing is stored. * is not checked: it names no inbox.
// The operator check comes first, so a caller that may not grant learns nothing about either.
// The agent is checked again where the grant is written, in the transaction on PostgreSQL and
// under the service lock without a database, so a grant cannot outlive a delete of that agent
// that runs at the same time.
func (s *Service) Grant(ctx context.Context, caller Caller, identities Identities, agent, inbox string, perm Permission) error {
	if !caller.Operator {
		return ErrForbidden
	}
	if agent == "" || inbox == "" || !knownPermission(perm) {
		return fmt.Errorf("%w: grant needs an agent, an inbox, and a permission", ErrInvalid)
	}
	if err := grantScope(perm, inbox); err != nil {
		return err
	}
	if identities == nil {
		return fmt.Errorf("%w: credentials are not configured", ErrInvalid)
	}
	found, err := identities.Exists(agent)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w: no agent named %s", ErrNotFound, agent)
	}
	if inbox != provisionScope {
		if err := s.inboxExists(ctx, inbox); err != nil {
			return err
		}
	}
	if s.db != nil {
		err := s.db.SaveKnownGrant(ctx, agent, inbox, string(perm))
		if errors.Is(err, store.ErrAgentGone) {
			return fmt.Errorf("%w: no agent named %s", ErrNotFound, agent)
		}
		if err != nil {
			return err
		}
	} else if err := s.allowKnown(identities, agent, inbox, perm); err != nil {
		return err
	}
	return s.record(ctx, caller, "grant", agent+" "+inbox+" "+string(perm))
}

// allowKnown is Allow without a database, for an agent that must still exist. The agent is
// looked up under the service lock, which DeleteAgent holds while it removes the agent, so the
// grant is written before that delete or not at all.
func (s *Service) allowKnown(identities Identities, agent, inbox string, perm Permission) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found, err := identities.Exists(agent)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w: no agent named %s", ErrNotFound, agent)
	}
	s.grants = append(s.grants, grant{agent: agent, inbox: inbox, perm: perm})
	return nil
}

// Revoke removes one permission. Only an operator may do that.
// A grant that is already gone is still a success.
func (s *Service) Revoke(caller Caller, agent, inbox string, perm Permission) error {
	if !caller.Operator {
		return ErrForbidden
	}
	if agent == "" || inbox == "" || !knownPermission(perm) {
		return fmt.Errorf("%w: revoke needs an agent, an inbox, and a permission", ErrInvalid)
	}
	if err := grantScope(perm, inbox); err != nil {
		return err
	}
	if s.db != nil {
		if err := s.db.DeleteGrant(context.Background(), agent, inbox, string(perm)); err != nil {
			return err
		}
		return s.record(context.Background(), caller, "revoke", agent+" "+inbox+" "+string(perm))
	}
	s.mu.Lock()
	kept := s.grants[:0]
	for _, item := range s.grants {
		if item.agent == agent && item.inbox == inbox && item.perm == perm {
			continue
		}
		kept = append(kept, item)
	}
	s.grants = kept
	s.mu.Unlock()
	return s.record(context.Background(), caller, "revoke", agent+" "+inbox+" "+string(perm))
}

// ProvisionAgent creates a client credential for an agent. Only an operator may do that.
// The name operator and names that start with agent- are ErrInvalid: the first is the
// operator in the audit log, and the second is the prefix of the ids registration generates.
// A name outside agentNameRule is ErrInvalid too.
func (s *Service) ProvisionAgent(caller Caller, identities Identities, agent string) (string, string, error) {
	if !caller.Operator {
		return "", "", ErrForbidden
	}
	if identities == nil {
		return "", "", fmt.Errorf("%w: credentials are not configured", ErrInvalid)
	}
	if err := agentNameRule(agent); err != nil {
		return "", "", err
	}
	if err := reservedAgentName(agent); err != nil {
		return "", "", err
	}
	id, secret, err := identities.Create(agent, false)
	if err != nil {
		return "", "", err
	}
	if err := s.record(context.Background(), caller, "agent.create", agent); err != nil {
		return id, secret, err
	}
	return id, secret, nil
}

// SuspendAgent stops an agent. Only an operator may do that.
// The audit row is written after the suspension is stored.
// An agent that no client credential or agent key names is ErrNotFound.
func (s *Service) SuspendAgent(caller Caller, identities Identities, agent string) error {
	if !caller.Operator {
		return ErrForbidden
	}
	if identities == nil || agent == "" {
		return fmt.Errorf("%w: credentials are not configured", ErrInvalid)
	}
	found, err := identities.Suspend(agent)
	if err != nil {
		return fmt.Errorf("suspend %s: %w", agent, err)
	}
	if !found {
		return fmt.Errorf("%w: agent %s has no credential or key", ErrNotFound, agent)
	}
	return s.record(context.Background(), caller, "agent.suspend", agent)
}

// ResumeAgent lifts a suspension. Only an operator may do that.
// The audit row is written after the change is stored. An agent that is not suspended
// is still a success and still writes the row, as Revoke does for a grant that is gone.
// An agent that no client credential or agent key names is ErrNotFound.
// Grants are unchanged, and a webhook the suspension disabled stays disabled.
func (s *Service) ResumeAgent(caller Caller, identities Identities, agent string) error {
	if !caller.Operator {
		return ErrForbidden
	}
	if identities == nil || agent == "" {
		return fmt.Errorf("%w: credentials are not configured", ErrInvalid)
	}
	found, err := identities.Resume(agent)
	if err != nil {
		return fmt.Errorf("resume %s: %w", agent, err)
	}
	if !found {
		return fmt.Errorf("%w: agent %s has no credential or key", ErrNotFound, agent)
	}
	return s.record(context.Background(), caller, "agent.resume", agent)
}

func knownPermission(perm Permission) bool {
	switch perm {
	case PermRead, PermSend, PermReply, PermDelete, PermManage, PermProvision, PermCreate, PermOwner:
		return true
	default:
		return false
	}
}

// grantScope keeps inbox:provision and inbox:create on * and every other permission off it.
func grantScope(perm Permission, inbox string) error {
	wide := perm == PermProvision || perm == PermCreate
	if wide && inbox != provisionScope {
		return fmt.Errorf("%w: %s is granted on *", ErrInvalid, perm)
	}
	if !wide && inbox == provisionScope {
		return fmt.Errorf("%w: * is only for inbox:provision and inbox:create", ErrInvalid)
	}
	return nil
}

func (s *Service) permitProvision(ctx context.Context, caller Caller) error {
	if caller.Operator {
		return nil
	}
	return s.permit(ctx, caller, provisionScope, PermProvision)
}

func (s *Service) record(ctx context.Context, caller Caller, action, target string) error {
	actor := caller.Agent
	if actor == "" && caller.Operator {
		actor = "operator"
	}
	if s.db != nil {
		return s.db.AppendAudit(ctx, actor, action, target)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextAudit++
	s.audit = append(s.audit, store.AuditRow{
		ID: s.nextAudit, At: s.now().UTC(), Actor: actor, Action: action, Target: target,
	})
	return nil
}

// Audit returns operator actions after the given id. Only an operator may read them.
// next is the last returned id when another page remains.
func (s *Service) Audit(ctx context.Context, caller Caller, after int64, limit int) ([]store.AuditRow, int64, error) {
	if !caller.Operator {
		return nil, 0, ErrForbidden
	}
	if after < 0 {
		return nil, 0, fmt.Errorf("%w: after must be zero or greater", ErrInvalid)
	}
	size, err := (mailbackend.Page{Limit: limit}).Bound()
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	var rows []store.AuditRow
	if s.db != nil {
		rows, err = s.db.AuditSince(ctx, after, size+1)
		if err != nil {
			return nil, 0, err
		}
	} else {
		s.mu.Lock()
		for _, row := range s.audit {
			if row.ID > after {
				rows = append(rows, row)
			}
		}
		s.mu.Unlock()
	}
	var next int64
	if len(rows) > size {
		rows = rows[:size]
		next = rows[len(rows)-1].ID
	}
	if rows == nil {
		rows = []store.AuditRow{}
	}
	return rows, next, nil
}

// CreateInbox creates an address. An operator may do that.
// An agent that holds inbox:create on * creates an inbox it then owns. See createOwned.
// Otherwise an agent may do that when it holds inbox:provision on *, and it gets no grant on the inbox.
// Either way an agent may not ask for a storage cap above the server default. See quotaAllowed.
// spec.Domain is the domain to create in, and empty for the primary domain. createDomain
// decides whether the caller may use it. The answer carries the account id and the address.
// idemKey is the Idempotency-Key. A repeat of a completed key returns the same account id.
// See reserve for a repeat that is still running or names a different request.
func (s *Service) CreateInbox(ctx context.Context, caller Caller, spec mailbackend.InboxSpec, idemKey string) (Inbox, error) {
	// Noted before the agent is let in, so a delete of it from here on is seen. See ownInMemory.
	since := s.deletesOf(caller.Agent)
	owned, err := s.createsOwned(ctx, caller)
	if err != nil {
		return Inbox{}, err
	}
	if owned {
		return s.createOwned(ctx, caller, spec, idemKey, since)
	}
	if err := s.permitProvision(ctx, caller); err != nil {
		return Inbox{}, err
	}
	if spec.Domain, err = s.createDomain(ctx, caller, spec.Domain); err != nil {
		return Inbox{}, err
	}
	id, err := s.createPlain(ctx, caller, spec, idemKey)
	if err != nil {
		return Inbox{}, err
	}
	return Inbox{ID: id, Address: s.addressIn(spec.Local, spec.Domain)}, nil
}

// createPlain is CreateInbox for an operator and for an agent with inbox:provision, after the
// grant and the domain are checked. The inbox it creates has no owner.
func (s *Service) createPlain(ctx context.Context, caller Caller, spec mailbackend.InboxSpec, idemKey string) (string, error) {
	if spec.QuotaBytes < 0 {
		return "", fmt.Errorf("%w: quotaBytes must be zero or greater", ErrInvalid)
	}
	if spec.QuotaBytes != 0 && !s.quotaAllowed(caller, spec.QuotaBytes) {
		return "", fmt.Errorf("%w: an agent may not set quotaBytes above the server default of %d", ErrForbidden, s.storageQuota)
	}
	// The key and the hash use the same lower-cased, trimmed name as the reserved check,
	// so a retry that changes letter case or spaces is the same request.
	local := strings.ToLower(strings.TrimSpace(spec.Local))
	spec.Local = local
	hash := createHash(s.mail, spec, false)
	if spec.QuotaBytes == 0 && s.storageQuota > 0 {
		spec.QuotaBytes = s.storageQuota
	}
	// A reserved local part is refused before a key is reserved, like any other invalid input.
	if s.reservedLocals[local] {
		return "", fmt.Errorf("%w: %s is reserved for an inbAI account and is not an inbox", ErrConflict, local)
	}
	key, err := idempotencyKey(caller, local, idemKey)
	if err != nil {
		return "", err
	}
	hold, id, done, err := s.reserve(ctx, kindCreate, key, hash)
	if err != nil {
		return "", err
	}
	if done {
		return id, nil
	}
	id, err = s.mail.CreateInbox(ctx, spec)
	if err != nil {
		s.release(ctx, hold)
		if errors.Is(err, mailbackend.ErrExists) {
			return "", fmt.Errorf("%w: an account named %s already exists", ErrConflict, local)
		}
		return "", err
	}
	// A new inbox starts with nothing stored for its id. The mail server may give it the id
	// of an inbox that is gone. This runs before complete, so this create's key stays.
	if err := s.clearInbox(ctx, id); err != nil {
		s.dropCreated(ctx, id)
		s.release(ctx, hold)
		return "", err
	}
	if err := s.complete(ctx, hold, id); err != nil {
		return "", err
	}
	if err := s.record(ctx, caller, "inbox.create", id); err != nil {
		return "", err
	}
	return id, nil
}

// Deliver submits a message as the account. An operator may always send.
// An agent needs a send grant for that account.
// It goes to msg.To, msg.Cc, and msg.Bcc. Each is one plain address, and there are at most
// MaxRecipients of them. See plainRecipients. One bad or suppressed address refuses the whole
// message: nothing is sent and nothing is counted. Every recipient counts as one send.
// The sender is the account's own address or another address the mail server lets it send as.
// See sender. That rule applies to an operator too.
// idemKey is the Idempotency-Key. A repeat of a completed key does not send again and does not consume quota.
// See reserve for a repeat that is still running or names a different request.
//
// Without an error the message went out. The recipients it returns are the ones the mail server
// refused all the same, which still count as sends. They are for this caller only: they can name
// a bcc address, so they go into no log, event, or audit row. A repeat of the key gets them again.
func (s *Service) Deliver(ctx context.Context, caller Caller, msg mailbackend.Outbound, idemKey string) ([]mailbackend.Refusal, error) {
	if err := s.permit(ctx, caller, msg.AccountID, PermSend); err != nil {
		return nil, err
	}
	msg, err := plainRecipients(msg)
	if err != nil {
		return nil, err
	}
	from, err := s.sender(ctx, msg.AccountID, msg.From)
	if err != nil {
		return nil, err
	}
	msg.From = from
	key, err := idempotencyKey(caller, msg.AccountID, idemKey)
	if err != nil {
		return nil, err
	}
	return s.submitOnce(ctx, kindSend, key, sendHash("send", "", msg), msg)
}

// submitOnce submits msg unless the key already finished. The key is held while the message is
// submitted, released when the submit fails, and marked done when it succeeds.
//
// Once the message is handed to the mail server the key is never free for a second submit, unless
// the mail server refused the message. submit stores sendingPayload on the key first. When the send
// ends with mailbackend.ErrUnsure the key keeps unsurePayload. When the process stops, or the result
// cannot be stored, it keeps sendingPayload. A repeat is then ErrMaybeSent: at once for the first,
// and after idempotencyTakeover for the second, because until then the first request may still run.
// A message that went out is a success, also when the key cannot be marked done.
// The finished key keeps the refused recipients, so a repeat gets the answer of the first.
func (s *Service) submitOnce(ctx context.Context, kind, key, hash string, msg mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	hold, noted, done, err := s.reserve(ctx, kind, key, hash)
	if errors.Is(err, ErrInProgress) &&
		(noted == unsurePayload || noted == sendingPayload && hold.at.Before(s.now().Add(-idempotencyTakeover))) {
		return nil, ErrMaybeSent
	}
	if err != nil {
		return nil, err
	}
	if done {
		return s.storedRefusals(ctx, msg.AccountID, noted), nil
	}
	refused, err := s.submit(ctx, hold, msg)
	if err != nil {
		if !errors.Is(err, mailbackend.ErrUnsure) {
			s.release(ctx, hold)
			return nil, err
		}
		if _, noteErr := s.note(ctx, hold, unsurePayload); noteErr != nil {
			s.logger().WarnContext(ctx, "could not record that a send got no clear answer; until the wait is over, a repeat with its Idempotency-Key is told that it still runs",
				"inbox", msg.AccountID, "wait", idempotencyTakeover, "error", noteErr.Error())
		}
		return nil, err
	}
	if err := s.complete(ctx, hold, refusalsPayload(refused)); err != nil {
		s.logger().WarnContext(ctx, "message sent, but its Idempotency-Key could not be marked done; a repeat with that key is refused and sends nothing",
			"inbox", msg.AccountID, "error", err.Error())
	}
	return refused, nil
}

// submit sends msg once the suppression list and the send limits allow it. hold is the claim of
// its Idempotency-Key. Right before the message is handed to the mail server, the key gets
// sendingPayload. When that cannot be stored, or another request took the key over, nothing is sent.
func (s *Service) submit(ctx context.Context, hold claim, msg mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	if s.feed != nil {
		for i, address := range msg.Recipients() {
			reason, suppressed, err := s.suppressed(ctx, address)
			if err != nil {
				return nil, err
			}
			if suppressed {
				return nil, &recipientError{err: ErrSuppressed, to: i == 0, before: ": ", name: quoted(address), after: ": " + reason}
			}
		}
	}
	outside, err := s.outsideDomains(ctx, msg.Recipients())
	if err != nil {
		return nil, err
	}
	// Listed once, so the refund gives back exactly the counters consume counted, even when
	// the day or the minute changes while the message is submitted.
	limits := s.sendBuckets(msg, outside)
	if err := s.consume(ctx, limits); err != nil {
		return nil, err
	}
	ours, err := s.note(ctx, hold, sendingPayload)
	if err == nil && !ours {
		err = ErrInProgress
	}
	if err != nil {
		s.refund(ctx, msg.AccountID, limits)
		return nil, err
	}
	refused, err := s.mail.Deliver(ctx, msg)
	if err != nil {
		// Without a clear answer the message may be on its way, so the send stays counted.
		if !errors.Is(err, mailbackend.ErrUnsure) {
			s.refund(ctx, msg.AccountID, limits)
		}
		return nil, err
	}
	return refused, nil
}

// List returns messages in an inbox. An operator may always read.
// An agent needs a read grant for that account.
func (s *Service) List(ctx context.Context, caller Caller, accountID string, page mailbackend.Page) ([]mailbackend.Message, string, error) {
	if err := s.permit(ctx, caller, accountID, PermRead); err != nil {
		return nil, "", err
	}
	if _, err := page.Bound(); err != nil {
		return nil, "", fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	messages, next, err := s.mail.List(ctx, accountID, page)
	if errors.Is(err, mailbackend.ErrPage) {
		return nil, "", fmt.Errorf("%w: cursor was not found", ErrInvalid)
	}
	return messages, next, err
}

// Search returns messages matching text. It uses the same read grant as List.
func (s *Service) Search(ctx context.Context, caller Caller, accountID, query string, page mailbackend.Page) ([]mailbackend.Message, string, error) {
	if err := s.permit(ctx, caller, accountID, PermRead); err != nil {
		return nil, "", err
	}
	if _, err := page.Bound(); err != nil {
		return nil, "", fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	messages, next, err := s.mail.Search(ctx, accountID, query, page)
	if errors.Is(err, mailbackend.ErrPage) {
		return nil, "", fmt.Errorf("%w: cursor was not found", ErrInvalid)
	}
	return messages, next, err
}

// Get returns one message. It uses the same read grant as List.
func (s *Service) Get(ctx context.Context, caller Caller, accountID, messageID string) (mailbackend.Message, error) {
	if err := s.permit(ctx, caller, accountID, PermRead); err != nil {
		return mailbackend.Message{}, err
	}
	msg, err := s.mail.Get(ctx, accountID, messageID)
	if err != nil {
		return mailbackend.Message{}, err
	}
	if err := s.applyAllowlist(ctx, accountID, &msg); err != nil {
		return mailbackend.Message{}, err
	}
	return msg, nil
}

// Delete removes one message. An agent needs a delete grant for that account.
func (s *Service) Delete(ctx context.Context, caller Caller, accountID, messageID string) error {
	if err := s.permit(ctx, caller, accountID, PermDelete); err != nil {
		return err
	}
	return s.mail.Delete(ctx, accountID, messageID)
}

// ListInboxes returns every inbox to an operator. Accounts named by ReserveAccounts are
// left out, so a page can hold fewer inboxes than its limit and still have a next cursor.
// An agent gets only the inboxes it holds a grant on, each with its permissions. See grantedInboxes.
func (s *Service) ListInboxes(ctx context.Context, caller Caller, domain string, page mailbackend.Page) ([]Inbox, string, error) {
	if !caller.Operator {
		return s.grantedInboxes(ctx, caller, page)
	}
	if _, err := page.Bound(); err != nil {
		return nil, "", fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	accounts, next, err := s.mail.ListInboxes(ctx, page)
	if errors.Is(err, mailbackend.ErrPage) {
		return nil, "", fmt.Errorf("%w: cursor was not found", ErrInvalid)
	}
	if err != nil {
		return nil, "", err
	}
	out := make([]Inbox, 0, len(accounts))
	for _, account := range accounts {
		if s.reserved(account.ID, account.Local, domain) {
			continue
		}
		address := account.Local
		if domain != "" && !strings.Contains(account.Local, "@") {
			address = account.Local + "@" + domain
		}
		out = append(out, Inbox{ID: account.ID, Address: address})
	}
	return out, next, nil
}

// DeleteInbox removes one account and what inbAI keeps for it. An operator may do that,
// and so may an agent that holds owner on that inbox. No other grant allows it.
// The account is deleted first because that step cannot be undone. Removing the rest first
// would drop grants and webhooks for an inbox that still exists if the account delete failed.
// See forgetInbox for what is removed. A failure there is logged, not returned: the account is gone.
// When the account delete fails and the mail server reports that the account does not exist,
// the rest is removed too and the mail server's error is still returned, so a repeat delete
// finishes a cleanup that failed. * names no inbox: it is the scope of inbox:provision grants.
// An id that ReserveAccounts named is ErrConflict, and the backend is not called.
// The owner check comes before that one, so an agent learns nothing about an id it does not own.
func (s *Service) DeleteInbox(ctx context.Context, caller Caller, id string) error {
	if id == "" {
		return fmt.Errorf("%w: inbox id is required", ErrInvalid)
	}
	if id == provisionScope {
		return fmt.Errorf("%w: * is not an inbox id", ErrInvalid)
	}
	if err := s.permit(ctx, caller, id, PermOwner); err != nil {
		return err
	}
	if s.reservedIDs[id] {
		return fmt.Errorf("%w: %s is an inbAI account, not an inbox, and cannot be deleted", ErrConflict, id)
	}
	if err := s.mail.DeleteInbox(ctx, id); err != nil {
		if check, ok := s.mail.(mailbackend.InboxChecker); ok {
			if exists, checkErr := check.InboxExists(ctx, id); checkErr == nil && !exists {
				s.forgetInbox(ctx, id)
			}
		}
		return err
	}
	s.forgetInbox(ctx, id)
	return s.record(ctx, caller, "inbox.delete", id)
}

// inboxExists returns ErrNotFound when the mail server says it has no inbox with id.
// A backend that cannot tell is not asked. A failed check returns its error, so the
// caller stores nothing. Call it after the permission check, so a caller without the
// permission learns nothing about which ids exist. An empty id is ErrInvalid and the mail
// server is not asked.
func (s *Service) inboxExists(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("%w: inbox id is required", ErrInvalid)
	}
	check, ok := s.mail.(mailbackend.InboxChecker)
	if !ok {
		return nil
	}
	exists, err := check.InboxExists(ctx, id)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: no inbox has id %s", ErrNotFound, id)
	}
	return nil
}

// forgetInbox removes what inbAI keeps for a deleted inbox: every agent's grants on it, its
// webhooks and their queued deliveries, its sender allowlist and retention policy, the
// idempotency keys of creates that returned its id, and its event cursor. Events and audit
// rows stay. With a database that is one transaction, store.ForgetInbox, which also covers
// the feed's rows because inbaid opens the feed on the same database.
// Each step deletes only what is there, so a repeat is safe. It runs even when the caller
// has gone away, because the account is already deleted. A failure is logged as a warning.
func (s *Service) forgetInbox(ctx context.Context, id string) {
	if err := s.clearInbox(ctx, id); err != nil {
		s.logger().Warn("inbox deleted, but removing its grants, webhooks, or settings failed; delete the inbox again to finish",
			"inbox", id, "error", err.Error())
	}
}

// clearInbox removes what forgetInbox names and returns the error. It runs even when the
// caller has gone away, because the mail server has already changed the account.
func (s *Service) clearInbox(ctx context.Context, id string) error {
	ctx = context.WithoutCancel(ctx)
	if s.db != nil {
		return s.db.ForgetInbox(ctx, store.InboxKeys{Inbox: id, RetentionScope: retentionScope(id), CreateKind: kindCreate})
	}
	s.mu.Lock()
	kept := s.grants[:0]
	for _, item := range s.grants {
		if item.inbox != id {
			kept = append(kept, item)
		}
	}
	s.grants = kept
	delete(s.allow, id)
	delete(s.keep, retentionScope(id))
	for key, entry := range s.idem {
		// A key still in progress names the id once note stored it. See createOwned.
		if strings.HasPrefix(key, kindCreate+"\n") && entry.payload == id {
			delete(s.idem, key)
		}
	}
	s.mu.Unlock()
	if s.feed != nil {
		return s.forgetFeed(ctx, id)
	}
	return nil
}

// dropCreated deletes inboxes a create just made, after clearing what was stored for their
// ids failed. A failed delete is logged as a warning: that inbox exists and should be deleted.
func (s *Service) dropCreated(ctx context.Context, ids ...string) {
	ctx = context.WithoutCancel(ctx)
	for _, id := range ids {
		if err := s.mail.DeleteInbox(ctx, id); err != nil {
			s.logger().Warn("inbox created, but clearing what was stored for its id failed and deleting it again failed too; delete the inbox",
				"inbox", id, "error", err.Error())
		}
	}
}

// forgetFeed removes the inbox's webhooks, their deliveries, and its cursor from a feed
// that has no database behind the service.
func (s *Service) forgetFeed(ctx context.Context, id string) error {
	subs, err := s.feed.Subscriptions(ctx, id)
	if err != nil {
		return err
	}
	for _, sub := range subs {
		if err := s.feed.Unsubscribe(ctx, sub.ID); err != nil {
			return err
		}
	}
	return s.feed.Forget(ctx, id)
}

func (s *Service) logger() *slog.Logger {
	if s.notices != nil {
		return s.notices
	}
	return slog.Default()
}

// Attachment returns the bytes of one file on a message. It uses the same read grant as Get.
func (s *Service) Attachment(ctx context.Context, caller Caller, accountID, messageID, blobID string) ([]byte, mailbackend.Attachment, error) {
	if err := s.permit(ctx, caller, accountID, PermRead); err != nil {
		return nil, mailbackend.Attachment{}, err
	}
	if blobID == "" {
		return nil, mailbackend.Attachment{}, fmt.Errorf("%w: blob id is required", ErrInvalid)
	}
	message, err := s.mail.Get(ctx, accountID, messageID)
	if err != nil {
		return nil, mailbackend.Attachment{}, err
	}
	var meta mailbackend.Attachment
	found := false
	for _, file := range message.Attachments {
		if file.BlobID == blobID {
			meta = file
			found = true
			break
		}
	}
	if !found {
		return nil, mailbackend.Attachment{}, ErrNotFound
	}
	data, err := s.mail.Download(ctx, accountID, blobID)
	if err != nil {
		return nil, mailbackend.Attachment{}, err
	}
	return data, meta, nil
}

// Reply submits a message that references an existing one.
// An agent needs a reply grant. The send quota still applies.
// The reply goes to the original sender. See replyRecipient. msg.Cc and msg.Bcc send it to others
// too, so an agent also needs a send grant for the account when they hold anything. The
// recipients and the sender follow the same rules as Deliver. When such a reply leaves out msg.To,
// the agent needs a read grant as well, because every recipient sees msg.To. When a reply goes to
// another recipient (a different msg.To, or any msg.Cc or msg.Bcc) and the agent has no read grant,
// it must give a subject, and In-Reply-To and References are left out.
// It returns the refused recipients, as Deliver does. An agent that leaves out msg.To and holds no
// read grant is not told who the original sender is. See withoutSender. The full answer is
// stored with the key, so a repeat follows the grants the agent holds then.
// idemKey is the Idempotency-Key, as for Deliver. Replies have their own keys: a key used for a send does not answer a reply.
func (s *Service) Reply(ctx context.Context, caller Caller, accountID, messageID string, msg mailbackend.Outbound, idemKey string) (refused []mailbackend.Refusal, err error) {
	if err := s.permit(ctx, caller, accountID, PermReply); err != nil {
		return nil, err
	}
	// Before any address is read or looked up, so an agent without send gets the same answer
	// for every address and learns nothing about it.
	others := len(msg.Cc)+len(msg.Bcc) > 0
	if others {
		ok, err := s.allowed(ctx, caller, accountID, PermSend)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("%w: cc and bcc on a reply need send on this inbox", ErrForbidden)
		}
	}
	noTo := strings.TrimSpace(msg.To) == ""
	noSubject := strings.TrimSpace(msg.Subject) == ""
	checkedReads, reads := false, false
	if noTo || others {
		var lookup error
		reads, lookup = s.allowed(ctx, caller, accountID, PermRead)
		if lookup != nil {
			return nil, lookup
		}
		checkedReads = true
		if !reads && others && noTo {
			return nil, fmt.Errorf("%w: a reply with cc or bcc and no to needs read on this inbox", ErrForbidden)
		}
		if !reads && others && noSubject {
			return nil, fmt.Errorf("%w: a reply to another recipient with no subject needs read on this inbox", ErrForbidden)
		}
		if !reads && noTo {
			defer func() { refused, err = withoutSender(msg.To, refused, err) }()
		}
	}
	original, err := s.mail.Get(ctx, accountID, messageID)
	if err != nil {
		return nil, err
	}
	var otherTo bool
	if msg.To, otherTo, err = s.replyRecipient(ctx, caller, accountID, original, msg.To); err != nil {
		return nil, err
	}
	if otherTo && !checkedReads {
		var lookup error
		reads, lookup = s.allowed(ctx, caller, accountID, PermRead)
		if lookup != nil {
			return nil, lookup
		}
	}
	if !reads && otherTo && noSubject {
		return nil, fmt.Errorf("%w: a reply to another recipient with no subject needs read on this inbox", ErrForbidden)
	}
	if msg, err = plainRecipients(msg); err != nil {
		return nil, err
	}
	from, err := s.sender(ctx, accountID, msg.From)
	if err != nil {
		return nil, err
	}
	msg.From = from
	msg.AccountID = accountID
	if msg.Subject == "" {
		msg.Subject = replySubject(original.Subject)
	}
	if reads || (!otherTo && !others) {
		msg.InReplyTo = original.MessageID
		msg.References = append(append([]string{}, original.References...), original.MessageID...)
	}
	key, err := idempotencyKey(caller, accountID, idemKey)
	if err != nil {
		return nil, err
	}
	return s.submitOnce(ctx, kindReply, key, sendHash("reply", messageID, msg), msg)
}

// replySubject returns the subject of a reply that names none. It adds "Re: " unless original,
// after leading white space, already starts with "re:" in any letter case.
func replySubject(original string) string {
	rest := strings.TrimLeftFunc(original, unicode.IsSpace)
	if len(rest) >= 3 && strings.EqualFold(rest[:3], "re:") {
		return original
	}
	return "Re: " + original
}

// sender returns the address a message from the account is sent as.
// An empty from is the account's own address, the first one the backend lists.
// Any other from must be an address the backend lets the account send as, compared case-insensitively.
// Anything else is ErrForbidden for every caller: the mail server would refuse it too.
// A failed lookup is returned as is, and an empty one is ErrForbidden, so nothing is sent unchecked.
func (s *Service) sender(ctx context.Context, accountID, from string) (string, error) {
	addresses, err := s.mail.SenderAddresses(ctx, accountID)
	if err != nil {
		return "", err
	}
	if len(addresses) == 0 {
		return "", fmt.Errorf("%w: inbox %s has no address it may send as", ErrForbidden, accountID)
	}
	if strings.TrimSpace(from) == "" {
		return addresses[0], nil
	}
	want := firstAddress(from)
	for _, address := range addresses {
		if want != "" && strings.EqualFold(address, want) {
			return address, nil
		}
	}
	return "", fmt.Errorf("%w: from %q is not an address this inbox may send as; omit from to send as the inbox", ErrForbidden, from)
}

// replyRecipient returns where a reply to original goes: its first Reply-To address, else its From.
// An empty to, or one equal to that address, needs only the reply grant the caller already passed.
// A different to also needs send on the inbox, and sets otherTo true.
func (s *Service) replyRecipient(ctx context.Context, caller Caller, accountID string, original mailbackend.Message, to string) (string, bool, error) {
	recipient := firstAddress(original.ReplyTo)
	if recipient == "" {
		recipient = firstAddress(original.From)
	}
	if recipient == "" {
		return "", false, fmt.Errorf("%w: the message has no From or Reply-To address to reply to", ErrInvalid)
	}
	if strings.TrimSpace(to) == "" || strings.EqualFold(firstAddress(to), recipient) {
		return recipient, false, nil
	}
	ok, err := s.allowed(ctx, caller, accountID, PermSend)
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, fmt.Errorf("%w: a reply goes to the original sender; replying to another address needs send on this inbox", ErrForbidden)
	}
	return to, true, nil
}

// firstAddress returns the first address in an address header value such as "Ada <ada@example.com>, bob@example.com".
// It returns "" when the value holds no address.
func firstAddress(header string) string {
	header = strings.TrimSpace(header)
	if header == "" {
		return ""
	}
	if list, err := mail.ParseAddressList(header); err == nil && len(list) > 0 {
		return list[0].Address
	}
	address := strings.TrimSpace(firstListItem(header))
	if one, err := mail.ParseAddress(address); err == nil {
		return one.Address
	}
	if start := strings.LastIndex(address, "<"); start >= 0 && strings.HasSuffix(address, ">") {
		address = strings.TrimSpace(address[start+1 : len(address)-1])
	}
	if !strings.Contains(address, "@") || strings.ContainsAny(address, " \t\r\n<>,\"") {
		return ""
	}
	return address
}

// firstListItem returns the text before the first comma that is not inside quotes or angle brackets.
func firstListItem(header string) string {
	quoted, angle := false, false
	for i, r := range header {
		switch {
		case r == '"':
			quoted = !quoted
		case quoted:
		case r == '<':
			angle = true
		case r == '>':
			angle = false
		case r == ',' && !angle:
			return header[:i]
		}
	}
	return header
}

// idempotencyKey is the stored key for an Idempotency-Key: the caller, the inbox, and the key,
// one per line. An empty key is "", which turns idempotency off. A key with a control
// character is ErrInvalid, so a line break in it cannot end the key's line early.
func idempotencyKey(caller Caller, inbox, key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", nil
	}
	if strings.ContainsFunc(key, unicode.IsControl) {
		return "", fmt.Errorf("%w: an idempotency key may not hold a control character", ErrInvalid)
	}
	who := caller.Agent
	if caller.Operator {
		who = "operator"
	}
	return who + "\n" + inbox + "\n" + key, nil
}

// sendLimit is one send counter and the words a refusal by it uses.
type sendLimit struct {
	bucket store.BucketLimit
	// per is "day" or "minute", and scope names what is counted, such as "for this inbox".
	per, scope string
	// retryAfter is the time from now until the counter starts again.
	retryAfter time.Duration
}

// errSendLimit maps to ErrQuota, which transports answer with 429.
type errSendLimit struct{ sendLimit }

func (e errSendLimit) Error() string {
	limit := e.bucket.Limit
	if limit <= 0 {
		return "sending is turned off on this server"
	}
	sends := "sends"
	if limit == 1 {
		sends = "send"
	}
	uses := e.bucket.Uses()
	if uses > limit {
		return fmt.Sprintf("the email has %d recipients that count as sends, and the limit is %d %s a %s %s; send it to fewer recipients", uses, limit, sends, e.per, e.scope)
	}
	text := fmt.Sprintf("send limit reached: %d %s a %s %s", limit, sends, e.per, e.scope)
	if uses > 1 {
		text += fmt.Sprintf(", and the email has %d recipients that count as sends", uses)
	}
	if e.per == "minute" {
		return text + "; try again in a minute"
	}
	return text + "; resets at 00:00 UTC"
}

func (errSendLimit) Is(target error) bool { return target == ErrQuota }

// RetryAfter returns how long a caller refused by a send limit waits before that limit
// counts again. ok is false for any other error, for a limit of 0, which does not reset, and for
// an email with more recipients than the limit, which no wait helps.
func RetryAfter(err error) (wait time.Duration, ok bool) {
	var limit errSendLimit
	if !errors.As(err, &limit) || limit.bucket.Limit <= 0 || limit.bucket.Uses() > limit.bucket.Limit {
		return 0, false
	}
	return limit.retryAfter, true
}

// sendBuckets lists the counters one email uses. Every recipient counts as one send. outside is
// the answer of outsideDomains for the recipients. A recipient on this server counts only for the
// inbox: the other three limits protect the server's name with outside mail providers, and the
// inbox limit still stops two inboxes that answer each other without end.
//
// Each counter is listed once, with its number, and the recipient domains are sorted. Two emails
// sent at the same time then lock the counters they share in the same order, so neither waits
// for the other without end.
func (s *Service) sendBuckets(msg mailbackend.Outbound, outside map[string]int) []sendLimit {
	now := s.now().UTC()
	day := now.Format("2006-01-02")
	minute := now.Format("2006-01-02T15:04")
	toDay := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC).Sub(now)
	toMinute := now.Truncate(time.Minute).Add(time.Minute).Sub(now)
	limits := []sendLimit{
		{store.BucketLimit{Key: "inbox\n" + msg.AccountID + "\n" + day, Limit: s.inboxDaily, Count: len(msg.Recipients())}, "day", "for this inbox", toDay},
	}
	if len(outside) == 0 {
		return limits
	}
	total := 0
	for _, count := range outside {
		total += count
	}
	limits = append(limits,
		sendLimit{store.BucketLimit{Key: "domain\n" + domainOf(msg.From) + "\n" + day, Limit: s.domainDaily, Count: total}, "day", "for this sender domain", toDay},
		sendLimit{store.BucketLimit{Key: "workspace\n" + store.WorkspaceID + "\n" + day, Limit: s.workspaceDaily, Count: total}, "day", "for this server", toDay},
	)
	for _, rcpt := range slices.Sorted(maps.Keys(outside)) {
		limits = append(limits,
			sendLimit{store.BucketLimit{Key: "rcpt\n" + rcpt + "\n" + minute, Limit: s.recipientPerMinute, Count: outside[rcpt]}, "minute", "to " + rcpt, toMinute})
	}
	return limits
}

// bucketsOf returns the counters of limits, in the same order.
func bucketsOf(limits []sendLimit) []store.BucketLimit {
	buckets := make([]store.BucketLimit, len(limits))
	for i, l := range limits {
		buckets[i] = l.bucket
	}
	return buckets
}

// consume counts the email in every bucket, or in none. A refusal names the limit that was hit.
func (s *Service) consume(ctx context.Context, limits []sendLimit) error {
	buckets := bucketsOf(limits)
	var refused int
	if s.db != nil {
		var err error
		if refused, err = s.db.ConsumeBuckets(ctx, buckets); err != nil {
			return err
		}
	} else {
		refused = s.consumeMemory(buckets)
	}
	if refused >= 0 {
		return errSendLimit{limits[refused]}
	}
	return nil
}

// consumeMemory is ConsumeBuckets for a service without a database: the same order and result.
func (s *Service) consumeMemory(buckets []store.BucketLimit) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, b := range buckets {
		if b.Limit <= 0 {
			return i
		}
	}
	for i, b := range buckets {
		if b.Uses() > b.Limit {
			return i
		}
	}
	for i, b := range buckets {
		if s.sent[b.Key] > b.Limit-b.Uses() {
			return i
		}
	}
	for _, b := range buckets {
		s.sent[b.Key] += b.Uses()
	}
	return -1
}

// refundTimeout is how long refund waits for the database.
const refundTimeout = 10 * time.Second

// refund gives back every use consume counted. limits must be the value
// consume was given. It runs even when the caller has gone away, because the send was already
// counted. A failure is logged as a warning, and the use then stays until the limit resets.
func (s *Service) refund(ctx context.Context, inbox string, limits []sendLimit) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refundTimeout)
	defer cancel()
	if s.db != nil {
		if err := s.db.RefundBuckets(ctx, bucketsOf(limits)); err != nil {
			s.logger().Warn("send failed, but giving its use of the send limits back failed; it counts until the limits reset",
				"inbox", inbox, "error", err.Error())
		}
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range limits {
		if used, ok := s.sent[l.bucket.Key]; ok {
			s.sent[l.bucket.Key] = max(used-l.bucket.Uses(), 0)
		}
	}
}

func domainOf(address string) string {
	_, domain, ok := strings.Cut(address, "@")
	if !ok || domain == "" {
		return "unknown"
	}
	return strings.ToLower(domain)
}

// outsideDomains returns how many of the addresses go to each domain that is not on this server.
// See ownDomain. It is empty when all mail stays here.
func (s *Service) outsideDomains(ctx context.Context, addresses []string) (map[string]int, error) {
	outside, own := make(map[string]int), make(map[string]bool)
	for _, address := range addresses {
		domain := domainOf(address)
		if _, known := own[domain]; !known {
			ours, err := s.ownDomain(ctx, address)
			if err != nil {
				return nil, err
			}
			own[domain] = ours
		}
		if !own[domain] {
			outside[domain]++
		}
	}
	return outside, nil
}

// ownDomain reports whether mail to address stays on this server: the domain domainOf gives
// is the primary domain or a domain on the list, letter for letter. A subdomain of one of them,
// or a name that only ends with one, goes out. A failed lookup is an error, never local, so
// an error cannot skip a limit.
func (s *Service) ownDomain(ctx context.Context, address string) (bool, error) {
	if !strings.Contains(address, "@") {
		return false, nil
	}
	domain := domainOf(address)
	if s.primary != "" && domain == s.primary {
		return true, nil
	}
	_, listed, err := s.listedDomain(ctx, domain)
	if err != nil {
		return false, err
	}
	return listed, nil
}

func (s *Service) permit(ctx context.Context, caller Caller, inbox string, perm Permission) error {
	ok, err := s.allowed(ctx, caller, inbox, perm)
	if err != nil {
		return err
	}
	if !ok {
		return ErrForbidden
	}
	return nil
}

func (s *Service) allowed(ctx context.Context, caller Caller, inbox string, perm Permission) (bool, error) {
	if caller.Operator {
		return true, nil
	}
	if caller.Agent == "" {
		return false, nil
	}
	if s.db != nil {
		return s.db.HasGrant(ctx, caller.Agent, inbox, string(perm))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.grants {
		if item.agent == caller.Agent && item.inbox == inbox && item.perm == perm {
			return true, nil
		}
	}
	return false, nil
}
