// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

// Login is the mailbox password for one account that already exists.
type Login struct {
	User     string `json:"user"`
	Password string `json:"password"`
}

// Config selects the IMAP and SMTP servers and the account file.
// The account file is a JSON object of account id to user and password.
//
// IMAPSecurity and SMTPSecurity are tls, starttls, or none. Empty is the
// default for the port: 993 and 465 are tls, 143, 587, and 25 are starttls.
// Another port needs an explicit value. none is refused for a host that is
// not loopback unless AllowPlaintext is set. InsecureTLS skips certificate
// verification.
type Config struct {
	IMAP           string
	SMTP           string
	IMAPSecurity   string
	SMTPSecurity   string
	AllowPlaintext bool
	InsecureTLS    bool
	Accounts       string
	// AuthservID is the authserv-id the mail server writes in the
	// Authentication-Results fields it adds, usually its hostname. Only that
	// server's results are reported. When it is empty, none are.
	AuthservID string
	// Domain is the server's own mail domain. ListInboxes gives an account in it
	// by the part before the @, and an account in another domain by its whole
	// login. When it is empty, every login is cut at the @.
	Domain string
}

// Backend reads and submits mail for accounts named in the account file.
// Open sets both security modes. An empty mode, which only a Backend built
// in this package's tests has, is plaintext.
type Backend struct {
	imap         string
	smtp         string
	imapSecurity Security
	smtpSecurity Security
	tlsBase      *tls.Config
	accounts     map[string]Login
	dial         func(context.Context, string, string) (net.Conn, error)

	authservID string
	domain     string

	mu      sync.Mutex
	refused map[string]refusal     // by account
	good    map[loginKey]goodLogin // the last good login
	trying  map[loginKey]*loginTry // the login that other calls wait for
	stuck   map[string]stuckAt     // by account, the last message the server failed on; the next clean-up begins after it
	unread  map[string]error       // by account, why ListBefore last left out a page
	listed  map[string]listing     // by account, what ListBefore gave last
}

// listing is what a list of old mail of one account gave.
type listing struct {
	pages [2][]string // the ids of the last two pages
	spent bool        // a delete of one of the ids failed
}

// stuckAt is a message by its UID and the UIDVALIDITY of its mailbox.
type stuckAt struct {
	validity uint32
	uid      int
}

// errRecreated ends a clean-up, and a read or delete of an id from before: the mailbox was
// recreated on the mail server, for example by a restore, and its messages have new ids.
var errRecreated = errors.New("the mailbox was recreated on the mail server (UIDVALIDITY changed)")

// refusedWait is how long a refused login is answered from memory. Many mail servers ban
// an address after 5 refused logins in 10 minutes, or 100 in a day, and count all accounts
// together. One try in 15 minutes stays below the first with four refused accounts and
// below the second with one. There is no limit over all accounts, because it would also
// hold back an account that was not tried yet and has the right password.
const refusedWait = 15 * time.Minute

// refusal is a login the IMAP or the SMTP server refused. It holds back the protocol it was
// for, or both.
type refusal struct {
	login Login
	proto protocol
	both  bool
	until time.Time
	err   error
}

// heldUntil returns when proto may log in again. When both are held back, the one that was
// not refused goes first. Otherwise an account that may read but not send would never read
// while an agent keeps sending: each send would be refused and hold back the reads again.
// The refused one goes when the other has had an answer, or after a second refusedWait.
func (r refusal) heldUntil(proto protocol) time.Time {
	switch {
	case r.both && proto == r.proto:
		return r.until.Add(refusedWait)
	case r.both || proto == r.proto:
		return r.until
	}
	return time.Time{}
}

// refusedBefore returns the error of a login that was refused a short time ago, or nil.
// Another user or password in the account file is a new login.
func (b *Backend) refusedBefore(proto protocol, account string, login Login) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.remembered(proto, account, login)
}

// remembered is refusedBefore for a caller that holds mu.
func (b *Backend) remembered(proto protocol, account string, login Login) error {
	last, ok := b.refused[account]
	until := last.heldUntil(proto)
	if !ok || last.login != login || !time.Now().Before(until) {
		return nil
	}
	when := until.UTC().Format(time.TimeOnly + " UTC")
	if until.After(last.until) {
		when += fmt.Sprintf(", or the next answer to an %s login", proto.other())
	}
	return fmt.Errorf("%w (login not tried again before %s)", last.err, when)
}

// noteLogin remembers a refused and a good login. Another failure changes nothing, because
// the server did not check the login.
//
// A refusal holds back both protocols, because they share one password. But when the same
// login was good for the other protocol within refusedWait, the password is right, and the
// account may only not use this one. Then only this one is held back. If the password was
// changed on the server in that time, this costs one more try: a send is refused and holds
// back sends, then a read is refused and holds back both.
func (b *Backend) noteLogin(proto protocol, account string, login Login, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case errors.Is(err, mailbackend.ErrLoginRefused):
		last := refusal{login: login, proto: proto, both: true, until: time.Now().Add(refusedWait), err: err}
		delete(b.good, loginKey{account, proto})
		other := loginKey{account, proto.other()}
		if good, ok := b.good[other]; ok && good.login == login && time.Since(good.at) < refusedWait {
			last.both = false
			// The next login of the other one goes alone, in case the password was changed.
			good.checkAgain = true
			b.good[other] = good
		}
		if b.refused == nil {
			b.refused = map[string]refusal{}
		}
		b.refused[account] = last
	// A good login that began before a refusal does not end it.
	case err == nil && b.remembered(proto, account, login) == nil:
		if last := b.refused[account]; last.both || last.proto == proto {
			delete(b.refused, account)
		}
		if b.good == nil {
			b.good = map[loginKey]goodLogin{}
		}
		b.good[loginKey{account, proto}] = goodLogin{login: login, at: time.Now()}
	}
}

