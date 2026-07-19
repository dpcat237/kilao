# ADR 0007: Grafana Alloy over Promtail for logs

## Status

Accepted (2026-07-19). Implemented in task 5.

## Context

Logs (`log/slog` → stdout) are shipped to Loki. The long-standing collector, **Promtail**, is
**deprecated / EOL (March 2026)**. A maintained, forward-looking log shipper is needed.
(Source: `tasks/2/research.md §B`.)

## Decision

Use **Grafana Alloy** — the Grafana-native successor to Promtail — as the log collection agent
feeding Loki. Loki + Alloy give label-indexed, cheap, Grafana-native logging.

## Consequences

- The logging pipeline stays on a supported, actively developed agent rather than an EOL one.
- Alloy is a superset agent (unified telemetry) — more capability than Promtail, at the cost of a
  newer configuration surface to learn.
- Log labels/trace IDs correlate with traces in Grafana, supporting the traceability runbook.
