#!/usr/bin/env bash
# Run Robusta KRR (Prometheus-based rightsizing recommendations) against the
# existing kube-prometheus-stack Prometheus and capture the report to
# docs/krr-report.md. Agentless — KRR runs as a one-shot pod, no host install.
# OS-agnostic (macOS + Ubuntu). Recommendations are over SYNTHETIC-priced,
# laptop-scale workloads — directional, not production sizing.
set -euo pipefail

CTX="${KUBE_CONTEXT:-kind-kilao}"
PROM="${PROMETHEUS_URL:-http://kube-prometheus-stack-prometheus.observability.svc.cluster.local:9090}"
IMAGE="robustadev/krr:v1.28.0"
OUT="${OUT:-docs/krr-report.md}"

# KRR lists cluster workloads via the K8s API, so its pod needs read access —
# without it KRR sees no objects ("No objects available to scan"). Bind a
# dedicated ServiceAccount to the built-in read-only `view` ClusterRole (idempotent).
SA="${KRR_SA:-krr}"
kubectl --context "$CTX" -n observability create serviceaccount "$SA" \
  --dry-run=client -o yaml | kubectl --context "$CTX" apply -f - >/dev/null
kubectl --context "$CTX" create clusterrolebinding "krr-view" \
  --clusterrole=view --serviceaccount="observability:$SA" \
  --dry-run=client -o yaml | kubectl --context "$CTX" apply -f - >/dev/null

# NOTE: the KRR image has no `krr` on PATH — its entrypoint is `python krr.py`.
echo ">> running KRR ($IMAGE) against $PROM ..."
report="$(kubectl --context "$CTX" -n observability run "krr-run-$$" \
  --rm -i --restart=Never --image="$IMAGE" \
  --overrides="{\"spec\":{\"serviceAccountName\":\"$SA\"}}" \
  --env=COLUMNS=240 --env=TERM=dumb --command -- \
  python krr.py simple --prometheus-url "$PROM" -q --formatter table)"

{
  echo "# KRR rightsizing report (task 11)"
  echo
  echo "Captured by \`bash scripts/krr.sh\` — Robusta KRR ($IMAGE) reading the"
  echo "existing Prometheus. Laptop-scale, synthetic-priced workloads → recommendations"
  echo "are directional. Regenerate anytime with \`bash scripts/krr.sh\`."
  echo
  echo '```'
  echo "$report"
  echo '```'
} > "$OUT"

echo ">> wrote $OUT"
