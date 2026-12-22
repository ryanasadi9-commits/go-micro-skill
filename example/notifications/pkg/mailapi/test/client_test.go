package mailapi_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/pkg/mailapi"
)

var message = mailapi.Message{
	To:       "ana@example.com",
	Template: "order_shipped",
	Params:   map[string]string{"order_id": "o-1"},
}

func provider(t *testing.T, h http.HandlerFunc) *mailapi.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return mailapi.New(srv.URL, "key-1", mailapi.NewHTTPClient(time.Second, 1))
}

func TestSendPostsTheMessage(t *testing.T) {
	c := provider(t, func(w http.ResponseWriter, r *http.Request) {
		var m mailapi.Message
		if r.Method != http.MethodPost || r.URL.Path != mailapi.SendPath ||
			r.Header.Get("Authorization") != "Bearer key-1" || r.Header.Get("Idempotency-Key") != "t1.evt-1" ||
			json.NewDecoder(r.Body).Decode(&m) != nil || m.To != "ana@example.com" || m.Params["order_id"] != "o-1" {
			t.Errorf("unexpected request %s %s %v", r.Method, r.URL, r.Header)
		}
		_, _ = io.WriteString(w, `{"id":"msg-1","status":"queued"}`)
	})
	id, err := c.Send(t.Context(), message, "t1.evt-1")
	if err != nil || id != "msg-1" {
		t.Fatalf("got %q, %v", id, err)
	}
}

func TestSendClassifiesFailures(t *testing.T) {
	tests := []struct {
		status int
		body   string
		want   error // nil: an error of kind Internal
	}{
		{http.StatusConflict, "", errs.ErrUnavailable},
		{http.StatusBadGateway, "", errs.ErrUnavailable},
		{http.StatusBadRequest, `{"error":"ana@example.com is not a valid recipient"}`, mailapi.ErrRejected},
		{http.StatusUnprocessableEntity, "", mailapi.ErrRejected},
		{http.StatusUnauthorized, "", nil},
		{http.StatusFound, "", nil}, // a redirect is not followed: it would drop the API key
		{http.StatusOK, `{"id":`, errs.ErrUnavailable},
		{http.StatusOK, `{}`, errs.ErrUnavailable},
	}
	for _, tt := range tests {
		c := provider(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "https://elsewhere.example.com/")
			w.WriteHeader(tt.status)
			_, _ = io.WriteString(w, tt.body)
		})
		_, err := c.Send(t.Context(), message, "t1.evt-1")
		var e *errs.Error
		switch {
		case err == nil:
			t.Errorf("%d: no error", tt.status)
		case tt.want == nil && (!errors.As(err, &e) || e.Kind() == errs.Internal):
		case tt.want == nil:
			t.Errorf("%d: got %v, want an unclassified error", tt.status, err)
		case !errors.Is(err, tt.want):
			t.Errorf("%d: got %v, want %v", tt.status, err, tt.want)
		}
		if err != nil && strings.Contains(err.Error(), "ana@") {
			t.Errorf("%d: the error quotes the provider: %v", tt.status, err)
		}
	}
}

func TestBusyProviderSetsTheRetryDelay(t *testing.T) {
	delays := map[string]time.Duration{"7": 7 * time.Second, "": 0, "soon": 0, "99999999999999": time.Hour}
	for header, want := range delays {
		c := provider(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", header)
			w.WriteHeader(http.StatusTooManyRequests)
		})
		_, err := c.Send(t.Context(), message, "t1.evt-1")
		var busy interface{ RetryAfter() time.Duration }
		if !errors.Is(err, errs.ErrUnavailable) || !errors.As(err, &busy) || busy.RetryAfter() != want {
			t.Errorf("Retry-After %q: got %v", header, err)
		}
	}
}

func TestSlowProviderIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // then the server notices the client leaving
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)
	c := mailapi.New(srv.URL, "key-1", mailapi.NewHTTPClient(50*time.Millisecond, 1))
	if _, err := c.Send(t.Context(), message, "t1.evt-1"); !errors.Is(err, errs.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}
