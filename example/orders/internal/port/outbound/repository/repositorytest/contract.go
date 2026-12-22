// Package repositorytest holds the contract of repository.OrderRepository
// as a test suite, and Memory, an implementation for tests that need
// working storage. Every implementation runs the same suite, so a test that
// uses Memory can rely on what the PostgreSQL adapter does. Only tests
// import this package.
package repositorytest

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/yourorg/orders/internal/domain"
	"github.com/yourorg/orders/internal/port/outbound/repository"
)

// OrderRepository runs the port's contract suite. Each subtest asks newRepo for
// an empty repository of its own.
func OrderRepository(t *testing.T, newRepo func(t *testing.T) repository.OrderRepository) {
	t.Run("concurrent attempts with one key create one order", func(t *testing.T) {
		repo := newRepo(t)
		key := repository.IdempotencyKey{Scoped: "k1", Fingerprint: "f1"}
		const n = 8
		orders := make([]*domain.Order, n)
		for i := range orders {
			orders[i] = newOrder(t, fmt.Sprintf("o%d", i), alice) // a new ID per attempt, as the service makes
		}
		results := make([]repository.OrderOutcome, n)
		failures := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() { results[i], failures[i] = repo.PlaceOrder(t.Context(), "t1", key, created(orders[i])) })
		}
		wg.Wait()
		for i := range n {
			if failures[i] != nil || results[i] != results[0] {
				t.Fatalf("attempt %d got %+v, %v; attempt 0 got %+v", i, results[i], failures[i], results[0])
			}
		}
		for _, o := range orders { // only the winner's order was stored
			_, err := repo.GetOrder(t.Context(), refTo(o))
			if stored := err == nil; stored != (o.ID() == results[0].OrderID) {
				t.Errorf("order %s: stored %v (%v), but the outcome names %s", o.ID(), stored, err, results[0].OrderID)
			}
		}
	})

	t.Run("a replay returns the recorded outcome without running the rules", func(t *testing.T) {
		repo := newRepo(t)
		key := repository.IdempotencyKey{Scoped: "k1", Fingerprint: "f1"}
		first, err := repo.PlaceOrder(t.Context(), "t1", key, created(newOrder(t, "o1", alice)))
		if err != nil {
			t.Fatal(err)
		}
		ran := false
		replay, err := repo.PlaceOrder(t.Context(), "t1", key, func() (*domain.Order, error) {
			ran = true
			return nil, domain.ErrInvalidQuantity // a later release's rules reject the request
		})
		if err != nil || ran || replay != first {
			t.Fatalf("replay: %+v, %v, rules ran: %v; first attempt: %+v", replay, err, ran, first)
		}
	})

	t.Run("a key reused for a different request is refused", func(t *testing.T) {
		repo := newRepo(t)
		if _, err := repo.PlaceOrder(t.Context(), "t1", repository.IdempotencyKey{Scoped: "k1", Fingerprint: "f1"},
			created(newOrder(t, "o1", alice))); err != nil {
			t.Fatal(err)
		}
		_, err := repo.PlaceOrder(t.Context(), "t1", repository.IdempotencyKey{Scoped: "k1", Fingerprint: "f2"},
			created(newOrder(t, "o2", alice)))
		if !errors.Is(err, domain.ErrIdempotencyKeyReused) {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("an update replays after the order changed", func(t *testing.T) {
		repo := newRepo(t)
		o := newOrder(t, "o1", alice, domain.Item{SKU: "B", Quantity: 2}, domain.Item{SKU: "A", Quantity: 1})
		if _, err := repo.PlaceOrder(
			t.Context(),
			"t1",
			repository.IdempotencyKey{Scoped: "p1", Fingerprint: "f"},
			created(o),
		); err != nil {
			t.Fatal(err)
		}
		cancelKey := repository.IdempotencyKey{Scoped: "c1", Fingerprint: "o1"}
		if out, err := repo.UpdateOrder(
			t.Context(),
			cancelKey,
			refTo(o),
			cancel,
		); err != nil ||
			out.Status != domain.OrderCancelled {
			t.Fatalf("cancel: %+v, %v", out, err)
		}
		// The order is no longer PLACED, so running the rule again would fail.
		ran := false
		out, err := repo.UpdateOrder(
			t.Context(),
			cancelKey,
			refTo(o),
			func(o *domain.Order) error { ran = true; return cancel(o) },
		)
		if err != nil || ran || out.Status != domain.OrderCancelled {
			t.Fatalf("replay: %+v, %v, rule ran: %v", out, err, ran)
		}
		got, err := repo.GetOrder(t.Context(), refTo(o))
		if err != nil {
			t.Fatal(err)
		}
		if items := got.Items(); got.Status() != domain.OrderCancelled || len(items) != 2 || items[0].SKU != "B" {
			t.Fatalf("stored order: %s %v, want CANCELLED with the items in their order", got.Status(), items)
		}
	})

	t.Run("a rejected request or change records nothing", func(t *testing.T) {
		repo := newRepo(t)
		placeKey := repository.IdempotencyKey{Scoped: "p0", Fingerprint: "f"}
		reject := func() (*domain.Order, error) { return nil, domain.ErrInvalidQuantity }
		if _, err := repo.PlaceOrder(t.Context(), "t1", placeKey, reject); !errors.Is(err, domain.ErrInvalidQuantity) {
			t.Fatalf("rejected order: got %v", err)
		}
		if _, err := repo.PlaceOrder(t.Context(), "t1", placeKey, created(newOrder(t, "o0", alice))); err != nil {
			t.Fatalf("the corrected request under the same key: %v", err)
		}
		o := newOrder(t, "o1", alice)
		if _, err := repo.PlaceOrder(
			t.Context(),
			"t1",
			repository.IdempotencyKey{Scoped: "p1", Fingerprint: "f"},
			created(o),
		); err != nil {
			t.Fatal(err)
		}
		pay := func(o *domain.Order) error { return o.MoveTo(domain.OrderPaid) }
		if _, err := repo.UpdateOrder(
			t.Context(),
			repository.IdempotencyKey{Scoped: "x", Fingerprint: "o1"},
			refTo(o),
			pay,
		); err != nil {
			t.Fatal(err)
		}
		key := repository.IdempotencyKey{Scoped: "c2", Fingerprint: "o1"}
		runs := 0
		for range 2 { // the rule runs both times: the failure recorded nothing
			_, err := repo.UpdateOrder(
				t.Context(),
				key,
				refTo(o),
				func(o *domain.Order) error { runs++; return cancel(o) },
			)
			if !errors.Is(err, domain.ErrInvalidTransition) {
				t.Fatalf("got %v", err)
			}
		}
		if runs != 2 {
			t.Fatalf("the rule ran %d times, want 2", runs)
		}
	})

	t.Run("an order of another tenant is refused", func(t *testing.T) {
		repo := newRepo(t)
		key := repository.IdempotencyKey{Scoped: "k1", Fingerprint: "f1"}
		other := newOrder(t, "o1", domain.Owner{TenantID: "t2", CustomerID: "alice"})
		if _, err := repo.PlaceOrder(t.Context(), "t1", key, created(other)); err == nil {
			t.Fatal("stored another tenant's order under t1's key")
		}
		if _, err := repo.GetOrder(t.Context(), refTo(other)); !errors.Is(err, domain.ErrOrderNotFound) {
			t.Fatalf("the refused order was stored: %v", err)
		}
		if _, err := repo.PlaceOrder(t.Context(), "t1", key, created(newOrder(t, "o2", alice))); err != nil {
			t.Fatalf("the refusal used up the key: %v", err)
		}
	})

	t.Run("orders are visible only to their owner", func(t *testing.T) {
		repo := newRepo(t)
		if _, err := repo.PlaceOrder(t.Context(), "t1", repository.IdempotencyKey{Scoped: "p1", Fingerprint: "f"},
			created(newOrder(t, "o1", alice))); err != nil {
			t.Fatal(err)
		}
		for _, ref := range []repository.OrderRef{
			{TenantID: "t1", CustomerID: "bob", OrderID: "o1"},   // same tenant, other customer
			{TenantID: "t2", CustomerID: "alice", OrderID: "o1"}, // other tenant, same subject
		} {
			if _, err := repo.GetOrder(t.Context(), ref); !errors.Is(err, domain.ErrOrderNotFound) {
				t.Errorf("get %+v: %v", ref, err)
			}
			key := repository.IdempotencyKey{Scoped: "c-" + ref.CustomerID + ref.TenantID, Fingerprint: "o1"}
			if _, err := repo.UpdateOrder(t.Context(), key, ref, cancel); !errors.Is(err, domain.ErrOrderNotFound) {
				t.Errorf("update %+v: %v", ref, err)
			}
		}
	})
}

var alice = domain.Owner{TenantID: "t1", CustomerID: "alice"}

func newOrder(t *testing.T, id string, owner domain.Owner, items ...domain.Item) *domain.Order {
	t.Helper()
	if len(items) == 0 {
		items = []domain.Item{{SKU: "A", Quantity: 1}}
	}
	o, err := domain.NewOrder(id, owner, items)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func created(o *domain.Order) func() (*domain.Order, error) {
	return func() (*domain.Order, error) { return o, nil }
}

func cancel(o *domain.Order) error { return o.MoveTo(domain.OrderCancelled) }

func refTo(o *domain.Order) repository.OrderRef {
	return repository.OrderRef{TenantID: o.TenantID(), CustomerID: o.CustomerID(), OrderID: o.ID()}
}
