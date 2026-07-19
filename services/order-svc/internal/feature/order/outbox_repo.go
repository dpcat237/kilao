package order

import (
	"context"
	"fmt"
)

// OutboxRow is a single transactional-outbox record: the NATS subject, the
// serialized message headers, and the serialized payload, keyed by ID. Headers
// and Payload are opaque bytes at the persistence boundary; the relay
// deserializes them when it publishes.
type OutboxRow struct {
	ID      string
	Subject string
	Headers []byte
	Payload []byte
}

// InsertWithOutbox persists o and ob atomically on one transaction: either both
// the order row and the outbox row commit, or neither does. This is the
// transactional-outbox primitive — a domain write and its event enqueue can
// never diverge. Both statements are parameterized.
func (r *Repo) InsertWithOutbox(ctx context.Context, o Order, ob OutboxRow) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("beginning outbox tx: %w", err)
	}
	// Rollback is a no-op after a successful Commit; it guards every error path.
	defer func() { _ = tx.Rollback(ctx) }()

	const insertOrder = `INSERT INTO orders (id, customer_id, amount_cents, status, payment_id)
		VALUES ($1, $2, $3, $4, $5)`
	if _, err := tx.Exec(ctx, insertOrder, o.ID, o.CustomerID, o.AmountCents, o.Status, o.PaymentID); err != nil {
		return fmt.Errorf("inserting order %s: %w", o.ID, err)
	}

	const insertOutbox = `INSERT INTO outbox (id, subject, headers, payload)
		VALUES ($1, $2, $3, $4)`
	if _, err := tx.Exec(ctx, insertOutbox, ob.ID, ob.Subject, ob.Headers, ob.Payload); err != nil {
		return fmt.Errorf("inserting outbox row %s: %w", ob.ID, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("committing outbox tx: %w", err)
	}
	return nil
}

// FetchUnsentOutbox returns up to limit outbox rows that have not yet been
// published, oldest first, so the relay drains the backlog in creation order.
func (r *Repo) FetchUnsentOutbox(ctx context.Context, limit int) ([]OutboxRow, error) {
	const q = `SELECT id, subject, headers, payload
		FROM outbox WHERE sent_at IS NULL ORDER BY created_at LIMIT $1`
	rows, err := r.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("selecting unsent outbox rows: %w", err)
	}
	defer rows.Close()

	var out []OutboxRow
	for rows.Next() {
		var row OutboxRow
		if err := rows.Scan(&row.ID, &row.Subject, &row.Headers, &row.Payload); err != nil {
			return nil, fmt.Errorf("scanning outbox row: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating unsent outbox rows: %w", err)
	}
	return out, nil
}

// MarkOutboxSent stamps the outbox row with the given id as published so the
// relay never re-emits it. It is called only after a successful publish.
func (r *Repo) MarkOutboxSent(ctx context.Context, id string) error {
	const q = `UPDATE outbox SET sent_at = now() WHERE id = $1`
	if _, err := r.pool.Exec(ctx, q, id); err != nil {
		return fmt.Errorf("marking outbox row %s sent: %w", id, err)
	}
	return nil
}
