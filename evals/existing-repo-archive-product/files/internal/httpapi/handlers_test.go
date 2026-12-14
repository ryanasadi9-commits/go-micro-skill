package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/acme/catalog/internal/catalog"
)

var fixed = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

func newAPI() *Handler { return New(catalog.NewStore(func() time.Time { return fixed })) }

func do(t *testing.T, h http.Handler, tenant, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if tenant != "" {
		req.Header.Set("X-Tenant-ID", tenant)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: response is not JSON: %q", method, path, rec.Body.String())
	}
	return rec.Code, out
}

func TestCreateAndGet(t *testing.T) {
	h := newAPI()
	code, p := do(t, h, "t1", "POST", "/v1/products", `{"id":"mug-1","name":"Mug","price_cents":1200}`)
	if code != http.StatusCreated || p["created_at"] != "2026-03-01T12:00:00Z" {
		t.Fatalf("create: %d %v", code, p)
	}
	if code, p := do(t, h, "t1", "GET", "/v1/products/mug-1", ""); code != http.StatusOK || p["name"] != "Mug" {
		t.Fatalf("get: %d %v", code, p)
	}
}

func TestErrors(t *testing.T) {
	h := newAPI()
	do(t, h, "t1", "POST", "/v1/products", `{"id":"mug-1","name":"Mug","price_cents":1200}`)
	tests := []struct {
		name, tenant, method, path, body string
		want                             int
	}{
		{"no tenant", "", "GET", "/v1/products", "", http.StatusUnauthorized},
		{"bad JSON", "t1", "POST", "/v1/products", `{`, http.StatusBadRequest},
		{"bad ID", "t1", "POST", "/v1/products", `{"id":"Mug 1","name":"Mug"}`, http.StatusBadRequest},
		{"taken ID", "t1", "POST", "/v1/products", `{"id":"mug-1","name":"Mug"}`, http.StatusConflict},
		{"negative price", "t1", "PUT", "/v1/products/mug-1/price", `{"price_cents":-1}`, http.StatusBadRequest},
		{"unknown product", "t1", "GET", "/v1/products/cup-1", "", http.StatusNotFound},
		{"other tenant", "t2", "GET", "/v1/products/mug-1", "", http.StatusNotFound},
	}
	for _, tt := range tests {
		code, body := do(t, h, tt.tenant, tt.method, tt.path, tt.body)
		if code != tt.want || body["error"] == nil {
			t.Errorf("%s: got %d %v, want %d with an error", tt.name, code, body, tt.want)
		}
	}
}

func TestListIsOrderedAndScoped(t *testing.T) {
	h := newAPI()
	do(t, h, "t1", "POST", "/v1/products", `{"id":"b","name":"B"}`)
	do(t, h, "t1", "POST", "/v1/products", `{"id":"a","name":"A"}`)
	do(t, h, "t2", "POST", "/v1/products", `{"id":"c","name":"C"}`)
	_, out := do(t, h, "t1", "GET", "/v1/products", "")
	list := out["products"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["id"] != "a" {
		t.Fatalf("got %v", list)
	}
}

func TestUpdatePrice(t *testing.T) {
	h := New(catalog.NewStore(func() time.Time { return fixed }))
	do(t, h, "t1", "POST", "/v1/products", `{"id":"mug-1","name":"Mug","price_cents":1200}`)
	code, p := do(t, h, "t1", "PUT", "/v1/products/mug-1/price", `{"price_cents":900}`)
	if code != http.StatusOK || p["price_cents"] != float64(900) {
		t.Fatalf("got %d %v", code, p)
	}
}
