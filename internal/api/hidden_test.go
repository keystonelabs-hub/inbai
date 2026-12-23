// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

func TestMessagesCarryHiddenTextRemoved(t *testing.T) {
	for name, tc := range map[string]struct {
		removed bool
		want    string
	}{
		"removed": {true, `"hiddenTextRemoved":true`},
		"nothing": {false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			mail := &fakeMail{messages: []mailbackend.Message{{ID: "m", Subject: "offer", Preview: "MARKER-1", Text: "MARKER-1", HiddenTextRemoved: tc.removed}}}
			srv := httptest.NewServer((&Server{Service: service.New(mail), Token: "operator-token", Domain: "example.com"}).Handler())
			defer srv.Close()
			for _, path := range []string{
				"/v1/inboxes/alice-id/messages/m",
				"/v1/inboxes/alice-id/messages",
				"/v1/inboxes/alice-id/messages?q=MARKER-1",
			} {
				body := readBody(t, call(t, srv.URL, http.MethodGet, path, "operator-token", "", ""))
				if !strings.Contains(body, "MARKER-1") {
					t.Fatalf("%s: %s", path, body)
				}
				if tc.want != "" && !strings.Contains(body, tc.want) {
					t.Errorf("%s: no hiddenTextRemoved in %s", path, body)
				}
				if tc.want == "" && strings.Contains(body, "hiddenTextRemoved") {
					t.Errorf("%s: hiddenTextRemoved in %s", path, body)
				}
			}
		})
	}
}
