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

// Saga command subjects — issued by the order-svc coordinator (orchestration).
// Commands tell a step service to do something; each carries the OrderID as the
// idempotency/correlation key so replays are effect-once.
const (
	// SubjectReserveInventory asks inventory-svc to reserve stock for an order.
	SubjectReserveInventory = "saga.inventory.reserve"
	// SubjectReleaseInventory is the compensation: undo a prior reservation.
	SubjectReleaseInventory = "saga.inventory.release"
	// SubjectChargePayment asks payment-svc to charge an order.
	SubjectChargePayment = "saga.payment.charge"
)

// Saga reply subjects — emitted by step services, consumed by the coordinator.
const (
	// SubjectInventoryReserved confirms a reservation succeeded.
	SubjectInventoryReserved = "inventory.reserved"
	// SubjectInventoryFailed reports a reservation could not be made.
	SubjectInventoryFailed = "inventory.failed"
	// SubjectPaymentCharged confirms a charge succeeded.
	SubjectPaymentCharged = "payment.charged"
	// SubjectPaymentFailed reports a charge failed (drives compensation).
	SubjectPaymentFailed = "payment.failed"
)

// StreamSubjects is the single authoritative subject set for the app JetStream
// stream (name is config-driven, "ORDERS"). Every service passes THIS list to
// CreateOrUpdateStream so concurrent boots converge idempotently to the same
// subject set instead of a last-writer dropping another service's subjects.
var StreamSubjects = []string{
	SubjectOrderCreated,
	SubjectReserveInventory,
	SubjectReleaseInventory,
	SubjectChargePayment,
	SubjectInventoryReserved,
	SubjectInventoryFailed,
	SubjectPaymentCharged,
	SubjectPaymentFailed,
}

// ReserveInventory is the SubjectReserveInventory payload.
type ReserveInventory struct {
	OrderID  string `json:"order_id"`
	SKU      string `json:"sku"`
	Quantity int32  `json:"quantity"`
}

// InventoryReserved is the SubjectInventoryReserved payload.
type InventoryReserved struct {
	OrderID string `json:"order_id"`
}

// InventoryFailed is the SubjectInventoryFailed payload.
type InventoryFailed struct {
	OrderID string `json:"order_id"`
	Reason  string `json:"reason"`
}

// ChargePayment is the SubjectChargePayment payload.
type ChargePayment struct {
	OrderID     string `json:"order_id"`
	CustomerID  string `json:"customer_id"`
	AmountCents int64  `json:"amount_cents"`
}

// PaymentCharged is the SubjectPaymentCharged payload.
type PaymentCharged struct {
	OrderID   string `json:"order_id"`
	PaymentID string `json:"payment_id"`
}

// PaymentFailed is the SubjectPaymentFailed payload.
type PaymentFailed struct {
	OrderID string `json:"order_id"`
	Reason  string `json:"reason"`
}

// ReleaseInventory is the SubjectReleaseInventory (compensation) payload.
type ReleaseInventory struct {
	OrderID string `json:"order_id"`
}

// Order lifecycle statuses for the saga state machine. PENDING is the initial
// state; CONFIRMED and CANCELLED are terminal.
const (
	StatusPending   = "PENDING"
	StatusReserved  = "RESERVED"
	StatusCharged   = "CHARGED"
	StatusConfirmed = "CONFIRMED"
	StatusCancelled = "CANCELLED"
)
