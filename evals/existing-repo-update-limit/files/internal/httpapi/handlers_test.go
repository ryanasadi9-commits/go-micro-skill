package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/acme/wishlists/internal/wishlist"
)

func do(t *testing.T, h http.Handler, method, target, tenant, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("X-Tenant-ID", tenant)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%s %s: %v: %s", method, target, err, rec.Body)
	}
	return rec.Code, got
}

func TestAddItemThenGetWishlist(t *testing.T) {
	h := NewHandler(wishlist.NewStore())
	if code, _ := do(t, h, "POST", "/v1/wishlists/w1/items", "acme", `{"sku": "BOOK-42", "note": "for Ana"}`); code != http.StatusOK {
		t.Fatalf("add: %d", code)
	}
	code, got := do(t, h, "GET", "/v1/wishlists/w1", "acme", "")
	if code != http.StatusOK || len(got["items"].([]any)) != 1 {
		t.Fatalf("get: %d %v", code, got)
	}
}

func TestOtherTenantsSeeNothing(t *testing.T) {
	h := NewHandler(wishlist.NewStore())
	do(t, h, "POST", "/v1/wishlists/w1/items", "acme", `{"sku": "BOOK-42"}`)
	if code, _ := do(t, h, "GET", "/v1/wishlists/w1", "globex", ""); code != http.StatusNotFound {
		t.Fatalf("got %d", code)
	}
}

func TestAFullWishlistRefusesAnotherItem(t *testing.T) {
	h := NewHandler(wishlist.NewStore())
	for i := range wishlist.MaxItems {
		if code, _ := do(t, h, "POST", "/v1/wishlists/w1/items", "acme", fmt.Sprintf(`{"sku": "SKU-%d"}`, i)); code != http.StatusOK {
			t.Fatalf("item %d: %d", i, code)
		}
	}
	code, got := do(t, h, "POST", "/v1/wishlists/w1/items", "acme", `{"sku": "ONE-MORE"}`)
	want := map[string]any{"reason": "WISHLIST_FULL", "message": "too many items"}
	if detail, _ := got["error"].(map[string]any); code != http.StatusConflict || fmt.Sprint(detail) != fmt.Sprint(want) {
		t.Fatalf("got %d %v", code, got)
	}
}

func TestBadItemsAreRefused(t *testing.T) {
	h := NewHandler(wishlist.NewStore())
	for _, tc := range []struct{ body, reason string }{
		{`{"sku": ""}`, "INVALID_SKU"},
		{`{"sku": "has space"}`, "INVALID_SKU"},
		{fmt.Sprintf(`{"sku": "BOOK-42", "note": %q}`, strings.Repeat("x", wishlist.MaxNoteRunes+1)), "NOTE_TOO_LONG"},
		{`{"sku": "BOOK-42", "colour": "red"}`, "INVALID_BODY"},
	} {
		code, got := do(t, h, "POST", "/v1/wishlists/w1/items", "acme", tc.body)
		if detail, _ := got["error"].(map[string]any); code != http.StatusBadRequest || detail["reason"] != tc.reason {
			t.Errorf("%s: got %d %v", tc.body, code, got)
		}
	}
}
