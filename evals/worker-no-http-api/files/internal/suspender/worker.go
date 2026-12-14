// Package suspender suspends the accounts whose invoices are overdue.
package suspender

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	// Subject carries billing's invoice_overdue events.
	Subject = "billing.invoice_overdue"
	// DeadSubject receives the events the worker gives up on, unchanged.
	DeadSubject = "billing.invoice_overdue.dead"

	ackWait   = time.Minute
	retryBase = 5 * time.Second
	retryMax  = 5 * time.Minute
)

type outcome int

const (
	ack outcome = iota
	retry
	deadLetter
)

// Worker handles one event at a time from a durable JetStream consumer.
type Worker struct {
	cfg      Config
	js       jetstream.JetStream
	consumer jetstream.Consumer
	accounts *accounts
}

// New creates the durable consumer on the stream, or updates its settings.
// The stream itself is not created here.
func New(ctx context.Context, cfg Config, js jetstream.JetStream) (*Worker, error) {
	cons, err := js.CreateOrUpdateConsumer(ctx, cfg.Stream, jetstream.ConsumerConfig{
		Durable:       cfg.Consumer,
		FilterSubject: Subject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       ackWait,
		MaxDeliver:    -1, // the worker counts attempts and dead-letters itself
	})
	if err != nil {
		return nil, fmt.Errorf("create consumer %s on stream %s: %w", cfg.Consumer, cfg.Stream, err)
	}
	return &Worker{cfg: cfg, js: js, consumer: cons, accounts: newAccounts(cfg)}, nil
}

// Run handles events until ctx ends, then returns once the event in hand is
// settled. It fails only when the NATS connection closes.
func (w *Worker) Run(ctx context.Context) error {
	for {
		msg, err := w.consumer.Next(jetstream.FetchContext(ctx))
		switch {
		case err == nil:
			w.handle(context.WithoutCancel(ctx), msg)
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, nats.ErrTimeout):
		case errors.Is(err, nats.ErrConnectionClosed):
			return fmt.Errorf("consume %s: %w", Subject, err)
		default:
			slog.Warn("fetch failed", "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
}

func (w *Worker) handle(ctx context.Context, msg jetstream.Msg) {
	meta, err := msg.Metadata()
	if err != nil {
		slog.Error("message without metadata", "error", err)
		return
	}
	log := slog.With("stream_seq", meta.Sequence.Stream, "attempt", meta.NumDelivered)
	what, reason, err := w.decide(ctx, msg.Data())
	if what == retry && meta.NumDelivered >= uint64(w.cfg.MaxAttempts) {
		what = deadLetter
	}
	switch what {
	case ack:
		log.Info("event handled", "result", reason)
		if err := msg.Ack(); err != nil {
			log.Warn("ack failed", "error", err)
		}
	case retry:
		delay := backoff(meta.NumDelivered)
		level := slog.LevelWarn
		if reason == "UNAUTHORIZED" {
			level = slog.LevelError
		}
		log.Log(ctx, level, "suspension failed, will retry", "reason", reason, "retry_in", delay, "error", err)
		if err := msg.NakWithDelay(delay); err != nil {
			log.Warn("nak failed", "error", err)
		}
	case deadLetter:
		w.deadLetter(ctx, log, msg, meta, reason, err)
	}
}

// decide handles one event and says what to do with its message.
func (w *Worker) decide(ctx context.Context, data []byte) (outcome, string, error) {
	e, err := decodeEvent(data)
	if err != nil {
		return deadLetter, "MALFORMED_EVENT", err
	}
	if e.DaysOverdue < w.cfg.SuspendAfterDays {
		return ack, "NOT_DUE", nil
	}
	switch err := w.accounts.suspend(ctx, e); {
	case err == nil:
		return ack, "SUSPENDED", nil
	case errors.Is(err, errAlreadySuspended):
		return ack, "ALREADY_SUSPENDED", nil
	case errors.Is(err, errAccountNotFound):
		return deadLetter, "ACCOUNT_NOT_FOUND", err
	case errors.Is(err, errRejected):
		return deadLetter, "REJECTED", err
	case errors.Is(err, errUnauthorized):
		return retry, "UNAUTHORIZED", err
	default:
		return retry, "ACCOUNTS_UNAVAILABLE", err
	}
}

// backoff doubles from 5s after the first attempt, up to 5m.
func backoff(attempt uint64) time.Duration {
	d := retryBase
	for i := uint64(1); i < attempt && d < retryMax; i++ {
		d *= 2
	}
	return min(d, retryMax)
}

// deadLetter copies the event to DeadSubject with the reason in headers, then
// ends the message. If the copy fails, the message is retried instead.
func (w *Worker) deadLetter(ctx context.Context, log *slog.Logger, msg jetstream.Msg, meta *jetstream.MsgMetadata, reason string, cause error) {
	dead := nats.NewMsg(DeadSubject)
	dead.Data = msg.Data()
	dead.Header.Set("Dead-Letter-Reason", reason)
	dead.Header.Set("Dead-Letter-Error", cause.Error())
	dead.Header.Set("Dead-Letter-Attempts", strconv.FormatUint(meta.NumDelivered, 10))
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	id := meta.Stream + "-" + strconv.FormatUint(meta.Sequence.Stream, 10)
	if _, err := w.js.PublishMsg(ctx, dead, jetstream.WithMsgID(id)); err != nil {
		log.Warn("dead-letter publish failed, will retry", "reason", reason, "error", err)
		if err := msg.NakWithDelay(retryBase); err != nil {
			log.Warn("nak failed", "error", err)
		}
		return
	}
	log.Error("event dead-lettered", "reason", reason, "error", cause)
	if err := msg.TermWithReason(reason); err != nil {
		log.Warn("term failed", "error", err)
	}
}
