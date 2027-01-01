// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// goneMail has no message: Get answers the wrapped ErrNotFound a backend returns.
type goneMail struct{ fakeMail }

func (g *goneMail) Get(_ context.Context, _, messageID string) (mailbackend.Message, error) {
	return mailbackend.Message{}, fmt.Errorf("%w: %s", mailbackend.ErrNotFound, messageID)
}

func TestGetMissingMessageSaysNotFound(t *testing.T) {
	box := ServiceBox{Service: service.New(&goneMail{}), Caller: service.Caller{Operator: true}}
	got, _ := Dispatch(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_message","arguments":{"inbox":"inbox-a","messageId":"gone"}}}`), box)
	text := string(got)
	if !strings.Contains(text, `"isError":true`) || !strings.Contains(text, "message was not found: gone") || strings.Contains(text, "internal error") {
		t.Fatalf("get_message %s", text)
	}
}

// A tool refuses an argument its input schema does not declare, names it, and
// does nothing.
func TestUnknownArgumentIsRefusedAndNamed(t *testing.T) {
	mail := &fakeMail{messages: []mailbackend.Message{{ID: "m"}}}
	box := ServiceBox{Service: service.New(mail), Caller: service.Caller{Operator: true}}
	for call, want := range map[string]string{
		`{"name":"get_message","arguments":{"inbox":"inbox-a","messageId":"m","nope":1}}`:           `unknown argument \"nope\"`,
		`{"name":"wait_for_message","arguments":{"inbox":"inbox-a","timeoutSecond":1}}`:             `unknown argument \"timeoutSecond\"`,
		`{"name":"list_messages","arguments":{"inbox":"inbox-a","query":"x"}}`:                      `unknown argument \"query\"`,
		`{"name":"get_message","arguments":{"inbox":"inbox-a","messageId":"m","zeta":1,"alpha":2}}`: `unknown argument \"alpha\"`,
	} {
		got, _ := Dispatch(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":`+call+`}`), box)
		if text := string(got); !strings.Contains(text, `"isError":true`) || !strings.Contains(text, want) {
			t.Errorf("%s: %s", call, text)
		}
	}
	if mail.listed {
		t.Fatal("a call with an unknown argument read mail")
	}
}

// Every argument a tool declares is accepted, so the schema is the one list.
func TestEveryDeclaredArgumentIsAccepted(t *testing.T) {
	for _, def := range toolDefs() {
		name, _ := def["name"].(string)
		properties, _ := def["inputSchema"].(map[string]any)["properties"].(map[string]any)
		args := map[string]any{}
		for argument := range properties {
			args[argument] = nil
		}
		if err := unknownArgument(name, args); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if len(toolArguments[name]) != len(properties) {
			t.Errorf("%s: %d known arguments, %d declared", name, len(toolArguments[name]), len(properties))
		}
	}
}

// Every argument of every tool is refused when its value has another type than the schema gives,
// and the error names the argument. The box has no methods, so a call that reaches it panics.
func TestAWrongTypeIsRefusedAndNamed(t *testing.T) {
	valid := map[string]any{"string": "x", "integer": 1, "number": 1, "array": []string{"x"}}
	wrong := map[string][]any{
		"string":  {[]string{"x"}, map[string]any{"value": "x"}, 1, true, false},
		"integer": {"1", 1.5, true, []int{1}},
		"number":  {"1", true, []int{1}},
		"array":   {"x", []int{1}, map[string]any{}, true},
	}
	for _, def := range toolDefs() {
		tool, _ := def["name"].(string)
		properties, _ := def["inputSchema"].(map[string]any)["properties"].(map[string]any)
		for argument, property := range properties {
			kind, _ := property.(map[string]any)["type"].(string)
			if len(wrong[kind]) == 0 {
				t.Fatalf("%s: %s has type %q, which this test does not know", tool, argument, kind)
			}
			for _, value := range wrong[kind] {
				args := map[string]any{}
				for other, p := range properties {
					args[other] = valid[p.(map[string]any)["type"].(string)]
				}
				args[argument] = value
				params, err := json.Marshal(map[string]any{"name": tool, "arguments": args})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := callTool(context.Background(), struct{ Box }{}, params); err == nil || !strings.HasPrefix(err.Error(), argument+" must be ") {
					t.Errorf("%s: %v", params, err)
				}
			}
		}
	}
}

// replyBox keeps the reply it was given.
type replyBox struct {
	Box
	reply *mailbackend.Outbound
}

func (b replyBox) Reply(_ context.Context, _, _ string, msg mailbackend.Outbound, _ string) ([]mailbackend.Refusal, error) {
	*b.reply = msg
	return nil, nil
}

func TestANullArgumentCountsAsLeftOut(t *testing.T) {
	var reply mailbackend.Outbound
	params := `{"name":"reply_message","arguments":{"inbox":"inbox-a","messageId":"m","from":null,"to":null,"cc":null,"bcc":null,"subject":null,"text":"hi"}}`
	if _, err := callTool(context.Background(), replyBox{reply: &reply}, json.RawMessage(params)); err != nil || !reflect.DeepEqual(reply, mailbackend.Outbound{Body: "hi"}) {
		t.Fatalf("reply %+v: %v", reply, err)
	}
	params = `{"name":"get_message","arguments":{"inbox":"inbox-a","messageId":null}}`
	if _, err := callTool(context.Background(), struct{ Box }{}, json.RawMessage(params)); err == nil || err.Error() != "missing messageId" {
		t.Fatalf("a required argument that is null: %v", err)
	}
}
