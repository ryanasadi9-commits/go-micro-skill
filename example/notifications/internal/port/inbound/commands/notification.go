package commands

import "context"

type NotificationCommands interface {
	// DeliverNotification sends a notification once, however often its
	// event is delivered. An error says whether a retry may succeed: its
	// kind is Unavailable, Conflict or Internal when it may.
	DeliverNotification(ctx context.Context, cmd DeliverNotificationCommand) error
}

type DeliverNotificationCommand struct {
	TenantID string
	EventID  string
	To       string
	Template string
	Params   map[string]string
}
