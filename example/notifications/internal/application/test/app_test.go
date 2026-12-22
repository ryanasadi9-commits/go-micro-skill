package application_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/yourorg/notifications/internal/application"

	"github.com/yourorg/notifications/pkg/natstest"
)

// overloadedProvider honors idempotency keys and fails each key's first request.
type overloadedProvider struct {
	mu             sync.Mutex
	requests       int
	messageIDByKey map[string]string
	failed         map[string]bool
}

func (p *overloadedProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests++
	key := r.Header.Get("Idempotency-Key")
	if r.Header.Get("Authorization") != "Bearer test-key" || key == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if !p.failed[key] {
		p.failed[key] = true
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if _, ok := p.messageIDByKey[key]; !ok {
		p.messageIDByKey[key] = "msg-" + key
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"id": p.messageIDByKey[key]})
}

func (p *overloadedProvider) counts() (requests, sent int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.requests, len(p.messageIDByKey)
}

func TestEventIsDeliveredOnceThroughRetryAndRepublish(t *testing.T) {
	ns := natstest.Start(t)
	_, js := ns.Connect(t)
	natstest.Stream(t, js, "NOTIFICATIONS", "notifications.requested")
	natstest.Stream(t, js, "NOTIFICATIONS_DEAD", "notifications.dead")
	mail := &overloadedProvider{messageIDByKey: map[string]string{}, failed: map[string]bool{}}
	api := httptest.NewServer(mail)
	defer api.Close()
	for k, v := range map[string]string{
		"NATS_URL": ns.ClientURL(), "MAIL_BASE_URL": api.URL, "MAIL_API_KEY": "test-key",
		"MAIL_TIMEOUT": "500ms", "CONSUMER_HANDLE_TIMEOUT": "1s", "CONSUMER_ACK_WAIT": "3s", "DELIVERY_LEASE": "2s",
		"CONSUMER_RETRY_BASE": "10ms", "CONSUMER_RETRY_MAX": "50ms", "DELIVERY_REPLICAS": "1",
	} {
		t.Setenv(k, v)
	}

	ctx, cancel := context.WithCancel(t.Context())
	app, err := application.New(ctx)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- app.Run(ctx) }()

	event := []byte(`{"tenant_id":"t1","event_id":"evt-1","to":"ana@example.com","template":"order_shipped"}`)
	if _, err := js.Publish(t.Context(), "notifications.requested", event); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, sent := mail.counts(); return sent == 1 })
	// The producer publishes the same event again, as an outbox relay may.
	if _, err := js.Publish(t.Context(), "notifications.requested", event); err != nil {
		t.Fatal(err)
	}
	stream, err := js.Stream(t.Context(), "NOTIFICATIONS")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { info, err := stream.Info(t.Context()); return err == nil && info.State.Msgs == 0 })
	if requests, sent := mail.counts(); requests != 2 || sent != 1 {
		t.Fatalf("%d requests and %d messages, want a retry and no second message", requests, sent)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestStartupFailsWithoutTheBroker(t *testing.T) {
	t.Setenv("NATS_URL", "nats://127.0.0.1:1")
	t.Setenv("MAIL_BASE_URL", "https://mail.example.com")
	t.Setenv("MAIL_API_KEY", "test-key")
	if _, err := application.New(t.Context()); err == nil {
		t.Fatal("New succeeded without a broker")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached in 5s")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
