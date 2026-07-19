#!/usr/bin/env bash
# End-to-end Phase-3 optimization loop + KEDA scale-to-zero demo (task 13).
# This script ORCHESTRATES the existing tools (KRR, in-place resize, Descheduler,
# OpenCost/kubectl-cost) over a dedicated, disposable `opt-demo` namespace — it does
# not reimplement any of them. See docs/optimization-loop.md. OS-agnostic (macOS + Ubuntu).
#
#   loop           rightsize -> in-place resize -> Descheduler re-pack -> OpenCost drop
#   scale-to-zero  show inventory-svc idled to 0, publish orders, watch it wake to >=1
#   reset          delete the opt-demo namespace (and its generated KRR report)
#   status         show the opt-demo workload + inventory-svc replicas
set -euo pipefail

CTX="${KUBE_CONTEXT:-kind-kilao}"

# --- opt-demo (the rightsizing target) ---
NS="${OPT_DEMO_NS:-opt-demo}"
DEPLOY="opt-demo"
REPLICAS="${OPT_DEMO_REPLICAS:-3}"
BIG_CPU="${OPT_BIG_CPU:-500m}"      # deliberately over-provisioned
SMALL_CPU="${OPT_SMALL_CPU:-50m}"   # the "rightsized" target
MEM="${OPT_MEM:-128Mi}"             # memory held constant (CPU is the no-restart, GA in-place axis)
KRR_OUT="${KRR_OUT:-docs/opt-demo-krr.md}"

# --- OpenCost / cost query ---
OPENCOST_NS="${OPENCOST_NAMESPACE:-observability}"
COST_WINDOW="${COST_WINDOW:-1h}"

# --- app flow (scale-to-zero trigger) ---
APP_NS="${APP_NS:-kilao}"
GW_SVC="${GW_SVC:-api-gateway}"
GW_PORT="${GW_PORT:-8080}"
LOCAL_PORT="${LOCAL_PORT:-18080}"
INV_DEPLOY="inventory-svc"
PUBLISH_N="${PUBLISH_N:-5}"

k() { kubectl --context "$CTX" "$@"; }

# Print OpenCost allocation for the opt-demo namespace (synthetic prices).
cost_opt_demo() {
  if ! command -v kubectl-cost >/dev/null 2>&1; then
    echo "   (kubectl-cost not on PATH — 'make bootstrap'; skipping cost print)"
    return 0
  fi
  kubectl cost namespace \
    --context "$CTX" --opencost -N "$OPENCOST_NS" --service-port 9003 \
    --window "$COST_WINDOW" --show-cpu --show-memory --historical 2>/dev/null \
    | awk -v ns="$NS" 'NR==1 || $0 ~ ns' \
    || echo "   (no allocation rows yet for $NS — allow OpenCost a scrape cycle)"
}

# Idempotently create the deliberately over-provisioned demo workload.
setup_opt_demo() {
  echo ">> creating over-provisioned '$DEPLOY' ($REPLICAS x cpu=$BIG_CPU) in namespace '$NS'"
  k create namespace "$NS" --dry-run=client -o yaml | k apply -f - >/dev/null
  cat <<EOF | k apply -f - >/dev/null
apiVersion: apps/v1
kind: Deployment
metadata:
  name: $DEPLOY
  namespace: $NS
  labels:
    app.kubernetes.io/name: $DEPLOY
    app.kubernetes.io/component: optimization-demo
    app.kubernetes.io/part-of: kilao
spec:
  replicas: $REPLICAS
  selector:
    matchLabels: { app.kubernetes.io/name: $DEPLOY }
  template:
    metadata:
      labels: { app.kubernetes.io/name: $DEPLOY }
    spec:
      containers:
        - name: $DEPLOY
          image: registry.k8s.io/pause:3.10
          resources:
            requests: { cpu: $BIG_CPU, memory: $MEM }
            limits: { cpu: $BIG_CPU, memory: $MEM }
EOF
  k -n "$NS" rollout status deploy/"$DEPLOY" --timeout=120s
}

