package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/acme/shipping/internal/consignment"
)

type recorder struct {
	mu     sync.Mutex
	events []consignment.Event
}

func (r *recorder) Publish(e consignment.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

func call(t *testing.T, h http.Handler, method, target, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("X-Tenant-ID", "acme")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	return rec.Code, got
}

func TestBookPickUpAndRead(t *testing.T) {
	pub := &recorder{}
	h := NewHandler(consignment.NewService(func() time.Time { return time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC) }, pub))
	code, booked := call(t, h, "POST", "/v1/consignments", `{"reference": "ORD-881", "address": "Rua Augusta 12, Lisboa"}`)
	if code != http.StatusCreated || booked["status"] != "BOOKED" {
		t.Fatalf("book: %d %v", code, booked)
	}
	id := booked["consignment_id"].(string)
	for range 2 { // a scanner may send the pickup twice
		if code, got := call(t, h, "POST", "/v1/consignments/"+id+"/pickup", ""); code != http.StatusOK || got["status"] != "IN_TRANSIT" {
			t.Fatalf("pickup: %d %v", code, got)
		}
	}
	if code, got := call(t, h, "GET", "/v1/consignments/"+id, ""); code != http.StatusOK || got["picked_up_at"] != "2026-05-04T09:00:00Z" {
		t.Fatalf("get: %d %v", code, got)
	}
	var types []string
	for _, e := range pub.events {
		types = append(types, e.Type)
	}
	if got := strings.Join(types, ","); got != "consignment.booked,consignment.picked_up" {
		t.Errorf("events: %s", got)
	}
}

func TestUnknownConsignment(t *testing.T) {
	h := NewHandler(consignment.NewService(time.Now, &recorder{}))
	if code, got := call(t, h, "GET", "/v1/consignments/csg_nope", ""); code != http.StatusNotFound || got["error"].(map[string]any)["reason"] != "CONSIGNMENT_NOT_FOUND" {
		t.Fatalf("got %d %v", code, got)
	}
}
