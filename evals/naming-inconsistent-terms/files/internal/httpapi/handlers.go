// Package httpapi serves the membership API that the mobile apps call.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/acme/subscriptions/internal/billing"
)

// NewHandler returns the API's routes.
func NewHandler(store *billing.BillingStore) http.Handler {
	h := handler{store: store}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/memberships", h.create)
	mux.HandleFunc("GET /v1/memberships/{id}", h.get)
	mux.HandleFunc("DELETE /v1/memberships/{id}", h.delete)
	return mux
}

type handler struct {
	store *billing.BillingStore
}

type createRequest struct {
	UserID string `json:"user_id"`
	Plan   string `json:"plan"`
}

// membershipJSON is the published shape of a subscription.
type membershipJSON struct {
	MembershipID string    `json:"membership_id"`
	UserID       string    `json:"user_id"`
	Plan         string    `json:"plan"`
	Amount       int64     `json:"amount"`
	Status       string    `json:"status"`
	RenewsAt     time.Time `json:"renews_at"`
}

func toJSON(m billing.Membership) membershipJSON {
	return membershipJSON{MembershipID: m.Id, UserID: m.UserId, Plan: m.Plan, Amount: m.Amount, Status: m.Status, RenewsAt: m.RenewsAt}
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil || req.UserID == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "the body must name a user_id and a plan")
		return
	}
	sub, err := h.store.CreateSub(req.UserID, req.Plan)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toJSON(sub))
}

func (h handler) get(w http.ResponseWriter, r *http.Request) {
	sub, err := h.store.GetPlan(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toJSON(sub))
}

func (h handler) delete(w http.ResponseWriter, r *http.Request) {
	sub, err := h.store.DeleteMembership(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toJSON(sub))
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, billing.ErrUnknownPlan):
		writeError(w, http.StatusBadRequest, "UNKNOWN_PLAN", "no such plan")
	case errors.Is(err, billing.ErrNotFound):
		writeError(w, http.StatusNotFound, "MEMBERSHIP_NOT_FOUND", "membership not found")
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
