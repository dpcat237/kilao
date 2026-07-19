# Microservice topology + communication

The 5-service order flow mixes synchronous gRPC with asynchronous NATS, and hands off to the
serverless event path. Edge labels name the transport: **REST** at the edge, **gRPC** for
request/response, **NATS JetStream** (durable, at-least-once) for the saga, and **NATS core**
(fire-and-forget, at-most-once) for notifications. payment-svc keeps a gRPC `Charge` RPC that
is off the saga path (not shown).

```mermaid
flowchart LR
  client["Client"]
  gw["api-gateway"]
  order["order-svc (saga coordinator)"]
  pay["payment-svc"]
  inv["inventory-svc"]
  notif["notification-svc"]
  nats["NATS / JetStream"]
  bridge["order-bridge"]
  receipt["order-receipt (Knative)"]

  client -- "REST POST /orders" --> gw
  gw -- "gRPC CreateOrder" --> order
  order -- "outbox → JetStream" --> nats
  nats -- "saga.inventory.* (JetStream)" --> inv
  nats -- "saga.payment.charge (JetStream)" --> pay
  inv -- "reply (JetStream)" --> order
  pay -- "reply (JetStream)" --> order
  order -- "order.created (core NATS)" --> notif
  order -- "order.created (core NATS)" --> bridge
  bridge -- "CloudEvent → Broker" --> receipt
```
