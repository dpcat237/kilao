# Tier-2 patterns: saga orchestration, transactional outbox, rate limiting

This runbook drives the three Tier-2 **application-resilience** patterns:

- **Saga orchestration** — `POST /orders` returns `202 Accepted`; the order-svc
  coordinator drives inventory + payment asynchronously over JetStream and the
  order settles to `CONFIRMED` (happy path) or `CANCELLED` (compensation).
- **Transactional outbox** — order-svc commits the order row and its saga-start
  command in **one transaction**; a relay publishes the outbox rows. A fault
  toggle proves crash-safety: no event is lost across a relay outage.
- **Rate limiting** — a single global token bucket at the api-gateway throttles
  inbound requests to `429 Too Many Requests` when the bucket empties; liveness
  and readiness probes are exempt.

Bring the stack up first: `make up && make platform && make deploy`.

Each demo has a `make` target that wraps `scripts/tier2-demo.sh <mode>`.

---

## 1. Saga orchestration — happy path + compensation

`make saga-demo`  (→ `scripts/tier2-demo.sh saga`)

order-svc is the **saga coordinator**. `POST /orders` persists the order `PENDING`
and enqueues the saga-start command via the transactional outbox in one atomic
commit, then returns `202 Accepted` with the order id. The saga runs
asynchronously: order-svc issues an inventory-reserve command, inventory-svc
reserves and replies, order-svc issues a payment-charge command, payment-svc
charges and replies, and the order advances
`PENDING → RESERVED → CHARGED → CONFIRMED`. The whole flow is **one distributed
trace** (gateway → order-svc → inventory-svc / payment-svc).

Steps:

1. `POST /orders` → `202 Accepted` + `{"order_id": "...", "status": "PENDING"}`.
2. Poll `GET /orders/{id}` until the status settles to `CONFIRMED`.
3. **Compensation:** enable the payment fault so the charge fails —
   `kubectl -n kilao set env deploy/payment-svc APP_FAULT_ENABLED=true APP_FAULT_MODE=fail`.
   POST another order: the failed charge drives the saga down its compensation
   path (release the inventory reservation) and the order settles to `CANCELLED`.
4. **Trace (Jaeger):** `kubectl -n observability port-forward svc/jaeger-query
   16686:16686`, then http://localhost:16686, service `api-gateway` — one trace
   spans the create call and the async saga steps.
5. Disable the fault: `kubectl -n kilao set env deploy/payment-svc APP_FAULT_ENABLED=false`.

Fault env (payment-svc), **off by default**: `APP_FAULT_ENABLED` /
`APP_FAULT_MODE` (`fail`).

---

## 2. Transactional outbox — crash-safety

`make outbox-demo`  (→ `scripts/tier2-demo.sh outbox`)

order-svc writes each saga command into an **outbox table in the same
transaction** as the order state change, and a background relay polls the outbox
(`APP_OUTBOX_POLL_INTERVAL`, default `1s`) and publishes unsent rows to
JetStream. Because the write and the intent-to-publish commit atomically, a
crash can never leave an order persisted with its event lost — the relay simply
resumes and republishes on restart.

The `APP_OUTBOX_FAULT_ENABLED` toggle (**off by default**) suppresses publishing
to simulate a relay outage.

Steps:

1. Enable the fault: `kubectl -n kilao set env deploy/order-svc
   APP_OUTBOX_FAULT_ENABLED=true`. The relay stops publishing.
2. `POST /orders` a few times. Each order persists `PENDING`, its saga-start
   command queues in the outbox, but the saga does **not** advance (nothing is
   published).
3. **Recover:** restart with the fault off — `kubectl -n kilao set env
   deploy/order-svc APP_OUTBOX_FAULT_ENABLED=false`. The relay republishes the
   backlog and the queued sagas advance. No event was lost across the outage.
4. Watch it drain: `kubectl -n kilao logs deploy/order-svc -f`.

---

## 3. Rate limiting — token bucket at the gateway

`make ratelimit-demo`  (→ `scripts/tier2-demo.sh ratelimit`)

api-gateway wraps its router in a single global token-bucket limiter
(`golang.org/x/time/rate`): `APP_RATE_LIMIT_RPS` is the sustained refill rate and
`APP_RATE_LIMIT_BURST` the bucket depth. When the bucket is empty the gateway
rejects the request with a clean **`429 Too Many Requests`** (safe body, no
internals). The limiter sits **inside** the otelhttp handler, so every request —
including a rejected 429 — is still traced. Chart defaults: RPS `50`, Burst `100`.

The liveness/readiness probe paths (`/healthz`, `/readyz`) are **exempt in code**
so a request flood can never throttle Kubernetes probes and evict the pod.

Steps:

1. Flood `POST /orders` faster than the bucket refills (the demo fires 60 rapid
   requests). Once the burst allowance is spent, subsequent requests return
   `429` until the bucket refills at the configured RPS.
2. Confirm probes are never throttled: `GET /healthz` returns `200` even during
   the flood.
3. Tune the bucket: `kubectl -n kilao set env deploy/api-gateway
   APP_RATE_LIMIT_RPS=<n> APP_RATE_LIMIT_BURST=<n>`.

> Env var names agree across code, chart, and this doc:
> `APP_RATE_LIMIT_RPS` / `APP_RATE_LIMIT_BURST` (envconfig `split_words` splits
> `RateLimit` → `RATE_LIMIT`).
