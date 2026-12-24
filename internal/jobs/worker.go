// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/store"
)

const (
	// KindBulkGenerate creates addresses for an asynchronous Generate request.
	KindBulkGenerate = "bulk.generate"
	// KindCursorSweep asks the mail backend for changes since each inbox cursor.
	KindCursorSweep = "cursor.sweep"
	// KindRetentionSweep deletes messages older than the configured retention period.
	KindRetentionSweep = "retention.sweep"
	// KindPrune deletes finished jobs, finished webhook deliveries, old events, and spent send counters.
	KindPrune = "store.prune"

	defaultPoll        = 500 * time.Millisecond
	defaultLease       = 2 * time.Minute
	defaultMaxAttempts = 5
	defaultBaseBackoff = 5 * time.Second
	maxBackoff         = 10 * time.Minute
)

// Handler executes one claimed job payload.
type Handler func(ctx context.Context, payload json.RawMessage) error

var errPermanent = errors.New("permanent job error")

type permanentError struct {
	err error
}

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }
func (e permanentError) Is(target error) bool {
	return target == errPermanent
}

// Permanent marks an error so the worker fails the job instead of retrying it.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err: err}
}

type schedule struct {
	kind      string
	uniqueKey string
	interval  time.Duration
	immediate bool
}

// Worker claims and runs jobs from a store.Queue.
type Worker struct {
	queue       store.Queue
	handlers    map[string]Handler
	apart       []string
	schedules   []schedule
	now         func() time.Time
	poll        time.Duration
	lease       time.Duration
	maxAttempts int
	baseBackoff time.Duration
	onError     func(kind string, err error)
}

// New returns a Worker backed by queue.
func New(queue store.Queue) *Worker {
	return &Worker{
		queue:       queue,
		handlers:    map[string]Handler{},
		now:         func() time.Time { return time.Now().UTC() },
		poll:        defaultPoll,
		lease:       defaultLease,
		maxAttempts: defaultMaxAttempts,
		baseBackoff: defaultBaseBackoff,
	}
}

// Handle registers the handler for one job kind.
func (w *Worker) Handle(kind string, fn Handler) {
	w.handlers[kind] = fn
}

// Apart gives one job kind its own loop in Run, so that a long job of that kind does not
// hold back the others. Without it all kinds share one loop, one job at a time.
func (w *Worker) Apart(kind string) {
	w.apart = append(w.apart, kind)
}

// Every registers a periodic singleton job. Any replica may enqueue it;
// the queue's unique key ensures only one open job exists at a time.
func (w *Worker) Every(kind, uniqueKey string, interval time.Duration, immediate bool) {
	if interval <= 0 {
		return
	}
	w.schedules = append(w.schedules, schedule{
		kind:      kind,
		uniqueKey: uniqueKey,
		interval:  interval,
		immediate: immediate,
	})
}

// SetErrorHandler records errors reported while running jobs.
func (w *Worker) SetErrorHandler(fn func(kind string, err error)) {
	w.onError = fn
}

// RunOnce claims and executes at most one due job of any kind.
// The boolean is false when no job was due.
func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	return w.runOnce(ctx, store.Kinds{})
}

// runOnce keeps the hold on the job while its handler runs. When the hold is lost, the
// handler's context ends and nothing is written to the job: whoever holds it now does that.
func (w *Worker) runOnce(ctx context.Context, kinds store.Kinds) (bool, error) {
	job, ok, err := w.queue.ClaimJob(ctx, w.now(), w.lease, kinds)
	if err != nil || !ok {
		return false, err
	}
	fn, registered := w.handlers[job.Kind]
	if !registered {
		return true, w.finish(job, w.queue.FailJob(ctx, job.ID, job.Attempt, w.now(), fmt.Sprintf("unknown job kind: %s", job.Kind)))
	}
	held, release := w.hold(ctx, job)
	err = fn(held, job.Payload)
	release()
	if lost := context.Cause(held); err != nil && errors.Is(lost, store.ErrHoldLost) {
		return true, w.finish(job, lost)
	}
	if err != nil {
		w.report(job.Kind, err)
		if errors.Is(err, errPermanent) || job.Attempt >= w.maxAttempts {
			return true, w.finish(job, w.queue.FailJob(ctx, job.ID, job.Attempt, w.now(), err.Error()))
		}
		return true, w.finish(job, w.queue.RetryJob(ctx, job.ID, job.Attempt, w.now().Add(w.backoff(job.Attempt)), err.Error()))
	}
	return true, w.finish(job, w.queue.AckJob(ctx, job.ID, job.Attempt, w.now()))
}

// hold renews the lease on job until release is called. The returned context ends with
// store.ErrHoldLost as its cause when the job is no longer held, or when the lease is about to
// end and could not be renewed. release returns after the last renewal.
func (w *Worker) hold(ctx context.Context, job store.QueueJob) (held context.Context, release func()) {
	held, cancel := context.WithCancelCause(ctx)
	stop := make(chan struct{})
	stopped := make(chan struct{})
	every := w.lease / 4
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		ends := time.Now().Add(w.lease)
		for {
			select {
			case <-stop:
				return
			case <-held.Done():
				return
			case <-ticker.C:
			}
			asked := time.Now()
			// A renewal that hangs is given up in time for the next one.
			call, done := context.WithTimeout(held, every)
			err := w.queue.RenewJob(call, job.ID, job.Attempt, w.now().Add(w.lease))
			done()
			if err == nil {
				ends = asked.Add(w.lease)
				continue
			}
			if errors.Is(err, store.ErrHoldLost) {
				cancel(err)
				return
			}
			if !time.Now().Add(every).Before(ends) {
				cancel(fmt.Errorf("%w: it could not be renewed: %w", store.ErrHoldLost, err))
				return
			}
		}
	}()
	return held, func() {
		close(stop)
		<-stopped
		cancel(nil)
	}
}

// finish reports a lost hold and returns any other error of the last write to a job.
func (w *Worker) finish(job store.QueueJob, err error) error {
	if errors.Is(err, store.ErrHoldLost) {
		w.report(job.Kind, err)
		return nil
	}
	return err
}

func (w *Worker) report(kind string, err error) {
	if w.onError != nil {
		w.onError(kind, err)
	}
}

// Run schedules periodic jobs and claims queued work until ctx ends. It runs one job at a
// time, and beside that one job at a time of each kind given to Apart.
func (w *Worker) Run(ctx context.Context) {
	for _, s := range w.schedules {
		go w.runSchedule(ctx, s)
	}
	var loops sync.WaitGroup
	for _, kind := range w.apart {
		loops.Go(func() { w.claimLoop(ctx, store.Kinds{Only: []string{kind}}) })
	}
	w.claimLoop(ctx, store.Kinds{Except: w.apart})
	loops.Wait()
}

func (w *Worker) claimLoop(ctx context.Context, kinds store.Kinds) {
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for range 20 {
				ok, err := w.runOnce(ctx, kinds)
				if err != nil || !ok {
					break
				}
			}
		}
	}
}

func (w *Worker) runSchedule(ctx context.Context, s schedule) {
	enqueue := func() {
		if _, _, err := w.queue.Enqueue(ctx, s.kind, s.uniqueKey, []byte("{}"), w.now()); err != nil {
			w.report(s.kind, err)
		}
	}
	if s.immediate {
		enqueue()
	}
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			enqueue()
		}
	}
}

func (w *Worker) backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := w.baseBackoff
	for i := 1; i < attempt; i++ {
		if delay >= maxBackoff/2 {
			return maxBackoff
		}
		delay *= 2
	}
	if delay > maxBackoff {
		return maxBackoff
	}
	return delay
}
