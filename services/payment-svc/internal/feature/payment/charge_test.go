package payment

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"

	"github.com/dpcat237/kilao/pkg/events"
)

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

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func chargeCmd(t *testing.T, orderID string) []byte {
	return mustJSON(t, events.ChargePayment{OrderID: orderID, CustomerID: "cust_1", AmountCents: 4200})
}

func TestChargeHandle_PublishesCharged(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	pub := &fakePublisher{}
	h := NewChargeHandler(pub, Fault{})

	require.NoError(t, h.Handle(context.Background(), events.SubjectChargePayment, make(nats.Header), chargeCmd(t, "ord_1")))

	require.Equal(t, 1, h.Charged())
	calls := pub.calls()
	require.Len(t, calls, 1)
	require.Equal(t, events.SubjectPaymentCharged, calls[0].subject)

	var reply events.PaymentCharged
	require.NoError(t, json.Unmarshal(calls[0].data, &reply))
	require.Equal(t, "ord_1", reply.OrderID)
	require.NotEmpty(t, reply.PaymentID)
}

func TestChargeHandle_Duplicate_SamePaymentIDSingleEffect(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	pub := &fakePublisher{}
	h := NewChargeHandler(pub, Fault{})

	require.NoError(t, h.Handle(context.Background(), events.SubjectChargePayment, make(nats.Header), chargeCmd(t, "ord_1")))
	require.NoError(t, h.Handle(context.Background(), events.SubjectChargePayment, make(nats.Header), chargeCmd(t, "ord_1")))

	require.Equal(t, 1, h.Charged()) // single ledger effect

	calls := pub.calls()
	require.Len(t, calls, 2)
	var first, second events.PaymentCharged
	require.NoError(t, json.Unmarshal(calls[0].data, &first))
	require.NoError(t, json.Unmarshal(calls[1].data, &second))
	require.Equal(t, first.PaymentID, second.PaymentID) // same payment id on redelivery
}

func TestChargeHandle_FaultEnabled_PublishesFailedNoCharge(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	pub := &fakePublisher{}
	h := NewChargeHandler(pub, Fault{Enabled: true, Mode: "fail"})

	require.NoError(t, h.Handle(context.Background(), events.SubjectChargePayment, make(nats.Header), chargeCmd(t, "ord_1")))

	require.Equal(t, 0, h.Charged()) // no charge recorded
	calls := pub.calls()
	require.Len(t, calls, 1)
	require.Equal(t, events.SubjectPaymentFailed, calls[0].subject)

	var reply events.PaymentFailed
	require.NoError(t, json.Unmarshal(calls[0].data, &reply))
	require.Equal(t, "ord_1", reply.OrderID)
	require.NotEmpty(t, reply.Reason)
}

func TestChargeHandle_InvalidJSON_ReturnsErrorNoCharge(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	pub := &fakePublisher{}
	h := NewChargeHandler(pub, Fault{})

	err := h.Handle(context.Background(), events.SubjectChargePayment, make(nats.Header), []byte("not json"))

	require.Error(t, err)
	require.Equal(t, 0, h.Charged())
	require.Empty(t, pub.calls())
}

func TestChargeHandle_UnexpectedSubject_ReturnsError(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	pub := &fakePublisher{}
	h := NewChargeHandler(pub, Fault{})

	err := h.Handle(context.Background(), "saga.other", make(nats.Header), []byte("{}"))

	require.Error(t, err)
}
