package grpcserver_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
	reflectionpb "google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/yourorg/common/config"
	"github.com/yourorg/orders/pkg/auth"
	"github.com/yourorg/orders/pkg/grpcserver"
)

var testConfig = grpcserver.Config{Addr: "bufconn", CallTimeout: 2 * time.Second, MaxRecvBytes: 1 << 20}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// Tests that capture logs must not run in parallel.
func captureLogs(t *testing.T) *syncBuffer {
	buf := &syncBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

type harness struct {
	conn   *grpc.ClientConn
	health healthpb.HealthClient
	cancel context.CancelFunc
	wait   func() error
}

// start serves health, which is public, and reflection, which is left without
// a policy as a forgotten service would be.
func start(t *testing.T, cfg grpcserver.Config, shutdown config.Shutdown) *harness {
	t.Helper()
	s := grpcserver.New(grpcserver.Options{
		Config:   cfg,
		Shutdown: shutdown,
		Policies: map[string]auth.Policy{
			healthpb.Health_Check_FullMethodName: {Public: true},
			healthpb.Health_Watch_FullMethodName: {Public: true},
		},
		Register: func(s *grpc.Server) { reflection.Register(s) },
	})
	lis := bufconn.Listen(1 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, lis) }()
	conn, err := grpc.NewClient("passthrough:///bufconn",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{conn: conn, health: healthpb.NewHealthClient(conn), cancel: cancel,
		wait: sync.OnceValue(func() error { return <-done })}
	t.Cleanup(func() {
		h.cancel()
		_ = conn.Close()
		_ = h.wait()
	})
	return h
}

func TestMethodWithoutPolicyIsDenied(t *testing.T) {
	logs := captureLogs(t)
	h := start(t, testConfig, config.Shutdown{})
	stream, err := reflectionpb.NewServerReflectionClient(h.conn).ServerReflectionInfo(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// The server may end the stream before the request is sent; Send then
	// returns io.EOF, and Recv returns the status either way.
	if err := stream.Send(&reflectionpb.ServerReflectionRequest{
		MessageRequest: &reflectionpb.ServerReflectionRequest_ListServices{},
	}); err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	_, err = stream.Recv()
	if status.Code(err) != codes.Internal {
		t.Fatalf("got %v, want Internal", err)
	}
	if !strings.Contains(logs.String(), grpcserver.ErrNoPolicy.Error()) {
		t.Fatalf("denial not logged: %s", logs)
	}
}

func TestStreamsPerConnectionAreLimited(t *testing.T) {
	cfg := testConfig
	cfg.MaxStreamsPerConn = 2
	h := start(t, cfg, config.Shutdown{})
	watch := func(ctx context.Context) error {
		stream, err := h.health.Watch(ctx, &healthpb.HealthCheckRequest{})
		if err != nil {
			return err
		}
		_, err = stream.Recv()
		return err
	}
	first, closeFirst := context.WithCancel(t.Context())
	defer closeFirst()
	for _, ctx := range []context.Context{first, t.Context()} {
		if err := watch(ctx); err != nil {
			t.Fatal(err)
		}
	}
	third := make(chan error, 1)
	go func() { third <- watch(t.Context()) }()
	select {
	case err := <-third:
		t.Fatalf("a third stream opened on the connection: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	closeFirst()
	select {
	case err := <-third:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the third stream did not open after the first one closed")
	}
}

type canceledStream struct{ grpc.ServerStream }

func (canceledStream) Context() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestStreamClientThatLeftIsNotAServerError(t *testing.T) {
	logs := captureLogs(t)
	// A handler whose Send failed after the client left gets a transport status.
	failedSend := func(any, grpc.ServerStream) error { return status.Error(codes.Canceled, "context canceled") }
	err := grpcserver.StreamErrors("test")(nil, canceledStream{},
		&grpc.StreamServerInfo{FullMethod: "/test.v1.Service/Watch"}, failedSend)
	if status.Code(err) != codes.Canceled {
		t.Fatalf("got %v", err)
	}
	if out := logs.String(); !strings.Contains(out, `"code":"Canceled"`) || strings.Contains(out, `"level":"ERROR"`) {
		t.Fatalf("a client that left was logged as a server error: %s", out)
	}
}

func TestDrainReportsNotServingAndKeepsServing(t *testing.T) {
	h := start(t, testConfig, config.Shutdown{DrainDelay: 300 * time.Millisecond, Timeout: time.Second})
	ctx := t.Context()
	if _, err := h.health.Check(ctx, &healthpb.HealthCheckRequest{}); err != nil {
		t.Fatal(err)
	}
	h.cancel()
	deadline := time.Now().Add(250 * time.Millisecond)
	for {
		// Load balancers may still send calls during the drain delay.
		res, err := h.health.Check(ctx, &healthpb.HealthCheckRequest{})
		if err == nil && res.GetStatus() == healthpb.HealthCheckResponse_NOT_SERVING {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("health still %v, %v during drain", res.GetStatus(), err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := h.wait(); err != nil {
		t.Fatalf("serve: %v", err)
	}
}

func TestDrainEndsOpenStreams(t *testing.T) {
	logs := captureLogs(t)
	h := start(t, testConfig, config.Shutdown{Timeout: 5 * time.Second})
	watch, err := h.health.Watch(t.Context(), &healthpb.HealthCheckRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := watch.Recv(); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	h.cancel()
	for err == nil { // NOT_SERVING arrives first, then the stream ends
		_, err = watch.Recv()
	}
	var reason string
	for _, d := range status.Convert(err).Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			reason = info.GetReason()
		}
	}
	if status.Code(err) != codes.Unavailable || reason != "SERVER_DRAINING" {
		t.Fatalf("got %v, reason %q", err, reason)
	}
	if err := h.wait(); err != nil {
		t.Fatalf("serve: %v", err)
	}
	if d := time.Since(began); d > time.Second {
		t.Fatalf("the drain took %v, want well within Timeout", d)
	}
	if out := logs.String(); strings.Contains(out, `"level":"ERROR"`) {
		t.Fatalf("a drain was logged as an error: %s", out)
	}
}
