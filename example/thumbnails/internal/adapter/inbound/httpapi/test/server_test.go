package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/errs"
	"github.com/yourorg/common/httpserver"
	"github.com/yourorg/thumbnails/configs"
	"github.com/yourorg/thumbnails/internal/adapter/inbound/httpapi"
	"github.com/yourorg/thumbnails/internal/port/inbound/commands"
)

// The embedded interface stands in for the use cases this fake does not
// implement, so a new use case does not break these tests.
type fakeThumbnails struct {
	commands.ThumbnailCommands
	lastCommand any
	cmd         commands.MakeThumbnailCommand
	upload      []byte
	deadline    time.Time
	res         commands.MakeThumbnailResult
	err         error
	panic       any
}

func (f *fakeThumbnails) MakeThumbnail(
	ctx context.Context,
	cmd commands.MakeThumbnailCommand,
) (commands.MakeThumbnailResult, error) {
	if f.panic != nil {
		panic(f.panic)
	}
	f.cmd, f.lastCommand = cmd, cmd
	f.deadline, _ = ctx.Deadline()
	data, err := io.ReadAll(cmd.Image)
	f.upload = data
	if err != nil {
		return commands.MakeThumbnailResult{}, fmt.Errorf("read image: %w", err)
	}
	return f.res, f.err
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

// Tests that capture logs must not run in parallel.
func captureLogs(t *testing.T) *syncBuffer {
	buf := &syncBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

var testConfig = configs.HTTP{
	Config: httpserver.Config{
		Addr: "127.0.0.1:0", RequestTimeout: time.Second, ReadHeaderTimeout: time.Second, ReadTimeout: time.Second,
		WriteTimeout: 2 * time.Second, IdleTimeout: time.Second, MaxHeaderBytes: 1 << 16,
	},
	MaxBodyBytes: 64,
}

func send(t *testing.T, h http.Handler, method, target string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func errorOf(t *testing.T, rec *httptest.ResponseRecorder) httpserver.ErrorDetail {
	t.Helper()
	var body httpserver.ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body %q: %v", rec.Body, err)
	}
	return body.Error
}

func TestMakeThumbnailTranslatesTheRequestAndTheResult(t *testing.T) {
	f := &fakeThumbnails{res: commands.MakeThumbnailResult{Image: []byte("THUMB"), ContentType: "image/png"}}
	h := httpapi.NewServer(testConfig, config.Shutdown{}, f)
	rec := send(t, h, "POST", "/v1/thumbnails?width=120&height=80", strings.NewReader("IMAGE"))
	if rec.Code != http.StatusOK || rec.Body.String() != "THUMB" {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
	hdr := rec.Header()
	if hdr.Get("Content-Type") != "image/png" || hdr.Get("Content-Length") != "5" ||
		hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers %v", hdr)
	}
	if f.cmd.Width != 120 || f.cmd.Height != 80 || string(f.upload) != "IMAGE" {
		t.Fatalf("the service got %d x %d and %q", f.cmd.Width, f.cmd.Height, f.upload)
	}
	if got := time.Until(f.deadline); got <= 0 || got > testConfig.RequestTimeout {
		t.Fatalf("the service's deadline is %v away, want within the request budget", got)
	}
}

func TestMakeThumbnailSendsUnparsableSizesAsZero(t *testing.T) {
	f := &fakeThumbnails{}
	h := httpapi.NewServer(testConfig, config.Shutdown{}, f)
	send(t, h, "POST", "/v1/thumbnails?width=abc&height=99999999999999999999", strings.NewReader("x"))
	if f.cmd.Width != 0 || f.cmd.Height != 0 {
		t.Fatalf("got %d x %d", f.cmd.Width, f.cmd.Height)
	}
}

type brokenBody struct{ sent bool }

func (b *brokenBody) Read(p []byte) (int, error) {
	if !b.sent {
		b.sent = true
		return copy(p, "abc"), nil
	}
	return 0, io.ErrUnexpectedEOF
}

func TestRequestBodies(t *testing.T) {
	logs := captureLogs(t)
	h := httpapi.NewServer(testConfig, config.Shutdown{}, &fakeThumbnails{})
	tests := []struct {
		name   string
		body   io.Reader
		code   int
		reason string
	}{
		{
			"over the limit",
			strings.NewReader(strings.Repeat("x", int(testConfig.MaxBodyBytes)+1)),
			413,
			"REQUEST_TOO_LARGE",
		},
		{"cut short", &brokenBody{}, 400, "INCOMPLETE_BODY"},
	}
	for _, tt := range tests {
		rec := send(t, h, "POST", "/v1/thumbnails?width=10&height=10", tt.body)
		if got := errorOf(t, rec); rec.Code != tt.code || got.Reason != tt.reason {
			t.Errorf("%s: got %d %+v", tt.name, rec.Code, got)
		}
	}
	if strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Fatalf("a client's broken upload was logged as a server error: %s", logs)
	}
}

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		code    int
		reason  string
		message string
	}{
		{
			"invalid",
			errs.New(errs.Invalid, "INVALID_SIZE", "width and height must be whole numbers from 1 to 1024"),
			400,
			"INVALID_SIZE",
			"width and height must be whole numbers from 1 to 1024",
		},
		{
			"wrapped",
			fmt.Errorf(
				"%w: %w",
				errs.New(errs.Invalid, "CORRUPT_IMAGE", "the image data is damaged or incomplete"),
				io.ErrUnexpectedEOF,
			),
			400,
			"CORRUPT_IMAGE",
			"the image data is damaged or incomplete",
		},
		{
			"busy",
			errs.New(errs.Unavailable, "BUSY", "the service is busy, retry with backoff"),
			503,
			"BUSY",
			"the service is busy, retry with backoff",
		},
		{"internal kind", errs.New(errs.Internal, "ENCODE_FAILED", "encoding failed"), 500, "", "internal error"},
		{"unknown", errors.New("png: invalid format: chunk out of order"), 500, "", "internal error"},
		{"canceled", context.Canceled, 499, "", "request canceled"},
		{"deadline", fmt.Errorf("shrink: %w", context.DeadlineExceeded), 504, "", "deadline exceeded"},
	}
	logs := captureLogs(t)
	f := &fakeThumbnails{}
	h := httpapi.NewServer(testConfig, config.Shutdown{}, f)
	for _, tt := range tests {
		f.err = tt.err
		rec := send(t, h, "POST", "/v1/thumbnails?width=10&height=10", strings.NewReader("x"))
		got := errorOf(t, rec)
		if rec.Code != tt.code || got.Reason != tt.reason || got.Message != tt.message {
			t.Errorf("%s: got %d %+v", tt.name, rec.Code, got)
		}
	}
	out := logs.String()
	if !strings.Contains(out, "chunk out of order") || !strings.Contains(out, `"route":"POST /v1/thumbnails"`) {
		t.Fatalf("server errors must be logged with their text and route: %s", out)
	}
	if strings.Contains(out, "unexpected EOF") {
		t.Fatal("a client error's cause was logged")
	}
}

