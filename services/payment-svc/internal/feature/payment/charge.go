package payment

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

// tracer names the instrumentation scope for payment-svc-authored spans.
var tracer = otel.Tracer("payment-svc")

// Publisher publishes a reply event body under subject with the given header.
type Publisher interface {
	Publish(ctx context.Context, subject string, header nats.Header, data []byte) error
}

// Fault configures the injected-failure gate for the saga charge path. When
// Enabled with Mode "fail", ChargeHandler replies payment.failed before any
// charge side effect, driving the coordinator's compensation.
type Fault struct {
	Enabled bool
	Mode    string
}

// ChargeHandler is the saga step consumer for saga.payment.charge: it charges an
// order into an in-memory idempotent ledger keyed by OrderID and publishes the
// payment.charged / payment.failed reply. It is separate from the gRPC Handler so
// the sync RPC path stays off the saga path.
type ChargeHandler struct {
	publisher Publisher
	fault     Fault

	mu       sync.Mutex
	payments map[string]string // OrderID -> paymentID
}

// NewChargeHandler constructs a ChargeHandler publishing replies via pub, with
// the injected-fault gate configured by fault.
func NewChargeHandler(pub Publisher, fault Fault) *ChargeHandler {
	return &ChargeHandler{publisher: pub, fault: fault, payments: make(map[string]string)}
}

// Handle processes a consumed saga.payment.charge command. Returning nil signals
// the caller to Ack (at-least-once); a non-nil error means don't ack so JetStream
// redelivers. subject is accepted to satisfy the multi-subject handler contract.
func (h *ChargeHandler) Handle(ctx context.Context, subject string, header nats.Header, data []byte) error {
	if subject != events.SubjectChargePayment {
		return fmt.Errorf("payment: unexpected subject %q", subject)
	}
	ctx = otel.GetTextMapPropagator().Extract(ctx, natsx.HeaderCarrier(header))

	ctx, span := tracer.Start(ctx, "consume "+events.SubjectChargePayment,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.source.name", events.SubjectChargePayment),
			attribute.String("messaging.operation", "process"),
			attribute.String("messaging.nats.delivery", "jetstream-durable"),
		),
	)
	defer span.End()

	var cmd events.ChargePayment
	if err := json.Unmarshal(data, &cmd); err != nil {
		span.RecordError(err)
		return fmt.Errorf("unmarshalling %s: %w", events.SubjectChargePayment, err)
	}
	span.SetAttributes(attribute.String("order.id", cmd.OrderID))

	// Injected-fault gate: reply failed BEFORE any charge side effect so a replay
	// cannot leave a phantom charge behind.
	if h.fault.Enabled && h.fault.Mode == "fail" {
		slog.LogAttrs(ctx, slog.LevelWarn, "payment charge injected fault",
			slog.String("order_id", cmd.OrderID),
		)
		return h.publishFailed(ctx, cmd.OrderID, "injected fault")
	}

	paymentID, duplicate := h.record(cmd.OrderID)

	slog.LogAttrs(ctx, slog.LevelInfo, "payment charged",
		slog.String("order_id", cmd.OrderID),
		slog.String("customer_id", cmd.CustomerID),
		slog.Int64("amount_cents", cmd.AmountCents),
		slog.String("payment_id", paymentID),
		slog.Bool("duplicate", duplicate),
	)
	return h.publishCharged(ctx, cmd.OrderID, paymentID)
}

// record returns the payment id for orderID, generating one on first charge so a
// redelivery for the same order returns the same id (effect-once).
func (h *ChargeHandler) record(orderID string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if id, ok := h.payments[orderID]; ok {
		return id, true
	}
	id := newID("pay")
	h.payments[orderID] = id
	return id, false
}

func (h *ChargeHandler) publishCharged(ctx context.Context, orderID, paymentID string) error {
	body, err := json.Marshal(events.PaymentCharged{OrderID: orderID, PaymentID: paymentID})
	if err != nil {
		return fmt.Errorf("marshalling %s: %w", events.SubjectPaymentCharged, err)
	}
	return h.publishReply(ctx, events.SubjectPaymentCharged, orderID, body)
}

func (h *ChargeHandler) publishFailed(ctx context.Context, orderID, reason string) error {
	body, err := json.Marshal(events.PaymentFailed{OrderID: orderID, Reason: reason})
	if err != nil {
		return fmt.Errorf("marshalling %s: %w", events.SubjectPaymentFailed, err)
	}
	return h.publishReply(ctx, events.SubjectPaymentFailed, orderID, body)
}

func (h *ChargeHandler) publishReply(ctx context.Context, subject, orderID string, body []byte) error {
	ctx, span := tracer.Start(ctx, "publish "+subject,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.destination.name", subject),
			attribute.String("messaging.operation", "publish"),
			attribute.String("order.id", orderID),
		),
	)
	defer span.End()

	header := make(nats.Header)
	otel.GetTextMapPropagator().Inject(ctx, natsx.HeaderCarrier(header))

	if err := h.publisher.Publish(ctx, subject, header, body); err != nil {
		span.RecordError(err)
		return fmt.Errorf("publishing %s: %w", subject, err)
	}
	return nil
}

// Charged returns the number of orders charged in the in-memory ledger (test/debug).
func (h *ChargeHandler) Charged() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.payments)
}
