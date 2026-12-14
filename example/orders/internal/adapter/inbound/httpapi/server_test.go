package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/orders/configs"
	"github.com/yourorg/orders/internal/adapter/inbound/auth"
	"github.com/yourorg/orders/internal/port/inbound/commands"
)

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
	last     any
	deadline time.Time // of the last call's ctx
	err      error
	panic    any
}

func (f *fakeOrders) handle(ctx context.Context, cmd any) error {
	f.last = cmd
	f.deadline, _ = ctx.Deadline()
	if f.panic != nil {
		panic(f.panic)
	}
	return f.err
}

func (f *fakeOrders) PlaceOrder(ctx context.Context, cmd commands.PlaceOrderCommand) (commands.PlaceOrderResult, error) {
	return commands.PlaceOrderResult{OrderID: "o1", Status: "PLACED"}, f.handle(ctx, cmd)
}

func (f *fakeOrders) CancelOrder(ctx context.Context, cmd commands.CancelOrderCommand) (commands.CancelOrderResult, error) {
	return commands.CancelOrderResult{OrderID: cmd.OrderID, Status: "CANCELLED"}, f.handle(ctx, cmd)
}

func (f *fakeOrders) GetOrder(ctx context.Context, cmd commands.GetOrderCommand) (commands.GetOrderResult, error) {
	return commands.GetOrderResult{Order: commands.Order{
		OrderID: cmd.OrderID, Status: "PLACED", Items: []commands.OrderItem{{SKU: "A", Quantity: 2}},
	}}, f.handle(ctx, cmd)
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

func captureLogs(t *testing.T) *syncBuffer {
	buf := &syncBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

var testConfig = configs.HTTP{
	Addr: "127.0.0.1:0", RequestTimeout: time.Second, ReadHeaderTimeout: time.Second, ReadTimeout: time.Second,
	WriteTimeout: 2 * time.Second, IdleTimeout: time.Second, MaxHeaderBytes: 1 << 16, MaxBodyBytes: 256,
}

func newTestServer(orders commands.OrderCommands) *Server {
	return NewServer(testConfig, configs.Shutdown{}, fakeVerifier{}, orders)
}

type apiCall struct {
	method, path, token, body string
}

func send(t *testing.T, h http.Handler, c apiCall) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(t.Context(), c.method, c.path, strings.NewReader(c.body))
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("Idempotency-Key", "key-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func errorOf(t *testing.T, rec *httptest.ResponseRecorder) errorDetail {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body %q: %v", rec.Body, err)
	}
	return body.Error
}

const validBody = `{"items":[{"sku":"A","quantity":1}]}`

func TestAuthentication(t *testing.T) {
	orders := &fakeOrders{}
	h := newTestServer(orders).srv.Handler
	tests := []struct {
		token string
		want  int
	}{
		{"", http.StatusUnauthorized},
		{"forged", http.StatusUnauthorized},
		{"reader", http.StatusForbidden},
		{"down", http.StatusServiceUnavailable},
		{"alice", http.StatusCreated},
	}
	for _, tt := range tests {
		rec := send(t, h, apiCall{method: "POST", path: "/v1/orders", token: tt.token, body: validBody})
		if rec.Code != tt.want {
			t.Errorf("token %q: got %d, want %d", tt.token, rec.Code, tt.want)
		}
		if rec.Code == http.StatusUnauthorized && rec.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("401 without WWW-Authenticate")
		}
	}
	got, _ := orders.last.(commands.PlaceOrderCommand)
	if got.TenantID != "t1" || got.CustomerID != "alice" || got.IdempotencyKey != "key-1" {
		t.Fatalf("identity must come from the verified token: %+v", got)
	}
}

func TestZeroPolicyDeniesEveryone(t *testing.T) {
	called := false
	h := guard(fakeVerifier{}, policy{}, func(http.ResponseWriter, *http.Request) error {
		called = true
		return nil
	})
	rec := send(t, h, apiCall{method: "GET", path: "/anything", token: "alice"})
	if called || rec.Code != http.StatusInternalServerError {
		t.Fatalf("zero policy: called=%v status=%d", called, rec.Code)
	}
}

