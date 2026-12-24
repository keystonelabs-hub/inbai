// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

const (
	defaultSyncLimit = 50
	maxGenerate      = 10000
	generateBatch    = 200
)

// MaxOpenJobs is how many bulk jobs one agent may have waiting or running. The jobs of all
// callers take turns, so the cap bounds how long one agent can keep the others waiting.
// An operator is not capped.
const MaxOpenJobs = 5

// errJobLimit maps to ErrQuota, which transports answer with 429.
type errJobLimit struct{}

func (errJobLimit) Error() string {
	return fmt.Sprintf("job limit reached: an agent may have %d bulk jobs waiting or running; wait until one ends", MaxOpenJobs)
}

func (errJobLimit) Is(target error) bool { return target == ErrQuota }

// ErrInvalid is returned when a request cannot be carried out.
var ErrInvalid = errors.New("invalid request")

// ErrNotFound is returned when a job does not exist or the caller may not read it.
var ErrNotFound = errors.New("not found")

// Inbox is one address created by Generate or listed by ListInboxes.
// Permissions are the caller's grants on it when an agent lists its inboxes, and empty otherwise.
type Inbox struct {
	ID          string       `json:"id"`
	Address     string       `json:"address"`
	Permissions []Permission `json:"permissions,omitempty"`
}

// Job is a bulk create that did not finish inside the request.
type Job struct {
	ID      string  `json:"id"`
	Status  string  `json:"status"`
	Total   int     `json:"total"`
	Created int     `json:"created"`
	Inboxes []Inbox `json:"inboxes,omitempty"`
	// Existing lists the addresses that were already taken and not created.
	Existing []string `json:"existing,omitempty"`
	Error    string   `json:"error,omitempty"`

	// agent started the job. It is empty when an operator did.
	agent string
}

// GenerateRequest asks for many addresses in one domain.
// Domain is empty for the primary domain. createDomain decides whether the caller may use it.
// Wait runs the work before returning. Otherwise a count above the sync limit becomes a job.
type GenerateRequest struct {
	Prefix     string
	Domain     string
	Count      int
	QuotaBytes int64
	Wait       bool
	Progress   func(done, total int)
}

// GenerateResult is either the finished addresses or a job id.
// Existing lists the addresses that were already taken and not created.
type GenerateResult struct {
	Inboxes  []Inbox
	Existing []string
	JobID    string
}

// BulkPayload is the work stored in job_queue for an asynchronous Generate call.
// Domain is the full name of the domain, the primary domain's too.
type BulkPayload struct {
	JobID      string `json:"jobId"`
	Prefix     string `json:"prefix"`
	Domain     string `json:"domain"`
	Count      int    `json:"count"`
	QuotaBytes int64  `json:"quotaBytes,omitempty"`
}

func (s *Service) SyncLimit() int {
	if s.syncLimit > 0 {
		return s.syncLimit
	}
	return defaultSyncLimit
}

// SetSyncLimit sets how many addresses Generate will create inside the request when Wait is false.
func (s *Service) SetSyncLimit(n int) {
	s.syncLimit = n
}

