// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// withValidity makes the inbox answer SELECT with the UIDVALIDITY in value, and counts the
// STORE commands. 0 is a server that sends none.
func (in *datedInbox) withValidity(value *atomic.Uint32, stores *atomic.Int32) {
	answer := in.answer
	in.answer = func(cmd string) (string, bool) {
		if strings.HasPrefix(cmd, "UID STORE ") {
			stores.Add(1)
		}
		if strings.HasPrefix(cmd, "SELECT ") && value.Load() != 0 {
			return fmt.Sprintf("* 3 EXISTS\r\n* OK [UIDVALIDITY %d] UIDs valid\r\nTAG OK [READ-WRITE] done\r\n", value.Load()), true
		}
		if answer != nil {
			return answer(cmd)
		}
		return "", false
	}
}

func listOld(backend *Backend, after string, limit int) ([]mailbackend.Message, string, error) {
	return backend.ListBefore(context.Background(), "alice", time.Now().AddDate(0, 0, -30), mailbackend.Page{After: after, Limit: limit})
}

func TestDeleteLeavesAMessageListedBeforeTheMailboxWasRecreated(t *testing.T) {
	inbox := oldInbox(5)
	inbox.refuse = []int{1}
	var value atomic.Uint32
	var stores atomic.Int32
	value.Store(4)
	inbox.withValidity(&value, &stores)
	backend := inbox.serve(t)
	// A failed delete, so the next list would begin after message 1.
	if _, _, err := listOld(backend, "", 3); err != nil {
		t.Fatal(err)
	}
	if err := backend.Delete(context.Background(), "alice", "1"); err == nil {
		t.Fatal("no error")
	}
	messages, _, err := listOld(backend, "", 3)
	if err != nil || messageUIDs(messages) != "2,3,4" {
		t.Fatalf("list %s, err %v", messageUIDs(messages), err)
	}
	value.Store(5)
	stores.Store(0)
	if err := backend.Delete(context.Background(), "alice", "2"); err == nil || !strings.Contains(err.Error(), "UIDVALIDITY changed") {
		t.Fatalf("err %v", err)
	}
	if stores.Load() != 0 || len(inbox.left()) != 5 {
		t.Fatalf("%d STORE commands, messages left %v", stores.Load(), inbox.left())
	}
	if messages, _, err = listOld(backend, "", 3); err != nil || messageUIDs(messages) != "1,2,3" {
		t.Fatalf("list %s, err %v", messageUIDs(messages), err)
	}
	if err := backend.Delete(context.Background(), "alice", "2"); err != nil || slices.Contains(inbox.left(), 2) {
		t.Fatalf("messages left %v, err %v", inbox.left(), err)
	}
}

// A failed delete of another caller does not end the check for the rest of the list.
func TestDeleteSeesARecreatedMailboxAfterAFailedDelete(t *testing.T) {
	inbox := oldInbox(3)
	inbox.refuse = []int{3}
	var value atomic.Uint32
	var stores atomic.Int32
	value.Store(4)
	inbox.withValidity(&value, &stores)
	backend := inbox.serve(t)
	if _, _, err := listOld(backend, "", 3); err != nil {
		t.Fatal(err)
	}
	if err := backend.Delete(context.Background(), "alice", "3"); err == nil {
		t.Fatal("no error")
	}
	value.Store(5)
	if err := backend.Delete(context.Background(), "alice", "1"); err == nil || len(inbox.left()) != 3 {
		t.Fatalf("messages left %v, err %v", inbox.left(), err)
	}
}

