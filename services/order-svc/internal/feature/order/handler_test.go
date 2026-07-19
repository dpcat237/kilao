package order

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/dpcat237/kilao/pkg/events"
	orderv1 "github.com/dpcat237/kilao/proto/gen/order/v1"
)

func newTestClient(t *testing.T, store Store) orderv1.OrderServiceClient {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer()
	NewHandler(store, newFakeCache(), time.Minute, Fault{}).Register(srv)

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
// effect (nothing is persisted); when disabled it persists PENDING.
func TestCreateOrder_FaultToggle(t *testing.T) {
	tests := []struct {
		name          string
		fault         Fault
		wantCode      codes.Code
		wantPersisted bool
	}{
		{
			name:          "enabled error returns unavailable before side effects",
			fault:         Fault{Enabled: true, Mode: "error"},
			wantCode:      codes.Unavailable,
			wantPersisted: false,
		},
		{
			name:          "disabled persists pending",
			fault:         Fault{},
			wantCode:      codes.OK,
			wantPersisted: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			h := NewHandler(store, newFakeCache(), time.Minute, tt.fault)

			resp, err := h.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{
				CustomerId:  "cust_1",
				AmountCents: 4200,
			})

			require.Equal(t, tt.wantCode, status.Code(err))
			if tt.wantPersisted {
				require.NoError(t, err)
				require.Equal(t, events.StatusPending, resp.GetStatus())
				require.Len(t, store.inserted, 1, "one order must be persisted")
			} else {
				require.Empty(t, store.inserted, "fault must short-circuit before persistence")
			}
		})
	}
}

// TestCreateOrder_PersistsPendingAndEnqueuesReserve is the core async assertion:
// a valid CreateOrder persists a PENDING order and enqueues EXACTLY ONE outbox row
// carrying a saga.inventory.reserve command — and no synchronous charge occurs.
func TestCreateOrder_PersistsPendingAndEnqueuesReserve(t *testing.T) {
	store := newFakeStore()
	client := newTestClient(t, store)

	resp, err := client.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{
		CustomerId:  "cust_1",
		Sku:         "widget",
		Quantity:    2,
		AmountCents: 4200,
	})

	require.NoError(t, err)
	require.Equal(t, events.StatusPending, resp.GetStatus())
	require.Empty(t, resp.GetPaymentId(), "no payment id on the pending create path")
	require.NotEmpty(t, resp.GetOrderId())

	require.Len(t, store.inserted, 1, "exactly one order persisted")
	o := store.inserted[0].order
	require.Equal(t, events.StatusPending, o.Status)
	require.Equal(t, resp.GetOrderId(), o.ID)
	require.Empty(t, o.PaymentID)

	ob := store.inserted[0].outbox
	require.Equal(t, events.SubjectReserveInventory, ob.Subject, "exactly one reserve command enqueued")
	require.NotEmpty(t, ob.ID)

	var cmd events.ReserveInventory
	require.NoError(t, json.Unmarshal(ob.Payload, &cmd))
	require.Equal(t, resp.GetOrderId(), cmd.OrderID)
	require.Equal(t, "widget", cmd.SKU)
	require.Equal(t, int32(2), cmd.Quantity)

	// The stored headers round-trip through the same format the outbox relay decodes.
	var hdr map[string][]string
	require.NoError(t, json.Unmarshal(ob.Headers, &hdr))
	require.NotNil(t, hdr)
}

func TestCreateOrder_InvalidRequest_ReturnsInvalidArgument(t *testing.T) {
	tests := []struct {
		name string
		req  *orderv1.CreateOrderRequest
	}{
		{name: "missing customer id", req: &orderv1.CreateOrderRequest{AmountCents: 100}},
		{name: "non-positive amount", req: &orderv1.CreateOrderRequest{CustomerId: "c", AmountCents: 0}},
	}
	client := newTestClient(t, newFakeStore())

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.CreateOrder(context.Background(), tt.req)

			require.Error(t, err)
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}

// fakePublisher captures the last publish so saga tests can assert the subject,
// injected traceparent header, and marshalled payload.
type fakePublisher struct {
	subject string
	header  nats.Header
	data    []byte
	calls   int
}

func (f *fakePublisher) Publish(_ context.Context, subject string, header nats.Header, data []byte) error {
	f.calls++
	f.subject = subject
	f.header = header
	f.data = data
	return nil
}
