// Package clienttest holds the contract of client.MailClient as a test
// suite. Every implementation runs it against its own stand-in for the
// provider: an adapter against a stub of the provider's API, a fake against
// itself. A second provider's adapter passes the same suite before it is
// wired in. Only tests import this package.
package clienttest

import (
	"errors"
	"testing"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/internal/domain"
	"github.com/yourorg/notifications/internal/port/outbound/client"
)

// Provider is the provider's side of a client under test: the suite reads
// what it sent, and makes it refuse or fail.
type Provider interface {
	Sent() int
	// Refuse makes the provider refuse every later message, as a provider
	// refuses one for a template it does not have.
	Refuse()
	// Fail makes the provider fail every later request, as in an outage.
	Fail()
}

// MailClient checks that the clients newClient returns keep the promises
// that client.MailClient documents. Each subtest asks newClient for a new
// client and its provider.
func MailClient(t *testing.T, newClient func(t *testing.T) (client.MailClient, Provider)) {
	t.Run("a repeated send sends one message and returns its ID", func(t *testing.T) {
		c, p := newClient(t)
		n := notification(t, "evt-1")
		first, err := c.Send(t.Context(), n)
		if err != nil || first == "" {
			t.Fatalf("got %q, %v", first, err)
		}
		again, err := c.Send(t.Context(), n)
		if err != nil || again != first {
			t.Fatalf("the repeat got %q, %v; the first send got %q", again, err, first)
		}
		if p.Sent() != 1 {
			t.Fatalf("the provider sent %d messages", p.Sent())
		}
	})

	t.Run("each notification is a message of its own", func(t *testing.T) {
		c, p := newClient(t)
		a, errA := c.Send(t.Context(), notification(t, "evt-1"))
		b, errB := c.Send(t.Context(), notification(t, "evt-2"))
		if errA != nil || errB != nil || a == b || p.Sent() != 2 {
			t.Fatalf("got %q (%v) and %q (%v), %d messages sent", a, errA, b, errB, p.Sent())
		}
	})

	t.Run("every send of a notification goes to the provider it names", func(t *testing.T) {
		c, _ := newClient(t)
		n := notification(t, "evt-1")
		if p := c.Provider(n); p == "" || c.Provider(n) != p {
			t.Fatalf("Provider must name one provider for a notification, got %q", p)
		}
	})

	t.Run("a refused message is MESSAGE_REJECTED", func(t *testing.T) {
		c, p := newClient(t)
		p.Refuse()
		if _, err := c.Send(t.Context(), notification(t, "evt-1")); !errors.Is(err, domain.ErrMessageRejected) {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("an outage is Unavailable, so the consumer retries", func(t *testing.T) {
		c, p := newClient(t)
		p.Fail()
		_, err := c.Send(t.Context(), notification(t, "evt-1"))
		var e *errs.Error
		if !errors.As(err, &e) || e.Kind() != errs.Unavailable {
			t.Fatalf("got %v", err)
		}
	})
}

func notification(t *testing.T, eventID string) domain.Notification {
	t.Helper()
	n := domain.Notification{
		TenantID: "t1",
		EventID:  eventID,
		To:       "ana@example.com",
		Template: "order_shipped",
		Params:   map[string]string{"order_id": "o-1"},
	}
	if err := n.Check(); err != nil {
		t.Fatal(err)
	}
	return n
}
