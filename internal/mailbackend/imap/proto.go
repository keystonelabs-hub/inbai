// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package imap

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
	"github.com/keystonelabs-hub/inbai/internal/mailbackend/visible"
)

type item struct {
	text     string
	literals [][]byte
}

// maxLiteral is the largest literal the client will read from a server. The
// API accepts a 16 MiB JSON body and the Stalwart backend reads up to 25 MiB,
// so 64 MiB is above any message the rest of the system handles and still
// stops a server from making the client allocate gigabytes.
const maxLiteral = 64 << 20

const (
	// maxLine is the longest line of a server's answer, without its literal. The
	// longest one is the answer to a search. This holds the UIDs of more than a
	// million messages.
	maxLine = 16 << 20
	// maxAnswer is the most a server may send in answer to one command. The largest
	// literal fits in it, with other lines.
	maxAnswer = maxLiteral + maxLine
	// itemCost counts against maxAnswer for each line, for the memory it takes
	// next to its text.
	itemCost = 100
)

type session struct {
	r      *bufio.Reader
	w      io.Writer
	seq    int
	left   int // of maxAnswer
	broken error
}

// closedError is a connection the server ended while the client waited for the
// reply to step.
type closedError struct {
	step  string
	cause error
}

func (e *closedError) Error() string {
	return "imap: server closed the connection during " + e.step
}

func (e *closedError) Unwrap() error { return e.cause }

// statusError is a tagged NO or BAD reply. text is the server's own line, and no
// is false for BAD.
type statusError struct {
	text string
	no   bool
}

func (e *statusError) Error() string { return "imap: " + e.text }

// temporary reports whether the reply has an RFC 5530 code for a problem that can
// pass without a change to the account. The code follows the tag and the status.
// LIMIT is not one of them: some servers send it for too many logins, and then
// inbaid must wait longer, not try again soon.
func (e *statusError) temporary() bool {
	fields := strings.Fields(e.text)
	if len(fields) < 3 {
		return false
	}
	switch strings.ToUpper(fields[2]) {
	case "[UNAVAILABLE]", "[INUSE]", "[SERVERBUG]":
		return true
	}
	return false
}

// stepName names a command for an error message, for example "SELECT" or
// "UID FETCH".
func stepName(parts []string) string {
	if len(parts) > 1 && strings.EqualFold(parts[0], "UID") {
		return "UID " + parts[1]
	}
	return parts[0]
}

// silentDuring adds the command's name to a silentError.
func silentDuring(parts []string, err error) error {
	var silent *silentError
	if errors.As(err, &silent) {
		return fmt.Errorf("%w during %s", err, stepName(parts))
	}
	return err
}

func connectionEnded(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, net.ErrClosed)
}

func (s *session) greet() error {
	s.left = maxAnswer
	item, err := s.readItem()
	if err != nil {
		return err
	}
	if !strings.HasPrefix(item.text, "* ") {
		return fmt.Errorf("imap: unexpected greeting")
	}
	return nil
}

func (s *session) command(parts ...string) ([]item, error) {
	if s.broken != nil {
		return nil, s.broken
	}
	s.seq++
	s.left = maxAnswer
	tag := fmt.Sprintf("a%03d", s.seq)
	if _, err := fmt.Fprintf(s.w, "%s %s\r\n", tag, strings.Join(parts, " ")); err != nil {
		return nil, silentDuring(parts, err)
	}
	var untagged []item
	for {
		got, err := s.readItem()
		if err != nil {
			if connectionEnded(err) {
				err = &closedError{step: stepName(parts), cause: err}
			}
			err = silentDuring(parts, err)
			s.broken = err
			return nil, err
		}
		if strings.HasPrefix(got.text, tag+" ") {
			status, _, _ := strings.Cut(strings.TrimPrefix(got.text, tag+" "), " ")
			if !strings.EqualFold(status, "OK") {
				return nil, &statusError{text: got.text, no: strings.EqualFold(status, "NO")}
			}
			return untagged, nil
		}
		untagged = append(untagged, got)
	}
}

