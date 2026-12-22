// Package pgdb opens a pool with server-side limits, runs transactions that
// retry when PostgreSQL rolled them back, and classifies driver errors.
package pgdb

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/common/config"
)

// Options bound what one connection and one replica may hold. The timeouts are
// set on every session, so a stuck lock or a slow query cannot hold a request
// forever.
type Options struct {
	URL              config.Secret `env:"DB_URL"` // holds the password: never log it
	MaxConns         int32         `env:"DB_MAX_CONNS"`
	ConnectTimeout   time.Duration `env:"DB_CONNECT_TIMEOUT"`
	StatementTimeout time.Duration `env:"DB_STATEMENT_TIMEOUT"`
	LockTimeout      time.Duration `env:"DB_LOCK_TIMEOUT"`
	IdleInTxTimeout  time.Duration `env:"DB_IDLE_IN_TX_TIMEOUT"`
}

// NewPool opens a connection pool and checks that the database answers with
// the limits in force. A zero MaxConns keeps pgx's default.
func NewPool(ctx context.Context, o Options) (*pgxpool.Pool, error) {
	pcfg, err := pgxpool.ParseConfig(o.URL.Reveal())
	if err != nil {
		return nil, fmt.Errorf("parse DB_URL: %w", err) // pgx redacts the password
	}
	if o.MaxConns > 0 {
		pcfg.MaxConns = o.MaxConns
	}
	pcfg.ConnConfig.ConnectTimeout = o.ConnectTimeout
	params := pcfg.ConnConfig.RuntimeParams
	params["statement_timeout"] = strconv.FormatInt(o.StatementTimeout.Milliseconds(), 10)
	params["lock_timeout"] = strconv.FormatInt(o.LockTimeout.Milliseconds(), 10)
	params["idle_in_transaction_session_timeout"] = strconv.FormatInt(o.IdleInTxTimeout.Milliseconds(), 10)

	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}
	checkCtx, cancel := context.WithTimeout(ctx, o.ConnectTimeout)
	defer cancel()
	var limited bool
	if err := pool.QueryRow(checkCtx, limitsInForce).Scan(&limited); err != nil {
		pool.Close()
		return nil, fmt.Errorf("reach database: %w", err)
	}
	if !limited {
		pool.Close()
		return nil, errors.New(
			"database session limits are not in force: behind a pooler, set them on the database role",
		)
	}
	return pool, nil
}

// limitsInForce checks the session limits instead of trusting that they
// were sent: a pooler such as PgBouncer may drop startup parameters.
const limitsInForce = `
SELECT current_setting('statement_timeout') <> '0'
   AND current_setting('lock_timeout') <> '0'
   AND current_setting('idle_in_transaction_session_timeout') <> '0'`
