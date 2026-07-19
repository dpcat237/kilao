// Package db opens the order-svc Postgres pool and runs schema migrations. It
// lives in the platform layer; the order feature declares the minimal repo
// interface it consumes over the pool returned here.
package db

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers the pgx5:// migrate driver
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool is the order-svc Postgres connection pool. It aliases *pgxpool.Pool so
// callers depend on this package's type, not the driver directly.
type Pool = pgxpool.Pool

// Open creates a pgxpool from dsn and returns it plus a close func for graceful
// shutdown. The dsn is a secret (contains credentials) and is never logged.
func Open(ctx context.Context, dsn string) (*Pool, func(), error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, nil, fmt.Errorf("opening pgx pool: %w", err)
	}
	return pool, pool.Close, nil
}

// Ready reports whether the pool can reach Postgres; it backs the readiness
// probe.
func Ready(ctx context.Context, pool *Pool) bool {
	return pool.Ping(ctx) == nil
}

// Migrate applies all up migrations read from fsys against the database at dsn
// using golang-migrate's pgx/v5 driver. It is a no-op when the schema is
// already current. The dsn is secret and is never logged.
func Migrate(dsn string, fsys fs.FS) error {
	src, err := iofs.New(fsys, ".")
	if err != nil {
		return fmt.Errorf("opening migration source: %w", err)
	}

	m, err := migrate.NewWithSourceInstance("iofs", src, migrateURL(dsn))
	if err != nil {
		return fmt.Errorf("building migrator: %w", err)
	}
	defer func() { _, _ = m.Close() }()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("applying migrations: %w", err)
	}
	return nil
}

// migrateURL rewrites a postgres DSN to the scheme the golang-migrate pgx/v5
// driver registers under (pgx5://). CNPG emits postgresql:// URIs.
func migrateURL(dsn string) string {
	for _, scheme := range []string{"postgresql://", "postgres://"} {
		if strings.HasPrefix(dsn, scheme) {
			return "pgx5://" + strings.TrimPrefix(dsn, scheme)
		}
	}
	return dsn
}
