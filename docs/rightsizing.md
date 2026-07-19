# Rightsizing (task 11) — VPA + Goldilocks + KRR + in-place resize

Three complementary ways to size container requests/limits from real usage, plus a
demonstration of changing a request **without restarting the pod**. This is the
"rightsize → apply" leg of the Phase-3 optimization loop (task 13 wires the full
loop: rightsize → Descheduler rebalance → OpenCost cost drop).

## The three recommenders

| Tool | Form | Reads | Shows |
|------|------|-------|-------|
| **VPA** (recommender-only) | Helmfile release (ns `vpa`) | metrics-server + history | recommendations via VPA objects (never applied) |
| **Goldilocks** | Helmfile release (ns `goldilocks`) | VPA recommendations | a dashboard of request/limit recs per labelled namespace |
| **KRR** | `scripts/krr.sh` (one-shot pod) | the existing Prometheus | a CLI report of per-workload recs → `docs/krr-report.md` |

```bash
# Goldilocks dashboard (recs for the opted-in `kilao` namespace):
kubectl -n goldilocks port-forward svc/goldilocks-dashboard 8080:80   # http://localhost:8080
# KRR report:
bash scripts/krr.sh          # writes docs/krr-report.md
# In-place resize demo:
make resize-demo             # api-gateway CPU request 25m -> 50m, no restart
```

Goldilocks generates recommendations only for namespaces labelled
`goldilocks.fairwinds.com/enabled=true` — the `kilao` namespace is labelled by a
postsync hook on the goldilocks release.

## ⚠️ Two pitfalls this task deliberately avoids

### 1. VPA `Auto` + HPA on the same metric oscillates

If VPA runs in `Auto`/`Recreate` mode it **evicts and recreates** pods to apply new
requests. Combined with an HPA scaling on the **same** CPU/memory metric, the two
controllers fight — VPA shrinks a pod, HPA sees higher per-pod utilisation and adds
replicas, VPA re-recommends, and so on. So here VPA is **recommendation-only**
(`updater.enabled: false`, `admissionController.enabled: false`; Goldilocks VPAs are
`updateMode: Off`). The only mutation is the deliberate manual in-place resize below.

### 2. In-place resize needs Kubernetes ≥1.33

Changing a running container's requests without a restart uses the **`resize`
subresource** (beta/default ≥1.33, **GA in v1.35**). This cluster is **v1.36.1**, so
it's available. The demo resizes **CPU** — with the default `resizePolicy:
NotRequired`, a CPU change never restarts the container:

```bash
kubectl -n kilao patch pod <api-gateway-pod> --subresource resize \
  -p '{"spec":{"containers":[{"name":"api-gateway","resources":{"requests":{"cpu":"50m"},"limits":{"cpu":"250m"}}}]}}'
```

`scripts/resize-demo.sh` prints `restartCount` before and after and fails if it changed.

> **Note:** the demo patches the **pod**, not the Deployment, so if the pod is later
> recreated (rollout, eviction) it reverts to the chart's 25m request. That's expected —
> the lesson is the in-place mechanism, not persistence. Persisting a rightsizing means
> updating the chart's requests (informed by the VPA/Goldilocks/KRR recommendations above).

> Ubuntu parity is documented cross-platform but TESTED in task 19.
