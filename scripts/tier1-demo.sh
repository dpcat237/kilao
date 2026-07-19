#!/usr/bin/env bash
#
# tier1-demo.sh — drive the task-15 Tier-1 pattern demos on the local kind cluster.
#
#   argocd      R2/R3: confirm the demo app is Synced/Healthy, drift it with
#               `kubectl scale`, and watch ArgoCD self-heal it back to the
#               Git-declared replica count.
#   eso         R4/R5: show the ESO-materialised target Secret, patch the source
#               Secret, and watch the target re-sync within refreshInterval.
#   resilience  R6/R7: enable the order-svc injected fault, POST /orders enough
#               times to trip the gateway circuit breaker (fast-fail 503s), then
#               point at the Jaeger retry spans + circuit_open span event.
#
# Cross-platform (bash + kubectl + curl). No OS-specific commands.
set -euo pipefail

CTX="${KUBE_CONTEXT:-kind-kilao}"
NS="${TIER1_NS:-kilao}"
ARGOCD_NS="${ARGOCD_NS:-argocd}"
DEMO_NS="${DEMO_NS:-demo}"

log()  { printf '\n\033[1;36m>> %s\033[0m\n' "$*"; }
kc()   { kubectl --context "$CTX" "$@"; }

# port_forward <ns/svc> <local:remote> — background port-forward, prints its PID.
port_forward() {
  kc -n "${1%%/*}" port-forward "svc/${1##*/}" "$2" >/dev/null 2>&1 &
  echo $!
}

demo_argocd() {
  log "ArgoCD pods"
  kc -n "$ARGOCD_NS" get pods

  log "demo-app Application status (Synced/Healthy expected)"
  kc -n "$ARGOCD_NS" get application demo-app \
    -o custom-columns='NAME:.metadata.name,SYNC:.status.sync.status,HEALTH:.status.health.status' || true

  log "current demo-app replicas (Git declares 1)"
  kc -n "$DEMO_NS" get deploy demo-app -o jsonpath='{.spec.replicas}'; echo

  log "R3: drift the demo app — kubectl scale deploy/demo-app --replicas=3"
  kc -n "$DEMO_NS" scale deploy/demo-app --replicas=3

  log "watch ArgoCD self-heal the replica count back to 1 (may take a sync cycle)"
  echo "   kubectl -n $DEMO_NS get deploy demo-app -w"
  echo "   (the argocd-apps Application has syncPolicy.automated.selfHeal: true)"

  log "ArgoCD admin password + UI:"
  echo "   kubectl -n $ARGOCD_NS get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d"
  echo "   kubectl -n $ARGOCD_NS port-forward svc/argocd-server 8080:443   # then https://localhost:8080 (user: admin)"
}

demo_eso() {
  log "ESO pods"
  kc -n external-secrets get pods

  log "SecretStore + ExternalSecret status"
  kc -n "$NS" get secretstore,externalsecret

  log "R5: materialised target Secret 'downstream-token' (key: token) — value hidden"
  kc -n "$NS" get secret downstream-token -o jsonpath='{.data.token}' >/dev/null \
    && echo "   downstream-token present (api-gateway consumes it via secretKeyRef)"

  log "R5: patch the SOURCE Secret and watch the target re-sync within refreshInterval (30s)"
  NEW="demo-value-$(date +%s)"
  kc -n "$NS" patch secret downstream-token-source \
    --type merge -p "{\"stringData\":{\"token\":\"$NEW\"}}"
  echo "   patched downstream-token-source; ESO re-syncs downstream-token shortly."
  echo "   kubectl -n $NS get externalsecret downstream-token -w"
}

demo_resilience() {
  log "R6: enable the order-svc injected fault (error mode)"
  kc -n "$NS" set env deploy/order-svc APP_FAULT_ENABLED=true APP_FAULT_MODE=error
  kc -n "$NS" rollout status deploy/order-svc --timeout=120s

  log "port-forward api-gateway and POST /orders repeatedly to trip the breaker"
  PF_PID="$(port_forward "$NS/api-gateway" 8080:8080)"
  trap 'kill "$PF_PID" >/dev/null 2>&1 || true' EXIT
  sleep 2

  for i in $(seq 1 8); do
    code="$(curl -s -o /dev/null -w '%{http_code}' -X POST localhost:8080/orders \
      -H 'Content-Type: application/json' \
      -d '{"customer_id":"cust_demo","amount_cents":4200}' || echo 000)"
    printf '   request %s -> HTTP %s\n' "$i" "$code"
  done
  echo "   Early requests fail while retries are attempted; once the breaker OPENS"
  echo "   the gateway fast-fails 503 WITHOUT calling order-svc (circuit_open)."

  log "R7: inspect the trace in Jaeger"
  echo "   kubectl -n observability port-forward svc/jaeger-query 16686:16686"
  echo "   Open http://localhost:16686, service=api-gateway — look for repeated"
  echo "   downstream order-svc retry spans and the 'circuit_open' span event."

  log "caveat: retrying a WRITE (CreateOrder) can amplify side effects. Safe here"
  echo "   only because the order-svc 'error' fault returns BEFORE any side effect."

  log "disable the fault again when done:"
  echo "   kubectl -n $NS set env deploy/order-svc APP_FAULT_ENABLED=false"
}

main() {
  case "${1:-}" in
    argocd)     demo_argocd ;;
    eso)        demo_eso ;;
    resilience) demo_resilience ;;
    *)
      echo "usage: $0 {argocd|eso|resilience}" >&2
      exit 2
      ;;
  esac
}

main "$@"
