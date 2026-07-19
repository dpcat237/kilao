package payment

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	paymentv1 "github.com/dpcat237/kilao/proto/gen/payment/v1"
)

func newTestClient(t *testing.T) paymentv1.PaymentServiceClient {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer()
	NewHandler().Register(srv)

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

	return paymentv1.NewPaymentServiceClient(conn)
}

func TestCharge_ValidRequest_ReturnsCaptured(t *testing.T) {
	client := newTestClient(t)

	resp, err := client.Charge(context.Background(), &paymentv1.ChargeRequest{
		OrderId:     "ord_1",
		CustomerId:  "cust_1",
		AmountCents: 4200,
	})

	require.NoError(t, err)
	require.Equal(t, "CAPTURED", resp.GetStatus())
	require.NotEmpty(t, resp.GetPaymentId())
}

func TestCharge_InvalidRequest_ReturnsInvalidArgument(t *testing.T) {
	tests := []struct {
		name string
		req  *paymentv1.ChargeRequest
	}{
		{name: "missing order id", req: &paymentv1.ChargeRequest{AmountCents: 100}},
		{name: "non-positive amount", req: &paymentv1.ChargeRequest{OrderId: "ord_1", AmountCents: 0}},
	}
	client := newTestClient(t)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.Charge(context.Background(), tt.req)

			require.Error(t, err)
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}
