package grpcapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"google.golang.org/grpc"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"

	"github.com/yourorg/common/errs"
	ordersv1 "github.com/yourorg/contracts/gen/orders/v1"
	"github.com/yourorg/orders/internal/adapter/inbound/auth"
)

type policy struct {
	public bool   // no credential needed: health checks only
	action string // permission the verified caller must hold
}

// policies lists every RPC this server exposes. A method that is missing is
// denied, so a new RPC stays closed until someone gives it a rule. A test
// checks that every registered method has one.
var policies = map[string]policy{
	ordersv1.OrderService_PlaceOrder_FullMethodName:  {action: "orders.place"},
	ordersv1.OrderService_CancelOrder_FullMethodName: {action: "orders.cancel"},
	ordersv1.OrderService_GetOrder_FullMethodName:    {action: "orders.read"},
	healthpb.Health_Check_FullMethodName:             {public: true},
	healthpb.Health_List_FullMethodName:              {public: true},
	healthpb.Health_Watch_FullMethodName:             {public: true},
}

var (
	errNoPolicy   = errors.New("grpcapi: method has no access policy")
	errNoIdentity = errors.New("grpcapi: no verified identity in context")
	errPanic      = errors.New("grpcapi: handler panicked")
)

func (s *Server) authenticate(ctx context.Context, method string) (context.Context, error) {
	p, ok := policies[method]
	if !ok {
		return nil, errNoPolicy
	}
	if p.public {
		return ctx, nil
	}
	id, err := s.verifier.Verify(ctx, bearerToken(ctx), p.action)
	if err != nil {
		return nil, err
	}
	return auth.WithIdentity(ctx, id), nil
}

func (s *Server) unaryAuth(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	ctx, err := s.authenticate(ctx, info.FullMethod)
	if err != nil {
		return nil, err
	}
	return handler(ctx, req)
}

func (s *Server) streamAuth(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	ctx, err := s.authenticate(ss.Context(), info.FullMethod)
	if err != nil {
		return err
	}
	return handler(srv, &contextStream{ServerStream: ss, ctx: ctx})
}

// errDraining ends the streams still open when the drain starts. It maps to
// Unavailable, which tells clients to reconnect, and is logged at Info.
var errDraining = errs.New(errs.Unavailable, "SERVER_DRAINING", "the server is restarting, reconnect")

// streamDrain ends a stream when the drain starts. GracefulStop waits for
// every stream, so one that a client keeps open, such as a health Watch,
// would otherwise hold the drain until Timeout.
func (s *Server) streamDrain(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	ctx, cancel := context.WithCancelCause(ss.Context())
	defer cancel(nil)
	stop := context.AfterFunc(s.draining, func() { cancel(errDraining) })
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

// bearerToken returns the token from "authorization: Bearer <token>", or ""
// if the header is missing, repeated or malformed.
func bearerToken(ctx context.Context) string {
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get("authorization")
	if len(values) != 1 {
		return ""
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// unaryDeadline caps every call at d. An earlier deadline from the caller
// still wins. It only stops work that honors ctx.
func unaryDeadline(d time.Duration) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, d)
		defer cancel()
		return handler(ctx, req)
	}
}

func unaryRecover(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
	defer func() {
		if r := recover(); r != nil {
			logPanic(ctx, info.FullMethod, r)
			resp, err = nil, errPanic
		}
	}()
	return handler(ctx, req)
}

func streamRecover(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logPanic(ss.Context(), info.FullMethod, r)
			err = errPanic
		}
	}()
	return handler(srv, ss)
}

// logPanic logs the panic value only for runtime errors, because other values
// may hold request data.
func logPanic(ctx context.Context, method string, r any) {
	attrs := []any{"rpc", method, "panic_type", fmt.Sprintf("%T", r), "stack", string(debug.Stack())}
	if re, ok := r.(runtime.Error); ok {
		attrs = append(attrs, "panic", re.Error())
	}
	slog.ErrorContext(ctx, "handler panic", attrs...)
}
