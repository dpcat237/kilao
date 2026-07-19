package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/natsx"
)

// StatusStore is the minimal persistence the saga coordinator consumes to read
// the current order and advance its status. It is a consumer-defined interface
// satisfied by *Repo. UpdateStatus sets payment_id when a non-empty paymentID is
// supplied (the CHARGED/CONFIRMED transition); otherwise it leaves it untouched.
type StatusStore interface {
	GetByID(ctx context.Context, id string) (Order, error)
	UpdateStatus(ctx context.Context, id, status, paymentID string) error
}

// Coordinator is the orchestration-saga coordinator. It consumes the four saga
// reply subjects, advances the order state machine, and issues the next command
// (or a compensation) via a Publisher. It lives in the feature package and holds
// no platform dependency; the JetStream consumer in the platform layer calls its
// Handle method through a consumer-defined interface, wired in cmd/server.
type Coordinator struct {
	publisher Publisher
	store     StatusStore
}

// NewCoordinator constructs a saga Coordinator that reads/advances orders via
// store and issues follow-up commands via pub.
func NewCoordinator(pub Publisher, store StatusStore) *Coordinator {
	return &Coordinator{publisher: pub, store: store}
}

// Handle extracts the W3C traceparent from the reply header (continuing the
// saga's distributed trace), starts a consumer span, and dispatches on subject.
// Returning nil means Ack (at-least-once): transitions are idempotent — a reply
// for an order already in a terminal state (CONFIRMED/CANCELLED) is a logged
// no-op. An unknown subject is a warned no-op (acked). A non-nil error means the
// message is not acked and JetStream redelivers.
func (c *Coordinator) Handle(ctx context.Context, subject string, header nats.Header, data []byte) error {
	ctx = otel.GetTextMapPropagator().Extract(ctx, natsx.HeaderCarrier(header))
	ctx, span := tracer.Start(ctx, "consume "+subject,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.source.name", subject),
			attribute.String("messaging.operation", "process"),
			attribute.String("messaging.nats.delivery", "jetstream-durable"),
		),
	)
	defer span.End()

	switch subject {
	case events.SubjectInventoryReserved:
		return c.onInventoryReserved(ctx, span, data)
	case events.SubjectPaymentCharged:
		return c.onPaymentCharged(ctx, span, data)
	case events.SubjectPaymentFailed:
		return c.onPaymentFailed(ctx, span, data)
	case events.SubjectInventoryFailed:
		return c.onInventoryFailed(ctx, span, data)
	default:
		slog.LogAttrs(ctx, slog.LevelWarn, "saga: unknown reply subject; acking as no-op",
			slog.String("subject", subject))
		return nil
	}
}

// onInventoryReserved advances PENDING → RESERVED and issues the charge command.
func (c *Coordinator) onInventoryReserved(ctx context.Context, span trace.Span, data []byte) error {
	var reply events.InventoryReserved
	if err := json.Unmarshal(data, &reply); err != nil {
		span.RecordError(err)
		return fmt.Errorf("unmarshalling %s: %w", events.SubjectInventoryReserved, err)
	}
	span.SetAttributes(attribute.String("order.id", reply.OrderID))

	o, terminal, err := c.loadForTransition(ctx, reply.OrderID)
	if err != nil {
		span.RecordError(err)
		return err
	}
	if terminal {
		return nil
	}

	if err := c.store.UpdateStatus(ctx, reply.OrderID, events.StatusReserved, ""); err != nil {
		span.RecordError(err)
		return fmt.Errorf("marking order %s reserved: %w", reply.OrderID, err)
	}

	payload, err := json.Marshal(events.ChargePayment{
		OrderID:     reply.OrderID,
		CustomerID:  o.CustomerID,
		AmountCents: o.AmountCents,
	})
	if err != nil {
		span.RecordError(err)
		return fmt.Errorf("marshalling %s: %w", events.SubjectChargePayment, err)
	}
	return c.publish(ctx, events.SubjectChargePayment, reply.OrderID, payload)
}

