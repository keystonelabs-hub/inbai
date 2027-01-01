// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/imap"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/stalwart"
	"github.com/keystonelabs-hub/inbai/internal/service"
)

// stalwartRefusing is the Stalwart backend over a fake server that answers a submission with
// submission, and then says status was recorded for the recipients.
func stalwartRefusing(t *testing.T, submission []any, status map[string]any) mailbackend.Backend {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		answer := []any{}
		add := func(method string, result map[string]any, id string) {
			answer = append(answer, []any{method, result, id})
		}
		switch body := string(raw); {
		case strings.Contains(body, `"Identity/get"`):
			add("Identity/get", map[string]any{"list": []any{map[string]any{"id": "ident", "email": "alice@example.com"}}}, "i")
		case strings.Contains(body, `"Mailbox/get"`):
			add("Mailbox/get", map[string]any{"list": []any{map[string]any{"id": "sent-box", "role": "sent"}}}, "m")
		case strings.Contains(body, `"EmailSubmission/set"`):
			add("Email/set", map[string]any{"created": map[string]any{"m": map[string]any{"id": "msg"}}}, "e")
			answer = append(answer, submission)
		case strings.Contains(body, `"EmailSubmission/get"`):
			add("EmailSubmission/get", map[string]any{"list": []any{map[string]any{"id": "sub", "undoStatus": "final", "deliveryStatus": status}}}, "g")
		case strings.Contains(body, `"destroy"`):
			add("Email/set", map[string]any{"destroyed": []string{"msg"}}, "e")
		default:
			t.Errorf("unexpected call %s", body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": answer})
	}))
	t.Cleanup(srv.Close)
	return stalwart.Mail{Client: &stalwart.Client{BaseURL: srv.URL, APIKey: "key"}}
}

