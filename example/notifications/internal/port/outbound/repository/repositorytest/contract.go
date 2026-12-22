// Package repositorytest holds the contract of repository.DeliveryRepository
// as a test suite, and Memory, an implementation for tests that need a
// working store. Every implementation runs the same suite, so a test that
// uses Memory can rely on what the NATS adapter does. Only tests import
// this package.
package repositorytest

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/yourorg/notifications/internal/domain"
	"github.com/yourorg/notifications/internal/port/outbound/repository"
)

// DeliveryRepository checks that the repositories newRepo returns keep the
// promises that repository.DeliveryRepository documents. Each subtest asks
// newRepo for an empty repository of its own. Leases are a second long,
// the shortest the NATS adapter supports, so the suite takes a few seconds.
func DeliveryRepository(t *testing.T, newRepo func(t *testing.T) repository.DeliveryRepository) {
	t.Run("a claim and then its record stop every later claim", func(t *testing.T) {
		t.Parallel()
		repo, ctx := newRepo(t), t.Context()
		c, err := repo.Claim(ctx, "t1.e1", time.Minute, attempt("mail"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Claim(
			ctx,
			"t1.e1",
			time.Minute,
			attempt("mail"),
		); !errors.Is(
			err,
			domain.ErrDeliveryInProgress,
		) {
			t.Fatalf("a claim while one is in force: %v", err)
		}
		if err := repo.Complete(ctx, c, "msg-1"); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Claim(
			ctx,
			"t1.e1",
			time.Minute,
			attempt("mail"),
		); !errors.Is(
			err,
			domain.ErrAlreadyDelivered,
		) {
			t.Fatalf("a claim after the record: %v", err)
		}
		if _, err := repo.Claim(ctx, "t1.e2", time.Minute, attempt("mail")); err != nil {
			t.Fatalf("a claim of another key: %v", err)
		}
	})

	t.Run("one of many concurrent claims wins", func(t *testing.T) {
		t.Parallel()
		repo := newRepo(t)
		const n = 8
		failures := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() { _, failures[i] = repo.Claim(t.Context(), "t1.e1", time.Minute, attempt("mail")) })
		}
		wg.Wait()
		won := 0
		for _, err := range failures {
			switch {
			case err == nil:
				won++
			case !errors.Is(err, domain.ErrDeliveryInProgress):
				t.Errorf("a losing claim: %v", err)
			}
		}
		if won != 1 {
			t.Fatalf("%d claims won", won)
		}
	})

	t.Run("a release allows a new claim, and the old claim can do nothing more", func(t *testing.T) {
		t.Parallel()
		repo, ctx := newRepo(t), t.Context()
		old, err := repo.Claim(ctx, "t1.e1", time.Minute, attempt("mail"))
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Release(ctx, old); err != nil {
			t.Fatal(err)
		}
		c, err := repo.Claim(ctx, "t1.e1", time.Minute, attempt("mail"))
		if err != nil {
			t.Fatalf("a claim after the release: %v", err)
		}
		if err := repo.Release(ctx, old); err != nil {
			t.Fatalf("releasing an ended claim: %v", err)
		}
		if err := repo.Complete(ctx, old, "msg-1"); !errors.Is(err, domain.ErrClaimLost) {
			t.Fatalf("completing an ended claim: %v", err)
		}
		if err := repo.Complete(ctx, c, "msg-1"); err != nil {
			t.Fatalf("the old claim's release ended the new one: %v", err)
		}
	})

	t.Run("a claim ends with its lease", func(t *testing.T) {
		t.Parallel()
		repo, ctx := newRepo(t), t.Context()
		stale, err := repo.Claim(ctx, "t1.e1", time.Second, attempt("mail"))
		if err != nil {
			t.Fatal(err)
		}
		// The worker died: after the lease, another one claims the delivery.
		c := claimWhenFree(t, repo, "t1.e1")
		if err := repo.Complete(ctx, stale, "msg-1"); !errors.Is(err, domain.ErrClaimLost) {
			t.Fatalf("completing an expired claim: %v", err)
		}
		if err := repo.Complete(ctx, c, "msg-1"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a record outlives the lease of its claim", func(t *testing.T) {
		t.Parallel()
		repo, ctx := newRepo(t), t.Context()
		c, err := repo.Claim(ctx, "t1.e1", time.Second, attempt("mail"))
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Complete(ctx, c, "msg-1"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2500 * time.Millisecond) // well past the claim's lease
		if _, err := repo.Claim(
			ctx,
			"t1.e1",
			time.Second,
			attempt("mail"),
		); !errors.Is(
			err,
			domain.ErrAlreadyDelivered,
		) {
			t.Fatalf("the record ended with the claim: %v", err)
		}
	})

	t.Run("the first send outlasts releases and leases", func(t *testing.T) {
		t.Parallel()
		repo, ctx := newRepo(t), t.Context()
		first := attempt("mail")
		c, err := repo.Claim(ctx, "t1.e1", time.Second, first)
		if err != nil {
			t.Fatal(err)
		}
		if !same(c.First, first) {
			t.Fatalf("the first claim got %+v, want its own attempt %+v", c.First, first)
		}
		if err := repo.Release(ctx, c); err != nil {
			t.Fatal(err)
		}
		c, err = repo.Claim(ctx, "t1.e1", time.Second, attempt("other"))
		if err != nil || !same(c.First, first) {
			t.Fatalf("after a release: %+v, %v; want %+v", c.First, err, first)
		}
		// The worker died: its lease ends, and the next claim still knows.
		if c = claimWhenFree(t, repo, "t1.e1"); !same(c.First, first) {
			t.Fatalf("after a lease ended: %+v, want %+v", c.First, first)
		}
		if c, err := repo.Claim(
			ctx,
			"t1.e2",
			time.Second,
			attempt("other"),
		); err != nil ||
			c.First.Provider != "other" {
			t.Fatalf("another delivery's first send: %+v, %v", c.First, err)
		}
	})
}

func attempt(provider string) repository.Attempt {
	return repository.Attempt{Provider: provider, Started: time.Now()}
}

func same(a, b repository.Attempt) bool {
	return a.Provider == b.Provider && a.Started.Equal(b.Started)
}

func claimWhenFree(t *testing.T, repo repository.DeliveryRepository, key string) repository.Claim {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := repo.Claim(t.Context(), key, time.Minute, attempt("mail"))
		if err == nil {
			return c
		}
		if !errors.Is(err, domain.ErrDeliveryInProgress) || time.Now().After(deadline) {
			t.Fatalf("claim %s: %v", key, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
