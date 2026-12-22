// Package mailclient sends notifications through the mail provider's API.
package mailclient

import (
	"context"
	"errors"
	"fmt"

	"github.com/yourorg/notifications/internal/domain"
	"github.com/yourorg/notifications/internal/port/outbound/client"
	"github.com/yourorg/notifications/pkg/mailapi"
)

type Client struct {
	provider string
	api      *mailapi.Client
}

var _ client.MailClient = (*Client)(nil)

func New(provider string, api *mailapi.Client) *Client {
	return &Client{provider: provider, api: api}
}

// Provider ignores n: one provider sends every notification.
func (c *Client) Provider(domain.Notification) string { return c.provider }

func (c *Client) Send(ctx context.Context, n domain.Notification) (string, error) {
	id, err := c.api.Send(ctx, mailapi.Message{To: n.To, Template: n.Template, Params: n.Params}, n.Key())
	if errors.Is(err, mailapi.ErrRejected) {
		return "", fmt.Errorf("%w: %w", domain.ErrMessageRejected, err)
	}
	return id, err
}
