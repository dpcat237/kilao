// Package grpcserver bootstraps the payment-svc gRPC server with otel tracing.
package grpcserver

import (
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"

	"github.com/dpcat237/kilao/pkg/health"
)

// New builds a gRPC server instrumented with the otelgrpc server stats handler
// and registers the standard gRPC health service (status SERVING).
func New() *grpc.Server {
	srv := grpc.NewServer(grpc.StatsHandler(otelgrpc.NewServerHandler()))
	health.Register(srv)
	return srv
}
