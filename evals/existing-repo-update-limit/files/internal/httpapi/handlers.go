// Package httpapi serves the wishlist API over HTTP. The tenant comes from
// the X-Tenant-ID header, which the gateway sets after authenticating the
// caller.
package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/acme/wishlists/internal/wishlist"
)

// maxBodyBytes bounds a request body.
const maxBodyBytes = 16 << 10

// NewHandler returns the API's routes.
func NewHandler(store *wishlist.Store) http.Handler {
	h := handler{store: store}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/wishlists/{id}", h.getWishlist)
	mux.HandleFunc("POST /v1/wishlists/{id}/items", h.addItem)
	return mux
}

type handler struct {
	store *wishlist.Store
}

func (h handler) getWishlist(w http.ResponseWriter, r *http.Request) {
	wl, err := h.store.Get(r.Header.Get("X-Tenant-ID"), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wl)
}

func (h handler) addItem(w http.ResponseWriter, r *http.Request) {
	var item wishlist.Item
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&item); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: errorDetail{Reason: "INVALID_BODY", Message: "the body must be a JSON item"}})
		return
	}
	wl, err := h.store.AddItem(r.Header.Get("X-Tenant-ID"), r.PathValue("id"), item)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wl)
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// statusOf maps each business error to its HTTP status.
func statusOf(err error) int {
	switch {
	case errors.Is(err, wishlist.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, wishlist.ErrWishlistFull):
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}

func writeError(w http.ResponseWriter, err error) {
	var be *wishlist.Error
	if !errors.As(err, &be) {
		slog.Error("request failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: errorDetail{Reason: "INTERNAL", Message: "internal error"}})
		return
	}
	writeJSON(w, statusOf(err), errorBody{Error: errorDetail{Reason: be.Reason, Message: be.Message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the client went away; nothing to do
}
