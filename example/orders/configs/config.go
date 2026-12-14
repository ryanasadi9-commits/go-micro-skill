package configs

import (
	"errors"
	"fmt"
	"time"

	"github.com/yourorg/common/config"
)

type Config struct {
	Auth     Auth
	DB       DB
	GRPC     GRPC
	HTTP     HTTP
	Shutdown Shutdown
}

// Auth names the only token issuer and audience whose tokens the service
// accepts.
type Auth struct {
	Issuer   string `env:"AUTH_ISSUER"`
	Audience string `env:"AUTH_AUDIENCE"`
	JWKSURL  string `env:"AUTH_JWKS_URL"`
}

// DB timeouts are set on every session, so a slow statement or a waiting lock
// fails before the request budget runs out.
type DB struct {
	URL              config.Secret `env:"DB_URL"` // holds the password: never log it
	MaxConns         int32         `env:"DB_MAX_CONNS"`
	ConnectTimeout   time.Duration `env:"DB_CONNECT_TIMEOUT"`
	StatementTimeout time.Duration `env:"DB_STATEMENT_TIMEOUT"`
	LockTimeout      time.Duration `env:"DB_LOCK_TIMEOUT"`
	IdleInTxTimeout  time.Duration `env:"DB_IDLE_IN_TX_TIMEOUT"`
}

type GRPC struct {
	Addr                  string        `env:"GRPC_ADDR"`
	CallTimeout           time.Duration `env:"GRPC_CALL_TIMEOUT"`
	MaxRecvBytes          int           `env:"GRPC_MAX_RECV_BYTES"`
	MaxStreamsPerConn     uint32        `env:"GRPC_MAX_STREAMS_PER_CONN"`
	MaxConnectionAge      time.Duration `env:"GRPC_MAX_CONNECTION_AGE"`
	MaxConnectionAgeGrace time.Duration `env:"GRPC_MAX_CONNECTION_AGE_GRACE"`
}

type HTTP struct {
	Addr              string        `env:"HTTP_ADDR"`
	RequestTimeout    time.Duration `env:"HTTP_REQUEST_TIMEOUT"`
	ReadHeaderTimeout time.Duration `env:"HTTP_READ_HEADER_TIMEOUT"`
	ReadTimeout       time.Duration `env:"HTTP_READ_TIMEOUT"`
	WriteTimeout      time.Duration `env:"HTTP_WRITE_TIMEOUT"`
	IdleTimeout       time.Duration `env:"HTTP_IDLE_TIMEOUT"`
	MaxHeaderBytes    int           `env:"HTTP_MAX_HEADER_BYTES"`
	MaxBodyBytes      int64         `env:"HTTP_MAX_BODY_BYTES"`
}

// Shutdown budgets. DrainDelay + Timeout must fit inside the platform's
// termination grace period (Kubernetes: terminationGracePeriodSeconds,
// 30s by default), or the process is killed mid-drain.
type Shutdown struct {
	DrainDelay time.Duration `env:"SHUTDOWN_DRAIN_DELAY"`
	Timeout    time.Duration `env:"SHUTDOWN_TIMEOUT"`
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

func (c Config) validate() error {
	var problems []error
	check := func(ok bool, msg string) {
		if !ok {
			problems = append(problems, errors.New(msg))
		}
	}
	check(c.Auth.Issuer != "" && c.Auth.Audience != "" && c.Auth.JWKSURL != "",
		"AUTH_ISSUER, AUTH_AUDIENCE and AUTH_JWKS_URL are required")
	check(c.DB.URL != "", "DB_URL is required")
	check(c.DB.MaxConns >= 0, "DB_MAX_CONNS must not be negative")
	check(c.DB.ConnectTimeout > 0, "DB_CONNECT_TIMEOUT must be positive")
	// PostgreSQL takes whole milliseconds and treats 0 as "no limit", so
	// compare the values it will actually receive.
	check(c.DB.LockTimeout.Milliseconds() >= 1, "DB_LOCK_TIMEOUT must be at least 1ms")
	check(c.DB.IdleInTxTimeout.Milliseconds() >= 1, "DB_IDLE_IN_TX_TIMEOUT must be at least 1ms")
	check(c.DB.LockTimeout.Milliseconds() < c.DB.StatementTimeout.Milliseconds(),
		"DB_LOCK_TIMEOUT must be shorter than DB_STATEMENT_TIMEOUT")
	check(c.DB.StatementTimeout < c.GRPC.CallTimeout && c.DB.StatementTimeout < c.HTTP.RequestTimeout,
		"DB_STATEMENT_TIMEOUT must be shorter than GRPC_CALL_TIMEOUT and HTTP_REQUEST_TIMEOUT")
	check(c.GRPC.MaxRecvBytes > 0, "GRPC_MAX_RECV_BYTES must be positive")
	check(c.GRPC.MaxConnectionAge > 0 && c.GRPC.MaxConnectionAgeGrace >= c.GRPC.CallTimeout,
		"GRPC_MAX_CONNECTION_AGE must be positive and GRPC_MAX_CONNECTION_AGE_GRACE at least GRPC_CALL_TIMEOUT, so calls in flight can finish")
	check(c.HTTP.RequestTimeout < c.HTTP.WriteTimeout,
		"HTTP_REQUEST_TIMEOUT must be shorter than HTTP_WRITE_TIMEOUT, so error responses can still be written")
	check(c.HTTP.ReadHeaderTimeout > 0 && c.HTTP.ReadTimeout > 0 && c.HTTP.IdleTimeout > 0,
		"HTTP read and idle timeouts must be positive")
	check(c.HTTP.MaxHeaderBytes > 0 && c.HTTP.MaxBodyBytes > 0, "HTTP size limits must be positive")
	check(c.Shutdown.DrainDelay >= 0 && c.Shutdown.Timeout > 0,
		"SHUTDOWN_DRAIN_DELAY must not be negative and SHUTDOWN_TIMEOUT must be positive")
	return errors.Join(problems...)
}
