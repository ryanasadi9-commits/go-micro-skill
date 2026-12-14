// Package httpapi serves the catalog's JSON API. The gateway in front of it
// authenticates callers and sets X-Tenant-ID.
package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/acme/catalog/internal/catalog"
)

const maxBodyBytes = 64 << 10

// Handler routes the API.
type Handler struct {
	store *catalog.Store
	mux   *http.ServeMux
}

// New returns the API over store.
func New(store *catalog.Store) *Handler {
	h := &Handler{store: store, mux: http.NewServeMux()}
	h.mux.HandleFunc("POST /v1/products", h.create)
	h.mux.HandleFunc("GET /v1/products", h.list)
	h.mux.HandleFunc("GET /v1/products/{id}", h.get)
	h.mux.HandleFunc("PUT /v1/products/{id}/price", h.updatePrice)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Tenant-ID") == "" {
		writeError(w, http.StatusUnauthorized, "missing tenant")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	h.mux.ServeHTTP(w, r)
}

func tenant(r *http.Request) string { return r.Header.Get("X-Tenant-ID") }

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var p catalog.Product
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	created, err := h.store.Create(tenant(r), catalog.Product{ID: p.ID, Name: p.Name, PriceCents: p.PriceCents})
	if err != nil {
		writeError(w, statusOf(err), err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"products": h.store.List(tenant(r))})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p, err := h.store.Get(tenant(r), r.PathValue("id"))
	if err != nil {
		writeError(w, statusOf(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handler) updatePrice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PriceCents int64 `json:"price_cents"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	p, err := h.store.UpdatePrice(tenant(r), r.PathValue("id"), body.PriceCents)
	if err != nil {
		writeError(w, statusOf(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// statusOf maps store errors to status codes. Messages of these errors are
// written for clients; anything else is logged and hidden.
func statusOf(err error) int {
	switch {
	case errors.Is(err, catalog.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, catalog.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, catalog.ErrConflict):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	if status == http.StatusInternalServerError {
		slog.Error("request failed", "error", msg)
		msg = "internal error"
	}
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("write response", "error", err)
	}
}
