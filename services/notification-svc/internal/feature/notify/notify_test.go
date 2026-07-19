package notify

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

func TestHandle_ExtractsParentAndLogs(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSyncer(exporter),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	traceID, err := trace.TraceIDFromHex("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	require.NoError(t, err)
	parentSpanID, err := trace.SpanIDFromHex("bbbbbbbbbbbbbbbb")
	require.NoError(t, err)
	header := headerWithParent(traceID, parentSpanID)

	body, err := json.Marshal(events.OrderCreated{OrderID: "ord_1", CustomerID: "cust_7", AmountCents: 999})
	require.NoError(t, err)

	require.NoError(t, NewHandler().Handle(context.Background(), header, body))

	spans := exporter.GetSpans()
	require.Len(t, spans, 1)
	require.Equal(t, traceID, spans[0].SpanContext.TraceID())
	require.Equal(t, parentSpanID, spans[0].Parent.SpanID())
	require.True(t, spans[0].Parent.IsRemote())
}

func TestHandle_InvalidJSON_ReturnsError(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})

	err := NewHandler().Handle(context.Background(), make(nats.Header), []byte("not json"))

	require.Error(t, err)
}
