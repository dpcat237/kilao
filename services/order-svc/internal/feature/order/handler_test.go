package order

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/dpcat237/kilao/pkg/events"
	orderv1 "github.com/dpcat237/kilao/proto/gen/order/v1"
	paymentv1 "github.com/dpcat237/kilao/proto/gen/payment/v1"
)

// fakePayment is a hand-written fake satisfying the PaymentCharger interface.
type fakePayment struct {
	resp *paymentv1.ChargeResponse
	err  error
	got  *paymentv1.ChargeRequest
}

func (f *fakePayment) Charge(_ context.Context, in *paymentv1.ChargeRequest, _ ...grpc.CallOption) (*paymentv1.ChargeResponse, error) {
	f.got = in
	return f.resp, f.err
}

// fakePublisher captures the last publish so tests can assert the injected
// traceparent header and the marshalled event body.
type fakePublisher struct {
	subject string
	header  nats.Header
	data    []byte
}

func (f *fakePublisher) Publish(_ context.Context, subject string, header nats.Header, data []byte) error {
	f.subject = subject
	f.header = header
	f.data = data
	return nil
}

func newTestClient(t *testing.T, payments PaymentCharger, publisher Publisher) orderv1.OrderServiceClient {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer()
	NewHandler(payments, publisher, newFakeStore(), newFakeCache(), time.Minute, Fault{}).Register(srv)

	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient("passthrough:///bufconn",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	return orderv1.NewOrderServiceClient(conn)
}

// TestCreateOrder_FaultToggle covers the task-15 injected-fault gate: when
// enabled in "error" mode, CreateOrder returns codes.Unavailable BEFORE any side
// effect (the payment charger is never invoked); when disabled it passes through.
func TestCreateOrder_FaultToggle(t *testing.T) {
	tests := []struct {
		name        string
		fault       Fault
		wantCode    codes.Code
		wantCharged bool
	}{
		{
			name:        "enabled error returns unavailable before side effects",
			fault:       Fault{Enabled: true, Mode: "error"},
			wantCode:    codes.Unavailable,
			wantCharged: false,
		},
		{
			name:        "disabled passes through",
			fault:       Fault{},
			wantCode:    codes.OK,
			wantCharged: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePayment{resp: &paymentv1.ChargeResponse{PaymentId: "pay_1", Status: "CAPTURED"}}
			h := NewHandler(fake, &fakePublisher{}, newFakeStore(), newFakeCache(), time.Minute, tt.fault)

			resp, err := h.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{
				CustomerId:  "cust_1",
				AmountCents: 4200,
			})

			require.Equal(t, tt.wantCode, status.Code(err))
			if tt.wantCharged {
				require.NoError(t, err)
				require.Equal(t, "CONFIRMED", resp.GetStatus())
				require.NotNil(t, fake.got, "downstream charge must have run")
			} else {
				require.Nil(t, fake.got, "fault must short-circuit before the charge side effect")
			}
		})
	}
}

func TestCreateOrder_ValidRequest_ChargesAndConfirms(t *testing.T) {
	fake := &fakePayment{resp: &paymentv1.ChargeResponse{PaymentId: "pay_1", Status: "CAPTURED"}}
	client := newTestClient(t, fake, &fakePublisher{})

	resp, err := client.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{
		CustomerId:  "cust_1",
		Sku:         "widget",
		Quantity:    2,
		AmountCents: 4200,
	})

	require.NoError(t, err)
	require.Equal(t, "CONFIRMED", resp.GetStatus())
	require.Equal(t, "pay_1", resp.GetPaymentId())
	require.NotEmpty(t, resp.GetOrderId())
	require.Equal(t, int64(4200), fake.got.GetAmountCents())
	require.Equal(t, resp.GetOrderId(), fake.got.GetOrderId())
}

// TestCreateOrder_PublishesEventWithTraceparent asserts the async half: a
// successful CreateOrder publishes order.created carrying the marshalled event
// and an injected W3C traceparent so the consumers can continue the trace.
func TestCreateOrder_PublishesEventWithTraceparent(t *testing.T) {
	// Install the W3C propagator so Inject writes a traceparent header, and a
	// tracer provider so the publish span produces a valid (non-zero) context.
	otel.SetTextMapPropagator(propagation.TraceContext{})

	// A real tracer provider makes the publish span's context sampled+valid, so
	// Inject writes a non-empty traceparent. (The default no-op provider yields
	// an invalid span context and Inject would write nothing.)
	tp := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.AlwaysSample()))
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	pub := &fakePublisher{}
	fake := &fakePayment{resp: &paymentv1.ChargeResponse{PaymentId: "pay_1", Status: "CAPTURED"}}
	client := newTestClient(t, fake, pub)

	resp, err := client.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{
		CustomerId:  "cust_7",
		AmountCents: 999,
	})

	require.NoError(t, err)
	require.Equal(t, events.SubjectOrderCreated, pub.subject)
	require.NotEmpty(t, pub.header.Get("traceparent"), "publish must inject a W3C traceparent header")

	var evt events.OrderCreated
	require.NoError(t, json.Unmarshal(pub.data, &evt))
	require.Equal(t, resp.GetOrderId(), evt.OrderID)
	require.Equal(t, "cust_7", evt.CustomerID)
	require.Equal(t, int64(999), evt.AmountCents)
}

func TestCreateOrder_InvalidRequest_ReturnsInvalidArgument(t *testing.T) {
	tests := []struct {
		name string
		req  *orderv1.CreateOrderRequest
	}{
		{name: "missing customer id", req: &orderv1.CreateOrderRequest{AmountCents: 100}},
		{name: "non-positive amount", req: &orderv1.CreateOrderRequest{CustomerId: "c", AmountCents: 0}},
	}
	client := newTestClient(t, &fakePayment{resp: &paymentv1.ChargeResponse{}}, &fakePublisher{})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.CreateOrder(context.Background(), tt.req)

			require.Error(t, err)
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}

func TestCreateOrder_PaymentFails_PropagatesStatus(t *testing.T) {
	fake := &fakePayment{err: status.Error(codes.Unavailable, "payment down")}
	client := newTestClient(t, fake, &fakePublisher{})

	_, err := client.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{
		CustomerId:  "cust_1",
		AmountCents: 4200,
	})

	require.Error(t, err)
	require.Equal(t, codes.Unavailable, status.Code(err))
}
