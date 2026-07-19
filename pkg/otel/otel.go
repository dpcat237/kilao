// Package otel bootstraps the OpenTelemetry tracer provider for kilao services.
//
// It wires an OTLP/gRPC exporter to the cluster Collector, sets the global
// W3C tracecontext propagator, and installs a per-service resource so spans are
// attributed to the right service.name. Shared across services to avoid drift.
package otel

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// ShutdownFunc flushes and releases tracing resources; call it on shutdown.
type ShutdownFunc func(context.Context) error

// Setup configures the global tracer provider and W3C propagator.
//
// endpoint is an OTLP/gRPC target (host:port) reached without TLS. serviceName
// populates the service.name resource attribute. The returned ShutdownFunc must
// be called before process exit to flush pending spans.
func Setup(ctx context.Context, serviceName, endpoint string) (ShutdownFunc, error) {
	if serviceName == "" {
		return nil, errors.New("otel: service name is required")
	}
	if endpoint == "" {
		return nil, errors.New("otel: OTLP endpoint is required")
	}

	exporter, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(endpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, fmt.Errorf("creating OTLP trace exporter: %w", err)
	}

	res, err := resource.New(ctx,
		resource.WithAttributes(semconv.ServiceName(serviceName)),
	)
	if err != nil {
		return nil, fmt.Errorf("building resource: %w", err)
	}

	provider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter, sdktrace.WithBatchTimeout(time.Second)),
		sdktrace.WithResource(res),
	)

	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return provider.Shutdown, nil
}
