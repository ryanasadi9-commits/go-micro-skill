// Package consumer turns notification events into DeliverNotification calls.
// It is the service's only inbound adapter and needs no network server: the
// process exits when it can no longer work, and the platform restarts it.
//
// The event names its tenant and recipient, and nothing here can check them,
// so only platform services may publish on the subject: the broker's
// permissions enforce that.
package consumer

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/internal/port/inbound/commands"
	"github.com/yourorg/notifications/pkg/jetconsumer"
)

func Handler(notifications commands.NotificationCommands) jetconsumer.Handler {
	return func(ctx context.Context, data []byte) error {
		cmd, err := decode(data)
		if err != nil {
			return err
		}
		return notifications.DeliverNotification(ctx, cmd)
	}
}

var errMalformed = errs.New(errs.Invalid, "MALFORMED_EVENT", "the message is not a notification event")

// MaxEventBytes bounds decoding. A valid event is far smaller.
const MaxEventBytes = 64 << 10

// Event is the message format, which the producers' contract defines.
// Unknown fields are ignored, so producers can add a field before every
// consumer reads it.
type Event struct {
	TenantID string            `json:"tenant_id"`
	EventID  string            `json:"event_id"`
	To       string            `json:"to"`
	Template string            `json:"template"`
	Params   map[string]string `json:"params"`
}

func decode(data []byte) (commands.DeliverNotificationCommand, error) {
	if len(data) > MaxEventBytes {
		return commands.DeliverNotificationCommand{}, errMalformed
	}
	var e Event
	if err := json.Unmarshal(data, &e); err != nil {
		return commands.DeliverNotificationCommand{}, fmt.Errorf("%w: %w", errMalformed, err)
	}
	return commands.DeliverNotificationCommand{
		TenantID: e.TenantID, EventID: e.EventID, To: e.To, Template: e.Template, Params: e.Params,
	}, nil
}
