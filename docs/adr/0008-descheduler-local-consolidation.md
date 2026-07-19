# ADR 0008: Descheduler for local consolidation

## Status

Accepted (2026-07-19). Implemented in tasks 12–13.

## Context

Real node consolidation (removing under-used nodes and re-packing pods) needs a cloud provider to
add/remove VMs — Karpenter genuinely cannot add nodes on `kind`. We still want to demonstrate the
*rebalancing/consolidation* half of node optimization locally. (Source: `tasks/2/research.md §E`.)

## Decision

Use the **Descheduler** (suspended `CronJob`, `HighNodeUtilization` policy, triggered by
`make descheduler-run`) to evict pods so the default scheduler re-packs them onto fewer nodes. Pair
it with the Karpenter `kwok` provider (ADR 0004): Karpenter simulates provisioning/consolidation
decisions; the Descheduler performs real evictions/re-packing on the actual `kind` nodes.

## Consequences

- The consolidation/rebalancing concept is demonstrable locally and wired into the optimization loop
  (rightsize → re-pack → cost drop, task 13).
- Descheduler only **evicts**; the default scheduler does the re-packing — so it teaches the
  eviction half, not node deletion (that stays cloud/simulated).
- Manually adding/removing `kind` workers can simulate scale events for richer demos.