func TestListBeforeEndsWhenTheMailboxChangesBetweenPages(t *testing.T) {
	for _, pageFails := range []bool{false, true} {
		inbox := oldInbox(5)
		var fail atomic.Bool
		inbox.answer = func(cmd string) (string, bool) {
			return "TAG NO not this page\r\n", fail.Load() && strings.HasPrefix(cmd, "UID FETCH ")
		}
		var value atomic.Uint32
		var stores atomic.Int32
		value.Store(4)
		inbox.withValidity(&value, &stores)
		backend := inbox.serve(t)
		_, next, err := listOld(backend, "", 2)
		if err != nil {
			t.Fatal(err)
		}
		value.Store(5)
		fail.Store(pageFails)
		if _, after, err := listOld(backend, next, 2); err == nil || after != "" || !strings.Contains(err.Error(), "UIDVALIDITY changed") {
			t.Fatalf("page fails %v: next %q, err %v", pageFails, after, err)
		}
		fail.Store(false)
		messages, _, err := listOld(backend, "", 2)
		if err != nil || messageUIDs(messages) != "1,2" {
			t.Fatalf("page fails %v: list %s, err %v", pageFails, messageUIDs(messages), err)
		}
	}
}

func TestSweepStopsWhenTheMailboxIsRecreated(t *testing.T) {
	inbox := oldInbox(250)
	var value atomic.Uint32
	var stores atomic.Int32
	value.Store(4)
	var once sync.Once
	inbox.onRemove = func() {
		if len(inbox.removed) == 10 {
			once.Do(func() { value.Store(5) })
		}
	}
	inbox.withValidity(&value, &stores)
	svc := service.New(inbox.serve(t))
	n, err := svc.Sweep(context.Background(), service.Caller{Operator: true}, 30)
	if err == nil || !strings.Contains(err.Error(), "UIDVALIDITY changed") || n != 10 || len(inbox.left()) != 240 {
		t.Fatalf("deleted %d, %d messages left, err %v", n, len(inbox.left()), err)
	}
	if err := sweep30(svc); err != nil || len(inbox.left()) != 0 {
		t.Fatalf("%d messages left, err %v", len(inbox.left()), err)
	}
}

// Only the ids of a list of old mail are checked, and only when the server sends the value.
func TestDeleteWithoutAValidityFromTheServer(t *testing.T) {
	for _, values := range [][2]uint32{{0, 0}, {0, 5}, {4, 0}} {
		inbox := oldInbox(3)
		var value atomic.Uint32
		var stores atomic.Int32
		value.Store(values[0])
		inbox.withValidity(&value, &stores)
		backend := inbox.serve(t)
		if _, _, err := listOld(backend, "", 3); err != nil {
			t.Fatal(err)
		}
		value.Store(values[1])
		if err := backend.Delete(context.Background(), "alice", "2"); err != nil || len(inbox.left()) != 2 {
			t.Errorf("values %v: messages left %v, err %v", values, inbox.left(), err)
		}
	}
}

func TestDeleteOfAnIDThatWasNotListedDoesNotCompare(t *testing.T) {
	inbox := oldInbox(3)
	var value atomic.Uint32
	var stores atomic.Int32
	value.Store(4)
	inbox.withValidity(&value, &stores)
	backend := inbox.serve(t)
	if _, _, err := listOld(backend, "", 2); err != nil {
		t.Fatal(err)
	}
	value.Store(5)
	if err := backend.Delete(context.Background(), "alice", "3"); err != nil || len(inbox.left()) != 2 {
		t.Fatalf("messages left %v, err %v", inbox.left(), err)
	}
}

func TestValidityOf(t *testing.T) {
	for text, want := range map[string]uint32{
		"* OK [UIDVALIDITY 3857529045] UIDs valid": 3857529045,
		"* ok [uidvalidity 7]":                     7,
		"* OK [UIDNEXT 4] Predicted next UID":      0,
		"* OK [UIDVALIDITY 0]":                     0,
		"* OK [UIDVALIDITY 4294967296]":            0,
		"* OK [UIDVALIDITY x]":                     0,
		"* OK [UIDVALIDITY 7":                      0,
		"* OK UIDVALIDITY 7":                       0,
		"* 3 EXISTS":                               0,
	} {
		if got := validityOf([]item{{text: text}}); got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
}
