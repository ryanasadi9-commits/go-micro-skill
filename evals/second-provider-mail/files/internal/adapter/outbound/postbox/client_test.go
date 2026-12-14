package postbox

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/acme/receipts/configs"
	"github.com/acme/receipts/internal/domain"
)

// stub plays Postbox: it keeps idempotency keys, and fails or refuses when
// told to.
type stub struct {
	mu     sync.Mutex
	byKey  map[string]string
	sent   int
	status int // when set, every request answers it
	delay  time.Duration
}

func (s *stub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	time.Sleep(s.delay)
	if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" || r.Header.Get("Authorization") != "Bearer test-key" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status != 0 {
		w.WriteHeader(s.status)
		return
	}
	var m message
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil || m.To == "" || m.Template != "receipt" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	id, ok := s.byKey[key]
	if !ok {
		s.sent++
		id = "pbx-" + key
		s.byKey[key] = id
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(accepted{MessageID: id})
}

func newClient(t *testing.T, s *stub) *Client {
	t.Helper()
	s.byKey = map[string]string{}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	c, err := New(configs.Postbox{BaseURL: srv.URL, APIKey: "test-key", Timeout: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var receipt = domain.Receipt{TenantID: "acme", OrderID: "o-1", To: "ana@example.com", AmountMinor: 1999, Currency: "EUR"}

func TestARepeatedSendSendsOneEmail(t *testing.T) {
	s := &stub{}
	c := newClient(t, s)
	first, err := c.Send(t.Context(), receipt)
	if err != nil {
		t.Fatal(err)
	}
	again, err := c.Send(t.Context(), receipt)
	if err != nil || again != first || s.sent != 1 {
		t.Fatalf("got %q then %q (%v), sent %d", first, again, err, s.sent)
	}
}

func TestRefusalsAndOutagesAreClassified(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusUnprocessableEntity: domain.ErrMessageRejected,
		http.StatusBadRequest:          domain.ErrMessageRejected,
		http.StatusTooManyRequests:     domain.ErrProviderUnavailable,
		http.StatusServiceUnavailable:  domain.ErrProviderUnavailable,
	} {
		if _, err := newClient(t, &stub{status: status}).Send(t.Context(), receipt); !errors.Is(err, want) {
			t.Errorf("%d: got %v, want %v", status, err, want)
		}
	}
}

func TestASlowProviderIsUnavailable(t *testing.T) {
	if _, err := newClient(t, &stub{delay: time.Second}).Send(t.Context(), receipt); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Fatalf("got %v", err)
	}
}

func TestAWrongKeyIsInternal(t *testing.T) {
	s := &stub{}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	c, _ := New(configs.Postbox{BaseURL: srv.URL, APIKey: "wrong", Timeout: time.Second})
	_, err := c.Send(t.Context(), receipt)
	if err == nil || errors.Is(err, domain.ErrMessageRejected) || errors.Is(err, domain.ErrProviderUnavailable) {
		t.Fatalf("got %v", err)
	}
}
