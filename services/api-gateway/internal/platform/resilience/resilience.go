// Package resilience decorates the downstream order gRPC client with a
// timeout + retry-with-backoff + circuit-breaker policy. It is a platform-layer
// decorator: it declares its OWN minimal inner interface (structurally satisfied
// by orderv1.OrderServiceClient) and never imports internal/feature/order, so the
// depguard feature-isolation rule holds. The returned *Client in turn structurally
// satisfies the feature's order.Client, so order.NewHandler accepts it.
package resilience

import (
	"context"
	"errors"
	"time"

	"github.com/sony/gobreaker/v2"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	grpccodes "google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	orderv1 "github.com/dpcat237/kilao/proto/gen/order/v1"
)

// ErrCircuitOpen is the domain sentinel returned (wrapped) when the breaker is
// open and the call is rejected without touching the downstream.
var ErrCircuitOpen = errors.New("resilience: circuit open")

// circuitOpenError wraps ErrCircuitOpen while also carrying a codes.Unavailable
// gRPC status, so the HTTP boundary's existing status.Code() switch maps it to a
// clean 503 WITHOUT the feature layer importing this platform package (which
// depguard forbids). errors.Is(err, ErrCircuitOpen) still holds for callers here.
type circuitOpenError struct{ *status.Status }

func newCircuitOpenError() error {
	return circuitOpenError{status.New(grpccodes.Unavailable, "circuit open")}
}

func (e circuitOpenError) Error() string { return e.Status.Err().Error() }
func (e circuitOpenError) Unwrap() error { return ErrCircuitOpen }

// GRPCStatus lets google.golang.org/grpc/status.Code(err) read codes.Unavailable.
func (e circuitOpenError) GRPCStatus() *status.Status { return e.Status }

// inner is the minimal downstream capability this package decorates. It is a
// consumer-defined interface, structurally satisfied by orderv1.OrderServiceClient.
// Declaring it here (rather than importing the feature's order.Client) keeps the
// platform layer free of any internal/feature import edge.
type inner interface {
	CreateOrder(ctx context.Context, in *orderv1.CreateOrderRequest, opts ...grpc.CallOption) (*orderv1.CreateOrderResponse, error)
	GetOrder(ctx context.Context, in *orderv1.GetOrderRequest, opts ...grpc.CallOption) (*orderv1.GetOrderResponse, error)
}

// Settings configures the resilience policy. Durations use time.Duration (never
// raw ints); BreakerThreshold is the consecutive-failure count that trips the breaker.
type Settings struct {
	// Timeout bounds each individual downstream attempt.
	Timeout time.Duration
	// Retries is the number of RETRIES after the first attempt (total attempts = 1+Retries).
	Retries int
	// BackoffBase is the first backoff delay; it doubles each retry (exponential).
	BackoffBase time.Duration
	// BreakerThreshold is the consecutive-failure count that opens the breaker.
	BreakerThreshold uint32
	// BreakerTimeout is how long the breaker stays open before probing half-open.
	BreakerTimeout time.Duration
}

// Client is a resilient decorator over an order gRPC client. Composition order is
// breaker OUTSIDE retry: one post-retry logical failure counts as ONE breaker
// observation, so a burst of retries within a single call does not artificially
// trip the breaker.
type Client struct {
	next    inner
	cfg     Settings
	breaker *gobreaker.CircuitBreaker[any]
}

// New builds a resilient Client wrapping next with the given policy.
func New(next inner, cfg Settings) *Client {
	threshold := cfg.BreakerThreshold
	breaker := gobreaker.NewCircuitBreaker[any](gobreaker.Settings{
		Name:    "order-svc",
		Timeout: cfg.BreakerTimeout,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return counts.ConsecutiveFailures >= threshold
		},
	})
	return &Client{next: next, cfg: cfg, breaker: breaker}
}

// CreateOrder wraps the downstream CreateOrder in the resilience policy.
//
// NOTE: CreateOrder is a WRITE, and retrying a write is generally UNSAFE (it can
// duplicate side effects such as a double charge). It is retried here only for
// this demo: the order-svc `error` fault returns BEFORE any side effect, so a
// retry cannot double-charge in the demoed failure mode. A production gateway
// would gate write-retries behind an idempotency key.
func (c *Client) CreateOrder(ctx context.Context, in *orderv1.CreateOrderRequest, opts ...grpc.CallOption) (*orderv1.CreateOrderResponse, error) {
	out, err := c.execute(ctx, func(ctx context.Context) (any, error) {
		return c.next.CreateOrder(ctx, in, opts...)
	})
	if err != nil {
		return nil, err
	}
	return out.(*orderv1.CreateOrderResponse), nil
}

// GetOrder wraps the downstream GetOrder in the resilience policy.
func (c *Client) GetOrder(ctx context.Context, in *orderv1.GetOrderRequest, opts ...grpc.CallOption) (*orderv1.GetOrderResponse, error) {
	out, err := c.execute(ctx, func(ctx context.Context) (any, error) {
		return c.next.GetOrder(ctx, in, opts...)
	})
	if err != nil {
		return nil, err
	}
	return out.(*orderv1.GetOrderResponse), nil
}

// execute runs call through the breaker (outer) and the retry loop (inner). On an
// open circuit it translates gobreaker.ErrOpenState to ErrCircuitOpen and records
// a span event so the trip is visible in Jaeger (R7).
func (c *Client) execute(ctx context.Context, call func(context.Context) (any, error)) (any, error) {
	span := trace.SpanFromContext(ctx)

	out, err := c.breaker.Execute(func() (any, error) {
		return c.retry(ctx, span, call)
	})
	if errors.Is(err, gobreaker.ErrOpenState) {
		span.AddEvent("circuit_open")
		span.SetStatus(otelcodes.Error, "circuit open")
		return nil, newCircuitOpenError()
	}
	return out, err
}

// retry attempts call up to 1+cfg.Retries times, backing off exponentially between
// attempts and honouring ctx.Done() (never a bare time.Sleep). Each retry emits a
// span event so retries appear as visible trace annotations (R7).
func (c *Client) retry(ctx context.Context, span trace.Span, call func(context.Context) (any, error)) (any, error) {
	backoff := c.cfg.BackoffBase
	var lastErr error

	for attempt := 0; attempt <= c.cfg.Retries; attempt++ {
		if attempt > 0 {
			span.AddEvent("retry", trace.WithAttributes(
				attribute.Int("retry.attempt", attempt),
			))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
			backoff *= 2
		}

		attemptCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
		out, err := call(attemptCtx)
		cancel()
		if err == nil {
			return out, nil
		}
		lastErr = err

		// Stop retrying once the caller's context is done.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, lastErr
}