// Generate creates count addresses. An operator may do that.
// An agent may do that when it holds inbox:provision on *.
// Local parts are prefix plus a zero-padded index, starting at 00000.
// The addresses are in req.Domain, or in the primary domain when it is empty. See createDomain.
// idemKey is the Idempotency-Key. A repeat of a completed key returns the same inboxes,
// or the same job id when the first request was queued. See reserve for a repeat that is
// still running or names a different request.
// An agent that already has MaxOpenJobs jobs waiting or running gets ErrQuota for one more.
func (s *Service) Generate(ctx context.Context, caller Caller, req GenerateRequest, idemKey string) (GenerateResult, error) {
	if err := s.permitProvision(ctx, caller); err != nil {
		return GenerateResult{}, err
	}
	domain, err := s.createDomain(ctx, caller, req.Domain)
	if err != nil {
		return GenerateResult{}, err
	}
	// From here the request names its domain in full, the primary domain's too. The request
	// hash and a queued job always did, so a key stored before domains were listed still matches.
	req.Domain = s.placed(domain)
	prefix := strings.ToLower(strings.TrimSpace(req.Prefix))
	if prefix == "" || strings.ContainsAny(prefix, " @/\t") {
		return GenerateResult{}, fmt.Errorf("%w: prefix is not a local part", ErrInvalid)
	}
	if req.Count < 1 || req.Count > maxGenerate {
		return GenerateResult{}, fmt.Errorf("%w: count must be from 1 to %d", ErrInvalid, maxGenerate)
	}
	if req.Domain == "" {
		return GenerateResult{}, fmt.Errorf("%w: generate needs a domain", ErrInvalid)
	}
	if req.QuotaBytes < 0 {
		return GenerateResult{}, fmt.Errorf("%w: quotaBytes must be zero or greater", ErrInvalid)
	}
	if req.QuotaBytes != 0 && !s.quotaAllowed(caller, req.QuotaBytes) {
		return GenerateResult{}, fmt.Errorf("%w: an agent may not set quotaBytes above the server default of %d", ErrForbidden, s.storageQuota)
	}
	// The key is bound to the caller only. Prefix, count, and domain are in the hash, so the
	// same key with another prefix, count, or domain is ErrKeyReused instead of a separate request.
	key, err := idempotencyKey(caller, "", idemKey)
	if err != nil {
		return GenerateResult{}, err
	}
	hold, saved, done, err := s.reserve(ctx, kindGenerate, key, generateHash(s.mail, prefix, req))
	if err != nil {
		return GenerateResult{}, err
	}
	if !done {
		saved, done, err = s.legacyGenerate(ctx, caller, prefix, req.Count, idemKey)
		if err != nil {
			s.release(ctx, hold)
			return GenerateResult{}, err
		}
		if done && domain != "" {
			// An older row has no domain: its inboxes are in the primary domain. The same key
			// with another domain is a different request.
			s.release(ctx, hold)
			return GenerateResult{}, ErrKeyReused
		}
		if done {
			// Bind the older answer to this request, so a different one is ErrKeyReused from now on.
			if err := s.complete(ctx, hold, saved); err != nil {
				return GenerateResult{}, err
			}
		}
	}
	if done {
		var result GenerateResult
		if err := json.Unmarshal([]byte(saved), &result); err != nil {
			return GenerateResult{}, err
		}
		return result, nil
	}
	result, err := s.generate(ctx, caller, req, prefix)
	if err != nil {
		s.release(ctx, hold)
		return GenerateResult{}, err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return GenerateResult{}, err
	}
	if err := s.complete(ctx, hold, string(raw)); err != nil {
		return GenerateResult{}, err
	}
	return result, nil
}

// generate does the work of a Generate call that holds its key. Inside the sync limit or
// with Wait it creates the addresses. Otherwise it queues a job and returns its id, and the
// job is then the durable record of the request.
func (s *Service) generate(ctx context.Context, caller Caller, req GenerateRequest, prefix string) (GenerateResult, error) {
	quotaBytes := req.QuotaBytes
	if quotaBytes == 0 {
		quotaBytes = s.storageQuota
	}
	specs := make([]mailbackend.InboxSpec, req.Count)
	for i := range specs {
		specs[i] = mailbackend.InboxSpec{
			Local:      fmt.Sprintf("%s%05d", prefix, i),
			Domain:     s.specDomain(req.Domain),
			QuotaBytes: quotaBytes,
		}
	}
	if req.Wait || req.Count <= s.SyncLimit() {
		made, existing, err := s.createAll(ctx, specs, req.Domain, req.Progress, nil)
		if err != nil {
			return GenerateResult{}, err
		}
		return GenerateResult{Inboxes: made, Existing: existing}, nil
	}
	id, err := newID()
	if err != nil {
		return GenerateResult{}, err
	}
	job := &Job{ID: id, Status: "running", Total: req.Count}
	if !caller.Operator {
		job.agent = caller.Agent
	}
	if err := s.putJob(ctx, job, BulkPayload{
		JobID:      id,
		Prefix:     prefix,
		Domain:     req.Domain,
		Count:      req.Count,
		QuotaBytes: quotaBytes,
	}); err != nil {
		return GenerateResult{}, err
	}
	if s.db == nil {
		go s.finishJob(job, specs, req.Domain)
	}
	return GenerateResult{JobID: id}, nil
}

