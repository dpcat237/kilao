package order

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repo persists orders in Postgres via a pgx pool.
type Repo struct {
	pool *pgxpool.Pool
}

// NewRepo constructs a Repo backed by the given pool.
func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// Insert persists o. It uses a parameterized statement; nothing is interpolated
// into the SQL text.
func (r *Repo) Insert(ctx context.Context, o Order) error {
	const q = `INSERT INTO orders (id, customer_id, amount_cents, status, payment_id)
		VALUES ($1, $2, $3, $4, $5)`
	if _, err := r.pool.Exec(ctx, q, o.ID, o.CustomerID, o.AmountCents, o.Status, o.PaymentID); err != nil {
		return fmt.Errorf("inserting order %s: %w", o.ID, err)
	}
	return nil
}

// GetByID loads the order with the given id, translating pgx.ErrNoRows to the
// domain ErrNotFound at this boundary so callers never see the driver error.
func (r *Repo) GetByID(ctx context.Context, id string) (Order, error) {
	const q = `SELECT id, customer_id, amount_cents, status, coalesce(payment_id, '')
		FROM orders WHERE id = $1`
	var o Order
	err := r.pool.QueryRow(ctx, q, id).
		Scan(&o.ID, &o.CustomerID, &o.AmountCents, &o.Status, &o.PaymentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		return Order{}, fmt.Errorf("selecting order %s: %w", id, err)
	}
	return o, nil
}
