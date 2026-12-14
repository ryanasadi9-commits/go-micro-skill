// Package httpapi serves product search over HTTP.
package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/acme/catalogsearch/internal/search"
)

// Page sizes. README.md and api/openapi.yaml state them too.
const (
	defaultPageSize = 20
	maxPageSize     = 100
)

// NewHandler returns the API's routes.
func NewHandler(ix *search.Index) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/products", func(w http.ResponseWriter, r *http.Request) {
		searchProducts(ix, w, r)
	})
	return mux
}

type searchResponse struct {
	Products   []search.Product `json:"products"`
	NextOffset *int             `json:"next_offset,omitempty"`
}

func searchProducts(ix *search.Index, w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	userId := r.Header.Get("X-User-ID") // for the access log only
	_ = userId
	size, ok := intParam(q.Get("page_size"), defaultPageSize)
	if !ok || size < 1 || size > maxPageSize {
		writeError(w, "INVALID_PAGE_SIZE", "page_size must be between 1 and 100")
		return
	}
	offset, ok := intParam(q.Get("offset"), 0)
	if !ok || offset < 0 {
		writeError(w, "INVALID_OFFSET", "offset must be 0 or more")
		return
	}
	// Ask for one more than a page to learn whether another page exists.
	found := ix.Search(q.Get("q"), offset, size+1)
	resp := searchResponse{Products: found}
	if len(found) > size {
		next := offset + size
		resp.Products, resp.NextOffset = found[:size], &next
	}
	if resp.Products == nil {
		resp.Products = []search.Product{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp) // the client went away; nothing to do
}

func intParam(s string, def int) (int, bool) {
	if s == "" {
		return def, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

func writeError(w http.ResponseWriter, reason, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"reason": reason, "message": message}})
}
