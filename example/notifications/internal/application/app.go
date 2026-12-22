package application

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/yourorg/notifications/configs"
	"github.com/yourorg/notifications/internal/adapter/inbound/consumer"
	"github.com/yourorg/notifications/internal/adapter/outbound/mailclient"
	"github.com/yourorg/notifications/internal/adapter/outbound/natskv"
	"github.com/yourorg/notifications/internal/service"
	"github.com/yourorg/notifications/pkg/jetconsumer"
	"github.com/yourorg/notifications/pkg/mailapi"
	"github.com/yourorg/notifications/pkg/natsconn"
)

// App serves no network port: nothing calls this service.
type App struct {
	consumer *jetconsumer.Consumer
	closers  []func() // released in reverse order once the consumer stopped
}

// New releases what it already opened when a later step fails.
func New(ctx context.Context) (_ *App, err error) {
	cfg, err := configs.Load()
	if err != nil {
		return nil, err
	}
	a := &App{}
	defer func() {
		if err != nil {
			a.release()
		}
	}()

	nc, err := natsconn.Connect("notifications", cfg.NATS)
	if err != nil {
		return nil, err
	}
	a.closers = append(a.closers, nc.Close)
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, fmt.Errorf("start JetStream: %w", err)
	}
	deliveries, err := natskv.NewDeliveryRepository(ctx, js, cfg.Delivery)
	if err != nil {
		return nil, err
	}
	api := mailapi.New(cfg.Mail.BaseURL, cfg.Mail.APIKey, mailapi.NewHTTPClient(cfg.Mail.Timeout, cfg.Consumer.Workers))
	mail := mailclient.New(cfg.Mail.Provider, api)
	notifications := service.NewNotificationService(deliveries, mail, service.Limits{
		Lease: cfg.Delivery.Lease, ResendWithin: cfg.Mail.ResendWithin(),
	}, time.Now)
	if a.consumer, err = jetconsumer.New(ctx, js, cfg.Consumer, consumer.Handler(notifications)); err != nil {
		return nil, err
	}
	return a, nil
}

// Run consumes until ctx ends or the broker is gone for good, then
// releases the dependencies.
func (a *App) Run(ctx context.Context) error {
	defer a.release()
	return a.consumer.Run(ctx)
}

func (a *App) release() {
	for _, c := range slices.Backward(a.closers) {
		c()
	}
}
