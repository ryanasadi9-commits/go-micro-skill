package repository

import (
	"context"

	"github.com/yourorg/orders/internal/domain"
)

type IdempotencyKey struct {
	// Scoped is a digest of the tenant, operation, principal and the
	// client's key.
	Scoped string
	// Fingerprint is a digest of the canonical request. The same Scoped key
	// with a different Fingerprint means the client reused the key.
	Fingerprint string
}

type OrderRef struct {
	TenantID   string
	CustomerID string
	OrderID    string
}

// OrderOutcome is what a keyed write records and returns on every replay.
type OrderOutcome struct {
	OrderID string
	Status  domain.OrderStatus
}

// OrderRepository stores orders.
//
// Keyed methods are atomic: they claim the key, apply the change and record
// the outcome in one transaction. A replay with the same fingerprint returns
// the recorded outcome without applying the change again, and a different
// fingerprint fails with domain.ErrIdempotencyKeyReused. A failed attempt
// records nothing, so the client may retry it with the same key.
//
// The business rules come in as functions (create, update) that run only
// after the claim. A replay never runs them, so it succeeds even if the
// rules or the state have changed since the first attempt.
type OrderRepository interface {
	// PlaceOrder claims key in tenantID's scope, then calls create and
	// inserts the order it returns. It returns create's error unchanged.
	PlaceOrder(
		ctx context.Context,
		tenantID string,
		key IdempotencyKey,
		create func() (*domain.Order, error),
	) (OrderOutcome, error)

	// UpdateOrder locks the order, applies update and saves the result under
	// key. It fails with domain.ErrOrderNotFound if the order is absent or
	// belongs to someone else, and returns update's error unchanged.
	UpdateOrder(
		ctx context.Context,
		key IdempotencyKey,
		ref OrderRef,
		update func(*domain.Order) error,
	) (OrderOutcome, error)

	// GetOrder returns the order, or domain.ErrOrderNotFound if it is absent
	// or belongs to someone else.
	GetOrder(ctx context.Context, ref OrderRef) (*domain.Order, error)
}
