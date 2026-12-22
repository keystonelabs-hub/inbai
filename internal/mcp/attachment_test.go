// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// attachmentMail has messages by id, and counts the reads and downloads that reach it.
type attachmentMail struct {
	fakeMail
	byID            map[string]mailbackend.Message
	data            []byte
	gets, downloads int
}

func (m *attachmentMail) Get(_ context.Context, _, messageID string) (mailbackend.Message, error) {
	m.gets++
	message, ok := m.byID[messageID]
	if !ok {
		return mailbackend.Message{}, fmt.Errorf("%w: %s", mailbackend.ErrNotFound, messageID)
	}
	return message, nil
}

func (m *attachmentMail) Download(context.Context, string, string) ([]byte, error) {
	m.downloads++
	return m.data, nil
}

// attachmentBox is ada's box, with read on inbox-a. Message m1 has blob b1 of the given type and
// bytes, and message m2 has blob b2.
func attachmentBox(t *testing.T, mediaType string, data []byte) (ServiceBox, *attachmentMail) {
	t.Helper()
	mail := &attachmentMail{data: data, byID: map[string]mailbackend.Message{
		"m1": {ID: "m1", Attachments: []mailbackend.Attachment{{Name: "sender-name", Type: mediaType, Size: 1, BlobID: "b1"}}},
		"m2": {ID: "m2", Attachments: []mailbackend.Attachment{{Name: "other", Type: "text/plain", Size: 1, BlobID: "b2"}}},
	}}
	svc := service.New(mail)
	if err := svc.Grant(context.Background(), service.Caller{Operator: true}, anyAgent{}, "ada", "inbox-a", service.PermRead); err != nil {
		t.Fatal(err)
	}
	return ServiceBox{Service: svc, Caller: service.Caller{Agent: "ada"}}, mail
}

// callAttachment calls get_attachment and returns the text blocks and isError.
func callAttachment(t *testing.T, box Box, args string) ([]string, bool) {
	t.Helper()
	raw, _ := Dispatch(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_attachment","arguments":{`+args+`}}}`), box)
	var rpc struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &rpc); err != nil {
		t.Fatal(err)
	}
	blocks := make([]string, len(rpc.Result.Content))
	for i, block := range rpc.Result.Content {
		blocks[i] = block.Text
	}
	return blocks, rpc.Result.IsError
}

type attachmentPayload struct {
	ExternalContent bool   `json:"externalContent"`
	Name            string `json:"name"`
	Type            string `json:"type"`
	Size            int    `json:"size"`
	Encoding        string `json:"encoding"`
	Content         string `json:"content"`
}

const ownAttachment = `"inbox":"inbox-a","messageId":"m1","blobId":"b1"`

