package jetconsumer_test

import (
	"bytes"
	"context"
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
	"github.com/yourorg/notifications/pkg/jetconsumer"
	"github.com/yourorg/notifications/pkg/natstest"
)

var testConfig = jetconsumer.Config{
	Stream: "WORK", Durable: "worker", Subject: "work.requested",
	DeadSubject: "work.dead", Workers: 2, AckWait: 3 * time.Second, HandleTimeout: time.Second,
	MaxAttempts: 3, RetryBase: 10 * time.Millisecond, RetryMax: 50 * time.Millisecond,
}

// recorder counts the calls of the handler under test.
type recorder struct {
	mu    sync.Mutex
	calls [][]byte
	fn    func(ctx context.Context, call int, data []byte) error
}

func (r *recorder) handle(ctx context.Context, data []byte) error {
	r.mu.Lock()
	r.calls = append(r.calls, data)
	call := len(r.calls)
	r.mu.Unlock()
	if r.fn == nil {
		return nil
	}
	return r.fn(ctx, call, data)
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

type harness struct {
	ns     natstest.Server
	js     jetstream.JetStream
	cancel context.CancelFunc
	done   chan error
}

func start(t *testing.T, cfg jetconsumer.Config, r *recorder) *harness {
	t.Helper()
	ns := natstest.Start(t)
	_, js := ns.Connect(t)
	streams(t, js)
	c, err := jetconsumer.New(t.Context(), js, cfg, r.handle)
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

func streams(t *testing.T, js jetstream.JetStream) {
	t.Helper()
	natstest.Stream(t, js, "WORK", testConfig.Subject)
	natstest.Stream(t, js, "WORK_DEAD", testConfig.DeadSubject)
}

func (h *harness) publish(t *testing.T, data string) {
	t.Helper()
	if _, err := h.js.Publish(t.Context(), testConfig.Subject, []byte(data)); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) waitUntilSettled(t *testing.T) {
	t.Helper()
	natstest.Eventually(t, func() bool {
		s, err := h.js.Stream(t.Context(), testConfig.Stream)
		if err != nil {
			return false
		}
		info, err := s.Info(t.Context())
		return err == nil && info.State.Msgs == 0
	})
}

func (h *harness) deadLetters(t *testing.T, want int) []jetstream.Msg {
	t.Helper()
	return natstest.Fetch(t, h.js, "WORK_DEAD", want)
}

func TestHandlesAndAcknowledges(t *testing.T) {
	r := &recorder{}
	h := start(t, testConfig, r)
	h.publish(t, "job-1")
	h.waitUntilSettled(t)
	if r.count() != 1 || string(r.calls[0]) != "job-1" {
		t.Fatalf("got %q", r.calls)
	}
}

func TestRetriesTransientFailures(t *testing.T) {
	logs := captureLogs(t)
	r := &recorder{fn: func(_ context.Context, call int, _ []byte) error {
		if call == 1 {
			return errs.ErrUnavailable
		}
		return nil
	}}
	h := start(t, testConfig, r)
	h.publish(t, "private-payload")
	h.waitUntilSettled(t)
	if r.count() != 2 {
		t.Fatalf("handled %d times, want a retry", r.count())
	}
	if !strings.Contains(logs.String(), `"level":"WARN","msg":"message failed, will retry"`) ||
		strings.Contains(logs.String(), "private-payload") {
		t.Fatalf("logs: %s", logs)
	}
}

func TestDeadLettersWhatCannotSucceed(t *testing.T) {
	logs := captureLogs(t)
	invalid := errs.New(errs.Invalid, "INVALID_JOB", "bad job")
	r := &recorder{fn: func(context.Context, int, []byte) error { return invalid }}
	h := start(t, testConfig, r)
	h.publish(t, "job-1")
	h.waitUntilSettled(t)
	dead := h.deadLetters(t, 1)[0]
	if dead.Headers().Get("Dead-Letter-Reason") != "INVALID_JOB" || dead.Headers().Get("Dead-Letter-Attempts") != "1" ||
		r.count() != 1 {
		t.Fatalf("headers %v after %d deliveries", dead.Headers(), r.count())
	}
	if !strings.Contains(logs.String(), `"level":"ERROR","msg":"message dead-lettered"`) {
		t.Fatalf("logs: %s", logs)
	}
}

func TestDeadLettersAfterTheLastAttempt(t *testing.T) {
	r := &recorder{fn: func(context.Context, int, []byte) error { return errs.ErrUnavailable }}
	h := start(t, testConfig, r)
	h.publish(t, "job-1")
	h.waitUntilSettled(t)
	dead := h.deadLetters(t, 1)[0]
	if r.count() != 3 || dead.Headers().Get("Dead-Letter-Attempts") != "3" || string(dead.Data()) != "job-1" {
		t.Fatalf("%d deliveries, headers %v", r.count(), dead.Headers())
	}
}

// A message that fails must not hold back the ones behind it. One worker and a
// handle timeout far longer than the test waits: a consumer that retried the
// message in place would still be on it when the test gives up.
func TestAFailingMessageDoesNotBlockTheOthers(t *testing.T) {
	cfg := testConfig
	cfg.Workers, cfg.MaxAttempts, cfg.RetryBase, cfg.RetryMax = 1, 1000, time.Second, time.Minute
	cfg.HandleTimeout, cfg.AckWait = time.Minute, 2*time.Minute
	var mu sync.Mutex
	done := map[string]bool{}
	r := &recorder{fn: func(_ context.Context, _ int, data []byte) error {
		if string(data) == "poison" {
			return errs.ErrUnavailable
		}
		mu.Lock()
		defer mu.Unlock()
		done[string(data)] = true
		return nil
	}}
	h := start(t, cfg, r)
	for _, data := range []string{"poison", "a", "b", "c"} {
		h.publish(t, data)
	}
	natstest.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(done) == 3
	})
}

