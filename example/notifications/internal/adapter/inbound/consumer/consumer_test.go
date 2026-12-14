package consumer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/configs"
	"github.com/yourorg/notifications/internal/natstest"
	"github.com/yourorg/notifications/internal/port/inbound/commands"
)

var testConfig = configs.Consumer{
	Stream: "NOTIFICATIONS", Durable: "notifications", Subject: "notifications.requested",
	DeadSubject: "notifications.dead", Workers: 2, AckWait: 3 * time.Second, HandleTimeout: time.Second,
	MaxAttempts: 3, RetryBase: 10 * time.Millisecond, RetryMax: 50 * time.Millisecond,
}

// fakeCommands embeds the interface for the use cases it does not implement, so
// a new use case does not break these tests.
type fakeCommands struct {
	commands.NotificationCommands
	mu    sync.Mutex
	calls []commands.DeliverNotificationCommand
	fn    func(ctx context.Context, call int) error
}

func (f *fakeCommands) DeliverNotification(ctx context.Context, cmd commands.DeliverNotificationCommand) error {
	f.mu.Lock()
	f.calls = append(f.calls, cmd)
	call := len(f.calls)
	f.mu.Unlock()
	if f.fn == nil {
		return nil
	}
	return f.fn(ctx, call)
}

func (f *fakeCommands) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type harness struct {
	ns     natstest.Server
	js     jetstream.JetStream
	cancel context.CancelFunc
	done   chan error
}

