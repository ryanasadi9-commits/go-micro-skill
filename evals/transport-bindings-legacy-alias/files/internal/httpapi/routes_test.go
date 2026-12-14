package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/orders/internal/commands"
)

type fakeOrders struct{ last any }

func (f *fakeOrders) PlaceOrder(_ context.Context, c commands.PlaceOrder) (commands.Outcome, error) {
	f.last = c
	return commands.Outcome{OrderID: "o1", Status: "PLACED"}, nil
}

func (f *fakeOrders) CancelOrder(_ context.Context, c commands.CancelOrder) (commands.Outcome, error) {
	f.last = c
	return commands.Outcome{OrderID: c.OrderID, Status: "CANCELLED"}, nil
}

func (f *fakeOrders) GetOrder(_ context.Context, c commands.GetOrder) (commands.Outcome, error) {
	f.last = c
	return commands.Outcome{OrderID: c.OrderID, Status: "PLACED"}, nil
}

func (f *fakeOrders) MarkOrderPaid(_ context.Context, c commands.MarkOrderPaid) (commands.Outcome, error) {
	f.last = c
	return commands.Outcome{OrderID: c.OrderID, Status: "PAID"}, nil
}

func TestCancelNeedsAKey(t *testing.T) {
	f := &fakeOrders{}
	rec := httptest.NewRecorder()
	Handler(f).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/orders/o1/cancel", nil))
	if rec.Code != http.StatusBadRequest || f.last != nil {
		t.Fatalf("got %d and %v, want 400 and no call", rec.Code, f.last)
	}
}

func TestCancelCancels(t *testing.T) {
	f := &fakeOrders{}
	req := httptest.NewRequest(http.MethodPost, "/v1/orders/o1/cancel", nil)
	req.Header.Set("Idempotency-Key", "k1")
	req.Header.Set("X-Customer-ID", "alice")
	rec := httptest.NewRecorder()
	Handler(f).ServeHTTP(rec, req)
	want := commands.CancelOrder{CustomerID: "alice", OrderID: "o1", IdempotencyKey: "k1"}
	if rec.Code != http.StatusOK || f.last != want || !strings.Contains(rec.Body.String(), `"CANCELLED"`) {
		t.Fatalf("got %d %s and %v", rec.Code, rec.Body, f.last)
	}
}