func TestPanicBecomesInternalAndLogsTheStack(t *testing.T) {
	logs := captureLogs(t)
	h := httpapi.NewServer(testConfig, config.Shutdown{}, &fakeThumbnails{panic: "upload from alice@example.com"})
	rec := send(t, h, "POST", "/v1/thumbnails?width=10&height=10", strings.NewReader("x"))
	if rec.Code != http.StatusInternalServerError || errorOf(t, rec).Message != "internal error" {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	out := logs.String()
	if !strings.Contains(out, `"stack":"goroutine`) || strings.Contains(out, "alice") {
		t.Fatalf("want the stack and not the panic value: %s", out)
	}
}

func TestRoutes(t *testing.T) {
	h := httpapi.NewServer(testConfig, config.Shutdown{}, &fakeThumbnails{})
	if rec := send(t, h, "GET", "/livez", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("livez: %d", rec.Code)
	}
	if rec := send(t, h, "GET", "/v1/thumbnails", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method: %d", rec.Code)
	}
	if rec := send(t, h, "POST", "/v1/images", strings.NewReader("x")); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route: %d", rec.Code)
	}
}

func TestReadinessFollowsTheServer(t *testing.T) {
	s := httpapi.NewServer(
		testConfig,
		config.Shutdown{DrainDelay: 300 * time.Millisecond, Timeout: time.Second},
		&fakeThumbnails{},
	)
	if rec := send(t, s, "GET", "/readyz", nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready before serving: %d", rec.Code)
	}
	var lc net.ListenConfig
	lis, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, lis) }()
	url := "http://" + lis.Addr().String() + "/readyz"
	waitFor(t, url, http.StatusNoContent)
	cancel()
	waitFor(t, url, http.StatusServiceUnavailable) // draining, still answering
	if err := <-done; err != nil {
		t.Fatalf("serve: %v", err)
	}
}

func waitFor(t *testing.T, url string, want int) {
	t.Helper()
	deadline := time.Now().Add(250 * time.Millisecond)
	for {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == want {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never returned %d", url, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
