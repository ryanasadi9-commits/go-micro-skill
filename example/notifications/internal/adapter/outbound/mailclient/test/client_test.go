package mailclient_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/yourorg/notifications/internal/adapter/outbound/mailclient"
	"github.com/yourorg/notifications/internal/domain"
	"github.com/yourorg/notifications/internal/port/outbound/client"
	"github.com/yourorg/notifications/internal/port/outbound/client/clienttest"
	"github.com/yourorg/notifications/pkg/mailapi"
)

func notification(t *testing.T) domain.Notification {
	t.Helper()
	n := domain.Notification{
		TenantID: "t1",
		EventID:  "evt-1",
		To:       "ana@example.com",
		Template: "order_shipped",
		Params:   map[string]string{"order_id": "o-1"},
	}
	if err := n.Check(); err != nil {
		t.Fatal(err)
	}
	return n
}

func newClient(baseURL string) *mailclient.Client {
	api := mailapi.New(baseURL, "key-1", mailapi.NewHTTPClient(time.Second, 1))
	return mailclient.New("mail.example.com", api)
}

func provider(t *testing.T, h http.HandlerFunc) *mailclient.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return newClient(srv.URL)
}

// The domain decides what a refusal means, so the adapter says it in the
// domain's terms.
func TestARefusedMessageIsTheDomainsError(t *testing.T) {
	c := provider(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnprocessableEntity) })
	if _, err := c.Send(t.Context(), notification(t)); !errors.Is(err, domain.ErrMessageRejected) {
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
		return newClient(srv.URL), p
	})
}
