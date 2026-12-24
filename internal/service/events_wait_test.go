// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/events"
	"github.com/keystonelabs-hub/inbai/internal/store"
)

// hookLog runs onRead after each read of the feed and before the caller gets the records.
type hookLog struct {
	store.Log
	mu     sync.Mutex
	reads  int
	onRead func(read int)
	fail   error
}

func (l *hookLog) Since(ctx context.Context, inbox string, after int64, limit int) ([]store.Record, error) {
	records, err := l.Log.Since(ctx, inbox, after, limit)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reads++
	if l.onRead != nil {
		l.onRead(l.reads)
	}
	if l.fail != nil {
		return nil, l.fail
	}
	return records, err
}

type suspendedAgents map[string]bool

func (a suspendedAgents) Suspended(agent string) (bool, error) { return a[agent], nil }

func waitService(log store.Log) *Service {
	svc := New(&eventMail{})
	svc.SetFeed(events.New(log))
	svc.Allow("ada", "inbox-a", PermRead)
	return svc
}

func putMail(t *testing.T, log store.Log, inbox string) {
	t.Helper()
	if err := log.Put(context.Background(), inbox, "", "s1", []store.Record{{MessageID: "m", Kind: "created"}}); err != nil {
		t.Fatal(err)
	}
}

func (s *Service) waitingCalls(agent string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waiting[agent]
}

// The time in these tests is the fake clock of synctest, so they take no real time.
func TestAnAgentMayHaveTenWaitingCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := &store.Memory{}
		svc := waitService(log)
		svc.Allow("ada", "inbox-b", PermRead)
		svc.Allow("eve", "inbox-a", PermRead)
		ctx := context.Background()
		ada := Caller{Agent: "ada"}
		var open sync.WaitGroup
		for n := range MaxWaitingCalls {
			inbox := []string{"inbox-a", "inbox-b"}[n%2]
			open.Go(func() {
				if _, err := svc.Events(ctx, ada, inbox, 0, 25*time.Second); err != nil {
					t.Errorf("wait %d: %v", n+1, err)
				}
			})
		}
		synctest.Wait()

		_, err := svc.Events(ctx, ada, "inbox-a", 0, 25*time.Second)
		if !errors.Is(err, ErrQuota) || !strings.Contains(err.Error(), "10 open waiting calls") {
			t.Fatalf("the call after ten = %v, want a clear ErrQuota", err)
		}
		// A call that does not wait is not counted, and neither is another caller.
		if _, err := svc.Events(ctx, ada, "inbox-a", 0, 0); err != nil {
			t.Fatalf("a call that does not wait: %v", err)
		}
		for _, other := range []Caller{{Agent: "eve"}, {Operator: true}} {
			if _, err := svc.Events(ctx, other, "inbox-a", 0, time.Second); err != nil {
				t.Fatalf("another caller %+v: %v", other, err)
			}
		}
		// A caller without the grant hears that first.
		if _, err := svc.Events(ctx, ada, "inbox-c", 0, time.Second); !errors.Is(err, ErrForbidden) {
			t.Fatalf("no grant: %v, want ErrForbidden", err)
		}
		open.Wait()
		if _, err := svc.Events(ctx, ada, "inbox-a", 0, time.Second); err != nil {
			t.Fatalf("after the ten ended: %v", err)
		}
	})
}

func TestTheOperatorMayHaveMoreWaitingCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc := waitService(&store.Memory{})
		var open sync.WaitGroup
		for range 3 * MaxWaitingCalls {
			open.Go(func() {
				if _, err := svc.Events(context.Background(), operator, "inbox-a", 0, 25*time.Second); err != nil {
					t.Error(err)
				}
			})
		}
		open.Wait()
	})
}

