package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/acme/links/internal/links"
)

type memStore struct {
	mu    sync.Mutex
	links map[string]links.Link
}

func (m *memStore) Create(_ context.Context, l links.Link) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.links[l.Code]; ok {
		return links.ErrCodeTaken
	}
	m.links[l.Code] = l
	return nil
}

func (m *memStore) Get(_ context.Context, code string) (links.Link, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.links[code]
	if !ok {
		return links.Link{}, links.ErrNotFound
	}
	return l, nil
}

const testKey = "partner-key-0123456789"

func newTestServer(t *testing.T) (*Server, *memStore) {
	t.Helper()
	store := &memStore{links: map[string]links.Link{}}
	s := New(store, map[string]string{testKey: "acme"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	s.newCode = func() string { return "abcd2345" }
	return s, store
}

func TestCreateAndFollow(t *testing.T) {
	s, store := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/v1/links", strings.NewReader(`{"url":"https://example.com/a"}`))
	req.Header.Set("X-API-Key", testKey)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if got := store.links["abcd2345"].Partner; got != "acme" {
		t.Fatalf("partner = %q", got)
	}

	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/abcd2345", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://example.com/a" {
		t.Fatalf("follow: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestCreateRequiresAKnownKey(t *testing.T) {
	s, _ := newTestServer(t)
	for _, key := range []string{"", "wrong-key-0123456789"} {
		req := httptest.NewRequest(http.MethodPost, "/v1/links", strings.NewReader(`{"url":"https://example.com"}`))
		req.Header.Set("X-API-Key", key)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("key %q: %d", key, rec.Code)
		}
	}
}

func TestCreateRejectsBadURLs(t *testing.T) {
	s, _ := newTestServer(t)
	for _, body := range []string{`{"url":"ftp://x"}`, `{"url":"/relative"}`, `not json`, `{"url":"https://` + strings.Repeat("a", 3000) + `"}`} {
		req := httptest.NewRequest(http.MethodPost, "/v1/links", strings.NewReader(body))
		req.Header.Set("X-API-Key", testKey)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%.30s: %d", body, rec.Code)
		}
		var e map[string]string
		if err := json.NewDecoder(rec.Body).Decode(&e); err != nil || e["error"] == "" {
			t.Errorf("%.30s: error body %v", body, err)
		}
	}
}

func TestUnknownCodeIsNotFound(t *testing.T) {
	s, _ := newTestServer(t)
	for _, path := range []string{"/zzzzzzzz", "/short", "/UPPERCAS"} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}
