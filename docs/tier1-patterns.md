# Tier-1 patterns: GitOps, External Secrets, resilience (task 15)

This runbook drives the three Tier-1 platform patterns wired in task 15:

- **GitOps** — ArgoCD reconciles a dedicated demo app from a public GitHub remote
  and auto-reverts drift (self-heal).
- **External Secrets** — the External Secrets Operator (ESO) syncs a source
  Kubernetes Secret into a target Secret that api-gateway consumes.
- **Resilience** — a timeout + retry + circuit-breaker policy behind api-gateway
  that trips under an injected order-svc fault and is visible in Jaeger.

Bring the stack up first: `make up && make platform && make deploy`.

Each demo has a `make` target that wraps `scripts/tier1-demo.sh <mode>`.

---

## 1. GitOps — ArgoCD (R2/R3)

`make argocd-demo`  (→ `scripts/tier1-demo.sh argocd`)

ArgoCD installs as the pinned `argo/argo-cd` Helmfile release (ns `argocd`). The
`argocd-apps` chart declares one `Application` (`demo-app`) whose source is the
**public** remote `https://github.com/dpcat237/kilao.git`, path
`clusters/argocd/demo-app`, with `syncPolicy.automated.selfHeal: true`. ArgoCD
owns ONLY this demo app — it never reconciles a Helmfile-managed resource (which
would cause a reconcile-fight).

Steps the demo walks through:

1. Confirm the `demo-app` Application is **Synced / Healthy**:
   `kubectl -n argocd get application demo-app`.
2. Reach the ArgoCD UI: port-forward `svc/argocd-server` and read the initial
   admin password from `argocd-initial-admin-secret`.
3. **R3 (self-heal):** drift the app — `kubectl -n demo scale deploy/demo-app
   --replicas=3` — then watch ArgoCD revert it back to the Git-declared
   `replicas: 1`. Because `selfHeal: true`, ArgoCD restores live drift without a
   manual sync.

> The `main` branch must already be pushed to the public remote before the
> Application can sync. A repoURL is not a secret; the HTTPS form needs no
> repo-credential Secret (the SSH `git@` form would).

---

## 2. External Secrets — ESO (R4/R5)

`make eso-demo`  (→ `scripts/tier1-demo.sh eso`)

ESO installs as the pinned `external-secrets/external-secrets` Helmfile release
(ns `external-secrets`). The `external-secrets-config` chart wires the
**Kubernetes provider** (all CRs use the GA `external-secrets.io/v1` API):

- a source Secret `downstream-token-source` — committed with a **placeholder**
  value only (`PLACEHOLDER-set-at-demo-time`); the real value is applied at demo
  time via `kubectl`, never committed;
- an `eso-reader` ServiceAccount + Role/RoleBinding + an explicit
  `kubernetes.io/service-account-token` Secret (K8s ≥1.24 does not auto-mint one);
- a `SecretStore` `k8s-store` reading namespace `kilao`;
- an `ExternalSecret` `downstream-token` (`refreshInterval: 30s`) that
  materialises the target Secret `downstream-token`.

api-gateway consumes it via `valueFrom.secretKeyRef` → `APP_DOWNSTREAM_TOKEN`
(optional: true, so the pod starts even before the first sync).

Steps:

1. Confirm the target Secret materialised: `kubectl -n kilao get secret
   downstream-token`.
2. **R5 (re-sync):** patch the source Secret
   (`kubectl -n kilao patch secret downstream-token-source ...`) and watch ESO
   re-materialise the target within `refreshInterval` (30s):
   `kubectl -n kilao get externalsecret downstream-token -w`.

No plaintext secret is committed to Git — only the placeholder + the
SecretStore/ExternalSecret wiring.

---

## 3. Resilience — timeout + retry + circuit breaker (R6/R7)

`make resilience-demo`  (→ `scripts/tier1-demo.sh resilience`)

api-gateway wraps its downstream order gRPC client in a resilience decorator
(`internal/platform/resilience`): per call it applies a **context timeout**, a
**retry-with-backoff** loop (honouring `ctx.Done()`), and a **circuit breaker**
(`github.com/sony/gobreaker/v2`). Composition is **breaker OUTSIDE retry**, so one
post-retry logical failure counts as a single breaker observation. Defaults
(chart env): timeout `2s`, retries `2`, backoffBase `100ms`, breakerThreshold `3`,
breakerTimeout `10s`. When the breaker opens, the gateway maps it to a clean
**503** (never echoing internals).

order-svc carries an injected-fault toggle (`APP_FAULT_ENABLED` / `APP_FAULT_MODE`
`error|hang` / `APP_FAULT_DELAY`), **off by default**. In `error` mode CreateOrder
returns `codes.Unavailable` **before any side effect**.

Steps:

1. Enable the fault: `kubectl -n kilao set env deploy/order-svc
   APP_FAULT_ENABLED=true APP_FAULT_MODE=error`.
2. POST `/orders` several times. Early requests fail while retries are attempted;
   after `breakerThreshold` consecutive logical failures the **circuit opens** and
   the gateway **fast-fails 503** without calling order-svc.
3. **R7 (trace):** open Jaeger (`kubectl -n observability port-forward
   svc/jaeger-query 16686:16686`, then http://localhost:16686, service
   `api-gateway`). Each retry appears as a repeated downstream order-svc span and
   a `retry` span event; the open-circuit rejection appears as a `circuit_open`
   span event.
4. Disable the fault: `kubectl -n kilao set env deploy/order-svc
   APP_FAULT_ENABLED=false`.

> **Write-amplification caveat:** retrying `CreateOrder` (a write) can duplicate
> side effects (e.g. a double charge). It is retried here only for this demo —
> the order-svc `error` fault returns before any side effect, so a retry cannot
> double-charge in the demoed failure mode. A production gateway would gate
> write-retries behind an idempotency key.
