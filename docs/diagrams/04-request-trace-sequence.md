# Request / trace sequence

The traced order flow, one distributed trace end to end. `POST /orders` is **async**: order-svc
persists the order `PENDING` and its outbox row in one Postgres transaction, returns **202**, and
a relay publishes the saga start to JetStream. The saga orchestrates reserve → charge → confirm;
the client polls `GET /orders/{id}` for the terminal state. W3C `traceparent` propagates over gRPC
(otelgrpc stats handlers) and manually over NATS headers, so the whole saga is one Jaeger trace.

```mermaid
sequenceDiagram
  actor C as Client
  participant G as api-gateway
  participant O as order-svc
  participant J as NATS JetStream
  participant I as inventory-svc
  participant P as payment-svc
  participant N as notification-svc

  C->>G: POST /orders (REST)
  G->>O: CreateOrder (gRPC)
  O->>O: persist order PENDING + outbox row (one tx)
  O-->>G: 202 Accepted
  G-->>C: 202 + order id
  O->>J: relay publishes saga.inventory.reserve
  J->>I: reserve stock
  I-->>O: reserved
  O->>J: saga.payment.charge
  J->>P: charge
  P-->>O: charged
  O->>O: status CONFIRMED
  O->>N: order.created (core NATS)
  C->>G: GET /orders/{id}
  G->>O: GetOrder (gRPC)
  O-->>C: CONFIRMED
  Note over O,I: on payment failure: saga.inventory.release → CANCELLED
```
