# Runbook 03 — See traceability + run the test-case flow in Jaeger

Run the order flow and read the resulting single distributed trace in Jaeger. The trace spans
`api-gateway → order-svc → inventory-svc / payment-svc → notification-svc`, carrying one W3C
`traceparent` over gRPC (otelgrpc stats handlers) and manually over NATS headers. See the
[request/trace sequence diagram](../diagrams/04-request-trace-sequence.md) for the flow.

Assumes a running, deployed stack (`make up && make platform && make deploy`).

1. **Port-forward the observability UIs** (Jaeger, Grafana, Prometheus):
   ```bash
   bash scripts/observability-portforward.sh
   ```
   Leave it running; it prints `Jaeger → http://localhost:16686`.
2. **Wake inventory-svc if needed.** inventory-svc is a KEDA scale-to-zero JetStream consumer;
   for a deterministic saga scale it to ≥1 first:
   ```bash
   kubectl -n kilao scale deploy/inventory-svc --replicas=1
   kubectl -n kilao rollout status deploy/inventory-svc
   ```
3. **Run the test-case flow.** Drive the saga end to end (POST `/orders`, poll `GET /orders/{id}`
   to a terminal state):
   ```bash
   make saga-demo
   ```
   The happy path reaches `CONFIRMED`; the payment-fault path compensates to `CANCELLED`.
4. **Open Jaeger** at <http://localhost:16686>.
5. **Find the trace.** In the **Service** dropdown pick `api-gateway`, Operation `POST /orders`,
   then **Find Traces**. Open the most recent trace.
6. **Read the waterfall.** Confirm the spans span all services in one trace:
   `api-gateway` (REST) → `order-svc` (`CreateOrder` gRPC + outbox publish) →
   `inventory-svc` (reserve) → `payment-svc` (charge) → back to `order-svc` (confirm) →
   `notification-svc` (`order.created`, core NATS). The NATS hops carry the trace via injected
   headers, so JetStream steps stay on the same trace ID.
7. **Cross-check logs (optional).** In Grafana (<http://localhost:3000>, admin/admin) open
   **Explore → Loki** and filter by the trace ID from Jaeger to correlate logs to spans.

**Done when:** Jaeger shows a single trace whose waterfall includes `api-gateway`, `order-svc`,
`inventory-svc`, `payment-svc`, and `notification-svc`, and the order reaches a terminal state
(`CONFIRMED` or `CANCELLED`).
