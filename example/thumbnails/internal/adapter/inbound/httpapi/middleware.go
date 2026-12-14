package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/yourorg/common/errs"
)

// handlerFunc is a handler that returns its error instead of writing it.
// It must return an error only before it has written a response.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error

var (
	errPanic          = errors.New("httpapi: handler panicked")
	errBodyTooLarge   = errs.New(errs.Invalid, "REQUEST_TOO_LARGE", "request body is too large")
	errIncompleteBody = errs.New(errs.Invalid, "INCOMPLETE_BODY", "the request body did not arrive in full")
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

// withDeadline bounds each request's context. The server's WriteTimeout is
// the backstop for handlers that ignore ctx.
func withDeadline(d time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), d)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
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

// httpStatus follows the canonical google.rpc mapping. Clients branch on
// the reason.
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
