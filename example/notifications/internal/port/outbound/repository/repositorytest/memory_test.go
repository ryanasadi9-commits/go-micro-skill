package repositorytest

import (
	"testing"

	"github.com/yourorg/notifications/internal/port/outbound/repository"
)

func TestMemoryKeepsTheContract(t *testing.T) {
	DeliveryRepository(t, func(*testing.T) repository.DeliveryRepository { return NewMemory() })
}
