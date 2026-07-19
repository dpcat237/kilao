// Package order implements the order-svc gRPC CreateOrder feature and the
// orchestration saga coordinator that drives an order to CONFIRMED (or CANCELLED)
// over NATS JetStream.
package order

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/natsx"
	orderv1 "github.com/dpcat237/kilao/proto/gen/order/v1"
)

// Publisher is the minimal NATS-publish capability order-svc consumes. It is a
// consumer-defined interface satisfied by the platform natsclient.Publisher; the
// concrete client is wired in cmd/server.
type Publisher interface {
	Publish(ctx context.Context, subject string, header nats.Header, data []byte) error
}

// Store is the minimal persistence capability the CreateOrder path consumes. It
// is a consumer-defined interface satisfied by *Repo. InsertWithOutbox commits
// the PENDING order and the saga-start command (the outbox row) atomically.
type Store interface {
	InsertWithOutbox(ctx context.Context, o Order, ob OutboxRow) error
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

// Handler implements the OrderService gRPC server. CreateOrder persists the order
// PENDING and enqueues the saga-start command via the transactional outbox (the
// synchronous payment charge is gone — the saga coordinator drives the flow
// asynchronously). GetOrder serves reads cache-aside via a Cache.
type Handler struct {
	orderv1.UnimplementedOrderServiceServer
	store    Store
	cache    Cache
	cacheTTL time.Duration
	fault    Fault
}

// NewHandler constructs an order Handler backed by the given persistence store
// and cache (with the given cache TTL). The fault toggle is off by default (a
// zero Fault); it is flipped only for the demo.
func NewHandler(store Store, c Cache, cacheTTL time.Duration, fault Fault) *Handler {
	return &Handler{store: store, cache: c, cacheTTL: cacheTTL, fault: fault}
}

// Register wires the order Handler onto a gRPC server.
func (h *Handler) Register(srv *grpc.Server) {
	orderv1.RegisterOrderServiceServer(srv, h)
}

// tracer names the instrumentation scope for order-svc-authored spans.
var tracer = otel.Tracer("order-svc")

// CreateOrder validates the request, creates an order id, and persists the order
// PENDING together with a saga.inventory.reserve command in the transactional
// outbox — one atomic commit. It returns immediately with the PENDING order; the
// saga coordinator (over JetStream) drives it to CONFIRMED or CANCELLED. There is
// no synchronous payment charge on this path any more.
func (h *Handler) CreateOrder(ctx context.Context, req *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
	// Injected-fault gate (task 15, R6/R7). Runs BEFORE any side effect so a
	// gateway retry cannot double-enqueue in the demoed failure mode.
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

	outboxRow, err := h.buildReserveOutbox(ctx, orderID, req)
	if err != nil {
		slog.LogAttrs(ctx, slog.LevelError, "building saga-start command failed",
			slog.String("order_id", orderID),
			slog.Any("err", err),
		)
		return nil, status.Errorf(codes.Internal, "starting order %s", orderID)
	}

	order := Order{
		ID:          orderID,
		CustomerID:  req.GetCustomerId(),
		AmountCents: req.GetAmountCents(),
		Status:      events.StatusPending,
	}
	if err := h.store.InsertWithOutbox(ctx, order, outboxRow); err != nil {
		slog.LogAttrs(ctx, slog.LevelError, "persisting pending order failed",
			slog.String("order_id", orderID),
			slog.Any("err", err),
		)
		return nil, status.Errorf(codes.Internal, "persisting order %s", orderID)
	}

	slog.LogAttrs(ctx, slog.LevelInfo, "order accepted (pending)",
		slog.String("order_id", orderID),
		slog.String("status", events.StatusPending),
	)

	return &orderv1.CreateOrderResponse{
		OrderId: orderID,
		Status:  events.StatusPending,
	}, nil
}

// buildReserveOutbox builds the saga-start outbox row: a saga.inventory.reserve
// command carrying the order facts, with the live W3C traceparent injected into
// the (marshalled) NATS headers so the relay-published command and every saga
// step continue the same distributed trace.
func (h *Handler) buildReserveOutbox(ctx context.Context, orderID string, req *orderv1.CreateOrderRequest) (OutboxRow, error) {
	_, span := tracer.Start(ctx, "enqueue "+events.SubjectReserveInventory,
		trace.WithSpanKind(trace.SpanKindProducer))
	defer span.End()

	payload, err := json.Marshal(events.ReserveInventory{
		OrderID:  orderID,
		SKU:      req.GetSku(),
		Quantity: req.GetQuantity(),
	})
	if err != nil {
		span.RecordError(err)
		return OutboxRow{}, err
	}

	header := make(nats.Header)
	// span context (this producer span) carries the trace; inject it so consumers continue it.
	otel.GetTextMapPropagator().Inject(trace.ContextWithSpan(ctx, span), natsx.HeaderCarrier(header))
	headers, err := marshalHeader(header)
	if err != nil {
		span.RecordError(err)
		return OutboxRow{}, err
	}

	return OutboxRow{
		ID:      newID("obx"),
		Subject: events.SubjectReserveInventory,
		Headers: headers,
		Payload: payload,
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

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

// marshalHeader serializes a nats.Header (a map[string][]string) to JSON bytes
// for the outbox Headers column. It mirrors the platform outbox relay's decode
// format exactly so the header set — including the W3C traceparent — round-trips
// to the relay. The feature cannot import the platform outbox package (depguard),
// hence this local twin of its MarshalHeader.
func marshalHeader(h nats.Header) ([]byte, error) {
	data, err := json.Marshal(map[string][]string(h))
	if err != nil {
		return nil, fmt.Errorf("marshalling nats header: %w", err)
	}
	return data, nil
}
