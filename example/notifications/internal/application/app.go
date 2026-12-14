package application

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/yourorg/notifications/configs"
	"github.com/yourorg/notifications/internal/adapter/inbound/consumer"
	"github.com/yourorg/notifications/internal/adapter/outbound/mailclient"
	"github.com/yourorg/notifications/internal/adapter/outbound/natskv"
	"github.com/yourorg/notifications/internal/service"
)

// App serves no network port: nothing calls this service.
type App struct {
	consumer *consumer.Consumer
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

	nc, err := connect(cfg.NATS)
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
	mail := mailclient.New(cfg.Mail.Provider, cfg.Mail.BaseURL, cfg.Mail.APIKey, newMailHTTPClient(cfg.Mail, cfg.Consumer.Workers))
	notifications := service.NewNotificationService(deliveries, mail, service.Limits{
		Lease: cfg.Delivery.Lease, ResendWithin: cfg.Mail.ResendWithin(),
	})
	if a.consumer, err = consumer.New(ctx, js, cfg.Consumer, notifications); err != nil {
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

// connect opens the broker connection. Without the broker for about two
// minutes, the client stops reconnecting and closes the connection; Run
// then fails and the process exits, so an outage shows as restarts, not as
// a consumer that silently does nothing.
func connect(cfg configs.NATS) (*nats.Conn, error) {
	opts := []nats.Option{
		nats.Name("notifications"),
		nats.MaxReconnects(60),
		nats.ReconnectWait(2 * time.Second),
		nats.ErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, err error) { // the default prints to stderr
			slog.Warn("broker error", "error", err)
		}),
		nats.DisconnectErrHandler(func(_ *nats.Conn, err error) { slog.Warn("broker disconnected", "error", err) }),
		nats.ReconnectHandler(func(*nats.Conn) { slog.Info("broker reconnected") }),
	}
	if cfg.CredsFile != "" {
		opts = append(opts, nats.UserCredentials(cfg.CredsFile))
	}
	nc, err := nats.Connect(cfg.URL, opts...)
	if err != nil {
		return nil, fmt.Errorf("connect to NATS: %w", err)
	}
	return nc, nil
}

// newMailHTTPClient returns the client for the mail provider: MAIL_TIMEOUT
// bounds a request, the transport each phase of it. The provider never
// redirects, so the client refuses redirects instead of following one
// without its API key.
func newMailHTTPClient(cfg configs.Mail, workers int) *http.Client {
	return &http.Client{
		Timeout: cfg.Timeout,
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout: 3 * time.Second,
			IdleConnTimeout:     90 * time.Second,
			MaxIdleConnsPerHost: workers, // one connection per worker stays open
			ForceAttemptHTTP2:   true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
