package order

import "errors"

// ErrNotFound is returned when no order matches the requested id. Callers branch
// on it with errors.Is; the repo maps pgx.ErrNoRows to it at the boundary.
var ErrNotFound = errors.New("order: not found")

// Order is the persisted order domain type.
type Order struct {
	ID          string `json:"id"`
	CustomerID  string `json:"customer_id"`
	AmountCents int64  `json:"amount_cents"`
	Status      string `json:"status"`
	PaymentID   string `json:"payment_id"`
}
