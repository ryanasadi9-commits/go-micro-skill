package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/common/panics"
)

// HandlerFunc returns its error instead of writing it. It must return an error
// only before it has written a response.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Responder says how to answer a failed request. A service wraps Respond to
// answer for errors of its own, such as failed authentication.
type Responder func(err error) (status int, body ErrorBody)

type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

type ErrorDetail struct {
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message"`
}

var ErrBodyTooLarge = errs.New(errs.Invalid, "REQUEST_TOO_LARGE", "request body is too large")

var errPanic = errors.New("httpserver: handler panicked")

const statusClientClosedRequest = 499

// Message answers with a status and a message and no reason.
func Message(status int, message string) (int, ErrorBody) {
	return status, ErrorBody{Error: ErrorDetail{Message: message}}
}

// Respond follows the canonical google.rpc mapping, so these responses agree
// with gRPC-to-HTTP transcoders. Clients branch on the reason.
func Respond(err error) (int, ErrorBody) {
	switch {
	case errors.Is(err, context.Canceled):
		return Message(statusClientClosedRequest, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return Message(http.StatusGatewayTimeout, "deadline exceeded")
	case errors.Is(err, ErrBodyTooLarge):
		return http.StatusRequestEntityTooLarge, ErrorBody{Error: ErrorDetail{
			Reason: ErrBodyTooLarge.Reason(), Message: ErrBodyTooLarge.Error(),
		}}
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Kind() == errs.Internal {
		return Message(http.StatusInternalServerError, "internal error")
	}
	return status(e.Kind()), ErrorBody{Error: ErrorDetail{Reason: e.Reason(), Message: e.Error()}}
}

func status(k errs.Kind) int {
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

type handler struct {
	handle  HandlerFunc
	respond Responder
}

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	defer func() {
		if v := recover(); v != nil {
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v) // net/http's way to abort a response: let it through
			}
			panics.Log(r.Context(), "handler panic", v, "route", r.Pattern)
			h.fail(w, r, errPanic, time.Since(start))
		}
	}()
	if err := h.handle(w, r); err != nil {
		h.fail(w, r, err, time.Since(start))
	}
}

// fail gives callers the safe message and reason, and operators the error text.
func (h handler) fail(w http.ResponseWriter, r *http.Request, err error, d time.Duration) {
	code, body := h.respond(err)
	logFailure(r, code, err, d)
	if code == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	WriteJSON(w, code, body)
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

func WriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v) // the client may be gone; nothing left to report
}
