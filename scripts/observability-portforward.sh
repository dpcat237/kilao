#!/usr/bin/env bash
# Port-forward the observability UIs from the kilao cluster. OS-agnostic (macOS + Ubuntu).
# External ingress is task 9; this is the local-access helper.
#   Grafana    → http://localhost:3000   (admin / admin)
#   Jaeger     → http://localhost:16686
#   Prometheus → http://localhost:9090
set -euo pipefail
CTX="${KUBE_CONTEXT:-kind-kilao}"
NS=observability

kubectl --context "$CTX" -n "$NS" port-forward svc/kube-prometheus-stack-grafana 3000:80 >/dev/null 2>&1 &
kubectl --context "$CTX" -n "$NS" port-forward svc/jaeger 16686:16686 >/dev/null 2>&1 &
kubectl --context "$CTX" -n "$NS" port-forward svc/kube-prometheus-stack-prometheus 9090:9090 >/dev/null 2>&1 &

echo "Grafana    → http://localhost:3000   (admin / admin)"
echo "Jaeger     → http://localhost:16686"
echo "Prometheus → http://localhost:9090"
echo "Ctrl-C to stop."
wait
