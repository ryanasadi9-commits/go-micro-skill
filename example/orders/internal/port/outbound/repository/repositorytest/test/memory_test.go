package repositorytest_test

import (
	"testing"

	"github.com/yourorg/orders/internal/port/outbound/repository/repositorytest"

	"github.com/yourorg/orders/internal/port/outbound/repository"
)

func TestMemoryKeepsTheContract(t *testing.T) {
	repositorytest.OrderRepository(t, func(*testing.T) repository.OrderRepository { return repositorytest.NewMemory() })
}
