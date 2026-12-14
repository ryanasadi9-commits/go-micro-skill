package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/acme/subscriptions/internal/billing"
)

var start = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

func call(t *testing.T, h http.Handler, method, target, body string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, strings.NewReader(body)))
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	return rec.Code, got
}

func TestTheMembershipAPIKeepsItsShape(t *testing.T) {
	h := NewHandler(billing.NewBillingStore(func() time.Time { return start }))
	code, created := call(t, h, "POST", "/v1/memberships", `{"user_id": "u-7", "plan": "pro-monthly"}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, created)
	}
	id, _ := created["membership_id"].(string)
	for _, field := range []string{"membership_id", "user_id", "plan", "amount", "status", "renews_at"} {
		if _, ok := created[field]; !ok {
			t.Errorf("the response lacks %s: %v", field, created)
		}
	}
	if created["amount"] != 2900.0 || created["status"] != "active" || created["renews_at"] != "2026-03-31T12:00:00Z" {
		t.Errorf("got %v", created)
	}
	if code, got := call(t, h, "GET", "/v1/memberships/"+id, ""); code != http.StatusOK || got["membership_id"] != id {
		t.Errorf("get: %d %v", code, got)
	}
	if code, got := call(t, h, "DELETE", "/v1/memberships/"+id, ""); code != http.StatusOK || got["status"] != "canceled" {
		t.Errorf("delete: %d %v", code, got)
	}
	if code, got := call(t, h, "GET", "/v1/memberships/"+id, ""); code != http.StatusOK || got["status"] != "canceled" {
		t.Errorf("a canceled membership stays readable: %d %v", code, got)
	}
}

func TestErrorsHaveReasons(t *testing.T) {
	h := NewHandler(billing.NewBillingStore(time.Now))
	if _, got := call(t, h, "POST", "/v1/memberships", `{"user_id": "u-7", "plan": "gold"}`); got["error"].(map[string]any)["reason"] != "UNKNOWN_PLAN" {
		t.Errorf("got %v", got)
	}
	if code, got := call(t, h, "GET", "/v1/memberships/sub_nope", ""); code != http.StatusNotFound || got["error"].(map[string]any)["reason"] != "MEMBERSHIP_NOT_FOUND" {
		t.Errorf("got %d %v", code, got)
	}
}

func TestRenewalMovesOnlyDueActiveSubscriptions(t *testing.T) {
	now := start
	store := billing.NewBillingStore(func() time.Time { return now })
	a, _ := store.CreateSub("u-1", "basic-monthly")
	b, _ := store.CreateSub("u-2", "pro-yearly")
	c, _ := store.CreateSub("u-3", "basic-monthly")
	if _, err := store.DeleteMembership(c.Id); err != nil {
		t.Fatal(err)
	}
	now = start.Add(31 * 24 * time.Hour)
	if n := store.ProcessData(); n != 1 {
		t.Fatalf("renewed %d, want 1", n)
	}
	got, _ := store.GetPlan(a.Id)
	if want := start.Add(60 * 24 * time.Hour); !got.RenewsAt.Equal(want) {
		t.Errorf("a renews at %v, want %v", got.RenewsAt, want)
	}
	if got, _ := store.GetPlan(b.Id); !got.RenewsAt.Equal(b.RenewsAt) {
		t.Errorf("b was not due")
	}
}
