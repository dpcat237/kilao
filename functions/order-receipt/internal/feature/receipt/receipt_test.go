package receipt

import (
	"context"
	"testing"

	ceotel "github.com/cloudevents/sdk-go/observability/opentelemetry/v2/client"
	cloudevents "github.com/cloudevents/sdk-go/v2"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	oteltrace "go.opentelemetry.io/otel/trace"

	"github.com/dpcat237/kilao/pkg/events"
)

func newRecorder(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	return sr
}

func TestHandle_ValidEvent_AcksAndContinuesTrace(t *testing.T) {
	sr := newRecorder(t)

	// A parent span whose trace context we inject into the incoming CloudEvent,
	// mimicking order-bridge's injection.
	pctx, pspan := otel.Tracer("test").Start(context.Background(), "parent")
	pspan.End()
	wantTraceID := pspan.SpanContext().TraceID()

	ev := cloudevents.NewEvent()
	ev.SetID("evt-1")
	ev.SetSource("test")
	ev.SetType(events.SubjectOrderCreated)
	require.NoError(t, ev.SetData(cloudevents.ApplicationJSON, events.OrderCreated{OrderID: "o9", CustomerID: "c9", AmountCents: 999}))
	ceotel.InjectDistributedTracingExtension(pctx, ev)

	res := NewHandler().Handle(context.Background(), ev)

	require.True(t, cloudevents.IsACK(res))

	var found bool
	for _, s := range sr.Ended() {
		if s.SpanKind() == oteltrace.SpanKindConsumer && s.SpanContext().TraceID() == wantTraceID {
			found = true
		}
	}
	require.True(t, found, "consumer span must continue the CloudEvent's trace")
}

func TestHandle_MalformedData_Nacks(t *testing.T) {
	_ = newRecorder(t)

	ev := cloudevents.NewEvent()
	ev.SetID("evt-2")
	ev.SetSource("test")
	ev.SetType(events.SubjectOrderCreated)
	// A JSON array cannot decode into the OrderCreated struct.
	require.NoError(t, ev.SetData(cloudevents.ApplicationJSON, []byte(`["not","an","object"]`)))

	res := NewHandler().Handle(context.Background(), ev)

	require.False(t, cloudevents.IsACK(res))
}
