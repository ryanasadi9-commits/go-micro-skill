// Package errs defines business errors: immutable values with a
// transport-neutral kind, a stable published reason and a message that is
// safe to show to callers.
package errs

// Kind tells inbound adapters how to report an error. Kinds never leave the
// process, so iota is fine: callers see the reason string instead.
type Kind uint8

const (
	Internal           Kind = iota // unknown failure or broken invariant (the zero value)
	Invalid                        // the input is wrong: fix it before retrying
	NotFound                       // absent, or outside the caller's visibility
	FailedPrecondition             // the current state forbids the operation
	Conflict                       // concurrent change: reload, then retry the whole operation
	AlreadyExists                  // the business identity is already taken
	Unavailable                    // transient: the same request may succeed later
	ResourceExhausted              // a limit or quota for this caller is used up: retry later, more slowly
)

// Error is an immutable business error. Declare each one once, as a package
// variable, and compare with errors.Is. Its fields are unexported so no one
// can modify a shared value; to add context, wrap it:
// fmt.Errorf("cancel order: %w", err).
type Error struct {
	kind    Kind
	reason  string
	message string
}

// New returns a business error. Reason is a stable UPPER_SNAKE identifier
// that clients may branch on: never rename or reuse one. Message is shown to
// callers: lowercase, no trailing period, never user input.
func New(kind Kind, reason, message string) *Error {
	return &Error{kind: kind, reason: reason, message: message}
}

// Error returns the message, which is safe to show to callers.
func (e *Error) Error() string { return e.message }

func (e *Error) Kind() Kind { return e.kind }

func (e *Error) Reason() string { return e.reason }

// Classifications that outbound adapters put in front of infrastructure
// failures: fmt.Errorf("%w: %w", errs.ErrUnavailable, err). Putting the
// classification first makes errors.As find it before anything inside err.
var (
	ErrUnavailable = New(Unavailable, "UNAVAILABLE", "temporarily unavailable, retry later")
	ErrConflict    = New(Conflict, "CONCURRENT_UPDATE", "conflicting concurrent request, retry")
)
