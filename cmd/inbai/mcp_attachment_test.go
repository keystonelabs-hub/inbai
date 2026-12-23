// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mcp"
)

const attachmentRoute = "/v1/inboxes/inbox-a/messages/m1/attachments/"

// stdioAttachment calls get_attachment for a blob of message m1 through a stdio box. The API lists
// blob b1 with the given size, and download answers the attachment route. It returns the text
// blocks, isError, and the paths the box asked for.
func stdioAttachment(t *testing.T, size int, blob string, download http.HandlerFunc) ([]string, bool, []string) {
	t.Helper()
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.HasPrefix(r.URL.Path, attachmentRoute) {
			download(w, r)
			return
		}
		_, _ = fmt.Fprintf(w, `{"id":"m1","attachments":[{"name":"report.xml","type":"text/xml","size":%d,"blobId":"b1"}]}`, size)
	}))
	defer srv.Close()
	blocks, isError := callStdioAttachment(t, srv.URL, blob)
	return blocks, isError, paths
}

func callStdioAttachment(t *testing.T, base, blob string) ([]string, bool) {
	t.Helper()
	box := apiBox{client: apiClient{base: base, token: "t"}}
	raw := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_attachment","arguments":{"inbox":"inbox-a","messageId":"m1","blobId":"` + blob + `"}}}`
	got, _ := mcp.Dispatch(context.Background(), []byte(raw), box)
	var rpc struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(got, &rpc); err != nil {
		t.Fatal(err)
	}
	blocks := make([]string, len(rpc.Result.Content))
	for i, block := range rpc.Result.Content {
		blocks[i] = block.Text
	}
	return blocks, rpc.Result.IsError
}

func problem(status int, detail string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "detail": detail})
	}
}

func TestMCPStdioGetAttachmentReturnsTheFile(t *testing.T) {
	const content = "<feedback/>"
	blocks, isError, paths := stdioAttachment(t, len(content), "b1", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(content))
	})
	if isError || len(blocks) != 2 || !slices.Equal(paths, []string{"/v1/inboxes/inbox-a/messages/m1", attachmentRoute + "b1"}) {
		t.Fatalf("isError %v %q paths %q", isError, blocks, paths)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(blocks[1]), &got); err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]any{
		"externalContent": true, "name": "report.xml", "type": "text/xml", "size": float64(len(content)), "encoding": "text", "content": content,
	} {
		if got[field] != want {
			t.Errorf("%s is %v, want %v", field, got[field], want)
		}
	}
}

func TestMCPStdioGetAttachmentRefusesALargeFileBeforeTheDownload(t *testing.T) {
	blocks, isError, paths := stdioAttachment(t, mcp.MaxAttachmentBytes+1, "b1", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("bytes"))
	})
	if !isError || len(blocks) != 1 || blocks[0] != mcp.AttachmentTooLarge(mcp.MaxAttachmentBytes+1).Error() {
		t.Fatalf("isError %v %q", isError, blocks)
	}
	if !slices.Equal(paths, []string{"/v1/inboxes/inbox-a/messages/m1"}) {
		t.Fatalf("paths %q", paths)
	}
}

func TestMCPStdioGetAttachmentChecksTheDownloadedSizeToo(t *testing.T) {
	blocks, isError, _ := stdioAttachment(t, 1, "b1", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, mcp.MaxAttachmentBytes+1))
	})
	if !isError || len(blocks) != 1 || blocks[0] != mcp.AttachmentTooLarge(mcp.MaxAttachmentBytes+1).Error() {
		t.Fatalf("isError %v, %d blocks, first %.300q", isError, len(blocks), blocks)
	}
}

func TestMCPStdioGetAttachmentShowsTheServersError(t *testing.T) {
	blocks, isError, paths := stdioAttachment(t, 1, "b2", problem(http.StatusNotFound, "not found (server text)"))
	if !isError || len(blocks) != 1 || blocks[0] != "not found (server text)" || !slices.Contains(paths, attachmentRoute+"b2") {
		t.Fatalf("unlisted blob: isError %v %q paths %q", isError, blocks, paths)
	}
	blocks, isError, _ = stdioAttachment(t, 1, "b1", problem(http.StatusForbidden, "forbidden"))
	if !isError || len(blocks) != 1 || blocks[0] != "forbidden" {
		t.Fatalf("refused download: isError %v %q", isError, blocks)
	}
	srv := httptest.NewServer(problem(http.StatusForbidden, "forbidden"))
	defer srv.Close()
	if blocks, isError = callStdioAttachment(t, srv.URL, "b1"); !isError || len(blocks) != 1 || blocks[0] != "forbidden" {
		t.Fatalf("refused read: isError %v %q", isError, blocks)
	}
}

func TestMCPStdioGetAttachmentWithoutMetadataReturnsNoContent(t *testing.T) {
	blocks, isError, _ := stdioAttachment(t, 1, "b2", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("bytes"))
	})
	if !isError || len(blocks) != 1 || blocks[0] != "not found" {
		t.Fatalf("isError %v %q", isError, blocks)
	}
}
