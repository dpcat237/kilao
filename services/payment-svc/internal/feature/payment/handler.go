// Package payment implements the payment-svc gRPC Charge feature.
package payment

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	paymentv1 "github.com/dpcat237/kilao/proto/gen/payment/v1"
)

// Handler implements the PaymentService gRPC server.
type Handler struct {
	paymentv1.UnimplementedPaymentServiceServer
}

// NewHandler constructs a payment Handler.
func NewHandler() *Handler {
	return &Handler{}
}

// Register wires the payment Handler onto a gRPC server.
func (h *Handler) Register(srv *grpc.Server) {
	paymentv1.RegisterPaymentServiceServer(srv, h)
}

// Charge authorizes and captures a payment for an order. The demo captures every
// non-empty, positively-priced request; real payment logic is out of scope.
func (h *Handler) Charge(ctx context.Context, req *paymentv1.ChargeRequest) (*paymentv1.ChargeResponse, error) {
	if req.GetOrderId() == "" {
		return nil, status.Error(codes.InvalidArgument, "order_id is required")
	}
	if req.GetAmountCents() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "amount_cents must be positive")
	}

	paymentID := newID("pay")
	slog.LogAttrs(ctx, slog.LevelInfo, "charged order",
		slog.String("order_id", req.GetOrderId()),
		slog.String("payment_id", paymentID),
		slog.Int64("amount_cents", req.GetAmountCents()),
	)

	return &paymentv1.ChargeResponse{
		PaymentId: paymentID,
		Status:    "CAPTURED",
	}, nil
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}
