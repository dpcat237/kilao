// Package grpcserver bootstraps the order-svc gRPC server and payment client.
package grpcserver

import (
	"fmt"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	grpchealth "google.golang.org/grpc/health"

	"github.com/dpcat237/kilao/pkg/health"
	paymentv1 "github.com/dpcat237/kilao/proto/gen/payment/v1"
)

// New builds a gRPC server instrumented with the otelgrpc server stats handler
// and registers the standard gRPC health service. It returns the server and the
// health server so the composition root can flip serving status from readiness
// checks (the "" service starts SERVING via health.Register).
func New() (*grpc.Server, *grpchealth.Server) {
	srv := grpc.NewServer(grpc.StatsHandler(otelgrpc.NewServerHandler()))
	hs := health.Register(srv)
	return srv, hs
}

// DialPayment opens a gRPC client to the payment service, instrumented with the
// otelgrpc client stats handler so trace context propagates on every call.
func DialPayment(addr string) (paymentv1.PaymentServiceClient, func() error, error) {
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("dialing payment service at %s: %w", addr, err)
	}
	return paymentv1.NewPaymentServiceClient(conn), conn.Close, nil
}
