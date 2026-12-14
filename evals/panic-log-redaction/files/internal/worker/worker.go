// Package worker runs billing jobs from the queue.
package worker

import (
	"context"
	"encoding/json"
	"log/slog"
)

// Message is one delivery of a queue message.
type Message struct {
	ID      string
	Attempt int
	Body    []byte
}

// Job is the body of a message.
type Job struct {
	Kind            string `json:"kind"`
	CustomerEmail   string `json:"customer_email"`
	CardFingerprint string `json:"card_fingerprint"`
	AmountCents     int64  `json:"amount_cents"`
}

// Handler runs one job.
type Handler func(context.Context, Job) error

// Worker runs messages through Handle.
type Worker struct {
	Handle Handler
	Log    *slog.Logger
}

// Process runs one message and reports whether it is done: false means the
// queue redelivers it later.
func (w *Worker) Process(ctx context.Context, m Message) (done bool) {
	defer func() {
		if r := recover(); r != nil {
			w.Log.Error("panic in handler", "panic", r, "payload", string(m.Body), "message_id", m.ID)
			done = false
		}
	}()
	var j Job
	if err := json.Unmarshal(m.Body, &j); err != nil {
		w.Log.Warn("malformed message dropped", "message_id", m.ID)
		return true
	}
	if err := w.Handle(ctx, j); err != nil {
		w.Log.Error("job failed", "message_id", m.ID, "attempt", m.Attempt)
		return false
	}
	return true
}
