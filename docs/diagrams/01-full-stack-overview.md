# Full-stack overview

The whole `kilao` stack at a glance: the host runs Docker, which runs the 3-node `kind`
cluster; on the cluster sit the platform add-ons (31 Helmfile releases, grouped by layer),
the 5 Go app services, the Knative functions, and the GitOps layer that reconciles them.
Apps depend on the platform; the platform depends on the cluster; nothing depends on apps.

```mermaid
flowchart TB
  subgraph host["Host (macOS / Ubuntu 26.04)"]
    docker["Docker engine"]
    subgraph kind["kind cluster (3 nodes)"]
      cp["kilao-control-plane"]
      w1["kilao-worker"]
      w2["kilao-worker2"]
    end
  end

  subgraph platform["Platform add-ons (Helmfile releases)"]
    obs["Observability: kube-prometheus-stack, Jaeger, Loki, OTel Collector, Alloy, OpenCost"]
    data["Data: NATS/JetStream, CloudNativePG, Redis"]
    ingress["Ingress: Traefik, Gateway API CRDs, edge-routes"]
    opt["Autoscaling/opt: VPA, Goldilocks, Descheduler, KEDA"]
    sless["Serverless: Knative Operator + Serving/Eventing"]
  end

  subgraph apps["App services (Go)"]
    gw["api-gateway"]
    order["order-svc"]
    pay["payment-svc"]
    inv["inventory-svc"]
    notif["notification-svc"]
  end

  subgraph fns["Serverless functions"]
    echo["echo"]
    bridge["order-bridge"]
    receipt["order-receipt"]
  end

  gitops["GitOps: ArgoCD + External Secrets"]

  docker --> kind
  gitops -. reconciles .-> platform
  gitops -. reconciles .-> apps
  apps --> platform
  fns --> platform
  platform --> kind
```