func TestRequestBodies(t *testing.T) {
	h := newTestServer(&fakeOrders{}).srv.Handler
	tests := []struct {
		name, body string
		want       int
		reason     string
	}{
		{"too large", `{"items":[` + strings.Repeat(`{"sku":"A","quantity":1},`, 20) + `]}`, http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE"},
		{"unknown field", `{"items":[],"coupon":"FREE"}`, http.StatusBadRequest, "INVALID_JSON"},
		{"two values", validBody + validBody, http.StatusBadRequest, "INVALID_JSON"},
		{"not json", `items=A`, http.StatusBadRequest, "INVALID_JSON"},
	}
	for _, tt := range tests {
		rec := send(t, h, apiCall{method: "POST", path: "/v1/orders", token: "alice", body: tt.body})
		if rec.Code != tt.want || errorOf(t, rec).Reason != tt.reason {
			t.Errorf("%s: got %d %s", tt.name, rec.Code, rec.Body)
		}
	}
}

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		code    int
		reason  string
		message string
	}{
		{"invalid", errs.New(errs.Invalid, "INVALID_SKU", "sku is invalid"), 400, "INVALID_SKU", "sku is invalid"},
		{"precondition", errs.New(errs.FailedPrecondition, "INVALID_STATUS_TRANSITION", "cannot cancel"), 400, "INVALID_STATUS_TRANSITION", "cannot cancel"},
		{"not found", errs.New(errs.NotFound, "ORDER_NOT_FOUND", "order not found"), 404, "ORDER_NOT_FOUND", "order not found"},
		{"conflict", fmt.Errorf("%w: %w", errs.ErrConflict, errors.New("SQLSTATE 55P03")), 409, "CONCURRENT_UPDATE", errs.ErrConflict.Error()},
		{"unavailable", fmt.Errorf("%w: %w", errs.ErrUnavailable, errors.New("SQLSTATE 57014")), 503, "UNAVAILABLE", errs.ErrUnavailable.Error()},
		{"limit", errs.New(errs.ResourceExhausted, "TOO_MANY_STREAMS", "too many open streams"), 429, "TOO_MANY_STREAMS", "too many open streams"},
		{"internal kind", errs.New(errs.Internal, "CORRUPT_ORDER", "stored order is invalid"), 500, "", "internal error"},
		{"unknown", errors.New("dial 10.0.0.7:5432: password authentication failed"), 500, "", "internal error"},
		{"canceled", context.Canceled, 499, "", "request canceled"},
		{"deadline", fmt.Errorf("query: %w", context.DeadlineExceeded), 504, "", "deadline exceeded"},
	}
	logs := captureLogs(t)
	orders := &fakeOrders{}
	h := newTestServer(orders).srv.Handler
	for _, tt := range tests {
		orders.err = tt.err
		rec := send(t, h, apiCall{method: "POST", path: "/v1/orders/o-123/cancel", token: "alice"})
		got := errorOf(t, rec)
		if rec.Code != tt.code || got.Reason != tt.reason || got.Message != tt.message {
			t.Errorf("%s: got %d %+v", tt.name, rec.Code, got)
		}
	}
	out := logs.String()
	if !strings.Contains(out, "password authentication failed") {
		t.Fatal("server errors must be logged with their text")
	}
	if !strings.Contains(out, `"route":"POST /v1/orders/{id}/cancel"`) || strings.Contains(out, "o-123") {
		t.Fatal("logs must name the route pattern, not the path with its IDs")
	}
}

func TestPanicBecomesInternalAndLogsTheStack(t *testing.T) {
	logs := captureLogs(t)
	h := newTestServer(&fakeOrders{panic: "card 4111-1111-1111-1111 declined"}).srv.Handler
	rec := send(t, h, apiCall{method: "GET", path: "/v1/orders/o1", token: "alice"})
	if rec.Code != http.StatusInternalServerError || errorOf(t, rec).Message != "internal error" {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	out := logs.String()
	if !strings.Contains(out, `"stack":"goroutine`) || strings.Contains(out, "4111") {
		t.Fatalf("want the stack and not the panic value: %s", out)
	}
}

func TestRequestDeadline(t *testing.T) {
	orders := &fakeOrders{}
	h := newTestServer(orders).srv.Handler
	tests := []struct {
		name   string
		caller time.Duration // the deadline already on the request
		limit  time.Duration // the handler's deadline must be closer than this
	}{
		{"capped at the request budget", time.Hour, testConfig.RequestTimeout + 500*time.Millisecond},
		{"an earlier deadline wins", 300 * time.Millisecond, 800 * time.Millisecond},
	}
	for _, tt := range tests {
		ctx, cancel := context.WithTimeout(t.Context(), tt.caller)
		req := httptest.NewRequestWithContext(ctx, "GET", "/v1/orders/o1", nil)
		req.Header.Set("Authorization", "Bearer alice")
		sent := time.Now()
		h.ServeHTTP(httptest.NewRecorder(), req)
		cancel()
		if got := orders.deadline.Sub(sent); got <= 0 || got >= tt.limit {
			t.Errorf("%s: handler deadline %v after the request, want under %v", tt.name, got, tt.limit)
		}
	}
}

func TestRoutes(t *testing.T) {
	h := newTestServer(&fakeOrders{}).srv.Handler
	rec := send(t, h, apiCall{method: "GET", path: "/v1/orders/o1", token: "reader"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[{"sku":"A","quantity":2}]`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if rec := send(t, h, apiCall{method: "PUT", path: "/v1/orders", token: "alice"}); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method: %d", rec.Code)
	}
	if rec := send(t, h, apiCall{method: "GET", path: "/v1/refunds", token: "alice"}); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route: %d", rec.Code)
	}
}

func TestReadinessFollowsTheServer(t *testing.T) {
	s := NewServer(testConfig, configs.Shutdown{DrainDelay: 300 * time.Millisecond, Timeout: time.Second}, fakeVerifier{}, &fakeOrders{})
	if rec := send(t, s.srv.Handler, apiCall{method: "GET", path: "/readyz"}); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready before serving: %d", rec.Code)
	}
	var lc net.ListenConfig
	lis, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, lis) }()
	url := "http://" + lis.Addr().String() + "/readyz"
	waitFor(t, url, http.StatusNoContent)
	cancel()
	waitFor(t, url, http.StatusServiceUnavailable) // draining, still answering
	if err := <-done; err != nil {
		t.Fatalf("serve: %v", err)
	}
}

func waitFor(t *testing.T, url string, want int) {
	t.Helper()
	deadline := time.Now().Add(250 * time.Millisecond)
	for {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == want {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never returned %d", url, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
