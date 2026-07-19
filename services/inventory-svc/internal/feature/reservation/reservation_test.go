package reservation

import (
	"context"
	"encoding/json"
	"sync"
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

// published captures one Publish call for assertions.
type published struct {
	subject string
	header  nats.Header
	data    []byte
}

// fakePublisher is a hand-written Publisher fake recording every Publish.
type fakePublisher struct {
	mu   sync.Mutex
	msgs []published
}

func (f *fakePublisher) Publish(_ context.Context, subject string, header nats.Header, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, published{subject: subject, header: header, data: data})
	return nil
}

func (f *fakePublisher) calls() []published {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]published(nil), f.msgs...)
}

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

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func TestHandleReserve_RecordsAndPublishesReserved(t *testing.T) {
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

	pub := &fakePublisher{}
	h := NewHandler(pub)
	body := mustJSON(t, events.ReserveInventory{OrderID: "ord_1", SKU: "sku_9", Quantity: 3})

	require.NoError(t, h.Handle(context.Background(), events.SubjectReserveInventory, header, body))

	require.Equal(t, 1, h.Reservations())

	calls := pub.calls()
	require.Len(t, calls, 1)
	require.Equal(t, events.SubjectInventoryReserved, calls[0].subject)
	var reply events.InventoryReserved
	require.NoError(t, json.Unmarshal(calls[0].data, &reply))
	require.Equal(t, "ord_1", reply.OrderID)

	// The consume span must join the injected trace, parented to the coordinator.
	spans := exporter.GetSpans()
	var consume *tracetest.SpanStub
	for i := range spans {
		if spans[i].Name == "consume "+events.SubjectReserveInventory {
			consume = &spans[i]
		}
	}
	require.NotNil(t, consume)
	require.Equal(t, traceID, consume.SpanContext.TraceID())
	require.Equal(t, parentSpanID, consume.Parent.SpanID())
	require.True(t, consume.Parent.IsRemote())

	// The reply header carries a traceparent on the same trace.
	replyCtx := otel.GetTextMapPropagator().Extract(context.Background(), natsx.HeaderCarrier(calls[0].header))
	require.Equal(t, traceID, trace.SpanContextFromContext(replyCtx).TraceID())
}

func TestHandleReserve_Duplicate_SingleLedgerEffect(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	pub := &fakePublisher{}
	h := NewHandler(pub)
	body := mustJSON(t, events.ReserveInventory{OrderID: "ord_1", SKU: "sku_9", Quantity: 3})

	require.NoError(t, h.Handle(context.Background(), events.SubjectReserveInventory, make(nats.Header), body))
	require.NoError(t, h.Handle(context.Background(), events.SubjectReserveInventory, make(nats.Header), body))

	require.Equal(t, 1, h.Reservations())
	require.Len(t, pub.calls(), 2) // reserved reply is re-published on redelivery (idempotent downstream)
}

func TestHandleRelease_RemovesReservation(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	pub := &fakePublisher{}
	h := NewHandler(pub)
	reserveBody := mustJSON(t, events.ReserveInventory{OrderID: "ord_1", SKU: "sku_9", Quantity: 1})
	releaseBody := mustJSON(t, events.ReleaseInventory{OrderID: "ord_1"})

	require.NoError(t, h.Handle(context.Background(), events.SubjectReserveInventory, make(nats.Header), reserveBody))
	require.Equal(t, 1, h.Reservations())

	require.NoError(t, h.Handle(context.Background(), events.SubjectReleaseInventory, make(nats.Header), releaseBody))
	require.Equal(t, 0, h.Reservations())
}

func TestHandleRelease_Absent_IsNoOp(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	pub := &fakePublisher{}
	h := NewHandler(pub)
	releaseBody := mustJSON(t, events.ReleaseInventory{OrderID: "ord_missing"})

	require.NoError(t, h.Handle(context.Background(), events.SubjectReleaseInventory, make(nats.Header), releaseBody))
	require.Equal(t, 0, h.Reservations())
}

func TestHandle_InvalidJSON_ReturnsErrorNoAck(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	pub := &fakePublisher{}
	h := NewHandler(pub)

	err := h.Handle(context.Background(), events.SubjectReserveInventory, make(nats.Header), []byte("not json"))

	require.Error(t, err)
	require.Equal(t, 0, h.Reservations())
	require.Empty(t, pub.calls())
}

func TestHandle_UnexpectedSubject_ReturnsError(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	pub := &fakePublisher{}
	h := NewHandler(pub)

	err := h.Handle(context.Background(), "saga.something.else", make(nats.Header), []byte("{}"))

	require.Error(t, err)
}
