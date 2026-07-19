# Node optimization locally (task 12) — KWOK + Karpenter + Descheduler

Run the **real** upstream Karpenter controller against **KWOK-simulated** nodes on
kind: Karpenter provisions/consolidates fake nodes in response to pending pods, and
the Descheduler re-packs pods onto fewer nodes — genuine NodePool / disruption /
consolidation mechanics with **no cloud resources**. This is the node-scaling leg
of the Phase-3 optimization loop (task 13 wires rightsize → rebalance → cost drop).

## Demo flow

```bash
make bootstrap            # ensure ko (builds the Karpenter image into kind)
make karpenter-kwok       # clone karpenter v1.14.0 + install-kwok + build/apply into kind + NodePool
kubectl -n kube-system logs -l app.kubernetes.io/name=karpenter -f   # watch the controller

make node-provision       # taint real workers + create pending pods -> Karpenter provisions KWOK nodes
kubectl get nodes         # new kwok nodes appear
make node-consolidate     # delete workload + untaint -> Karpenter consolidation terminates the fake nodes

make platform             # installs the Descheduler (suspended CronJob)
make descheduler-run      # HighNodeUtilization: evict from under-utilized nodes -> default scheduler re-packs

make karpenter-kwok-delete  # tear down the kwok provider + KWOK controller
```

## ⚠️ Honesty caveats (local vs cloud)

1. **`karpenter.kwok.sh/*` labels + instance types are NON-PORTABLE.** They're fake
   values the kwok provider invents. Learn the **NodePool / disruption / consolidation
   concepts**, not the instance catalog. The committed `NodePool` uses portable keys
   (`kubernetes.io/arch`, `kubernetes.io/os`, `karpenter.sh/capacity-type`) precisely so
   the lesson transfers; the kwok specifics stay in the NodeClass.
2. **KWOK fake nodes run NO real workloads.** KWOK (Kubernetes WithOut Kubelet) creates
   node objects that *look* real to the scheduler/Karpenter, but there's no kubelet and
   nothing actually runs on them. Decisions are **validated, not executed** — so keep the
   5 real services on the real kind nodes (the demo taints the real workers only to force
   the *demo* pods onto fake nodes).
3. **Real VM actuation / spot / price discovery is CLOUD-ONLY (task 18).** On kind the
   "nodes" are Docker containers; Karpenter can't actually create or bill VMs. The cloud
   graduation swaps the provider (kwok → AWS) behind this same `NodePool` abstraction,
   where real provisioning, spot interruption, and price-aware bin-packing become live.

## Why Karpenter kwok is a script, not a Helm release

The kwok provider has **no published image** — the harness builds the controller from a
pinned karpenter source tag (`ko` sideloads it straight into kind via `KWOK_REPO=kind.local`).
That build/apply lives in `scripts/karpenter-kwok.sh` + `make karpenter-kwok`, keeping
`deploy/helmfile.yaml` to clean Helm releases (the Descheduler is a normal pinned release).

> Ubuntu parity (same harness, `ko`/build portable) is documented cross-platform but
> TESTED in task 19.
