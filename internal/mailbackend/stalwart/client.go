// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/mailbackend"
)

const jmapPath = "/jmap/"

var jmapUsing = []string{
	"urn:ietf:params:jmap:core",
	"urn:ietf:params:jmap:mail",
	"urn:ietf:params:jmap:submission",
	"urn:stalwart:jmap",
}

// Client calls Stalwart's JMAP endpoint. It does not import Stalwart source.
// Use it through a pointer: it holds the caches every request shares.
type Client struct {
	BaseURL  string
	User     string
	Password string
	HTTP     *http.Client
	APIKey   string

	previews previewCache
	// longSubjects has the blobId of each message known to have a subject over
	// maxListSubject. See pageEntries.
	longSubjects recent[messageKey, string]
}

// notTakenError wraps an error of a request the mail server did not act on: no
// connection was made, or the answer refuses the whole request. The text is
// that of the error.
type notTakenError struct{ error }

func (e notTakenError) Unwrap() error { return e.error }

type jmapCall struct {
	Name string
	Args any
	ID   string
}

func (c jmapCall) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{c.Name, c.Args, c.ID})
}

type jmapResponse struct {
	MethodResponses []jmapMethodResponse `json:"methodResponses"`
}

type jmapMethodResponse struct {
	Name string
	Raw  json.RawMessage
	ID   string
}

func (m *jmapMethodResponse) UnmarshalJSON(data []byte) error {
	var parts []json.RawMessage
	if err := json.Unmarshal(data, &parts); err != nil {
		return err
	}
	if len(parts) < 3 {
		return fmt.Errorf("stalwart returned a short method response")
	}
	if err := json.Unmarshal(parts[0], &m.Name); err != nil {
		return err
	}
	m.Raw = append(json.RawMessage(nil), parts[1]...)
	return json.Unmarshal(parts[2], &m.ID)
}

// maxJMAPResponse bounds one JMAP response. One body part is capped at
// maxBodyValueBytes, which JSON escaping can expand about six-fold, so 16 MiB
// holds a message with one or two full parts. A bigger response is
// errResponseTooLarge, not a cut-off document.
const maxJMAPResponse = 16 << 20

// errResponseTooLarge is a JMAP response over maxJMAPResponse, or one with
// values nested deeper than encoding/json reads. A message with thousands of
// multiparts in each other gives such a bodyStructure.
var errResponseTooLarge = errors.New("response too large")

// methodError is a JMAP method-level error, such as cannotCalculateChanges.
type methodError struct {
	CallID      string `json:"-"`
	Type        string `json:"type"`
	Description string `json:"description"`
}

func (e *methodError) Error() string {
	if e.Description != "" {
		return fmt.Sprintf("stalwart %s: %s: %s", e.CallID, e.Type, e.Description)
	}
	return fmt.Sprintf("stalwart %s: %s", e.CallID, e.Type)
}

func (c *Client) invoke(ctx context.Context, id, name string, args any) (json.RawMessage, error) {
	found, err := c.invokeMany(ctx, []jmapCall{{Name: name, Args: args, ID: id}})
	if err != nil {
		return nil, err
	}
	raw, ok := found[id]
	if !ok {
		return nil, fmt.Errorf("stalwart %s: missing response %s", name, id)
	}
	return raw, nil
}

func (c *Client) invokeMany(ctx context.Context, calls []jmapCall) (map[string]json.RawMessage, error) {
	payload, err := json.Marshal(map[string]any{
		"using":       jmapUsing,
		"methodCalls": calls,
	})
	if err != nil {
		return nil, err
	}
	label := "jmap"
	if len(calls) > 0 {
		label = calls[0].Name
	}
	status, body, err := c.post(ctx, label, strings.TrimRight(c.BaseURL, "/")+jmapPath, "application/json", payload, maxJMAPResponse+1)
	if err != nil {
		return nil, err
	}
	if len(body) > maxJMAPResponse {
		return nil, fmt.Errorf("stalwart %s: %w (more than %d MiB)", label, errResponseTooLarge, maxJMAPResponse>>20)
	}
	if status != http.StatusOK {
		err := fmt.Errorf("stalwart %s returned HTTP %d", label, status)
		if status >= 400 && status < 500 {
			return nil, notTakenError{err}
		}
		return nil, err
	}
	var parsed jmapResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		if strings.Contains(err.Error(), "max depth") {
			return nil, fmt.Errorf("stalwart %s: %w (nested too deep)", label, errResponseTooLarge)
		}
		return nil, fmt.Errorf("stalwart %s returned %w", label, err)
	}
	out := make(map[string]json.RawMessage, len(parsed.MethodResponses))
	for _, method := range parsed.MethodResponses {
		if method.Name == "error" {
			problem := &methodError{CallID: method.ID}
			_ = json.Unmarshal(method.Raw, problem)
			return nil, problem
		}
		out[method.ID] = method.Raw
	}
	return out, nil
}

