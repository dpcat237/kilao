# Scale-to-zero + the end-to-end optimization loop (task 13)

The **Phase-3 capstone**: it ties the whole optimization toolchain together. Two
demos, one runbook:

1. **KEDA scale-to-zero** — the `inventory-svc` NATS JetStream consumer idles to
   **0 pods** when its queue is empty and wakes to **≥1** on a published message.
2. **The optimization loop** — **rightsize → in-place resize → Descheduler re-pack →
   OpenCost cost drop**, driven over a disposable `opt-demo` workload.

Everything runs on kind against synthetic prices — no cloud resources.

## Prerequisites

```bash
make up                       # kind cluster
cd deploy && helmfile deps    # one-time: fetch the new kedacore repo (updates helmfile.lock)
make platform                 # installs KEDA + the inventory-scaledobject + all add-ons
make deploy                   # builds/loads the 5 services (needed for the app-flow publish)
```

Confirm the pieces are up:

```bash
kubectl -n keda get deploy                          # keda-operator / -metrics-apiserver / -admission-webhooks
kubectl -n kilao get scaledobject inventory-svc     # READY=True, ACTIVE toggles with the queue
```

## Demo A — KEDA scale-to-zero

```bash
# 1. With an idle/drained JetStream queue, inventory-svc idles to 0 (after ~cooldown 30s):
kubectl -n kilao get deploy inventory-svc            # expect 0/0

# 2. Publish order.created via the REAL app flow and watch it wake back up:
make keda-scale-demo                                 # port-forwards api-gateway, POSTs /orders, polls replicas

# 3. It scales to >=1, drains the backlog, and acks — verify the trace in Jaeger.
#    After the queue drains and cooldown elapses, it idles back to 0.
```

`make keda-scale-demo` = `scripts/optimization-loop.sh scale-to-zero`: it
`kubectl -n kilao port-forward svc/api-gateway 18080:8080`, POSTs
`{"customer_id":...,"amount_cents":1999,...}` to `/orders`, then polls
`inventory-svc` replicas rising from 0. (Fallback if you prefer not to run the
full flow: `nats pub order.created ...` from a transient `nats-box` pod.)

**How it works:** the ScaledObject (`deploy/charts/inventory-scaledobject`) has a
`nats-jetstream` trigger polling `nats.kilao.svc:8222` (`/jsz`) for the
`inventory-svc` consumer's pending count on the `ORDERS` stream. `minReplicaCount: 0`
+ `activationLagThreshold: 0` means any pending message wakes it from zero.

## Demo B — the optimization loop

```bash
make optimization-loop        # scripts/optimization-loop.sh loop
# ...
make optimization-loop; # re-run anytime
bash scripts/optimization-loop.sh reset   # tear the demo namespace down
```

The `loop` sub-command:

1. Creates a deliberately **over-provisioned** `opt-demo` Deployment (3 × `cpu: 500m`)
   in its own `opt-demo` namespace.
2. Prints **OpenCost allocation BEFORE** (`kubectl cost namespace`, synthetic prices).
3. Surfaces a **rightsizing rec** (KRR via `scripts/krr.sh`; `SKIP_KRR=1` to skip the
   whole-cluster scan). KRR/Goldilocks flag the workload as over-provisioned.
4. **Applies the rec in two parts:** (a) an **in-place CPU down-resize** `500m → 50m`
   on the live pods via the `resize` subresource — **no pod restart** (asserts
   `restartCount` is unchanged); then (b) **persists** it to the Deployment
   (`kubectl set resources`) so the rightsize is the new desired state.
5. Triggers the **Descheduler** (`HighNodeUtilization`) to re-pack.
6. Prints **OpenCost allocation AFTER** — the `opt-demo` allocation drops (and stays
   dropped, because step 4b made it durable).

**Expected before/after:** CPU requests fall 10× (3 × 500m = 1500m → 3 × 50m = 150m),
so the `opt-demo` CPU allocation drops proportionally once OpenCost completes a scrape
cycle. Memory is held constant, so the drop is CPU-driven.

**Reset the demo state:** `bash scripts/optimization-loop.sh reset` deletes the
`opt-demo` namespace and its generated `docs/opt-demo-krr.md`.

## ⚠️ Honesty caveats (local vs cloud)

1. **Scale-to-zero needs a queue/event trigger — NOT a CPU/memory trigger.** KEDA can
   reach 0 replicas only with an event/queue source (NATS JetStream, cron, Prometheus).
   A CPU/memory trigger — and a plain Kubernetes HPA — **can never scale below 1**,
   because there is no metric to read once the last pod is gone. That is exactly why
   this demo scales the JetStream consumer, not a CPU-bound service.
2. **The OpenCost allocation drop comes from the RIGHTSIZE, not the re-pack.** OpenCost
   *allocation* cost tracks pod resource **requests**, so lowering `opt-demo`'s CPU
   requests is what drops the number. The **Descheduler re-pack** changes which node a
   pod lands on — that affects **node-level** cost (fewer/cheaper nodes), which is only
   meaningful with a **real node autoscaler** (Karpenter/cloud, tasks 12 & 18). On kind
   the "nodes" are Docker containers, so the re-pack is educational, not billable.
3. **In-place resize alone is ephemeral.** The `resize` subresource changes only the
   *running pods*, not the Deployment's desired state — so any pod recreation (a
   Descheduler eviction, an HPA scale-up, a node drain) reverts to the over-provisioned
   template. That is exactly why the loop **also** persists the rec to the Deployment
   (step 4b); without it, the Descheduler re-pack in step 5 would recreate the pods at
   the old size and the cost drop would vanish.
4. **Prices are synthetic** (OpenCost custom pricing) until the cloud graduation (task 18).

## Cross-platform

The manifests, script, and `make` targets are OS-agnostic (macOS + Ubuntu 26.04) —
Ubuntu parity is **tested in task 19**, not here.