// imapRefusing is the IMAP backend over a fake SMTP server. It answers the RCPT of a recipient
// that has an entry in rcpt with that entry, and the message itself with data. An entry DATA in
// rcpt answers the command that comes before the message.
func imapRefusing(t *testing.T, rcpt map[string]string, data string) mailbackend.Backend {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveSMTP(conn, rcpt, data)
		}
	}()
	accounts := filepath.Join(t.TempDir(), "accounts.json")
	if err := os.WriteFile(accounts, []byte(`{"alice-id":{"user":"alice@example.com","password":"secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	backend, err := imap.Open(imap.Config{
		IMAP: "127.0.0.1:1", SMTP: listener.Addr().String(), IMAPSecurity: "none", SMTPSecurity: "none", Accounts: accounts,
	})
	if err != nil {
		t.Fatal(err)
	}
	return backend
}

func serveSMTP(conn net.Conn, rcpt map[string]string, data string) {
	defer func() { _ = conn.Close() }()
	lines := bufio.NewScanner(conn)
	say := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
	say("220 mx")
	for lines.Scan() {
		command, rest, _ := strings.Cut(lines.Text(), " ")
		switch command {
		case "EHLO":
			say("250-mx\r\n250 AUTH PLAIN")
		case "AUTH":
			say("235 ok")
		case "RCPT":
			address := strings.Trim(strings.TrimPrefix(rest, "TO:"), "<>")
			if reply := rcpt[address]; reply != "" {
				say(reply)
				continue
			}
			say("250 ok")
		case "DATA":
			if reply := rcpt["DATA"]; reply != "" {
				say(reply)
				continue
			}
			say("354 go on")
			for lines.Scan() && lines.Text() != "." {
				continue
			}
			say(data)
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

// What a mail server writes when it refuses an email can hold the address of a BCC recipient.
// Whoever reads the server log must not learn it. The caller, who wrote the address, still does.
func TestTheLogNamesNoRecipientOfAnEmailToSeveral(t *testing.T) {
	const secret = "dan.secret@example.org"
	notCreated := func(kind, text string) []any {
		return []any{"EmailSubmission/set", map[string]any{"notCreated": map[string]any{"s": map[string]any{"type": kind, "description": text}}}, "s"}
	}
	created := []any{"EmailSubmission/set", map[string]any{"created": map[string]any{"s": map[string]any{"id": "sub", "undoStatus": "final"}}}, "s"}
	no := func(reply string) map[string]any { return map[string]any{"delivered": "no", "smtpReply": reply} }
	type servers func(t *testing.T) mailbackend.Backend

	for name, tc := range map[string]struct {
		open servers
		// log is the error in the log and shown a part of what the caller sees, for an email to
		// several. When alone is set, both hold it for an email to the secret address only.
		log, shown, alone string
	}{
		"stalwart refuses every recipient": {
			func(t *testing.T) mailbackend.Backend {
				return stalwartRefusing(t, created, map[string]any{"bob@example.org": no("550 no bob"), "cat@example.org": no("452 full"), secret: no("550 5.1.1 <" + secret + "> unknown")})
			},
			"stalwart did not queue the message: notQueued (550, 452), for an email to 3 recipients",
			"notQueued: bob@example.org: 550 no bob; cat@example.org: 452 full; " + secret + ": 550 5.1.1 <" + secret + "> unknown",
			"notQueued: 550 5.1.1 <" + secret + "> unknown",
		},
		"stalwart refuses the submission": {
			func(t *testing.T) mailbackend.Backend {
				return stalwartRefusing(t, notCreated("invalidRecipients", "<"+secret+"> is not valid"), nil)
			},
			"stalwart did not submit the message: invalidRecipients, for an email to 3 recipients",
			"invalidRecipients: <" + secret + "> is not valid",
			"invalidRecipients: <" + secret + "> is not valid",
		},
		"stalwart fails": {
			func(t *testing.T) mailbackend.Backend {
				return stalwartRefusing(t, []any{"error", map[string]any{"type": "serverFail", "description": "failed for " + secret}, "s"}, nil)
			},
			"serverFail, for an email to 3 recipients", "the message may have gone out", "",
		},
		"imap refuses a recipient": {
			func(t *testing.T) mailbackend.Backend {
				return imapRefusing(t, map[string]string{secret: "550 5.1.1 <" + secret + "> unknown"}, "250 ok")
			},
			"smtp RCPT: 550, for an email to 3 recipients",
			"550: " + secret + ": 5.1.1 <" + secret + "> unknown",
			"550: 5.1.1 <" + secret + "> unknown",
		},
		"imap refuses to take the message": {
			func(t *testing.T) mailbackend.Backend {
				return imapRefusing(t, map[string]string{"DATA": "451 4.7.1 later for <" + secret + ">"}, "250 ok")
			},
			"smtp DATA: 451, for an email to 3 recipients",
			"451: 4.7.1 later for <" + secret + ">",
			"451: 4.7.1 later for <" + secret + ">",
		},
		"imap refuses the message": {
			func(t *testing.T) mailbackend.Backend {
				return imapRefusing(t, nil, "554 5.7.1 not for <"+secret+">")
			},
			"smtp DATA: 554, for an email to 3 recipients",
			"554: 5.7.1 not for <" + secret + ">",
			"554: 5.7.1 not for <" + secret + ">",
		},
		"imap answers with another code": {
			func(t *testing.T) mailbackend.Backend { return imapRefusing(t, nil, "354 what of <"+secret+">") },
			"smtp DATA: unexpected reply 354, for an email to 3 recipients", "the message may have gone out", "",
		},
		"imap answers without a code": {
			func(t *testing.T) mailbackend.Backend { return imapRefusing(t, nil, "<"+secret+"> what") },
			"smtp DATA: a reply that could not be read, for an email to 3 recipients", "the message may have gone out", "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var requests, notices bytes.Buffer
			old := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&notices, nil)))
			defer slog.SetDefault(old)
			handler := (&Server{Service: service.New(tc.open(t)), Token: "operator-token", Domain: "example.com", Log: &requests}).Handler()
			// send returns what the log and the caller get, over REST and over MCP.
			send := func(recipients string) map[string][2]string {
				t.Helper()
				requests.Reset()
				notices.Reset()
				got := map[string][2]string{}
				rest := serveOnce(t, handler, http.MethodPost, "/v1/inboxes/alice-id/messages", `{"subject":"hi","text":"x",`+recipients+`}`, "rest")
				var problem struct {
					Detail string `json:"detail"`
				}
				if err := json.Unmarshal(rest.Body.Bytes(), &problem); err != nil || rest.Code < 400 {
					t.Fatalf("rest %d %s", rest.Code, rest.Body)
				}
				over := serveOnce(t, handler, http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"send_message","arguments":{"inbox":"alice-id","subject":"hi","text":"x",`+recipients+`}}}`, "mcp")
				var answer struct {
					Result struct {
						IsError bool `json:"isError"`
						Content []struct {
							Text string `json:"text"`
						} `json:"content"`
					} `json:"result"`
				}
				if err := json.Unmarshal(over.Body.Bytes(), &answer); err != nil || !answer.Result.IsError {
					t.Fatalf("mcp %s", over.Body)
				}
				got["rest"] = [2]string{logFor(t, &requests, "rest").Error, problem.Detail}
				got["mcp"] = [2]string{logFor(t, &requests, "mcp").Error, answer.Result.Content[0].Text}
				return got
			}

			for over, got := range send(`"to":"bob@example.org","cc":["cat@example.org"],"bcc":["` + secret + `"]`) {
				if !strings.Contains(got[0], tc.log) {
					t.Errorf("%s logged %q, want %q", over, got[0], tc.log)
				}
				if !strings.Contains(got[1], tc.shown) {
					t.Errorf("%s showed %q, want %q", over, got[1], tc.shown)
				}
			}
			if all := requests.String() + notices.String(); strings.Contains(all, "@example.org") || strings.Contains(all, "secret") {
				t.Errorf("the log names a recipient: %s", all)
			}
			for over, got := range send(`"to":"` + secret + `"`) {
				if tc.alone != "" && (!strings.Contains(got[0], tc.alone) || !strings.Contains(got[1], tc.alone)) {
					t.Errorf("%s with one recipient logged %q and showed %q, want %q in both", over, got[0], got[1], tc.alone)
				}
			}
		})
	}
}
