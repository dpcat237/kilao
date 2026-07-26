#!/usr/bin/env bash
# Install the local toolchain (kind, kubectl, helm, helmfile) for kilao.
# The ONE place OS-specific package installs live — macOS (brew) vs Ubuntu 26.04.
# The kind config, helmfile.yaml, and all manifests are identical across OSes.
# Ubuntu 26.04 parity is exercised/tested end-to-end in task 19; this script is
# the seam that task uses.
set -euo pipefail

# Pinned versions for the Linux binary installs (keep in step with deploy/helmfile.yaml
# expectations). macOS uses brew's current stable.
HELMFILE_VERSION="${HELMFILE_VERSION:-0.171.0}"
CLOUD_PROVIDER_KIND_VERSION="${CLOUD_PROVIDER_KIND_VERSION:-0.11.1}"
KUBECTL_COST_VERSION="${KUBECTL_COST_VERSION:-0.6.6}"
# Cloud graduation CLIs (task 18) — cloud-only; the local kind flow never needs these.
TERRAFORM_VERSION="${TERRAFORM_VERSION:-1.9.8}"
EKSCTL_VERSION="${EKSCTL_VERSION:-0.199.0}"
# Go toolchain (task 19, Ubuntu only) — pinned to match GOVULN_TOOLCHAIN in the Makefile
# and every module's go.mod. macOS assumes Go is already installed by the developer.
GO_VERSION="${GO_VERSION:-1.26.5}"
BIN_DIR="${BIN_DIR:-/usr/local/bin}"

need() { command -v "$1" >/dev/null 2>&1; }

arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo amd64 ;;
    aarch64|arm64) echo arm64 ;;
    *) echo "unsupported arch: $(uname -m)" >&2; exit 1 ;;
  esac
}

# kubectl-cost (task 10): OpenCost allocation CLI (`kubectl cost ...`). OS-agnostic —
# prefer the krew plugin, else fetch the pinned kubecost/kubectl-cost release binary.
install_kubectl_cost() {
  need kubectl-cost && return 0
  if kubectl krew version >/dev/null 2>&1; then
    echo ">> kubectl krew install cost"
    kubectl krew install cost || true
    need kubectl-cost && return 0
  fi
  local os a
  case "$(uname -s)" in Darwin) os=darwin ;; Linux) os=linux ;; *) return 0 ;; esac
  a="$(arch)"
  echo ">> installing kubectl-cost ${KUBECTL_COST_VERSION} ($os-$a)"
  curl -fsSLo /tmp/kubectl-cost \
    "https://github.com/kubecost/kubectl-cost/releases/download/v${KUBECTL_COST_VERSION}/kubectl-cost-${os}-${a}"
  sudo install -m 0755 /tmp/kubectl-cost "${BIN_DIR}/kubectl-cost"
}

