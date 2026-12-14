package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/orders/internal/adapter/inbound/auth"
)

// The zero policy admits nobody.
type policy struct {
	public bool   // no credential needed: health endpoints only
	action string // permission the verified caller must hold
}

// handlerFunc is a handler that returns its error instead of writing it.
// It must return an error only before it has written a response.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error

var (
	errNoPolicy     = errors.New("httpapi: route has no access policy")
	errNoIdentity   = errors.New("httpapi: no verified identity in context")
	errPanic        = errors.New("httpapi: handler panicked")
	errBodyTooLarge = errs.New(errs.Invalid, "REQUEST_TOO_LARGE", "request body is too large")
	errBadJSON      = errs.New(errs.Invalid, "INVALID_JSON",
		"request body must be one JSON object with only the documented fields")
)

const statusClientClosedRequest = 499

func (f handlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	defer func() {
		if v := recover(); v != nil {
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v) // net/http's way to abort a response: let it through
			}
			logPanic(r, v)
			writeError(w, r, errPanic, time.Since(start))
		}
	}()
	if err := f(w, r); err != nil {
		writeError(w, r, err, time.Since(start))
	}
}

func guard(v auth.Verifier, p policy, h handlerFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if p.public {
			return h(w, r)
		}
		if p.action == "" {
			return errNoPolicy
		}
		id, err := v.Verify(r.Context(), bearerToken(r), p.action)
		if err != nil {
			return err
		}
		return h(w, r.WithContext(auth.WithIdentity(r.Context(), id)))
	}
}

// withDeadline bounds each request's context. The server's WriteTimeout is
// the backstop for handlers that ignore ctx.
func withDeadline(d time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), d)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// bearerToken returns the token from "Authorization: Bearer <token>", or ""
// if the header is missing, repeated or malformed.
func bearerToken(r *http.Request) string {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return ""
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// decodeJSON reads exactly one JSON object of at most limit bytes into dst
// and rejects unknown fields, which catches client typos. Ignore unknown
// fields instead if clients may send fields from a newer API version.
func decodeJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return errBodyTooLarge
		}
		return errBadJSON
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errBadJSON
	}
	return nil
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message"`
}

// writeError gives callers the safe message and reason, and operators the error
// text.
func writeError(w http.ResponseWriter, r *http.Request, err error, d time.Duration) {
	code, body := toResponse(err)
	logFailure(r, code, err, d)
	if code == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	writeJSON(w, code, body)
}

func toResponse(err error) (int, errorBody) {
	plain := func(code int, msg string) (int, errorBody) {
		return code, errorBody{Error: errorDetail{Message: msg}}
	}
	switch {
	case errors.Is(err, context.Canceled):
		return plain(statusClientClosedRequest, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return plain(http.StatusGatewayTimeout, "deadline exceeded")
	case errors.Is(err, auth.ErrUnauthenticated):
		return plain(http.StatusUnauthorized, "missing or invalid credentials")
	case errors.Is(err, auth.ErrPermissionDenied):
		return plain(http.StatusForbidden, "permission denied")
	case errors.Is(err, auth.ErrUnavailable):
		return plain(http.StatusServiceUnavailable, "authentication temporarily unavailable")
	case errors.Is(err, errBodyTooLarge):
		return http.StatusRequestEntityTooLarge, errorBody{Error: errorDetail{
			Reason: errBodyTooLarge.Reason(), Message: errBodyTooLarge.Error(),
		}}
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Kind() == errs.Internal {
		return plain(http.StatusInternalServerError, "internal error")
	}
	return httpStatus(e.Kind()), errorBody{Error: errorDetail{Reason: e.Reason(), Message: e.Error()}}
}

// httpStatus follows the canonical google.rpc mapping, so these responses
// agree with gRPC-to-HTTP transcoders. Clients branch on the reason.
func httpStatus(k errs.Kind) int {
	switch k {
	case errs.Invalid, errs.FailedPrecondition:
		return http.StatusBadRequest
	case errs.NotFound:
		return http.StatusNotFound
	case errs.Conflict, errs.AlreadyExists:
		return http.StatusConflict
	case errs.Unavailable:
		return http.StatusServiceUnavailable
	case errs.ResourceExhausted:
		return http.StatusTooManyRequests
	default:
		return http.StatusInternalServerError
	}
}

// logFailure logs r.Pattern, not the path, which keeps IDs out of the log and
// the label set bounded.
func logFailure(r *http.Request, code int, err error, d time.Duration) {
	attrs := []slog.Attr{
		slog.String("route", r.Pattern),
		slog.Int("status", code),
		slog.Duration("duration", d),
	}
	var e *errs.Error
	if errors.As(err, &e) {
		attrs = append(attrs, slog.String("reason", e.Reason()))
	}
	level := slog.LevelInfo
	switch {
	case code >= 500 && code != http.StatusGatewayTimeout:
		level = slog.LevelError
		attrs = append(attrs, slog.String("error", err.Error()))
	case code == http.StatusGatewayTimeout:
		level = slog.LevelWarn
	}
	slog.LogAttrs(r.Context(), level, "request failed", attrs...)
}

// logPanic logs the panic value only for runtime errors, because other values
// may hold request data.
func logPanic(r *http.Request, v any) {
	attrs := []any{"route", r.Pattern, "panic_type", fmt.Sprintf("%T", v), "stack", string(debug.Stack())}
	if re, ok := v.(runtime.Error); ok {
		attrs = append(attrs, "panic", re.Error())
	}
	slog.ErrorContext(r.Context(), "handler panic", attrs...)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v) // the client may be gone; nothing left to report
}
