// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"context"
	"errors"
	"fmt"
	"net"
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
		if strings.HasPrefix(cmd, "SELECT ") {
			if value.Load() == 0 {
				return "* 3 EXISTS\r\nTAG OK [READ-WRITE] done\r\n", true
			}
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

// recreatedInbox is an inbox with this many old messages, with UIDVALIDITY 4 until the test
// stores another one.
func recreatedInbox(t *testing.T, n int, refuse ...int) (inbox *datedInbox, backend *Backend, value *atomic.Uint32, stores *atomic.Int32) {
	t.Helper()
	inbox, value, stores = oldInbox(n), new(atomic.Uint32), new(atomic.Int32)
	inbox.refuse = refuse
	value.Store(4)
	inbox.withValidity(value, stores)
	return inbox, inbox.serve(t), value, stores
}

// checkRecreated checks the error for an id from before the mailbox was recreated.
func checkRecreated(t *testing.T, what, id string, err error) {
	t.Helper()
	want := "message was not found: " + id + ": the mailbox was recreated on the mail server (UIDVALIDITY changed)"
	if !errors.Is(err, mailbackend.ErrNotFound) || err.Error() != want {
		t.Errorf("%s: err %v, want %s", what, err, want)
	}
}

func TestAnIDFromBeforeTheMailboxWasRecreatedIsNotFound(t *testing.T) {
	ctx := context.Background()
	inbox, backend, value, stores := recreatedInbox(t, 3)
	var smtpDials atomic.Int32
	dial := backend.dial
	backend.smtp = "smtp.example.com:587"
	backend.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == backend.smtp {
			smtpDials.Add(1)
		}
		return dial(ctx, network, addr)
	}
	messages, _, err := backend.List(ctx, "alice", mailbackend.Page{})
	if err != nil || messageUIDs(messages) != "3,2,1" {
		t.Fatalf("list %s, err %v", messageUIDs(messages), err)
	}
	id := messages[0].ID
	if message, err := backend.Get(ctx, "alice", id); err != nil || message.ID != id {
		t.Fatalf("id %q, err %v", message.ID, err)
	}
	value.Store(5)
	inbox.fetched = nil
	message, err := backend.Get(ctx, "alice", id)
	checkRecreated(t, "read", id, err)
	if message.ID != "" {
		t.Errorf("read gave message %q", message.ID)
	}
	_, err = service.New(backend).Reply(ctx, service.Caller{Operator: true}, "alice", id, mailbackend.Outbound{Body: "text"}, "")
	checkRecreated(t, "reply", id, err)
	checkRecreated(t, "delete", id, backend.Delete(ctx, "alice", id))
	if len(inbox.fetched) != 0 || stores.Load() != 0 || smtpDials.Load() != 0 || len(inbox.left()) != 3 {
		t.Errorf("fetched %v, %d STORE commands, %d SMTP connections, messages left %v", inbox.fetched, stores.Load(), smtpDials.Load(), inbox.left())
	}
	// A new list gives ids that work.
	messages, _, err = backend.List(ctx, "alice", mailbackend.Page{})
	if err != nil || len(messages) != 3 || messages[0].ID == id {
		t.Fatalf("list %+v, err %v", messages, err)
	}
	if _, err := backend.Get(ctx, "alice", messages[0].ID); err != nil {
		t.Error(err)
	}
	if err := backend.Delete(ctx, "alice", messages[0].ID); err != nil || !slices.Equal(inbox.left(), []int{1, 2}) {
		t.Errorf("messages left %v, err %v", inbox.left(), err)
	}
}

