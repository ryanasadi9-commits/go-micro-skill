package service

import (
	"context"
	"crypto/rand"
	"strconv"

	"github.com/yourorg/orders/internal/domain"
	"github.com/yourorg/orders/internal/port/inbound/commands"
	"github.com/yourorg/orders/internal/port/outbound/repository"
)

type OrderService struct {
	repo  repository.OrderRepository
	newID func() string
}

// NewOrderService needs newID to return a new unique ID on every call: NewID in
// production, a fixed sequence in tests.
func NewOrderService(repo repository.OrderRepository, newID func() string) *OrderService {
	return &OrderService{repo: repo, newID: newID}
}

// NewID returns a random 26-character ID (130 bits). An unguessable ID is
// not an access check: every lookup still scopes by tenant and owner.
func NewID() string { return rand.Text() }

// PlaceOrder checks only what every release accepts before the key is claimed:
// the caller and the key. The business rules run in create, after the claim, so
// a retry of a request that succeeded gets the recorded outcome even if a later
// release has tightened the rules.
func (s *OrderService) PlaceOrder(
	ctx context.Context,
	cmd commands.PlaceOrderCommand,
) (commands.PlaceOrderResult, error) {
	if err := checkIdentity(cmd.TenantID, cmd.CustomerID); err != nil {
		return commands.PlaceOrderResult{}, err
	}
	if err := checkIdempotencyKey(cmd.IdempotencyKey); err != nil {
		return commands.PlaceOrderResult{}, err
	}
	out, err := s.repo.PlaceOrder(ctx, cmd.TenantID, placeOrderKey(cmd), func() (*domain.Order, error) {
		return domain.NewOrder(
			s.newID(),
			domain.Owner{TenantID: cmd.TenantID, CustomerID: cmd.CustomerID},
			toDomainItems(cmd.Items),
		)
	})
	if err != nil {
		return commands.PlaceOrderResult{}, err
	}
	return commands.PlaceOrderResult{OrderID: out.OrderID, Status: string(out.Status)}, nil
}

func (s *OrderService) CancelOrder(
	ctx context.Context,
	cmd commands.CancelOrderCommand,
) (commands.CancelOrderResult, error) {
	if err := checkIdentity(cmd.TenantID, cmd.CustomerID); err != nil {
		return commands.CancelOrderResult{}, err
	}
	if err := checkIdempotencyKey(cmd.IdempotencyKey); err != nil {
		return commands.CancelOrderResult{}, err
	}
	if !domain.ValidOrderID(cmd.OrderID) {
		return commands.CancelOrderResult{}, domain.ErrInvalidOrderID
	}
	ref := repository.OrderRef{TenantID: cmd.TenantID, CustomerID: cmd.CustomerID, OrderID: cmd.OrderID}
	// The status rule runs inside the repository transaction, after the key
	// is claimed: a replay must get the recorded result even though the
	// order is no longer PLACED.
	out, err := s.repo.UpdateOrder(ctx, cancelOrderKey(cmd), ref, func(o *domain.Order) error {
		return o.MoveTo(domain.OrderCancelled)
	})
	if err != nil {
		return commands.CancelOrderResult{}, err
	}
	return commands.CancelOrderResult{OrderID: out.OrderID, Status: string(out.Status)}, nil
}

func (s *OrderService) GetOrder(ctx context.Context, cmd commands.GetOrderCommand) (commands.GetOrderResult, error) {
	if err := checkIdentity(cmd.TenantID, cmd.CustomerID); err != nil {
		return commands.GetOrderResult{}, err
	}
	if !domain.ValidOrderID(cmd.OrderID) {
		return commands.GetOrderResult{}, domain.ErrInvalidOrderID
	}
	o, err := s.repo.GetOrder(ctx, repository.OrderRef{
		TenantID: cmd.TenantID, CustomerID: cmd.CustomerID, OrderID: cmd.OrderID,
	})
	if err != nil {
		return commands.GetOrderResult{}, err
	}
	return commands.GetOrderResult{Order: toCommandOrder(o)}, nil
}

// checkIdentity catches wiring bugs: inbound adapters always pass the
// verified tenant and customer.
func checkIdentity(tenantID, customerID string) error {
	if tenantID == "" || customerID == "" {
		return domain.ErrIdentityRequired
	}
	return nil
}

// checkIdempotencyKey bounds the key's length, its only constraint: the key
// is hashed into the scoped key and never stored or logged as sent.
func checkIdempotencyKey(key string) error {
	if key == "" || len(key) > domain.MaxIdempotencyKeyBytes {
		return domain.ErrInvalidIdempotencyKey
	}
	return nil
}

// placeOrderKey scopes the client's key to the tenant, operation and
// customer, and fingerprints every business field of the request in a fixed
// order. It reads the request, not a validated order, because it is needed
// before the rules run, and it leaves out generated values such as the ID.
// Items keep the request's order; sort them first if order does not matter
// to the business.
func placeOrderKey(cmd commands.PlaceOrderCommand) repository.IdempotencyKey {
	parts := make([]string, 0, 2*len(cmd.Items))
	for _, it := range cmd.Items {
		parts = append(parts, it.SKU, strconv.Itoa(int(it.Quantity)))
	}
	return repository.IdempotencyKey{
		Scoped:      digest(cmd.TenantID, "PlaceOrder", cmd.CustomerID, cmd.IdempotencyKey),
		Fingerprint: digest(parts...),
	}
}

func cancelOrderKey(cmd commands.CancelOrderCommand) repository.IdempotencyKey {
	return repository.IdempotencyKey{
		Scoped:      digest(cmd.TenantID, "CancelOrder", cmd.CustomerID, cmd.IdempotencyKey),
		Fingerprint: digest(cmd.OrderID),
	}
}