// RunBulkJob executes one queued bulk-create job and updates its status row.
// With a database the job row is read before each batch of addresses. When it is gone,
// because the agent that started the job was deleted, or when it already has a result,
// nothing more is created and the result is nil: the queue entry is done, not failed.
// An agent's job also stops before a batch the agent may no longer create. See mayGoOn.
// The row of a failed job lists the inboxes that were created before the error.
// When ctx ends, the run stops and writes no result, so that another run can.
// The row of a failed job holds jobErrorText. The returned error has the full text and the
// job id, for the log.
func (s *Service) RunBulkJob(ctx context.Context, payload BulkPayload) error {
	quotaBytes := payload.QuotaBytes
	if quotaBytes == 0 {
		quotaBytes = s.storageQuota
	}
	specs := make([]mailbackend.InboxSpec, payload.Count)
	for i := range specs {
		specs[i] = mailbackend.InboxSpec{
			Local:      fmt.Sprintf("%s%05d", payload.Prefix, i),
			Domain:     s.specDomain(payload.Domain),
			QuotaBytes: quotaBytes,
		}
	}
	if s.db == nil {
		_, _, err := s.createAll(ctx, specs, payload.Domain, nil, nil)
		return err
	}
	// The caller logs the error, and the id leads from the general text a reader gets to it.
	named := func(err error) error { return fmt.Errorf("job %s: %w", payload.JobID, err) }
	live := func(ctx context.Context) error {
		row, ok, err := s.db.Job(ctx, payload.JobID)
		if err != nil {
			return err
		}
		if !ok || row.Status != "running" {
			return errJobGone
		}
		return s.mayGoOn(ctx, row.Agent, payload.Domain)
	}
	made, existing, err := s.createAll(ctx, specs, payload.Domain, nil, live)
	if errors.Is(err, errJobGone) {
		return nil
	}
	if err != nil && ctx.Err() != nil {
		return named(err)
	}
	row := store.JobRow{ID: payload.JobID, Total: payload.Count, Inboxes: []byte("[]")}
	if len(made)+len(existing) > 0 {
		raw, encErr := encodeJobInboxes(made, existing)
		if encErr == nil {
			row.Created = len(made)
			row.Inboxes = raw
		} else if err == nil {
			err = encErr
		}
	}
	if err != nil {
		row.Status = "failed"
		row.Reason = jobErrorText(payload.JobID, err)
		row.Error = row.Reason
		_ = s.db.UpdateJob(ctx, row)
		return named(err)
	}
	row.Status = "done"
	return s.db.UpdateJob(ctx, row)
}

// Job returns a copy of a bulk-create job.
// An operator may read any job. An agent may read a job it started, and only while it
// holds inbox:provision on *, because the job lists the inboxes that grant created.
// Any other caller gets ErrNotFound, the same as for an unknown id.
// A job with no recorded agent was started by an operator or predates the record.
func (s *Service) Job(ctx context.Context, caller Caller, id string) (Job, error) {
	if !caller.Operator {
		ok, err := s.allowed(ctx, caller, provisionScope, PermProvision)
		if err != nil {
			return Job{}, err
		}
		if !ok {
			return Job{}, ErrNotFound
		}
	}
	job, err := s.loadJob(ctx, id)
	if err != nil {
		return Job{}, err
	}
	if !caller.Operator && (caller.Agent == "" || job.agent != caller.Agent) {
		return Job{}, ErrNotFound
	}
	return job, nil
}

