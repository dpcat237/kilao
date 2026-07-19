// Package order implements the order-svc gRPC CreateOrder feature.
package order

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/natsx"
	orderv1 "github.com/dpcat237/kilao/proto/gen/order/v1"
	paymentv1 "github.com/dpcat237/kilao/proto/gen/payment/v1"
)

// PaymentCharger is the minimal payment-service capability order-svc consumes.
// It is a consumer-defined interface satisfied by paymentv1.PaymentServiceClient.
type PaymentCharger interface {
	Charge(ctx context.Context, in *paymentv1.ChargeRequest, opts ...grpc.CallOption) (*paymentv1.ChargeResponse, error)
}

// Publisher is the minimal NATS-publish capability order-svc consumes to emit
// order.created. It is a consumer-defined interface satisfied by the platform
// natsclient.Publisher; the concrete client is wired in cmd/server.
type Publisher interface {
	Publish(ctx context.Context, subject string, header nats.Header, data []byte) error
}

// Store is the minimal persistence capability order-svc consumes. It is a
// consumer-defined interface satisfied by *Repo.
type Store interface {
	Insert(ctx context.Context, o Order) error
	GetByID(ctx context.Context, id string) (Order, error)
}

// Cache is the minimal cache capability order-svc consumes for cache-aside
// reads. It is a consumer-defined interface satisfied by *cache.Client.
type Cache interface {
	Get(ctx context.Context, key string) (value string, found bool, err error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
}

// Fault configures order-svc's injected-fault toggle for the resilience demo
// (task 15, R6/R7). It mirrors config.Fault so the feature stays decoupled from
// the config package. Mode is "error" (return codes.Unavailable BEFORE any side
// effect) or "hang" (sleep past the gateway timeout, honouring ctx). Off by default.
type Fault struct {
	Enabled bool
	Mode    string
	Delay   time.Duration
}

// Handler implements the OrderService gRPC server, charging via a PaymentCharger,
// publishing order.created via a Publisher, persisting via a Store, and serving
// reads cache-aside via a Cache.
type Handler struct {
	orderv1.UnimplementedOrderServiceServer
	payments  PaymentCharger
	publisher Publisher
	store     Store
	cache     Cache
	cacheTTL  time.Duration
	fault     Fault
}

// NewHandler constructs an order Handler backed by the given payment client,
// event publisher, persistence store, and cache (with the given cache TTL). The
// fault toggle is off by default (a zero Fault); it is flipped only for the demo.
func NewHandler(payments PaymentCharger, publisher Publisher, store Store, c Cache, cacheTTL time.Duration, fault Fault) *Handler {
	return &Handler{payments: payments, publisher: publisher, store: store, cache: c, cacheTTL: cacheTTL, fault: fault}
}

// Register wires the order Handler onto a gRPC server.
func (h *Handler) Register(srv *grpc.Server) {
	orderv1.RegisterOrderServiceServer(srv, h)
}

// tracer names the instrumentation scope for order-svc-authored spans.
var tracer = otel.Tracer("order-svc")

// CreateOrder validates the request, creates an order id, charges it via the
// downstream payment service (sync gRPC), then publishes order.created to NATS
// so inventory-svc and notification-svc can fan out asynchronously.
func (h *Handler) CreateOrder(ctx context.Context, req *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
	// Injected-fault gate (task 15, R6/R7). Runs BEFORE any side effect so a
	// gateway retry cannot double-charge in the demoed failure mode.
	if h.fault.Enabled {
		switch h.fault.Mode {
		case "hang":
			// Sleep past the gateway timeout, honouring ctx (never a bare Sleep).
			select {
			case <-time.After(h.fault.Delay):
			case <-ctx.Done():
				return nil, status.FromContextError(ctx.Err()).Err()
			}
			return nil, status.Error(codes.Unavailable, "injected fault: hang")
		default: // "error"
			return nil, status.Error(codes.Unavailable, "injected fault")
		}
	}

	if req.GetCustomerId() == "" {
		return nil, status.Error(codes.InvalidArgument, "customer_id is required")
	}
	if req.GetAmountCents() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "amount_cents must be positive")
	}

	orderID := newID("ord")

	charge, err := h.payments.Charge(ctx, &paymentv1.ChargeRequest{
		OrderId:     orderID,
		CustomerId:  req.GetCustomerId(),
		AmountCents: req.GetAmountCents(),
	})
	if err != nil {
		slog.LogAttrs(ctx, slog.LevelError, "downstream charge failed",
			slog.String("order_id", orderID),
			slog.Any("err", err),
		)
		// Preserve the downstream gRPC status code for the caller.
		return nil, status.Errorf(status.Code(err), "charging order %s: %s", orderID, err)
	}

	if err := h.store.Insert(ctx, Order{
		ID:          orderID,
		CustomerID:  req.GetCustomerId(),
		AmountCents: req.GetAmountCents(),
		Status:      "CONFIRMED",
		PaymentID:   charge.GetPaymentId(),
	}); err != nil {
		slog.LogAttrs(ctx, slog.LevelError, "persisting order failed",
			slog.String("order_id", orderID),
			slog.Any("err", err),
		)
		return nil, status.Errorf(codes.Internal, "persisting order %s", orderID)
	}

	h.publishOrderCreated(ctx, events.OrderCreated{
		OrderID:     orderID,
		CustomerID:  req.GetCustomerId(),
		AmountCents: req.GetAmountCents(),
	})

	slog.LogAttrs(ctx, slog.LevelInfo, "order created",
		slog.String("order_id", orderID),
		slog.String("payment_id", charge.GetPaymentId()),
	)

	return &orderv1.CreateOrderResponse{
		OrderId:   orderID,
		PaymentId: charge.GetPaymentId(),
		Status:    "CONFIRMED",
	}, nil
}