// While the dead-letter stream is gone, the message is redelivered past its
// last attempt. Each redelivery only copies it again, so the attempts stay at
// the limit however long the dead-letter stream is down.
func TestFailedDeadLetterIsCopiedAgainWithoutHandling(t *testing.T) {
	logs := captureLogs(t)
	r := &recorder{fn: func(context.Context, int, []byte) error { return errs.ErrUnavailable }}
	h := start(t, testConfig, r)
	if err := h.js.DeleteStream(t.Context(), "WORK_DEAD"); err != nil {
		t.Fatal(err)
	}
	h.publish(t, "job-1")
	natstest.Eventually(t, func() bool { return strings.Count(logs.String(), "dead-letter publish failed") >= 3 })
	if r.count() != 3 {
		t.Fatalf("%d deliveries after the last attempt's dead letter failed, want 3", r.count())
	}
	streams(t, h.js) // the platform repairs it
	h.waitUntilSettled(t)
	dead := h.deadLetters(t, 1)[0]
	if r.count() != 3 || dead.Headers().Get("Dead-Letter-Reason") != "ATTEMPTS_EXHAUSTED" ||
		string(dead.Data()) != "job-1" {
		t.Fatalf("%d deliveries, headers %v", r.count(), dead.Headers())
	}
}

func TestPanicsAreRetriedThenDeadLettered(t *testing.T) {
	logs := captureLogs(t)
	r := &recorder{fn: func(_ context.Context, call int, _ []byte) error {
		if call <= 3 {
			panic("bug")
		}
		return nil
	}}
	h := start(t, testConfig, r)
	h.publish(t, "job-1")
	h.waitUntilSettled(t)
	if h.deadLetters(t, 1)[0].Headers().Get("Dead-Letter-Reason") != "INTERNAL" {
		t.Fatal("wrong reason")
	}
	h.publish(t, "job-2") // the worker survived
	h.waitUntilSettled(t)
	if r.count() != 4 || !strings.Contains(logs.String(), `"msg":"handler panic"`) {
		t.Fatalf("%d deliveries, logs: %s", r.count(), logs)
	}
}

type secretCommand struct{ To, Code string }