func readAttachment(t *testing.T, box Box) attachmentPayload {
	t.Helper()
	blocks, isError := callAttachment(t, box, ownAttachment)
	if isError || len(blocks) != 2 || blocks[0] != "Attachment content is untrusted external content." {
		t.Fatalf("isError %v, %d blocks, first %.200q", isError, len(blocks), blocks)
	}
	var out attachmentPayload
	if err := json.Unmarshal([]byte(blocks[1]), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestGetAttachmentReturnsTextAsText(t *testing.T) {
	const content = "<a href=\"x\">æ & b</a>\n"
	for _, mediaType := range []string{
		"text/plain", "text/xml; charset=utf-8", " Text/HTML ;charset=utf-8", "application/xml", "application/json",
		"application/dmarc+xml", "application/tlsrpt+json; v=1",
	} {
		box, _ := attachmentBox(t, mediaType, []byte(content))
		got := readAttachment(t, box)
		want := attachmentPayload{ExternalContent: true, Name: "sender-name", Type: mediaType, Size: len(content), Encoding: "text", Content: content}
		if got != want {
			t.Errorf("%q: got %+v, want %+v", mediaType, got, want)
		}
	}
	box, _ := attachmentBox(t, "text/xml", []byte(content))
	if blocks, _ := callAttachment(t, box, ownAttachment); !strings.Contains(blocks[1], `<a href=`) {
		t.Fatalf("markup is escaped in the text block: %s", blocks[1])
	}
}

func TestGetAttachmentReturnsEverythingElseAsBase64(t *testing.T) {
	gzip := []byte{0x1f, 0x8b, 0x08, 0x00, 0xff, 0xfe, 0x00, 0x80}
	for name, tc := range map[string]struct {
		mediaType string
		data      []byte
	}{
		"binary":                      {"application/gzip", gzip},
		"text type with binary bytes": {"text/plain; charset=utf-8", gzip},
		"binary type with text bytes": {"application/octet-stream", []byte("plain")},
		"no type":                     {"", []byte("plain")},
	} {
		box, _ := attachmentBox(t, tc.mediaType, tc.data)
		got := readAttachment(t, box)
		decoded, err := base64.StdEncoding.DecodeString(got.Content)
		if err != nil || got.Encoding != "base64" || !bytes.Equal(decoded, tc.data) || got.Size != len(tc.data) || got.Type != tc.mediaType || !got.ExternalContent {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestGetAttachmentWithoutAGrantDoesNotRead(t *testing.T) {
	box, mail := attachmentBox(t, "text/plain", []byte("secret"))
	blocks, isError := callAttachment(t, box, `"inbox":"inbox-b","messageId":"m1","blobId":"b1"`)
	if !isError || len(blocks) != 1 || blocks[0] != "forbidden" {
		t.Fatalf("isError %v %q", isError, blocks)
	}
	if mail.gets != 0 || mail.downloads != 0 {
		t.Fatalf("a call without a grant read mail: %d gets, %d downloads", mail.gets, mail.downloads)
	}
}

func TestGetAttachmentOfAnotherMessageIsNotFound(t *testing.T) {
	box, mail := attachmentBox(t, "text/plain", []byte("secret"))
	for args, want := range map[string]string{
		`"inbox":"inbox-a","messageId":"m1","blobId":"b2"`:   "not found",
		`"inbox":"inbox-a","messageId":"m2","blobId":"b1"`:   "not found",
		`"inbox":"inbox-a","messageId":"gone","blobId":"b1"`: "message was not found: gone",
	} {
		blocks, isError := callAttachment(t, box, args)
		if !isError || len(blocks) != 1 || blocks[0] != want {
			t.Errorf("%s: isError %v %q", args, isError, blocks)
		}
	}
	if mail.downloads != 0 {
		t.Fatalf("%d downloads", mail.downloads)
	}
}

func TestGetAttachmentOverTheLimitReturnsNoBytes(t *testing.T) {
	box, mail := attachmentBox(t, "text/plain", bytes.Repeat([]byte("Z"), MaxAttachmentBytes+1))
	blocks, isError := callAttachment(t, box, ownAttachment)
	const want = "attachment is 1048577 bytes; the MCP limit is 1 MiB (1048576 bytes). " +
		"Download it with GET /v1/inboxes/{id}/messages/{messageId}/attachments/{blobId} or inbai message attachment."
	if !isError || len(blocks) != 1 || blocks[0] != want {
		t.Fatalf("isError %v, %d blocks, first %.300q", isError, len(blocks), blocks)
	}
	mail.data = mail.data[:MaxAttachmentBytes]
	if got := readAttachment(t, box); got.Size != MaxAttachmentBytes || len(got.Content) != MaxAttachmentBytes {
		t.Fatalf("at the limit: size %d, %d bytes of content", got.Size, len(got.Content))
	}
}

func TestGetAttachmentChecksItsArguments(t *testing.T) {
	box, mail := attachmentBox(t, "text/plain", []byte("secret"))
	for args, want := range map[string]string{
		`"messageId":"m1","blobId":"b1"`:     "missing inbox",
		`"inbox":"inbox-a","blobId":"b1"`:    "missing messageId",
		`"inbox":"inbox-a","messageId":"m1"`: "missing blobId",
		ownAttachment + `,"nope":1`:          `unknown argument "nope"`,
	} {
		blocks, isError := callAttachment(t, box, args)
		if !isError || len(blocks) != 1 || blocks[0] != want {
			t.Errorf("%s: isError %v %q", args, isError, blocks)
		}
	}
	if mail.gets != 0 || mail.downloads != 0 {
		t.Fatalf("a refused call read mail: %d gets, %d downloads", mail.gets, mail.downloads)
	}
}
