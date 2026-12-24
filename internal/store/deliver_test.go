// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMemoryClaimsOneDeliveryPerSubscription(t *testing.T) {
	checkOneInFlight(t, &Memory{})
}

func TestPostgresClaimsOneDeliveryPerSubscription(t *testing.T) {
	checkOneInFlight(t, openTestDB(t))
}

// checkOneInFlight holds a subscription's delivery in flight, so its next one waits while
// another subscription's goes, until the first finishes or its lease ends.
func checkOneInFlight(t *testing.T, log Log) {
	t.Helper()
	ctx := context.Background()
	for _, id := range []string{"a", "b"} {
		if err := log.Subscribe(ctx, Subscription{ID: id, Agent: "ada", Inbox: "inbox-" + id, URL: "https://agent.example/" + id, Secret: "s"}, 0); err != nil {
			t.Fatal(err)
		}
	}
	for _, inbox := range []string{"inbox-a", "inbox-b"} {
		if err := log.Put(ctx, inbox, "", "s1", []Record{{MessageID: "m1", Kind: "created"}, {MessageID: "m2", Kind: "created"}}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Add(time.Second)
	first, ok, err := log.Claim(ctx, now, 0)
	if err != nil || !ok || first.SubscriptionID != "a" || first.Event.MessageID != "m1" {
		t.Fatalf("first %+v ok %v err %v", first, ok, err)
	}
	other, ok, err := log.Claim(ctx, now, 0)
	if err != nil || !ok || other.SubscriptionID != "b" || other.Event.MessageID != "m1" {
		t.Fatalf("a's second delivery must wait; got %+v ok %v err %v", other, ok, err)
	}
	if got, ok, err := log.Claim(ctx, now, 0); err != nil || ok {
		t.Fatalf("both webhooks are busy, claimed %+v err %v", got, err)
	}
	if err := log.Ack(ctx, first.ID, now); err != nil {
		t.Fatal(err)
	}
	next, ok, err := log.Claim(ctx, now, 0)
	if err != nil || !ok || next.SubscriptionID != "a" || next.Event.MessageID != "m2" {
		t.Fatalf("after the ack %+v ok %v err %v", next, ok, err)
	}
	if err := log.Ack(ctx, next.ID, now); err != nil {
		t.Fatal(err)
	}
	// b's delivery is never acknowledged, as when a process stops mid-post. Its lease
	// ends and the same delivery is claimed again before b's later one.
	again, ok, err := log.Claim(ctx, now.Add(31*time.Second), 0)
	if err != nil || !ok || again.ID != other.ID || again.Attempt != 2 {
		t.Fatalf("after the lease %+v ok %v err %v", again, ok, err)
	}
}

func TestMemoryLateOutcomes(t *testing.T) {
	checkLateOutcomes(t, &Memory{})
}

func TestPostgresLateOutcomes(t *testing.T) {
	checkLateOutcomes(t, openTestDB(t))
}

// checkLateOutcomes reports outcomes from a sender whose lease ended. A delivery the
// receiver took is recorded as delivered, a finished delivery is not changed again, and
// another delivery's lease is left alone.
func checkLateOutcomes(t *testing.T, log subscriptionLog) {
	t.Helper()
	ctx := context.Background()
	if err := log.Subscribe(ctx, Subscription{ID: "a", Agent: "ada", Inbox: "inbox-a", URL: "https://agent.example/a", Secret: "s"}, 0); err != nil {
		t.Fatal(err)
	}
	if err := log.Put(ctx, "inbox-a", "", "s1", []Record{{MessageID: "m1", Kind: "created"}, {MessageID: "m2", Kind: "created"}, {MessageID: "m3", Kind: "created"}}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Second)
	later := now.Add(31 * time.Second)
	claim := func(at time.Time, want string, attempt int) Delivery {
		t.Helper()
		got, ok, err := log.Claim(ctx, at, 0)
		if err != nil || !ok || got.Event.MessageID != want || got.Attempt != attempt {
			t.Fatalf("want %s attempt %d, got %+v ok %v err %v", want, attempt, got, ok, err)
		}
		return got
	}
	first := claim(now, "m1", 1)
	claim(later, "m1", 2)
	// The first sender gives up while the second is posting, and the second succeeds.
	if err := log.Fail(ctx, first.ID, later); err != nil {
		t.Fatal(err)
	}
	if err := log.Ack(ctx, first.ID, later); err != nil {
		t.Fatal(err)
	}
	second := claim(later, "m2", 1)
	if err := log.Retry(ctx, first.ID, later); err != nil {
		t.Fatal(err)
	}
	if err := log.Fail(ctx, first.ID, later); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := log.Claim(ctx, later, 0); err != nil || ok {
		t.Fatalf("a late outcome for %d released %d's lease: claimed %+v err %v", first.ID, second.ID, got, err)
	}
	if err := log.Ack(ctx, second.ID, later); err != nil {
		t.Fatal(err)
	}
	claim(later, "m3", 1)
	snap, err := log.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range snap.Deliveries {
		if row.ID == first.ID && (!row.Done || row.Failed) {
			t.Fatalf("delivery the receiver took: %+v", row)
		}
	}
}

func TestPostgresRetryWaitsAcrossAReopen(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.Subscribe(ctx, Subscription{ID: "a", Agent: "ada", Inbox: "inbox-a", URL: "https://agent.example/a", Secret: "s"}, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.Put(ctx, "inbox-a", "", "s1", []Record{{MessageID: "m1", Kind: "created"}}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Second)
	claimed, ok, err := db.Claim(ctx, now, 0)
	if err != nil || !ok {
		t.Fatalf("claim ok %v err %v", ok, err)
	}
	if err := db.Retry(ctx, claimed.ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	reopened, err := Open(ctx, os.Getenv("INBAI_TEST_DATABASE"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if got, ok, err := reopened.Claim(ctx, now.Add(10*time.Minute-time.Second), 0); err != nil || ok {
		t.Fatalf("retry claimed early %+v err %v", got, err)
	}
	if got, ok, err := reopened.Claim(ctx, now.Add(10*time.Minute), 0); err != nil || !ok || got.ID != claimed.ID || got.Attempt != 2 {
		t.Fatalf("retry %+v ok %v err %v", got, ok, err)
	}
}

// TestPostgresClaimRechecksTheDelivery finishes a delivery after a claim read it as pending.
// The claim's snapshot predates the finish and it already holds the subscription row; it
// must not hand the delivery out again or leave the subscription leased. In CI the same
// window opened when one worker claimed and acked a delivery while another worker's claim,
// whose snapshot was older, was still on its way to the subscription row lock. A
// transaction holding the delivery row makes that window deterministic here.
func TestPostgresClaimRechecksTheDelivery(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.Subscribe(ctx, Subscription{ID: "a", Agent: "ada", Inbox: "inbox-a", URL: "https://agent.example/a", Secret: "s"}, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.Put(ctx, "inbox-a", "", "s1", []Record{{MessageID: "m1", Kind: "created"}, {MessageID: "m2", Kind: "created"}}); err != nil {
		t.Fatal(err)
	}
	var first int64
	if err := db.pool.QueryRow(ctx, `SELECT min(id) FROM webhook_delivery`).Scan(&first); err != nil {
		t.Fatal(err)
	}
	finisher, err := db.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = finisher.Rollback(ctx) }()
	now := time.Now().Add(time.Second)
	if _, err := finisher.Exec(ctx, `UPDATE webhook_delivery SET done_at = $2 WHERE id = $1`, first, now); err != nil {
		t.Fatal(err)
	}
	type result struct {
		delivery Delivery
		ok       bool
		err      error
	}
	claimed := make(chan result, 1)
	go func() {
		delivery, ok, err := db.Claim(ctx, now, 0)
		claimed <- result{delivery, ok, err}
	}()
	// Wait until the claim has read the delivery and waits for its row lock.
	for waited := 0; ; waited++ {
		var waiting int
		if err := db.pool.QueryRow(ctx, `
SELECT count(*) FROM pg_stat_activity
WHERE wait_event_type = 'Lock' AND query LIKE '%WITH at_limit AS%' AND pid <> pg_backend_pid()`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if waited == 500 {
			t.Fatal("the claim never waited for the delivery row")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := finisher.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got := <-claimed
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.ok && got.delivery.ID == first {
		t.Fatalf("claimed delivery %d after it was delivered", first)
	}
	var leased *int64
	if err := db.pool.QueryRow(ctx, `SELECT sending_delivery FROM webhook_subscription WHERE id = 'a'`).Scan(&leased); err != nil {
		t.Fatal(err)
	}
	if !got.ok && leased != nil {
		t.Fatalf("nothing was claimed but the subscription is leased to %d", *leased)
	}
	if !got.ok {
		got.delivery, got.ok, got.err = db.Claim(ctx, now, 0)
	}
	if got.err != nil || !got.ok || got.delivery.ID == first || got.delivery.Event.MessageID != "m2" || got.delivery.Attempt != 1 {
		t.Fatalf("next claim %+v ok %v err %v", got.delivery, got.ok, got.err)
	}
}

// TestPostgresReplicasNeverShareASubscription claims from two pools at once, standing in for
// two inbaid processes, and checks no subscription ever has two deliveries in flight and
// each subscription's events go out in order.
func TestPostgresReplicasNeverShareASubscription(t *testing.T) {
	first := openTestDB(t)
	ctx := context.Background()
	second, err := Open(ctx, os.Getenv("INBAI_TEST_DATABASE"))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	const subs, perSub = 3, 15
	for s := range subs {
		inbox := fmt.Sprintf("inbox-%d", s)
		if err := first.Subscribe(ctx, Subscription{ID: fmt.Sprintf("sub-%d", s), Agent: "ada", Inbox: inbox, URL: "https://agent.example/", Secret: "s"}, 0); err != nil {
			t.Fatal(err)
		}
	}
	for i := range perSub {
		for s := range subs {
			if err := first.Put(ctx, fmt.Sprintf("inbox-%d", s), "", "s", []Record{{MessageID: fmt.Sprintf("m%d", i), Kind: "created"}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	var mu sync.Mutex
	inflight := map[string]bool{}
	claimed := map[int64]bool{}
	order := map[string][]int64{}
	var problems []string
	var wg sync.WaitGroup
	deadline := time.Now().Add(20 * time.Second)
	for w := range 8 {
		db := first
		if w%2 == 1 {
			db = second
		}
		wg.Go(func() {
			for time.Now().Before(deadline) {
				mu.Lock()
				left := subs*perSub - len(order["sub-0"]) - len(order["sub-1"]) - len(order["sub-2"])
				mu.Unlock()
				// A delivery claimed twice makes the total overshoot; stop then too.
				if left <= 0 {
					return
				}
				delivery, ok, err := db.Claim(ctx, time.Now().Add(time.Second), 0)
				if err != nil {
					mu.Lock()
					problems = append(problems, err.Error())
					mu.Unlock()
					return
				}
				if !ok {
					time.Sleep(time.Millisecond)
					continue
				}
				mu.Lock()
				if claimed[delivery.ID] {
					problems = append(problems, fmt.Sprintf("delivery %d claimed twice", delivery.ID))
				}
				claimed[delivery.ID] = true
				if inflight[delivery.SubscriptionID] {
					problems = append(problems, "two deliveries in flight for "+delivery.SubscriptionID)
				}
				inflight[delivery.SubscriptionID] = true
				order[delivery.SubscriptionID] = append(order[delivery.SubscriptionID], delivery.Event.ID)
				mu.Unlock()
				time.Sleep(time.Millisecond)
				mu.Lock()
				inflight[delivery.SubscriptionID] = false
				mu.Unlock()
				if err := db.Ack(ctx, delivery.ID, time.Now()); err != nil {
					mu.Lock()
					problems = append(problems, err.Error())
					mu.Unlock()
					return
				}
			}
		})
	}
	wg.Wait()
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	for s := range subs {
		ids := order[fmt.Sprintf("sub-%d", s)]
		if len(ids) != perSub {
			t.Fatalf("sub-%d got %d deliveries", s, len(ids))
		}
		for i := 1; i < len(ids); i++ {
			if ids[i] <= ids[i-1] {
				t.Fatalf("sub-%d out of order: %v", s, ids)
			}
		}
	}
}

func TestMemoryClaimsWhatHasBeenDueLongest(t *testing.T) {
	checkDueOrder(t, &Memory{})
}

func TestPostgresClaimsWhatHasBeenDueLongest(t *testing.T) {
	checkDueOrder(t, openTestDB(t))
}

// checkDueOrder retries a webhook's delivery, so it is due after a newer one of another
// webhook, and expects the queue in order of due time. Within one webhook the oldest due
// delivery goes first, also when a newer one was due before it.
func checkDueOrder(t *testing.T, log Log) {
	t.Helper()
	ctx := context.Background()
	for _, id := range []string{"a", "b"} {
		if err := log.Subscribe(ctx, Subscription{ID: id, Agent: "ada", Inbox: "inbox-" + id, URL: "https://agent.example/" + id, Secret: "s"}, 0); err != nil {
			t.Fatal(err)
		}
		if err := log.Put(ctx, "inbox-"+id, "", "s1", []Record{{MessageID: id + "1", Kind: "created"}, {MessageID: id + "2", Kind: "created"}}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Add(time.Second)
	later := now.Add(time.Minute)
	first, ok, err := log.Claim(ctx, now, 0)
	if err != nil || !ok || first.Event.MessageID != "a1" {
		t.Fatalf("first %+v ok %v err %v", first, ok, err)
	}
	if err := log.Retry(ctx, first.ID, now.Add(30*time.Second)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"b1", "a1"} {
		got, ok, err := log.Claim(ctx, later, 0)
		if err != nil || !ok || got.Event.MessageID != want {
			t.Fatalf("want %s, got %+v ok %v err %v", want, got, ok, err)
		}
	}
}

func TestMemoryLimitsTheDeliveriesOfOneAgent(t *testing.T) {
	checkAgentLimit(t, &Memory{})
}

func TestPostgresLimitsTheDeliveriesOfOneAgent(t *testing.T) {
	checkAgentLimit(t, openTestDB(t))
}

// checkAgentLimit claims with a limit of two for each agent. An agent at the limit waits
// until one of its deliveries finishes or its lease ends, and the others go on.
func checkAgentLimit(t *testing.T, log Log) {
	t.Helper()
	ctx := context.Background()
	for _, sub := range []Subscription{
		{ID: "ada-1", Agent: "ada"}, {ID: "ada-2", Agent: "ada"}, {ID: "ada-3", Agent: "ada"}, {ID: "ada-4", Agent: "ada"},
		{ID: "bob", Agent: "bob"}, {ID: "operator", Agent: "ada", Operator: true},
	} {
		sub.Inbox, sub.URL, sub.Secret = "inbox-"+sub.ID, "https://agent.example/"+sub.ID, "s"
		if err := log.Subscribe(ctx, sub, 0); err != nil {
			t.Fatal(err)
		}
		if err := log.Put(ctx, sub.Inbox, "", "s1", []Record{{MessageID: "m-" + sub.ID, Kind: "created"}}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Add(time.Second)
	claim := func(at time.Time, want string) Delivery {
		t.Helper()
		got, ok, err := log.Claim(ctx, at, 2)
		if err != nil || ok != (want != "") || got.SubscriptionID != want {
			t.Fatalf("want %q, got %+v ok %v err %v", want, got, ok, err)
		}
		return got
	}
	first := claim(now, "ada-1")
	claim(now, "ada-2")
	claim(now, "bob")
	claim(now, "operator")
	claim(now, "")
	if err := log.Ack(ctx, first.ID, now); err != nil {
		t.Fatal(err)
	}
	claim(now, "ada-3")
	claim(now, "")
	// No delivery finishes, as when a process stops. The leases end and all go on.
	later := now.Add(31 * time.Second)
	claim(later, "ada-4")
}

// TestAgentLimitHoldsAcrossProcesses claims from two stores on one database at the same
// time. Each round, exactly the limit is handed out for one agent.
func TestAgentLimitHoldsAcrossProcesses(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	other, err := Open(ctx, os.Getenv("INBAI_TEST_DATABASE"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Close)
	const rounds, webhooks, limit = 10, 8, 3
	for i := range webhooks {
		id := fmt.Sprintf("sub-%d", i)
		if err := db.Subscribe(ctx, Subscription{ID: id, Agent: "ada", Inbox: "inbox-" + id, URL: "https://agent.example/" + id, Secret: "s"}, 0); err != nil {
			t.Fatal(err)
		}
		records := make([]Record, rounds)
		for n := range records {
			records[n] = Record{MessageID: fmt.Sprintf("m%d", n), Kind: "created"}
		}
		if err := db.Put(ctx, "inbox-"+id, "", "s1", records); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Add(time.Second)
	for round := range rounds {
		claimed := make(chan Delivery, webhooks)
		start := make(chan struct{})
		var claims sync.WaitGroup
		for i := range webhooks {
			log := []*Postgres{db, other}[i%2]
			claims.Go(func() {
				<-start
				delivery, ok, err := log.Claim(ctx, now, limit)
				if err != nil {
					t.Error(err)
				}
				if ok {
					claimed <- delivery
				}
			})
		}
		close(start)
		claims.Wait()
		close(claimed)
		if got := len(claimed); got != limit {
			t.Fatalf("round %d: %d deliveries of one agent in flight, want %d", round, got, limit)
		}
		for delivery := range claimed {
			if err := db.Ack(ctx, delivery.ID, now); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestPostgresClaimsTheSameAsMemory runs the same random work on both stores, with many
// deliveries waiting, retries that are not due yet, and disabled webhooks. Every claim must
// hand out the same delivery.
func TestPostgresClaimsTheSameAsMemory(t *testing.T) {
	const webhooks, limit = 12, 2
	db := openTestDB(t)
	ctx := context.Background()
	logs := []Log{&Memory{}, db}
	random := rand.New(rand.NewPCG(1, 2))
	both := func(do func(Log, int) error) {
		t.Helper()
		for i, log := range logs {
			if err := do(log, i); err != nil {
				t.Fatal(err)
			}
		}
	}
	puts := 0
	put := func(webhook, count int) {
		t.Helper()
		puts++
		records := make([]Record, count)
		for i := range records {
			records[i] = Record{MessageID: fmt.Sprintf("m%d-%d", puts, i), Kind: "created"}
		}
		both(func(log Log, _ int) error {
			return log.Put(ctx, fmt.Sprintf("inbox-%d", webhook), "", fmt.Sprintf("s%d", puts), records)
		})
	}
	for i := range webhooks {
		// Two agents and the operator have three webhooks each, and the operator has the name of
		// an agent. The last three agents have one.
		sub := Subscription{ID: fmt.Sprintf("sub-%d", i), Agent: []string{"ada", "bob", "ada"}[i%3], Operator: i%3 == 2}
		if i >= 9 {
			sub.Agent, sub.Operator = fmt.Sprintf("agent-%d", i), false
		}
		sub.Inbox, sub.URL, sub.Secret = fmt.Sprintf("inbox-%d", i), "https://agent.example/", "s"
		both(func(log Log, _ int) error { return log.Subscribe(ctx, sub, 0) })
	}
	for i := range webhooks {
		put(i, 100*(i%4))
	}
	// Later than every event above, and rounded to what PostgreSQL stores.
	now := time.Now().Add(time.Minute).Truncate(time.Second)
	var flying [][2]Delivery
	claims, disabled := 0, 0
	for step := range 600 {
		now = now.Add(time.Duration(random.IntN(3)) * time.Second)
		if len(flying) > 0 && random.IntN(2) == 0 {
			at := random.IntN(len(flying))
			delivery := flying[at]
			flying = append(flying[:at], flying[at+1:]...)
			outcome, wait := random.IntN(20), time.Duration(1+random.IntN(300))*time.Second
			switch {
			case outcome < 8:
				both(func(log Log, i int) error { return log.Ack(ctx, delivery[i].ID, now) })
			case outcome < 17:
				both(func(log Log, i int) error { return log.Retry(ctx, delivery[i].ID, now.Add(wait)) })
			case outcome < 18:
				both(func(log Log, i int) error { return log.Fail(ctx, delivery[i].ID, now) })
			case outcome < 19 && disabled < 3:
				disabled++
				both(func(log Log, i int) error { return log.Disable(ctx, delivery[i].SubscriptionID, "gone", now) })
			}
			// Otherwise the process is gone and the claim runs out.
			continue
		}
		perAgent := limit * random.IntN(2)
		var got [2]Delivery
		var ok [2]bool
		both(func(log Log, i int) (err error) {
			got[i], ok[i], err = log.Claim(ctx, now, perAgent)
			return err
		})
		if ok[0] != ok[1] || got[0].SubscriptionID != got[1].SubscriptionID || got[0].Attempt != got[1].Attempt || got[0].Event.MessageID != got[1].Event.MessageID {
			t.Fatalf("step %d: memory claimed %v %+v, PostgreSQL %v %+v", step, ok[0], got[0], ok[1], got[1])
		}
		if ok[0] {
			claims++
			flying = append(flying, got)
		}
	}
	if claims < 100 {
		t.Fatalf("only %d claims were compared", claims)
	}
}

// pauseBeforeClaim makes a process stand still once, between the two statements of a claim.
type pauseBeforeClaim struct {
	reached chan struct{}
	resume  chan struct{}
	once    sync.Once
}

func (p *pauseBeforeClaim) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.Contains(data.SQL, "WITH at_limit AS") {
		p.once.Do(func() {
			close(p.reached)
			<-p.resume
		})
	}
	return ctx
}

func (p *pauseBeforeClaim) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// TestAStoppedClaimLetsOthersGoOn stops one process in the middle of a claim. The other
// process claims after claimIdle, and the first one gets an error and can then claim again.
func TestAStoppedClaimLetsOthersGoOn(t *testing.T) {
	db := openTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	defer func(idle time.Duration) { claimIdle = idle }(claimIdle)
	claimIdle = 200 * time.Millisecond
	for _, id := range []string{"a", "b"} {
		if err := db.Subscribe(ctx, Subscription{ID: id, Agent: id, Inbox: "inbox-" + id, URL: "https://agent.example/" + id, Secret: "s"}, 0); err != nil {
			t.Fatal(err)
		}
		if err := db.Put(ctx, "inbox-"+id, "", "s1", []Record{{MessageID: "m-" + id, Kind: "created"}}); err != nil {
			t.Fatal(err)
		}
	}
	config, err := pgxpool.ParseConfig(os.Getenv("INBAI_TEST_DATABASE"))
	if err != nil {
		t.Fatal(err)
	}
	pause := &pauseBeforeClaim{reached: make(chan struct{}), resume: make(chan struct{})}
	config.ConnConfig.Tracer = pause
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	stopped := &Postgres{pool: pool, now: time.Now}
	now := time.Now().Add(time.Second)
	claimed := make(chan error, 1)
	go func() {
		_, _, err := stopped.Claim(ctx, now, 1)
		claimed <- err
	}()
	<-pause.reached
	got, ok, err := db.Claim(ctx, now, 1)
	close(pause.resume)
	if err != nil || !ok || got.SubscriptionID != "a" {
		t.Fatalf("the other process claimed %+v ok %v err %v", got, ok, err)
	}
	if err := <-claimed; err == nil {
		t.Fatal("the stopped claim gave no error")
	}
	got, ok, err = stopped.Claim(ctx, now, 1)
	if err != nil || !ok || got.SubscriptionID != "b" {
		t.Fatalf("the next claim got %+v ok %v err %v", got, ok, err)
	}
}
