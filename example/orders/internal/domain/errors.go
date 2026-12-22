package domain

import (
	"fmt"

	"github.com/yourorg/common/errs"
)

// Limits on client input. Validation and the messages below both use them,
// so a limit changes in one place.
//
// The key and order ID limits are checked before a keyed write claims its
// key, so they belong to the API contract: relax them if you must, but never
// tighten them while stored keys can still be replayed. The order limits are
// business rules, checked after the claim, and may change in any release.
const (
	MaxIdempotencyKeyBytes = 128
	MaxOrderIDBytes        = 64
	MaxItemsPerOrder       = 100
	MaxSKUBytes            = 64
	MaxQuantity            = 10_000
)

// Business errors. Reasons are published: never rename or reuse one.
var (
	ErrInvalidIdempotencyKey = errs.New(errs.Invalid, "INVALID_IDEMPOTENCY_KEY",
		fmt.Sprintf("idempotency key must be 1 to %d bytes", MaxIdempotencyKeyBytes))
	ErrIdempotencyKeyReused = errs.New(errs.Invalid, "IDEMPOTENCY_KEY_REUSED",
		"idempotency key was already used for a different request")
	ErrInvalidOrderID = errs.New(errs.Invalid, "INVALID_ORDER_ID",
		fmt.Sprintf("order id must be 1 to %d characters from A-Z, a-z, 0-9, '_' and '-'", MaxOrderIDBytes))
	ErrInvalidItemCount = errs.New(errs.Invalid, "INVALID_ITEM_COUNT",
		fmt.Sprintf("an order must have 1 to %d items", MaxItemsPerOrder))
	ErrInvalidSKU = errs.New(errs.Invalid, "INVALID_SKU",
		fmt.Sprintf("sku must be 1 to %d characters from A-Z, a-z, 0-9, '.', '_' and '-'", MaxSKUBytes))
	ErrInvalidQuantity = errs.New(errs.Invalid, "INVALID_QUANTITY",
		fmt.Sprintf("quantity must be 1 to %d", MaxQuantity))

	ErrOrderNotFound = errs.New(errs.NotFound, "ORDER_NOT_FOUND", "order not found")

	ErrInvalidTransition = errs.New(errs.FailedPrecondition, "INVALID_STATUS_TRANSITION",
		"the order's current status does not allow this change")

	// Internal errors: the caller cannot fix them. Their reasons appear in
	// logs, never in responses.
	ErrIdentityRequired = errs.New(errs.Internal, "IDENTITY_REQUIRED", "verified tenant and customer are required")
	ErrInvalidOrder     = errs.New(
		errs.Internal,
		"INVALID_ORDER",
		"a new order needs a valid id, a tenant and a customer",
	)
	ErrCorruptOrder = errs.New(errs.Internal, "CORRUPT_ORDER", "stored order is invalid")
)
