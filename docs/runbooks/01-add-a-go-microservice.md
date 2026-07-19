# Runbook 01 — Add a Go microservice

Add a new Go microservice to the mesh, wired into the build, the cluster, and the topology.
Follow the vertical-slice layout in [`architecture-go.md`](../../.agents/architecture-go.md) and the
system rules in [`architecture.md` §"Where to Add New Code"](../../.agents/architecture.md). The
root `Makefile` discovers modules automatically (`GO_MODULES`/`BUILD_MODULES` glob
`services/*/go.mod`), so once the folder exists the Go gates pick it up with no edit.

Assumes a running stack (`make up && make platform && make deploy`).

1. **Scaffold the module.** Create `services/<name>/` with its own module:
   ```bash
   mkdir -p services/<name>/cmd/server services/<name>/config services/<name>/internal/platform
   cd services/<name> && go mod init github.com/dpcat237/kilao/services/<name> && cd -
   ```
2. **Add the vertical slice.** Under `services/<name>/internal/feature/<feature>/` add
   `handler.go` (transport: `Register(mux)` for REST, or the gRPC service impl), and
   `service.go` / `repo.go` / `model.go` as needed. Business logic lives in `internal/feature/`,
   plumbing in `internal/platform/`; `cmd/server/main.go` is the only place that imports features.
3. **Define the contract (if gRPC).** Add `proto/<name>/v1/<name>.proto`, then regenerate the Go
   stubs into `proto/gen/<name>/v1/` (mirror `proto/order/v1/order.proto`). Cross-service calls go
   over gRPC or NATS — never a Go import.
4. **Config + health.** Load config via envconfig (`APP_` prefix) in `config/config.go`; expose
   `/healthz` + `/readyz` (REST) or implement `grpc.health.v1.Health` (gRPC).
5. **Add migrations (if it owns a DB).** `make migrate-create name=init_schema svc=<name>` scaffolds
   `services/<name>/migrations/NNNNNN_init_schema.{up,down}.sql`.
6. **Verify the code locally:**
   ```bash
   make lint
   make test
   make build        # binary lands in bin/<name>
   ```
7. **Create the Helm chart.** Add `deploy/charts/<name>/` (mirror `deploy/charts/order-svc/`):
   Deployment (image `kilao/<name>:dev`, `resources.requests`+`limits`, `app.kubernetes.io/*`
   labels), Service, ConfigMap for `APP_*`.
8. **Register the release.** Add a release entry to `deploy/helmfile.yaml`
   (`name: <name>`, `namespace: kilao`, `chart: charts/<name>`), with `needs:` on any dependency
   (e.g. `kilao/nats`, `kilao/order-db`). Add `<name>` to the `SERVICES` list in the `Makefile` so
   its image is built and kind-loaded.
9. **Build, load, deploy:**
   ```bash
   make deploy       # builds kilao/<name>:dev, kind-loads it, helmfile apply
   kubectl -n kilao get pods -l app.kubernetes.io/name=<name>
   ```
10. **Confirm it traces.** Wire it into the flow (a caller/callee or a NATS subject), send a request,
    and verify its spans appear in Jaeger — see [Runbook 03](03-traceability-in-jaeger.md).

**Done when:** `make lint && make test && make build` pass, the pod is `Running` in namespace
`kilao`, and the service's spans show up in a Jaeger trace.
