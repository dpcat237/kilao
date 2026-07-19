# ADR 0005: NATS core vs JetStream for messaging

## Status

Accepted (2026-07-19). Implemented in tasks 7 and 16.

## Context

The order flow needs asynchronous messaging, and the stack wants to teach the difference between
delivery guarantees in one traced flow rather than picking a single broker semantic.
NATS offers both **core** (fire-and-forget, at-most-once, no persistence/replay/ack) and
**JetStream** (persistence, at-least-once, durable consumers, replay). (Source:
`tasks/2/research.md §C`.)

## Decision

Use **NATS** as the single broker, exercising **both** modes deliberately:
- **JetStream** (durable, at-least-once) for the order saga — inventory-svc and payment-svc are
  durable consumers, and order-svc's transactional-outbox relay publishes at-least-once.
- **core NATS** (at-most-once, fire-and-forget) for `order.created` → notification-svc.

## Consequences

- One system teaches both delivery models and when each is appropriate (durable saga steps vs
  best-effort notification).
- JetStream requires idempotent consumers (kept idempotent by `order_id`) and stream/consumer
  management; core NATS drops messages if no subscriber is up — an intentional, observable contrast.
- Adds one broker to operate; both models share the same client library and header-based trace
  propagation, keeping the whole flow on one Jaeger trace.
