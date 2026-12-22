// Package httpserver serves a service's routes: it answers handler errors as
// JSON, recovers panics, bounds each request and drains on shutdown.
package httpserver

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/yourorg/common/config"
)

type Config struct {
	Addr              string        `env:"HTTP_ADDR"`
	RequestTimeout    time.Duration `env:"HTTP_REQUEST_TIMEOUT"`
	ReadHeaderTimeout time.Duration `env:"HTTP_READ_HEADER_TIMEOUT"`
	ReadTimeout       time.Duration `env:"HTTP_READ_TIMEOUT"`
	WriteTimeout      time.Duration `env:"HTTP_WRITE_TIMEOUT"`
	IdleTimeout       time.Duration `env:"HTTP_IDLE_TIMEOUT"`
	MaxHeaderBytes    int           `env:"HTTP_MAX_HEADER_BYTES"`
}

type Route struct {
	Pattern string // ServeMux pattern: "METHOD /path/{wildcard}"
	Handle  HandlerFunc
}

// Health serves the liveness and readiness routes. A server reports ready
// while it serves, and not ready from the start of its drain.
type Health struct {
	ready atomic.Bool
}

func (h *Health) Livez(w http.ResponseWriter, _ *http.Request) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Health) Readyz(w http.ResponseWriter, _ *http.Request) error {
	if !h.ready.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return nil
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type Options struct {
	Config   Config
	Shutdown config.Shutdown
	Health   *Health
	Respond  Responder // nil means Respond
	Routes   []Route
}

type Server struct {
	srv      *http.Server
	shutdown config.Shutdown
	health   *Health
}

func New(o Options) *Server {
	respond := o.Respond
	if respond == nil {
		respond = Respond
	}
	mux := http.NewServeMux()
	for _, rt := range o.Routes {
		mux.Handle(rt.Pattern, handler{handle: rt.Handle, respond: respond})
	}
	return &Server{
		shutdown: o.Shutdown,
		health:   o.Health,
		srv: &http.Server{
			Addr:              o.Config.Addr,
			Handler:           withDeadline(o.Config.RequestTimeout, mux),
			ReadHeaderTimeout: o.Config.ReadHeaderTimeout,
			ReadTimeout:       o.Config.ReadTimeout,
			WriteTimeout:      o.Config.WriteTimeout,
			IdleTimeout:       o.Config.IdleTimeout,
			MaxHeaderBytes:    o.Config.MaxHeaderBytes,
			ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
		},
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.srv.Handler.ServeHTTP(w, r)
}

// Run serves until ctx is canceled, then drains: readiness fails, Run waits
// DrainDelay so load balancers stop sending requests, then shuts down within
// Timeout and closes the connections still busy.
func (s *Server) Run(ctx context.Context) error {
	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", s.srv.Addr)
	if err != nil {
		return fmt.Errorf("http listen on %s: %w", s.srv.Addr, err)
	}
	return s.Serve(ctx, lis)
}

func (s *Server) Serve(ctx context.Context, lis net.Listener) error {
	served := make(chan error, 1)
	go func() { served <- s.srv.Serve(lis) }()
	s.health.ready.Store(true)

	select {
	case err := <-served:
		return fmt.Errorf("http serve: %w", err)
	case <-ctx.Done():
	}

	s.health.ready.Store(false)
	time.Sleep(s.shutdown.DrainDelay)

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.shutdown.Timeout)
	defer cancel()
	if err := s.srv.Shutdown(stopCtx); err != nil {
		_ = s.srv.Close() // best effort: the error that matters is the timeout
		return fmt.Errorf("http: graceful shutdown timed out: %w", err)
	}
	return nil
}

// withDeadline bounds each request's context. The server's WriteTimeout is
// the backstop for handlers that ignore ctx.
func withDeadline(d time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), d)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
