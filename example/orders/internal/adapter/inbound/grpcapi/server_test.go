package grpcapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	reflectionpb "google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/yourorg/common/errs"
	commonv1 "github.com/yourorg/contracts/gen/common/v1"
	ordersv1 "github.com/yourorg/contracts/gen/orders/v1"
	"github.com/yourorg/orders/configs"
	"github.com/yourorg/orders/internal/adapter/inbound/auth"
	"github.com/yourorg/orders/internal/port/inbound/commands"
)

// fakeVerifier knows three tokens. "alice" may do everything, "reader" may
// only read, and "down" simulates an identity provider outage.
type fakeVerifier struct{}

func (fakeVerifier) Verify(_ context.Context, credential, action string) (auth.Identity, error) {
	switch credential {
	case "alice":
		return auth.Identity{TenantID: "t1", Subject: "alice"}, nil
	case "reader":
		if action != "orders.read" {
			return auth.Identity{}, auth.ErrPermissionDenied
		}
		return auth.Identity{TenantID: "t1", Subject: "bob"}, nil
	case "down":
		return auth.Identity{}, auth.ErrUnavailable
	default:
		return auth.Identity{}, auth.ErrUnauthenticated
	}
}

// The embedded interface stands in for use cases this fake does not implement,
// so a new use case does not break these tests; calling one panics.
type fakeOrders struct {
	commands.OrderCommands
	mu       sync.Mutex
	last     any
	deadline time.Time // of the last call's ctx
	err      error
	panic    any
	block    bool
	started  chan struct{}
}

func (f *fakeOrders) handle(ctx context.Context, cmd any) error {
	f.mu.Lock()
	f.last = cmd
	f.deadline, _ = ctx.Deadline()
	err, p, block := f.err, f.panic, f.block
	f.mu.Unlock()
	if p != nil {
		panic(p)
	}
	if block {
		close(f.started)
		<-ctx.Done()
		return ctx.Err()
	}
	return err
}

func (f *fakeOrders) PlaceOrder(ctx context.Context, cmd commands.PlaceOrderCommand) (commands.PlaceOrderResult, error) {
	return commands.PlaceOrderResult{OrderID: "o1", Status: "PLACED"}, f.handle(ctx, cmd)
}

func (f *fakeOrders) CancelOrder(ctx context.Context, cmd commands.CancelOrderCommand) (commands.CancelOrderResult, error) {
	return commands.CancelOrderResult{OrderID: cmd.OrderID, Status: "CANCELLED"}, f.handle(ctx, cmd)
}

func (f *fakeOrders) GetOrder(ctx context.Context, cmd commands.GetOrderCommand) (commands.GetOrderResult, error) {
	return commands.GetOrderResult{Order: commands.Order{OrderID: cmd.OrderID, Status: "PLACED"}}, f.handle(ctx, cmd)
}

func (f *fakeOrders) set(change func(*fakeOrders)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *fakeOrders) lastDeadline() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.deadline
}

func (f *fakeOrders) lastCommand() any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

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

var testConfig = configs.GRPC{Addr: "bufconn", CallTimeout: 2 * time.Second, MaxRecvBytes: 1 << 20}

type harness struct {
	orders *fakeOrders
	conn   *grpc.ClientConn
	client ordersv1.OrderServiceClient
	health healthpb.HealthClient
	cancel context.CancelFunc
	wait   func() error
}

func start(t *testing.T, shutdown configs.Shutdown, setup ...func(*Server)) *harness {
	t.Helper()
	return startWith(t, testConfig, shutdown, setup...)
}

func startWith(t *testing.T, cfg configs.GRPC, shutdown configs.Shutdown, setup ...func(*Server)) *harness {
	t.Helper()
	h := &harness{orders: &fakeOrders{started: make(chan struct{})}}
	s := NewServer(cfg, shutdown, fakeVerifier{}, h.orders)
	for _, f := range setup {
		f(s)
	}
	lis := bufconn.Listen(1 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, lis) }()
	h.cancel, h.wait = cancel, sync.OnceValue(func() error { return <-done })

	conn, err := grpc.NewClient("passthrough:///bufconn",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	h.conn = conn
	h.client = ordersv1.NewOrderServiceClient(conn)
	h.health = healthpb.NewHealthClient(conn)
	t.Cleanup(func() {
		h.cancel()
		_ = conn.Close()
		_ = h.wait()
	})
	return h
}

func withToken(ctx context.Context, token string) context.Context {
	if token == "" {
		return ctx
	}
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
}

func placeRequest() *ordersv1.PlaceOrderRequest {
	return &ordersv1.PlaceOrderRequest{
		Meta:           &commonv1.RequestMeta{RequestId: "req-1"},
		Items:          []*ordersv1.OrderItem{{Sku: "A", Quantity: 1}},
		IdempotencyKey: "key-1",
	}
}

