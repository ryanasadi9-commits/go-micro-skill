package grpcapi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"

	ordersv1 "github.com/yourorg/contracts/gen/orders/v1"
	"github.com/yourorg/orders/configs"
	"github.com/yourorg/orders/internal/adapter/inbound/auth"
	"github.com/yourorg/orders/internal/port/inbound/commands"
)

type Server struct {
	srv      *grpc.Server
	health   *health.Server
	verifier auth.Verifier
	addr     string
	shutdown configs.Shutdown

	draining   context.Context // canceled when the drain starts
	endStreams context.CancelFunc
}

// NewServer registers the API. Every call passes through, outermost first:
// error mapping and logging, panic recovery, the call deadline (unary only),
// deny-by-default authentication and, for streams, the drain.
func NewServer(cfg configs.GRPC, shutdown configs.Shutdown, verifier auth.Verifier, orders commands.OrderCommands) *Server {
	s := &Server{health: health.NewServer(), verifier: verifier, addr: cfg.Addr, shutdown: shutdown}
	s.draining, s.endStreams = context.WithCancel(context.Background())
	s.srv = grpc.NewServer(
		grpc.MaxRecvMsgSize(cfg.MaxRecvBytes),
		grpc.MaxConcurrentStreams(cfg.MaxStreamsPerConn), // the default is unlimited, and health Watch is a public stream
		grpc.KeepaliveParams(keepalive.ServerParameters{
			MaxConnectionAge:      cfg.MaxConnectionAge,      // spreads long-lived clients over new replicas
			MaxConnectionAgeGrace: cfg.MaxConnectionAgeGrace, // lets the calls in flight finish
		}),
		grpc.ChainUnaryInterceptor(unaryErrors, unaryRecover, unaryDeadline(cfg.CallTimeout), s.unaryAuth),
		grpc.ChainStreamInterceptor(streamErrors, streamRecover, s.streamAuth, s.streamDrain),
	)
	ordersv1.RegisterOrderServiceServer(s.srv, orderServer{orders: orders})
	healthpb.RegisterHealthServer(s.srv, s.health)
	s.health.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
	return s
}

// Run serves until ctx is canceled, then drains: health reports
// NOT_SERVING, Run waits DrainDelay so load balancers stop sending new
// calls, then stops gracefully within Timeout and cancels whatever is left.
// It returns an error if serving fails or the drain runs out of time.
func (s *Server) Run(ctx context.Context) error {
	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", s.addr)
	if err != nil {
		return fmt.Errorf("grpc listen on %s: %w", s.addr, err)
	}
	return s.Serve(ctx, lis)
}

func (s *Server) Serve(ctx context.Context, lis net.Listener) error {
	served := make(chan error, 1)
	go func() { served <- s.srv.Serve(lis) }()
	s.health.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)

	select {
	case err := <-served:
		return fmt.Errorf("grpc serve: %w", err)
	case <-ctx.Done():
	}

	s.health.Shutdown() // every service reports NOT_SERVING from now on
	time.Sleep(s.shutdown.DrainDelay)
	s.endStreams() // open streams, such as health Watch, end with Unavailable

	stopped := make(chan struct{})
	go func() {
		s.srv.GracefulStop()
		close(stopped)
	}()
	timer := time.NewTimer(s.shutdown.Timeout)
	defer timer.Stop()
	select {
	case <-stopped:
		return nil
	case <-timer.C:
		s.srv.Stop() // cancels the calls still running
		<-stopped
		return errors.New("grpc: graceful stop timed out, remaining calls were canceled")
	}
}
