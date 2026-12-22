// Package grpcserver serves gRPC with deny-by-default access, error mapping and
// logging, panic recovery, call deadlines, health and a graceful drain.
package grpcserver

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

	"github.com/yourorg/common/config"
	"github.com/yourorg/orders/pkg/auth"
)

type Config struct {
	Addr                  string        `env:"GRPC_ADDR"`
	CallTimeout           time.Duration `env:"GRPC_CALL_TIMEOUT"`
	MaxRecvBytes          int           `env:"GRPC_MAX_RECV_BYTES"`
	MaxStreamsPerConn     uint32        `env:"GRPC_MAX_STREAMS_PER_CONN"`
	MaxConnectionAge      time.Duration `env:"GRPC_MAX_CONNECTION_AGE"`
	MaxConnectionAgeGrace time.Duration `env:"GRPC_MAX_CONNECTION_AGE_GRACE"`
}

type Options struct {
	Config      Config
	Shutdown    config.Shutdown
	ErrorDomain string // qualifies published reasons (google.rpc.ErrorInfo.domain)
	Verifier    auth.Verifier
	Policies    map[string]auth.Policy // by full method name; a missing method is denied
	Register    func(*grpc.Server)
}

type Server struct {
	srv      *grpc.Server
	health   *health.Server
	verifier auth.Verifier
	policies map[string]auth.Policy
	addr     string
	shutdown config.Shutdown

	draining   context.Context // canceled when the drain starts
	endStreams context.CancelFunc
}

// New builds the server. Every call passes through, outermost first: error
// mapping and logging, panic recovery, the call deadline (unary only),
// deny-by-default authentication and, for streams, the drain.
func New(o Options) *Server {
	s := &Server{
		health:   health.NewServer(),
		verifier: o.Verifier,
		policies: o.Policies,
		addr:     o.Config.Addr,
		shutdown: o.Shutdown,
	}
	s.draining, s.endStreams = context.WithCancel(context.Background())
	s.srv = grpc.NewServer(
		grpc.MaxRecvMsgSize(o.Config.MaxRecvBytes),
		// The default is unlimited, and health Watch is a public stream.
		grpc.MaxConcurrentStreams(o.Config.MaxStreamsPerConn),
		grpc.KeepaliveParams(keepalive.ServerParameters{
			MaxConnectionAge:      o.Config.MaxConnectionAge,      // spreads long-lived clients over new replicas
			MaxConnectionAgeGrace: o.Config.MaxConnectionAgeGrace, // lets the calls in flight finish
		}),
		grpc.ChainUnaryInterceptor(
			UnaryErrors(o.ErrorDomain),
			unaryRecover,
			unaryDeadline(o.Config.CallTimeout),
			s.unaryAuth,
		),
		grpc.ChainStreamInterceptor(StreamErrors(o.ErrorDomain), streamRecover, s.streamAuth, s.streamDrain),
	)
	o.Register(s.srv)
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

// Info lists the registered services, which a test compares with the policies.
func (s *Server) Info() map[string]grpc.ServiceInfo { return s.srv.GetServiceInfo() }
