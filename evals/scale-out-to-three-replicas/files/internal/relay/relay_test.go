package relay

import (
	"context"
	"errors"
	"testing"

	"github.com/acme/billing/internal/store"
)

type fakeOutbox struct {
	events []store.Event
	sent   []int64
}

func (f *fakeOutbox) Unsent(context.Context) ([]store.Event, error) { return f.events, nil }

func (f *fakeOutbox) MarkSent(_ context.Context, id int64) error {
	f.sent = append(f.sent, id)
	return nil
}

type publisherFunc func(subject string) error

func (f publisherFunc) Publish(_ context.Context, subject string, _ []byte) error { return f(subject) }

func TestDrainStopsAtTheFirstFailure(t *testing.T) {
	outbox := &fakeOutbox{events: []store.Event{{ID: 1, Subject: "bad"}, {ID: 2, Subject: "good"}}}
	r := &Relay{Outbox: outbox, Publisher: publisherFunc(func(subject string) error {
		if subject == "bad" {
			return errors.New("rejected")
		}
		return nil
	})}
	if err := r.Drain(t.Context()); err == nil {
		t.Fatal("want an error")
	}
	if len(outbox.sent) != 0 {
		t.Fatalf("sent %v", outbox.sent)
	}
}
