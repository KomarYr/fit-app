// Package database owns the Postgres pool and the adapters that implement
// domain store interfaces. It imports internal/body; internal/body never
// imports it.
package database

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// maxConns keeps one instance from exhausting Postgres max_connections.
	// The number fits "one web process + migrations + a little headroom".
	maxConns = 10

	// pingTimeout bounds startup. A database that cannot answer in five
	// seconds is a deploy problem, not a slower boot.
	pingTimeout = 5 * time.Second
)

// Open parses dsn, creates a bounded pool, and proves it can reach Postgres.
// It returns only a pool that has answered a ping; closing it is the caller's
// job. Errors are safe to log: pgx redacts the password in its parse errors.
func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}

	cfg.MaxConns = maxConns
	cfg.MinConns = 0
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 30 * time.Minute
	cfg.ConnConfig.RuntimeParams["application_name"] = "fit-web"

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}

	return pool, nil
}
