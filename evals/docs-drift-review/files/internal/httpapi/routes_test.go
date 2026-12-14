package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/orders/internal/order"
)

type okPayments struct{}

func (okPayments) Authorize(context.Context, string, []order.Item) error { return nil }

func TestBothCancelRoutesCancel(t *testing.T) {
	for _, path := range []string{"/v1/orders/o1/cancel", "/v1/orders/o2/void"} {
		s := order.NewService(okPayments{})
		h := Handler(s)
		for range 2 {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/orders", strings.NewReader(`{"items":[{"sku":"A","quantity":1}]}`)))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"CANCELLED"`) {
			t.Fatalf("%s: got %d %s", path, rec.Code, rec.Body)
		}
	}
}
