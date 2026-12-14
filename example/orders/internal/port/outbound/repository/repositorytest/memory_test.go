package repositorytest

import (
	"testing"

	"github.com/yourorg/orders/internal/port/outbound/repository"
)

func TestMemoryKeepsTheContract(t *testing.T) {
	OrderRepository(t, func(*testing.T) repository.OrderRepository { return NewMemory() })
}
