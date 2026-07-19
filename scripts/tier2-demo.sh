#!/usr/bin/env bash
#
# tier2-demo.sh — drive the Tier-2 application-resilience pattern demos on the
# local kind cluster.
#
#   saga       Saga orchestration: POST /orders returns 202 + an order id, the
#              order-svc coordinator drives inventory + payment asynchronously,
#              and GET /orders/{id} settles to CONFIRMED (happy path). Then flip
#              the payment-svc fault so a payment failure compensates the saga
#              back to CANCELLED.
#   outbox     Transactional-outbox crash-safety: enable APP_OUTBOX_FAULT on
#              order-svc so the relay stops publishing, POST /orders (rows queue
#              in the outbox), then restart with the fault OFF and watch the relay
#              republish the backlog — no event is lost across a crash.
#   ratelimit  Gateway rate limiting: flood POST /orders past the token bucket
#              (APP_RATE_LIMIT_RPS / APP_RATE_LIMIT_BURST) and observe HTTP 429
#              Too Many Requests. Probes (/healthz) stay exempt.
#
# Cross-platform (bash + kubectl + curl). No OS-specific commands (no BSD sed).
set -euo pipefail

CTX="${KUBE_CONTEXT:-kind-kilao}"
NS="${TIER2_NS:-kilao}"
GW_PORT="${GW_PORT:-8080}"

log() { printf '\n\033[1;36m>> %s\033[0m\n' "$*"; }
kc()  { kubectl --context "$CTX" "$@"; }

# port_forward_gw — background port-forward to api-gateway; registers cleanup.
port_forward_gw() {
  kc -n "$NS" port-forward "svc/api-gateway" "${GW_PORT}:8080" >/dev/null 2>&1 &
  PF_PID=$!
  trap 'kill "$PF_PID" >/dev/null 2>&1 || true' EXIT
  # Best-effort readiness wait: poll /healthz instead of sleeping blindly.
  for _ in $(seq 1 20); do
    if curl -sf "localhost:${GW_PORT}/healthz" >/dev/null 2>&1; then break; fi
    sleep 0.5
  done
}

# post_order — POST /orders, echo the JSON body (contains order_id + status).
post_order() {
  curl -s -X POST "localhost:${GW_PORT}/orders" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"cust_demo","sku":"sku-1","quantity":1,"amount_cents":4200}'
}

# extract_order_id <json> — pull order_id out of a JSON body without jq.
extract_order_id() {
  printf '%s' "$1" | tr ',{}' '\n\n\n' | grep '"order_id"' | head -1 |
    cut -d: -f2 | tr -d ' "'
}

demo_saga() {
  log "port-forward api-gateway :$GW_PORT"
  port_forward_gw

  log "happy path: POST /orders (expect 202 Accepted + a PENDING order id)"
  body="$(post_order)"
  echo "   response: $body"
  oid="$(extract_order_id "$body")"
  echo "   order id: ${oid:-<none>}"

  log "poll GET /orders/$oid until the saga settles (expect CONFIRMED)"
  for i in $(seq 1 15); do
    get="$(curl -s "localhost:${GW_PORT}/orders/${oid}")"
    printf '   poll %2d -> %s\n' "$i" "$get"
    case "$get" in
      *CONFIRMED*|*CANCELLED*) break ;;
    esac
    sleep 1
  done
  echo "   One trace spans the whole saga (gateway -> order-svc -> inventory/payment)."
  echo "   Jaeger: kubectl -n observability port-forward svc/jaeger-query 16686:16686"

  log "compensation: enable the payment-svc fault so payment FAILS"
  kc -n "$NS" set env deploy/payment-svc APP_FAULT_ENABLED=true APP_FAULT_MODE=fail
  kc -n "$NS" rollout status deploy/payment-svc --timeout=120s

  log "POST /orders again — payment fails, saga compensates to CANCELLED"
  body="$(post_order)"
  oid="$(extract_order_id "$body")"
  echo "   order id: ${oid:-<none>}"
  for i in $(seq 1 15); do
    get="$(curl -s "localhost:${GW_PORT}/orders/${oid}")"
    printf '   poll %2d -> %s\n' "$i" "$get"
    case "$get" in
      *CANCELLED*|*CONFIRMED*) break ;;
    esac
    sleep 1
  done

  log "disable the payment fault when done:"
  echo "   kubectl -n $NS set env deploy/payment-svc APP_FAULT_ENABLED=false"
}

demo_outbox() {
  log "enable the outbox fault: the relay stops publishing (rows queue unsent)"
  kc -n "$NS" set env deploy/order-svc APP_OUTBOX_FAULT_ENABLED=true
  kc -n "$NS" rollout status deploy/order-svc --timeout=120s

  log "port-forward api-gateway :$GW_PORT"
  port_forward_gw

  log "POST /orders a few times — the order persists but its events sit in the outbox"
  for i in $(seq 1 3); do
    body="$(post_order)"
    printf '   order %s -> %s\n' "$i" "$body"
  done
  echo "   With the relay faulted, the saga does not advance (no events published)."

  log "restart order-svc with the fault OFF — the relay republishes the backlog"
  kc -n "$NS" set env deploy/order-svc APP_OUTBOX_FAULT_ENABLED=false
  kc -n "$NS" rollout status deploy/order-svc --timeout=120s
  echo "   The queued outbox rows now publish and the sagas advance —"
  echo "   crash-safety: no event was lost across the fault window."
  echo "   watch: kubectl -n $NS logs deploy/order-svc -f"
}

demo_ratelimit() {
  log "port-forward api-gateway :$GW_PORT"
  port_forward_gw

  log "flood POST /orders to exceed the token bucket (expect a run of HTTP 429)"
  ok=0; limited=0
  for i in $(seq 1 60); do
    code="$(curl -s -o /dev/null -w '%{http_code}' -X POST "localhost:${GW_PORT}/orders" \
      -H 'Content-Type: application/json' \
      -d '{"customer_id":"cust_demo","sku":"sku-1","quantity":1,"amount_cents":4200}' || echo 000)"
    case "$code" in
      429) limited=$((limited + 1)) ;;
      *)   ok=$((ok + 1)) ;;
    esac
    printf '   request %2d -> HTTP %s\n' "$i" "$code"
  done
  echo "   accepted (non-429): $ok    throttled (429): $limited"
  echo "   Tune the bucket via APP_RATE_LIMIT_RPS / APP_RATE_LIMIT_BURST."

  log "probes stay exempt even under the flood:"
  code="$(curl -s -o /dev/null -w '%{http_code}' "localhost:${GW_PORT}/healthz" || echo 000)"
  echo "   GET /healthz -> HTTP $code (never rate-limited)"
}

main() {
  case "${1:-}" in
    saga)      demo_saga ;;
    outbox)    demo_outbox ;;
    ratelimit) demo_ratelimit ;;
    *)
      echo "usage: $0 {saga|outbox|ratelimit}" >&2
      exit 2
      ;;
  esac
}

main "$@"
