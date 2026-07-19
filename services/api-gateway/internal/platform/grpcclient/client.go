// Package grpcclient bootstraps the api-gateway's downstream gRPC clients.
package grpcclient

import (
	"fmt"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	orderv1 "github.com/dpcat237/kilao/proto/gen/order/v1"
)

// DialOrder opens a gRPC client to the order service, instrumented with the
// otelgrpc client stats handler so trace context propagates on every call.
func DialOrder(addr string) (orderv1.OrderServiceClient, func() error, error) {
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("dialing order service at %s: %w", addr, err)
	}
	return orderv1.NewOrderServiceClient(conn), conn.Close, nil
}
