package configs

import (
	"errors"
	"fmt"
	"time"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/httpserver"
	"github.com/yourorg/orders/pkg/grpcserver"
	"github.com/yourorg/orders/pkg/pgdb"
)

type Config struct {
	Auth      Auth
	DB        pgdb.Options
	GRPC      grpcserver.Config
	HTTP      HTTP
	Shutdown  config.Shutdown
	Retention Retention
}

// Auth names the only token issuer and audience whose tokens the service
// accepts.
type Auth struct {
	Issuer   string `env:"AUTH_ISSUER"`
	Audience string `env:"AUTH_AUDIENCE"`
	JWKSURL  string `env:"AUTH_JWKS_URL"`
}

type HTTP struct {
	httpserver.Config
	MaxBodyBytes int64 `env:"HTTP_MAX_BODY_BYTES"`
}

// Retention bounds how long a table's rows are kept, so no table grows without
// limit.
type Retention struct {
	// IdempotencyKeys is how long a retry finds its first result: longer than
	// any client retries, because a later retry runs as a new request.
	IdempotencyKeys time.Duration `env:"IDEMPOTENCY_RETENTION"`
	CleanupEvery    time.Duration `env:"CLEANUP_INTERVAL"`
}

// Load returns errors that name settings, never their values.
func Load() (Config, error) {
	var c Config
	if err := config.Load(&c, config.Env()); err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}
	setDefault(&c.DB.ConnectTimeout, 5*time.Second)
	setDefault(&c.DB.StatementTimeout, 5*time.Second)
	setDefault(&c.DB.LockTimeout, 2*time.Second)
	setDefault(&c.DB.IdleInTxTimeout, 30*time.Second)
	setDefault(&c.GRPC.Addr, ":50051")
	setDefault(&c.GRPC.CallTimeout, 10*time.Second)
	setDefault(&c.GRPC.MaxRecvBytes, 4<<20)
	setDefault(&c.GRPC.MaxStreamsPerConn, 100)
	setDefault(&c.GRPC.MaxConnectionAge, 30*time.Minute)
	setDefault(&c.GRPC.MaxConnectionAgeGrace, 15*time.Second)
	setDefault(&c.HTTP.Addr, ":8080")
	setDefault(&c.HTTP.RequestTimeout, 10*time.Second)
	setDefault(&c.HTTP.ReadHeaderTimeout, 5*time.Second)
	setDefault(&c.HTTP.ReadTimeout, 10*time.Second)
	setDefault(&c.HTTP.WriteTimeout, 15*time.Second)
	setDefault(&c.HTTP.IdleTimeout, 60*time.Second)
	setDefault(&c.HTTP.MaxHeaderBytes, 64<<10)
	setDefault(&c.HTTP.MaxBodyBytes, 1<<20)
	setDefault(&c.Shutdown.DrainDelay, 5*time.Second)
	setDefault(&c.Shutdown.Timeout, 20*time.Second)
	setDefault(&c.Retention.IdempotencyKeys, 7*24*time.Hour)
	setDefault(&c.Retention.CleanupEvery, time.Hour)
	if err := c.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}
	return c, nil
}

// setDefault replaces a zero value. A zero DB_MAX_CONNS keeps pgx's default.
func setDefault[T comparable](field *T, value T) {
	var zero T
	if *field == zero {
		*field = value
	}
}

type checks []error

func (c *checks) require(ok bool, msg string) { //nolint:revive // ok is the rule that failed, not a mode switch
	if !ok {
		*c = append(*c, errors.New(msg))
	}
}

func (c Config) validate() error {
	var problems checks
	problems.require(c.Auth.Issuer != "" && c.Auth.Audience != "" && c.Auth.JWKSURL != "",
		"AUTH_ISSUER, AUTH_AUDIENCE and AUTH_JWKS_URL are required")
	c.validateDB(&problems)
	c.validateServers(&problems)
	problems.require(c.Retention.IdempotencyKeys > 0 && c.Retention.CleanupEvery > 0,
		"IDEMPOTENCY_RETENTION and CLEANUP_INTERVAL must be positive")
	return errors.Join(problems...)
}

func (c Config) validateDB(problems *checks) {
	problems.require(c.DB.URL != "", "DB_URL is required")
	problems.require(c.DB.MaxConns >= 0, "DB_MAX_CONNS must not be negative")
	problems.require(c.DB.ConnectTimeout > 0, "DB_CONNECT_TIMEOUT must be positive")
	// PostgreSQL takes whole milliseconds and treats 0 as "no limit", so
	// compare the values it will actually receive.
	problems.require(c.DB.LockTimeout.Milliseconds() >= 1, "DB_LOCK_TIMEOUT must be at least 1ms")
	problems.require(c.DB.IdleInTxTimeout.Milliseconds() >= 1, "DB_IDLE_IN_TX_TIMEOUT must be at least 1ms")
	problems.require(c.DB.LockTimeout.Milliseconds() < c.DB.StatementTimeout.Milliseconds(),
		"DB_LOCK_TIMEOUT must be shorter than DB_STATEMENT_TIMEOUT")
	problems.require(c.DB.StatementTimeout < c.GRPC.CallTimeout && c.DB.StatementTimeout < c.HTTP.RequestTimeout,
		"DB_STATEMENT_TIMEOUT must be shorter than GRPC_CALL_TIMEOUT and HTTP_REQUEST_TIMEOUT")
}

func (c Config) validateServers(problems *checks) {
	problems.require(c.GRPC.MaxRecvBytes > 0, "GRPC_MAX_RECV_BYTES must be positive")
	problems.require(c.GRPC.MaxConnectionAge > 0 && c.GRPC.MaxConnectionAgeGrace >= c.GRPC.CallTimeout,
		"GRPC_MAX_CONNECTION_AGE must be positive and GRPC_MAX_CONNECTION_AGE_GRACE at least GRPC_CALL_TIMEOUT, "+
			"so calls in flight can finish")
	problems.require(c.HTTP.RequestTimeout < c.HTTP.WriteTimeout,
		"HTTP_REQUEST_TIMEOUT must be shorter than HTTP_WRITE_TIMEOUT, so error responses can still be written")
	problems.require(c.HTTP.ReadHeaderTimeout > 0 && c.HTTP.ReadTimeout > 0 && c.HTTP.IdleTimeout > 0,
		"HTTP read and idle timeouts must be positive")
	problems.require(c.HTTP.MaxHeaderBytes > 0 && c.HTTP.MaxBodyBytes > 0, "HTTP size limits must be positive")
	problems.require(c.Shutdown.DrainDelay >= 0 && c.Shutdown.Timeout > 0,
		"SHUTDOWN_DRAIN_DELAY must not be negative and SHUTDOWN_TIMEOUT must be positive")
}
