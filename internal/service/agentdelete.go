// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/keystonelabs-hub/inbai/internal/store"
)

// DeleteAgent removes an agent and everything inbAI keeps for it: client credentials, keys,
// its registration, sign-in connections and their tokens, reconnect codes, grants, its
// webhooks and their queued deliveries, bulk jobs with their queue entries, idempotency keys,
// and its suspension. Audit rows stay. Only an operator may do that, also for an agent's own name.
// A bulk job of the agent that is running creates no further batch of addresses and writes
// no result. Inboxes from a batch it already made stay, with no grant for the agent.
//
// An agent that owns an inbox is ErrConflict, naming the inboxes, and nothing is deleted.
// An unknown name is ErrNotFound. With a database the delete is one transaction,
// store.DeleteAgent. Without one it is done under the service lock, which every grant
// check takes, and the credentials are forgotten inside it. Grant, Share, and the owner grants
// of a new inbox check the agent again under that lock. Either way a request sees the
// agent whole or not at all, and a token issued before is refused on its next call.
// A new agent with the same name later starts with nothing.
func (s *Service) DeleteAgent(ctx context.Context, caller Caller, identities Identities, agent string) error {
	if !caller.Operator {
		return ErrForbidden
	}
	if identities == nil || agent == "" {
		return fmt.Errorf("%w: credentials are not configured", ErrInvalid)
	}
	if agent == operatorActor {
		return fmt.Errorf("%w: %s is reserved for the operator", ErrInvalid, operatorActor)
	}
	// Every idempotency key the agent stored starts with this. See idempotencyKey.
	prefix := agent + "\n"
	var owned, inboxes []string
	var found bool
	var err error
	if s.db != nil {
		owned, found, err = s.db.DeleteAgent(ctx, store.AgentDelete{Agent: agent, Owner: string(PermOwner), KeyPrefix: prefix})
		if err == nil && found && len(owned) == 0 {
			err = identities.Forget(agent)
		}
	} else {
		owned, inboxes, found, err = s.deleteAgentInMemory(identities, agent, prefix)
	}
	if err != nil {
		return fmt.Errorf("delete agent %s: %w", agent, err)
	}
	if !found {
		return fmt.Errorf("%w: no agent named %s", ErrNotFound, agent)
	}
	if len(owned) > 0 {
		return fmt.Errorf("%w: agent %s owns inboxes %s; delete them first", ErrConflict, agent, strings.Join(owned, ", "))
	}
	if s.feed != nil && s.db == nil {
		if err := s.forgetAgentWebhooks(ctx, agent, inboxes); err != nil {
			return fmt.Errorf("delete agent %s: %w", agent, err)
		}
	}
	return s.record(ctx, caller, "agent.delete", agent)
}

// deleteAgentInMemory is store.DeleteAgent for a service without a database. inboxes are
// those the agent held a grant on, where its webhooks can be.
func (s *Service) deleteAgentInMemory(identities Identities, agent, prefix string) (owned, inboxes []string, found bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	for _, item := range s.grants {
		if item.agent != agent {
			continue
		}
		found = true
		if item.perm == PermOwner {
			owned = append(owned, item.inbox)
		}
		if !seen[item.inbox] {
			seen[item.inbox] = true
			inboxes = append(inboxes, item.inbox)
		}
	}
	if !found {
		if found, err = identities.Exists(agent); err != nil || !found {
			return nil, nil, false, err
		}
	}
	if len(owned) > 0 {
		return owned, nil, true, nil
	}
	// The credentials go first, so no new token is issued while the rest is removed.
	if err := identities.Forget(agent); err != nil {
		return nil, nil, false, err
	}
	kept := s.grants[:0]
	for _, item := range s.grants {
		if item.agent != agent {
			kept = append(kept, item)
		}
	}
	s.grants = kept
	if s.deletes == nil {
		s.deletes = map[string]uint64{}
	}
	s.deletes[agent]++
	for id := range s.idem {
		// An entry is stored under its kind, a newline, and the key.
		if _, key, _ := strings.Cut(id, "\n"); strings.HasPrefix(key, prefix) {
			delete(s.idem, id)
		}
	}
	for id, job := range s.jobs {
		if job.agent == agent {
			delete(s.jobs, id)
		}
	}
	return nil, inboxes, true, nil
}

// forgetAgentWebhooks removes the agent's webhooks on inboxes from a feed without a database.
// An operator's webhook stays.
func (s *Service) forgetAgentWebhooks(ctx context.Context, agent string, inboxes []string) error {
	for _, inbox := range inboxes {
		subs, err := s.feed.Subscriptions(ctx, inbox)
		if err != nil {
			return err
		}
		for _, sub := range subs {
			if sub.Agent != agent || sub.Operator {
				continue
			}
			if err := s.feed.Unsubscribe(ctx, sub.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// deletesOf is how many times DeleteAgent removed agent without a database. An owned create
// notes it before the agent is let in. See ownInMemory.
func (s *Service) deletesOf(agent string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deletes[agent]
}