func start(t *testing.T, cfg configs.Consumer, cmds commands.NotificationCommands) *harness {
	t.Helper()
	ns := natstest.Start(t)
	_, js := ns.Connect(t)
	natstest.Streams(t, js, cfg.Subject, cfg.DeadSubject)
	c, err := New(t.Context(), js, cfg, cmds)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &harness{ns: ns, js: js, cancel: cancel, done: make(chan error, 1)}
	go func() { h.done <- c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-h.done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
	return h
}

func (h *harness) publish(t *testing.T, data string) {
	t.Helper()
	if _, err := h.js.Publish(t.Context(), testConfig.Subject, []byte(data)); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) waitUntilSettled(t *testing.T) {
	t.Helper()
	eventually(t, func() bool {
		s, err := h.js.Stream(t.Context(), testConfig.Stream)
		return err == nil && s.CachedInfo().State.Msgs == 0 && streamMsgs(t, s) == 0
	})
}

func streamMsgs(t *testing.T, s jetstream.Stream) uint64 {
	info, err := s.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return info.State.Msgs
}

func (h *harness) deadLetters(t *testing.T, want int) []jetstream.Msg {
	t.Helper()
	cons, err := h.js.CreateOrUpdateConsumer(t.Context(), "NOTIFICATIONS_DEAD", jetstream.ConsumerConfig{AckPolicy: jetstream.AckExplicitPolicy})
	if err != nil {
		t.Fatal(err)
	}
	var got []jetstream.Msg
	deadline := time.Now().Add(5 * time.Second)
	for len(got) < want && time.Now().Before(deadline) {
		batch, err := cons.Fetch(want-len(got), jetstream.FetchMaxWait(500*time.Millisecond))
		if err != nil {
			t.Fatal(err)
		}
		for m := range batch.Messages() {
			got = append(got, m)
		}
	}
	if len(got) != want {
		t.Fatalf("got %d dead letters, want %d", len(got), want)
	}
	return got
}

func eventually(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached in 5s")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

const validEvent = `{"tenant_id":"t1","event_id":"evt-1","to":"ana@example.com","template":"order_shipped",` +
	`"params":{"order_id":"o-1"},"added_later":true}`

func TestDeliversAndAcknowledges(t *testing.T) {
	f := &fakeCommands{}
	h := start(t, testConfig, f)
	h.publish(t, validEvent)
	h.waitUntilSettled(t)
	want := commands.DeliverNotificationCommand{
		TenantID: "t1", EventID: "evt-1", To: "ana@example.com", Template: "order_shipped", Params: map[string]string{"order_id": "o-1"},
	}
	if f.count() != 1 || f.calls[0].EventID != want.EventID || f.calls[0].To != want.To || f.calls[0].Params["order_id"] != "o-1" {
		t.Fatalf("got %+v", f.calls)
	}
}

func TestRetriesTransientFailures(t *testing.T) {
	logs := captureLogs(t)
	f := &fakeCommands{fn: func(_ context.Context, call int) error {
		if call == 1 {
			return errs.ErrUnavailable
		}
		return nil
	}}
	h := start(t, testConfig, f)
	h.publish(t, validEvent)
	h.waitUntilSettled(t)
	if f.count() != 2 {
		t.Fatalf("delivered %d times, want a retry", f.count())
	}
	if !strings.Contains(logs.String(), `"level":"WARN","msg":"delivery failed, will retry"`) ||
		strings.Contains(logs.String(), "ana@example.com") {
		t.Fatalf("logs: %s", logs)
	}
}

func TestDeadLettersWhatCannotSucceed(t *testing.T) {
	logs := captureLogs(t)
	invalid := errs.New(errs.Invalid, "INVALID_RECIPIENT", "bad recipient")
	f := &fakeCommands{fn: func(context.Context, int) error { return invalid }}
	h := start(t, testConfig, f)
	h.publish(t, `{"tenant_id":`)
	h.publish(t, strings.Repeat(" ", maxEventBytes+1))
	h.publish(t, validEvent)
	h.waitUntilSettled(t)
	reasons := map[string]bool{}
	for _, m := range h.deadLetters(t, 3) {
		reasons[m.Headers().Get("Dead-Letter-Reason")] = true
		if m.Headers().Get("Dead-Letter-Attempts") != "1" {
			t.Errorf("dead-lettered after %s attempts, want 1", m.Headers().Get("Dead-Letter-Attempts"))
		}
	}
	if !reasons["MALFORMED_EVENT"] || !reasons["INVALID_RECIPIENT"] || f.count() != 1 {
		t.Fatalf("reasons %v after %d deliveries", reasons, f.count())
	}
	if !strings.Contains(logs.String(), `"level":"ERROR","msg":"notification dead-lettered"`) {
		t.Fatalf("logs: %s", logs)
	}
}

func TestDeadLettersAfterTheLastAttempt(t *testing.T) {
	f := &fakeCommands{fn: func(context.Context, int) error { return errs.ErrUnavailable }}
	h := start(t, testConfig, f)
	h.publish(t, validEvent)
	h.waitUntilSettled(t)
	dead := h.deadLetters(t, 1)[0]
	if f.count() != 3 || dead.Headers().Get("Dead-Letter-Attempts") != "3" || string(dead.Data()) != validEvent {
		t.Fatalf("%d deliveries, headers %v", f.count(), dead.Headers())
	}
}

// TestFailedDeadLetterIsCopiedAgainWithoutSending: while the dead-letter
// stream is gone, the message is redelivered past its last attempt. Each
// redelivery only copies it again, so the attempts stay at the limit
// however long the dead-letter stream is down.
func TestFailedDeadLetterIsCopiedAgainWithoutSending(t *testing.T) {
	logs := captureLogs(t)
	f := &fakeCommands{fn: func(context.Context, int) error { return errs.ErrUnavailable }}
	h := start(t, testConfig, f)
	if err := h.js.DeleteStream(t.Context(), "NOTIFICATIONS_DEAD"); err != nil {
		t.Fatal(err)
	}
	h.publish(t, validEvent)
	eventually(t, func() bool { return strings.Count(logs.String(), "dead-letter publish failed") >= 3 })
	if f.count() != 3 {
		t.Fatalf("%d deliveries after the last attempt's dead letter failed, want 3", f.count())
	}
	natstest.Streams(t, h.js, testConfig.Subject, testConfig.DeadSubject) // the platform repairs it
	h.waitUntilSettled(t)
	dead := h.deadLetters(t, 1)[0]
	if f.count() != 3 || dead.Headers().Get("Dead-Letter-Reason") != "ATTEMPTS_EXHAUSTED" || string(dead.Data()) != validEvent {
		t.Fatalf("%d deliveries, headers %v", f.count(), dead.Headers())
	}
}

func TestPanicsAreRetriedThenDeadLettered(t *testing.T) {
	logs := captureLogs(t)
	f := &fakeCommands{fn: func(_ context.Context, call int) error {
		if call <= 3 {
			panic("bug")
		}
		return nil
	}}
	h := start(t, testConfig, f)
	h.publish(t, validEvent)
	h.waitUntilSettled(t)
	if h.deadLetters(t, 1)[0].Headers().Get("Dead-Letter-Reason") != "INTERNAL" {
		t.Fatal("wrong reason")
	}
	h.publish(t, validEvent) // the worker survived
	h.waitUntilSettled(t)
	if f.count() != 4 || !strings.Contains(logs.String(), `"msg":"panic while delivering"`) ||
		!strings.Contains(logs.String(), "consumer.(*Consumer).deliver") {
		t.Fatalf("%d deliveries, logs: %s", f.count(), logs)
	}
}

// TestPanicValuesStayOutOfTheLogs panics with values that hold synthetic
// recipient data, the way a careless panic(fmt.Sprintf(...)) or a
// panic(cmd) would, and checks that no log line repeats them. A runtime
// error holds no request data, so its message is logged.
func TestPanicValuesStayOutOfTheLogs(t *testing.T) {
	const address, param = "secret.recipient@example.test", "SYNTHETIC-SECRET-PARAM"
	cmd := commands.DeliverNotificationCommand{
		TenantID: "t1", EventID: "evt-1", To: address, Template: "order_shipped",
		Params: map[string]string{"code": param},
	}
	for _, tc := range []struct {
		name, panicType string
		value           func() any
	}{
		{"string", "string", func() any { return "cannot send to " + address + " with " + param }},
		{"error", "*fmt.wrapError", func() any { return fmt.Errorf("render %s: %w", param, errors.New(address)) }},
		{"struct", "commands.DeliverNotificationCommand", func() any { return cmd }},
		{"pointer", "*commands.DeliverNotificationCommand", func() any { return &cmd }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			c := &Consumer{commands: &fakeCommands{fn: func(context.Context, int) error { panic(tc.value()) }}}
			if err := c.deliver(t.Context(), cmd); !errors.Is(err, errPanic) {
				t.Fatalf("got %v, want errPanic", err)
			}
			out := logs.String()
			if strings.Contains(out, address) || strings.Contains(out, param) {
				t.Fatalf("a panic value reached the logs: %s", out)
			}
			if !strings.Contains(out, `"panic_type":"`+tc.panicType+`"`) || !strings.Contains(out, `"stack":"goroutine`) {
				t.Fatalf("want the panic's type and stack: %s", out)
			}
		})
	}
	t.Run("runtime error", func(t *testing.T) {
		logs := captureLogs(t)
		c := &Consumer{commands: &fakeCommands{fn: func(_ context.Context, call int) error {
			params := []string{param}
			_ = params[call] // out of range: the message holds the numbers, not the value
			return nil
		}}}
		if err := c.deliver(t.Context(), cmd); !errors.Is(err, errPanic) {
			t.Fatalf("got %v, want errPanic", err)
		}
		if out := logs.String(); !strings.Contains(out, `"panic":"runtime error: index out of range [1] with length 1"`) || strings.Contains(out, param) {
			t.Fatalf("want the runtime error's message and nothing else: %s", out)
		}
	})
}

func TestShutdownFinishesTheMessagesInHand(t *testing.T) {
	release := make(chan struct{})
	f := &fakeCommands{fn: func(ctx context.Context, _ int) error {
		<-release
		return ctx.Err() // shutdown must not cancel the message in hand
	}}
	h := start(t, testConfig, f)
	h.publish(t, validEvent)
	eventually(t, func() bool { return f.count() == 1 })
	h.cancel()
	select {
	case err := <-h.done:
		t.Fatalf("Run returned while a message was in hand: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	if err := <-h.done; err != nil {
		t.Fatal(err)
	}
	h.done <- nil // the cleanup reads Run's result too
	h.waitUntilSettled(t)
}

func TestWorkersBoundConcurrency(t *testing.T) {
	var mu sync.Mutex
	active, peak := 0, 0
	f := &fakeCommands{fn: func(context.Context, int) error {
		mu.Lock()
		active++
		peak = max(peak, active)
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		active--
		mu.Unlock()
		return nil
	}}
	h := start(t, testConfig, f)
	for range 6 {
		h.publish(t, validEvent)
	}
	h.waitUntilSettled(t)
	if f.count() != 6 || peak != testConfig.Workers {
		t.Fatalf("%d deliveries, peak %d", f.count(), peak)
	}
}

func TestLosingTheBrokerEndsRun(t *testing.T) {
	h := start(t, testConfig, &fakeCommands{})
	h.publish(t, validEvent) // then every worker waits in a fetch
	h.waitUntilSettled(t)
	h.ns.Shutdown()
	// A fetch that began while the client was reconnecting notices only by
	// missing two heartbeats, after 10s.
	select {
	case err := <-h.done:
		if !errors.Is(err, nats.ErrConnectionClosed) {
			t.Fatalf("got %v", err)
		}
		h.done <- nil // the cleanup reads Run's result too
	case <-time.After(15 * time.Second):
		t.Fatal("Run kept going without a broker")
	}
}

func TestBackoff(t *testing.T) {
	c := &Consumer{cfg: configs.Consumer{RetryBase: 100 * time.Millisecond, RetryMax: time.Second}}
	for attempt := uint64(1); attempt <= 40; attempt++ {
		ceiling := min(100*time.Millisecond<<min(attempt-1, 20), time.Second)
		if d := c.backoff(attempt, errs.ErrUnavailable); d < 0 || d >= ceiling {
			t.Fatalf("attempt %d: %v, want under %v", attempt, d, ceiling)
		}
	}
	busy := busyError{after: 700 * time.Millisecond}
	if d := c.backoff(1, &busy); d < 700*time.Millisecond {
		t.Fatalf("Retry-After ignored: %v", d)
	}
	busy.after = time.Hour
	if d := c.backoff(1, &busy); d != time.Second {
		t.Fatalf("Retry-After not capped at RetryMax: %v", d)
	}
}

// busyError stands in for the mail client's error, which the consumer
// knows only by its RetryAfter method.
type busyError struct{ after time.Duration }

func (e *busyError) Error() string             { return "busy" }
func (e *busyError) Unwrap() error             { return errs.ErrUnavailable }
func (e *busyError) RetryAfter() time.Duration { return e.after }

func TestEventsDecodeAsDocumented(t *testing.T) {
	cmd, err := decode([]byte(validEvent))
	b, _ := json.Marshal(cmd)
	if err != nil || cmd.TenantID != "t1" || cmd.Template != "order_shipped" || len(cmd.Params) != 1 {
		t.Fatalf("got %s, %v", b, err)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// captureLogs replaces the default logger, so tests that use it must not run in
// parallel.
func captureLogs(t *testing.T) *syncBuffer {
	buf := &syncBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}