func TestEveryRegisteredMethodHasAPolicy(t *testing.T) {
	s := NewServer(testConfig, configs.Shutdown{}, fakeVerifier{}, &fakeOrders{})
	registered := map[string]bool{}
	for service, info := range s.srv.GetServiceInfo() {
		for _, m := range info.Methods {
			method := "/" + service + "/" + m.Name
			registered[method] = true
			if _, ok := policies[method]; !ok {
				t.Errorf("%s has no access policy", method)
			}
		}
	}
	for method := range policies {
		if !registered[method] {
			t.Errorf("policy for unregistered method %s", method)
		}
	}
}

func TestMethodWithoutPolicyIsDenied(t *testing.T) {
	logs := captureLogs(t)
	// Reflection is registered here without a policy, as a forgotten
	// service would be. It must be unreachable, not open.
	h := start(t, configs.Shutdown{}, func(s *Server) { reflection.Register(s.srv) })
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
	if !strings.Contains(logs.String(), errNoPolicy.Error()) {
		t.Fatalf("denial not logged: %s", logs)
	}
}

func TestAuthentication(t *testing.T) {
	h := start(t, configs.Shutdown{})
	tests := []struct {
		token string
		want  codes.Code
	}{
		{"", codes.Unauthenticated},
		{"forged", codes.Unauthenticated},
		{"reader", codes.PermissionDenied},
		{"down", codes.Unavailable},
		{"alice", codes.OK},
	}
	for _, tt := range tests {
		_, err := h.client.PlaceOrder(withToken(t.Context(), tt.token), placeRequest())
		if got := status.Code(err); got != tt.want {
			t.Errorf("token %q: got %v, want %v", tt.token, got, tt.want)
		}
	}
	got, _ := h.orders.lastCommand().(commands.PlaceOrderCommand)
	if got.TenantID != "t1" || got.CustomerID != "alice" || got.IdempotencyKey != "key-1" {
		t.Fatalf("identity must come from the verified token: %+v", got)
	}
}

func TestHealthIsPublicAndPassesStatusesThrough(t *testing.T) {
	h := start(t, configs.Shutdown{})
	res, err := h.health.Check(t.Context(), &healthpb.HealthCheckRequest{})
	if err != nil || res.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("got %v, %v", res, err)
	}
	_, err = h.health.Check(t.Context(), &healthpb.HealthCheckRequest{Service: "no.such.Service"})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("health's own NotFound must pass through, got %v", err)
	}
}

func TestStreamsPerConnectionAreLimited(t *testing.T) {
	cfg := testConfig
	cfg.MaxStreamsPerConn = 2
	h := startWith(t, cfg, configs.Shutdown{})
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

func TestErrorMapping(t *testing.T) {
	invalid := errs.New(errs.Invalid, "INVALID_SKU", "sku is invalid")
	tests := []struct {
		name    string
		err     error
		code    codes.Code
		message string
		reason  string
	}{
		{"business error", invalid, codes.InvalidArgument, "sku is invalid", "INVALID_SKU"},
		{"wrapped business error", fmt.Errorf("place order: %w", invalid), codes.InvalidArgument, "sku is invalid", "INVALID_SKU"},
		{"precondition", errs.New(errs.FailedPrecondition, "INVALID_STATUS_TRANSITION", "cannot cancel"),
			codes.FailedPrecondition, "cannot cancel", "INVALID_STATUS_TRANSITION"},
		{"classified driver error", fmt.Errorf("%w: %w", errs.ErrConflict, errors.New("SQLSTATE 55P03 on idempotency_keys")),
			codes.Aborted, errs.ErrConflict.Error(), "CONCURRENT_UPDATE"},
		{"limit", errs.New(errs.ResourceExhausted, "TOO_MANY_STREAMS", "too many open streams"),
			codes.ResourceExhausted, "too many open streams", "TOO_MANY_STREAMS"},
		{"internal kind", errs.New(errs.Internal, "CORRUPT_ORDER", "stored order is invalid"), codes.Internal, "internal error", ""},
		{"unknown error", errors.New("dial 10.0.0.7:5432: password authentication failed"), codes.Internal, "internal error", ""},
		{"downstream status", status.Error(codes.PermissionDenied, "users-db: role app lacks SELECT"), codes.Internal, "internal error", ""},
		{"deadline", fmt.Errorf("query: %w", context.DeadlineExceeded), codes.DeadlineExceeded, "deadline exceeded", ""},
	}
	logs := captureLogs(t)
	h := start(t, configs.Shutdown{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h.orders.set(func(f *fakeOrders) { f.err = tt.err })
			_, err := h.client.PlaceOrder(withToken(t.Context(), "alice"), placeRequest())
			st := status.Convert(err)
			if st.Code() != tt.code || st.Message() != tt.message {
				t.Fatalf("got %v %q, want %v %q", st.Code(), st.Message(), tt.code, tt.message)
			}
			var reason, domain string
			for _, d := range st.Details() {
				if info, ok := d.(*errdetails.ErrorInfo); ok {
					reason, domain = info.GetReason(), info.GetDomain()
				}
			}
			if reason != tt.reason || (reason != "" && domain != errorDomain) {
				t.Fatalf("ErrorInfo reason %q domain %q, want %q", reason, domain, tt.reason)
			}
		})
	}
	// Operators get what callers do not.
	if out := logs.String(); !strings.Contains(out, "password authentication failed") ||
		!strings.Contains(out, `"request_id":"req-1"`) {
		t.Fatalf("server errors must be logged with their text and request ID: %s", out)
	}
}

