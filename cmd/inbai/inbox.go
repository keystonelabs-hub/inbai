// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/keystonelabs-hub/inbai/internal/config"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

func inboxCreate(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("inbox create", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file (default $INBAI_CONFIG, else inbai/config.json in the user config directory)")
	asJSON := fs.Bool("json", false, "print JSON")
	quotaBytes := fs.Int64("quota-bytes", 0, "optional per-inbox disk storage cap in bytes")
	domain := fs.String("domain", "", "domain to create the inbox in (default is the config domain)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 || *quotaBytes < 0 {
		writef(stderr, "usage: inbai inbox create [--domain name] [--quota-bytes n] <local-part>\n")
		return 2
	}
	local := strings.ToLower(strings.TrimSpace(fs.Arg(0)))
	cfg, path, client, code := openAPI(configPath, stderr, getenv)
	if code != 0 {
		return code
	}
	if problem := configOwnerProblem(path); problem != "" {
		writef(stderr, "inbox create: %s\n", problem)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	created, err := client.createInbox(ctx, local, strings.ToLower(strings.TrimSpace(*domain)), *quotaBytes)
	if err != nil {
		writef(stderr, "inbox create: %s\n", err)
		return 1
	}
	if cfg.Inboxes == nil {
		cfg.Inboxes = map[string]string{}
	}
	cfg.Inboxes[created.Address] = created.ID
	if err := writeConfig(path, cfg); err != nil {
		writef(stderr, "write config: %s\n", err)
		return 1
	}
	emit(stdout, *asJSON, "Created "+created.Address+"\n", created)
	return 0
}

func inboxList(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("inbox list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		writef(stderr, "usage: inbai inbox list [--limit n] [--cursor token] [--config path] [--json]\n")
		fs.PrintDefaults()
	}
	configPath := fs.String("config", "", "config file")
	asJSON := fs.Bool("json", false, "print JSON")
	cursor := fs.String("cursor", "", "opaque cursor from the previous page")
	limit := fs.Int("limit", 0, "page size, from 1 to 100")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	_, _, client, code := openAPI(configPath, stderr, getenv)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	inboxes, next, err := client.listInboxes(ctx, *cursor, *limit)
	if err != nil {
		writef(stderr, "inbox list: %s\n", err)
		return 1
	}
	if *asJSON {
		body := map[string]any{"inboxes": inboxes}
		if next != "" {
			body["next"] = next
		}
		emit(stdout, true, "", body)
		return 0
	}
	if len(inboxes) == 0 {
		writef(stdout, "No inboxes.\n")
	} else {
		for _, inbox := range inboxes {
			writef(stdout, "%s\t%s\n", inbox.Address, inbox.ID)
		}
	}
	if next != "" {
		writef(stdout, "next %s\n", next)
	}
	return 0
}

func inboxDelete(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("inbox delete", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		writef(stderr, "usage: inbai inbox delete <address|local-part>\n")
		return 2
	}
	cfg, path, client, code := openAPI(configPath, stderr, getenv)
	if code != 0 {
		return code
	}
	if problem := configOwnerProblem(path); problem != "" {
		writef(stderr, "inbox delete: %s\n", problem)
		return 2
	}
	address, id, ok := findInbox(client, cfg, "inbox delete", fs.Arg(0), stderr)
	if !ok {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := client.deleteInbox(ctx, id); err != nil {
		writef(stderr, "inbox delete: %s\n", err)
		return 1
	}
	if _, saved := cfg.Inboxes[address]; saved {
		delete(cfg.Inboxes, address)
		if err := writeConfig(path, cfg); err != nil {
			writef(stderr, "write config: %s\n", err)
			return 1
		}
	}
	writef(stdout, "Deleted %s\n", address)
	return 0
}

func messageList(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("message list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file (default $INBAI_CONFIG, else inbai/config.json in the user config directory)")
	asJSON := fs.Bool("json", false, "print JSON")
	query := fs.String("query", "", "search message text")
	cursor := fs.String("cursor", "", "opaque cursor from the previous page")
	limit := fs.Int("limit", 0, "page size, from 1 to 100")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		writef(stderr, "usage: inbai message list [--query text] <address|local-part>\n")
		return 2
	}
	cfg, _, client, code := openAPI(configPath, stderr, getenv)
	if code != 0 {
		return code
	}
	_, accountID, ok := findInbox(client, cfg, "message list", fs.Arg(0), stderr)
	if !ok {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	messages, next, err := client.listMessages(ctx, accountID, *query, *cursor, *limit)
	if err != nil {
		writef(stderr, "message list: %s\n", err)
		return 1
	}
	if *asJSON {
		body := map[string]any{"messages": messages}
		if next != "" {
			body["next"] = next
		}
		emit(stdout, true, "", body)
		return 0
	}
	if len(messages) == 0 {
		writef(stdout, "No messages.\n")
	} else {
		for _, message := range messages {
			writef(stdout, "%s\t%s\n", mailSubject(message.Subject), mailField(message.Preview))
		}
	}
	if next != "" {
		writef(stdout, "next %s\n", next)
	}
	return 0
}

func messageSend(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("message send", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file (default $INBAI_CONFIG, else inbai/config.json in the user config directory)")
	asJSON := fs.Bool("json", false, "print JSON")
	from := fs.String("from", "", "sender address")
	to := fs.String("to", "", "recipient address")
	subject := fs.String("subject", "", "subject")
	body := fs.String("body", "", "plain text body")
	attach := fs.String("attach", "", "file to attach")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *from == "" || *to == "" || *subject == "" {
		writef(stderr, "usage: inbai message send --from <address|local-part> --to <address> --subject <text> [--body <text>] [--attach <file>]\n")
		return 2
	}
	cfg, _, client, code := openAPI(configPath, stderr, getenv)
	if code != 0 {
		return code
	}
	fromAddress, accountID, ok := findInbox(client, cfg, "message send", *from, stderr)
	if !ok {
		return 1
	}
	files, code := readAttach(*attach, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	refused, err := client.send(ctx, accountID, apiSend{From: fromAddress, To: *to, Subject: *subject, Text: *body, Attachments: files}, "")
	if err != nil {
		writef(stderr, "message send: %s\n", err)
		return 1
	}
	emitSent(stdout, *asJSON, "Sent "+*subject+" to "+*to+"\n", refused)
	return 0
}

// emitSent prints that a message went out, and the recipients the mail server refused.
func emitSent(stdout io.Writer, asJSON bool, text string, refused []mailbackend.Refusal) {
	value := map[string]any{"status": "submitted"}
	if len(refused) > 0 {
		value["refused"] = refused
		text += "The mail server refused these recipients. The others get the message:\n"
		for _, one := range refused {
			text += "  " + mailField(one.Address) + ": " + mailField(one.Reason) + "\n"
		}
	}
	emit(stdout, asJSON, text, value)
}

func messageGet(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("message get", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file (default $INBAI_CONFIG, else inbai/config.json in the user config directory)")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		writef(stderr, "usage: inbai message get <address|local-part> <message-id>\n")
		return 2
	}
	cfg, _, client, code := openAPI(configPath, stderr, getenv)
	if code != 0 {
		return code
	}
	_, accountID, ok := findInbox(client, cfg, "message get", fs.Arg(0), stderr)
	if !ok {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	message, err := client.getMessage(ctx, accountID, fs.Arg(1))
	if err != nil {
		writef(stderr, "message get: %s\n", err)
		return 1
	}
	if *asJSON {
		emit(stdout, true, "", message)
		return 0
	}
	writef(stdout, "%s\n%s\n", mailField(message.Subject), mailLines(message.Text))
	if message.TextTruncated {
		writef(stdout, "note: the body was cut at the 1 MiB limit; the message is longer than shown\n")
	}
	if message.HiddenTextRemoved {
		writef(stdout, "note: text or characters a person would not see were left out\n")
	}
	for _, file := range message.Attachments {
		if file.BlobID == "" {
			writef(stdout, "attachment - %s\n", mailField(file.Name))
			continue
		}
		writef(stdout, "attachment %s %s\n", file.BlobID, mailField(file.Name))
	}
	return 0
}

// mailField returns a subject, a preview or a file name from a mail for one line
// of output. When every character prints it is returned as it is, and as a
// quoted Go string otherwise, with an escape for only the characters that do
// not print.
//
// A no-break space and the characters that join letters or emoji do not count:
// ordinary mail has them, and they do not change where the text is.
func mailField(s string) string {
	for _, r := range s {
		if !unicode.IsPrint(r) && !unicode.Is(unicode.Zs, r) && r != '\u200c' && r != '\u200d' {
			return strconv.Quote(s)
		}
	}
	return s
}

// mailSubject returns the subject that starts a line of message list. One that
// starts as the line with the cursor does is in quotes.
func mailSubject(s string) string {
	field := mailField(s)
	if words := strings.Fields(s); field == s && len(words) > 0 && words[0] == "next" {
		return strconv.Quote(s)
	}
	return field
}

// mailLines returns the text of a mail with every line ending as a line feed.
// A carriage return alone counts as a line ending.
func mailLines(s string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
}

func messageAttachment(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("message attachment", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file")
	output := fs.String("output", "", "file to write")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 3 || *output == "" {
		writef(stderr, "usage: inbai message attachment --output <file> <address|local-part> <message-id> <blob-id>\n")
		return 2
	}
	cfg, _, client, code := openAPI(configPath, stderr, getenv)
	if code != 0 {
		return code
	}
	_, accountID, ok := findInbox(client, cfg, "message attachment", fs.Arg(0), stderr)
	if !ok {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	data, err := client.download(ctx, accountID, fs.Arg(1), fs.Arg(2))
	if err != nil {
		writef(stderr, "message attachment: %s\n", err)
		return 1
	}
	if err := savePrivateFile(*output, data); err != nil {
		writef(stderr, "message attachment: %s\n", err)
		return 1
	}
	writef(stdout, "Wrote %s\n", *output)
	return 0
}

func messageReply(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("message reply", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file (default $INBAI_CONFIG, else inbai/config.json in the user config directory)")
	asJSON := fs.Bool("json", false, "print JSON")
	to := fs.String("to", "", "recipient address")
	subject := fs.String("subject", "", "subject (default: the original subject with Re: in front)")
	body := fs.String("body", "", "plain text body")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 2 || *to == "" {
		writef(stderr, "usage: inbai message reply --to <address> [--subject <text>] [--body <text>] <address|local-part> <message-id>\n")
		return 2
	}
	cfg, _, client, code := openAPI(configPath, stderr, getenv)
	if code != 0 {
		return code
	}
	address, accountID, ok := findInbox(client, cfg, "message reply", fs.Arg(0), stderr)
	if !ok {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	refused, err := client.reply(ctx, accountID, fs.Arg(1), apiSend{From: address, To: *to, Subject: *subject, Text: *body}, "")
	if err != nil {
		writef(stderr, "message reply: %s\n", err)
		return 1
	}
	emitSent(stdout, *asJSON, "Replied to "+fs.Arg(1)+"\n", refused)
	return 0
}

func messageDelete(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("message delete", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file (default $INBAI_CONFIG, else inbai/config.json in the user config directory)")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		writef(stderr, "usage: inbai message delete <address|local-part> <message-id>\n")
		return 2
	}
	cfg, _, client, code := openAPI(configPath, stderr, getenv)
	if code != 0 {
		return code
	}
	_, accountID, ok := findInbox(client, cfg, "message delete", fs.Arg(0), stderr)
	if !ok {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := client.deleteMessage(ctx, accountID, fs.Arg(1)); err != nil {
		writef(stderr, "message delete: %s\n", err)
		return 1
	}
	emit(stdout, *asJSON, "Deleted "+fs.Arg(1)+"\n", map[string]string{"deleted": fs.Arg(1)})
	return 0
}

func readAttach(path string, stderr io.Writer) ([]apiFile, int) {
	if path == "" {
		return nil, 0
	}
	data, err := os.ReadFile(path)
	if err != nil {
		writef(stderr, "message send: %s\n", err)
		return nil, 1
	}
	return []apiFile{{
		Name: filepath.Base(path),
		Type: mime.TypeByExtension(filepath.Ext(path)),
		Data: data,
	}}, 0
}

func openAPI(configPath *string, stderr io.Writer, getenv func(string) string) (config.File, string, apiClient, int) {
	path, err := configFilePath(*configPath, stderr, getenv)
	if err != nil {
		writef(stderr, "config: %s\n", err)
		return config.File{}, "", apiClient{}, 1
	}
	cfg, err := readConfig(path)
	if err != nil {
		writef(stderr, "read config: %s\n", err)
		return config.File{}, "", apiClient{}, 1
	}
	base := apiBaseURL(cfg.APIURL, stderr)
	token, code := resolveAPIToken(base, path, cfg, stderr, getenv)
	if code != 0 {
		return config.File{}, "", apiClient{}, code
	}
	return cfg, path, apiClient{base: base, configPath: path, token: token}, 0
}

func resolveAPIToken(base, configPath string, cfg config.File, stderr io.Writer, getenv func(string) string) (string, int) {
	token, code, problem := lookupAPIToken(context.Background(), base, configPath, cfg, getenv)
	if code != 0 {
		writef(stderr, "%s\n", problem)
	}
	return token, code
}

// lookupAPIToken finds the bearer token in the same order as resolveAPIToken, and writes
// nothing. On failure it returns the exit code and the message resolveAPIToken prints. A
// token exchange ends after 30 seconds, or earlier when ctx ends.
func lookupAPIToken(ctx context.Context, base, configPath string, cfg config.File, getenv func(string) string) (string, int, string) {
	if getenv != nil {
		if token := getenv("INBAI_OPERATOR_TOKEN"); token != "" {
			return operatorToken(ctx, base, configPath, token)
		}
		id := getenv("INBAI_CLIENT_ID")
		secret := getenv("INBAI_CLIENT_SECRET")
		if id != "" || secret != "" {
			if id == "" || secret == "" {
				return "", 2, "INBAI_CLIENT_ID and INBAI_CLIENT_SECRET must both be set."
			}
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			token, err := exchangeToken(ctx, base, configPath, id, secret)
			if err != nil {
				return "", 1, "auth: " + err.Error()
			}
			return token, 0, ""
		}
	}
	if cfg.ClientID != "" && cfg.ClientSecret != "" {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		token, err := exchangeToken(ctx, base, configPath, cfg.ClientID, cfg.ClientSecret)
		if err != nil {
			return "", 1, "auth: " + err.Error()
		}
		return token, 0, ""
	}
	if cfg.OperatorToken != "" {
		return operatorToken(ctx, base, configPath, cfg.OperatorToken)
	}
	return "", 2, "INBAI_OPERATOR_TOKEN is required, or run inbai login."
}

// operatorToken returns token when checkSocket lets it go to base.
func operatorToken(ctx context.Context, base, configPath, token string) (string, int, string) {
	if err := checkSocket(ctx, base, configPath); err != nil {
		return "", 1, err.Error()
	}
	return token, 0, ""
}

func emit(stdout io.Writer, asJSON bool, text string, value any) {
	if !asJSON {
		writef(stdout, "%s", text)
		return
	}
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(value)
}

// findInbox returns the address and id of the inbox an argument names. It looks
// in the config first and asks the server only when the config does not have the
// address. The server's inboxes are not added to the config. When it finds no
// inbox, it prints why after the name of the command.
//
// An argument without an @ can also be an inbox id, but only for a command that
// reads: a word that was meant as a name must not delete from, or send as, the
// inbox that has it as its id. findInbox reads every page before it decides, and
// refuses an argument that fits two inboxes, because either can be meant. Two
// inboxes with one address, as in IMAP mode, can only be told apart by the id.
func findInbox(client apiClient, cfg config.File, command, arg string, stderr io.Writer) (address, id string, ok bool) {
	address, id, ok = resolveInbox(cfg, arg)
	if ok {
		return address, id, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	arg = strings.TrimSpace(arg)
	var byAddress, twin, byID apiInbox
	var elsewhere []apiInbox // the inboxes that have the word as their name in another domain
	local, _, _ := strings.Cut(address, "@")
	for cursor := ""; ; {
		inboxes, next, err := client.listInboxes(ctx, cursor, 100)
		if err != nil {
			writef(stderr, "%s: %s\n", command, err)
			return "", "", false
		}
		for _, inbox := range inboxes {
			listed := strings.ToLower(inbox.Address)
			if !strings.Contains(arg, "@") {
				if inbox.ID == arg {
					byID = inbox
				} else if listed != address && strings.HasPrefix(listed, strings.ToLower(arg)+"@") {
					elsewhere = append(elsewhere, inbox)
				}
			} else if listed == address && inbox.ID == local {
				byID = inbox
			}
			switch {
			// The server can list an inbox without an address. An empty argument does not name it.
			case listed != address || address == "":
			case byAddress.ID == "" || byAddress.ID == inbox.ID:
				byAddress = inbox
			default:
				twin = inbox
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	reads := command == "message list" || command == "message get" || command == "message attachment"
	named := byAddress
	for _, other := range elsewhere {
		if named.ID == "" || !strings.EqualFold(other.Address, byID.Address) && strings.EqualFold(named.Address, byID.Address) {
			named = other
		}
	}
	sameSharedAddress := reads && byID.ID != "" && byID.Address != "" && named.ID != "" && strings.EqualFold(byID.Address, named.Address)
	switch {
	case twin.ID != "" && sameSharedAddress:
		return byID.Address, byID.ID, true
	case twin.ID != "" && byID.ID != "" && named.ID != "" && !strings.EqualFold(byID.Address, named.Address):
		writef(stderr, "%s: %s is the id of %s and the name in %s. Give the full address.\n", command, arg, cmp.Or(byID.Address, "another inbox"), named.Address)
	case twin.ID != "" && reads:
		writef(stderr, "%s: %s is the address of two inboxes. Give the id, such as %s or %s.\n", command, address, byAddress.ID, twin.ID)
	case twin.ID != "":
		writef(stderr, "%s: %s is the address of two inboxes, and the command cannot tell them apart.\n", command, address)
	case byID.ID == "" && byAddress.ID == "":
		writef(stderr, "%s: %s is not an inbox on this server. See inbai inbox list.\n", command, address)
	case byID.ID == "" || byID.ID == byAddress.ID:
		return byAddress.Address, byAddress.ID, true
	case sameSharedAddress:
		return byID.Address, byID.ID, true
	case named.ID != "" && strings.EqualFold(named.Address, byID.Address):
		writef(stderr, "%s: %s is the address of two inboxes, and the command cannot tell them apart.\n", command, strings.ToLower(byID.Address))
	case named.ID != "":
		writef(stderr, "%s: %s is the id of %s and the name in %s. Give the full address.\n", command, arg, cmp.Or(byID.Address, "another inbox"), named.Address)
	case !reads && byID.Address == "":
		writef(stderr, "%s: %s is the id of an inbox without an address, and the command needs an address.\n", command, arg)
	case !reads:
		writef(stderr, "%s: %s is not the name of an inbox, but the id of %s. Give the full address.\n", command, arg, byID.Address)
	default:
		return byID.Address, byID.ID, true
	}
	return "", "", false
}

// resolveInbox turns an inbox argument into the address stored in the config
// and its account id. A value with an @ is an address. A bare local part gets
// the config domain, and both are lowercased the way inbox create does. When
// the config has no domain, a bare name is looked up as given. The returned
// address is the resolved one even when it is not in the config.
func resolveInbox(cfg config.File, arg string) (address, id string, ok bool) {
	address = strings.ToLower(strings.TrimSpace(arg))
	if !strings.Contains(address, "@") && cfg.Domain != "" {
		address += "@" + strings.ToLower(cfg.Domain)
	}
	id, ok = cfg.Inboxes[address]
	return address, id, ok
}
