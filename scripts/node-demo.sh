#!/usr/bin/env bash
# Demonstrate Karpenter node provisioning + consolidation against KWOK-simulated
# nodes (task 12). Real app pods stay on the real kind nodes; the demo pods are
# forced OFF the real workers (taint) so Karpenter must provision KWOK nodes for
# them. OS-agnostic (macOS + Ubuntu).
set -euo pipefail

CTX="${KUBE_CONTEXT:-kind-kilao}"
NS="${NODE_DEMO_NS:-node-demo}"
REPLICAS="${NODE_DEMO_REPLICAS:-6}"
TAINT="CriticalAddonsOnly=true:NoSchedule"

k() { kubectl --context "$CTX" "$@"; }
# Real worker nodes only (exclude control-plane AND any Karpenter/KWOK nodes).
workers() { k get nodes -l '!node-role.kubernetes.io/control-plane,!karpenter.sh/nodepool' -o jsonpath='{.items[*].metadata.name}'; }

case "${1:-status}" in
  provision)
    echo ">> tainting real worker nodes ($TAINT) so demo pods can't land on them"
    for n in $(workers); do k taint nodes "$n" "$TAINT" --overwrite; done
    echo ">> nodes BEFORE:"; k get nodes
    k create namespace "$NS" --dry-run=client -o yaml | k apply -f - >/dev/null
    # Demo workload: tolerates the KWOK-provisioned nodes (Karpenter taints new
    # nodes with the NodePool's startup taints; a broad toleration lets these pods
    # bind once Karpenter provisions capacity). Modest requests x REPLICAS.
    cat <<EOF | k apply -f -
apiVersion: apps/v1
kind: Deployment
metadata:
  name: node-demo
  namespace: $NS
  labels:
    app.kubernetes.io/name: node-demo
    app.kubernetes.io/component: node-optimization
    app.kubernetes.io/part-of: kilao
spec:
  replicas: $REPLICAS
  selector:
    matchLabels: { app.kubernetes.io/name: node-demo }
  template:
    metadata:
      labels: { app.kubernetes.io/name: node-demo }
    spec:
      # Tolerate ONLY the KWOK fake-node taint — deliberately NOT the real-worker
      # CriticalAddonsOnly taint, so these pods can't run on real nodes and force
      # Karpenter to provision KWOK nodes.
      tolerations:
        - key: kwok.x-k8s.io/node
          operator: Exists
      containers:
        - name: pause
          image: registry.k8s.io/pause:3.10
          resources:
            requests: { cpu: 500m, memory: 256Mi }
EOF
    echo ">> created $REPLICAS pending pods. Karpenter should provision KWOK nodes."
    echo ">> watch: kubectl get nodes -w   |   kubectl -n kube-system logs -l app.kubernetes.io/name=karpenter -f"
    ;;
  consolidate)
    echo ">> deleting the demo workload -> Karpenter consolidates/terminates KWOK nodes"
    k delete namespace "$NS" --ignore-not-found
    echo ">> removing the CriticalAddonsOnly taint from real workers"
    for n in $(workers); do k taint nodes "$n" "CriticalAddonsOnly-" 2>/dev/null || true; done
    echo ">> nodes AFTER (KWOK nodes should drain out per consolidateAfter):"; k get nodes
    ;;
  status)
    k get nodes -o wide; echo ">> node count: $(k get nodes --no-headers | wc -l | tr -d ' ')" ;;
  *)
    echo "usage: $0 [provision|consolidate|status]" >&2; exit 1 ;;
esac
