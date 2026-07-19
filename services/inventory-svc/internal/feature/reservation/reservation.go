// Package reservation implements inventory-svc's order.created consumer logic:
// it extracts the W3C traceparent from the message header (continuing the same
// distributed trace as the producer), then records an in-memory reservation.
//
// Persistence is deliberately in-memory here (task 8 adds Postgres/Redis).
package reservation

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/natsx"
)

// tracer names the instrumentation scope for inventory-svc-authored spans.
var tracer = otel.Tracer("inventory-svc")

// Handler reserves inventory for each consumed order.created event, keeping the
// reservation set in memory.
type Handler struct {
	mu       sync.Mutex
	reserved map[string]events.OrderCreated
}

// NewHandler constructs a reservation Handler with an empty in-memory store.
func NewHandler() *Handler {
	return &Handler{reserved: make(map[string]events.OrderCreated)}
}

// Handle extracts the trace context from header, starts a CONSUMER span as a
// child of the producer's publish span, and records the reservation. Returning
// nil signals the caller to Ack (at-least-once); a non-nil error means don't ack
// so JetStream redelivers.
func (h *Handler) Handle(ctx context.Context, header nats.Header, data []byte) error {
	ctx = otel.GetTextMapPropagator().Extract(ctx, natsx.HeaderCarrier(header))

	ctx, span := tracer.Start(ctx, "consume "+events.SubjectOrderCreated,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.source.name", events.SubjectOrderCreated),
			attribute.String("messaging.operation", "process"),
			attribute.String("messaging.nats.delivery", "jetstream-durable"),
		),
	)
	defer span.End()

	var evt events.OrderCreated
	if err := json.Unmarshal(data, &evt); err != nil {
		span.RecordError(err)
		return fmt.Errorf("unmarshalling order.created: %w", err)
	}

	h.mu.Lock()
	h.reserved[evt.OrderID] = evt
	count := len(h.reserved)
	h.mu.Unlock()

	span.SetAttributes(attribute.String("order.id", evt.OrderID))
	slog.LogAttrs(ctx, slog.LevelInfo, "inventory reserved (jetstream, acked)",
		slog.String("order_id", evt.OrderID),
		slog.String("customer_id", evt.CustomerID),
		slog.Int64("amount_cents", evt.AmountCents),
		slog.Int("total_reservations", count),
	)
	return nil
}

// Reservations returns the current number of in-memory reservations (test/debug).
func (h *Handler) Reservations() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.reserved)
}
