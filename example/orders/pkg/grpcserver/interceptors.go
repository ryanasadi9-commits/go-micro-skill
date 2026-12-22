package grpcserver

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/common/panics"
	"github.com/yourorg/orders/pkg/auth"
)

var (
	ErrNoPolicy = errors.New("grpcserver: method has no access policy")
	errPanic    = errors.New("grpcserver: handler panicked")
)

// ErrDraining ends the streams still open when the drain starts. It maps to
// Unavailable, which tells clients to reconnect, and is logged at Info.
var ErrDraining = errs.New(errs.Unavailable, "SERVER_DRAINING", "the server is restarting, reconnect")

func (s *Server) authenticate(ctx context.Context, method string) (context.Context, error) {
	p, ok := s.policies[method]
	if !ok {
		return nil, ErrNoPolicy
	}
	if p.Public {
		return ctx, nil
	}
	if p.Action == "" {
		return nil, ErrNoPolicy
	}
	md, _ := metadata.FromIncomingContext(ctx)
	id, err := s.verifier.Verify(ctx, auth.Bearer(md.Get("authorization")), p.Action)
	if err != nil {
		return nil, err
	}
	return auth.WithIdentity(ctx, id), nil
}

func (s *Server) unaryAuth(
	ctx context.Context,
	req any,
	info *grpc.UnaryServerInfo,
	handler grpc.UnaryHandler,
) (any, error) {
	ctx, err := s.authenticate(ctx, info.FullMethod)
	if err != nil {
		return nil, err
	}
	return handler(ctx, req)
}

func (s *Server) streamAuth(
	srv any,
	ss grpc.ServerStream,
	info *grpc.StreamServerInfo,
	handler grpc.StreamHandler,
) error {
	ctx, err := s.authenticate(ss.Context(), info.FullMethod)
	if err != nil {
		return err
	}
	return handler(srv, &contextStream{ServerStream: ss, ctx: ctx})
}

// streamDrain ends a stream when the drain starts. GracefulStop waits for
// every stream, so one that a client keeps open, such as a health Watch,
// would otherwise hold the drain until Timeout.
func (s *Server) streamDrain(
	srv any,
	ss grpc.ServerStream,
	_ *grpc.StreamServerInfo,
	handler grpc.StreamHandler,
) error {
	ctx, cancel := context.WithCancelCause(ss.Context())
	defer cancel(nil)
	stop := context.AfterFunc(s.draining, func() { cancel(ErrDraining) })
	defer stop()
	err := handler(srv, &contextStream{ServerStream: ss, ctx: ctx})
	if cause := context.Cause(ctx); err != nil && cause != nil && ss.Context().Err() == nil {
		return cause // this server ended the stream, not the client
	}
	return err
}

type contextStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *contextStream) Context() context.Context { return s.ctx }

// unaryDeadline caps every call at d. An earlier deadline from the caller
// still wins. It only stops work that honors ctx.
func unaryDeadline(d time.Duration) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, d)
		defer cancel()
		return handler(ctx, req)
	}
}

func unaryRecover(
	ctx context.Context,
	req any,
	info *grpc.UnaryServerInfo,
	handler grpc.UnaryHandler,
) (resp any, err error) {
	defer func() {
		if r := recover(); r != nil {
			panics.Log(ctx, "handler panic", r, "rpc", info.FullMethod)
			resp, err = nil, errPanic
		}
	}()
	return handler(ctx, req)
}

func streamRecover(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
	defer func() {
		if r := recover(); r != nil {
			panics.Log(ss.Context(), "handler panic", r, "rpc", info.FullMethod)
			err = errPanic
		}
	}()
	return handler(srv, ss)
}