// Stalwart lets one account have only a few requests and uploads in flight,
// and a set number a minute. It refuses one over the limit before it reads
// the body, so the same request can be sent again. inbaid signs in as one
// account for every call, so calls at the same moment share that limit.
// busyTries is the most sends of one request. The waits between them start
// at busyFirstWait and double, with jitter, so together they stay under
// 0.6 seconds: short against a client's timeout, and long enough for the
// calls ahead of it to finish.
const (
	busyTries     = 4
	busyFirstWait = 50 * time.Millisecond
)

// busyWait is the first wait between tries. Tests make it shorter.
var busyWait = busyFirstWait

// jmapLimitType is the JMAP problem type of a request over a server limit.
const jmapLimitType = "urn:ietf:params:jmap:error:limit"

// busyLimits are the limit names of a refusal that a later try can pass.
// Stalwart's source names the upload limit both ways.
var busyLimits = map[string]bool{
	"maxConcurrentRequests": true,
	"maxConcurrentUploads":  true,
	"maxConcurrentUpload":   true,
}

// post sends payload to endpoint and returns the status and at most limit
// bytes of the answer. A busy answer is sent again in full, up to busyTries
// times. Then post returns mailbackend.ErrBusy with the server's reason.
func (c *Client) post(ctx context.Context, label, endpoint, contentType string, payload []byte, limit int64) (int, []byte, error) {
	return c.send(ctx, http.MethodPost, label, endpoint, contentType, payload, limit)
}

// get is post for a request without a body.
func (c *Client) get(ctx context.Context, label, endpoint string, limit int64) (int, []byte, error) {
	return c.send(ctx, http.MethodGet, label, endpoint, "", nil, limit)
}

func (c *Client) send(ctx context.Context, method, label, endpoint, contentType string, payload []byte, limit int64) (int, []byte, error) {
	wait := busyWait
	for try := 1; ; try++ {
		status, body, err := c.sendOnce(ctx, method, endpoint, contentType, payload, limit)
		if err != nil {
			return 0, nil, err
		}
		reason, busy := busyReason(status, body)
		if !busy {
			return status, body, nil
		}
		if try == busyTries {
			return 0, nil, fmt.Errorf("%w: stalwart %s: %s", mailbackend.ErrBusy, label, reason)
		}
		// Jitter spreads out calls that were refused at the same moment.
		pause := wait/2 + rand.N(wait)
		timer := time.NewTimer(pause)
		select {
		case <-ctx.Done():
			timer.Stop()
			return 0, nil, ctx.Err()
		case <-timer.C:
		}
		wait *= 2
	}
}

func (c *Client) sendOnce(ctx context.Context, method, endpoint, contentType string, payload []byte, limit int64) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, nil, notTakenError{err}
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	switch {
	case c.APIKey != "":
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	default:
		req.SetBasicAuth(c.User, c.Password)
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		if !connected.Load() {
			return 0, nil, notTakenError{err}
		}
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, answer, nil
}

// busyReason reports whether an answer is a refusal over a limit of requests
// at the same moment or a minute, and returns the server's reason for the log.
func busyReason(status int, body []byte) (string, bool) {
	var problem struct {
		Type   string `json:"type"`
		Limit  string `json:"limit"`
		Detail string `json:"detail"`
	}
	_ = json.Unmarshal(body, &problem)
	switch {
	case status == http.StatusTooManyRequests:
		if problem.Detail != "" {
			return "HTTP 429: " + problem.Detail, true
		}
		return "HTTP 429", true
	case status == http.StatusBadRequest && problem.Type == jmapLimitType && busyLimits[problem.Limit]:
		return problem.Limit + ": " + problem.Detail, true
	}
	return "", false
}