func (s *Service) loadJob(ctx context.Context, id string) (Job, error) {
	if s.db != nil {
		row, ok, err := s.db.Job(ctx, id)
		if err != nil {
			return Job{}, err
		}
		if !ok {
			return Job{}, ErrNotFound
		}
		job := Job{ID: row.ID, Status: row.Status, Total: row.Total, Created: row.Created, Error: row.Reason, agent: row.Agent}
		if row.Status == "failed" && row.Reason == "" {
			// An older inbaid wrote the row. It stored the full text, in row.Error.
			job.Error = hiddenJobError(row.ID)
		}
		if len(row.Inboxes) > 0 && string(row.Inboxes) != "[]" {
			if err := decodeJobInboxes(row.Inboxes, &job); err != nil {
				return Job{}, err
			}
		}
		return job, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[id]
	if !ok {
		return Job{}, ErrNotFound
	}
	return copyJob(job), nil
}

// putJob stores a new job. With a database it is queued too, for a worker that calls RunBulkJob.
// An agent that already has MaxOpenJobs open jobs is errJobLimit and nothing is stored.
func (s *Service) putJob(ctx context.Context, job *Job, payload BulkPayload) error {
	if s.db != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		row := store.JobRow{ID: job.ID, Status: job.Status, Total: job.Total, Inboxes: []byte("[]"), Agent: job.agent}
		ok, err := s.db.QueueBulkJob(ctx, row, raw, s.now().UTC(), MaxOpenJobs)
		if err == nil && !ok {
			err = errJobLimit{}
		}
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if job.agent != "" {
		open := 0
		for _, other := range s.jobs {
			if other.agent == job.agent && other.Status == "running" {
				open++
			}
		}
		if open >= MaxOpenJobs {
			return errJobLimit{}
		}
	}
	if s.jobs == nil {
		s.jobs = map[string]*Job{}
	}
	s.jobs[job.ID] = job
	return nil
}

// finishJob runs a job that Generate queued without a database. The job must still be in s.jobs
// before each batch of addresses, or nothing more is created and no result is written: a
// delete of the agent that started it removed it. It stops as RunBulkJob does when the agent
// may no longer create the addresses.
func (s *Service) finishJob(job *Job, specs []mailbackend.InboxSpec, domain string) {
	live := func(ctx context.Context) error {
		if !s.jobLive(job) {
			return errJobGone
		}
		return s.mayGoOn(ctx, job.agent, domain)
	}
	made, existing, err := s.createAll(context.Background(), specs, domain, nil, live)
	if errors.Is(err, errJobGone) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jobs[job.ID] != job {
		return
	}
	if err != nil {
		s.logger().Error("a bulk job failed", "job", job.ID, "error", err.Error())
	}
	job.Inboxes = made
	job.Existing = existing
	job.Created = len(made)
	if err != nil {
		job.Status = "failed"
		job.Error = jobErrorText(job.ID, err)
		return
	}
	job.Status = "done"
}

// jobLive reports whether job is still the job s.jobs holds under its id.
func (s *Service) jobLive(job *Job) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jobs[job.ID] == job
}

// errJobStopped ends a job whose agent may no longer create the addresses. The text is for
// the caller that reads the job. It names no domain: the agent may not have named one.
type errJobStopped string

func (e errJobStopped) Error() string {
	return "stopped: " + string(e) + "; the inboxes created before that are kept"
}

// mayGoOn checks before a batch of a job's addresses that agent, who started the job, may still
// create them: it is not suspended, it holds inbox:provision on *, and domain, a full name, is
// open to agents. If not, the answer is errJobStopped. An operator's job has no agent and goes on.
func (s *Service) mayGoOn(ctx context.Context, agent, domain string) error {
	if agent == "" {
		return nil
	}
	stopped, err := s.suspended(ctx, agent)
	if err != nil {
		return err
	}
	if stopped {
		return errJobStopped("the agent is suspended")
	}
	caller := Caller{Agent: agent}
	ok, err := s.allowed(ctx, caller, provisionScope, PermProvision)
	if err != nil {
		return err
	}
	if !ok {
		return errJobStopped("the agent no longer has the grant to create inboxes in bulk")
	}
	_, err = s.createDomain(ctx, caller, domain)
	if errors.Is(err, ErrForbidden) {
		return errJobStopped("the domain is not open to agents")
	}
	return err
}

// jobErrorText is what a reader of the failed job id sees of err. As in the API's other answers,
// that is the text of this package's own errors and the mail server's reason for a refusal. Any
// other error can name hosts, accounts, and database errors, so it is only in the log.
func jobErrorText(id string, err error) string {
	if errors.Is(err, mailbackend.ErrBusy) {
		return mailbackend.ErrBusy.Error()
	}
	var stopped errJobStopped
	if errors.As(err, &stopped) || errors.Is(err, ErrConflict) || errors.Is(err, ErrInvalid) || errors.Is(err, mailbackend.ErrInvalid) {
		return err.Error()
	}
	var refused *mailbackend.RefusedError
	if errors.As(err, &refused) {
		return "mail server refused the request: " + refused.Error()
	}
	return hiddenJobError(id)
}

func hiddenJobError(id string) string {
	return "internal error, see the server log for job " + id
}

// errJobGone stops createAll when the job it runs for was removed or already has a result.
var errJobGone = errors.New("job is gone")

