// Package jetconsumer hands the messages of a JetStream durable consumer to a
// handler and settles each one: acknowledge, retry with backoff, or copy to a
// dead-letter subject. A failing message never blocks the others.
package jetconsumer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/common/panics"
)

// Config must fit the platform: AckWait outlasts an attempt, because the
// broker redelivers a message that is not acknowledged within it, and the
// termination grace period exceeds HandleTimeout, because shutdown waits for
// the messages in hand.
type Config struct {
	Stream        string        `env:"CONSUMER_STREAM"`
	Durable       string        `env:"CONSUMER_DURABLE"`
	Subject       string        `env:"CONSUMER_SUBJECT"`
	DeadSubject   string        `env:"CONSUMER_DEAD_SUBJECT"`
	Workers       int           `env:"CONSUMER_WORKERS"`
	AckWait       time.Duration `env:"CONSUMER_ACK_WAIT"`
	HandleTimeout time.Duration `env:"CONSUMER_HANDLE_TIMEOUT"`
	MaxAttempts   uint64        `env:"CONSUMER_MAX_ATTEMPTS"`
	RetryBase     time.Duration `env:"CONSUMER_RETRY_BASE"`
	RetryMax      time.Duration `env:"CONSUMER_RETRY_MAX"`
}

// Handler processes one message. An error of a kind that cannot pass on a
// retry (Retryable) dead-letters the message at once.
type Handler func(ctx context.Context, data []byte) error

var ErrAttemptsExhausted = errs.New(errs.ResourceExhausted, "ATTEMPTS_EXHAUSTED",
	"the last attempt failed, and so did its first copy to the dead-letter subject")

var errPanic = errors.New("panic while handling") // unclassified, so it is retried

// Consumer pulls messages with a fixed pool of workers. Each worker asks for
// one message when it is free, so no message waits in a buffer while its
// AckWait runs.
type Consumer struct {
	cfg      Config
	js       jetstream.JetStream
	consumer jetstream.Consumer
	handler  Handler
}

// New declares the durable consumer because its settings are part of the
// service's correctness. The streams belong to the platform.
func New(ctx context.Context, js jetstream.JetStream, cfg Config, handler Handler) (*Consumer, error) {
	cons, err := js.CreateOrUpdateConsumer(ctx, cfg.Stream, jetstream.ConsumerConfig{
		Durable:       cfg.Durable,
		FilterSubject: cfg.Subject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       cfg.AckWait,
		// The consumer counts attempts itself, so a message whose copy to the
		// dead-letter subject failed is still redelivered.
		MaxDeliver: -1,
	})
	if err != nil {
		return nil, fmt.Errorf("create consumer %s on stream %s: %w", cfg.Durable, cfg.Stream, err)
	}
	return &Consumer{cfg: cfg, js: js, consumer: cons, handler: handler}, nil
}

// Run works until ctx ends, then waits for the messages in hand. It fails
// if the broker connection closes for good.
func (c *Consumer) Run(ctx context.Context) error {
	failures := make([]error, c.cfg.Workers)
	var wg sync.WaitGroup
	for i := range c.cfg.Workers {
		wg.Go(func() { failures[i] = c.work(ctx) })
	}
	wg.Wait()
	for _, err := range failures {
		if err != nil {
			return err // every worker reports the same closed connection
		}
	}
	return nil
}

