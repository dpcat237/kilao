#!/usr/bin/env bash
#
# serverless-demo.sh — drive the task-14 Knative demos on the local kind cluster.
#
#   rest    R2: call the echo ksvc, watch it cold-start 0 -> 1 and idle back to 0
#   event   R4: POST /orders via the app flow -> order-bridge -> Broker -> order-receipt
#   cost    R6: contrast the scale-to-zero echo ksvc (0 pods idle) vs the always-on twin
#   status  show the serverless objects (ksvc, broker, trigger, pods)
#
# Cross-platform (bash + kubectl + curl). Reaches ksvcs through the Kourier
# gateway (the activator wakes a scaled-to-zero Revision), using the ksvc's own
# host as the Host header.
set -euo pipefail

NS="${APP_NAMESPACE:-kilao}"
KNATIVE_NS="${KNATIVE_SERVING_NS:-knative-serving}"

log() { printf '\n\033[1;36m>> %s\033[0m\n' "$*"; }

# find_kourier prints "<namespace>/<service>" for the Kourier gateway Service.
find_kourier() {
  if kubectl -n "$KNATIVE_NS" get svc kourier >/dev/null 2>&1; then
    echo "$KNATIVE_NS/kourier"
    return
  fi
  # Fall back to a label search across namespaces.
  kubectl get svc -A -l 'app.kubernetes.io/component=net-kourier' \
    -o jsonpath='{.items[0].metadata.namespace}/{.items[0].metadata.name}' 2>/dev/null
}

# port_forward <ns/svc> <local:remote> — starts a background port-forward, prints its PID.
port_forward() {
  kubectl -n "${1%%/*}" port-forward "svc/${1##*/}" "$2" >/dev/null 2>&1 &
  echo $!
}

demo_rest() {
  local host gw pf
  host="$(kubectl -n "$NS" get ksvc echo -o jsonpath='{.status.url}' | sed -E 's#^https?://##')"
  gw="$(find_kourier)"
  [ -n "$gw" ] || { echo "kourier gateway Service not found"; exit 1; }

  log "echo ksvc host: $host (via kourier $gw)"
  log "pods before (expect 0 when idle):"
  kubectl -n "$NS" get pods -l serving.knative.dev/service=echo

  pf="$(port_forward "$gw" "8080:80")"
  trap 'kill "$pf" >/dev/null 2>&1 || true' EXIT
  sleep 3

  log "first request (cold start 0 -> 1):"
  curl -sS -H "Host: $host" http://127.0.0.1:8080/ ; echo
  curl -sS -H "Host: $host" -X POST -d '{"message":"ping"}' http://127.0.0.1:8080/echo ; echo

  log "pods after request (expect 1):"
  kubectl -n "$NS" get pods -l serving.knative.dev/service=echo
  log "wait past the ~60s stable-window, then re-run 'status' to see it idle back to 0."
}

demo_event() {
  local pf
  pf="$(port_forward "$NS/api-gateway" "8080:8080")"
  trap 'kill "$pf" >/dev/null 2>&1 || true' EXIT
  sleep 3

  log "POST /orders via the app flow (order-svc publishes order.created to NATS):"
  curl -sS -X POST -H 'content-type: application/json' \
    -d '{"customer_id":"c-demo","sku":"sku-1","quantity":1,"amount_cents":4200}' \
    http://127.0.0.1:8080/orders ; echo

  log "order-bridge forwards it to the Broker; the Trigger delivers to order-receipt."
  sleep 5
  log "order-receipt pods (cold-started by the delivery):"
  kubectl -n "$NS" get pods -l serving.knative.dev/service=order-receipt
  log "order-receipt logs (expect a recorded receipt for the order):"
  kubectl -n "$NS" logs -l serving.knative.dev/service=order-receipt --tail=20 2>/dev/null || true
  log "order-bridge logs (expect 'bridged order.created to broker'):"
  kubectl -n "$NS" logs -l app.kubernetes.io/name=order-bridge --tail=20 2>/dev/null || true
}

demo_cost() {
  log "scale-to-zero echo ksvc (0 pods when idle => ~0 allocation):"
  kubectl -n "$NS" get pods -l serving.knative.dev/service=echo
  log "always-on twin echo-alwayson (1 replica, 24/7 => pays for a pod even when idle):"
  kubectl -n "$NS" get pods -l app.kubernetes.io/name=echo-alwayson
  log "per-pod usage (kubectl top; requires metrics-server):"
  kubectl -n "$NS" top pods -l app.kubernetes.io/part-of=kilao 2>/dev/null || echo "(metrics not ready)"
  log "In OpenCost, compare the 'echo' (scale-to-zero) vs 'echo-alwayson' workloads over an idle window."
}

demo_status() {
  log "Knative Services (ksvc):"; kubectl -n "$NS" get ksvc 2>/dev/null || true
  log "Broker + Trigger:";        kubectl -n "$NS" get broker,trigger 2>/dev/null || true
  log "Serverless pods:";         kubectl -n "$NS" get pods -l app.kubernetes.io/part-of=kilao 2>/dev/null || true
}

case "${1:-status}" in
  rest)   demo_rest ;;
  event)  demo_event ;;
  cost)   demo_cost ;;
  status) demo_status ;;
  *) echo "usage: $0 {rest|event|cost|status}"; exit 1 ;;
esac
