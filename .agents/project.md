# Project Overview

**Last updated:** 2026-07-19

## Description

kilao is a **hands-on local Kubernetes learning stack**: a monorepo of small Go
microservices plus the surrounding cloud-native platform (observability, serverless,
ingress, data stores) that runs on a local `kind` cluster and is used to learn and
demonstrate **OSS Cluster/Cost Optimization** tooling (OpenCost, VPA/Goldilocks/KRR,
KEDA, Descheduler, and Karpenter via its KWOK provider). It serves the founder/engineer
as an interview-prep and system-design playground, and graduates to real cloud
(EKS/GKE) in the later phases. The project pivoted here from its earlier research phase
(tasks 1–2 evaluated building a Cast AI competitor; task 3 defines the build roadmap).

> Durable principles & standards (the code-profile "constitution" read by
> `task-constitution-check`) live in the standard maps: `architecture.md`
> (architecture rules), `conventions.md` (coding conventions), and
> `codehealth.md` (testing standards). Go stack specifics live in
> `architecture-go.md`.

## Runtime Topology (local)

Everything Kubernetes is **containerized** — nothing runs as a native macOS/Linux process and
nothing persists on the host filesystem. The nesting:

```
Host machine (macOS dev / Ubuntu 26.04)
└── Docker (Desktop VM on macOS ≥16 GiB; native engine on Ubuntu)
    └── 3 Docker containers = the kind "nodes"  (image kindest/node)
        ├── kilao-control-plane
        ├── kilao-worker
        └── kilao-worker2
            └── containerd inside each node
                └── all pods (services, observability, optimization tooling)
```

- **On the host directly:** only Docker + a few client CLIs (`kind`, `kubectl`, `helm`,
  `helmfile`), installed via `scripts/bootstrap.sh`. They hold no cluster state.
- **Fully disposable:** `make down` deletes the node containers (and everything in them);
  `make up && make platform` rebuilds from committed config. Host footprint = Docker's VM
  while running.
- **Why this matters for the learning goal:** these "nodes" are Docker containers, not real
  VMs — so node provisioning/autoscaling is *simulated* locally (KWOK + Karpenter kwok
  provider, task 12) and cost figures are *synthetic* (OpenCost custom pricing, task 10).
  Real VM actuation + real cost data require the cloud graduation (EKS/GKE, task 18).

## Technology Stack

**Language:** Go 1.26.*
**Runtime:** Containers on Kubernetes (local: `kind`; cloud: EKS/GKE)
**Package manager:** Go modules — lockfile: `go.sum` (present per module)

**Core frameworks:**
- google.golang.org/grpc — synchronous inter-service RPC
- github.com/nats-io/nats.go — async messaging (core NATS + JetStream)
- net/http (stdlib, Go 1.22+ `ServeMux`) — REST surface (api-gateway, health endpoints)

**Key dependencies:**
- go.opentelemetry.io/otel (+ otelgrpc) — tracing/metrics instrumentation (exports OTLP → Jaeger)
- github.com/jackc/pgx/v5 — PostgreSQL driver/pool
- github.com/redis/go-redis/v9 — Redis client
- github.com/kelseyhightower/envconfig — env-based config
- golang.org/x/time/rate — token-bucket rate limiter at the api-gateway (T16)
- log/slog (stdlib) — structured logging

**Build/dev tools:**
- kind, kubectl, helm, helmfile — cluster + workload provisioning
- golangci-lint v2 — linting (depguard feature-isolation)
- KWOK / Karpenter kwok provider, Descheduler — node-optimization learning (local)
- Docker/Colima (macOS) or Docker/Podman (Ubuntu 26.04) — container runtime

## External Integrations

**Databases:**
- PostgreSQL (in-cluster via CloudNativePG operator) — client: `pgx/v5` — connection: `APP_DB_*`

**External APIs:**
- None external in the local phases. Cloud phase (T18): AWS/GCP provider APIs via Terraform.

**Authentication:**
- None in local phases (learning stack). Cloud phase adds IaC-provisioned IAM.

**File storage:**
- None (stateless services + Postgres/Redis).

**Caching:**
- Redis (in-cluster) — cache-aside pattern

**Monitoring:**
- Error tracking: none (learning stack) — errors surface via logs + traces
- Logging: `log/slog` (stdlib) → stdout → Loki/Alloy
- Metrics/traces: Prometheus + Grafana; OpenTelemetry Collector → Jaeger; Loki (logs)

## Environment Configuration

**Required environment variables:**
- `APP_*` — per-service config (envconfig prefix `app`), e.g. `APP_SERVER_PORT`, `APP_DB_DSN`, `APP_NATS_URL`, `APP_OTEL_ENDPOINT`

**Configuration loading:**
- envconfig from real env vars, seeded by committed `.env` / `.env.dev` (dev) and Kubernetes ConfigMaps/Secrets (in-cluster). Validated at startup; fail-fast.

## Build and Run

**Development:**
```bash
make up            # create the local kind cluster + install platform via Helmfile
make deploy        # build service images, kind-load, apply workloads
```

**Tests:**
```bash
make test          # go test -race ./... across all service modules
```

**Lint:**
```bash
make lint          # golangci-lint v2 across all service modules
```

<!--
Per-service Go layout, linter config, and tooling: see architecture-go.md.
System (cluster) architecture: see architecture.md.
This is a monorepo; each service under services/<name>/ is its own Go module.
-->
