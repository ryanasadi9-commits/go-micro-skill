// Package client holds the outbound port to the email provider.
package client

import (
	"context"

	"github.com/acme/receipts/internal/domain"
)

// MailClient sends receipts through an email provider.
//
// Send is idempotent by r.Key(): sending the same receipt again, even after
// an error or a lost answer, sends no second email and returns the first
// one's provider reference. It fails with domain.ErrMessageRejected when the
// provider refuses the message and with domain.ErrProviderUnavailable when
// the provider is busy, failing, unreachable or too slow. Any other error is
// internal.
type MailClient interface {
	Send(ctx context.Context, r domain.Receipt) (providerRef string, err error)
}
