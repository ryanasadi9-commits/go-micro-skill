// Package mailapi calls the mail provider's HTTP API. The provider renders the
// templates, so no finished message passes through here.
package mailapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/errs"
)

const SendPath = "/v1/messages"

const maxResponseBytes = 64 << 10

// ErrRejected means the provider refused the message itself, so a retry gets
// the same answer.
var ErrRejected = errors.New("mailapi: the provider rejected the message")

type Message struct {
	To       string            `json:"to"`
	Template string            `json:"template"`
	Params   map[string]string `json:"params,omitempty"`
}

type Client struct {
	endpoint string
	apiKey   config.Secret
	http     *http.Client
}

// New relies on httpClient for every timeout: NewHTTPClient builds one with a
// limit on each phase of a request.
func New(baseURL string, apiKey config.Secret, httpClient *http.Client) *Client {
	return &Client{endpoint: baseURL + SendPath, apiKey: apiKey, http: httpClient}
}

// Send returns the provider's ID of the message. The same idempotencyKey
// returns the same ID instead of sending a second message.
func (c *Client) Send(ctx context.Context, m Message, idempotencyKey string) (string, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("encode message: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build mail request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey.Reveal())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idempotencyKey)
	res, err := c.http.Do(req)
	if err != nil { // the outcome is unknown: the retry resends with the same key
		return "", fmt.Errorf("%w: mail request: %w", errs.ErrUnavailable, err)
	}
	defer func() { _ = res.Body.Close() }() // nothing to do if closing fails
	if err := statusError(res); err != nil {
		return "", err
	}
	return messageID(res.Body)
}

// statusError reads the status codes of an idempotent API, as the IETF
// Idempotency-Key draft defines them: 409 while the first request with the key
// runs, 422 when the key was used for a different message.
func statusError(res *http.Response) error {
	switch code := res.StatusCode; {
	case code == http.StatusTooManyRequests || code == http.StatusServiceUnavailable:
		return &busyError{status: code, after: retryAfter(res.Header.Get("Retry-After"))}
	case code == http.StatusConflict || code >= 500:
		return fmt.Errorf("%w: mail provider answered %d", errs.ErrUnavailable, code)
	case code == http.StatusBadRequest || code == http.StatusUnprocessableEntity ||
		code == http.StatusNotFound || code == http.StatusRequestEntityTooLarge:
		// The provider's explanation may quote the message, so it is not kept.
		return fmt.Errorf("%w: it answered %d", ErrRejected, code)
	case code < 200 || code > 299: // 401 and 403 too: the configuration is wrong
		return fmt.Errorf("mail provider answered %d", code)
	}
	return nil
}

// messageID fails as unavailable when the answer has no ID, so the retry gets
// the same answer again, not a second message.
func messageID(body io.Reader) (string, error) {
	var accepted struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(body, maxResponseBytes)).Decode(&accepted); err != nil {
		return "", fmt.Errorf("%w: decode mail response: %w", errs.ErrUnavailable, err)
	}
	if accepted.ID == "" {
		return "", fmt.Errorf("%w: mail response has no message ID", errs.ErrUnavailable)
	}
	return accepted.ID, nil
}

// busyError offers its delay through a RetryAfter method, which a caller reads
// without depending on this package.
type busyError struct {
	status int
	after  time.Duration
}

func (e *busyError) Error() string             { return "mail provider answered " + strconv.Itoa(e.status) }
func (e *busyError) Unwrap() error             { return errs.ErrUnavailable }
func (e *busyError) RetryAfter() time.Duration { return e.after }

func retryAfter(v string) time.Duration {
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		return time.Duration(min(s, 3600)) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}

// NewHTTPClient bounds a request by timeout and each of its phases, keeps
// conns connections open and refuses redirects: the provider never redirects,
// and following one would drop the API key.
func NewHTTPClient(timeout time.Duration, conns int) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout: 3 * time.Second,
			IdleConnTimeout:     90 * time.Second,
			MaxIdleConnsPerHost: conns,
			ForceAttemptHTTP2:   true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
