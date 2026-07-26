# Cross-platform parity: macOS vs Ubuntu 26.04 (task 19)

`kilao` runs on both macOS and Ubuntu 26.04 behind one OS-agnostic `make bootstrap`
entrypoint. `scripts/bootstrap.sh` dispatches on `uname -s` to `install_macos()` or
`install_ubuntu()` — every OS-specific package install lives there; the Makefile,
Helm charts, and manifests never branch on OS. This page documents what actually
differs between the two, and the gotchas discovered while adding + testing the
Ubuntu path.

## Container runtime

- **macOS:** Docker Desktop (or Colima) is assumed already installed by the
  developer — `scripts/bootstrap.sh` does not install it (no reliable
  headless/brew-installable equivalent to Docker Desktop's GUI installer).
- **Ubuntu 26.04:** `install_ubuntu()` installs Docker via the distro's own
  `docker.io` apt package, then `systemctl enable --now docker`. This is
  deliberately **not** Docker's official CE apt repo — `docker.io` needs no added
  GPG key/repo and matches the rest of the Ubuntu branch's "plain apt or pinned
  direct-binary download, no vendor repos" style.

**Gotcha — `make deploy` needs BuildKit.** The service Dockerfiles use BuildKit's
`--mount=type=cache=...` syntax to cache Go module/build caches across image
builds. Plain `docker.io` only ships the legacy (non-BuildKit) builder, so a
first `make deploy` fails with `the --mount option requires BuildKit`
(reproduced live on this host). `install_ubuntu()` also installs `docker-buildx`
(Ubuntu's own universe package, `apt-get install docker-buildx` — no extra repo)
alongside `docker.io` to close this gap; macOS's Docker Desktop/Colima ship
BuildKit by default, so this only affects Ubuntu.

**Gotcha — `docker` group needs a new session.** The bootstrap script adds the
invoking user to the `docker` group (`usermod -aG docker`) so `docker`/`kind` work
without `sudo`. That change does **not** apply to the current shell — log out/in,
or run `newgrp docker`, before continuing. (Reproduced live: `docker ps` returned
"permission denied" in the same shell that had just been added to the group.)

**Caveat.** `docker` group membership is root-equivalent — a well-known Docker
property, not specific to this bootstrap script. Treat it like local root access.

## Package manager

- **macOS:** `brew` (Homebrew) installs kind/kubectl/helm/helmfile/
  cloud-provider-kind/ko + the cloud-graduation CLIs (terraform/awscli/eksctl/
  tflint/gcloud).
- **Ubuntu 26.04:** no apt repo is added for these tools (they lag upstream badly
  on Ubuntu) — each is a pinned direct-binary download over `curl` +
  `install -m 0755`, following the existing pattern already used for
  kind/kubectl/helmfile/terraform/eksctl since task 4/18.

## Go toolchain

- **macOS:** assumed already installed (every Go developer's daily driver already
  has a toolchain) — not installed by `install_macos()`.
- **Ubuntu 26.04:** `install_ubuntu()` installs a **pinned** `go1.26.5` tarball
  from `go.dev/dl` to `/usr/local/go` (skipped if `go1.26+` is already present).
  This matches the `GOVULN_TOOLCHAIN ?= go1.26.5` pin already used by
  `make security` and every module's `go 1.26.0` in `go.mod` — deliberately not
  Ubuntu's `golang-go` apt package, which trails upstream releases.

## kwokctl discrepancy

The original task-19 acceptance wording named `kwokctl` as a prerequisite. In
practice it's unused: `scripts/karpenter-kwok.sh` (task 12) drives
`make install-kwok` — a kustomize-based in-cluster KWOK controller install cloned
from the karpenter repo — and task 12's own plan explicitly decided **not** to
install `kwokctl`. Neither `install_macos()` nor `install_ubuntu()` installs it;
this is a deliberate gap, not an oversight.

## Resource sizing

Docker Desktop on macOS runs containers inside its own dedicated VM, so the
project's historical "≥16 GiB" guidance is really a Docker-Desktop-VM figure (an
8 GiB *VM allocation* is too small for the full LGTM + Jaeger + kind stack).
Native Linux Docker has no such second VM layer — containers share host RAM
directly — so the same headroom goes further on an equivalent-RAM Ubuntu host.

**Live figure (this task's parity run):** the full stack (82 pods: observability,
ingress, data, optimization tooling, GitOps, serverless, tier-1/tier-2 services)
on a 14 GiB Ubuntu host used ~9.8 GiB RAM + ~2.2 GiB swap, leaving ~600 MiB free —
workable but tight. Treat 14 GiB as a practical floor on native Linux Docker, not
just the Docker-Desktop-VM's 16 GiB figure; more headroom avoids swapping.

## Reaching the ingress routes

The LoadBalancer-reachability difference (privileged port-mapping on macOS vs
direct `:80` on Ubuntu) is already documented in
[Ingress & local LoadBalancer](ingress.md#reaching-each-route--macos-vs-ubuntu) —
see that page rather than duplicating it here.
