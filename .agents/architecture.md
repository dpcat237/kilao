# Architecture

**Last updated:** 2026-07-19

> This map is the **SYSTEM / deployment** view of `kilao` — the distributed-system
> level (cluster, platform add-ons, service topology, telemetry, optimization
> tooling). Per-service **Go package internals** (handlers, domain, adapters,
> linter config) live in **`architecture-go.md`** — do not duplicate them here.
> Every non-obvious claim is tagged `[VERIFIED: <url>]` (checked against the cited
> official doc) or `[ASSUMED]` (design/synthesis judgement).

## Pattern

**Overall:** Cloud-native microservices on Kubernetes, monorepo, GitOps-deployed
(GitOps arrives at T15; until then Helmfile is the deploy driver).

**Key characteristics:**
- **Containerized** — every workload is an OCI image scheduled by Kubernetes; local
  cluster is `kind` (multi-node, upstream K8s via kubeadm-in-Docker), graduating to
  managed EKS/GKE unchanged. [VERIFIED: https://kind.sigs.k8s.io/docs/user/quick-start/]
- **Declaratively provisioned** — cluster from a `kind` config + Makefile; all
  workloads as Helm releases reconciled by **Helmfile** from one `helmfile.yaml`.
  No Terraform locally (its remote-state/drift value doesn't materialise on one
  laptop); Terraform is cloud-only. [VERIFIED: https://helmfile.org/]
- **Observable-by-default** — services emit structured logs (slog), Prometheus
  metrics, and OTel traces from day one; the platform ships the LGTM stack + Jaeger
  before the first service is written (install order: observability precedes apps).
- **Mixed sync + async** — synchronous **gRPC** for request/response hops, async
  **NATS** (core + JetStream) for event fan-out; one order flow exercises both in a
  single distributed trace.
- **Optimization-first learning goal** — cost/rightsizing/consolidation/scale-to-zero
  tooling (OpenCost, VPA/Goldilocks/KRR, KEDA, Descheduler, Karpenter-via-KWOK) is
  the *point* of the stack, not an afterthought.
- **Cross-platform** — primary dev on macOS, must also run on Ubuntu 26.04. All
  manifests/charts are OS-agnostic; OS-specific setup (brew vs apt) lives behind
  Makefile targets + bootstrap scripts so the declared stack is identical on both.

## Directory Layout

```
kilao/                        # monorepo root
├── clusters/
│   └── kind/                 # kind multi-node config YAML(s); the cluster's declared shape
├── deploy/
│   ├── helmfile.yaml         # single source of truth: every platform + app Helm release
│   └── values/               # per-release / per-environment values overrides
├── services/                 # one Go module per microservice (see architecture-go.md)
│   ├── api-gateway/          #   REST entry → gRPC to order-svc  (+ Dockerfile, Helm chart)
│   ├── order-svc/            #   gRPC; publishes NATS JetStream order.created
│   ├── payment-svc/          #   gRPC (synchronous charge)
│   ├── inventory-svc/        #   NATS JetStream consumer (durable, at-least-once)
│   └── notification-svc/     #   NATS core subscriber (fire-and-forget)
├── functions/                # Knative serverless functions (Serving + Eventing)
├── proto/                    # shared gRPC/protobuf contracts (source of the service seams)
├── terraform/
│   ├── eks/                  # cloud graduation: AWS EKS module wiring (T18)
│   └── gke/                  # cloud graduation: GCP GKE module wiring (T18)
├── docs/                     # Mermaid diagrams, runbooks, ADRs (T17)
└── Makefile                  # make up / deploy / test / lint — the OS-agnostic entrypoint
```
[ASSUMED — greenfield layout from tasks/2 research §Architecture Fit + tasks/3 roadmap;
repo is currently research-only, no code yet.]

## Layers and Dependencies

**Cluster (foundation):**
- Purpose: the Kubernetes control plane + worker nodes the whole stack runs on.
- Location: `clusters/kind/` (+ `Makefile` targets); cloud equiv `terraform/{eks,gke}/`.
- Depends on: a container runtime (Docker/Colima on macOS, Docker/Podman on Ubuntu).
- Used by: everything.

**Platform add-ons:**
- Purpose: the shared capabilities every app assumes — observability (kube-prometheus-stack,
  metrics-server, OTel Collector, Jaeger, Loki/Alloy), ingress (Traefik + cloud-provider-kind,
  Gateway API), data (CloudNativePG, Redis), autoscaling/optimization (KEDA, VPA/Goldilocks/KRR,
  Descheduler, OpenCost, KWOK + Karpenter kwok provider).
- Location: `deploy/helmfile.yaml` + `deploy/values/`.
- Depends on: the cluster. metrics-server, OpenCost, KRR and Goldilocks additionally depend
  on Prometheus being installed first (hidden prerequisite). [VERIFIED: OpenCost on-prem
  https://opencost.io/docs/configuration/on-prem/]
- Used by: app services, serverless, and the optimization demos.

**App services (Go):**
- Purpose: the 5-service order flow — business logic behind gRPC/REST/NATS contracts.
- Location: `services/<name>/`; contracts in `proto/`.
- Depends on: platform (OTel Collector endpoint, Postgres, Redis, NATS) + cluster.
- Used by: ingress (external), each other (gRPC/NATS), and the telemetry pipeline observes them.

**Serverless (Knative):**
- Purpose: REST-triggered (Serving, scale-to-zero) + event-triggered (Eventing) functions.
- Location: `functions/`.
- Depends on: cluster + platform (Knative install, ingress, NATS/Broker for events).

**GitOps (ArgoCD, from T15):**
- Purpose: reconciles all of the above from git as the source of truth.
- Depends on: cluster; manages platform + apps declaratively.

**Dependency direction:**
```
GitOps → (reconciles) → Serverless / App services → Platform add-ons → Cluster
```
Apps depend on platform; platform depends on cluster; **nothing depends on apps**.
The cluster never references a workload; platform never imports a service. [ASSUMED —
tasks/2 §Architecture Fit "Layering"]

## Entry Points

- `Makefile` (`make up`) — the human/CI entry: creates the multi-node **kind** cluster
  from `clusters/kind/`, then drives Helmfile to install the platform. OS-specific
  package installs sit behind this so the flow is identical on macOS/Ubuntu.
- `deploy/helmfile.yaml` — the **provisioning** entry: `helmfile apply` reconciles every
  platform + app Helm release (repos, chart versions, per-env values) to desired state.
  [VERIFIED: https://helmfile.org/]
- `make deploy` — builds service images, `kind load`s them, applies the app workloads.
- **api-gateway REST** — the **application** entry: `POST /orders` starts the traced flow.
- **Traefik ingress** (+ `cloud-provider-kind` for a working `LoadBalancer`) — the
  **network** entry: external traffic → Traefik → api-gateway. On kind a bare
  `Service type=LoadBalancer` stays `<pending>` without cloud-provider-kind. [VERIFIED:
  https://kind.sigs.k8s.io/docs/user/loadbalancer/]

## Data Flow

**The 5-service order flow** (one distributed trace, sync gRPC branch + async NATS fan-out):
1. Client `POST /orders` → **api-gateway** (REST/HTTP-JSON) — `services/api-gateway/`.
2. api-gateway → **order-svc** `CreateOrder` over **gRPC** — trace context auto-propagated
   by the `otelgrpc` **stats-handler** (not the deprecated interceptors). [VERIFIED:
   https://pkg.go.dev/go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc]
3. **CreateOrder is async (T16 saga).** order-svc persists the order `PENDING` and, in the
   **same Postgres transaction**, writes a **transactional-outbox** row (the
   `saga.inventory.reserve` command) — the dual-write fix. `POST /orders` returns **202 Accepted**;
   the client polls `GET /orders/{id}` for the terminal state.
4. A **relay** in order-svc publishes unsent outbox rows to **NATS JetStream** at-least-once
   (publish-then-mark; replays the `traceparent` persisted in the row). order-svc is the saga
   **coordinator** (orchestration): it consumes step replies and drives
   **reserve inventory → charge payment → confirm order**, issuing a **compensation**
   (`saga.inventory.release`) when a step fails, so a failed charge unwinds the order to
   `CANCELLED`. Trace context rides in `msg.Header` (manual W3C `traceparent`) so the whole
   saga — and its compensation — stays on one distributed trace. [VERIFIED: W3C trace-context /
   OTel propagation; tasks/2 research §C]
5. Saga step services over JetStream (durable, at-least-once, idempotent by `order_id`):
   - **inventory-svc** reserves/releases stock (`saga.inventory.reserve` / `saga.inventory.release`).
   - **payment-svc** charges (`saga.payment.charge`) — a JetStream consumer added in T16; its
     gRPC `Charge` RPC remains but is off the saga path.
   On `CONFIRMED`, order-svc still emits `order.created`, which **notification-svc** consumes via
   **core NATS** (fire-and-forget, at-most-once) — preserving the JetStream-vs-core delivery-model
   contrast. The api-gateway additionally enforces **rate limiting** (429 over threshold) at the
   inbound REST edge. [VERIFIED: https://docs.nats.io/nats-concepts/jetstream]

Trace propagation summary: **W3C `traceparent` end-to-end** — over gRPC via otelgrpc handlers,
over NATS via explicit header inject/extract. All services export **OTLP** to the OTel Collector,
which fans telemetry out to Jaeger (traces) / Prometheus (metrics) / Loki (logs).

## Key Abstractions

**Service (a deep module behind a gRPC/REST contract):**
- Defined in: `proto/` (gRPC contracts) + REST routes; implemented in `services/<name>/`.
- Interface: the protobuf service definition / HTTP route set plus its invariants — idempotency
  of `order.created` handling, at-least-once vs at-most-once delivery semantics per consumer,
  health-probe contract (`grpc.health.v1` for gRPC, `/healthz` + `/readyz` for REST), and the
  `APP_*` config it requires. A caller integrates from the contract without reading internals.
- Depth: **deep** — a small stable RPC/REST surface hides persistence, caching, tracing,
  retries and business rules. Internals live in `architecture-go.md`.
- Pattern: one Go module + Dockerfile + Helm chart per service; wired into the topology.

**OTel Collector (the telemetry seam):**
- Defined in: a Helmfile release in `deploy/`; services target its OTLP endpoint via `APP_OTEL_ENDPOINT`.
- Interface: **OTLP in** → traces/metrics/logs out; the single place where telemetry backends are
  swapped without touching any service. Today it exports traces→Jaeger, metrics→Prometheus, logs→Loki.
- Depth: **deep** — one endpoint hides all backend routing/processing. [VERIFIED:
  https://opentelemetry.io/docs/collector/]
- Pattern: vendor-neutral receive→process→export hub; the observability seam of the system.

**Helmfile release (the deploy unit):**
- Defined in: `deploy/helmfile.yaml` (one entry per platform/app component).
- Interface: `{chart, version, namespace, values}` reconciled to desired state by `helmfile apply`;
  the smallest independently deployable/upgradable unit of the platform.
- Depth: **deep** — a few lines of release spec stand in for a full `helm install` + value wiring.
- Pattern: adding a component = adding a release, not a bespoke script. [VERIFIED: https://helmfile.org/]

**NodePool / KWOK (the node-provisioning seam):**
- Defined in: the Karpenter `kwok`-provider install (a `make apply` dev harness, not `helm install`)
  driving a `NodePool` CR against KWOK-simulated fake nodes.
- Interface: a `NodePool` (disruption/consolidation policy, limits) — the **real** upstream Karpenter
  controller runs its genuine provisioning/consolidation/bin-packing/drift logic locally; only VM
  actuation is simulated. Cloud graduation swaps the provider (kwok → AWS) behind the same NodePool
  abstraction. [VERIFIED: https://github.com/kubernetes-sigs/karpenter/blob/main/kwok/README.md]
- Depth: **deep** — NodePool policy hides the whole scheduling/scaling decision engine. Caveat:
  `karpenter.kwok.sh/*` labels are non-portable — learn the concepts, not the fake instance types.
- Pattern: the node-optimization seam; Descheduler handles the eviction/consolidation half locally.

## Cross-Cutting Concerns

- **Logging:** `log/slog` (stdlib, structured) → stdout → **Loki** via **Alloy** (not Promtail —
  Promtail is EOL March 2026). [VERIFIED: tasks/2 research §B]
- **Metrics:** Prometheus scrape (kube-prometheus-stack: Prometheus + Grafana + Alertmanager +
  node-exporter + kube-state-metrics); **metrics-server** installed separately powers the HPA
  resource-metrics API and needs `--kubelet-insecure-tls` on kind. [VERIFIED:
  https://kubernetes.io/docs/concepts/workloads/autoscaling/horizontal-pod-autoscale/]
- **Tracing:** OTel Go SDK → OTLP → OTel Collector → **Jaeger**; W3C `traceparent` over gRPC
  (otelgrpc handlers) and manual over NATS headers.
- **Config:** Kubernetes ConfigMaps/Secrets → env vars, loaded by **envconfig** (`APP_*` prefix),
  validated fail-fast at startup; dev seeded by committed `.env`/`.env.dev`.
- **Health:** liveness + readiness + startup probes per job; native K8s `grpc` probes (stable ≥1.27)
  for gRPC services, `/healthz` + `/readyz` for REST. A Grafana panel over Prometheus `up` +
  per-dependency gauges is the system health dashboard. [VERIFIED:
  https://kubernetes.io/docs/concepts/workloads/pods/probes/]
- **Secrets:** plain K8s Secrets locally; **External Secrets Operator** added at T15.
- **Resilience (T15+):** circuit breaker / retries / timeouts behind the api-gateway (T15);
  **rate limiting at the gateway (T16, `golang.org/x/time/rate` token bucket, 429)**; **Saga +
  transactional Outbox over NATS (T16, implemented)** — orchestrated order saga with
  compensation, crash-safe at-least-once outbox relay, idempotent step consumers.

## Module Depth

Design and document modules to be **deep**: a lot of behaviour behind a small, stable interface.
Deep modules with simple interfaces are the shape AI agents (and humans) navigate best — a caller
can use the module from its interface without reading its internals, and tests cross the same
interface.

When adding or shaping a module, ask:
- Can I reduce the number of methods on the interface?
- Can I simplify the parameters callers must pass?
- Can I hide more complexity behind the interface?

**Deletion test:** imagine deleting the module. If complexity vanishes, it was a shallow
pass-through; if equivalent complexity reappears across its callers, the module was earning its keep.

Applied at the **system** level here: a *service* is a deep module (small gRPC/REST contract, large
hidden implementation); the *OTel Collector*, a *Helmfile release*, and a *NodePool* are deep platform
seams. Flag as shallow (tech debt in `codehealth.md`) any Helm release that only forwards values with
no consolidation, any service whose RPC surface is as complex as its logic, or any wrapper script that
merely passes through to `helm`/`kubectl` without hiding real decisions.

**Glossary** (use these terms exactly — don't substitute component/service/boundary):
- **Module** — anything with an interface and an implementation (a function, package, service, or
  tier-spanning slice such as a Helmfile release).
- **Interface** — everything a caller must know to use the module correctly: signature/contract plus
  invariants, ordering constraints, error/delivery modes, and required configuration.
- **Deep module** — small interface, lots of behaviour behind it (preferred).
- **Shallow module** — interface nearly as complex as its implementation; little is hidden (avoid).
- **Depth** — leverage at the interface: how much behaviour a caller gets per unit of interface learned.
- **Seam** — where a module's interface lives; where behaviour can be swapped without editing callers
  (the OTel Collector, a Helmfile release, and a NodePool are the system's principal seams).

## Where to Add New Code

**New microservice:**
- Create: `services/<name>/` (its own Go module — see `architecture-go.md` for the internal layout)
  + a Dockerfile + a Helm chart, with any shared contract in `proto/`.
- Register: add a Helmfile release in `deploy/helmfile.yaml` (+ `deploy/values/`) and wire it into the
  topology (its callers/callees and, if async, its NATS subject) + the docs topology diagram.

**New serverless function:**
- Create: `functions/<name>/` as a Knative **Serving** (REST-triggered) or **Eventing** (event-triggered,
  Broker/Trigger + CloudEvents) workload. Follow the pattern of an existing function.

**New integration (DB/cache/broker/external client):**
- Client: `internal/platform/` inside the owning service (see `architecture-go.md`); config via `APP_*`.
- Platform side: add the backing component as a Helmfile release in `deploy/` (e.g. a CloudNativePG
  `Cluster`, a Redis release).

**New optimization tool:**
- Create: a Helmfile release in `deploy/helmfile.yaml` (+ values), ensuring its prerequisite
  (usually Prometheus) is installed first, and add a **demo runbook** in `docs/` tying it to the
  optimization loop (rightsize → rebalance → OpenCost cost drops).

**Cloud graduation (T18):**
- Add module wiring under `terraform/{eks,gke}/`; the Helm charts/manifests in `deploy/` port unchanged —
  only cluster provisioning + cloud-specific add-ons (real Karpenter, real cost data) differ.

**Tests:**
- Unit/integration for services: co-located per Go module (`go test -race ./...` via `make test`);
  see `architecture-go.md` / `codehealth.md` for the testing standard. System-level verification is the
  traced end-to-end order flow and the optimization demo runbooks.
