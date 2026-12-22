package application

import (
	"context"
	"log/slog"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/yourorg/orders/configs"
	"github.com/yourorg/orders/internal/adapter/inbound/grpcapi"
	"github.com/yourorg/orders/internal/adapter/inbound/httpapi"
	"github.com/yourorg/orders/internal/adapter/outbound/postgres"
	"github.com/yourorg/orders/internal/service"
	"github.com/yourorg/orders/pkg/auth"
	"github.com/yourorg/orders/pkg/idempotency"
	"github.com/yourorg/orders/pkg/jobs"
	"github.com/yourorg/orders/pkg/pgdb"
)

type App struct {
	components []component
	closers    []func() // released in reverse order once every component stopped
}

// component runs until ctx ends, then drains and returns.
type component interface {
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

	pool, err := pgdb.NewPool(ctx, cfg.DB)
	if err != nil {
		return nil, err
	}
	a.closers = append(a.closers, pool.Close)

	// Replace this if your platform proves identity another way, such as mTLS
	// or a gateway-signed assertion.
	verifier, err := auth.NewJWKSVerifier(ctx, cfg.Auth.Issuer, cfg.Auth.Audience, cfg.Auth.JWKSURL)
	if err != nil {
		return nil, err
	}

	orders := service.NewOrderService(postgres.NewOrderRepository(pool), service.NewID)
	// This example exposes both transports. Wire only the ones your service has.
	a.components = []component{
		grpcapi.NewServer(cfg.GRPC, cfg.Shutdown, verifier, orders),
		httpapi.NewServer(cfg.HTTP, cfg.Shutdown, verifier, orders),
		jobs.NewScheduler(jobs.NewPostgresClaimer(pool), deleteOldKeys(pool, cfg.Retention)),
	}
	return a, nil
}

// Run runs every component until ctx ends or one fails, waits for all of them
// to drain, then releases the dependencies. It returns the first failure.
func (a *App) Run(ctx context.Context) error {
	defer a.release()
	g, ctx := errgroup.WithContext(ctx)
	for _, c := range a.components {
		g.Go(func() error { return c.Run(ctx) })
	}
	return g.Wait()
}

func (a *App) release() {
	for _, c := range slices.Backward(a.closers) {
		c()
	}
}

// deleteBatch keeps each delete short.
const deleteBatch = 1000

func deleteOldKeys(pool *pgxpool.Pool, r configs.Retention) jobs.Job {
	return jobs.Job{
		Name:  "delete-old-idempotency-keys",
		Every: r.CleanupEvery,
		Run: func(ctx context.Context) error {
			deleted, err := idempotency.Prune(ctx, pool, r.IdempotencyKeys, deleteBatch)
			if deleted > 0 {
				slog.InfoContext(ctx, "deleted old idempotency keys", "count", deleted)
			}
			return err
		},
	}
}