// onPaymentCharged advances RESERVED → CHARGED → CONFIRMED (recording the
// payment id) and republishes order.created so notification-svc's existing
// fan-out fires on the confirmed order.
func (c *Coordinator) onPaymentCharged(ctx context.Context, span trace.Span, data []byte) error {
	var reply events.PaymentCharged
	if err := json.Unmarshal(data, &reply); err != nil {
		span.RecordError(err)
		return fmt.Errorf("unmarshalling %s: %w", events.SubjectPaymentCharged, err)
	}
	span.SetAttributes(attribute.String("order.id", reply.OrderID))

	o, terminal, err := c.loadForTransition(ctx, reply.OrderID)
	if err != nil {
		span.RecordError(err)
		return err
	}
	if terminal {
		return nil
	}

	if err := c.store.UpdateStatus(ctx, reply.OrderID, events.StatusCharged, reply.PaymentID); err != nil {
		span.RecordError(err)
		return fmt.Errorf("marking order %s charged: %w", reply.OrderID, err)
	}
	if err := c.store.UpdateStatus(ctx, reply.OrderID, events.StatusConfirmed, reply.PaymentID); err != nil {
		span.RecordError(err)
		return fmt.Errorf("marking order %s confirmed: %w", reply.OrderID, err)
	}

	payload, err := json.Marshal(events.OrderCreated{
		OrderID:     reply.OrderID,
		CustomerID:  o.CustomerID,
		AmountCents: o.AmountCents,
	})
	if err != nil {
		span.RecordError(err)
		return fmt.Errorf("marshalling %s: %w", events.SubjectOrderCreated, err)
	}
	return c.publish(ctx, events.SubjectOrderCreated, reply.OrderID, payload)
}

// onPaymentFailed compensates a prior reservation (release) and cancels the order.
func (c *Coordinator) onPaymentFailed(ctx context.Context, span trace.Span, data []byte) error {
	var reply events.PaymentFailed
	if err := json.Unmarshal(data, &reply); err != nil {
		span.RecordError(err)
		return fmt.Errorf("unmarshalling %s: %w", events.SubjectPaymentFailed, err)
	}
	span.SetAttributes(attribute.String("order.id", reply.OrderID))

	_, terminal, err := c.loadForTransition(ctx, reply.OrderID)
	if err != nil {
		span.RecordError(err)
		return err
	}
	if terminal {
		return nil
	}

	payload, err := json.Marshal(events.ReleaseInventory{OrderID: reply.OrderID})
	if err != nil {
		span.RecordError(err)
		return fmt.Errorf("marshalling %s: %w", events.SubjectReleaseInventory, err)
	}
	if err := c.publish(ctx, events.SubjectReleaseInventory, reply.OrderID, payload); err != nil {
		return err
	}
	if err := c.store.UpdateStatus(ctx, reply.OrderID, events.StatusCancelled, ""); err != nil {
		span.RecordError(err)
		return fmt.Errorf("marking order %s cancelled: %w", reply.OrderID, err)
	}
	return nil
}

// onInventoryFailed cancels the order; there is no reservation to compensate.
func (c *Coordinator) onInventoryFailed(ctx context.Context, span trace.Span, data []byte) error {
	var reply events.InventoryFailed
	if err := json.Unmarshal(data, &reply); err != nil {
		span.RecordError(err)
		return fmt.Errorf("unmarshalling %s: %w", events.SubjectInventoryFailed, err)
	}
	span.SetAttributes(attribute.String("order.id", reply.OrderID))

	_, terminal, err := c.loadForTransition(ctx, reply.OrderID)
	if err != nil {
		span.RecordError(err)
		return err
	}
	if terminal {
		return nil
	}

	if err := c.store.UpdateStatus(ctx, reply.OrderID, events.StatusCancelled, ""); err != nil {
		span.RecordError(err)
		return fmt.Errorf("marking order %s cancelled: %w", reply.OrderID, err)
	}
	return nil
}

// loadForTransition loads the order and reports whether it is already terminal
// (CONFIRMED/CANCELLED). A terminal order makes the caller a no-op so redelivered
// replies are idempotent. A missing order is treated as terminal (nothing to do)
// rather than an error, so a stale reply cannot wedge the consumer.
func (c *Coordinator) loadForTransition(ctx context.Context, orderID string) (Order, bool, error) {
	o, err := c.store.GetByID(ctx, orderID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			slog.LogAttrs(ctx, slog.LevelWarn, "saga: reply for unknown order; acking as no-op",
				slog.String("order_id", orderID))
			return Order{}, true, nil
		}
		return Order{}, false, fmt.Errorf("loading order %s: %w", orderID, err)
	}
	if o.Status == events.StatusConfirmed || o.Status == events.StatusCancelled {
		slog.LogAttrs(ctx, slog.LevelInfo, "saga: reply for terminal order; ignoring",
			slog.String("order_id", orderID),
			slog.String("status", o.Status))
		return o, true, nil
	}
	return o, false, nil
}

// publish emits a saga command/event inside a producer span, injecting the live
// traceparent into the NATS header so the next step continues the trace.
func (c *Coordinator) publish(ctx context.Context, subject, orderID string, payload []byte) error {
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

	if err := c.publisher.Publish(ctx, subject, header, payload); err != nil {
		span.RecordError(err)
		return fmt.Errorf("publishing %s: %w", subject, err)
	}
	return nil
}
