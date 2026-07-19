// Package bridge implements order-bridge's core logic: it consumes order.created
// off core NATS, extracts the W3C traceparent from the message header (continuing
// the producer's distributed trace), wraps the payload in a CloudEvent carrying
// that trace context as a distributed-tracing extension, and forwards it to the
// Knative Broker. This is the source adapter that gets NATS events into Eventing.
package bridge

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"

	ceotel "github.com/cloudevents/sdk-go/observability/opentelemetry/v2/client"
	cloudevents "github.com/cloudevents/sdk-go/v2"
	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/natsx"
)

// tracer names the instrumentation scope for order-bridge-authored spans.
var tracer = otel.Tracer("order-bridge")

// eventSource identifies order-bridge as the CloudEvent producer.
const eventSource = "kilao/order-bridge"

// Emitter sends a CloudEvent to the configured sink (the Knative Broker ingress).
// It is a consumer-defined interface satisfied by the platform ceclient.Emitter.
type Emitter interface {
	Send(ctx context.Context, event cloudevents.Event) error
}

// Handler bridges core-NATS order.created messages to CloudEvents.
type Handler struct {
	emitter Emitter
}

// NewHandler constructs a bridge Handler backed by the given Emitter.
func NewHandler(emitter Emitter) *Handler { return &Handler{emitter: emitter} }

// Handle extracts the trace context from header, starts a PRODUCER span, wraps
// the order.created payload in a CloudEvent carrying the traceparent, and sends
// it to the Broker.
func (h *Handler) Handle(ctx context.Context, header nats.Header, data []byte) error {
	ctx = otel.GetTextMapPropagator().Extract(ctx, natsx.HeaderCarrier(header))

	ctx, span := tracer.Start(ctx, "bridge "+events.SubjectOrderCreated,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.source.name", events.SubjectOrderCreated),
			attribute.String("messaging.operation", "process"),
		),
	)
	defer span.End()

	var evt events.OrderCreated
	if err := json.Unmarshal(data, &evt); err != nil {
		span.RecordError(err)
		return fmt.Errorf("unmarshalling order.created: %w", err)
	}
	span.SetAttributes(attribute.String("order.id", evt.OrderID))

	ce := cloudevents.NewEvent()
	ce.SetID(newID())
	ce.SetSource(eventSource)
	ce.SetType(events.SubjectOrderCreated)
	if err := ce.SetData(cloudevents.ApplicationJSON, evt); err != nil {
		span.RecordError(err)
		return fmt.Errorf("setting cloudevent data: %w", err)
	}

	// Carry the live trace context into the CloudEvent (distributed-tracing
	// extension) so the Broker's subscriber continues the same trace.
	ceotel.InjectDistributedTracingExtension(ctx, ce)

	if err := h.emitter.Send(ctx, ce); err != nil {
		span.RecordError(err)
		return fmt.Errorf("sending cloudevent to broker: %w", err)
	}

	slog.LogAttrs(ctx, slog.LevelInfo, "bridged order.created to broker",
		slog.String("order_id", evt.OrderID),
		slog.String("event_id", ce.ID()),
	)
	return nil
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "evt_" + hex.EncodeToString(b[:])
}
