package reservation

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/natsx"
)

// headerWithParent builds a nats.Header carrying a W3C traceparent for the given
// (trace, span) using the real propagator, exactly as order-svc would inject it.
func headerWithParent(traceID trace.TraceID, spanID trace.SpanID) nats.Header {
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
		Remote:     true,
	})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)
	header := make(nats.Header)
	propagation.TraceContext{}.Inject(ctx, natsx.HeaderCarrier(header))
	return header
}

func TestHandle_ExtractsParentAndRecordsReservation(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSyncer(exporter),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	traceID, err := trace.TraceIDFromHex("11111111111111111111111111111111")
	require.NoError(t, err)
	parentSpanID, err := trace.SpanIDFromHex("2222222222222222")
	require.NoError(t, err)
	header := headerWithParent(traceID, parentSpanID)

	body, err := json.Marshal(events.OrderCreated{OrderID: "ord_1", CustomerID: "cust_7", AmountCents: 999})
	require.NoError(t, err)

	h := NewHandler()
	require.NoError(t, h.Handle(context.Background(), header, body))

	// The consume span must be part of the injected trace and parented to the
	// producer's span — otherwise the async branch would be a separate trace.
	spans := exporter.GetSpans()
	require.Len(t, spans, 1)
	require.Equal(t, traceID, spans[0].SpanContext.TraceID())
	require.Equal(t, parentSpanID, spans[0].Parent.SpanID())
	require.True(t, spans[0].Parent.IsRemote())

	require.Equal(t, 1, h.Reservations())
}

func TestHandle_InvalidJSON_ReturnsErrorNoAck(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	h := NewHandler()

	err := h.Handle(context.Background(), make(nats.Header), []byte("not json"))

	require.Error(t, err)
	require.Equal(t, 0, h.Reservations())
}
