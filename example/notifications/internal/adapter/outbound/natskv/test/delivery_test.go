package natskv_test

import (
	"errors"
	"testing"
	"time"

	"github.com/yourorg/notifications/internal/adapter/outbound/natskv"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/configs"
	"github.com/yourorg/notifications/internal/port/outbound/repository"
	"github.com/yourorg/notifications/internal/port/outbound/repository/repositorytest"
	"github.com/yourorg/notifications/pkg/natstest"
)

func newRepository(t *testing.T) (*natskv.DeliveryRepository, natstest.Server) {
	t.Helper()
	ns := natstest.Start(t)
	_, js := ns.Connect(t)
	r, err := natskv.NewDeliveryRepository(t.Context(), js, configs.Delivery{
		Bucket: "deliveries", Replicas: 1, Lease: time.Second, Retain: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	return r, ns
}

func TestDeliveryRepositoryContract(t *testing.T) {
	t.Parallel()
	repositorytest.DeliveryRepository(t, func(t *testing.T) repository.DeliveryRepository {
		r, _ := newRepository(t)
		return r
	})
}

func TestBrokerFailureIsUnavailable(t *testing.T) {
	t.Parallel()
	r, ns := newRepository(t)
	ns.Shutdown()
	_, err := r.Claim(t.Context(), "t1.e1", time.Second, repository.Attempt{Provider: "mail", Started: time.Now()})
	if !errors.Is(err, errs.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}
