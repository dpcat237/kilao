# ADR 0002: Knative for serverless

## Status

Accepted (2026-07-19). Implemented in task 14.

## Context

A learning goal is to demonstrate both **scale-to-zero** (the cost story: idle functions = 0 pods)
and **eventing** in one industry-relevant system. Candidates were Knative (Serving + Eventing),
OpenFaaS (lighter/simpler), and the KEDA HTTP add-on (lightest). Knative is the heaviest (~3 CPU /
3 GB for the kind quickstart; scale-to-zero settles in ~tens of seconds plus cold start).
(Source: `tasks/2/research.md §D` + Developer Clarifications.)

## Decision

Use **Knative (Serving + Eventing)**. REST-triggered functions run as Knative **Serving**
(`functions/echo`, scale-to-zero); event-driven functions run via Knative **Eventing**
(Broker/Trigger + CloudEvents: `functions/order-receipt`, with `functions/order-bridge` adapting
NATS → Broker). The developer explicitly accepted Knative's resource weight for the fullest,
most industry-relevant demonstration.

## Consequences

- One framework shows both REST-triggered (Serving) and event-driven (Eventing) patterns; a
  production-like, portable skill set.
- Cold-start latency and the ~3 CPU / 3 GB footprint are the cost of completeness on a laptop.
- KEDA remains available for lighter, queue/CPU-driven scale-to-zero (used for inventory-svc),
  giving a deliberate contrast: request-driven (Knative) vs queue-driven (KEDA) scale-to-zero.
