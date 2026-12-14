// Package consumer delivers notification events from a JetStream durable
// consumer. It is the service's only inbound adapter and needs no network
// server: the process exits when it can no longer work, and the platform
// restarts it.
//
// The event names its tenant and recipient, and nothing here can check
// them, so only platform services may publish on the subject: the broker's
// permissions enforce that.
package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/configs"
	"github.com/yourorg/notifications/internal/port/inbound/commands"
)

// Consumer pulls events with a fixed pool of workers. Each worker asks for
// one message when it is free, so no message waits in a buffer while its
// AckWait runs.
type Consumer struct {
	cfg      configs.Consumer
	js       jetstream.JetStream
	consumer jetstream.Consumer
	commands commands.NotificationCommands
}

// New declares the durable consumer because its settings are part of this
// service's correctness. The streams belong to the platform.
func New(ctx context.Context, js jetstream.JetStream, cfg configs.Consumer, cmds commands.NotificationCommands) (*Consumer, error) {
	cons, err := js.CreateOrUpdateConsumer(ctx, cfg.Stream, jetstream.ConsumerConfig{
		Durable:       cfg.Durable,
		FilterSubject: cfg.Subject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       cfg.AckWait,
		// The adapter counts attempts itself, so a message whose copy to the
		// dead-letter subject failed is still redelivered.
		MaxDeliver: -1,
	})
	if err != nil {
		return nil, fmt.Errorf("create consumer %s on stream %s: %w", cfg.Durable, cfg.Stream, err)
	}
	return &Consumer{cfg: cfg, js: js, consumer: cons, commands: cmds}, nil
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
			c.handle(ctx, msg)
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

// handle settles one message: acknowledge it, retry it later or
// dead-letter it. Shutdown does not cut it short, because a send stopped
// halfway leaves its outcome unknown; HandleTimeout bounds it instead.
func (c *Consumer) handle(ctx context.Context, msg jetstream.Msg) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.cfg.HandleTimeout)
	defer cancel()
	meta, err := msg.Metadata()
	if err != nil { // only JetStream messages arrive here, so this is a bug
		slog.ErrorContext(ctx, "message without metadata", "error", err)
		return // redelivered after AckWait
	}
	attrs := []slog.Attr{slog.Uint64("stream_seq", meta.Sequence.Stream), slog.Uint64("attempt", meta.NumDelivered)}
	if meta.NumDelivered > c.cfg.MaxAttempts {
		// The last attempt failed and so did its dead letter. Copying it
		// again needs no send: a send now would exceed the attempts, and
		// could come after the provider forgot the key.
		c.deadLetter(ctx, msg, meta, errAttemptsExhausted, attrs)
		return
	}
	cmd, err := decode(msg.Data())
	if err == nil {
		err = c.deliver(ctx, cmd)
	}
	switch {
	case err == nil:
		if err := msg.Ack(); err != nil { // redelivered, and then found delivered
			slog.LogAttrs(ctx, slog.LevelWarn, "ack failed", append(attrs, slog.Any("error", err))...)
		}
	case !retryable(err) || meta.NumDelivered >= c.cfg.MaxAttempts:
		c.deadLetter(ctx, msg, meta, err, attrs)
	default:
		delay := c.backoff(meta.NumDelivered, err)
		level := slog.LevelWarn // transient: the retry may well succeed
		if reason(err) == "INTERNAL" {
			level = slog.LevelError // a bug or a wrong setting, such as a revoked API key
		}
		slog.LogAttrs(ctx, level, "delivery failed, will retry", append(attrs,
			slog.String("reason", reason(err)), slog.Duration("retry_in", delay), slog.Any("error", err))...)
		if err := msg.NakWithDelay(delay); err != nil { // redelivered after AckWait instead
			slog.LogAttrs(ctx, slog.LevelWarn, "nak failed", append(attrs, slog.Any("error", err))...)
		}
	}
}

// deliver recovers a panic and returns it as a failure, so a message that always
// panics ends as a dead letter instead of stopping the worker.
func (c *Consumer) deliver(ctx context.Context, cmd commands.DeliverNotificationCommand) (err error) {
	defer func() {
		if p := recover(); p != nil {
			logPanic(ctx, p)
			err = errPanic
		}
	}()
	return c.commands.DeliverNotification(ctx, cmd)
}

// logPanic logs the panic value only for runtime errors: any other value, such
// as a message built with fmt or the command itself, may hold the recipient or
// the parameters.
func logPanic(ctx context.Context, p any) {
	attrs := []any{"panic_type", fmt.Sprintf("%T", p), "stack", string(debug.Stack())}
	if re, ok := p.(runtime.Error); ok {
		attrs = append(attrs, "panic", re.Error())
	}
	slog.ErrorContext(ctx, "panic while delivering", attrs...)
}

