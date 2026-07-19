# ADR 0004: Karpenter + KWOK locally

## Status

Accepted (2026-07-19). Implemented in task 12.

## Context

Node autoscaling is a core learning goal, but Karpenter (and Cluster Autoscaler) need real cloud
infra + IAM to actuate VMs — impossible on `kind`. We still want to learn *real* Karpenter mechanics
(NodePool-driven provisioning, consolidation, bin-packing, drift) locally, not a fake. Karpenter
ships a first-party **`kwok` provider** that runs the real upstream controller against
**KWOK-simulated fake nodes** with no cloud resources — a pattern **AWS officially endorses** for
data-plane cost modelling. (Source: `tasks/3/research.md §1–2`.)

## Decision

Run the **real Karpenter controller with its `kwok` provider** locally (built + applied via
`scripts/karpenter-kwok.sh`, a `make apply`-style dev harness), complemented by the **Descheduler**
for the eviction/consolidation half (see ADR 0008). Defer real VM provisioning / spot / price
discovery to the cloud graduation (task 18, ADR 0003).

## Consequences

- Genuine Karpenter logic (NodePool, consolidation, bin-packing, drift) is exercised locally with
  zero cloud cost.
- Trade-offs: `karpenter.kwok.sh/*` labels are non-portable (learn concepts, not fake instance
  types); fake nodes run no real workloads (validates *decisions*, not runtime); it is a `make
  apply` harness, rougher than a `helm install`, and source-built (needs `GOWORK=off`).
- Only real VM actuation stays a cloud exercise, cleanly separating "learn the controller" (local)
  from "actuate infrastructure" (cloud).
