package natsx

import (
	"context"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// propagator matches the global one configured in pkg/otel (W3C tracecontext).
var propagator = propagation.TraceContext{}

func TestHeaderCarrier_RoundTripsTraceContext(t *testing.T) {
	// Start from a known remote span context and inject it into a NATS header.
	traceID, err := trace.TraceIDFromHex("0123456789abcdef0123456789abcdef")
	require.NoError(t, err)
	spanID, err := trace.SpanIDFromHex("0123456789abcdef")
	require.NoError(t, err)

	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
		Remote:     true,
	})
	srcCtx := trace.ContextWithSpanContext(context.Background(), sc)

	header := make(nats.Header)
	propagator.Inject(srcCtx, HeaderCarrier(header))

	require.NotEmpty(t, header.Get("traceparent"), "traceparent must be injected into the header")

	// Extract on the consumer side and confirm the same trace/span survives.
	dstCtx := propagator.Extract(context.Background(), HeaderCarrier(header))
	got := trace.SpanContextFromContext(dstCtx)

	require.Equal(t, traceID, got.TraceID())
	require.Equal(t, spanID, got.SpanID())
	require.True(t, got.IsSampled())
}

func TestHeaderCarrier_Keys(t *testing.T) {
	header := make(nats.Header)
	header.Set("traceparent", "v")
	header.Set("tracestate", "v")

	require.ElementsMatch(t, []string{"traceparent", "tracestate"}, HeaderCarrier(header).Keys())
}

func TestHeaderCarrier_GetMissingReturnsEmpty(t *testing.T) {
	require.Empty(t, HeaderCarrier(make(nats.Header)).Get("absent"))
}
