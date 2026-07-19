# Cost-optimization loop

The optimization capstone, as a loop. Recommenders (KRR / Goldilocks over the VPA recommender)
propose right-sized requests; an in-place resize applies them and is persisted to the Deployment;
the Descheduler re-packs pods onto fewer nodes; OpenCost shows the allocation drop, closing the
loop. KEDA adds request/queue-driven **scale-to-zero** as a parallel lever. (Locally, node
consolidation is simulated — real VM actuation is the cloud graduation, T18.)

```mermaid
flowchart LR
  subgraph observe["Observe"]
    krr["KRR / Goldilocks (VPA recommender)"]
    oc["OpenCost"]
  end
  resize["In-place resize (requests down)"]
  desched["Descheduler (re-pack pods)"]
  keda["KEDA (scale to zero)"]

  krr -- recommendation --> resize
  resize -- "persist to Deployment" --> desched
  desched -- consolidated --> oc
  oc -- "cost drop observed" --> krr
  keda -. "idle queue → 0 pods" .-> oc
```