// deadLetter copies the message to the dead-letter subject, then ends it.
// If the copy fails, the message stays and its copy is tried again, with
// backoff, without another send: a lost notification is worse than a late
// dead letter.
func (c *Consumer) deadLetter(ctx context.Context, msg jetstream.Msg, meta *jetstream.MsgMetadata, cause error, attrs []slog.Attr) {
	attrs = append(attrs, slog.String("reason", reason(cause)), slog.Any("error", cause))
	dead := nats.NewMsg(c.cfg.DeadSubject)
	dead.Data = msg.Data()
	dead.Header.Set("Dead-Letter-Reason", reason(cause))
	dead.Header.Set("Dead-Letter-Attempts", strconv.FormatUint(meta.NumDelivered, 10))
	dead.Header.Set("Dead-Letter-Stream-Sequence", strconv.FormatUint(meta.Sequence.Stream, 10))
	// The stream drops a second copy with the same ID, such as one made
	// after a lost Term.
	id := meta.Stream + "-" + strconv.FormatUint(meta.Sequence.Stream, 10)
	if _, err := c.js.PublishMsg(ctx, dead, jetstream.WithMsgID(id)); err != nil {
		slog.LogAttrs(ctx, slog.LevelWarn, "dead-letter publish failed, will retry", append(attrs, slog.Any("publish_error", err))...)
		if err := msg.NakWithDelay(c.backoff(meta.NumDelivered, nil)); err != nil {
			slog.LogAttrs(ctx, slog.LevelWarn, "nak failed", append(attrs, slog.Any("nak_error", err))...)
		}
		return
	}
	// A notification that will never be sent is a failure, whoever caused it.
	slog.LogAttrs(ctx, slog.LevelError, "notification dead-lettered", attrs...)
	if err := msg.TermWithReason(reason(cause)); err != nil { // redelivered, and copied again as a duplicate
		slog.LogAttrs(ctx, slog.LevelWarn, "term failed", append(attrs, slog.Any("term_error", err))...)
	}
}

// backoff uses full jitter so that retries after an outage spread out. A
// provider's Retry-After raises the delay, never past RetryMax, which keeps
// retries inside the provider's idempotency window.
func (c *Consumer) backoff(attempt uint64, err error) time.Duration {
	ceiling := c.cfg.RetryBase
	for i := uint64(1); i < attempt && ceiling < c.cfg.RetryMax; i++ {
		ceiling *= 2
	}
	delay := rand.N(min(ceiling, c.cfg.RetryMax)) //nolint:gosec // jitter needs no cryptographic randomness
	// The mail client's busy error has this method; the adapters share no
	// package, only the method.
	var hint interface{ RetryAfter() time.Duration }
	if errors.As(err, &hint) {
		delay = max(delay, min(hint.RetryAfter(), c.cfg.RetryMax))
	}
	return delay
}

// retryable retries unclassified errors: dead-lettering a message that would
// have succeeded loses a notification, while retrying one that cannot only
// spends attempts.
func retryable(err error) bool {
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

func reason(err error) string {
	var e *errs.Error
	if errors.As(err, &e) && e.Kind() != errs.Internal {
		return e.Reason()
	}
	return "INTERNAL"
}

var (
	errMalformed         = errs.New(errs.Invalid, "MALFORMED_EVENT", "the message is not a notification event")
	errAttemptsExhausted = errs.New(errs.ResourceExhausted, "ATTEMPTS_EXHAUSTED",
		"the last attempt failed, and so did its first copy to the dead-letter subject")
	errPanic = errors.New("panic while delivering") // unclassified, so it is retried
)

// maxEventBytes bounds decoding. A valid event is far smaller.
const maxEventBytes = 64 << 10

// event is the message format, which the producers' contract defines.
// Unknown fields are ignored, so producers can add a field before every
// consumer reads it.
type event struct {
	TenantID string            `json:"tenant_id"`
	EventID  string            `json:"event_id"`
	To       string            `json:"to"`
	Template string            `json:"template"`
	Params   map[string]string `json:"params"`
}

func decode(data []byte) (commands.DeliverNotificationCommand, error) {
	if len(data) > maxEventBytes {
		return commands.DeliverNotificationCommand{}, errMalformed
	}
	var e event
	if err := json.Unmarshal(data, &e); err != nil {
		return commands.DeliverNotificationCommand{}, fmt.Errorf("%w: %w", errMalformed, err)
	}
	return commands.DeliverNotificationCommand{
		TenantID: e.TenantID, EventID: e.EventID, To: e.To, Template: e.Template, Params: e.Params,
	}, nil
}
