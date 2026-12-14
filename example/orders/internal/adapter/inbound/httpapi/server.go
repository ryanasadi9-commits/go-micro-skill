package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/yourorg/orders/configs"
	"github.com/yourorg/orders/internal/adapter/inbound/auth"
	"github.com/yourorg/orders/internal/port/inbound/commands"
)

type Server struct {
	srv      *http.Server
	shutdown configs.Shutdown
	ready    atomic.Bool
}

// Routes are registered only from this table, so none can exist without a
// policy.
type route struct {
	pattern string // ServeMux pattern: "METHOD /path/{wildcard}"
	policy  policy
	handle  handlerFunc
}

func NewServer(cfg configs.HTTP, shutdown configs.Shutdown, verifier auth.Verifier, orders commands.OrderCommands) *Server {
	s := &Server{shutdown: shutdown}
	mux := http.NewServeMux()
	for _, rt := range s.routes(orderHandler{orders: orders, maxBody: cfg.MaxBodyBytes}) {
		mux.Handle(rt.pattern, guard(verifier, rt.policy, rt.handle))
	}
	s.srv = &http.Server{
		Addr:              cfg.Addr,
		Handler:           withDeadline(cfg.RequestTimeout, mux),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    cfg.MaxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
	}
	return s
}

// api/openapi.yaml documents the same routes and access rules, and a test
// compares the two.
func (s *Server) routes(h orderHandler) []route {
	return []route{
		{"POST /v1/orders", policy{action: "orders.place"}, h.placeOrder},
		{"POST /v1/orders/{id}/cancel", policy{action: "orders.cancel"}, h.cancelOrder},
		{"GET /v1/orders/{id}", policy{action: "orders.read"}, h.getOrder},
		{"GET /livez", policy{public: true}, s.livez},
		{"GET /readyz", policy{public: true}, s.readyz},
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.srv.Handler.ServeHTTP(w, r)
}

// Run serves until ctx is canceled, then drains: /readyz fails, Run waits
// DrainDelay so load balancers stop sending requests, then shuts down
// within Timeout and closes the connections still busy.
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
	s.ready.Store(true)

	select {
	case err := <-served:
		return fmt.Errorf("http serve: %w", err)
	case <-ctx.Done():
	}

	s.ready.Store(false)
	time.Sleep(s.shutdown.DrainDelay)

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.shutdown.Timeout)
	defer cancel()
	if err := s.srv.Shutdown(stopCtx); err != nil {
		_ = s.srv.Close() // best effort: the error that matters is the timeout
		return fmt.Errorf("http: graceful shutdown timed out: %w", err)
	}
	return nil
}

func (s *Server) livez(w http.ResponseWriter, _ *http.Request) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) readyz(w http.ResponseWriter, _ *http.Request) error {
	if !s.ready.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return nil
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
