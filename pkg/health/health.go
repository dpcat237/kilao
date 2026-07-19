// Package health registers the standard gRPC health service on a server.
//
// Kubernetes native gRPC probes query grpc.health.v1.Health; every kilao gRPC
// service registers it via Register so liveness/readiness/startup probes pass.
package health

import (
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// Register installs the standard gRPC health service on srv and marks the
// overall server (the "" service) SERVING. It returns the health server so
// callers may flip per-service status later if needed.
func Register(srv *grpc.Server) *health.Server {
	hs := health.NewServer()
	healthpb.RegisterHealthServer(srv, hs)
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	return hs
}