func TestAPageFromBeforeTheMailboxWasRecreatedIsNotFound(t *testing.T) {
	_, backend, value, _ := recreatedInbox(t, 5)
	for name, list := range map[string]func(page mailbackend.Page) ([]mailbackend.Message, string, error){
		"list": func(page mailbackend.Page) ([]mailbackend.Message, string, error) {
			return backend.List(context.Background(), "alice", page)
		},
		"search": func(page mailbackend.Page) ([]mailbackend.Message, string, error) {
			return backend.Search(context.Background(), "alice", "text", page)
		},
	} {
		value.Store(4)
		_, next, err := list(mailbackend.Page{Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		if messages, _, err := list(mailbackend.Page{Limit: 2, After: next}); err != nil || messageUIDs(messages) != "3,2" {
			t.Errorf("%s: %s, err %v", name, messageUIDs(messages), err)
		}
		value.Store(5)
		if messages, _, err := list(mailbackend.Page{Limit: 2, After: next}); !errors.Is(err, mailbackend.ErrPage) || len(messages) != 0 {
			t.Errorf("%s: %s, err %v, want ErrPage", name, messageUIDs(messages), err)
		}
	}
}

// The ids of a list of old mail are not found after the mailbox was recreated, whatever other
// calls come between the list and the delete.
func TestDeleteOfOldMailAfterOtherCallsInARecreatedMailbox(t *testing.T) {
	for _, tt := range []struct {
		name    string
		between func(t *testing.T, backend *Backend, id string)
	}{
		{"nothing", func(*testing.T, *Backend, string) {}},
		{"a delete of another listed message", func(t *testing.T, backend *Backend, id string) {
			checkRecreated(t, "delete", id, backend.Delete(context.Background(), "alice", id))
		}},
		{"another list of old mail", func(t *testing.T, backend *Backend, _ string) {
			if messages, _, err := listOld(backend, "", 3); err != nil || messageUIDs(messages) != "1,2,3" {
				t.Fatalf("list %s, err %v", messageUIDs(messages), err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			inbox, backend, value, stores := recreatedInbox(t, 3)
			messages, _, err := listOld(backend, "", 3)
			if err != nil || len(messages) != 3 {
				t.Fatalf("list %s, err %v", messageUIDs(messages), err)
			}
			value.Store(5)
			tt.between(t, backend, messages[0].ID)
			id := messages[1].ID
			checkRecreated(t, "delete", id, backend.Delete(context.Background(), "alice", id))
			if stores.Load() != 0 || len(inbox.left()) != 3 {
				t.Errorf("%d STORE commands, messages left %v", stores.Load(), inbox.left())
			}
		})
	}
}

func TestDeleteWorksAfterACleanUpOfAMailboxThatWasRecreated(t *testing.T) {
	inbox, backend, value, _ := recreatedInbox(t, 3)
	if err := sweep30(service.New(backend)); err != nil || len(inbox.left()) != 0 {
		t.Fatalf("messages left %v, err %v", inbox.left(), err)
	}
	value.Store(5)
	inbox.mail[1], inbox.mail[2] = time.Now(), time.Now()
	messages, _, err := backend.List(context.Background(), "alice", mailbackend.Page{})
	if err != nil || len(messages) != 2 {
		t.Fatalf("list %+v, err %v", messages, err)
	}
	if err := backend.Delete(context.Background(), "alice", messages[0].ID); err != nil || !slices.Equal(inbox.left(), []int{1}) {
		t.Fatalf("messages left %v, err %v", inbox.left(), err)
	}
}

func TestDeleteLeavesAMessageListedBeforeTheMailboxWasRecreated(t *testing.T) {
	inbox, backend, value, stores := recreatedInbox(t, 5, 1)
	// A failed delete, so the next list would begin after message 1.
	messages, _, err := listOld(backend, "", 3)
	if err != nil || messageUIDs(messages) != "1,2,3" {
		t.Fatalf("list %s, err %v", messageUIDs(messages), err)
	}
	if err := backend.Delete(context.Background(), "alice", messages[0].ID); err == nil {
		t.Fatal("no error")
	}
	messages, _, err = listOld(backend, "", 3)
	if err != nil || messageUIDs(messages) != "2,3,4" {
		t.Fatalf("list %s, err %v", messageUIDs(messages), err)
	}
	value.Store(5)
	stores.Store(0)
	checkRecreated(t, "delete", messages[0].ID, backend.Delete(context.Background(), "alice", messages[0].ID))
	if stores.Load() != 0 || len(inbox.left()) != 5 {
		t.Fatalf("%d STORE commands, messages left %v", stores.Load(), inbox.left())
	}
	// The message the server failed on is of the mailbox before, so the list begins with the oldest.
	if messages, _, err = listOld(backend, "", 3); err != nil || messageUIDs(messages) != "1,2,3" {
		t.Fatalf("list %s, err %v", messageUIDs(messages), err)
	}
	if err := backend.Delete(context.Background(), "alice", messages[1].ID); err != nil || slices.Contains(inbox.left(), 2) {
		t.Fatalf("messages left %v, err %v", inbox.left(), err)
	}
}

// A failed delete of another caller does not change the answer for the rest of the list.
func TestDeleteSeesARecreatedMailboxAfterAFailedDelete(t *testing.T) {
	inbox, backend, value, _ := recreatedInbox(t, 3, 3)
	messages, _, err := listOld(backend, "", 3)
	if err != nil || len(messages) != 3 {
		t.Fatalf("list %s, err %v", messageUIDs(messages), err)
	}
	if err := backend.Delete(context.Background(), "alice", messages[2].ID); err == nil {
		t.Fatal("no error")
	}
	value.Store(5)
	checkRecreated(t, "delete", messages[0].ID, backend.Delete(context.Background(), "alice", messages[0].ID))
	if len(inbox.left()) != 3 {
		t.Fatalf("messages left %v", inbox.left())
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

// A server that names no UIDVALIDITY has no ids that last, so nothing is listed, read or deleted.
func TestAServerWithoutUIDValidityIsAnError(t *testing.T) {
	ctx := context.Background()
	inbox, backend, value, stores := recreatedInbox(t, 3)
	messages, _, err := listOld(backend, "", 3)
	if err != nil || len(messages) != 3 {
		t.Fatalf("list %s, err %v", messageUIDs(messages), err)
	}
	value.Store(0)
	inbox.fetched = nil
	id := messages[0].ID
	for name, call := range map[string]func() ([]mailbackend.Message, string, error){
		"list": func() ([]mailbackend.Message, string, error) { return backend.List(ctx, "alice", mailbackend.Page{}) },
		"search": func() ([]mailbackend.Message, string, error) {
			return backend.Search(ctx, "alice", "text", mailbackend.Page{})
		},
		"old mail": func() ([]mailbackend.Message, string, error) { return listOld(backend, "", 3) },
		"read": func() ([]mailbackend.Message, string, error) {
			_, err := backend.Get(ctx, "alice", id)
			return nil, "", err
		},
		"delete": func() ([]mailbackend.Message, string, error) { return nil, "", backend.Delete(ctx, "alice", id) },
	} {
		got, next, err := call()
		if err == nil || !strings.Contains(err.Error(), "names no UIDVALIDITY") || errors.Is(err, mailbackend.ErrNotFound) || len(got) != 0 || next != "" {
			t.Errorf("%s: %d messages, next %q, err %v", name, len(got), next, err)
		}
	}
	if len(inbox.fetched) != 0 || stores.Load() != 0 || len(inbox.left()) != 3 {
		t.Errorf("fetched %v, %d STORE commands, messages left %v", inbox.fetched, stores.Load(), inbox.left())
	}
	value.Store(4)
	if messages, _, err := listOld(backend, "", 3); err != nil || messageUIDs(messages) != "1,2,3" {
		t.Errorf("list %s, err %v", messageUIDs(messages), err)
	}
	if err := backend.Delete(ctx, "alice", id); err != nil || !slices.Equal(inbox.left(), []int{2, 3}) {
		t.Errorf("messages left %v, err %v", inbox.left(), err)
	}
}

func TestMailChangesHaveTheUIDValidityOfTheOpenedMailbox(t *testing.T) {
	for _, tt := range []struct {
		name, opened string
		check        func(delta mailbackend.Delta, err error) bool
	}{
		{"the same", "* OK [UIDVALIDITY 4] UIDs valid\r\n", func(delta mailbackend.Delta, err error) bool {
			return err == nil && slices.Equal(delta.Created, []string{"4.8", "4.9"}) && delta.State == "4:10"
		}},
		{"recreated after STATUS", "* OK [UIDVALIDITY 5] UIDs valid\r\n", func(delta mailbackend.Delta, err error) bool {
			return errors.Is(err, mailbackend.ErrChangesLost) && len(delta.Created) == 0
		}},
		{"none", "", func(delta mailbackend.Delta, err error) bool {
			return err != nil && !errors.Is(err, mailbackend.ErrChangesLost) && strings.Contains(err.Error(), "names no UIDVALIDITY") && len(delta.Created) == 0
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			backend := pipeServer(func(tag, cmd string) string {
				out := ""
				switch {
				case strings.HasPrefix(cmd, "STATUS "):
					out = "* STATUS INBOX (UIDVALIDITY 4 UIDNEXT 10)\r\n"
				case strings.HasPrefix(cmd, "EXAMINE "):
					out = tt.opened
				case strings.HasPrefix(cmd, "UID SEARCH "):
					out = "* SEARCH 8 9\r\n"
				}
				return out + tag + " OK\r\n"
			})
			if delta, err := backend.MailChanges(context.Background(), "alice", "4:8"); !tt.check(delta, err) {
				t.Errorf("delta %+v, err %v", delta, err)
			}
		})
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
