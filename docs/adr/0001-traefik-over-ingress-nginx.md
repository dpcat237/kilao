# ADR 0001: Traefik over ingress-nginx

## Status

Accepted (2026-07-19). Implemented in task 9.

## Context

The stack needs an ingress controller for the local cluster and a working `LoadBalancer` on
`kind` (a bare `Service type=LoadBalancer` stays `<pending>` with no cloud provider). ingress-nginx
reached **end of life on 2026-03-24** — no further CVE patches. The project also wants to teach the
modern Gateway API alongside classic Ingress. (Source: `tasks/2/research.md §D`.)

## Decision

Use **Traefik** as the ingress controller, with **cloud-provider-kind** supplying the local
LoadBalancer external IP (the official kind path). Expose both a classic `Ingress` and a Gateway API
`Gateway`/`HTTPRoute`, both routing to `api-gateway:8080`. Traefik also exports OTLP traces to the
OTel Collector.

## Consequences

- Traefik stays maintained and CVE-patched; the retired ingress-nginx is avoided by design.
- Gateway API support future-proofs routing as Kubernetes evolves; the stack demonstrates both APIs.
- `cloud-provider-kind` must run (foreground `make lb`, sudo on macOS) for the LB IP to hold — an
  extra local moving part. MetalLB was a considered alternative; cloud-provider-kind is the official
  kind recommendation.
