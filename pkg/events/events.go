// Package events holds the shared kilao event contract carried over NATS:
// the subject names and JSON payload shapes that producers and consumers agree
// on. Keeping them here (one small module, no I/O) prevents producer/consumer
// drift the way proto/ does for the gRPC contracts.
package events

// SubjectOrderCreated is the NATS subject on which order-svc publishes an
// OrderCreated event after a successful CreateOrder. inventory-svc consumes it
// via a JetStream durable consumer; notification-svc via core NATS.
const SubjectOrderCreated = "order.created"

// OrderCreated is the JSON payload published on SubjectOrderCreated. It carries
// the minimal order facts the async consumers need; the W3C traceparent rides
// in the NATS message header, not the body.
type OrderCreated struct {
	OrderID     string `json:"order_id"`
	CustomerID  string `json:"customer_id"`
	AmountCents int64  `json:"amount_cents"`
}
