package domain

import (
	"fmt"

	"github.com/yourorg/common/errs"
)

// The limits are part of the event contract: relax them, but never tighten
// them while producers may still publish events that met the old ones.
const (
	MaxIDBytes         = 64  // tenant and event IDs: letters, digits, '-' and '_'
	MaxAddressBytes    = 254 // the longest address SMTP delivers
	MaxTemplateBytes   = 64  // template names and parameter names: a-z, 0-9 and '_'
	MaxParams          = 20
	MaxParamValueBytes = 1024 // per parameter value, valid UTF-8
)

// Dead letters publish these reasons: never rename or reuse one.
var (
	ErrInvalidID = errs.New(errs.Invalid, "INVALID_ID",
		fmt.Sprintf("tenant_id and event_id must be 1 to %d letters, digits, '-' or '_'", MaxIDBytes))
	ErrInvalidRecipient = errs.New(errs.Invalid, "INVALID_RECIPIENT",
		fmt.Sprintf("to must be a bare email address of at most %d bytes", MaxAddressBytes))
	ErrInvalidTemplate = errs.New(errs.Invalid, "INVALID_TEMPLATE",
		fmt.Sprintf("template must be 1 to %d characters from a-z, 0-9 and '_'", MaxTemplateBytes))
	ErrInvalidParams = errs.New(errs.Invalid, "INVALID_PARAMS",
		fmt.Sprintf("params allows %d entries with names like a template's and values of at most %d bytes of UTF-8",
			MaxParams, MaxParamValueBytes))
)

// ErrMessageRejected means the provider refused the message itself, so
// sending it again cannot succeed.
var ErrMessageRejected = errs.New(errs.Invalid, "MESSAGE_REJECTED", "the mail provider refused the message")

// ErrOutcomeUnknown means an earlier send may have reached the provider, and
// another could deliver a second message: the provider's idempotency window
// has passed, or the delivery now goes through another provider. Only the
// provider can tell whether the message went out, so an operator decides.
var ErrOutcomeUnknown = errs.New(errs.FailedPrecondition, "OUTCOME_UNKNOWN",
	"an earlier send may have reached the provider, which would no longer recognize a repeat")

var (
	ErrAlreadyDelivered   = errs.New(errs.AlreadyExists, "ALREADY_DELIVERED", "the notification was already delivered")
	ErrDeliveryInProgress = errs.New(
		errs.Unavailable,
		"DELIVERY_IN_PROGRESS",
		"another worker is delivering the notification, retry later",
	)
	ErrClaimLost = errs.New(errs.Conflict, "CLAIM_LOST", "another worker took the delivery over")
)