// Open reads the account file and returns a backend. It does not connect yet.
func Open(cfg Config) (*Backend, error) {
	if cfg.IMAP == "" || cfg.SMTP == "" || cfg.Accounts == "" {
		return nil, errors.New("imap: address and account file are required")
	}
	imapSecurity, err := resolveSecurity("INBAI_IMAP_SECURITY", cfg.IMAPSecurity, cfg.IMAP, imapPorts, cfg.AllowPlaintext)
	if err != nil {
		return nil, err
	}
	smtpSecurity, err := resolveSecurity("INBAI_SMTP_SECURITY", cfg.SMTPSecurity, cfg.SMTP, smtpPorts, cfg.AllowPlaintext)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(cfg.Accounts)
	if err != nil {
		return nil, err
	}
	var accounts map[string]Login
	if err := json.Unmarshal(raw, &accounts); err != nil {
		return nil, err
	}
	if len(accounts) == 0 {
		return nil, errors.New("imap: account file is empty")
	}
	return &Backend{
		imap:         cfg.IMAP,
		smtp:         cfg.SMTP,
		imapSecurity: imapSecurity,
		smtpSecurity: smtpSecurity,
		tlsBase:      &tls.Config{InsecureSkipVerify: cfg.InsecureTLS}, //nolint:gosec // only when the operator sets INBAI_IMAP_TLS_INSECURE=1
		accounts:     accounts,
		authservID:   strings.TrimSpace(cfg.AuthservID),
		domain:       strings.TrimSpace(cfg.Domain),
	}, nil
}

// Security returns the IMAP and SMTP modes Open chose.
func (b *Backend) Security() (imapMode, smtpMode Security) {
	return b.imapSecurity, b.smtpSecurity
}

// CreateInbox reports that this backend cannot provision a mailbox.
func (b *Backend) CreateInbox(context.Context, mailbackend.InboxSpec) (string, error) {
	return "", errors.New("imap: this backend does not provision accounts")
}

// CreateInboxes reports that this backend cannot provision mailboxes.
func (b *Backend) CreateInboxes(context.Context, []mailbackend.InboxSpec) ([]string, error) {
	return nil, errors.New("imap: this backend does not provision accounts")
}

// DeleteInbox reports that this backend cannot remove an account.
func (b *Backend) DeleteInbox(context.Context, string) error {
	return errors.New("imap: this backend does not delete accounts")
}

