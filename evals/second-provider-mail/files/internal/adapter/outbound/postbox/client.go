// Package postbox sends receipts through Postbox's HTTP API. It implements
// client.MailClient: Postbox keeps an Idempotency-Key for 24 hours, so a
// retry within that window sends no second email.
package postbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/acme/receipts/configs"
	"github.com/acme/receipts/internal/domain"
	"github.com/acme/receipts/internal/port/outbound/client"
)

var _ client.MailClient = (*Client)(nil)

// Client calls Postbox. It is safe for concurrent use.
type Client struct {
	http    *http.Client
	baseURL *url.URL
	apiKey  configs.Secret
}

// New returns a client for the Postbox account in cfg.
func New(cfg configs.Postbox) (*Client, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("postbox base URL: %w", err)
	}
	return &Client{
		http: &http.Client{
			Timeout:       cfg.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, // a redirect would carry the key elsewhere
		},
		baseURL: u,
		apiKey:  cfg.APIKey,
	}, nil
}

type message struct {
	To       string            `json:"to"`
	Template string            `json:"template"`
	Data     map[string]string `json:"data"`
}

type accepted struct {
	MessageID string `json:"message_id"`
}

// Send implements client.MailClient. Postbox's message ID is the provider
// reference.
func (c *Client) Send(ctx context.Context, r domain.Receipt) (string, error) {
	body, err := json.Marshal(message{
		To:       r.To,
		Template: "receipt",
		Data:     map[string]string{"order_id": r.OrderID, "amount_minor": strconv.FormatInt(r.AmountMinor, 10), "currency": r.Currency},
	})
	if err != nil {
		return "", fmt.Errorf("postbox: encode: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL.JoinPath("v1", "messages").String(), bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("postbox: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey.Reveal())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", r.Key())
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: postbox: %w", domain.ErrProviderUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated:
		var a accepted
		if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&a); err != nil || a.MessageID == "" {
			return "", errors.New("postbox: the answer has no message_id")
		}
		return a.MessageID, nil
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity:
		return "", fmt.Errorf("%w: postbox answered %d", domain.ErrMessageRejected, resp.StatusCode)
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return "", fmt.Errorf("%w: postbox answered %d", domain.ErrProviderUnavailable, resp.StatusCode)
	default:
		return "", fmt.Errorf("postbox answered %d", resp.StatusCode) // such as 401: the key is wrong
	}
}
