# Cost visibility (task 10) — OpenCost

OpenCost gives per-namespace / per-workload **cost allocation** for the cluster,
computed from the existing kube-prometheus-stack Prometheus. It's the free
"visibility" layer of the Phase-3 optimization toolchain.

## ⚠️ Local dollars are SYNTHETIC — not a real bill

Locally there is **no cloud-billing integration**. OpenCost runs in on-prem mode
with **custom/synthetic unit prices** committed in `deploy/values/opencost.yaml`
(`customPricing.provider: custom`) — e.g. `$1.00/vCPU-hr`, `$0.25/GB-hr`. These
are **model-based numbers to learn allocation mechanics**, not an invoice. Real
CUR / GCP-Billing rates arrive only at the **cloud graduation (task 18)**, where
OpenCost reads the actual cloud cost data.

> Prometheus retention is **6h** on the laptop stack (`deploy/values/kube-prometheus-stack.yaml`),
> so cost history windows longer than 6h won't fully populate locally.

## Three ways to see cost

1. **CLI** — `kubectl-cost` (installed by `make bootstrap`):
   ```bash
   bash scripts/cost.sh          # per-namespace AND per-workload allocation
   # or directly:
   kubectl cost namespace --opencost -N observability --service-port 9003 --window 1h
   ```
2. **OpenCost UI** (bundled, `opencost.ui.enabled`):
   ```bash
   kubectl -n observability port-forward svc/opencost 9090:9090   # then open http://localhost:9090
   ```
3. **Grafana** — the provisioned **"OpenCost — Cost Allocation (synthetic)"** dashboard
   (`deploy/dashboards/opencost-cost-configmap.yaml`, uid `kilao-opencost-cost`):
   cost-by-namespace, cost-by-workload, and total cluster cost panels.

## How it wires in

- OpenCost reads metrics from `kube-prometheus-stack-prometheus.observability:9090`
  (no second Prometheus) and exposes its own cost metrics on `/metrics` (port 9003),
  scraped back via a ServiceMonitor (Prometheus discovers ServiceMonitors in all
  namespaces). The Grafana dashboard queries those series.
- OpenCost is **read-only** — it never evicts, resizes, or scales workloads. Acting
  on cost data comes later (rightsizing task 11, consolidation task 12, scale-to-zero task 13).

> Ubuntu parity (same chart/values, `kubectl-cost` install via `scripts/bootstrap.sh`)
> is documented cross-platform but TESTED in task 19.