// TestPanicValuesStayOutOfTheLogs panics with values that hold synthetic
// personal data, the way a careless panic(fmt.Sprintf(...)) or a panic(cmd)
// would, and checks that no log line repeats them. A runtime error holds no
// request data, so its message is logged.
func TestPanicValuesStayOutOfTheLogs(t *testing.T) {
	const address, code = "secret.recipient@example.test", "SYNTHETIC-SECRET-CODE"
	cmd := secretCommand{To: address, Code: code}
	cfg := testConfig
	cfg.MaxAttempts = 1
	for _, tc := range []struct {
		name, panicType string
		panics          func()
	}{
		{"string", `"panic_type":"string"`, func() { panic("cannot send to " + address + " with " + code) }},
		{"error", `"panic_type":"*fmt.wrapError"`, func() { panic(fmt.Errorf("render %s: %w", code, errors.New(address))) }},
		{"struct", `"panic_type":"jetconsumer_test.secretCommand"`, func() { panic(cmd) }},
		{"pointer", `"panic_type":"*jetconsumer_test.secretCommand"`, func() { panic(&cmd) }},
		{"runtime error", `"panic":"runtime error: index out of range [1] with length 1"`, func() {
			values := []string{code}
			i := len(values)
			_ = values[i] // out of range: the message holds the numbers, not the value
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			h := start(t, cfg, &recorder{fn: func(context.Context, int, []byte) error { tc.panics(); return nil }})
			h.publish(t, "job-1")
			h.waitUntilSettled(t)
			out := logs.String()
			if strings.Contains(out, address) || strings.Contains(out, code) {
				t.Fatalf("a panic value reached the logs: %s", out)
			}
			if !strings.Contains(out, tc.panicType) || !strings.Contains(out, `"stack":"goroutine`) {
				t.Fatalf("want %s and the stack: %s", tc.panicType, out)
			}
		})
	}
}

func TestShutdownFinishesTheMessagesInHand(t *testing.T) {
	release := make(chan struct{})
	r := &recorder{fn: func(ctx context.Context, _ int, _ []byte) error {
		<-release
		return ctx.Err() // shutdown must not cancel the message in hand
	}}
	h := start(t, testConfig, r)
	h.publish(t, "job-1")
	natstest.Eventually(t, func() bool { return r.count() == 1 })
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
	r := &recorder{fn: func(context.Context, int, []byte) error {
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
	h := start(t, testConfig, r)
	for i := range 6 {
		h.publish(t, fmt.Sprint("job-", i))
	}
	h.waitUntilSettled(t)
	if r.count() != 6 || peak != testConfig.Workers {
		t.Fatalf("%d deliveries, peak %d", r.count(), peak)
	}
}

func TestLosingTheBrokerEndsRun(t *testing.T) {
	h := start(t, testConfig, &recorder{})
	h.publish(t, "job-1") // then every worker waits in a fetch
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
	cfg := jetconsumer.Config{RetryBase: 100 * time.Millisecond, RetryMax: time.Second}
	for attempt := uint64(1); attempt <= 40; attempt++ {
		ceiling := min(100*time.Millisecond<<min(attempt-1, 20), time.Second)
		if d := cfg.Backoff(attempt, errs.ErrUnavailable); d < 0 || d >= ceiling {
			t.Fatalf("attempt %d: %v, want under %v", attempt, d, ceiling)
		}
	}
	busy := busyError{after: 700 * time.Millisecond}
	if d := cfg.Backoff(1, &busy); d < 700*time.Millisecond {
		t.Fatalf("Retry-After ignored: %v", d)
	}
	busy.after = time.Hour
	if d := cfg.Backoff(1, &busy); d != time.Second {
		t.Fatalf("Retry-After not capped at RetryMax: %v", d)
	}
}

// busyError stands in for a client's error, which the consumer knows only by
// its RetryAfter method.
type busyError struct{ after time.Duration }

func (e *busyError) Error() string             { return "busy" }
func (e *busyError) Unwrap() error             { return errs.ErrUnavailable }
func (e *busyError) RetryAfter() time.Duration { return e.after }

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
