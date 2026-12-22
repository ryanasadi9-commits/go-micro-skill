package auth

import (
	"errors"
	"net/http"
	"strings"

	"github.com/yourorg/common/httpserver"
)

var errNoPolicy = errors.New("auth: entry point has no access policy")

// Guard runs next only for a caller that p admits, with the verified identity
// in the request's context.
func Guard(v Verifier, p Policy, next httpserver.HandlerFunc) httpserver.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if p.Public {
			return next(w, r)
		}
		if p.Action == "" {
			return errNoPolicy
		}
		id, err := v.Verify(r.Context(), Bearer(r.Header.Values("Authorization")), p.Action)
		if err != nil {
			return err
		}
		return next(w, r.WithContext(WithIdentity(r.Context(), id)))
	}
}

// Respond answers for the errors of this package and leaves the rest to
// httpserver.Respond.
func Respond(err error) (int, httpserver.ErrorBody) {
	switch {
	case errors.Is(err, ErrUnauthenticated):
		return httpserver.Message(http.StatusUnauthorized, "missing or invalid credentials")
	case errors.Is(err, ErrPermissionDenied):
		return httpserver.Message(http.StatusForbidden, "permission denied")
	case errors.Is(err, ErrUnavailable):
		return httpserver.Message(http.StatusServiceUnavailable, "authentication temporarily unavailable")
	}
	return httpserver.Respond(err)
}

// Bearer returns the token of a single "Bearer <token>" header or metadata
// value, or "" if it is missing, repeated or malformed.
func Bearer(values []string) string {
	if len(values) != 1 {
		return ""
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}
