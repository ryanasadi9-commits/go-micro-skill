package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/orders/configs"
)

// NewPool opens a connection pool and checks that the database answers with
// the limits in force. Every connection carries server-side limits, so a
// stuck lock or a slow query cannot hold a request forever.
func NewPool(ctx context.Context, cfg configs.DB) (*pgxpool.Pool, error) {
	pcfg, err := pgxpool.ParseConfig(cfg.URL.Reveal())
	if err != nil {
		return nil, fmt.Errorf("parse DB_URL: %w", err) // pgx redacts the password
	}
	if cfg.MaxConns > 0 {
		pcfg.MaxConns = cfg.MaxConns
	}
	pcfg.ConnConfig.ConnectTimeout = cfg.ConnectTimeout
	params := pcfg.ConnConfig.RuntimeParams
	params["statement_timeout"] = strconv.FormatInt(cfg.StatementTimeout.Milliseconds(), 10)
	params["lock_timeout"] = strconv.FormatInt(cfg.LockTimeout.Milliseconds(), 10)
	params["idle_in_transaction_session_timeout"] = strconv.FormatInt(cfg.IdleInTxTimeout.Milliseconds(), 10)

	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}
	checkCtx, cancel := context.WithTimeout(ctx, cfg.ConnectTimeout)
	defer cancel()
	var limited bool
	if err := pool.QueryRow(checkCtx, limitsInForce).Scan(&limited); err != nil {
		pool.Close()
		return nil, fmt.Errorf("reach database: %w", err)
	}
	if !limited {
		pool.Close()
		return nil, errors.New("database session limits are not in force: behind a pooler, set them on the database role")
	}
	return pool, nil
}

// limitsInForce checks the session limits instead of trusting that they
// were sent: a pooler such as PgBouncer may drop startup parameters.
const limitsInForce = `
SELECT current_setting('statement_timeout') <> '0'
   AND current_setting('lock_timeout') <> '0'
   AND current_setting('idle_in_transaction_session_timeout') <> '0'`
