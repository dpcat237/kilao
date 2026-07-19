# Serverless: Knative Serving + Eventing (task 14)

Two Go functions under `functions/`, on **Knative**:

1. **`echo`** — a REST-triggered Knative **Serving** Service that **scales to zero**
   when idle and cold-starts on the first request (R2). Its span joins the
   caller's trace via `otelhttp` (R5).
2. **`order-receipt`** — an event-triggered Knative **Eventing** sink: a ksvc
   subscribed by a **Trigger** to a **Broker**, processing `order.created`
   CloudEvents (R3/R4). Its span continues the trace carried in the CloudEvent
   (R5).

The event gets from the existing app into Eventing via **`order-bridge`** — an
always-on adapter that subscribes to `order.created` on NATS (unchanged
order-svc), extracts the W3C `traceparent` from the NATS header, wraps the
payload in a CloudEvent carrying that trace context, and POSTs it to the Broker
ingress.

The teaching payoff is the **cost lesson** (R6): the idle `echo` ksvc holds **0
pods** while an equivalent always-on Deployment (`echo-alwayson`) pays for a
replica 24/7. Knative's resource weight (~3 CPU/3 GB) and cold-start latency are
documented trade-offs (R7).

Everything runs on kind. Knative is installed via the **Knative Operator** as
Helmfile releases; **Kourier** is the networking layer. Routes use the
**`127.0.0.1.sslip.io`** magic-DNS domain (set in the KnativeServing CR) so
ksvcs are externally reachable — e.g. `http://echo.kilao.127.0.0.1.sslip.io` —
via a port-forward of the `kourier` gateway. (Without a real domain Knative
defaults to `svc.cluster.local`, which makes routes cluster-local, reachable only
through `kourier-internal`.)

## Prerequisites

```bash
make up                       # kind cluster
cd deploy && helmfile deps    # one-time: fetch the knative-operator repo (updates helmfile.lock)
make platform                 # installs the Knative Operator + KnativeServing(Kourier)/KnativeEventing CRs + all add-ons
make deploy                   # builds/loads the 5 services AND the 3 functions (dev.local/*), applies workloads
```

Confirm the platform is up:

```bash
kubectl -n knative-operator get pods                      # operator Running
kubectl -n knative-serving get pods                       # controller, activator, autoscaler, kourier Running
kubectl -n knative-eventing get pods                      # eventing controller, broker/mt-*, imc-* Running
kubectl -n kilao get ksvc                                 # echo, order-receipt (READY=True)
kubectl -n kilao get broker,trigger                       # kilao-events Ready; order-receipt trigger Ready
make serverless-status
```

> **kind image note.** Function images are tagged `dev.local/*` and kind-loaded.
> The KnativeServing CR sets `config.deployment.registries-skipping-tag-resolving`
> to include `dev.local`, so Knative does **not** try to resolve those tags to
> digests against a registry (which would fail for side-loaded images).

## R2 — REST scale-to-zero (0 → 1 → 0)

```bash
make serverless-status          # echo ksvc should show 0 pods when idle
make serverless-demo            # curls echo through Kourier; watch the cold start
```

What to expect:

- **Before:** `kubectl -n kilao get pods -l serving.knative.dev/service=echo` → none.
- **First request:** the activator queues the request and the KPA scales `echo`
  **0 → 1**; the response returns after the cold-start delay.
- **After ~60s of no traffic** (the KPA `stable-window`, not the 30s
  scale-to-zero grace period), the Revision idles back to **0**. Re-run
  `make serverless-status` to confirm.

## R3/R4 — event-triggered function

```bash
make serverless-event-demo      # POST /orders via the app flow, then show order-receipt
```

Flow: `POST /orders` → api-gateway → order-svc (publishes `order.created` to
NATS) → **order-bridge** (NATS → CloudEvent → Broker ingress `202`) → **Broker**
→ **Trigger** (`filter.attributes.type: order.created`) → **order-receipt** ksvc
(cold-starts, records the receipt, ACKs).

Verify:

```bash
kubectl -n kilao logs -l app.kubernetes.io/name=order-bridge --tail=20        # "bridged order.created to broker"
kubectl -n kilao logs -l serving.knative.dev/service=order-receipt --tail=20  # "order receipt recorded"
```

## R5 — traces in Jaeger

Open Jaeger (`scripts/observability-portforward.sh`, then the Jaeger UI):

- **REST path:** a request to `echo` shows the `echo` server span joined to the
  caller's trace (W3C `traceparent`, propagated by `otelhttp`).
- **Event path:** one trace spans **order-svc → order-bridge → order-receipt** —
  order-svc's publish span, order-bridge's `bridge order.created` producer span,
  and order-receipt's `receipt order.created` consumer span — because the
  `traceparent` rides the NATS header into the bridge and the CloudEvent
  distributed-tracing extension into the sink.

## R6 — cost contrast

```bash
make serverless-cost
```

- `echo` (scale-to-zero ksvc): **0 pods** when idle → ~0 CPU/memory allocation.
- `echo-alwayson` (plain Deployment, `replicas: 1`, same image): **1 pod** 24/7 →
  pays for a replica even with zero traffic.

Compare the two workloads in **OpenCost** over an idle window (see
`docs/cost.md`), or via `kubectl top pods`. The scale-to-zero workload's
allocation trends to ~0; the always-on twin's does not. This is the serverless
counterpart to the KEDA scale-to-zero lesson (task 13, `docs/optimization-loop.md`).

## R7 — footprint & cold-start (measured trade-offs)

Measured on kind (K8s 1.36), 2026-07-19 (these are the lesson, not a regression):

- **Footprint (idle control plane):** knative-serving ≈ **15m CPU / 168Mi** (7
  pods: activator, autoscaler, autoscaler-hpa, controller, webhook, net-kourier
  controller + gateway); knative-eventing ≈ **17m CPU / 253Mi** (9 pods:
  controller, webhook, imc-*, mt-broker-*, job-sink, request-reply) → **≈ 32m CPU
  / ≈ 421Mi at idle**. Knative documents a **~3 CPU / 3 GB** cluster *headroom*
  minimum (reservations, not observed idle draw); budget for that on a laptop.
  Measure with:
  ```bash
  kubectl top pods -n knative-serving; kubectl top pods -n knative-eventing
  ```
- **Cold-start latency:** ≈ **0.5s** for the first request to an idle `echo`
  Revision (0→1) — image already kind-loaded, so this is pod-start + app-init, not
  a pull. Measure with:
  ```bash
  time curl -s -H "Host: $(kubectl -n kilao get ksvc echo -o jsonpath='{.status.url}' | sed -E 's#^https?://##')" \
    http://127.0.0.1:8080/    # via the port-forward from `make serverless-demo`
  ```

## Durability caveat

The Broker is the default **MTChannelBasedBroker** backed by **InMemoryChannel** —
**non-durable, best-effort**. Events are not persisted: if the channel pod
restarts, or no subscriber is ready, in-flight events are dropped (a dead-letter
sink would catch rejects, none is configured here). This is fine for the learning
goal; a durable Broker (e.g. a JetStream-backed channel) is the production
upgrade path and is out of scope for this task.

## Layout

```
functions/echo/            REST Knative Service (scale-to-zero)
functions/order-receipt/   CloudEvents sink (Trigger subscriber)
functions/order-bridge/    always-on NATS -> Broker CloudEvent adapter
deploy/charts/knative/     KnativeServing (Kourier) + KnativeEventing CRs
deploy/charts/functions/   Broker, Trigger, ksvcs, echo-alwayson twin, order-bridge
```
