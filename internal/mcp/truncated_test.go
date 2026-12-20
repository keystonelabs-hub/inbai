// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

func TestGetMessageCarriesTextTruncated(t *testing.T) {
	mail := &fakeMail{messages: []mailbackend.Message{{ID: "m", Subject: "big", Text: "abc...", TextTruncated: true}}}
	svc := service.New(mail)
	if err := svc.Grant(context.Background(), service.Caller{Operator: true}, anyAgent{}, "ada", "inbox-a", service.PermRead); err != nil {
		t.Fatal(err)
	}
	box := ServiceBox{Service: svc, Caller: service.Caller{Agent: "ada"}}
	got, _ := Dispatch(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_message","arguments":{"inbox":"inbox-a","messageId":"m"}}}`), box)
	if !strings.Contains(string(got), `textTruncated\":true`) {
		t.Fatalf("get %s", got)
	}
}

// anyAgent knows every agent name, for tests that grant as setup.
type anyAgent struct{}

func (anyAgent) Create(string, bool) (string, string, error) { return "id", "secret", nil }
func (anyAgent) Suspend(string) (bool, error)                { return true, nil }
func (anyAgent) Resume(string) (bool, error)                 { return true, nil }
func (anyAgent) Exists(string) (bool, error)                 { return true, nil }
func (anyAgent) Forget(string) error                         { return nil }
