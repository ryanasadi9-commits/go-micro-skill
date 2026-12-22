package grpcserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/yourorg/common/errs"
	commonv1 "github.com/yourorg/contracts/gen/common/v1"
	"github.com/yourorg/orders/pkg/auth"
)

// UnaryErrors is the outermost interceptor: it maps every error to a status
// and logs one line per failed call. Handlers return errors as they are.
func UnaryErrors(domain string) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		if err == nil {
			return resp, nil
		}
		st := Status(domain, info.FullMethod, err)
		logFailure(
			ctx,
			failedCall{
				method:    info.FullMethod,
				requestID: requestID(req),
				status:    st,
				err:       err,
				duration:  time.Since(start),
			},
		)
		return nil, st.Err()
	}
}

func StreamErrors(domain string) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		start := time.Now()
		err := handler(srv, ss)
		if err == nil {
			return nil
		}
		if ctxErr := ss.Context().Err(); ctxErr != nil {
			// The client left or ran out of time. A Send that fails then returns
			// a transport status, which must not be reported as a server error.
			err = fmt.Errorf("%w: %w", ctxErr, err)
		}
		st := Status(domain, info.FullMethod, err)
		logFailure(ss.Context(), failedCall{method: info.FullMethod, status: st, err: err, duration: time.Since(start)})
		return st.Err()
	}
}

// Status decides what a caller may learn from err. Business errors keep their
// message and carry their reason in ErrorInfo; everything unknown becomes a
// bare Internal.
func Status(domain, method string, err error) *status.Status {
	// grpc-go's own services, such as health, return statuses on purpose:
	// theirs pass through. Any other status is treated like any other error,
	// so a downstream call's code and message never reach the caller.
	if strings.HasPrefix(method, "/grpc.") {
		if st, ok := status.FromError(err); ok {
			return st
		}
	}
	switch {
	case errors.Is(err, context.Canceled):
		return status.New(codes.Canceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.New(codes.DeadlineExceeded, "deadline exceeded")
	case errors.Is(err, auth.ErrUnauthenticated):
		return status.New(codes.Unauthenticated, "missing or invalid credentials")
	case errors.Is(err, auth.ErrPermissionDenied):
		return status.New(codes.PermissionDenied, "permission denied")
	case errors.Is(err, auth.ErrUnavailable):
		return status.New(codes.Unavailable, "authentication temporarily unavailable")
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Kind() == errs.Internal {
		return status.New(codes.Internal, "internal error")
	}
	st := status.New(code(e.Kind()), e.Error())
	if detailed, derr := st.WithDetails(&errdetails.ErrorInfo{Reason: e.Reason(), Domain: domain}); derr == nil {
		return detailed
	}
	return st
}

func code(k errs.Kind) codes.Code {
	switch k {
	case errs.Invalid:
		return codes.InvalidArgument
	case errs.NotFound:
		return codes.NotFound
	case errs.FailedPrecondition:
		return codes.FailedPrecondition
	case errs.Conflict:
		return codes.Aborted
	case errs.AlreadyExists:
		return codes.AlreadyExists
	case errs.Unavailable:
		return codes.Unavailable
	case errs.ResourceExhausted:
		return codes.ResourceExhausted
	default:
		return codes.Internal
	}
}

type failedCall struct {
	method    string
	requestID string
	status    *status.Status
	err       error
	duration  time.Duration
}

// logFailure includes the error text only for server-side failures: that text
// is written for operators and never sent to callers.
func logFailure(ctx context.Context, call failedCall) {
	attrs := []slog.Attr{
		slog.String("rpc", call.method),
		slog.String("code", call.status.Code().String()),
		slog.Duration("duration", call.duration),
	}
	if call.requestID != "" {
		attrs = append(attrs, slog.String("request_id", call.requestID))
	}
	var e *errs.Error
	if errors.As(call.err, &e) {
		attrs = append(attrs, slog.String("reason", e.Reason()))
	}
	level := slog.LevelInfo
	switch call.status.Code() {
	case codes.Internal, codes.Unknown, codes.Unavailable, codes.DataLoss:
		if errors.Is(call.err, ErrDraining) {
			break // a deploy, not a failure
		}
		level = slog.LevelError
		attrs = append(attrs, slog.String("error", call.err.Error()))
	case codes.DeadlineExceeded:
		level = slog.LevelWarn
	default: // the caller's mistake: nothing for operators to fix
	}
	slog.LogAttrs(ctx, level, "rpc failed", attrs...)
}

// requestID returns the request's correlation ID if it is well formed.
// Correlation IDs are for logs only, never for authorization.
func requestID(req any) string {
	r, ok := req.(interface{ GetMeta() *commonv1.RequestMeta })
	if !ok {
		return ""
	}
	if id := r.GetMeta().GetRequestId(); validRequestID(id) {
		return id
	}
	return ""
}

// ResponseMeta echoes the request's ID, or nothing if it is not well formed.
func ResponseMeta(m *commonv1.RequestMeta) *commonv1.ResponseMeta {
	id := m.GetRequestId()
	if !validRequestID(id) {
		id = ""
	}
	return &commonv1.ResponseMeta{RequestId: id}
}

func validRequestID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i := range len(id) {
		if !idChar(id[i]) {
			return false
		}
	}
	return true
}

func idChar(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '.' || c == '_' || c == '-'
}
