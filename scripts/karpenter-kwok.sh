#!/usr/bin/env bash
# Build + apply the REAL upstream Karpenter controller against KWOK-simulated
# nodes on the local kind cluster (task 12). Karpenter's kwok provider is a
# source-build dev harness — NOT a Helm release — so it lives here behind a
# Makefile target, keeping deploy/helmfile.yaml clean.
#
# `KWOK_REPO=kind.local` makes `ko` SIDELOAD the controller image straight into
# the kind cluster (no external registry), so we use karpenter's own kind flow
# `build-with-kind` + `apply-with-kind` (the README's `make apply` is the
# external-registry / image-digest path and does NOT fit the sideload).
#
# OS-agnostic (macOS + Ubuntu). Only real VM actuation is cloud (task 18);
# locally the real controller drives simulated nodes. See docs/node-optimization.md.
set -euo pipefail

KIND_CLUSTER_NAME="${KIND_CLUSTER_NAME:-kilao}"
KARPENTER_VERSION="${KARPENTER_VERSION:-v1.14.0}"
WORK="${WORK:-.work/karpenter}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
NODEPOOL="$REPO_ROOT/deploy/karpenter-kwok/nodepool.yaml"

need() { command -v "$1" >/dev/null 2>&1; }
for t in kind kubectl ko git; do
  need "$t" || { echo "$t not found on PATH — run 'make bootstrap'." >&2; exit 1; }
done

case "${1:-apply}" in
  apply)
    # Clone the pinned karpenter tag (idempotent).
    if [ ! -d "$REPO_ROOT/$WORK/.git" ]; then
      echo ">> cloning karpenter $KARPENTER_VERSION into $WORK"
      git clone --depth 1 --branch "$KARPENTER_VERSION" \
        https://github.com/kubernetes-sigs/karpenter "$REPO_ROOT/$WORK"
    fi
    cd "$REPO_ROOT/$WORK"
    # GOWORK=off: this clone lives INSIDE the kilao repo, whose root go.work would
    # otherwise shadow karpenter's own module (go/ko can't resolve the kwok main).
    export GOWORK=off KWOK_REPO=kind.local KIND_CLUSTER_NAME KARPENTER_NAMESPACE=kube-system
    echo ">> make install-kwok (in-cluster KWOK controller via kustomize)"
    make install-kwok
    # Replicate `apply-with-kind` WITHOUT its heavyweight `verify` (codegen/lint)
    # prereq: ko-build the controller (sideloads into kind via KWOK_REPO=kind.local),
    # then helm-install the kwok chart pinned to that sideloaded image.
    echo ">> ko build kwok controller into kind"
    img="$(KO_DOCKER_REPO=kind.local ko build sigs.k8s.io/karpenter/kwok)"
    repo="${img%:*}"
    echo ">> installing Karpenter kwok chart (image $repo:latest)"
    kubectl apply -f kwok/charts/crds
    # Feature gates MUST have explicit values or the controller panics
    # ("invalid value of StaticCapacity"). The upstream HELM_OPTS sets these;
    # we mirror them + use laptop-modest controller resources.
    helm upgrade --install karpenter kwok/charts --namespace "$KARPENTER_NAMESPACE" --skip-crds \
      --set controller.image.repository="$repo" \
      --set controller.image.tag=latest \
      --set settings.featureGates.staticCapacity=true \
      --set settings.featureGates.capacityBuffer=true \
      --set settings.featureGates.nodeRepair=true \
      --set controller.resources.requests.cpu=100m \
      --set controller.resources.requests.memory=256Mi \
      --set controller.resources.limits.cpu=1 \
      --set controller.resources.limits.memory=512Mi \
      --set-string controller.env[0].name=ENABLE_PROFILING \
      --set-string controller.env[0].value=true
    echo ">> applying NodePool + KWOKNodeClass"
    kubectl apply -f "$NODEPOOL"
    echo ">> done. watch: kubectl get nodes ; kubectl -n kube-system logs -l app.kubernetes.io/name=karpenter -f"
    ;;
  delete)
    cd "$REPO_ROOT/$WORK"
    export GOWORK=off KWOK_REPO=kind.local KIND_CLUSTER_NAME KARPENTER_NAMESPACE=kube-system
    kubectl delete -f "$NODEPOOL" --ignore-not-found || true
    make delete || true
    make uninstall-kwok || true
    ;;
  *)
    echo "usage: $0 [apply|delete]" >&2; exit 1 ;;
esac
