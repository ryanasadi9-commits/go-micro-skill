package jobs

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresClaimer records each run's start in the job_runs table, with the
// database's clock, so replicas with skewed clocks still agree. It needs no
// session lock, so it works behind a pooler.
type PostgresClaimer struct {
	pool *pgxpool.Pool
}

func NewPostgresClaimer(pool *pgxpool.Pool) *PostgresClaimer {
	return &PostgresClaimer{pool: pool}
}

// Claim relies on the row lock of ON CONFLICT DO UPDATE: of two replicas
// asking at once, the second sees the first's start time and claims nothing.
func (c *PostgresClaimer) Claim(ctx context.Context, name string, every time.Duration) (bool, error) {
	tag, err := c.pool.Exec(ctx, `
		INSERT INTO job_runs (name, started_at) VALUES ($1, now())
		ON CONFLICT (name) DO UPDATE SET started_at = now()
		 WHERE job_runs.started_at <= now() - make_interval(secs => $2)`,
		name, every.Seconds())
	if err != nil {
		return false, fmt.Errorf("claim job %s: %w", name, err)
	}
	return tag.RowsAffected() == 1, nil
}
