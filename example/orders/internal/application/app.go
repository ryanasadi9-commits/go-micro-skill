package application

import (
	"context"
	"fmt"
	"slices"

	"github.com/MicahParks/keyfunc/v3"
	"golang.org/x/sync/errgroup"

	"github.com/yourorg/orders/configs"
	"github.com/yourorg/orders/internal/adapter/inbound/auth"
	"github.com/yourorg/orders/internal/adapter/inbound/grpcapi"
	"github.com/yourorg/orders/internal/adapter/inbound/httpapi"
	"github.com/yourorg/orders/internal/adapter/outbound/postgres"
	"github.com/yourorg/orders/internal/service"
)

type App struct {
	servers []server
	closers []func() // released in reverse order once every server stopped
}

// server runs until ctx ends, then drains and returns.
type server interface {
	Run(ctx context.Context) error
}

// New releases what it already opened when a step fails. ctx bounds startup and
// the lifetime of background work such as key refresh.
func New(ctx context.Context) (_ *App, err error) {
	cfg, err := configs.Load()
	if err != nil {
		return nil, err
	}
	a := &App{}
	defer func() {
		if err != nil {
			a.release()
		}
	}()

	pool, err := postgres.NewPool(ctx, cfg.DB)
	if err != nil {
		return nil, err
	}
	a.closers = append(a.closers, pool.Close)

	verifier, err := newVerifier(ctx, cfg.Auth)
	if err != nil {
		return nil, err
	}

	orders := service.NewOrderService(postgres.NewOrderRepository(pool), service.NewID)
	// This example exposes both transports. Wire only the ones your service has.
	a.servers = []server{
		grpcapi.NewServer(cfg.GRPC, cfg.Shutdown, verifier, orders),
		httpapi.NewServer(cfg.HTTP, cfg.Shutdown, verifier, orders),
	}
	return a, nil
}

// Run runs every server until ctx ends or one fails, waits for all of them
// to drain, then releases the dependencies. It returns the first failure.
func (a *App) Run(ctx context.Context) error {
	defer a.release()
	g, ctx := errgroup.WithContext(ctx)
	for _, s := range a.servers {
		g.Go(func() error { return s.Run(ctx) })
	}
	return g.Wait()
}

func (a *App) release() {
	for _, c := range slices.Backward(a.closers) {
		c()
	}
}

// newVerifier is the deployment-specific part: replace it if your platform
// proves identity another way, such as mTLS or a gateway-signed assertion.
func newVerifier(ctx context.Context, cfg configs.Auth) (*auth.JWTVerifier, error) {
	// By default keyfunc starts even when the first key fetch fails, and every
	// request would then fail as unauthenticated. Fail startup instead.
	failFast := false
	keys, err := keyfunc.NewDefaultOverrideCtx(ctx, []string{cfg.JWKSURL}, keyfunc.Override{
		NoErrorReturnFirstHTTPReq: &failFast,
	})
	if err != nil {
		return nil, fmt.Errorf("load token signing keys: %w", err)
	}
	return auth.NewJWTVerifier(cfg.Issuer, cfg.Audience, keys.Keyfunc), nil
}
