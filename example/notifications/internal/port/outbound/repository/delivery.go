package repository

import (
	"context"
	"time"
)

// Claim is one worker's reservation of a delivery.
type Claim struct {
	Key      string
	Revision uint64 // the store's version of the claim, to reject a stale owner
	// First is the delivery's first send: the attempt that this claim
	// recorded, or an earlier one whose outcome may be unknown.
	First Attempt
}

// Attempt is a send that may reach the provider.
type Attempt struct {
	Provider string    // the provider's idempotency keys protect only sends to it
	Started  time.Time // when the send began, by the worker's clock
}

// DeliveryRepository remembers which notifications were delivered, so that
// a redelivered or republished event sends nothing twice.
type DeliveryRepository interface {
	// Claim reserves the delivery for lease. It records attempt as the
	// delivery's first send, unless one is recorded already, and returns
	// the first send in the claim. The first send outlasts releases and
	// leases, until the store's retention ends it. Claim fails with
	// domain.ErrAlreadyDelivered if the delivery is complete, and with
	// domain.ErrDeliveryInProgress while another claim is in force.
	Claim(ctx context.Context, key string, lease time.Duration, attempt Attempt) (Claim, error)
	// Complete marks the delivery done. It fails with domain.ErrClaimLost if
	// the claim expired or another worker took it over.
	Complete(ctx context.Context, c Claim, providerRef string) error
	// Release gives the claim up after a failure, so that a retry need not
	// wait for the lease to run out. The first send stays recorded.
	Release(ctx context.Context, c Claim) error
}