install_macos() {
  need brew || { echo "Homebrew required on macOS: https://brew.sh"; exit 1; }
  local pkgs=()
  need kind                || pkgs+=(kind)
  need kubectl             || pkgs+=(kubectl)
  need helm                || pkgs+=(helm)
  need helmfile            || pkgs+=(helmfile)
  need cloud-provider-kind || pkgs+=(cloud-provider-kind)  # local LoadBalancer for kind (task 9, `make lb`)
  need ko                  || pkgs+=(ko)                    # builds the Karpenter kwok image into kind (task 12)
  if [ ${#pkgs[@]} -gt 0 ]; then echo ">> brew install ${pkgs[*]}"; brew install "${pkgs[@]}"; fi
  install_kubectl_cost   # OpenCost allocation CLI (task 10) — krew plugin or release binary
  install_cloud_clis_macos  # cloud graduation CLIs (task 18)
}

# Cloud graduation CLIs (task 18): terraform (HashiCorp tap — BUSL formula left homebrew-core),
# awscli, eksctl, tflint, gcloud (cask). Cloud-only; guarded so a local-only dev can skip them.
install_cloud_clis_macos() {
  need terraform || { echo ">> brew install hashicorp/tap/terraform"; brew tap hashicorp/tap >/dev/null 2>&1 || true; brew install hashicorp/tap/terraform; }
  local cloudpkgs=()
  need aws    || cloudpkgs+=(awscli)
  need eksctl || cloudpkgs+=(eksctl)
  need tflint || cloudpkgs+=(tflint)
  if [ ${#cloudpkgs[@]} -gt 0 ]; then echo ">> brew install ${cloudpkgs[*]}"; brew install "${cloudpkgs[@]}"; fi
  need gcloud || { echo ">> brew install --cask google-cloud-sdk"; brew install --cask google-cloud-sdk || echo "   (install gcloud manually if the cask is unavailable)"; }
}

# Ubuntu 26.04 — arch-aware binary installs (no reliance on distro apt repos, which
# lag for these tools). Requires curl + sudo.
install_ubuntu() {
  local a; a="$(arch)"
  need curl || { sudo apt-get update -y && sudo apt-get install -y curl; }

  if ! need kubectl; then
    echo ">> installing kubectl ($a)"
    local kver; kver="$(curl -fsSL https://dl.k8s.io/release/stable.txt)"
    curl -fsSLo /tmp/kubectl "https://dl.k8s.io/release/${kver}/bin/linux/${a}/kubectl"
    sudo install -m 0755 /tmp/kubectl "${BIN_DIR}/kubectl"
  fi

  if ! need kind; then
    echo ">> installing kind ($a)"
    curl -fsSLo /tmp/kind "https://kind.sigs.k8s.io/dl/latest/kind-linux-${a}"
    sudo install -m 0755 /tmp/kind "${BIN_DIR}/kind"
  fi

  if ! need helm; then
    echo ">> installing helm"
    curl -fsSL https://raw.githubusercontent.com/helm/helm/main/scripts/get-helm-3 | bash
  fi

  if ! need helmfile; then
    echo ">> installing helmfile ${HELMFILE_VERSION} ($a)"
    curl -fsSLo /tmp/helmfile.tgz \
      "https://github.com/helmfile/helmfile/releases/download/v${HELMFILE_VERSION}/helmfile_${HELMFILE_VERSION}_linux_${a}.tar.gz"
    tar -xzf /tmp/helmfile.tgz -C /tmp helmfile
    sudo install -m 0755 /tmp/helmfile "${BIN_DIR}/helmfile"
    # helmfile drives helm plugins (diff) on first apply; ensure it's initialised.
    helm plugin list 2>/dev/null | grep -q diff || helm plugin install https://github.com/databus23/helm-diff || true
  fi

  # Docker (task 19): the container engine kind's nodes run in. Guard on the PACKAGE,
  # not the CLI — a stray Docker CLI (e.g. from an unrelated snap install) can satisfy
  # `need docker` with no daemon and no docker.io package, which would then break the
  # `systemctl enable --now docker` call below (no docker.service unit to enable).
  # docker-buildx is required too: the service Dockerfiles use BuildKit's
  # `--mount=type=cache` syntax, which the legacy (non-BuildKit) builder in plain
  # docker.io rejects with "the --mount option requires BuildKit" — reproduced live
  # on this host's first `make deploy` run before this package was added.
  if ! dpkg -s docker.io >/dev/null 2>&1 || ! dpkg -s docker-buildx >/dev/null 2>&1; then
    echo ">> installing docker.io + docker-buildx"
    sudo apt-get update -y && sudo apt-get install -y docker.io docker-buildx
  fi
  sudo systemctl enable --now docker
  if ! id -nG "$(whoami)" | grep -qw docker; then
    echo ">> adding $(whoami) to the docker group"
    sudo usermod -aG docker "$(whoami)"
    echo "   NOTE: log out/in (or run 'newgrp docker') for this to take effect in your current shell."
    echo "   NOTE: docker-group membership is root-equivalent — a well-known Docker caveat."
  fi

  # Go toolchain (task 19): needed to build the services and for the go-install paths
  # below (cloud-provider-kind, ko). Skip if a recent-enough Go is already present.
  if ! go version 2>/dev/null | grep -q 'go1\.\(2[6-9]\|[3-9][0-9]\)'; then
    echo ">> installing go ${GO_VERSION} ($a)"
    curl -fsSLo /tmp/go.tgz "https://go.dev/dl/go${GO_VERSION}.linux-${a}.tar.gz"
    sudo rm -rf /usr/local/go
    sudo tar -C /usr/local -xzf /tmp/go.tgz
    if [ ! -f /etc/profile.d/go.sh ]; then
      echo 'export PATH=$PATH:/usr/local/go/bin' | sudo tee /etc/profile.d/go.sh >/dev/null
    fi
    export PATH="$PATH:/usr/local/go/bin"
  fi

  # cloud-provider-kind — local LoadBalancer for kind (task 9, `make lb`). Prefer
  # `go install` when Go is present; otherwise fetch the pinned release binary.
  if ! need cloud-provider-kind; then
    if need go; then
      echo ">> go install cloud-provider-kind"
      go install sigs.k8s.io/cloud-provider-kind@latest
      echo "   (ensure \$(go env GOPATH)/bin is on PATH)"
    else
      echo ">> installing cloud-provider-kind ${CLOUD_PROVIDER_KIND_VERSION} ($a)"
      curl -fsSLo /tmp/cpk.tgz \
        "https://github.com/kubernetes-sigs/cloud-provider-kind/releases/download/v${CLOUD_PROVIDER_KIND_VERSION}/cloud-provider-kind_${CLOUD_PROVIDER_KIND_VERSION}_linux_${a}.tar.gz"
      tar -xzf /tmp/cpk.tgz -C /tmp cloud-provider-kind
      sudo install -m 0755 /tmp/cloud-provider-kind "${BIN_DIR}/cloud-provider-kind"
    fi
  fi

  install_kubectl_cost   # OpenCost allocation CLI (task 10) — krew plugin or release binary

  # ko (task 12): builds the Karpenter kwok controller image into kind.
  if ! need ko; then
    if need go; then echo ">> go install ko"; go install github.com/google/ko@latest; echo "   (ensure \$(go env GOPATH)/bin is on PATH)";
    else echo ">> WARN: install 'ko' (github.com/google/ko) — needed by 'make karpenter-kwok'"; fi
  fi

  # Cloud graduation CLIs (task 18) — cloud-only. terraform/eksctl pinned binaries; tflint via its
  # install script; aws/gcloud left as a documented manual step (large vendor installers).
  if ! need terraform; then
    need unzip || { sudo apt-get update -y && sudo apt-get install -y unzip; }
    echo ">> installing terraform ${TERRAFORM_VERSION} ($a)"
    curl -fsSLo /tmp/terraform.zip "https://releases.hashicorp.com/terraform/${TERRAFORM_VERSION}/terraform_${TERRAFORM_VERSION}_linux_${a}.zip"
    unzip -o /tmp/terraform.zip -d /tmp >/dev/null && sudo install -m 0755 /tmp/terraform "${BIN_DIR}/terraform"
  fi
  if ! need tflint; then
    echo ">> installing tflint"
    curl -fsSL https://raw.githubusercontent.com/terraform-linters/tflint/master/install_linux.sh | bash
  fi
  if ! need eksctl; then
    echo ">> installing eksctl ${EKSCTL_VERSION} ($a)"
    curl -fsSLo /tmp/eksctl.tgz "https://github.com/eksctl-io/eksctl/releases/download/v${EKSCTL_VERSION}/eksctl_Linux_${a}.tar.gz"
    tar -xzf /tmp/eksctl.tgz -C /tmp eksctl && sudo install -m 0755 /tmp/eksctl "${BIN_DIR}/eksctl"
  fi
  need aws    || echo ">> WARN: install AWS CLI v2 — https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html"
  need gcloud || echo ">> WARN: install Google Cloud SDK — https://cloud.google.com/sdk/docs/install"

  echo ">> NOTE: the full observability stack (task 5) needs a lot of RAM. On macOS set Docker"
  echo "         Desktop memory to >=16 GiB; on Ubuntu the engine uses host RAM directly, so run"
  echo "         on a host with >=16 GiB (an 8 GiB host is too small for LGTM + Jaeger + kind)."
}

case "$(uname -s)" in
  Darwin) install_macos ;;
  Linux)  install_ubuntu ;;
  *) echo "unsupported OS: $(uname -s)"; exit 1 ;;
esac

echo ">> toolchain status:"
for t in docker go kind kubectl helm helmfile cloud-provider-kind kubectl-cost ko terraform tflint eksctl aws gcloud; do printf "   %-20s %s\n" "$t" "$(command -v "$t" || echo MISSING)"; done
