// Package httpapi serves the links API.
package httpapi

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/acme/links/internal/links"
)

const maxBodyBytes = 4 << 10

// Server handles the links routes.
type Server struct {
	store    links.Store
	partners map[string]string // API key -> partner name
	logger   *slog.Logger
	now      func() time.Time
	newCode  func() string
	mux      *http.ServeMux
}

// New returns the HTTP handler. partners maps API keys to partner names.
func New(store links.Store, partners map[string]string, logger *slog.Logger) *Server {
	s := &Server{store: store, partners: partners, logger: logger, now: time.Now, newCode: newCode, mux: http.NewServeMux()}
	s.mux.HandleFunc("POST /v1/links", s.createLink)
	s.mux.HandleFunc("GET /{code}", s.follow)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// ParseKeys reads API_KEYS: comma-separated partner:key pairs.
func ParseKeys(raw string) (map[string]string, error) {
	keys := map[string]string{}
	for _, pair := range strings.Split(raw, ",") {
		if pair = strings.TrimSpace(pair); pair == "" {
			continue
		}
		partner, key, ok := strings.Cut(pair, ":")
		if !ok || partner == "" || len(key) < 16 {
			return nil, fmt.Errorf("API_KEYS entry %q must be partner:key with a key of at least 16 characters", partner)
		}
		keys[key] = partner
	}
	return keys, nil
}

// partner returns the partner that owns the request's API key.
func (s *Server) partner(r *http.Request) (string, bool) {
	given := r.Header.Get("X-API-Key")
	for key, partner := range s.partners {
		if subtle.ConstantTimeCompare([]byte(given), []byte(key)) == 1 {
			return partner, true
		}
	}
	return "", false
}

func (s *Server) createLink(w http.ResponseWriter, r *http.Request) {
	partner, ok := s.partner(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing or unknown API key")
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "body must be JSON with a url")
		return
	}
	if !links.ValidURL(req.URL) {
		writeError(w, http.StatusBadRequest, links.ErrInvalidURL.Error())
		return
	}
	l := links.Link{Code: s.newCode(), URL: req.URL, Partner: partner, CreatedAt: s.now().UTC()}
	if err := s.store.Create(r.Context(), l); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"code": l.Code, "url": l.URL})
}

func (s *Server) follow(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if !validCode(code) {
		writeError(w, http.StatusNotFound, links.ErrNotFound.Error())
		return
	}
	l, err := s.store.Get(r.Context(), code)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, l.URL, http.StatusFound)
}

// fail maps store errors to responses. Unknown errors are logged and hidden.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, links.ErrNotFound):
		writeError(w, http.StatusNotFound, links.ErrNotFound.Error())
	case errors.Is(err, links.ErrCodeTaken):
		writeError(w, http.StatusServiceUnavailable, "try again")
	default:
		s.logger.ErrorContext(r.Context(), "request failed", "route", r.Pattern, "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the client may be gone
}

const codeAlphabet = "abcdefghijkmnpqrstuvwxyz23456789"

func newCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(b)
}

func validCode(code string) bool {
	if len(code) != 8 {
		return false
	}
	for i := 0; i < len(code); i++ {
		if !strings.ContainsRune(codeAlphabet, rune(code[i])) {
			return false
		}
	}
	return true
}
