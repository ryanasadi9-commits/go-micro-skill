// Package mailclient leaves rendering to the provider: this service never sees
// the finished message.
package mailclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/internal/domain"
	"github.com/yourorg/notifications/internal/port/outbound/client"
)

const maxResponseBytes = 64 << 10

const SendPath = "/v1/messages"

type Client struct {
	provider string
	endpoint string
	apiKey   config.Secret
	http     *http.Client
}

var _ client.MailClient = (*Client)(nil)

// New relies on httpClient for every timeout: the application builds it with a
// limit on each phase of a request.
func New(provider, baseURL string, apiKey config.Secret, httpClient *http.Client) *Client {
	return &Client{provider: provider, endpoint: baseURL + SendPath, apiKey: apiKey, http: httpClient}
}

// Provider ignores n: one provider sends every notification.
func (c *Client) Provider(domain.Notification) string { return c.provider }

type message struct {
	To       string            `json:"to"`
	Template string            `json:"template"`
	Params   map[string]string `json:"params,omitempty"`
}

func (c *Client) Send(ctx context.Context, n domain.Notification) (string, error) {
	body, err := json.Marshal(message{To: n.To, Template: n.Template, Params: n.Params})
	if err != nil {
		return "", fmt.Errorf("encode message: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build mail request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey.Reveal())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", n.Key())
	res, err := c.http.Do(req)
	if err != nil { // the outcome is unknown: the retry resends with the same key
		return "", fmt.Errorf("%w: mail request: %w", errs.ErrUnavailable, err)
	}
	defer func() { _ = res.Body.Close() }() // nothing to do if closing fails
	// The status codes of an idempotent API, as the IETF Idempotency-Key
	// draft defines them: 409 while the first request with the key runs,
	// 422 when the key was used for a different message.
	switch {
	case res.StatusCode == http.StatusConflict:
		return "", fmt.Errorf("%w: mail provider answered %d", errs.ErrUnavailable, res.StatusCode)
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusServiceUnavailable:
		return "", &busyError{status: res.StatusCode, after: retryAfter(res.Header.Get("Retry-After"))}
	case res.StatusCode >= 500:
		return "", fmt.Errorf("%w: mail provider answered %d", errs.ErrUnavailable, res.StatusCode)
	case res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusUnprocessableEntity ||
		res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusRequestEntityTooLarge:
		// The provider's explanation may quote the message, so it is not kept.
		return "", fmt.Errorf("%w: mail provider answered %d", domain.ErrMessageRejected, res.StatusCode)
	case res.StatusCode < 200 || res.StatusCode > 299: // 401 and 403 too: the configuration is wrong
		return "", fmt.Errorf("mail provider answered %d", res.StatusCode)
	}
	// Without the message ID the delivery is not recorded: the retry gets the
	// same answer again, not a second message.
	var accepted struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxResponseBytes)).Decode(&accepted); err != nil {
		return "", fmt.Errorf("%w: decode mail response: %w", errs.ErrUnavailable, err)
	}
	if accepted.ID == "" {
		return "", fmt.Errorf("%w: mail response has no message ID", errs.ErrUnavailable)
	}
	return accepted.ID, nil
}

// busyError reaches the consumer only through its RetryAfter method: the two
// adapters share no package.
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
