# kilao documentation

`kilao` is a local Kubernetes learning stack — a monorepo of Go microservices plus the cloud-native
platform around them (observability, serverless, ingress, data, and OSS cost/optimization tooling)
running on `kind`. This index links every diagram, runbook, ADR, and the per-leg guides.

Start the stack with `make up && make platform && make deploy`; see the [runbooks](#runbooks) to
extend it and the [traceability runbook](runbooks/03-traceability-in-jaeger.md) to watch it work.

## Diagrams

Rendered natively by GitHub; validated in CI by [`scripts/docs-render-check.sh`](../scripts/docs-render-check.sh).

- [Full-stack overview](diagrams/01-full-stack-overview.md) — host → Docker → kind → platform / apps / functions / GitOps.
- [Observability view](diagrams/02-observability.md) — services → OTel Collector → Jaeger / Prometheus / Loki → Grafana.
- [Microservice topology](diagrams/03-microservice-topology.md) — the 5 services + serverless bridge, by transport.
- [Request / trace sequence](diagrams/04-request-trace-sequence.md) — the async order saga, end to end.
- [Cost-optimization loop](diagrams/05-cost-optimization-loop.md) — rightsize → re-pack → cost drop + scale-to-zero.

## Runbooks

- [01 — Add a Go microservice](runbooks/01-add-a-go-microservice.md)
- [02 — Add a Knative serverless function](runbooks/02-add-a-knative-function.md)
- [03 — See traceability + run the test-case flow in Jaeger](runbooks/03-traceability-in-jaeger.md)
- [04 — Cloud graduation (EKS) + teardown](runbooks/04-cloud-graduation.md)

## Architecture Decision Records (ADRs)

- [0001 — Traefik over ingress-nginx](adr/0001-traefik-over-ingress-nginx.md)
- [0002 — Knative for serverless](adr/0002-knative-for-serverless.md)
- [0003 — Terraform (not AWS SAM) for cloud graduation](adr/0003-terraform-not-aws-sam-for-cloud.md)
- [0004 — Karpenter + KWOK locally](adr/0004-karpenter-kwok-locally.md)
- [0005 — NATS core vs JetStream for messaging](adr/0005-nats-core-vs-jetstream.md)
- [0006 — OpenTelemetry Collector as the telemetry hub](adr/0006-otel-collector-hub.md)
- [0007 — Grafana Alloy over Promtail for logs](adr/0007-grafana-alloy-over-promtail.md)
- [0008 — Descheduler for local consolidation](adr/0008-descheduler-local-consolidation.md)
- [0009 — CloudNativePG + Redis for data stores](adr/0009-cloudnativepg-and-redis.md)

## Per-leg guides

Narrative walkthroughs of each system leg, each with a `make <x>-demo` you can run:

- [Ingress](ingress.md) — Traefik + Gateway API + cloud-provider-kind LoadBalancer.
- [Cost visibility](cost.md) — OpenCost synthetic per-namespace allocation.
- [Rightsizing](rightsizing.md) — VPA + Goldilocks + KRR + in-place resize.
- [KRR report](krr-report.md) — captured Robusta KRR rightsizing output.
- [Node optimization](node-optimization.md) — KWOK + Karpenter + Descheduler mechanics.
- [Optimization loop](optimization-loop.md) — rightsize → resize → Descheduler → cost drop.
- [Serverless](serverless.md) — Knative Serving (echo) + Eventing (order-receipt) + always-on twin.
- [Tier-1 patterns](tier1-patterns.md) — GitOps (ArgoCD), External Secrets, circuit-breaker resilience.
- [Tier-2 patterns](tier2-patterns.md) — saga orchestration, transactional outbox, rate limiting.
- [Cross-platform parity](cross-platform.md) — macOS vs Ubuntu 26.04 bootstrap differences.

## Reference

- [GitHub: creating diagrams with Mermaid](https://docs.github.com/en/get-started/writing-on-github/working-with-advanced-formatting/creating-diagrams)
