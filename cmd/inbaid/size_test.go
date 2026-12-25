// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// text/template can call any method by its name, so with it, also through html/template, the
// linker keeps every exported method in the program. That made inbaid 2.4 MB larger.
func TestInbaidDoesNotLinkTemplates(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	deps := strings.Fields(string(out))
	if len(deps) < 100 {
		t.Fatalf("go list gave %d packages", len(deps))
	}
	for _, dep := range deps {
		if dep == "text/template" || dep == "html/template" {
			t.Errorf("inbaid imports %s", dep)
		}
	}
}
