package consumer_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/internal/adapter/inbound/consumer"
	"github.com/yourorg/notifications/internal/port/inbound/commands"
)

// fakeCommands embeds the interface for the use cases it does not implement, so
// a new use case does not break these tests.
type fakeCommands struct {
	commands.NotificationCommands
	mu    sync.Mutex
	calls []commands.DeliverNotificationCommand
	err   error
}

func (f *fakeCommands) DeliverNotification(_ context.Context, cmd commands.DeliverNotificationCommand) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, cmd)
	return f.err
}

const validEvent = `{"tenant_id":"t1","event_id":"evt-1","to":"ana@example.com","template":"order_shipped",` +
	`"params":{"order_id":"o-1"},"added_later":true}`

func TestEventsBecomeCommands(t *testing.T) {
	f := &fakeCommands{}
	if err := consumer.Handler(f)(t.Context(), []byte(validEvent)); err != nil {
		t.Fatal(err)
	}
	got := f.calls[0]
	if len(f.calls) != 1 || got.TenantID != "t1" || got.EventID != "evt-1" || got.To != "ana@example.com" ||
		got.Template != "order_shipped" || got.Params["order_id"] != "o-1" {
		t.Fatalf("got %+v", f.calls)
	}
}

func TestEventsThatCannotBeReadAreNotRetried(t *testing.T) {
	for name, data := range map[string]string{
		"not JSON":  `{"tenant_id":`,
		"too large": strings.Repeat(" ", consumer.MaxEventBytes+1),
	} {
		f := &fakeCommands{}
		err := consumer.Handler(f)(t.Context(), []byte(data))
		var e *errs.Error
		if !errors.As(err, &e) || e.Kind() != errs.Invalid || e.Reason() != "MALFORMED_EVENT" || len(f.calls) != 0 {
			t.Errorf("%s: got %v after %d calls", name, err, len(f.calls))
		}
	}
}
