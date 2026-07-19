#!/usr/bin/env bash
# Demonstrate Kubernetes IN-PLACE pod resize (GA in v1.35): change a running
# container's CPU request via the `resize` subresource WITHOUT a restart.
# The observable delta is the CPU request 25m->50m (the api-gateway limit is
# already 250m, so it's unchanged). resizePolicy defaults to NotRequired, so a
# CPU resize never restarts the container. See docs/rightsizing.md.
# OS-agnostic (macOS + Ubuntu).
set -euo pipefail

CTX="${KUBE_CONTEXT:-kind-kilao}"
NS="${RESIZE_NS:-kilao}"
DEPLOY="${RESIZE_DEPLOY:-api-gateway}"
CPU="${RESIZE_CPU:-50m}"

POD="$(kubectl --context "$CTX" -n "$NS" get pod -l app.kubernetes.io/name="$DEPLOY" \
  -o jsonpath='{.items[0].metadata.name}')"
[ -n "$POD" ] || { echo "no pod for $DEPLOY in $NS" >&2; exit 1; }

before_rc="$(kubectl --context "$CTX" -n "$NS" get pod "$POD" \
  -o jsonpath='{.status.containerStatuses[0].restartCount}')"
before_cpu="$(kubectl --context "$CTX" -n "$NS" get pod "$POD" \
  -o jsonpath='{.spec.containers[0].resources.requests.cpu}')"
echo ">> $POD BEFORE: cpu-request=$before_cpu restartCount=$before_rc"

echo ">> in-place resize: cpu request -> $CPU (subresource=resize)"
patch='{"spec":{"containers":[{"name":"'"$DEPLOY"'","resources":{"requests":{"cpu":"'"$CPU"'"},"limits":{"cpu":"250m"}}}]}}'
kubectl --context "$CTX" -n "$NS" patch pod "$POD" --subresource resize -p "$patch"

after_rc="$(kubectl --context "$CTX" -n "$NS" get pod "$POD" \
  -o jsonpath='{.status.containerStatuses[0].restartCount}')"
after_cpu="$(kubectl --context "$CTX" -n "$NS" get pod "$POD" \
  -o jsonpath='{.status.containerStatuses[0].resources.requests.cpu}')"
echo ">> $POD AFTER:  cpu-request=$after_cpu restartCount=$after_rc"

if [ "$before_rc" != "$after_rc" ]; then
  echo "FAIL: restartCount changed ($before_rc -> $after_rc) — resize was NOT in place." >&2
  exit 1
fi
echo ">> OK: resized in place, no restart (restartCount unchanged at $after_rc)."
