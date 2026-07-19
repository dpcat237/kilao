# ADR 0006: OpenTelemetry Collector as the telemetry hub

## Status

Accepted (2026-07-19). Implemented in task 5.

## Context

The stack is observable-by-default: every service emits traces, metrics, and logs. Wiring each
service directly to each backend (Jaeger, Prometheus, Loki) couples services to backend choices and
makes swapping a backend a code change across every service. (Source: `tasks/2/research.md §B`;
`architecture.md` §Key Abstractions.)

## Decision

Instrument services with the **OpenTelemetry Go SDK** exporting **OTLP**, and route all telemetry
through a central, vendor-neutral **OpenTelemetry Collector** (receive → process → export). The
Collector fans traces to Jaeger, metrics to Prometheus, and logs to Loki. It is the single seam
where backends are swapped without touching a service (`APP_OTEL_ENDPOINT`).

## Consequences

- Backends can be added/replaced by editing one Collector config, not every service — the seam
  earns its keep.
- One consistent instrumentation approach (OTLP) across all services; trace context propagates
  uniformly (gRPC via otelgrpc, NATS via headers).
- The Collector is one more component to run and a single point to configure correctly; its OTLP
  endpoint is a required piece of platform config for every service.
