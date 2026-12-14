package auth

import (
	"context"
	"errors"
)

type Identity struct {
	TenantID string
	// Subject is the authenticated principal; in this service, the customer.
	Subject string
}

// Verifier authenticates a credential and checks that the principal may
// perform action. It fails with ErrUnauthenticated, ErrPermissionDenied or
// ErrUnavailable, and callers deny the request on any error.
type Verifier interface {
	Verify(ctx context.Context, credential, action string) (Identity, error)
}

// The outcomes of a failed verification. Callers deny the request on each
// of them and report it as 401, 403 or 503.
var (
	ErrUnauthenticated  = errors.New("auth: missing or invalid credential")
	ErrPermissionDenied = errors.New("auth: permission denied")
	// ErrUnavailable means verification could not complete, for example a
	// token-introspection call failed. It is never a reason to allow.
	ErrUnavailable = errors.New("auth: verification unavailable")
)

type identityKey struct{}

// WithIdentity returns a context that carries a verified identity. Only the
// authentication interceptor and middleware call it.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// FromContext returns the verified identity. ok is false when the request
// was not authenticated; handlers treat that as an internal error.
func FromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}
