// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

func TestMessageToolsCarryHiddenTextRemoved(t *testing.T) {
	for name, removed := range map[string]bool{"removed": true, "nothing": false} {
		t.Run(name, func(t *testing.T) {
			mail := &fakeMail{messages: []mailbackend.Message{{ID: "m", Subject: "offer", Preview: "MARKER-1", Text: "MARKER-1", HiddenTextRemoved: removed}}}
			svc := service.New(mail)
			if err := svc.Grant(context.Background(), service.Caller{Operator: true}, anyAgent{}, "ada", "inbox-a", service.PermRead); err != nil {
				t.Fatal(err)
			}
			box := ServiceBox{Service: svc, Caller: service.Caller{Agent: "ada"}}
			for tool, args := range map[string]string{
				"get_message":     `"inbox":"inbox-a","messageId":"m"`,
				"list_messages":   `"inbox":"inbox-a"`,
				"search_messages": `"inbox":"inbox-a","query":"MARKER-1"`,
			} {
				got, _ := Dispatch(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":{`+args+`}}}`), box)
				if !strings.Contains(string(got), "MARKER-1") {
					t.Fatalf("%s: %s", tool, got)
				}
				if has := strings.Contains(string(got), `hiddenTextRemoved\":true`); has != removed {
					t.Errorf("%s: hiddenTextRemoved present %v, want %v: %s", tool, has, removed, got)
				}
				if !removed && strings.Contains(string(got), "hiddenTextRemoved") {
					t.Errorf("%s: hiddenTextRemoved in %s", tool, got)
				}
			}
		})
	}
}

// The tools that return messages say what the flag means, so an agent that
// reads only the tool list knows it.
func TestMessageToolsDescribeHiddenTextRemoved(t *testing.T) {
	got, _ := Dispatch(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`), ServiceBox{})
	var listed struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(got, &listed); err != nil {
		t.Fatal(err)
	}
	described := map[string]string{}
	for _, tool := range listed.Result.Tools {
		described[tool.Name] = tool.Description
	}
	for _, tool := range []string{"list_messages", "search_messages", "get_message"} {
		if !strings.Contains(described[tool], "hiddenTextRemoved") || !strings.Contains(described[tool], "untrusted external content") {
			t.Errorf("%s: description %q", tool, described[tool])
		}
	}
	if !strings.Contains(Instructions, "hiddenTextRemoved") || !strings.Contains(Instructions, "untrusted all the same") {
		t.Errorf("instructions %q", Instructions)
	}
}
