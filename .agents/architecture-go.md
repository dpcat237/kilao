# Go Architecture

**Last updated:** 2026-07-18
**Stack:** Go 1.26

Structure + tooling map for the Go side of `kilao` — a multi-module monorepo of
small Kubernetes microservices. Coding *rules* live in `conventions.md`; the whole
K8s system lives in `architecture.md`. This file is the **Go stack map**.

## Stack Identity

- **Language:** Go 1.26 (`go 1.26.*` in every module's `go.mod`).
- **Package manager:** Go modules. **One module per service** (`services/<name>/go.mod`);
  shared code is its own module (see Directory Layout). No single root `go.mod`,
  no Go workspace by default — a `go.work` file may be added locally for cross-module
  edits but is `.gitignore`d.
- **Inter-service comms:** gRPC (`google.golang.org/grpc`) [ASSUMED] + NATS
  (`github.com/nats-io/nats.go`, core + JetStream) [ASSUMED]. Shared gRPC contracts
  live in `proto/`.
- **REST:** stdlib `net/http` only — the Go 1.22+ enhanced `http.ServeMux`
  (method+path patterns, path wildcards). **No Fiber, no chi, no gorilla.** [VERIFIED: https://pkg.go.dev/net/http#ServeMux]
- **Config:** `github.com/kelseyhightower/envconfig`, prefix `APP_`, from `.env` / `.env.dev`.
- **Logging:** stdlib `log/slog`.
- **DB:** PostgreSQL via `github.com/jackc/pgx/v5` + `pgxpool`; migrations via
  `github.com/golang-migrate/migrate/v4` with the `database/pgx/v5` driver. [VERIFIED: https://pkg.go.dev/github.com/golang-migrate/migrate/v4/database/pgx/v5]
- **Cache:** Redis via `github.com/redis/go-redis/v9`.
- **Tracing:** OpenTelemetry Go SDK + `otelgrpc` **stats handlers** (see Coding Patterns);
  OTLP export to Jaeger; manual `traceparent` propagation over NATS headers.

## Directory Layout

Monorepo rooted at `github.com/dpcat237/kilao`.

```
kilao/
  services/<name>/            one Go MODULE per service (own go.mod/go.sum)
    cmd/server/main.go        composition root: bootstrap, lifecycle, signals,
                              route/consumer/gRPC wiring — the ONLY place feature
                              packages are imported
    config/config.go          Config struct(s) + Load() (envconfig, APP_ prefix)
    internal/
      feature/<name>/         vertical slices — one folder per domain feature
        handler.go            transport layer: Register(mux) / gRPC service impl
        service.go            business logic          (add when needed)
        repo.go               persistence (pgxpool)   (add when needed)
        model.go              domain types            (add when needed)
        dto.go                request/response shapes (add when needed)
        *_test.go             co-located tests (package <name>, internal)
      platform/               cross-cutting infra (NOT business logic)
        http/                 net/http server, middleware, error handling
        grpc/                 grpc.Server setup, health service, otel stats handler
        nats/                 NATS/JetStream client, header propagation
        db/                   pgxpool open + golang-migrate runner
        logger/               slog default-handler init
        otel/                 tracer provider, OTLP/Jaeger exporter, shutdown
    migrations/               NNNNNN_name.up.sql / .down.sql
    Makefile                  per-module targets (build/run/lint/test/security/mutation)
    .golangci.yml             may live per-module or be shared at root
    .env / .env.dev           committed defaults + dev overrides
    .env.local                gitignored developer overrides
  proto/                      shared .proto gRPC contracts + generated Go stubs
  pkg/  (or module shared/)   shared library code (own go.mod) — import path
                              github.com/dpcat237/kilao/shared/...
  deploy/                     Dockerfiles, kustomize/helm per service
  clusters/                   cluster manifests / GitOps (kind, argocd, etc.)
  Makefile                    root fan-out: iterate services/* running per-module targets
```

**Rules**

- Business logic → `internal/feature/<name>/`. Plumbing → `internal/platform/`.
- `config/` is the one non-`internal` package at service root.
- `cmd/server` is the composition root — the only place allowed to import both
  features and platform, and the only place feature packages are imported.
- Cross-service contracts (proto) and shared helpers (`shared/`) are the only code
  imported *across module boundaries*. Keep `shared/` tiny — prefer stdlib.
- Each service versions independently via its own `go.mod`. Pin dependency versions.

## Coding Patterns

- **Naming:** exported `PascalCase`, unexported `camelCase`; acronyms all-caps
  (`HTTPHandler`, `UserID`). No stutter — in package `order`, write `Service`, not
  `OrderService`. Short package names, single word. (Detail → conventions.md.)
- **Errors — create / wrap / boundary:** create sentinels with `errors.New`
  (`var ErrNotFound = errors.New("not found")`); wrap on the way up with
  `fmt.Errorf("doing X: %w", err)`; inspect with `errors.Is`/`errors.As`; translate
  `pgx.ErrNoRows` to a domain sentinel at the repo boundary. Log once, at the top of
  the chain. HTTP: central handler maps errors → status; 5xx never echo internal text.
  gRPC: return `status.Error(codes.X, msg)` at the boundary.
- **Context first:** `context.Context` is the first param of any I/O / RPC / cancellable
  func. Never store it in a struct; propagate the received context, don't spawn a new
  `Background()`.
- **gRPC + OTel:** instrument with **stats handlers**, not the deprecated interceptors —
  `grpc.NewServer(grpc.StatsHandler(otelgrpc.NewServerHandler()))` and
  `grpc.NewClient(target, grpc.WithStatsHandler(otelgrpc.NewClientHandler()))`. [VERIFIED: https://pkg.go.dev/go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc]
- **Cross-feature comms:** consumer-defined interfaces. Producer ships a concrete
  `*Service` + `New()`; the consumer declares a minimal local interface; `cmd/server`
  constructs the concrete once and passes it in. Features never import each other.
- **No global singletons** for services/DB. `slog` default and `config.Settings` are the
  only sanctioned package-level state; wire everything else through `bootstrap`.

## Testing Patterns

- `github.com/stretchr/testify/require`, table-driven cases.
- Tests co-located as `*_test.go`, **`package <name>` (internal)** — an external
  `<name>_test` package would trip depguard's feature-isolation deny rule.
- REST: `net/http/httptest` (`httptest.NewServer` / `httptest.NewRecorder`) against the
  real `http.Handler` — no live port.
- gRPC: `google.golang.org/grpc/test/bufconn` in-memory listener — no real socket.
- Fakes injected for every consumed interface (structural typing, no mock framework).
- Always run with `-race`.
- **Run:** `make test` (`go test -race ./...`, per module).

## Linter

- **golangci-lint v2**, config `.golangci.yml` (v2 schema: `version: "2"`,
  `linters.settings`, `linters.exclusions`). [VERIFIED: https://golangci-lint.run/docs/configuration/file/]
- **Run:** `make lint` (`golangci-lint run ./...`; `--fix` applies autofixes).
- Key rules:
  - `depguard` — **feature-isolation**: deny `internal/feature/` imports from
    `internal/platform/` and from sibling features; deny banned/deprecated pkgs
    (`io/ioutil`, `github.com/pkg/errors`, `golang.org/x/net/context`, `math/rand`
    for security). depguard v2 lives under `linters.settings.depguard.rules.<name>`
    with `files:` scoping and `deny: [{pkg, desc}]`. [VERIFIED: https://golangci-lint.run/docs/linters/configuration/]
  - `errcheck` + `errorlint` — no discarded errors; correct `%w` / `errors.Is` usage.
  - `bodyclose` — every `http.Response.Body` is closed.
  - `govet`, `staticcheck` — correctness + suspicious constructs.
  - `misspell` — comment/string spelling.
  - Formatting enforced via the `gofmt` + `goimports` formatters.

## Security

- **Scanner:** `govulncheck` (golang.org/x/vuln).
- **Security command:** `govulncheck ./...`, wired as `make security` (per module).
- **Threshold:** any reported vulnerability that is actually reachable (govulncheck's
  call-graph analysis) fails the gate. Advisories in unused code paths are noted but
  do not block; still `go get` the patched version at the next tidy.

## Mutation Testing

- **Runner:** `github.com/go-gremlins/gremlins` (or `go-mutesting`), wired as `make mutation`.
- **Minimum score:** 60 (default). **Opt-in** — not part of the default `make check`
  gate; run per-service when hardening critical logic.

## Dependency Governance

- **Prefer stdlib** for HTTP, JSON, crypto, and testing. Justify every external dep
  (name / purpose / why stdlib is insufficient) before adding it.
- **Pin versions** (`go get pkg@vX.Y.Z`); `go mod tidy` + `go mod verify` after changes.
  Avoid `replace` outside local dev.
- **Banned:** `io/ioutil` (use `io`/`os`), `github.com/pkg/errors` (use `fmt.Errorf`+`%w`),
  `golang.org/x/net/context` (use `context`), `math/rand` for anything security-related
  (use `crypto/rand`). Enforced by depguard.
- **Sanctioned externals:** `google.golang.org/grpc`, `github.com/nats-io/nats.go`,
  `github.com/jackc/pgx/v5`, `github.com/golang-migrate/migrate/v4`,
  `github.com/redis/go-redis/v9`, `go.opentelemetry.io/otel` (+ contrib `otelgrpc`,
  `otelhttp`), `github.com/kelseyhightower/envconfig`, `github.com/stretchr/testify`,
  `github.com/cloudevents/sdk-go/v2` (+ `observability/opentelemetry/v2`) — the
  idiomatic CloudEvents envelope/transport + its official OTel trace-propagation
  bridge, used by the serverless functions (task 14); stdlib `net/http` alone does
  not model the CloudEvents envelope or the distributed-tracing extension.
  `github.com/sony/gobreaker/v2` — the circuit breaker behind the api-gateway
  (task 15): guards the downstream order gRPC call so a persistent fault trips the
  breaker and the gateway fast-fails 503 instead of piling on retries. The stdlib
  has no circuit-breaker state machine (closed/open/half-open + trip thresholds);
  timeouts and retries around it stay stdlib (`context` + `time`).
  `golang.org/x/time/rate` — the token-bucket limiter behind the api-gateway
  (R6): a single global `*rate.Limiter` throttles inbound requests (probes
  exempt) and returns 429 when the bucket empties. The stdlib has no rate limiter.

## Build & Run

Per-module Makefile targets (root Makefile fans out over `services/*`):

- `make build` — `go build` → `bin/<name>`, `-X main.version=$(git describe --tags --always)`.
- `make run` — source `.env` then `.env.dev` (later overrides earlier), then `go run ./cmd/server`.
- `make lint` — golangci-lint v2.
- `make test` — `go test -race ./...`.
- `make security` — `govulncheck ./...`.
- `make mutation` — gremlins (opt-in).
- `make migrate-create name=add_foo` — scaffold the next migration pair.

All non-opt-in gates (build/lint/test/security) must be clean before a change is done.

## Agent Rules

**Do**

- Add features as vertical slices under `internal/feature/<name>/`; import them only in
  `cmd/server`.
- Use consumer-defined interfaces for cross-feature/cross-service needs; wire concretes
  in `bootstrap`.
- Put `context.Context` first on every I/O/RPC func; propagate it.
- Use `net/http` `ServeMux` for REST; `otelgrpc` **stats handlers** for gRPC tracing.
- Implement `grpc.health.v1.Health` on every gRPC service — Kubernetes uses **native
  gRPC probes** (GA / stable since k8s 1.27, no feature gate). [VERIFIED: https://kubernetes.io/blog/2022/05/13/grpc-probes-now-in-beta/]
- Expose `/healthz` (liveness) + `/readyz` (readiness) on REST services; back readiness
  with real dependency checks (pgxpool ping, NATS conn).
- Use `pgxpool` + parameterized queries; translate `pgx.ErrNoRows` at the repo boundary.

**Don't**

- No Fiber / chi / gorilla — `net/http` only. No SQLite / `database/sql` / `modernc.org/sqlite`
  — pgx/Postgres only.
- No cross-feature imports; no importing a feature from `internal/platform/`
  (depguard fails the build).
- No horizontal layers (`internal/handlers/`, `internal/services/`, `internal/models/`).
- No global mutable service/DB singletons; no `sync.Once` config wrapper; no injected
  `*slog.Logger` (use the slog default).
- No deprecated `otelgrpc` interceptors; no `default:"..."` envconfig tags (defaults live
  in `.env`).
- No `_`-discarded errors, no `pkg/errors`, no `io/ioutil`, no `math/rand` for secrets.
- No `context.Context` stored in a struct; no `context.Background()` inside a func that
  already received a context.

---
*Stack analysis: 2026-07-18*