func TestPanicBecomesInternalAndLogsTheStack(t *testing.T) {
	logs := captureLogs(t)
	h := start(t, configs.Shutdown{})
	h.orders.set(func(f *fakeOrders) { f.panic = "card 4111-1111-1111-1111 declined" })
	_, err := h.client.PlaceOrder(withToken(t.Context(), "alice"), placeRequest())
	if st := status.Convert(err); st.Code() != codes.Internal || st.Message() != "internal error" {
		t.Fatalf("got %v", err)
	}
	out := logs.String()
	if !strings.Contains(out, `"stack":"goroutine`) || !strings.Contains(out, `"panic_type":"string"`) {
		t.Fatalf("panic not logged with its stack: %s", out)
	}
	if strings.Contains(out, "4111") {
		t.Fatal("a non-runtime panic value may hold request data and must not be logged")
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
	err := streamErrors(nil, canceledStream{}, &grpc.StreamServerInfo{FullMethod: "/orders.v1.OrderService/Watch"}, failedSend)
	if status.Code(err) != codes.Canceled {
		t.Fatalf("got %v", err)
	}
	if out := logs.String(); !strings.Contains(out, `"code":"Canceled"`) || strings.Contains(out, `"level":"ERROR"`) {
		t.Fatalf("a client that left was logged as a server error: %s", out)
	}
}

func TestCallDeadline(t *testing.T) {
	h := start(t, configs.Shutdown{})
	tests := []struct {
		name   string
		caller time.Duration // the deadline the client sets
		limit  time.Duration // the handler's deadline must be closer than this
	}{
		{"capped at the server budget", time.Hour, testConfig.CallTimeout + 500*time.Millisecond},
		{"an earlier caller deadline wins", 300 * time.Millisecond, 800 * time.Millisecond},
	}
	for _, tt := range tests {
		ctx, cancel := context.WithTimeout(withToken(t.Context(), "alice"), tt.caller)
		sent := time.Now()
		_, err := h.client.PlaceOrder(ctx, placeRequest())
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if got := h.orders.lastDeadline().Sub(sent); got <= 0 || got >= tt.limit {
			t.Errorf("%s: handler deadline %v after the call, want under %v", tt.name, got, tt.limit)
		}
	}
}

func TestRequestIDIsEchoedOnlyWhenWellFormed(t *testing.T) {
	h := start(t, configs.Shutdown{})
	for id, want := range map[string]string{"req-1": "req-1", "has space": "", strings.Repeat("a", 65): ""} {
		req := placeRequest()
		req.Meta.RequestId = id
		res, err := h.client.PlaceOrder(withToken(t.Context(), "alice"), req)
		if err != nil || res.GetMeta().GetRequestId() != want {
			t.Errorf("request ID %q: got %q, %v", id, res.GetMeta().GetRequestId(), err)
		}
	}
}

func TestDrainReportsNotServingAndKeepsServing(t *testing.T) {
	h := start(t, configs.Shutdown{DrainDelay: 300 * time.Millisecond, Timeout: time.Second})
	ctx := t.Context()
	if _, err := h.health.Check(ctx, &healthpb.HealthCheckRequest{}); err != nil {
		t.Fatal(err)
	}
	h.cancel()
	deadline := time.Now().Add(250 * time.Millisecond)
	for {
		res, err := h.health.Check(ctx, &healthpb.HealthCheckRequest{})
		if err == nil && res.GetStatus() == healthpb.HealthCheckResponse_NOT_SERVING {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("health still %v, %v during drain", res.GetStatus(), err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Load balancers may still send calls during the drain delay.
	if _, err := h.client.PlaceOrder(withToken(ctx, "alice"), placeRequest()); err != nil {
		t.Fatalf("call during drain: %v", err)
	}
	if err := h.wait(); err != nil {
		t.Fatalf("serve: %v", err)
	}
}

func TestDrainEndsOpenStreams(t *testing.T) {
	logs := captureLogs(t)
	h := start(t, configs.Shutdown{Timeout: 5 * time.Second})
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

func TestDrainTimeoutCancelsRemainingCalls(t *testing.T) {
	h := start(t, configs.Shutdown{DrainDelay: 0, Timeout: 200 * time.Millisecond})
	h.orders.set(func(f *fakeOrders) { f.block = true })
	called := make(chan error, 1)
	go func() {
		_, err := h.client.PlaceOrder(withToken(context.Background(), "alice"), placeRequest())
		called <- err
	}()
	<-h.orders.started
	h.cancel()
	if err := h.wait(); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("serve: got %v, want a timeout error", err)
	}
	if err := <-called; status.Code(err) == codes.OK {
		t.Fatal("the blocked call must fail once the server stops")
	}
}