// spend counts n bytes of the answer. An error ends the connection.
func (s *session) spend(n int) error {
	if s.left -= n; s.left < 0 {
		return fmt.Errorf("imap: server sent more than the %d byte limit in one answer", maxAnswer)
	}
	return nil
}

func (s *session) readLine() (string, error) {
	var line []byte
	for {
		part, err := s.r.ReadSlice('\n')
		if len(line)+len(part) > maxLine {
			return "", fmt.Errorf("imap: server sent a line of more than the %d byte limit", maxLine)
		}
		if err := s.spend(len(part)); err != nil {
			return "", err
		}
		line = append(line, part...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return string(line), err
		}
	}
}

func (s *session) readItem() (item, error) {
	if err := s.spend(itemCost); err != nil {
		return item{}, err
	}
	line, err := s.readLine()
	if err != nil {
		return item{}, err
	}
	line = strings.TrimRight(line, "\r\n")
	n, ok := literalSize(line)
	if !ok {
		return item{text: line}, nil
	}
	if n > maxLiteral {
		return item{}, fmt.Errorf("imap: server sent a %d byte literal, more than the %d byte limit", n, maxLiteral)
	}
	if err := s.spend(n); err != nil {
		return item{}, err
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(s.r, buf); err != nil {
		return item{}, err
	}
	rest, err := s.readLine()
	if err != nil {
		return item{}, err
	}
	text := line[:strings.LastIndex(line, "{")] + strings.TrimRight(rest, "\r\n")
	return item{text: text, literals: [][]byte{buf}}, nil
}

func literalSize(line string) (int, bool) {
	start := strings.LastIndex(line, "{")
	if start < 0 || !strings.HasSuffix(line, "}") {
		return 0, false
	}
	n, err := strconv.Atoi(line[start+1 : len(line)-1])
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// quote returns value as an IMAP quoted string. A quoted string cannot hold
// CR, LF, or NUL, so quote refuses them. Writing one would end the command and
// start another on the same logged-in connection.
func quote(value string) (string, error) {
	if err := noLineBreaks("imap argument", value); err != nil {
		return "", err
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`, nil
}

// noLineBreaks refuses a value with CR, LF, or NUL.
func noLineBreaks(what, value string) error {
	if strings.ContainsAny(value, "\r\n\x00") {
		return fmt.Errorf("%w: %s holds a line break or NUL", mailbackend.ErrInvalid, what)
	}
	return nil
}

// isAnswer reports whether line is an untagged one with name as field number at,
// such as "* 1 FETCH".
func isAnswer(line string, at int, name string) bool {
	i := 0
	for field := range strings.FieldsSeq(line) {
		if i == at {
			return strings.EqualFold(field, name)
		}
		if i == 0 && field != "*" {
			return false
		}
		i++
	}
	return false
}

func searchUIDs(items []item) []int {
	for _, item := range items {
		if !isAnswer(item.text, 1, "SEARCH") {
			continue
		}
		var uids []int
		for field := range strings.FieldsSeq(item.text) {
			// The first two fields are no numbers.
			if uid, err := strconv.Atoi(field); err == nil && uid > 0 {
				uids = append(uids, uid)
			}
		}
		return uids
	}
	return nil
}

func statusOf(items []item) (int, int, error) {
	for _, item := range items {
		if !isAnswer(item.text, 1, "STATUS") {
			continue
		}
		validity := numberAfter(item.text, "UIDVALIDITY")
		next := numberAfter(item.text, "UIDNEXT")
		if validity == 0 || next == 0 {
			return 0, 0, fmt.Errorf("imap: status response is missing uidvalidity")
		}
		return validity, next, nil
	}
	return 0, 0, fmt.Errorf("imap: status response is missing")
}

// formatID returns the id of a message, "<uidvalidity>.<uid>". A UID names one message only
// together with the UIDVALIDITY of its mailbox (RFC 3501 section 2.3.1.1).
func formatID(validity uint32, uid int) string { return fmt.Sprintf("%d.%d", validity, uid) }

// parseID reads what formatID wrote. No message has an id in another form, so that is
// mailbackend.ErrNotFound.
func parseID(id string) (validity uint32, uid int, err error) {
	first, second, _ := strings.Cut(id, ".")
	v, _ := strconv.ParseUint(first, 10, 32)
	u, _ := strconv.ParseUint(second, 10, 32)
	if v == 0 || u == 0 || formatID(uint32(v), int(u)) != id {
		return 0, 0, fmt.Errorf("%w: %s", mailbackend.ErrNotFound, id)
	}
	return uint32(v), int(u), nil
}

// open opens the inbox with SELECT or EXAMINE and returns its UIDVALIDITY. A server that names
// none has no lasting message ids, so that is an error.
func (s *session) open(verb string) (uint32, error) {
	items, err := s.command(verb, "INBOX")
	if err != nil {
		return 0, err
	}
	validity := validityOf(items)
	if validity == 0 {
		return 0, fmt.Errorf("imap: the mail server names no UIDVALIDITY in its answer to %s, so messages have no lasting ids", verb)
	}
	return validity, nil
}

// openFor opens the inbox for the message with the id, which has this UIDVALIDITY. When the
// mailbox was recreated since, that is mailbackend.ErrNotFound.
func (s *session) openFor(id string, validity uint32) error {
	now, err := s.open("SELECT")
	if err == nil && now != validity {
		return fmt.Errorf("%w: %s: %w", mailbackend.ErrNotFound, id, errRecreated)
	}
	return err
}

// validityOf returns the UIDVALIDITY in the answer to SELECT, "* OK [UIDVALIDITY n] ...",
// or 0 when the answer has none.
func validityOf(items []item) uint32 {
	for _, item := range items {
		fields := strings.Fields(item.text)
		if !isAnswer(item.text, 1, "OK") || len(fields) < 4 || !strings.EqualFold(fields[2], "[UIDVALIDITY") {
			continue
		}
		number, _, closed := strings.Cut(fields[3], "]")
		if n, err := strconv.ParseUint(number, 10, 32); closed && err == nil {
			return uint32(n)
		}
	}
	return 0
}

// numberAfter returns the number after key, or 0 when there is no whole number
// above 0.
func numberAfter(text, key string) int {
	fields := strings.Fields(strings.NewReplacer("(", " ", ")", " ").Replace(text))
	for i, field := range fields {
		if strings.EqualFold(field, key) && i+1 < len(fields) {
			n, err := strconv.Atoi(fields[i+1])
			if err != nil || n < 0 {
				return 0
			}
			return n
		}
	}
	return 0
}

func fetched(items []item) map[int]item {
	out := map[int]item{}
	for _, item := range items {
		if !isAnswer(item.text, 2, "FETCH") {
			continue
		}
		uid := numberAfter(item.text, "UID")
		if uid > 0 {
			out[uid] = item
		}
	}
	return out
}

// subjectOf returns the first Subject field on one line, with its encoded words
// (RFC 2047) decoded and without the characters that draw nothing. removed is
// true when one of those was left out, or when there may be another Subject field
// that a mail app shows. A field that does not decode is kept as it is. A subject
// is at most maxSubject characters, and removed is true when it was longer.
//
// full is true for a whole header. Otherwise header is the answer of a server that
// was asked for Subject only, and any other line in it is in doubt.
func subjectOf(header []byte, full bool) (subject string, removed bool) {
	cut := len(header) > maxHeaderBytes
	if cut {
		header = header[:maxHeaderBytes]
	}
	var fields [][]string // the lines of each Subject field
	// Some mail apps read an indented first line as a field.
	other := cut || bytes.HasPrefix(header, []byte(" ")) || bytes.HasPrefix(header, []byte("\t"))
	in := false
	// Some servers keep the line that starts a message in an mbox file.
	mbox := bytes.HasPrefix(header, []byte("From "))
	for line := range strings.SplitSeq(string(header), "\n") {
		// Some mail apps read a bare CR as a line break.
		bareCR := strings.Contains(strings.TrimSuffix(line, "\r"), "\r")
		line = strings.TrimRight(line, "\r")
		if line == "" {
			other = other || bareCR
			break
		}
		if line[0] == ' ' || line[0] == '\t' {
			if in {
				fields[len(fields)-1] = append(fields[len(fields)-1], strings.TrimSpace(line))
			}
		} else {
			name, value, ok := strings.Cut(line, ":")
			if in = ok && strings.EqualFold(strings.TrimRight(name, " \t"), "subject"); in {
				fields = append(fields, []string{strings.TrimSpace(value)})
			} else {
				other = other || !full || (!ok && !mbox) || mailbackend.LikeField(name, "subject")
			}
		}
		if bareCR {
			_, after, _ := strings.Cut(line, "\r")
			other = other || in || slices.ContainsFunc(strings.Split(after, "\r"), func(part string) bool {
				// The colon can be on the next line.
				name, _, _ := strings.Cut(part, ":")
				return part != "" && part[0] != ' ' && part[0] != '\t' && mailbackend.LikeField(name, "subject")
			})
		}
		mbox = false
	}
	for i, field := range fields {
		value := strings.TrimSpace(strings.Join(field, " "))
		if i == 0 {
			subject = value
		} else if value != subject {
			other = true
		}
	}
	// Mail apps read iso-8859-1 as windows-1252, which has quotes and dashes in
	// place of control characters. WordDecoder does not.
	subject = latin1Word.ReplaceAllString(subject, "=?windows-1252?")
	words := mime.WordDecoder{CharsetReader: charsetReader}
	if decoded, err := words.DecodeHeader(subject); err == nil {
		subject = decoded
	}
	subject, removed = visible.Clean(subject)
	subject = strings.TrimSpace(lineBreaks.Replace(subject))
	left := maxSubject
	for i := range subject {
		if left == 0 {
			return strings.TrimSpace(subject[:i]), true
		}
		left--
	}
	return subject, removed || other
}

// maxSubject is how many characters of a subject are kept. A reply repeats them.
const maxSubject = 1000

// headerOf returns the header of a message, up to the empty line that ends it. It stops
// one byte past maxHeaderBytes, so subjectOf sees that the header is longer.
func headerOf(raw []byte) []byte {
	raw = raw[:min(len(raw), maxHeaderBytes+1)]
	for at := 0; at < len(raw); {
		next := bytes.IndexByte(raw[at:], '\n')
		if next < 0 {
			break
		}
		if len(bytes.TrimRight(raw[at:at+next], "\r")) == 0 {
			return raw[:at+next+1]
		}
		at += next + 1
	}
	return raw
}

// oneFrom reports whether a header has exactly one From field. A line that only some mail
// apps read as a From field counts too. A header that was cut never has one for sure.
func oneFrom(header []byte) bool {
	if len(header) > maxHeaderBytes {
		return false
	}
	count := 0
	for i, line := range bytes.Split(header, []byte("\n")) {
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) == 0 {
			break
		}
		// Some mail apps read a bare CR as a line break, and an indented first line as a field.
		for j, part := range bytes.Split(line, []byte("\r")) {
			if len(part) > 0 && (part[0] == ' ' || part[0] == '\t') && i+j > 0 {
				continue
			}
			// The colon can be on the next line.
			name, _, _ := bytes.Cut(part, []byte(":"))
			if mailbackend.LikeField(string(name), "from") {
				count++
			}
		}
	}
	return count == 1
}

var latin1Word = regexp.MustCompile(`(?i)=\?iso-8859-1(\*[^?]*)?\?`)

var lineBreaks = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\u2028", " ", "\u2029", " ")

const (
	// maxIDBytes keeps a field name and one id within a line of maxLineBytes.
	maxIDBytes = 900
	// maxIDs is how many ids of a long thread are kept.
	maxIDs = 50
)

// messageIDs returns the ids in the first field called name that has any,
// without their angle brackets. Comments and malformed ids are skipped.
func messageIDs(fields []mailbackend.HeaderField, name string) []string {
	for _, field := range fields {
		if !strings.EqualFold(field.Name, name) {
			continue
		}
		var ids []string
		depth := 0 // of nested comments
		for i := 0; i < len(field.Value); i++ {
			switch c := field.Value[i]; {
			case c == '(':
				depth++
			case depth > 0 && c == '\\':
				i++
			case depth > 0 && c == ')':
				depth--
			case depth == 0 && c == '<':
				id, _, closed := strings.Cut(field.Value[i+1:], ">")
				if closed && isMessageID(id) {
					ids = append(ids, id)
				}
				i += len(id) + 1
			}
		}
		if len(ids) > 0 {
			return capIDs(ids)
		}
	}
	return nil
}

// isMessageID reports whether id, without its angle brackets, is safe to write
// between them: printable ASCII with no space and no angle bracket.
func isMessageID(id string) bool {
	for i := range len(id) {
		if c := id[i]; c <= ' ' || c > '~' || c == '<' || c == '>' {
			return false
		}
	}
	return id != "" && len(id) <= maxIDBytes
}

// capIDs keeps the first id, which names the thread, and the last ones, which
// are the closest to the message.
func capIDs(ids []string) []string {
	if len(ids) <= maxIDs {
		return ids
	}
	return append(ids[:1:1], ids[len(ids)-maxIDs+1:]...)
}

// afterFold returns what follows the first key in text, in any letter case, or "".
// Changing the case of text first could move the place it is at.
func afterFold(text, key string) string {
	for i := range len(text) - len(key) + 1 {
		if strings.EqualFold(text[i:i+len(key)], key) {
			return text[i+len(key):]
		}
	}
	return ""
}

// internalDate reads the quoted date-time after INTERNALDATE. The RFC 3501
// date-time allows a space-padded day, so the value is trimmed before parsing.
func internalDate(text string) time.Time {
	rest := strings.TrimLeft(afterFold(text, "INTERNALDATE"), " ")
	if !strings.HasPrefix(rest, `"`) {
		return time.Time{}
	}
	raw, _, ok := strings.Cut(rest[1:], `"`)
	if !ok {
		return time.Time{}
	}
	parsed, err := time.Parse("2-Jan-2006 15:04:05 -0700", strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}
	}
	return parsed.UTC()
}

// flagsOf returns the flags in the FLAGS (...) list of a FETCH response.
func flagsOf(text string) []string {
	list, _, ok := strings.Cut(afterFold(text, "FLAGS ("), ")")
	if !ok {
		return nil
	}
	return strings.Fields(list)
}

// isJunk reports whether the flags mark a message as spam. $Junk is the
// standard keyword (RFC 5788). \Junk and Junk are what some servers use.
func isJunk(flags []string) bool {
	for _, flag := range flags {
		switch strings.ToLower(flag) {
		case `$junk`, `\junk`, `junk`:
			return true
		}
	}
	return false
}

func formatState(validity, next int) string {
	return strconv.Itoa(validity) + ":" + strconv.Itoa(next)
}

func parseState(state string) (int, int, error) {
	validity, next, ok := strings.Cut(state, ":")
	if !ok {
		return 0, 0, fmt.Errorf("imap: cursor %q is not uidvalidity:uidnext", state)
	}
	left, err := strconv.Atoi(validity)
	if err != nil {
		return 0, 0, fmt.Errorf("imap: cursor %q is not uidvalidity:uidnext", state)
	}
	right, err := strconv.Atoi(next)
	if err != nil {
		return 0, 0, fmt.Errorf("imap: cursor %q is not uidvalidity:uidnext", state)
	}
	return left, right, nil
}
