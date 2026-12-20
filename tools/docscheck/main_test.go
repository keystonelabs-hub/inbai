// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	tests := map[string]string{
		"Build and test":               "build-and-test",
		"OAuth 2.1 client credentials": "oauth-21-client-credentials",
		"Don't skip the check":         "dont-skip-the-check",
	}
	for title, want := range tests {
		if got := slug(title); got != want {
			t.Errorf("slug(%q) = %q, want %q", title, got, want)
		}
	}
}

func writeDoc(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, "docs", "guides", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAIInstall(t *testing.T) {
	guide := "Status: current\n\n```sh\ninbai version\ncurl -X POST https://api.example.com/v1 \\\n  -H 'X: y'\n```\n"
	tests := []struct {
		name string
		page string
		want string
	}{
		{"command in a guide", "```sh\n  inbai version  \n```\n", ""},
		{"command in no guide", "```sh\ninbai version\nrm -rf /\n```\n", "ai-install.md:5: command not in a sh block of public-host.md, install.md, domain-setup.md, quickstart.md: rm -rf /"},
		{"comment and blank lines", "```sh\n# a comment\n\ninbai version\n```\n", ""},
		{"continued command", "```sh\ncurl -X POST https://api.example.com/v1 \\\n  -H 'X: y'\n```\n", ""},
		{"continued command changed", "```sh\ncurl -X POST https://api.example.com/v1 \\\n  -H 'X: z'\n```\n", "ai-install.md:4: command not in a sh block"},
		{"other fence is ignored", "```text\nnot a command\n```\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeDoc(t, root, "quickstart.md", guide)
			writeDoc(t, root, "ai-install.md", "Status: current\n\n"+tt.page)
			got := strings.Join(aiInstall(root), "\n")
			if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
				t.Errorf("aiInstall = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAIInstallMissingPage(t *testing.T) {
	root := t.TempDir()
	writeDoc(t, root, "quickstart.md", "Status: current\n")
	if got := aiInstall(root); len(got) != 0 {
		t.Errorf("aiInstall = %q, want none", got)
	}
}
