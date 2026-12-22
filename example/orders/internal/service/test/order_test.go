package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yourorg/orders/internal/service"

	"github.com/yourorg/orders/internal/domain"
	"github.com/yourorg/orders/internal/port/inbound/commands"
	"github.com/yourorg/orders/internal/port/outbound/repository"
)

// fakeRepo keeps keyed outcomes the way the real repository does: a replay
// returns the recorded outcome without calling create or update.
type fakeRepo struct {
	keys     []repository.IdempotencyKey // every key the service sent, in order
	recorded map[string]fakeRecord       // by scoped key
	creates  int                         // calls of create
	reads    int                         // calls of GetOrder
}

type fakeRecord struct {
	fingerprint string
	outcome     repository.OrderOutcome
}

func newFakeRepo() *fakeRepo { return &fakeRepo{recorded: map[string]fakeRecord{}} }

func (f *fakeRepo) record(key repository.IdempotencyKey, out repository.OrderOutcome) {
	f.recorded[key.Scoped] = fakeRecord{fingerprint: key.Fingerprint, outcome: out}
}

func (f *fakeRepo) replay(key repository.IdempotencyKey) (out repository.OrderOutcome, found bool, err error) {
	f.keys = append(f.keys, key)
	r, ok := f.recorded[key.Scoped]
	switch {
	case !ok:
		return repository.OrderOutcome{}, false, nil
	case r.fingerprint != key.Fingerprint:
		return repository.OrderOutcome{}, true, domain.ErrIdempotencyKeyReused
	}
	return r.outcome, true, nil
}

func (f *fakeRepo) PlaceOrder(_ context.Context, _ string, key repository.IdempotencyKey,
	create func() (*domain.Order, error)) (repository.OrderOutcome, error) {
	if out, found, err := f.replay(key); found {
		return out, err
	}
	f.creates++
	o, err := create()
	if err != nil {
		return repository.OrderOutcome{}, err
	}
	out := repository.OrderOutcome{OrderID: o.ID(), Status: o.Status()}
	f.record(key, out)
	return out, nil
}

func (f *fakeRepo) UpdateOrder(_ context.Context, key repository.IdempotencyKey, ref repository.OrderRef,
	update func(*domain.Order) error) (repository.OrderOutcome, error) {
	if out, found, err := f.replay(key); found {
		return out, err
	}
	o, err := domain.RestoreOrder(
		ref.OrderID,
		domain.Owner{TenantID: ref.TenantID, CustomerID: ref.CustomerID},
		domain.OrderPlaced,
		[]domain.Item{{SKU: "A", Quantity: 1}},
	)
	if err != nil {
		return repository.OrderOutcome{}, err
	}
	if err := update(o); err != nil {
		return repository.OrderOutcome{}, err
	}
	out := repository.OrderOutcome{OrderID: o.ID(), Status: o.Status()}
	f.record(key, out)
	return out, nil
}

func (f *fakeRepo) GetOrder(context.Context, repository.OrderRef) (*domain.Order, error) {
	f.reads++
	return nil, domain.ErrOrderNotFound
}

func place(tenant, customer, key string, skus ...string) commands.PlaceOrderCommand {
	cmd := commands.PlaceOrderCommand{TenantID: tenant, CustomerID: customer, IdempotencyKey: key}
	for _, s := range skus {
		cmd.Items = append(cmd.Items, commands.OrderItem{SKU: s, Quantity: 1})
	}
	return cmd
}

func TestPlaceOrderChecksTheCallerAndKeyBeforeStorage(t *testing.T) {
	repo := newFakeRepo()
	s := service.NewOrderService(repo, func() string { return "id1" })
	tests := []struct {
		cmd  commands.PlaceOrderCommand
		want error
	}{
		{place("", "c1", "k", "A"), domain.ErrIdentityRequired},
		{place("t1", "c1", "", "A"), domain.ErrInvalidIdempotencyKey},
		{place("t1", "c1", strings.Repeat("k", domain.MaxIdempotencyKeyBytes+1), "A"), domain.ErrInvalidIdempotencyKey},
	}
	for _, tt := range tests {
		if _, err := s.PlaceOrder(t.Context(), tt.cmd); !errors.Is(err, tt.want) {
			t.Errorf("got %v, want %v", err, tt.want)
		}
	}
	if len(repo.keys) != 0 {
		t.Fatal("a request without a valid caller or key reached the repository")
	}
}

func TestPlaceOrderAppliesTheRulesAfterTheClaim(t *testing.T) {
	repo := newFakeRepo()
	s := service.NewOrderService(repo, func() string { return "id1" })
	tests := []struct {
		cmd  commands.PlaceOrderCommand
		want error
	}{
		{place("t1", "c1", "k1"), domain.ErrInvalidItemCount},
		{place("t1", "c1", "k2", "bad sku"), domain.ErrInvalidSKU},
	}
	for _, tt := range tests {
		if _, err := s.PlaceOrder(t.Context(), tt.cmd); !errors.Is(err, tt.want) {
			t.Errorf("got %v, want %v", err, tt.want)
		}
	}
	if repo.creates != len(tests) || len(repo.recorded) != 0 {
		t.Fatalf("%d creates, %d recorded: rules must run after the claim and record nothing when they fail",
			repo.creates, len(repo.recorded))
	}
}