cmd_loop() {
  setup_opt_demo

  echo
  echo "== [1/4] OpenCost allocation BEFORE (window=$COST_WINDOW, synthetic prices) =="
  cost_opt_demo

  echo
  echo "== [2/4] rightsizing recommendation (KRR) =="
  if [ "${SKIP_KRR:-0}" = "1" ]; then
    echo "   SKIP_KRR=1 — skipping the KRR scan; opt-demo is over-provisioned at cpu=$BIG_CPU, rightsize -> $SMALL_CPU"
  else
    echo "   running scripts/krr.sh -> $KRR_OUT (whole-cluster scan; opt-demo appears once it has Prometheus samples)"
    OUT="$KRR_OUT" bash scripts/krr.sh || echo "   (KRR scan unavailable — proceeding with the known over-provisioning cpu=$BIG_CPU -> $SMALL_CPU)"
  fi

  echo
  echo "== [3/4] apply the rec =="
  echo "-- 3a: in-place CPU down-resize ($BIG_CPU -> $SMALL_CPU) on the LIVE pods, no restart --"
  for pod in $(k -n "$NS" get pods -l app.kubernetes.io/name="$DEPLOY" -o jsonpath='{.items[*].metadata.name}'); do
    before_rc="$(k -n "$NS" get pod "$pod" -o jsonpath='{.status.containerStatuses[0].restartCount}')"
    k -n "$NS" patch pod "$pod" --subresource resize \
      -p "{\"spec\":{\"containers\":[{\"name\":\"$DEPLOY\",\"resources\":{\"requests\":{\"cpu\":\"$SMALL_CPU\"},\"limits\":{\"cpu\":\"$SMALL_CPU\"}}}]}}" >/dev/null
    after_rc="$(k -n "$NS" get pod "$pod" -o jsonpath='{.status.containerStatuses[0].restartCount}')"
    if [ "$before_rc" != "$after_rc" ]; then
      echo "   WARN: $pod restarted ($before_rc -> $after_rc) — resize was not in place" >&2
    else
      echo "   $pod resized in place (restartCount unchanged at $after_rc)"
    fi
  done
  echo "-- 3b: persist the rec to the Deployment spec (rolling update) --"
  # In-place resize touches only the running pods, NOT the Deployment's desired state.
  # Any pod recreation (a Descheduler eviction below, an HPA scale-up, a node drain)
  # would otherwise revert to the over-provisioned template. Persisting makes the
  # rightsize durable so the cost drop survives step 4.
  k -n "$NS" set resources deploy/"$DEPLOY" --requests=cpu="$SMALL_CPU" --limits=cpu="$SMALL_CPU" >/dev/null
  k -n "$NS" rollout status deploy/"$DEPLOY" --timeout=120s

  echo
  echo "== [4/4] Descheduler re-pack (HighNodeUtilization) =="
  k -n kube-system create job --from=cronjob/descheduler "opt-loop-descheduler-$$" >/dev/null \
    && echo "   descheduler job created; logs: kubectl -n kube-system logs -l app.kubernetes.io/name=descheduler -f"

  echo
  echo "== OpenCost allocation AFTER (allow a scrape cycle for the drop to register) =="
  cost_opt_demo
  echo
  echo ">> Loop complete. The allocation drop comes from the CPU rightsize (lower requests)."
  echo ">> The Descheduler re-pack changes node placement (node-level cost) — only meaningful"
  echo ">> with a real node autoscaler (Karpenter/cloud). See docs/optimization-loop.md. Reset: $0 reset"
}

cmd_scale_to_zero() {
  echo ">> inventory-svc replicas now (expect 0/0 when the JetStream queue is idle):"
  k -n "$APP_NS" get deploy "$INV_DEPLOY"

  echo ">> port-forwarding svc/$GW_SVC $LOCAL_PORT:$GW_PORT (background)"
  k -n "$APP_NS" port-forward "svc/$GW_SVC" "$LOCAL_PORT:$GW_PORT" >/dev/null 2>&1 &
  local pf=$!
  # shellcheck disable=SC2064
  trap "kill $pf 2>/dev/null || true" EXIT

  # Wait for the tunnel: any HTTP response (even 404) means the port-forward is up.
  # No -f, so a non-2xx still counts as "connected"; only connection-refused fails.
  for _ in $(seq 1 20); do
    if curl -sS -o /dev/null "http://localhost:$LOCAL_PORT/" 2>/dev/null; then break; fi
    sleep 0.5
  done

  echo ">> publishing $PUBLISH_N order.created events via the real app flow (POST /orders)"
  for i in $(seq 1 "$PUBLISH_N"); do
    curl -fsS -o /dev/null -w "   order $i -> HTTP %{http_code}\n" \
      -X POST "http://localhost:$LOCAL_PORT/orders" \
      -H 'Content-Type: application/json' \
      -d "{\"customer_id\":\"opt-demo-$i\",\"sku\":\"SKU-1\",\"quantity\":1,\"amount_cents\":1999}" \
      || echo "   order $i -> publish failed (is the 5-service flow up? make deploy)"
  done

  kill "$pf" 2>/dev/null || true
  trap - EXIT

  echo ">> watching inventory-svc scale up from 0 (KEDA reacts to JetStream lag)..."
  for _ in $(seq 1 30); do
    ready="$(k -n "$APP_NS" get deploy "$INV_DEPLOY" -o jsonpath='{.status.replicas}' 2>/dev/null || echo 0)"
    [ -n "$ready" ] && [ "$ready" -ge 1 ] 2>/dev/null && { echo ">> inventory-svc scaled to $ready replica(s)."; break; }
    sleep 2
  done
  k -n "$APP_NS" get deploy "$INV_DEPLOY"
  echo ">> it drains the backlog and acks (verify the trace in Jaeger). It idles back to 0 after cooldown."
}

cmd_reset() {
  echo ">> deleting namespace '$NS'"
  k delete namespace "$NS" --ignore-not-found
  [ -f "$KRR_OUT" ] && rm -f "$KRR_OUT" && echo ">> removed $KRR_OUT"
  echo ">> reset complete."
}

cmd_status() {
  echo "== opt-demo workload =="
  k -n "$NS" get deploy,pods 2>/dev/null || echo "   (namespace $NS not present)"
  echo "== inventory-svc (KEDA scale target) =="
  k -n "$APP_NS" get deploy "$INV_DEPLOY" 2>/dev/null || echo "   (inventory-svc not present)"
  k -n "$APP_NS" get scaledobject inventory-svc 2>/dev/null || true
}

case "${1:-help}" in
  loop)          cmd_loop ;;
  scale-to-zero) cmd_scale_to_zero ;;
  reset)         cmd_reset ;;
  status)        cmd_status ;;
  *) echo "usage: $0 [loop|scale-to-zero|reset|status]" >&2; exit 1 ;;
esac
