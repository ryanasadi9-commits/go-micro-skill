// Package natsconn connects to NATS with the logging and reconnect behavior a
// service needs.
package natsconn

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
)

type Config struct {
	URL       string `env:"NATS_URL"`
	CredsFile string `env:"NATS_CREDS_FILE"` // optional; the file holds the credentials, its path is no secret
}

// Connect opens a connection named name. Without the broker for about two
// minutes, the client stops reconnecting and closes the connection, so an
// outage shows as a restart, not as a consumer that silently does nothing.
func Connect(name string, cfg Config) (*nats.Conn, error) {
	opts := []nats.Option{
		nats.Name(name),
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
