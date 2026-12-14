package client

import (
	"context"

	"github.com/yourorg/notifications/internal/domain"
)

type MailClient interface {
	// Provider names the provider that sends n, such as "mail.example.com".
	// The provider recognizes n's idempotency key only in sends to itself,
	// so a send through another provider may deliver the message again.
	Provider(n domain.Notification) string
	// Send asks the provider to deliver n, with n.Key() as the idempotency
	// key, and returns the provider's message ID. A repeated call for the
	// same notification returns the first result instead of sending again.
	// It fails with domain.ErrMessageRejected when the provider refuses the
	// message, and with a kind of Unavailable when a retry may succeed.
	Send(ctx context.Context, n domain.Notification) (string, error)
}
