// Package receipt implements order-receipt's CloudEvents sink logic: it continues
// the distributed trace carried by the incoming CloudEvent, records a receipt for
// the order.created event, and ACKs it. Deployed as a Knative Serving Service and
// subscribed to the Broker via a Trigger filtering on the order.created type.
package receipt

import (
	"context"
	"log/slog"

	ceotel "github.com/cloudevents/sdk-go/observability/opentelemetry/v2/client"
	cloudevents "github.com/cloudevents/sdk-go/v2"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/dpcat237/kilao/pkg/events"
)

// tracer names the instrumentation scope for order-receipt-authored spans.
var tracer = otel.Tracer("order-receipt")

// Handler records a receipt for each order.created CloudEvent delivered by the
// Broker via a Trigger.
type Handler struct{}

// NewHandler constructs a receipt Handler.
func NewHandler() *Handler { return &Handler{} }

// Handle continues the trace carried by the CloudEvent (distributed-tracing
// extension), starts a CONSUMER span, records the receipt, and ACKs. A malformed
// payload is NACKed (not retried — the in-memory Broker would otherwise redeliver
// a poison event).
func (h *Handler) Handle(ctx context.Context, event cloudevents.Event) cloudevents.Result {
	ctx = ceotel.ExtractDistributedTracingExtension(ctx, event)

	ctx, span := tracer.Start(ctx, "receipt "+event.Type(),
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "knative-eventing"),
			attribute.String("cloudevents.event_type", event.Type()),
			attribute.String("cloudevents.event_id", event.ID()),
		),
	)
	defer span.End()

	var oc events.OrderCreated
	if err := event.DataAs(&oc); err != nil {
		span.RecordError(err)
		slog.LogAttrs(ctx, slog.LevelError, "decoding order.created cloudevent", slog.Any("err", err))
		return cloudevents.NewReceipt(false, "malformed order.created event: %v", err)
	}

	span.SetAttributes(attribute.String("order.id", oc.OrderID))
	slog.LogAttrs(ctx, slog.LevelInfo, "order receipt recorded",
		slog.String("order_id", oc.OrderID),
		slog.String("customer_id", oc.CustomerID),
		slog.Int64("amount_cents", oc.AmountCents),
	)
	return cloudevents.ResultACK
}
