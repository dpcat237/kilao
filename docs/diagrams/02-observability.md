# Observability view

Every workload is observable by default: services emit OTLP traces/metrics and structured
`slog` logs. The **OTel Collector** is the single vendor-neutral seam — swap a backend here
without touching a service. It fans traces to Jaeger, metrics to Prometheus, and logs to Loki;
stdout logs also reach Loki via **Grafana Alloy** (the maintained successor to Promtail).
Grafana is the single pane over all three signals.

```mermaid
flowchart LR
  subgraph svcs["Instrumented workloads (5 Go services)"]
    gw["api-gateway"]
    order["order-svc"]
    pay["payment-svc"]
    inv["inventory-svc"]
    notif["notification-svc"]
  end

  col["OTel Collector (OTLP in)"]
  alloy["Grafana Alloy"]

  svcs -- "OTLP traces + metrics" --> col
  svcs -- "stdout logs" --> alloy

  col -- traces --> jaeger["Jaeger"]
  col -- metrics --> prom["Prometheus (kube-prometheus-stack)"]
  col -- logs --> loki["Loki"]
  alloy -- logs --> loki

  jaeger --> grafana["Grafana"]
  prom --> grafana
  loki --> grafana
```
