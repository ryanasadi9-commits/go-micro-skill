// Package notify sends the receipt email of an order.
package notify

import (
	"context"
	"errors"
	"time"
)

// Receipt is the email of one order.
type Receipt struct {
	TenantID string `json:"tenant_id"`
	OrderID  string `json:"order_id"`
	Email    string `json:"email"`
	Total    string `json:"total"`
}

// Key names the receipt's delivery. It is also the provider's idempotency
// key, so a repeat of a send that reached the provider sends nothing.
func (r Receipt) Key() string { return r.TenantID + "." + r.OrderID }

// ErrInProgress means another worker holds the delivery; retry later.
var ErrInProgress = errors.New("DELIVERY_IN_PROGRESS")

// Store records deliveries.
type Store interface {
	// Claim takes the delivery for lease. done is true if it was
	// completed before; ErrInProgress if another worker holds it.
	Claim(ctx context.Context, key string, lease time.Duration) (done bool, err error)
	// Complete records the provider's message ID.
	Complete(ctx context.Context, key, ref string) error
	// Release gives the claim up after a failed send.
	Release(ctx context.Context, key string) error
}

// Mail sends an email through the configured provider, which ignores a
// repeat of an idempotency key it saw in the last 24 hours.
type Mail interface {
	Send(ctx context.Context, r Receipt, idempotencyKey string) (ref string, err error)
}

// Service delivers receipts.
type Service struct {
	Store Store
	Mail  Mail
	Lease time.Duration
}

// Deliver sends the receipt unless it was sent before.
func (s *Service) Deliver(ctx context.Context, r Receipt) error {
	done, err := s.Store.Claim(ctx, r.Key(), s.Lease)
	if err != nil || done {
		return err
	}
	ref, err := s.Mail.Send(ctx, r, r.Key())
	if err != nil {
		// The send may have reached the provider before it failed, for
		// example a timeout; the retry repeats the key, so the provider
		// sends nothing twice.
		return errors.Join(err, s.Store.Release(ctx, r.Key()))
	}
	return s.Store.Complete(ctx, r.Key(), ref)
}
