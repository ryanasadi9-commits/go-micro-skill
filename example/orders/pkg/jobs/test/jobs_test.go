package jobs_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yourorg/orders/pkg/jobs"
	"github.com/yourorg/orders/pkg/pgtest"
)

// sharedClaims behaves as the database does for every replica that shares it.
type sharedClaims struct {
	mu      sync.Mutex
	started map[string]time.Time
}

func (c *sharedClaims) Claim(_ context.Context, name string, every time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if last, ok := c.started[name]; ok && time.Since(last) < every {
		return false, nil
	}
	c.started[name] = time.Now()
	return true, nil
}

// Three replicas start together and run for three periods: the job runs once
// per period, not once per replica.
func TestAJobRunsOncePerPeriodAcrossReplicas(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		claims := &sharedClaims{started: map[string]time.Time{}}
		var runs atomic.Int32
		job := jobs.Job{Name: "report", Every: time.Hour, Run: func(context.Context) error {
			runs.Add(1)
			return errors.New("a failed run waits for the next period too")
		}}
		ctx, stop := context.WithCancel(t.Context())
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() { _ = jobs.NewScheduler(claims, job).Run(ctx) })
		}
		time.Sleep(2*time.Hour + time.Minute)
		stop()
		wg.Wait()
		if got := runs.Load(); got != 3 {
			t.Fatalf("%d runs in 3 periods, want 3", got)
		}
	})
}

func TestPostgresClaimerAdmitsOneReplicaPerPeriod(t *testing.T) {
	pool := pgtest.New(t, "migrations/postgres")
	first, second := jobs.NewPostgresClaimer(pool), jobs.NewPostgresClaimer(pool)
	claim := func(c *jobs.PostgresClaimer, every time.Duration) bool {
		t.Helper()
		ok, err := c.Claim(t.Context(), "report", every)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !claim(first, time.Hour) {
		t.Fatal("the first claim of a job must win")
	}
	if claim(second, time.Hour) || claim(first, time.Hour) {
		t.Fatal("a second claim in the same period must lose, from any replica")
	}
	time.Sleep(20 * time.Millisecond)
	if !claim(second, 10*time.Millisecond) {
		t.Fatal("the job must be claimable again once its period has passed")
	}
}