// ListInboxes returns the accounts named in the account file. Local is the part
// before the @ for a login in Config.Domain, in any letter case, and the whole
// login for one in another domain.
func (b *Backend) ListInboxes(_ context.Context, page mailbackend.Page) ([]mailbackend.Account, string, error) {
	out := make([]mailbackend.Account, 0, len(b.accounts))
	for id, login := range b.accounts {
		local := login.User
		if at := strings.IndexByte(local, '@'); at > 0 && (b.domain == "" || strings.EqualFold(local[at+1:], b.domain)) {
			local = local[:at]
		}
		out = append(out, mailbackend.Account{ID: id, Local: local})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return mailbackend.Slice(out, func(account mailbackend.Account) string { return account.ID }, page)
}

// SenderAddresses returns the account's login user from the account file.
// This backend has no alias list, so that is the only address the account sends as.
func (b *Backend) SenderAddresses(_ context.Context, account string) ([]string, error) {
	login, err := b.login(account)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(login.User, "@") {
		return nil, fmt.Errorf("imap: account %s logs in as %q, which is not an email address", account, login.User)
	}
	return []string{login.User}, nil
}

// Download reports that IMAP messages are read with Get. There is no blob id.
func (b *Backend) Download(context.Context, string, string) ([]byte, error) {
	return nil, errors.New("imap: this backend has no blob download")
}

// Deliver submits one message over SMTP using the account password. When ctx ends
// before the end of the message is sent, the message is not sent. After that
// Deliver waits for the server's reply, also when ctx ends. A send whose login was refused,
// now or a short time ago, is mailbackend.ErrLoginRefused, and the message is not sent.
// When the server refuses one of several recipients, nothing is sent to the others either,
// and the error names the address. So it never returns a refused recipient without an error.
func (b *Backend) Deliver(ctx context.Context, msg mailbackend.Outbound) ([]mailbackend.Refusal, error) {
	return nil, b.deliver(ctx, msg)
}

func (b *Backend) deliver(ctx context.Context, msg mailbackend.Outbound) error {
	for _, file := range msg.Attachments {
		if err := noLineBreaks("attachment type", file.Type); err != nil {
			return err
		}
	}
	for _, field := range []struct {
		name      string
		addresses []string
	}{{"to", []string{msg.To}}, {"cc", msg.Cc}, {"bcc", msg.Bcc}} {
		if slices.ContainsFunc(field.addresses, func(one string) bool { return !oneAddress(one) }) {
			return fmt.Errorf("%w: %s must be one address, without a name", mailbackend.ErrInvalid, field.name)
		}
	}
	login, err := b.login(msg.AccountID)
	if err != nil {
		return err
	}
	var client *smtp.Client
	var conn *boundConn
	var host string
	err = b.logIn(ctx, sending, msg.AccountID, login, func(ctx context.Context) (_ *boundConn, _ io.Closer, err error) {
		client, conn, host, err = b.openSMTP(ctx)
		return conn, client, err
	}, func() error {
		if err := client.Auth(b.smtpAuth(login, host)); err != nil {
			return authError(msg.AccountID, login, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	from := msg.From
	if from == "" {
		from = login.User
	}
	if err := client.Mail(from); err != nil {
		return refused("MAIL", err)
	}
	// The server sends nothing before it has the message, so when it refuses one recipient,
	// closing the connection keeps the message from the others too.
	recipients := msg.Recipients()
	for _, address := range recipients {
		if err := client.Rcpt(address); err != nil {
			err = refusedSend("RCPT", err, len(recipients))
			var refusal *mailbackend.RefusedError
			if errors.As(err, &refusal) && refusal.Recipients > 1 {
				// The server's own text often does not say which one it was.
				refusal.Refused = []mailbackend.Refusal{{Address: address, Reason: mailbackend.ReplyText(refusal.Description)}}
			}
			return err
		}
	}
	writer, err := client.Data()
	if err != nil {
		return refusedSend("DATA", err, len(recipients))
	}
	if _, err := writer.Write(messageBytes(msg, from)); err != nil {
		_ = writer.Close()
		return err
	}
	if err := conn.commit(); err != nil {
		return err
	}
	// Close sends the rest of the message and the final dot, and reads the reply. Without a
	// clear reply, the server may have the message.
	err = refusedSend("DATA", writer.Close(), len(recipients))
	var refusal *mailbackend.RefusedError
	if err != nil && !errors.As(err, &refusal) {
		return fmt.Errorf("%w: %w", mailbackend.ErrUnsure, err)
	}
	return err
}

// List returns the inbox messages with their subjects, newest first.
func (b *Backend) List(ctx context.Context, account string, page mailbackend.Page) ([]mailbackend.Message, string, error) {
	return b.fetchSearch(ctx, account, "ALL", newestPage(page))
}

var _ mailbackend.OldLister = (*Backend)(nil)

// ListBefore returns one page of the inbox messages received before a time, oldest first,
// so a caller that runs out of time has seen the oldest mail. The page can also hold mail
// from the first days after that time, and mail without a received time, so the caller
// must compare ReceivedAt itself.
//
// One message the server fails on must not hold back the others for ever. The next list
// begins with the messages after the last one that the read of a page or the Delete of a
// listed message failed on, and ends with that one. A page that cannot be read is empty
// and the list goes on. The error comes at the end, after one more empty page: a caller
// may read a page before it deletes the mail of the one before. When two pages in a row
// fail, the list ends there. It also ends when the mailbox is recreated between two pages,
// and the next list begins with the oldest mail of the new one.
func (b *Backend) ListBefore(ctx context.Context, account string, before time.Time, page mailbackend.Page) ([]mailbackend.Message, string, error) {
	at, err := parseOldCursor(page.After)
	if err != nil {
		return nil, "", err
	}
	b.mu.Lock()
	unread := b.unread[account]
	b.mu.Unlock()
	if page.After != "" && at.after == 0 {
		if unread == nil {
			return nil, "", mailbackend.ErrPage
		}
		return nil, "", fmt.Errorf("imap: some old mail was not read: %w", unread)
	}
	last := 0 // the last UID of the page, when the server is asked for one
	messages, next, err := b.fetchSearch(ctx, account, "BEFORE "+dayAfter(before), func(validity uint32, uids []int) ([]int, string, error) {
		if page.After == "" {
			at = oldCursor{validity: validity, start: b.beginList(account, validity)}
		} else if at.validity != validity {
			return nil, "", errRecreated
		}
		kept, more, err := at.pageOf(uids, page.Limit)
		if len(kept) > 0 {
			last = kept[len(kept)-1]
		}
		next := ""
		if more || at.failed > 0 {
			next = oldCursor{validity: validity, start: at.start, after: last, failed: at.failed}.String()
		}
		return kept, next, err
	})
	switch {
	case err != nil && (last == 0 || ended(ctx, err)):
		return nil, "", err
	case err != nil:
		b.failedOn(account, stuckAt{at.validity, last}, err)
		if at.failed > 0 && at.failed == at.after {
			return nil, "", err
		}
		return []mailbackend.Message{}, oldCursor{validity: at.validity, start: at.start, after: last, failed: last}.String(), nil
	}
	b.keepListed(account, messages)
	return messages, next, nil
}

// failedOn remembers the message after which the next list of old mail begins. unread is
// the error when a page that ends with it could not be read.
func (b *Backend) failedOn(account string, at stuckAt, unread error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stuck == nil {
		b.stuck, b.unread = map[string]stuckAt{}, map[string]error{}
	}
	b.stuck[account] = at
	if unread != nil {
		b.unread[account] = unread
	}
}

// beginList forgets what the list of old mail before gave, and returns the UID after which
// a new list begins, or 0. A UID the server failed on means nothing in another mailbox.
func (b *Backend) beginList(account string, validity uint32) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.listed, account)
	if at := b.stuck[account]; at.validity == validity {
		return at.uid
	}
	return 0
}

// keep stores what a list of old mail gave. The caller holds mu.
func (b *Backend) keep(account string, kept listing) {
	if b.listed == nil {
		b.listed = map[string]listing{}
	}
	b.listed[account] = kept
}

func (l listing) has(id string) bool {
	return slices.Contains(l.pages[0], id) || slices.Contains(l.pages[1], id)
}

// keepListed remembers the ids of a page of old mail for wasListed. A caller may read a page
// before it deletes the mail of the one before, so the ids of two pages are kept.
func (b *Backend) keepListed(account string, messages []mailbackend.Message) {
	ids := make([]string, len(messages))
	for i, message := range messages {
		ids[i] = message.ID
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	kept := b.listed[account]
	kept.pages = [2][]string{kept.pages[1], ids}
	kept.spent = false
	b.keep(account, kept)
}

// wasListed reports whether a list of old mail gave the id, and answers so only once for a
// list. The clean-up of an account ends with the first message it cannot delete. So a delete
// that fails later is from another caller, and must not choose where the next clean-up
// begins.
func (b *Backend) wasListed(account, id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	kept := b.listed[account]
	if kept.spent || !kept.has(id) {
		return false
	}
	kept.spent = true
	b.keep(account, kept)
	return true
}

// oldCursor is the place in a list of old mail. It carries the start, because the order of
// a list must stay the same to its end.
type oldCursor struct {
	validity uint32 // the UIDVALIDITY of the mailbox
	start    int    // the list begins after this UID
	after    int    // the last UID of the page before, or 0 at the end, where only the error is left
	failed   int    // the last UID of the last page that could not be read, or 0
}

func (c oldCursor) String() string {
	return fmt.Sprintf("%d:%d:%d:%d", c.validity, c.start, c.after, c.failed)
}

// parseOldCursor reads what String wrote. An empty text is the beginning of a list.
func parseOldCursor(text string) (oldCursor, error) {
	var c oldCursor
	if text == "" {
		return c, nil
	}
	_, err := fmt.Sscanf(text, "%d:%d:%d:%d", &c.validity, &c.start, &c.after, &c.failed)
	if err != nil || c.String() != text || c.validity == 0 || c.start < 0 || c.after < 0 || c.failed < 0 || c.after == 0 && c.failed == 0 {
		return oldCursor{}, mailbackend.ErrPage
	}
	return c, nil
}

// pageOf returns the page that follows the cursor. Messages after the start and messages
// before it are never on one page. The page that failed is among the last ones, so mail
// that came after it does not fail with it.
func (c oldCursor) pageOf(uids []int, limit int) ([]int, bool, error) {
	kept, more, err := pageOf(uids, oldestAfter(c.start), c.after, limit)
	for i := 1; i < len(kept); i++ {
		if kept[i] < kept[i-1] {
			return kept[:i], true, nil
		}
	}
	return kept, more, err
}

// dayAfter returns the day for a search that must find every message received before a
// time. BEFORE finds the days before the one it names, and looks at the day of a message as
// the server writes it, without its time and zone (RFC 3501 section 6.4.4). That day is at
// most one day after the day in UTC, so two days more hold all of them. A long period can
// give a year that IMAP cannot write, so the day is never before 1970.
func dayAfter(before time.Time) string {
	day := before.UTC().AddDate(0, 0, 2)
	if first := time.Unix(0, 0).UTC(); day.Before(first) {
		day = first
	}
	return day.Format("2-Jan-2006")
}

// Search returns messages whose text matches the query.
func (b *Backend) Search(ctx context.Context, account, query string, page mailbackend.Page) ([]mailbackend.Message, string, error) {
	quoted, err := quote(query)
	if err != nil {
		return nil, "", fmt.Errorf("search query: %w", err)
	}
	return b.fetchSearch(ctx, account, "TEXT "+quoted, newestPage(page))
}

// Get reads one message and returns the text a person sees in a mail app. From
// and ReplyTo are as the message has them. An id that is not in the form of formatID, that
// the mailbox does not have, or that is from before the mailbox was recreated is
// mailbackend.ErrNotFound.
func (b *Backend) Get(ctx context.Context, account, messageID string) (mailbackend.Message, error) {
	validity, uid, err := parseID(messageID)
	if err != nil {
		return mailbackend.Message{}, err
	}
	number := strconv.Itoa(uid)
	var message mailbackend.Message
	var raw []byte
	err = b.with(ctx, account, func(s *session) error {
		if err := s.openFor(messageID, validity); err != nil {
			return err
		}
		items, err := s.command("UID", "FETCH", number, messageFetch)
		if err != nil {
			return err
		}
		got, ok := fetched(items)[uid]
		if !ok || len(got.literals) == 0 {
			return fmt.Errorf("%w: %s", mailbackend.ErrNotFound, messageID)
		}
		raw = got.literals[0]
		// The whole header, not only the fields read here: AuthenticationOf
		// needs where Authentication-Results sits among the other fields.
		authItems, err := s.command("UID", "FETCH", number, headerFetch)
		if err != nil {
			return err
		}
		auth := fetched(authItems)[uid]
		header := ""
		if len(auth.literals) > 0 {
			header = string(auth.literals[0])
		}
		fields, whole := headerFields(header)
		result := mailbackend.AuthenticationOf(fields, b.authservID, isJunk(flagsOf(auth.text)))
		subject, removed := subjectOf([]byte(header), true)
		// A server may leave out a first line that it cannot read as a field.
		stored, unsure := subjectOf(headerOf(raw), true)
		removed = removed || unsure || stored != subject
		message = mailbackend.Message{
			ID:                messageID,
			Subject:           subject,
			HiddenTextRemoved: removed,
			InReplyTo:         messageIDs(fields, "In-Reply-To"),
			References:        messageIDs(fields, "References"),
			ReceivedAt:        internalDate(auth.text),
			From:              fieldValue(fields, "From"),
			ReplyTo:           fieldValue(fields, "Reply-To"),
			Authentication:    &result,
		}
		message.To, message.Cc, message.RecipientsIncomplete = mailbackend.RecipientsOf(fields)
		// A field can be in a part of the header that was not read.
		message.RecipientsIncomplete = message.RecipientsIncomplete || !whole
		// The same check on both copies, as for the subject.
		storedFields, _ := headerFields(string(headerOf(raw)))
		message.FromUnclear = !oneFrom([]byte(header)) || !oneFrom(headerOf(raw)) ||
			fieldValue(storedFields, "From") != message.From
		if ids := messageIDs(fields, "Message-ID"); len(ids) > 0 {
			message.MessageID = ids[:1]
		}
		return nil
	})
	if err != nil {
		return mailbackend.Message{}, err
	}
	var removed bool
	message.Text, message.TextTruncated, removed, err = messageTextContext(ctx, raw, maxMessageBytes)
	if err != nil {
		return mailbackend.Message{}, err
	}
	message.HiddenTextRemoved = message.HiddenTextRemoved || removed
	return message, nil
}

// maxMessageBytes is the most Get reads of one message. The Stalwart backend
// reads a response of up to 25 MiB.
const maxMessageBytes = 25 << 20

// messageFetch asks for the whole message, up to one byte past maxMessageBytes:
// a partial fetch (RFC 3501 section 6.4.5), so the server sends no more than
// that. The extra byte shows whether the message is longer.
var messageFetch = fmt.Sprintf("(UID BODY.PEEK[]<0.%d>)", maxMessageBytes+1)

// headerFetch asks for the header in the same way, up to one byte past maxHeaderBytes.
var headerFetch = fmt.Sprintf("(UID FLAGS INTERNALDATE BODY.PEEK[HEADER]<0.%d>)", maxHeaderBytes+1)

// maxListSubject is how much of the Subject fields of a message is read for a list or a
// search. The fields of a whole page are one answer, and must fit in maxAnswer.
const maxListSubject = 64 << 10

var subjectFetch = fmt.Sprintf("(UID INTERNALDATE BODY.PEEK[HEADER.FIELDS (SUBJECT)]<0.%d>)", maxListSubject+1)

// capText returns body, cut to at most mailbackend.MaxTextBytes, and whether it
// was cut. The cut moves back past UTF-8 continuation bytes, at most three, so
// it does not split a rune.
func capText(body []byte) (string, bool) {
	if len(body) <= mailbackend.MaxTextBytes {
		return string(body), false
	}
	end := mailbackend.MaxTextBytes
	for back := 1; back < utf8.UTFMax && !utf8.RuneStart(body[end]); back++ {
		end--
	}
	return string(body[:end]), true
}

// Delete marks one message deleted and expunges it. A message the mailbox no longer has is
// no error. An id that is not in the form of formatID, or that is from before the mailbox was
// recreated, is mailbackend.ErrNotFound, and nothing is deleted.
func (b *Backend) Delete(ctx context.Context, account, messageID string) error {
	validity, uid, err := parseID(messageID)
	if err != nil {
		return err
	}
	number := strconv.Itoa(uid)
	selected := false
	err = b.with(ctx, account, func(s *session) error {
		if err := s.openFor(messageID, validity); err != nil {
			return err
		}
		selected = true
		if _, err := s.command("UID", "STORE", number, "+FLAGS.SILENT", `(\Deleted)`); err != nil {
			return err
		}
		_, err := s.command("UID", "EXPUNGE", number)
		return err
	})
	if err != nil && selected && !ended(ctx, err) && b.wasListed(account, messageID) {
		b.failedOn(account, stuckAt{validity, uid}, nil)
	}
	return err
}

// MailState returns uidvalidity and uidnext. Deletes are not part of this cursor.
func (b *Backend) MailState(ctx context.Context, account string) (string, error) {
	var state string
	err := b.with(ctx, account, func(s *session) error {
		items, err := s.command("STATUS", "INBOX", "(UIDVALIDITY UIDNEXT)")
		if err != nil {
			return err
		}
		validity, next, err := statusOf(items)
		if err != nil {
			return err
		}
		state = formatState(validity, next)
		return nil
	})
	return state, err
}

// MailChanges reports UIDs added since the stored uidnext.
// A changed uidvalidity is mailbackend.ErrChangesLost: the ids from before are not found now.
// Messages removed since the cursor are not reported.
func (b *Backend) MailChanges(ctx context.Context, account, since string) (mailbackend.Delta, error) {
	oldValidity, oldNext, err := parseState(since)
	if err != nil {
		return mailbackend.Delta{}, err
	}
	var delta mailbackend.Delta
	err = b.with(ctx, account, func(s *session) error {
		items, err := s.command("STATUS", "INBOX", "(UIDVALIDITY UIDNEXT)")
		if err != nil {
			return err
		}
		validity, next, err := statusOf(items)
		if err != nil {
			return err
		}
		if validity != oldValidity {
			return fmt.Errorf("imap: mailbox uidvalidity changed: %w", mailbackend.ErrChangesLost)
		}
		delta.State = formatState(validity, next)
		if next <= oldNext {
			return nil
		}
		opened, err := s.open("EXAMINE")
		if err != nil {
			return err
		}
		if int(opened) != validity {
			return fmt.Errorf("imap: mailbox uidvalidity changed: %w", mailbackend.ErrChangesLost)
		}
		items, err = s.command("UID", "SEARCH", "UID", fmt.Sprintf("%d:%d", oldNext, next-1))
		if err != nil {
			return err
		}
		for _, uid := range searchUIDs(items) {
			delta.Created = append(delta.Created, formatID(opened, uid))
		}
		return nil
	})
	return delta, err
}

// fetchSearch reads the messages that choose picks from the UIDs the search finds. choose
// also gets the UIDVALIDITY of the mailbox, and returns the next cursor.
func (b *Backend) fetchSearch(ctx context.Context, account, criteria string, choose func(validity uint32, uids []int) ([]int, string, error)) (messages []mailbackend.Message, next string, err error) {
	err = b.with(ctx, account, func(s *session) error {
		validity, err := s.open("SELECT")
		if err != nil {
			return err
		}
		items, err := s.command("UID", "SEARCH", criteria)
		if err != nil {
			return err
		}
		kept, cursor, err := choose(validity, searchUIDs(items))
		if err != nil {
			return err
		}
		next = cursor
		if len(kept) == 0 {
			messages = []mailbackend.Message{}
			return nil
		}
		numbers := make([]string, len(kept))
		for i, uid := range kept {
			numbers[i] = strconv.Itoa(uid)
		}
		items, err = s.command("UID", "FETCH", strings.Join(numbers, ","), subjectFetch)
		if err != nil {
			return err
		}
		got := fetched(items)
		messages = make([]mailbackend.Message, 0, len(kept))
		for _, uid := range kept {
			item := got[uid]
			var header []byte
			if len(item.literals) > 0 {
				header = item.literals[0]
			}
			whole := len(header) <= maxListSubject
			subject, removed := subjectOf(header[:min(len(header), maxListSubject)], false)
			messages = append(messages, mailbackend.Message{
				ID: formatID(validity, uid), Subject: subject, HiddenTextRemoved: removed || !whole, ReceivedAt: internalDate(item.text),
			})
		}
		return nil
	})
	return messages, next, err
}

// newestFirst compares two UIDs. A UID is higher than the UIDs of all messages that came
// into the mailbox before it.
func newestFirst(a, b int) int { return cmp.Compare(b, a) }

// newestPage chooses a page of a list that begins with the newest message. The cursor is the
// id of the last message of the page before. One from before the mailbox was recreated is
// mailbackend.ErrPage.
func newestPage(page mailbackend.Page) func(validity uint32, uids []int) ([]int, string, error) {
	return func(validity uint32, uids []int) ([]int, string, error) {
		after := 0
		if page.After != "" {
			listed, uid, err := parseID(page.After)
			if err != nil || listed != validity {
				return nil, "", mailbackend.ErrPage
			}
			after = uid
		}
		kept, more, err := pageOf(uids, newestFirst, after, page.Limit)
		if !more {
			return kept, "", err
		}
		return kept, formatID(validity, kept[len(kept)-1]), nil
	}
}

// oldestAfter compares two UIDs for a list that begins with the oldest message after uid
// and ends with uid. After 0 that is the oldest of all.
func oldestAfter(uid int) func(a, b int) int {
	return func(a, b int) int {
		if (a > uid) != (b > uid) {
			return cmp.Compare(b, a)
		}
		return cmp.Compare(a, b)
	}
}

// pageOf puts UIDs in order and returns the page that follows after, the last UID of the
// page before, and whether there are more. 0 is the first page. UIDs only grow, so a message
// that arrives between pages has the highest UID and cannot shift or repeat a page. A UID
// that has since been deleted still works.
func pageOf(uids []int, order func(a, b int) int, after, limit int) ([]int, bool, error) {
	limit, err := mailbackend.Page{Limit: limit}.Bound()
	if err != nil {
		return nil, false, err
	}
	sorted := slices.SortedFunc(slices.Values(uids), order)
	var kept []int
	for _, uid := range sorted {
		if after > 0 && order(uid, after) <= 0 {
			continue
		}
		if len(kept) == limit {
			return kept, true, nil
		}
		kept = append(kept, uid)
	}
	return kept, false, nil
}

// with runs fn on a connection that is logged in to account. A panic in it ends the
// call, not inbaid: the background jobs have no other guard.
func (b *Backend) with(ctx context.Context, account string, fn func(*session) error) (err error) {
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("imap: internal error while reading account %q: %v", account, cause)
		}
	}()
	login, err := b.login(account)
	if err != nil {
		return err
	}
	user, err := quote(login.User)
	if err != nil {
		return err
	}
	password, err := quote(login.Password)
	if err != nil {
		return err
	}
	var conn net.Conn
	var s *session
	err = b.logIn(ctx, reading, account, login, func(ctx context.Context) (_ *boundConn, _ io.Closer, err error) {
		if conn, s, err = b.openIMAP(ctx); err != nil {
			return nil, nil, err
		}
		return boundUnder(conn), conn, nil
	}, func() error {
		if _, err := s.command("LOGIN", user, password); err != nil {
			return loginError(account, login, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	defer func() { _, _ = s.command("LOGOUT") }()
	return fn(s)
}

// loginError says which account and step failed. The text goes to the server
// log and is not shown to the API caller. It never includes the password. A NO
// is mailbackend.ErrLoginRefused, unless its code says the server has a problem of
// its own. A BAD is not: the server did not check the login.
func loginError(account string, login Login, err error) error {
	var closed *closedError
	var status *statusError
	switch {
	case errors.As(err, &closed):
		return fmt.Errorf("imap: server closed the connection during LOGIN for account %q (check that this mailbox user may log in over IMAP)", account)
	case errors.As(err, &status) && status.no && !status.temporary():
		return fmt.Errorf("imap: LOGIN for account %q: %w: %s", account, mailbackend.ErrLoginRefused, login.safe("NO", status.text))
	case errors.As(err, &status) && status.no:
		return fmt.Errorf("imap: server cannot check the LOGIN for account %q now: %s", account, login.safe("NO", status.text))
	case errors.As(err, &status):
		return fmt.Errorf("imap: server rejected the LOGIN command for account %q: %s", account, login.safe("BAD", status.text))
	}
	return fmt.Errorf("imap: LOGIN for account %q: %w", account, err)
}

// authError is loginError for the AUTH command of SMTP. The codes of a refused login are
// 535, for a wrong user or password, 534, with which a server that knows the account does
// not let it in this way, for example because it wants an app password, and 525, for an
// account that is turned off. These answers stay the same until somebody changes the
// account. The others say nothing of the login: 530 and 538 ask for TLS, 504 is a login
// method the server does not have, and a code below 500, such as 454 and 421, is a problem
// that can pass.
func authError(account string, login Login, err error) error {
	var reply *textproto.Error
	var malformed textproto.ProtocolError
	switch {
	case connectionEnded(err):
		return fmt.Errorf("smtp: server closed the connection during AUTH for account %q: %w", account, err)
	case errors.As(err, &reply) && (reply.Code == 535 || reply.Code == 534 || reply.Code == 525):
		return fmt.Errorf("smtp: AUTH for account %q: %w: %s", account, mailbackend.ErrLoginRefused, login.safe(strconv.Itoa(reply.Code), fmt.Sprintf("%d %s", reply.Code, reply.Msg)))
	case errors.As(err, &reply):
		return fmt.Errorf("smtp: server did not check the AUTH for account %q: %s", account, login.safe(strconv.Itoa(reply.Code), fmt.Sprintf("%d %s", reply.Code, reply.Msg)))
	case errors.As(err, &malformed):
		return fmt.Errorf("smtp: AUTH for account %q: %s", account, login.safe("the reply has no code", malformed.Error()))
	}
	return fmt.Errorf("smtp: AUTH for account %q: %w", account, err)
}

// safe returns the server's reply, or only its code when the reply repeats a part of the
// password. A server may repeat it as it got it, which is in quotes or in base64, in another
// case, or cut off.
func (l Login) safe(code, reply string) string {
	if l.Password == "" {
		return strings.TrimSpace(reply)
	}
	// The two kinds of base64 differ in two characters.
	fold := func(text string) string {
		return strings.NewReplacer("-", "+", "_", "/").Replace(strings.ToLower(text))
	}
	folded := fold(reply)
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(l.Password)
	alone := base64.RawStdEncoding.EncodeToString([]byte(l.Password))
	sent := base64.RawStdEncoding.EncodeToString([]byte("\x00" + l.User + "\x00" + l.Password))
	for _, secret := range []string{l.Password, quoted, alone, sent} {
		secret = fold(secret)
		size := min(len(secret), 8)
		for at := range len(secret) - size + 1 {
			if strings.Contains(folded, secret[at:at+size]) {
				return code + " (the rest of the reply repeats a part of the login)"
			}
		}
	}
	return strings.TrimSpace(reply)
}

// fieldValue returns the value of the first field called name, or "".
func fieldValue(fields []mailbackend.HeaderField, name string) string {
	for _, field := range fields {
		if strings.EqualFold(field.Name, name) {
			return field.Value
		}
	}
	return ""
}

// headerFields returns every field in header, in header order, with folded
// lines joined. Reading stops at the blank line that ends the header, and at
// a line that is neither a field nor a continuation. Of a header longer than
// maxHeaderBytes only the whole lines before that are read. whole is false when
// reading stopped before the end of the header.
func headerFields(header string) (out []mailbackend.HeaderField, whole bool) {
	whole = len(header) <= maxHeaderBytes
	if !whole {
		header = header[:strings.LastIndexByte(header[:maxHeaderBytes], '\n')+1]
	}
	var value []string // the lines of the last field
	flush := func() {
		if len(out) > 0 {
			out[len(out)-1].Value = strings.TrimSpace(strings.Join(value, " "))
		}
	}
	for line := range strings.SplitSeq(header, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			break
		}
		if line[0] == ' ' || line[0] == '\t' {
			value = append(value, strings.TrimSpace(line))
			continue
		}
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			whole = false
			break
		}
		flush()
		out = append(out, mailbackend.HeaderField{Name: strings.TrimSpace(name)})
		value = append(value[:0], strings.TrimSpace(rest))
	}
	flush()
	return out, whole
}

func (b *Backend) login(account string) (Login, error) {
	login, ok := b.accounts[account]
	if !ok || login.User == "" {
		return Login{}, fmt.Errorf("imap: unknown account %s", account)
	}
	return login, nil
}

// maxLineBytes is the longest line of a message (RFC 5322 section 2.1.1),
// without its CRLF. foldAt is the length the same section recommends.
const (
	maxLineBytes = 998
	foldAt       = 78
)

var dropLineBreaks = strings.NewReplacer("\r", "", "\n", "")

// subjectWords returns subject as the words of a Subject field. The receiver
// reads back the same text, also when it is not ASCII, is too long for one line,
// or looks like an encoded word (RFC 2047) itself.
func subjectWords(subject string) []string {
	subject = dropLineBreaks.Replace(subject)
	if encoded := mime.QEncoding.Encode("utf-8", subject); encoded != subject {
		return strings.Split(encoded, " ")
	}
	looksEncoded := strings.Contains(subject, "=?") && strings.Contains(subject, "?=")
	if len("Subject: ")+len(subject) <= maxLineBytes && !looksEncoded {
		return []string{subject}
	}
	// Package mime does not encode ASCII. 45 bytes make a word of 72, and an
	// encoded word is at most 75.
	var words []string
	for part := range slices.Chunk([]byte(subject), 45) {
		words = append(words, "=?utf-8?b?"+base64.StdEncoding.EncodeToString(part)+"?=")
	}
	return words
}

// bracketed returns each id in angle brackets, which an id may already have. A
// value that is not one id is left out.
func bracketed(ids []string) []string {
	var out []string
	for _, id := range ids {
		if strings.HasPrefix(id, "<") && strings.HasSuffix(id, ">") {
			id = id[1 : len(id)-1]
		}
		if isMessageID(id) {
			out = append(out, "<"+id+">")
		}
	}
	return capIDs(out)
}

// maxAddressBytes is the longest address that fits on a header line of its own, with a
// space before it or the name of the field, and a comma after it.
const maxAddressBytes = maxLineBytes - len("Cc: ,")

// oneAddress reports whether to is one address that can stand in a RCPT command and in
// the To or Cc field as it is. The mail server decides if it exists.
func oneAddress(to string) bool {
	if to == "" || len(to) > maxAddressBytes || strings.ContainsAny(to, "\r\n") {
		return false
	}
	if !strings.ContainsAny(to, " \t<>,;") {
		return true
	}
	parsed, err := mail.ParseAddress(to)
	return err == nil && parsed.Name == "" && !strings.ContainsAny(to, "<>")
}

// textPart returns the header fields and the content of the text of a message. The
// encoding keeps lines short, and letters outside ASCII whole.
func textPart(text string) string {
	var out strings.Builder
	out.WriteString("Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	// A write to a strings.Builder does not fail.
	encoder := quotedprintable.NewWriter(&out)
	_, _ = io.WriteString(encoder, text)
	_ = encoder.Close()
	out.WriteString("\r\n")
	return out.String()
}

// fileType returns the type an attachment is sent with. A type with a parameter that is
// not valid is sent without parameters, and a value that is not a content type is sent as
// application/octet-stream.
func fileType(value string) string {
	plain, _, _ := strings.Cut(value, ";")
	for _, one := range []string{value, plain} {
		kind, params, err := mime.ParseMediaType(one)
		if err != nil || !strings.Contains(kind, "/") {
			continue
		}
		if out := mime.FormatMediaType(kind, params); out != "" {
			return out
		}
	}
	return "application/octet-stream"
}

// listWords returns the addresses as the words of an address field, each but the last with
// a comma after it.
func listWords(addresses []string) []string {
	words := make([]string, len(addresses))
	for i, address := range addresses {
		words[i] = dropLineBreaks.Replace(address)
		if i < len(addresses)-1 {
			words[i] += ","
		}
	}
	return words
}

// messageBytes returns the message as it is sent. It has no Bcc field, because every
// recipient gets these bytes.
func messageBytes(msg mailbackend.Outbound, from string) []byte {
	var body strings.Builder
	writeHeader := func(name, value string) {
		body.WriteString(name)
		body.WriteString(": ")
		body.WriteString(dropLineBreaks.Replace(value))
		body.WriteString("\r\n")
	}
	// The words must not hold a line break.
	writeFolded := func(name string, words []string) {
		if len(words) == 0 {
			return
		}
		body.WriteString(name + ":")
		line := len(name) + 1
		for i, word := range words {
			if i > 0 && line+1+len(word) > foldAt {
				body.WriteString("\r\n")
				line = 0
			}
			body.WriteString(" " + word)
			line += 1 + len(word)
		}
		body.WriteString("\r\n")
	}
	writeHeader("From", from)
	writeHeader("To", msg.To)
	writeFolded("Cc", listWords(msg.Cc))
	writeFolded("Subject", subjectWords(msg.Subject))
	writeHeader("Date", time.Now().UTC().Format(time.RFC1123Z))
	writeHeader("Message-ID", fmt.Sprintf("<inbai.%d@localhost>", time.Now().UnixNano()))
	writeFolded("In-Reply-To", bracketed(msg.InReplyTo))
	writeFolded("References", bracketed(msg.References))
	writeHeader("MIME-Version", "1.0")
	if len(msg.Attachments) == 0 {
		body.WriteString(textPart(msg.Body))
		return []byte(body.String())
	}
	// A new separator for each message, so no text can hold it.
	boundary := "inbai-" + rand.Text()
	writeHeader("Content-Type", `multipart/mixed; boundary="`+boundary+`"`)
	body.WriteString("\r\n")
	body.WriteString("--" + boundary + "\r\n")
	body.WriteString(textPart(msg.Body))
	for _, file := range msg.Attachments {
		body.WriteString("--" + boundary + "\r\n")
		body.WriteString("Content-Type: " + fileType(file.Type) + "\r\n")
		body.WriteString("Content-Transfer-Encoding: base64\r\n")
		name := map[string]string{"filename": dropLineBreaks.Replace(file.Name)}
		body.WriteString("Content-Disposition: " + mime.FormatMediaType("attachment", name) + "\r\n\r\n")
		encoded := base64.StdEncoding.EncodeToString(file.Data)
		for len(encoded) > 76 {
			body.WriteString(encoded[:76])
			body.WriteString("\r\n")
			encoded = encoded[76:]
		}
		body.WriteString(encoded)
		body.WriteString("\r\n")
	}
	body.WriteString("--" + boundary + "--\r\n")
	return []byte(body.String())
}
