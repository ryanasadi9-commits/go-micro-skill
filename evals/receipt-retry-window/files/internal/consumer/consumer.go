// Package consumer feeds receipts.requested messages to notify.Service.
package consumer

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"example.com/receipts/internal/config"
	"example.com/receipts/internal/notify"
)

// Message is one delivery of a broker message.
type Message interface {
	Data() []byte
	Attempt() int // 1 for the first delivery
	Ack()
	Nak(delay time.Duration)
}

// DeadLetters takes the messages that cannot be delivered.
type DeadLetters interface {
	Publish(ctx context.Context, data []byte, reason string) error
}

// Consumer handles messages.
type Consumer struct {
	Service *notify.Service
	Dead    DeadLetters
}

// Handle delivers the receipt in m, retries it with backoff, and
// dead-letters it after the last attempt.
func (c *Consumer) Handle(ctx context.Context, m Message) {
	var r notify.Receipt
	if err := json.Unmarshal(m.Data(), &r); err != nil {
		c.deadLetter(ctx, m, "MALFORMED")
		return
	}
	err := c.Service.Deliver(ctx, r)
	switch {
	case err == nil:
		m.Ack()
	case m.Attempt() >= config.MaxDeliver:
		c.deadLetter(ctx, m, err.Error())
	default:
		m.Nak(config.Backoff[m.Attempt()-1])
	}
}

func (c *Consumer) deadLetter(ctx context.Context, m Message, reason string) {
	if err := c.Dead.Publish(ctx, m.Data(), reason); err != nil {
		slog.ErrorContext(ctx, "dead-letter publish failed", "err", err)
		m.Nak(time.Minute) // try the whole message again
		return
	}
	m.Ack()
}
