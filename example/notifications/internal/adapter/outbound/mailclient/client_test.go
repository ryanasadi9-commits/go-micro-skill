package mailclient

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/internal/domain"
	"github.com/yourorg/notifications/internal/port/outbound/client"
	"github.com/yourorg/notifications/internal/port/outbound/client/clienttest"
)

func notification(t *testing.T) domain.Notification {
	t.Helper()
	n := domain.Notification{TenantID: "t1", EventID: "evt-1", To: "ana@example.com", Template: "order_shipped", Params: map[string]string{"order_id": "o-1"}}
	if err := n.Check(); err != nil {
		t.Fatal(err)
	}
	return n
}

func provider(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New("mail.example.com", srv.URL, "key-1", &http.Client{Timeout: time.Second})
}

func TestSendPostsTheMessage(t *testing.T) {
	c := provider(t, func(w http.ResponseWriter, r *http.Request) {
		var m message
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" ||
			r.Header.Get("Authorization") != "Bearer key-1" || r.Header.Get("Idempotency-Key") != "t1.evt-1" ||
			json.NewDecoder(r.Body).Decode(&m) != nil || m.To != "ana@example.com" || m.Params["order_id"] != "o-1" {
			t.Errorf("unexpected request %s %s %v", r.Method, r.URL, r.Header)
		}
		_, _ = io.WriteString(w, `{"id":"msg-1","status":"queued"}`)
	})
	id, err := c.Send(t.Context(), notification(t))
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
		{http.StatusBadRequest, `{"error":"ana@example.com is not a valid recipient"}`, domain.ErrMessageRejected},
		{http.StatusUnprocessableEntity, "", domain.ErrMessageRejected},
		{http.StatusUnauthorized, "", nil},
		{http.StatusFound, "", nil},
		{http.StatusOK, `{"id":`, errs.ErrUnavailable},
		{http.StatusOK, `{}`, errs.ErrUnavailable},
	}
	for _, tt := range tests {
		c := provider(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "https://elsewhere.example.com/")
			w.WriteHeader(tt.status)
			_, _ = io.WriteString(w, tt.body)
		})
		c.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		_, err := c.Send(t.Context(), notification(t))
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
	for header, want := range map[string]time.Duration{"7": 7 * time.Second, "": 0, "soon": 0, "99999999999999": time.Hour} {
		c := provider(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", header)
			w.WriteHeader(http.StatusTooManyRequests)
		})
		_, err := c.Send(t.Context(), notification(t))
		var busy interface{ RetryAfter() time.Duration }
		if !errors.Is(err, errs.ErrUnavailable) || !errors.As(err, &busy) || busy.RetryAfter() != want {
			t.Errorf("Retry-After %q: got %v", header, err)
		}
	}
}

func TestSlowProviderIsUnavailable(t *testing.T) {
	c := provider(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // then the server notices the client leaving
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	c.http.Timeout = 50 * time.Millisecond
	if _, err := c.Send(t.Context(), notification(t)); !errors.Is(err, errs.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

// stubProvider is the provider's API as its documentation describes it:
// it sends one message per idempotency key, and answers a repeated request
// with the first one's ID.
type stubProvider struct {
	mu             sync.Mutex
	messageIDByKey map[string]string
	refuse         bool
	failing        bool
}

func (p *stubProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := r.Header.Get("Idempotency-Key")
	switch {
	case r.Header.Get("Authorization") != "Bearer key-1" || key == "":
		w.WriteHeader(http.StatusUnauthorized)
		return
	case p.failing:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	case p.refuse:
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	if _, ok := p.messageIDByKey[key]; !ok {
		p.messageIDByKey[key] = "msg-" + key
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"id": p.messageIDByKey[key]})
}

func (p *stubProvider) Sent() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.messageIDByKey)
}

func (p *stubProvider) Refuse() { p.mu.Lock(); p.refuse = true; p.mu.Unlock() }
func (p *stubProvider) Fail()   { p.mu.Lock(); p.failing = true; p.mu.Unlock() }

func TestClientKeepsTheContract(t *testing.T) {
	clienttest.MailClient(t, func(t *testing.T) (client.MailClient, clienttest.Provider) {
		p := &stubProvider{messageIDByKey: map[string]string{}}
		srv := httptest.NewServer(p)
		t.Cleanup(srv.Close)
		return New("mail.example.com", srv.URL, "key-1", &http.Client{Timeout: time.Second}), p
	})
}
