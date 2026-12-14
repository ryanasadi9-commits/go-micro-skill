package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/acme/catalogsearch/internal/search"
)

func catalog(t *testing.T, n int) *search.Index {
	t.Helper()
	var b strings.Builder
	b.WriteString("[")
	for i := range n {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"sku": "SKU-%03d", "title": "Lamp %d", "brand": "Lumo"}`, i, i)
	}
	b.WriteString("]")
	ix, err := search.Load(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

func get(t *testing.T, h http.Handler, target string) (int, searchResponse) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
	var resp searchResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	return rec.Code, resp
}

func TestSearchReturnsTheDefaultPageSize(t *testing.T) {
	code, resp := get(t, NewHandler(catalog(t, 150)), "/v1/products?q=lamp")
	if code != http.StatusOK || len(resp.Products) != 20 || resp.NextOffset == nil || *resp.NextOffset != 20 {
		t.Fatalf("got %d, %d products, next %v", code, len(resp.Products), resp.NextOffset)
	}
}

func TestSearchPagesThroughResults(t *testing.T) {
	h := NewHandler(catalog(t, 30))
	_, resp := get(t, h, "/v1/products?q=lamp&page_size=25&offset=25")
	if len(resp.Products) != 5 || resp.NextOffset != nil || resp.Products[0].SKU != "SKU-025" {
		t.Fatalf("got %+v", resp)
	}
}

func TestSearchRefusesBadPageSizes(t *testing.T) {
	h := NewHandler(catalog(t, 1))
	for _, target := range []string{"/v1/products?page_size=0", "/v1/products?page_size=101", "/v1/products?page_size=x", "/v1/products?offset=-1"} {
		if code, _ := get(t, h, target); code != http.StatusBadRequest {
			t.Errorf("%s: got %d", target, code)
		}
	}
}
