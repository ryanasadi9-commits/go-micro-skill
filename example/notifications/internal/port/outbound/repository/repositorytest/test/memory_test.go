package repositorytest_test

import (
	"testing"

	"github.com/yourorg/notifications/internal/port/outbound/repository/repositorytest"

	"github.com/yourorg/notifications/internal/port/outbound/repository"
)

func TestMemoryKeepsTheContract(t *testing.T) {
	repositorytest.DeliveryRepository(
		t,
		func(*testing.T) repository.DeliveryRepository { return repositorytest.NewMemory() },
	)
}
