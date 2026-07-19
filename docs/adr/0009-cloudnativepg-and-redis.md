# ADR 0009: CloudNativePG + Redis for data stores

## Status

Accepted (2026-07-19). Implemented in task 8.

## Context

The order flow needs a relational store (orders) and a cache (cache-aside reads). The choice is
shaped by operational idiom and by the **August 2025 Bitnami catalog restructure** — Bitnami moved
versioned tags to `bitnamilegacy`/paid, leaving only `latest` free, so pinning old Bitnami tags now
breaks. (Source: `tasks/2/research.md §D`.)

## Decision

Use **CloudNativePG** (CNPG) for PostgreSQL — an operator-based, declarative `Cluster` CR with
failover and backups, community-run and unaffected by the Bitnami change — accessed from Go via
`pgx/v5` (cache-aside). Use **Redis** via a maintained chart (`groundhog2k/redis`) for the cache.

## Consequences

- Postgres is managed the idiomatic Kubernetes way (a `Cluster` CR, not a hand-rolled StatefulSet);
  failover/backup come from the operator.
- Avoids the Bitnami versioned-tag breakage by not depending on the restructured catalog for
  Postgres; Redis is pinned via a maintained chart.
- Cache correctness is the app's responsibility — the cache-aside path caches only terminal order
  states to avoid serving stale in-flight status (a verify-phase fix in task 16).