func (c *Consumer) work(ctx context.Context) error {
	for {
		msg, err := c.consumer.Next(jetstream.FetchContext(ctx))
		switch {
		case err == nil:
			c.settle(ctx, msg)
		case ctx.Err() != nil:
			// A message sent as the fetch ended returns after AckWait.
			return nil
		case errors.Is(err, nats.ErrTimeout):
			// No message before the fetch expired.
		case errors.Is(err, nats.ErrConnectionClosed):
			return fmt.Errorf("consume %s: %w", c.cfg.Subject, err)
		default: // the client reconnects meanwhile
			slog.WarnContext(ctx, "fetch failed", "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
}

// settle handles one message. Shutdown does not cut it short, because an
// effect stopped halfway leaves its outcome unknown; HandleTimeout bounds it
// instead.
func (c *Consumer) settle(ctx context.Context, msg jetstream.Msg) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.cfg.HandleTimeout)
	defer cancel()
	meta, err := msg.Metadata()
	if err != nil { // only JetStream messages arrive here, so this is a bug
		slog.ErrorContext(ctx, "message without metadata", "error", err)
		return // redelivered after AckWait
	}
	d := delivery{msg: msg, meta: meta, attrs: []slog.Attr{
		slog.Uint64("stream_seq", meta.Sequence.Stream), slog.Uint64("attempt", meta.NumDelivered),
	}}
	if meta.NumDelivered > c.cfg.MaxAttempts {
		// The last attempt failed and so did its dead letter. Copying it
		// again needs no attempt: one now would exceed the attempts, and
		// could come after the provider forgot the key.
		c.deadLetter(ctx, d, ErrAttemptsExhausted)
		return
	}
	err = c.handle(ctx, msg.Data())
	switch {
	case err == nil:
		if err := msg.Ack(); err != nil { // redelivered, and then found done
			d.log(ctx, slog.LevelWarn, "ack failed", slog.Any("error", err))
		}
	case !Retryable(err) || meta.NumDelivered >= c.cfg.MaxAttempts:
		c.deadLetter(ctx, d, err)
	default:
		c.retryLater(ctx, d, err)
	}
}

// handle recovers a panic and returns it as a failure, so a message that
// always panics ends as a dead letter instead of stopping the worker.
func (c *Consumer) handle(ctx context.Context, data []byte) (err error) {
	defer func() {
		if p := recover(); p != nil {
			panics.Log(ctx, "handler panic", p)
			err = errPanic
		}
	}()
	return c.handler(ctx, data)
}

func (c *Consumer) retryLater(ctx context.Context, d delivery, cause error) {
	delay := c.cfg.Backoff(d.meta.NumDelivered, cause)
	level := slog.LevelWarn // transient: the retry may well succeed
	if Reason(cause) == "INTERNAL" {
		level = slog.LevelError // a bug or a wrong setting, such as a revoked API key
	}
	d.log(ctx, level, "message failed, will retry",
		slog.String("reason", Reason(cause)), slog.Duration("retry_in", delay), slog.Any("error", cause))
	if err := d.msg.NakWithDelay(delay); err != nil { // redelivered after AckWait instead
		d.log(ctx, slog.LevelWarn, "nak failed", slog.Any("error", err))
	}
}

// deadLetter copies the message to the dead-letter subject, then ends it.
// If the copy fails, the message stays and its copy is tried again, with
// backoff, without another attempt: a lost message is worse than a late dead
// letter.
func (c *Consumer) deadLetter(ctx context.Context, d delivery, cause error) {
	d.attrs = append(d.attrs, slog.String("reason", Reason(cause)), slog.Any("error", cause))
	dead := nats.NewMsg(c.cfg.DeadSubject)
	dead.Data = d.msg.Data()
	dead.Header.Set("Dead-Letter-Reason", Reason(cause))
	dead.Header.Set("Dead-Letter-Attempts", strconv.FormatUint(d.meta.NumDelivered, 10))
	dead.Header.Set("Dead-Letter-Stream-Sequence", strconv.FormatUint(d.meta.Sequence.Stream, 10))
	// The stream drops a second copy with the same ID, such as one made
	// after a lost Term.
	id := d.meta.Stream + "-" + strconv.FormatUint(d.meta.Sequence.Stream, 10)
	if _, err := c.js.PublishMsg(ctx, dead, jetstream.WithMsgID(id)); err != nil {
		d.log(ctx, slog.LevelWarn, "dead-letter publish failed, will retry", slog.Any("publish_error", err))
		if err := d.msg.NakWithDelay(c.cfg.Backoff(d.meta.NumDelivered, nil)); err != nil {
			d.log(ctx, slog.LevelWarn, "nak failed", slog.Any("nak_error", err))
		}
		return
	}
	// A message that will never be handled is a failure, whoever caused it.
	d.log(ctx, slog.LevelError, "message dead-lettered")
	if err := d.msg.TermWithReason(Reason(cause)); err != nil { // redelivered, and copied again as a duplicate
		d.log(ctx, slog.LevelWarn, "term failed", slog.Any("term_error", err))
	}
}

// delivery is one message being settled, with the attributes its log lines
// share.
type delivery struct {
	msg   jetstream.Msg
	meta  *jetstream.MsgMetadata
	attrs []slog.Attr
}

func (d delivery) log(ctx context.Context, level slog.Level, message string, extra ...slog.Attr) {
	slog.LogAttrs(ctx, level, message, append(d.attrs[:len(d.attrs):len(d.attrs)], extra...)...)
}

// Backoff uses full jitter so that retries after an outage spread out. An
// error with a RetryAfter method raises the delay, never past RetryMax, which
// keeps retries inside a provider's idempotency window.
func (cfg Config) Backoff(attempt uint64, err error) time.Duration {
	ceiling := cfg.RetryBase
	for i := uint64(1); i < attempt && ceiling < cfg.RetryMax; i++ {
		ceiling *= 2
	}
	delay := rand.N(min(ceiling, cfg.RetryMax)) //nolint:gosec // jitter needs no cryptographic randomness
	var hint interface{ RetryAfter() time.Duration }
	if errors.As(err, &hint) {
		delay = max(delay, min(hint.RetryAfter(), cfg.RetryMax))
	}
	return delay
}

// Retryable retries unclassified errors: dead-lettering a message that would
// have succeeded loses it, while retrying one that cannot only spends
// attempts.
func Retryable(err error) bool {
	var e *errs.Error
	if !errors.As(err, &e) {
		return true
	}
	switch e.Kind() {
	case errs.Invalid, errs.NotFound, errs.FailedPrecondition, errs.AlreadyExists:
		return false
	default: // Unavailable, ResourceExhausted, Conflict and Internal
		return true
	}
}

// Reason is what a dead letter and the logs call err.
func Reason(err error) string {
	var e *errs.Error
	if errors.As(err, &e) && e.Kind() != errs.Internal {
		return e.Reason()
	}
	return "INTERNAL"
}
