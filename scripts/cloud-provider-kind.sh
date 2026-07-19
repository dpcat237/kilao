#!/usr/bin/env bash
# Run cloud-provider-kind so Traefik's `Service type=LoadBalancer` gets a real
# external IP on the local kind cluster (without it, the Service stays <pending>).
#
# This is a LONG-RUNNING foreground process — keep it running in its own terminal
# while you use the LoadBalancer (Ctrl-C to stop). It is deliberately NOT part of
# `make up`/`make platform` (those are one-shot provisioning steps).
#
# OS difference (the one place it lives; see docs/ingress.md):
#   - macOS: the kind nodes run in Docker Desktop's VM (not host-routable), so we
#     run under sudo with --enable-lb-port-mapping and reach the LB via localhost.
#   - Linux: the docker bridge is routable, so it runs unprivileged and the LB
#     EXTERNAL-IP is reachable directly.
set -euo pipefail

if ! command -v cloud-provider-kind >/dev/null 2>&1; then
  echo "cloud-provider-kind not found on PATH — install it with 'make bootstrap'." >&2
  exit 1
fi

case "$(uname -s)" in
  Darwin)
    echo ">> cloud-provider-kind (macOS): sudo + --enable-lb-port-mapping (reach the LB via localhost)"
    exec sudo cloud-provider-kind --enable-lb-port-mapping
    ;;
  Linux)
    echo ">> cloud-provider-kind (Linux): unprivileged; LB EXTERNAL-IP is reachable directly"
    exec cloud-provider-kind
    ;;
  *)
    echo "unsupported OS: $(uname -s)" >&2
    exit 1
    ;;
esac
