// Package reservation implements inventory-svc's saga step logic: it consumes the
// reserve and release commands issued by the order-svc coordinator, maintains an
// in-memory reservation ledger keyed by OrderID, and publishes the reserved reply.
// It extracts the W3C traceparent from each command header (continuing the same
// distributed trace as the coordinator) and injects it back onto the reply.
//
// Persistence is deliberately in-memory here; reserve and release are idempotent
// (effect-once) so JetStream redelivery is safe.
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

// Publisher publishes a reply event body under subject with the given header.
type Publisher interface {
	Publish(ctx context.Context, subject string, header nats.Header, data []byte) error
}

// Handler reserves and releases inventory for the order saga, keeping the set of
// active reservations in memory guarded by a mutex.
type Handler struct {
	publisher Publisher

	mu       sync.Mutex
	reserved map[string]events.ReserveInventory
}

// NewHandler constructs a reservation Handler that publishes replies via pub.
func NewHandler(pub Publisher) *Handler {
	return &Handler{publisher: pub, reserved: make(map[string]events.ReserveInventory)}
}

// Handle dispatches a consumed saga command on its subject: reserve records a
// reservation and replies inventory.reserved; release removes it. Returning nil
// signals the caller to Ack (at-least-once); a non-nil error means don't ack so
// JetStream redelivers.
func (h *Handler) Handle(ctx context.Context, subject string, header nats.Header, data []byte) error {
	ctx = otel.GetTextMapPropagator().Extract(ctx, natsx.HeaderCarrier(header))

	switch subject {
	case events.SubjectReserveInventory:
		return h.handleReserve(ctx, data)
	case events.SubjectReleaseInventory:
		return h.handleRelease(ctx, data)
	default:
		return fmt.Errorf("reservation: unexpected subject %q", subject)
	}
}

func (h *Handler) handleReserve(ctx context.Context, data []byte) error {
	ctx, span := tracer.Start(ctx, "consume "+events.SubjectReserveInventory,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.source.name", events.SubjectReserveInventory),
			attribute.String("messaging.operation", "process"),
			attribute.String("messaging.nats.delivery", "jetstream-durable"),
		),
	)
	defer span.End()

	var cmd events.ReserveInventory
	if err := json.Unmarshal(data, &cmd); err != nil {
		span.RecordError(err)
		return fmt.Errorf("unmarshalling %s: %w", events.SubjectReserveInventory, err)
	}
	span.SetAttributes(attribute.String("order.id", cmd.OrderID))

	h.mu.Lock()
	_, already := h.reserved[cmd.OrderID]
	if !already {
		h.reserved[cmd.OrderID] = cmd
	}
	count := len(h.reserved)
	h.mu.Unlock()

	slog.LogAttrs(ctx, slog.LevelInfo, "inventory reserved",
		slog.String("order_id", cmd.OrderID),
		slog.String("sku", cmd.SKU),
		slog.Int("quantity", int(cmd.Quantity)),
		slog.Bool("duplicate", already),
		slog.Int("total_reservations", count),
	)

	return h.publishReserved(ctx, cmd.OrderID)
}

func (h *Handler) handleRelease(ctx context.Context, data []byte) error {
	ctx, span := tracer.Start(ctx, "consume "+events.SubjectReleaseInventory,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.source.name", events.SubjectReleaseInventory),
			attribute.String("messaging.operation", "process"),
			attribute.String("messaging.nats.delivery", "jetstream-durable"),
		),
	)
	defer span.End()

	var cmd events.ReleaseInventory
	if err := json.Unmarshal(data, &cmd); err != nil {
		span.RecordError(err)
		return fmt.Errorf("unmarshalling %s: %w", events.SubjectReleaseInventory, err)
	}
	span.SetAttributes(attribute.String("order.id", cmd.OrderID))

	h.mu.Lock()
	_, present := h.reserved[cmd.OrderID]
	delete(h.reserved, cmd.OrderID)
	count := len(h.reserved)
	h.mu.Unlock()

	slog.LogAttrs(ctx, slog.LevelInfo, "inventory released",
		slog.String("order_id", cmd.OrderID),
		slog.Bool("present", present),
		slog.Int("total_reservations", count),
	)
	return nil
}

func (h *Handler) publishReserved(ctx context.Context, orderID string) error {
	ctx, span := tracer.Start(ctx, "publish "+events.SubjectInventoryReserved,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.destination.name", events.SubjectInventoryReserved),
			attribute.String("messaging.operation", "publish"),
			attribute.String("order.id", orderID),
		),
	)
	defer span.End()

	body, err := json.Marshal(events.InventoryReserved{OrderID: orderID})
	if err != nil {
		span.RecordError(err)
		return fmt.Errorf("marshalling %s: %w", events.SubjectInventoryReserved, err)
	}

	header := make(nats.Header)
	otel.GetTextMapPropagator().Inject(ctx, natsx.HeaderCarrier(header))

	if err := h.publisher.Publish(ctx, events.SubjectInventoryReserved, header, body); err != nil {
		span.RecordError(err)
		return fmt.Errorf("publishing %s: %w", events.SubjectInventoryReserved, err)
	}
	return nil
}

// Reservations returns the current number of in-memory reservations (test/debug).
func (h *Handler) Reservations() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.reserved)
}
