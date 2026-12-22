// Package jobs runs periodic work once per period across every replica of a
// service.
package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

type Job struct {
	Name  string
	Every time.Duration
	// Run must be safe to repeat: a run cut short is not retried before the
	// next period.
	Run func(ctx context.Context) error
}

// Claimer decides which replica runs a job. Claim reports whether this caller
// may run name now: true at most once per every, whoever asks, restarts
// included.
type Claimer interface {
	Claim(ctx context.Context, name string, every time.Duration) (bool, error)
}

type Scheduler struct {
	claimer Claimer
	jobs    []Job
}

func NewScheduler(claimer Claimer, jobs ...Job) *Scheduler {
	return &Scheduler{claimer: claimer, jobs: jobs}
}

// Run runs each job until ctx ends, then waits for the runs in hand.
func (s *Scheduler) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	for _, j := range s.jobs {
		wg.Go(func() { s.repeat(ctx, j) })
	}
	wg.Wait()
	return nil
}

// repeat asks often, a tenth of the period, so that a replica that joins late
// still runs the job close to when it is due.
func (s *Scheduler) repeat(ctx context.Context, j Job) {
	ticker := time.NewTicker(min(max(j.Every/10, time.Millisecond), time.Minute))
	defer ticker.Stop()
	for {
		s.try(ctx, j)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// try bounds a run by the period, so a slow run cannot overlap the next one.
func (s *Scheduler) try(ctx context.Context, j Job) {
	if ctx.Err() != nil {
		return
	}
	claimed, err := s.claimer.Claim(ctx, j.Name, j.Every)
	if err != nil {
		slog.ErrorContext(ctx, "job claim failed", "job", j.Name, "error", err)
		return
	}
	if !claimed {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, j.Every)
	defer cancel()
	if err := j.Run(ctx); err != nil {
		slog.ErrorContext(ctx, "job failed", "job", j.Name, "error", err)
	}
}