// createAll creates the addresses and returns the new inboxes and the
// addresses that were already taken. Those are skipped, not returned as
// inboxes. When every address was taken, nothing was created and it is ErrConflict.
// domain is the full name of the domain the addresses are in.
// live, when set, is asked before each batch whether the job is still to be done. When it returns
// an error, createAll stops with that error.
// Inboxes created before an error stay, and are returned with it. That includes those of the
// batch that failed, as far as the backend named them.
func (s *Service) createAll(ctx context.Context, specs []mailbackend.InboxSpec, domain string, progress func(done, total int), live func(context.Context) error) ([]Inbox, []string, error) {
	made := make([]Inbox, 0, len(specs))
	var existing []string
	for start := 0; start < len(specs); start += generateBatch {
		if err := ctx.Err(); err != nil {
			return made, existing, err
		}
		if live != nil {
			if err := live(ctx); err != nil {
				return made, existing, err
			}
		}
		end := start + generateBatch
		if end > len(specs) {
			end = len(specs)
		}
		ids, createErr := s.mail.CreateInboxes(ctx, specs[start:end])
		if len(ids) > end-start || createErr == nil && len(ids) != end-start {
			return made, existing, cmp.Or(createErr, fmt.Errorf("created %d addresses, want %d", len(ids), end-start))
		}
		// A new inbox starts with nothing stored for its id. The mail server may give it the
		// id of an inbox that is gone. When that fails, every inbox of this batch is deleted.
		var fresh []string
		for _, id := range ids {
			if id != "" {
				fresh = append(fresh, id)
			}
		}
		for _, id := range fresh {
			if err := s.clearInbox(ctx, id); err != nil {
				s.dropCreated(ctx, fresh...)
				return made, existing, cmp.Or(createErr, err)
			}
		}
		before := len(made)
		for i, id := range ids {
			address := specs[start+i].Local + "@" + domain
			if id != "" {
				made = append(made, Inbox{ID: id, Address: address})
			} else if createErr == nil {
				existing = append(existing, address)
			}
		}
		for _, inbox := range made[before:] {
			if err := s.BindInbox(ctx, inbox.ID, inbox.Address); err != nil {
				return made, existing, cmp.Or(createErr, err)
			}
		}
		if createErr != nil {
			return made, existing, createErr
		}
		if progress != nil {
			progress(len(made)+len(existing), len(specs))
		}
	}
	if len(made) == 0 && len(existing) > 0 {
		return nil, nil, fmt.Errorf("%w: all %d addresses already exist, none was created", ErrConflict, len(existing))
	}
	return made, existing, nil
}

// jobInboxes is a job row's inboxes value when some addresses already
// existed. Without any, the value is the bare inbox array, as in older rows.
type jobInboxes struct {
	Inboxes  []Inbox  `json:"inboxes"`
	Existing []string `json:"existing"`
}

func encodeJobInboxes(made []Inbox, existing []string) ([]byte, error) {
	if len(existing) == 0 {
		return json.Marshal(made)
	}
	return json.Marshal(jobInboxes{Inboxes: made, Existing: existing})
}

func decodeJobInboxes(raw []byte, job *Job) error {
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && trimmed[0] == '{' {
		var both jobInboxes
		if err := json.Unmarshal(trimmed, &both); err != nil {
			return err
		}
		job.Inboxes, job.Existing = both.Inboxes, both.Existing
		return nil
	}
	return json.Unmarshal(raw, &job.Inboxes)
}

// legacyGenerate is the payload an older server stored for a completed generate. Those rows
// are keyed by caller, prefix, and count, and have no request hash. Keys held in memory do
// not outlive the process, so only the database has them. The payload is a GenerateResult
// in JSON, the same as the payload complete stores now.
func (s *Service) legacyGenerate(ctx context.Context, caller Caller, prefix string, count int, idemKey string) (string, bool, error) {
	key, err := idempotencyKey(caller, prefix+"\n"+strconv.Itoa(count), idemKey)
	if err != nil || s.db == nil || key == "" {
		return "", false, err
	}
	return s.db.Idempotency(ctx, kindGenerate, key)
}

func copyJob(job *Job) Job {
	out := *job
	if job.Inboxes != nil {
		out.Inboxes = append([]Inbox(nil), job.Inboxes...)
	}
	if job.Existing != nil {
		out.Existing = append([]string(nil), job.Existing...)
	}
	return out
}

func newID() (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}