// GetOrder returns a previously created order, served cache-aside via Redis with
// a Postgres fallback. A missing order maps to codes.NotFound.
func (h *Handler) GetOrder(ctx context.Context, req *orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error) {
	if req.GetOrderId() == "" {
		return nil, status.Error(codes.InvalidArgument, "order_id is required")
	}

	o, err := h.get(ctx, req.GetOrderId())
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, status.Errorf(codes.NotFound, "order %s not found", req.GetOrderId())
		}
		slog.LogAttrs(ctx, slog.LevelError, "getting order failed",
			slog.String("order_id", req.GetOrderId()),
			slog.Any("err", err),
		)
		return nil, status.Errorf(codes.Internal, "getting order %s", req.GetOrderId())
	}

	return &orderv1.GetOrderResponse{
		OrderId:     o.ID,
		CustomerId:  o.CustomerID,
		AmountCents: o.AmountCents,
		Status:      o.Status,
		PaymentId:   o.PaymentID,
	}, nil
}

// publishOrderCreated emits the order.created event inside a child PRODUCER span
// and injects the live W3C traceparent into the NATS header so both async
// consumers continue the same distributed trace. A publish failure is logged,
// not surfaced: the order + payment already succeeded.
func (h *Handler) publishOrderCreated(ctx context.Context, evt events.OrderCreated) {
	ctx, span := tracer.Start(ctx, "publish "+events.SubjectOrderCreated,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.destination.name", events.SubjectOrderCreated),
			attribute.String("messaging.operation", "publish"),
		),
	)
	defer span.End()

	body, err := json.Marshal(evt)
	if err != nil {
		span.RecordError(err)
		slog.LogAttrs(ctx, slog.LevelError, "marshalling order.created", slog.Any("err", err))
		return
	}

	header := make(nats.Header)
	otel.GetTextMapPropagator().Inject(ctx, natsx.HeaderCarrier(header))

	if err := h.publisher.Publish(ctx, events.SubjectOrderCreated, header, body); err != nil {
		span.RecordError(err)
		slog.LogAttrs(ctx, slog.LevelError, "publishing order.created",
			slog.String("order_id", evt.OrderID),
			slog.Any("err", err),
		)
	}
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}
