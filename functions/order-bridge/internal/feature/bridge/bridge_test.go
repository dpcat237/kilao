package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	cloudevents "github.com/cloudevents/sdk-go/v2"
	"github.com/cloudevents/sdk-go/v2/extensions"
	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/natsx"
)

type fakeEmitter struct {
	got  *cloudevents.Event
	err  error
	sent int
}

func (f *fakeEmitter) Send(_ context.Context, e cloudevents.Event) error {
	f.sent++
	f.got = &e
	return f.err
}

// headerWithParent returns a NATS header carrying a W3C traceparent plus the
// trace ID it encodes, mimicking order-svc's publish.
func headerWithParent(t *testing.T) (nats.Header, string) {
	t.Helper()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	tp := sdktrace.NewTracerProvider()
	otel.SetTracerProvider(tp)

	ctx, span := tp.Tracer("test").Start(context.Background(), "parent")
	span.End()
	hdr := make(nats.Header)
	otel.GetTextMapPropagator().Inject(ctx, natsx.HeaderCarrier(hdr))
	return hdr, span.SpanContext().TraceID().String()
}

func TestHandle_HappyPath_EmitsTracedCloudEvent(t *testing.T) {
	hdr, wantTraceID := headerWithParent(t)
	fe := &fakeEmitter{}
	body, err := json.Marshal(events.OrderCreated{OrderID: "o1", CustomerID: "c1", AmountCents: 4200})
	require.NoError(t, err)

	require.NoError(t, NewHandler(fe).Handle(context.Background(), hdr, body))

	require.Equal(t, 1, fe.sent)
	require.NotNil(t, fe.got)
	require.Equal(t, events.SubjectOrderCreated, fe.got.Type())
	require.Equal(t, eventSource, fe.got.Source())

	var oc events.OrderCreated
	require.NoError(t, fe.got.DataAs(&oc))
	require.Equal(t, "o1", oc.OrderID)

	dt, ok := extensions.GetDistributedTracingExtension(*fe.got)
	require.True(t, ok, "cloudevent must carry the traceparent extension")
	require.Contains(t, dt.TraceParent, wantTraceID, "trace must continue from the NATS parent")
}

func TestHandle_InvalidJSON_ReturnsErrorAndDoesNotSend(t *testing.T) {
	hdr, _ := headerWithParent(t)
	fe := &fakeEmitter{}

	err := NewHandler(fe).Handle(context.Background(), hdr, []byte("{not-json"))

	require.Error(t, err)
	require.Zero(t, fe.sent)
}

func TestHandle_EmitterFails_ReturnsError(t *testing.T) {
	hdr, _ := headerWithParent(t)
	fe := &fakeEmitter{err: errors.New("broker down")}
	body, err := json.Marshal(events.OrderCreated{OrderID: "o2", CustomerID: "c2", AmountCents: 1})
	require.NoError(t, err)

	err = NewHandler(fe).Handle(context.Background(), hdr, body)

	require.Error(t, err)
	require.Equal(t, 1, fe.sent)
}
