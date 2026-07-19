// Package notify implements notification-svc's order.created consumer logic over
// core NATS: it extracts the W3C traceparent from the message header (continuing
// the producer's distributed trace) and logs a notification.
//
// Core NATS is fire-and-forget and at-most-once: there is no ack and no replay,
// so events published while this service is down are dropped. That is the
// deliberate contrast with inventory-svc's JetStream durable consumer, not a bug.
package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/natsx"
)

// tracer names the instrumentation scope for notification-svc-authored spans.
var tracer = otel.Tracer("notification-svc")

// Handler logs an at-most-once notification for each consumed order.created event.
type Handler struct{}

// NewHandler constructs a notify Handler.
func NewHandler() *Handler { return &Handler{} }

// Handle extracts the trace context from header, starts a CONSUMER span as a
// child of the producer's publish span, and logs the notification. There is no
// ack: core NATS delivery is fire-and-forget.
func (h *Handler) Handle(ctx context.Context, header nats.Header, data []byte) error {
	ctx = otel.GetTextMapPropagator().Extract(ctx, natsx.HeaderCarrier(header))

	ctx, span := tracer.Start(ctx, "consume "+events.SubjectOrderCreated,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.source.name", events.SubjectOrderCreated),
			attribute.String("messaging.operation", "process"),
			attribute.String("messaging.nats.delivery", "core"),
		),
	)
	defer span.End()

	var evt events.OrderCreated
	if err := json.Unmarshal(data, &evt); err != nil {
		span.RecordError(err)
		return fmt.Errorf("unmarshalling order.created: %w", err)
	}

	span.SetAttributes(attribute.String("order.id", evt.OrderID))
	slog.LogAttrs(ctx, slog.LevelInfo, "notification sent (core nats, at-most-once)",
		slog.String("order_id", evt.OrderID),
		slog.String("customer_id", evt.CustomerID),
		slog.Int64("amount_cents", evt.AmountCents),
	)
	return nil
}