// A release that tightens a rule must not break the replay of a request an
// earlier release accepted: the client lost the response and retries.
func TestReplaySurvivesATighterRule(t *testing.T) {
	cmd := place("t1", "c1", "k1")
	cmd.Items = []commands.OrderItem{{SKU: "A", Quantity: domain.MaxQuantity + 1}}
	repo := newFakeRepo()
	s := service.NewOrderService(repo, func() string { return "o2" })
	// Today's rules reject the request; this call also shows the key that the
	// service derives for it.
	if _, err := s.PlaceOrder(t.Context(), cmd); !errors.Is(err, domain.ErrInvalidQuantity) {
		t.Fatalf("got %v", err)
	}
	// The outcome an earlier release recorded, when the limit was higher.
	repo.record(repo.keys[0], repository.OrderOutcome{OrderID: "o1", Status: domain.OrderPlaced})

	res, err := s.PlaceOrder(t.Context(), cmd)
	if err != nil || res.OrderID != "o1" {
		t.Fatalf("got %+v, %v: the retry must return the recorded order", res, err)
	}
	if repo.creates != 1 {
		t.Fatal("the rules ran on a replay")
	}
	// A new request with the same items is checked against today's rules.
	cmd.IdempotencyKey = "k2"
	if _, err := s.PlaceOrder(t.Context(), cmd); !errors.Is(err, domain.ErrInvalidQuantity) {
		t.Fatalf("new request: got %v", err)
	}
}

func TestKeysAreScopedAndFingerprintsIgnoreGeneratedIDs(t *testing.T) {
	repo := newFakeRepo()
	ids := []string{"id1", "id2", "id3", "id4"}
	s := service.NewOrderService(repo, func() string { id := ids[0]; ids = ids[1:]; return id })
	var got []string
	for _, cmd := range []commands.PlaceOrderCommand{
		place("t1", "c1", "k", "A"),
		place("t1", "c1", "k", "A"), // same intent again: same key and fingerprint, so a replay
		place("t2", "c1", "k", "A"), // other tenant
		place("t1", "c2", "k", "A"), // other customer
	} {
		res, err := s.PlaceOrder(t.Context(), cmd)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, res.OrderID)
	}
	k := repo.keys
	if k[0] != k[1] || got[1] != got[0] {
		t.Fatalf("the same intent must replay: keys %v, orders %v", k[:2], got[:2])
	}
	if k[0].Scoped == k[2].Scoped || k[0].Scoped == k[3].Scoped {
		t.Fatal("keys must be scoped by tenant and customer")
	}
	// Fingerprints are length-prefixed: these items would otherwise read alike.
	one := place("t3", "c1", "k")
	one.Items = []commands.OrderItem{{SKU: "A1", Quantity: 2}}
	other := place("t3", "c1", "k")
	other.Items = []commands.OrderItem{{SKU: "A", Quantity: 12}}
	ids = []string{"id5", "id6"}
	if _, err := s.PlaceOrder(t.Context(), one); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PlaceOrder(t.Context(), other); !errors.Is(err, domain.ErrIdempotencyKeyReused) {
		t.Fatalf("different items under one key: got %v", err)
	}
}

func TestCancelOrderAppliesTheDomainRule(t *testing.T) {
	s := service.NewOrderService(newFakeRepo(), service.NewID)
	res, err := s.CancelOrder(t.Context(), commands.CancelOrderCommand{
		TenantID: "t1", CustomerID: "c1", OrderID: "o1", IdempotencyKey: "k",
	})
	if err != nil || res.Status != string(domain.OrderCancelled) {
		t.Fatalf("got %+v, %v", res, err)
	}
}

// A NUL byte or invalid UTF-8 would reach PostgreSQL, which rejects it as
// text, and the caller would get an internal error instead of a 400.
func TestOrderIDsAreCheckedBeforeStorage(t *testing.T) {
	repo := newFakeRepo()
	s := service.NewOrderService(repo, service.NewID)
	tooLong := strings.Repeat("x", domain.MaxOrderIDBytes+1)
	for _, id := range []string{"", "has space", "nul\x00byte", "bad\xffutf8", tooLong} {
		if _, err := s.GetOrder(t.Context(), commands.GetOrderCommand{
			TenantID: "t1", CustomerID: "c1", OrderID: id,
		}); !errors.Is(err, domain.ErrInvalidOrderID) {
			t.Errorf("GetOrder(%q): got %v", id, err)
		}
		if _, err := s.CancelOrder(t.Context(), commands.CancelOrderCommand{
			TenantID: "t1", CustomerID: "c1", OrderID: id, IdempotencyKey: "k",
		}); !errors.Is(err, domain.ErrInvalidOrderID) {
			t.Errorf("CancelOrder(%q): got %v", id, err)
		}
	}
	if repo.reads != 0 || len(repo.keys) != 0 {
		t.Fatal("a malformed order ID reached the repository")
	}
	if id := service.NewID(); !domain.ValidOrderID(id) {
		t.Fatalf("NewID returned %q, which ValidOrderID rejects", id)
	}
}