func TestAWaitingCallStopsCountingWhenItEnds(t *testing.T) {
	broken := errors.New("database down")
	ada := Caller{Agent: "ada"}
	for name, tc := range map[string]struct {
		end  func(log *hookLog, svc *Service, cancel func())
		want error
	}{
		"timeout":   {func(*hookLog, *Service, func()) {}, nil},
		"cancelled": {func(_ *hookLog, _ *Service, cancel func()) { cancel() }, context.Canceled},
		"new mail": {func(log *hookLog, _ *Service, _ func()) {
			_ = log.Put(context.Background(), "inbox-a", "", "s1", []store.Record{{MessageID: "m", Kind: "created"}})
		}, nil},
		"failed read": {func(log *hookLog, _ *Service, _ func()) {
			log.mu.Lock()
			log.fail = broken
			log.mu.Unlock()
		}, broken},
		"removed grant": {func(log *hookLog, svc *Service, _ func()) {
			_ = svc.Revoke(operator, "ada", "inbox-a", PermRead)
			_ = log.Put(context.Background(), "inbox-a", "", "s1", []store.Record{{MessageID: "m", Kind: "created"}})
		}, ErrForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				log := &hookLog{Log: &store.Memory{}}
				svc := waitService(log)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				var open sync.WaitGroup
				for range MaxWaitingCalls {
					open.Go(func() {
						if _, err := svc.Events(ctx, ada, "inbox-a", 0, 25*time.Second); !errors.Is(err, tc.want) {
							t.Errorf("err %v, want %v", err, tc.want)
						}
					})
				}
				synctest.Wait()
				if got := svc.waitingCalls("ada"); got != MaxWaitingCalls {
					t.Fatalf("waiting = %d, want %d", got, MaxWaitingCalls)
				}
				tc.end(log, svc, cancel)
				open.Wait()
				if got := svc.waitingCalls("ada"); got != 0 {
					t.Fatalf("waiting = %d after all calls ended, want 0", got)
				}
			})
		})
	}
}

func TestNewMailEndsAWaitWithinASecondWithFewReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := &hookLog{Log: &store.Memory{}}
		svc := waitService(log)
		start := time.Now()
		arrival := 7*time.Second + 123*time.Millisecond
		time.AfterFunc(arrival, func() { putMail(t, log, "inbox-a") })
		records, err := svc.Events(context.Background(), Caller{Agent: "ada"}, "inbox-a", 0, 25*time.Second)
		if err != nil || len(records) != 1 {
			t.Fatalf("records %+v, err %v", records, err)
		}
		if late := time.Since(start) - arrival; late > time.Second {
			t.Errorf("returned %s after the mail was recorded, want within a second", late)
		}
		log.reads = 0
		start = time.Now()
		if records, err := svc.Events(context.Background(), Caller{Agent: "ada"}, "inbox-a", 1, 25*time.Second); err != nil || len(records) != 0 {
			t.Fatalf("records %+v, err %v", records, err)
		}
		if waited := time.Since(start); waited != 25*time.Second || log.reads > 60 {
			t.Errorf("waited %s with %d reads, want 25s and at most 60", waited, log.reads)
		}
	})
}

// A caller that loses access after the feed was read gets nothing, also when the events were
// there at once.
func TestEventsAreNotReturnedToACallerThatLostAccess(t *testing.T) {
	ctx := context.Background()
	ada := Caller{Agent: "ada"}
	for name, lose := range map[string]func(*testing.T, *Service){
		"grant removed": func(t *testing.T, svc *Service) {
			if err := svc.Revoke(operator, "ada", "inbox-a", PermRead); err != nil {
				t.Error(err)
			}
		},
		"read on another inbox only": func(_ *testing.T, svc *Service) {
			_ = svc.Revoke(operator, "ada", "inbox-a", PermRead)
			svc.Allow("ada", "inbox-b", PermRead)
		},
		"send but no read": func(_ *testing.T, svc *Service) {
			_ = svc.Revoke(operator, "ada", "inbox-a", PermRead)
			svc.Allow("ada", "inbox-a", PermSend)
		},
		"suspended": func(_ *testing.T, svc *Service) { svc.SetSuspensions(suspendedAgents{"ada": true}) },
	} {
		for _, arrives := range []int{1, 2} { // the read that finds the mail
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					log := &hookLog{Log: &store.Memory{}}
					svc := waitService(log)
					if arrives == 1 {
						putMail(t, log, "inbox-a")
					}
					log.onRead = func(read int) {
						if read == arrives-1 {
							putMail(t, log, "inbox-a")
						}
						if read == arrives {
							lose(t, svc)
						}
					}
					records, err := svc.Events(ctx, ada, "inbox-a", 0, 25*time.Second)
					if !errors.Is(err, ErrForbidden) || len(records) != 0 {
						t.Fatalf("records %+v, err %v, want ErrForbidden and none", records, err)
					}
				})
			})
		}
	}
	t.Run("suspension cannot be read", func(t *testing.T) {
		log := &store.Memory{}
		svc := waitService(log)
		putMail(t, log, "inbox-a")
		down := errors.New("database down")
		svc.SetSuspensions(unreadableSuspensions{err: down})
		if records, err := svc.Events(ctx, ada, "inbox-a", 0, 0); !errors.Is(err, down) || len(records) != 0 {
			t.Fatalf("records %+v, err %v, want the error and none", records, err)
		}
	})
}
