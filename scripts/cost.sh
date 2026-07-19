#!/usr/bin/env bash
# Show OpenCost cost allocation (per-namespace AND per-workload) via kubectl-cost.
# OS-agnostic (macOS + Ubuntu). Costs are SYNTHETIC unit prices — model-based, not
# a real bill (see docs/cost.md). OpenCost lives in the `observability` namespace,
# NOT kubectl-cost's default `opencost` namespace.
set -euo pipefail

CTX="${KUBE_CONTEXT:-kind-kilao}"
NS="${OPENCOST_NAMESPACE:-observability}"
WINDOW="${COST_WINDOW:-1h}"

if ! command -v kubectl-cost >/dev/null 2>&1; then
  echo "kubectl-cost not found on PATH — install it with 'make bootstrap'." >&2
  exit 1
fi

echo "### Cost by namespace (window=$WINDOW, synthetic prices) ###"
kubectl cost namespace \
  --context "$CTX" --opencost -N "$NS" --service-port 9003 \
  --window "$WINDOW" --show-cpu --show-memory --historical

echo
echo "### Cost by workload / controller (window=$WINDOW, synthetic prices) ###"
kubectl cost controller \
  --context "$CTX" --opencost -N "$NS" --service-port 9003 \
  --window "$WINDOW" --show-cpu --show-memory --historical
