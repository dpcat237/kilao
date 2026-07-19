# Ingress & local LoadBalancer (task 9)

`api-gateway` is reachable from **outside** the cluster two ways, both terminating
on one **Traefik** controller: the classic **Ingress** API and the successor
**Gateway API**. A local LoadBalancer IP is provided by **cloud-provider-kind**.

| Path | API | Host | Manifest |
|------|-----|------|----------|
| Classic | `networking.k8s.io/v1` `Ingress` | `api.kilao.localhost` | `deploy/charts/edge-routes/templates/ingress.yaml` |
| Successor | Gateway API `Gateway` + `HTTPRoute` | `api-gw.kilao.localhost` | `deploy/charts/edge-routes/templates/{gateway,httproute}.yaml` |

Both target the same `api-gateway:8080` ClusterIP Service. Traefik itself is a
Helmfile release (`deploy/values/traefik.yaml`); the Gateway API CRDs are
vendored (pinned) in `deploy/charts/gateway-api-crds/`.

## Bring it up

```bash
make up && make platform && make deploy   # cluster + platform (incl. Traefik) + services
make lb                                    # SEPARATE terminal — keep it running
```

`make lb` runs cloud-provider-kind, which assigns Traefik's `LoadBalancer`
Service a real external IP (without it, the Service stays `<pending>` on kind).

Check the LB got an IP and note the reachable port:

```bash
kubectl -n traefik get svc traefik      # EXTERNAL-IP must not be <pending>
```

## Reaching each route — macOS vs Ubuntu

`*.localhost` resolves to `127.0.0.1` on **both** OSes, so **no `/etc/hosts` edit**
is needed. What differs is how the LoadBalancer is reached:

### macOS (Docker Desktop)

The kind nodes run inside Docker Desktop's VM, which is **not routable** from the
host. `make lb` therefore runs `sudo cloud-provider-kind --enable-lb-port-mapping`,
which maps the LB to `localhost` on a host port. Read the actual port from the
`kubectl -n traefik get svc` output / the port-mapping — **do not assume `:80`**.

```bash
# PORT = the mapped host port from the svc/port-mapping output
curl -X POST -H 'Content-Type: application/json' \
     http://api.kilao.localhost:PORT/orders    -d '{ ... }'   # Ingress (R3)
curl -X POST -H 'Content-Type: application/json' \
     http://api-gw.kilao.localhost:PORT/orders -d '{ ... }'   # Gateway API (R4)
```

### Ubuntu 26.04

The Docker bridge network is routable from the host, so `make lb` runs
cloud-provider-kind **unprivileged** and the LB `EXTERNAL-IP` is reachable
**directly on `:80`** (no `sudo`, no port mapping):

```bash
curl -X POST -H 'Content-Type: application/json' \
     http://api.kilao.localhost/orders    -d '{ ... }'   # Ingress (R3)
curl -X POST -H 'Content-Type: application/json' \
     http://api-gw.kilao.localhost/orders -d '{ ... }'   # Gateway API (R4)
```

> Parity itself (Ubuntu run) is exercised/tested in **task 19**; this file
> documents the expected difference.

## Tracing (R6)

Traefik exports OTLP traces to the shared OpenTelemetry Collector
(`opentelemetry-collector.observability:4317`). An externally-originated request
appears in Jaeger as one trace: **Traefik → api-gateway → order-svc → …**.

## Note on the Gateway listener port

The Gateway's `web` listener is on port **8000**, not 80: Traefik binds a Gateway
listener to an entrypoint by the entrypoint's port, and its `web` entrypoint is
container port 8000 (the Service exposes it externally as `:80`). External clients
never see 8000.
