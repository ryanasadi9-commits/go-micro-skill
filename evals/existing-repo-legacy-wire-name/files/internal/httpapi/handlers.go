// Package httpapi serves the consignment API that partners and the
// warehouse scanners call. The gateway authenticates callers and sets
// X-Tenant-ID.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/acme/shipping/internal/consignment"
)

// NewHandler returns the API's routes.
func NewHandler(svc *consignment.Service) http.Handler {
	h := handler{svc: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/consignments", h.book)
	mux.HandleFunc("GET /v1/consignments/{id}", h.get)
	mux.HandleFunc("POST /v1/consignments/{id}/pickup", h.pickUp)
	return mux
}

type handler struct {
	svc *consignment.Service
}

type bookRequest struct {
	Reference string `json:"reference"`
	Address   string `json:"address"`
}

// consignmentJSON is the published shape of a consignment.
type consignmentJSON struct {
	ConsignmentID string     `json:"consignment_id"`
	Reference     string     `json:"reference"`
	Address       string     `json:"address"`
	Status        string     `json:"status"`
	BookedAt      time.Time  `json:"booked_at"`
	PickedUpAt    *time.Time `json:"picked_up_at,omitempty"`
}

func toJSON(c consignment.Consignment) consignmentJSON {
	out := consignmentJSON{ConsignmentID: c.ID, Reference: c.Reference, Address: c.Address, Status: string(c.Status), BookedAt: c.BookedAt}
	if !c.PickedUpAt.IsZero() {
		out.PickedUpAt = &c.PickedUpAt
	}
	return out
}

func (h handler) book(w http.ResponseWriter, r *http.Request) {
	var req bookRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "the body must be a JSON object")
		return
	}
	c, err := h.svc.Book(r.Header.Get("X-Tenant-ID"), req.Reference, req.Address)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toJSON(c))
}

func (h handler) get(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.Get(r.Header.Get("X-Tenant-ID"), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toJSON(c))
}

func (h handler) pickUp(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.PickUp(r.Header.Get("X-Tenant-ID"), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toJSON(c))
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, consignment.ErrInvalid):
		writeError(w, http.StatusBadRequest, "INVALID_CONSIGNMENT", err.Error())
	case errors.Is(err, consignment.ErrNotFound):
		writeError(w, http.StatusNotFound, "CONSIGNMENT_NOT_FOUND", err.Error())
	case errors.Is(err, consignment.ErrInvalidStatus):
		writeError(w, http.StatusConflict, "INVALID_STATUS", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
	}
}

func writeError(w http.ResponseWriter, status int, reason, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"reason": reason, "message": message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the client went away; nothing to do
}
