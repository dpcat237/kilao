# Coding Conventions

**Last updated:** 2026-07-18

> Language-level rules for the `kilao` monorepo (Go 1.26 microservices). This file covers *how to write the code*. Architecture and repo layout live in `architecture-go.md`; system design lives elsewhere. When a rule below conflicts with a service-local `AGENTS.md`, the local file wins.

## Naming Patterns

**Files**

- `snake_case.go`, one primary type per file: `service.go` holds `Service`, `repo.go` holds the repository, `handler.go` holds the HTTP layer.
- Test files mirror their source: `service.go` → `service_test.go`. [VERIFIED: Go `go test` file-matching `*_test.go`]
- Keep files under ~800 lines; extract a sub-concern into its own file before that. [ASSUMED]

**Functions & Methods**

- Exported: `PascalCase`. Unexported: `camelCase`. [VERIFIED: Effective Go — MixedCaps]
- HTTP-adjacent packages expose `Register(...)`; handlers themselves stay unexported (`handleCreate`, `handleList`).
- Constructors are `New` / `NewX` returning a concrete type (`func New(...) *Service`).

**Variables**

- Short in small scopes (`i`, `err`, `ctx`, `tx`), descriptive in larger scopes (`orderRepository`, `natsConn`).
- No Hungarian notation, no type suffixes (`userStr`). Let the type speak.

**Types / Structs / Interfaces**

- Acronyms are all caps and treated as one word: `HTTPHandler`, `UserID`, `APIClient`, `GRPCServer`, `DBPool`. [VERIFIED: Go Code Review Comments — Initialisms]
- Do not stutter. In package `order`, write `Service` / `Repo`, not `OrderService`. Callers read `order.Service`.
- Single-method interfaces take the `-er` name (`Notifier`, `Publisher`). Interfaces are defined by the **consumer**, not the producer (see Module Design).
- Package names: short, lowercase, single-word, no underscores or plurals — `order`, not `orders` / `orderService` / `order_service`. [VERIFIED: Effective Go — Package names]

## Code Style

- Target Go **1.26.x**. Every file compiles clean under `go build ./...`.
- **Formatting is not optional**: `gofmt` + `goimports` decide all whitespace, alignment, and import grouping. Never hand-format. [VERIFIED: gofmt docs]
- **Linting**: `golangci-lint v2`, config at repo-root `.golangci.yml`, run via `make lint`. `make lint` also fails on unformatted code (`gofmt`/`goimports`). Apply autofixes with `golangci-lint run --fix ./...`. `make lint` must be clean before a change is done.
- Enabled linters include `depguard` (feature/layer isolation — a failure here is a real design violation, fix the design not the config), plus `errorlint`, `bodyclose`, `misspell`. [VERIFIED: golangci-lint v2 docs]
- Handle every error explicitly. Never discard an error with `_`. Never `panic()` in library code. [VERIFIED: Effective Go — Errors]
- No global mutable state. No package-level service singletons (e.g. `var pool *pgxpool.Pool`) — wire dependencies through the composition root and pass them down.
- No `init()` unless unavoidable (driver registration). Prefer explicit wiring at startup.
- Guard clauses over nested `if`. Return early; keep the happy path unindented.

## Import Organization

- Three groups, separated by a single blank line, in this order: **stdlib**, **third-party**, **internal (this module / this monorepo)**. `goimports` sorts within each group. [VERIFIED: goimports behavior]

```go
import (
    "context"
    "net/http"

    "github.com/jackc/pgx/v5/pgxpool"
    "github.com/nats-io/nats.go"

    "github.com/dpcat237/kilao/services/order/internal/order"
)
```

- When a local package is named `http` (or otherwise collides with stdlib), alias one of them explicitly (`nethttp "net/http"` or the local one).
- No dot-imports. No blank imports except deliberate driver/side-effect registration, and comment those.

## Error Handling

- Functions return `error` as the last value; propagate, don't swallow.
- **Wrap with context** using `fmt.Errorf("doing X: %w", err)`. The message states what *this* function was attempting, not a restatement of the underlying failure. [VERIFIED: `errors` package — `%w`]
- **Sentinel errors** for conditions callers branch on: `var ErrNotFound = errors.New("order: not found")`. Inspect with `errors.Is` / `errors.As`; never compare error strings. [VERIFIED: `errors.Is`/`errors.As` docs]
- Translate infrastructure errors to domain errors at the repo boundary. With **pgx/v5**, map `pgx.ErrNoRows` to a domain `ErrNotFound` rather than leaking the driver error. [VERIFIED: pgx/v5 — `pgx.ErrNoRows`]
- Combine independent errors with `errors.Join(...)`. [VERIFIED: `errors.Join`]
- **Log once, at the boundary** (the outermost point that decides what to do). Do not log and return the same error — that produces duplicate log lines.
- **net/http responses** (no framework):
  - Handlers are `http.Handler` / `http.HandlerFunc`. On failure, write a status + safe body via a shared helper (e.g. `httpx.WriteError(w, r, err)`) rather than sprinkling `http.Error` everywhere; the helper maps sentinel/domain errors to status codes, logs the underlying cause, and renders a clean client message.
  - `4xx` are client faults (log at `Warn`); `5xx` are server faults (log at `Error`).
  - **Never echo internal error text in a 5xx body** — return a generic message, log the detail. [VERIFIED: OWASP — avoid leaking internals]
  - Set status *before* writing the body; write the header exactly once.

## Logging

- Use `log/slog` (stdlib) only. Do not add zap, logrus, or zerolog, or wrap slog. [VERIFIED: `log/slog` stdlib]
- slog owns the singleton: configure it once at startup with `slog.SetDefault(...)`, then call `slog.Info`, `slog.Error`, `slog.LogAttrs(ctx, level, msg, attrs...)` anywhere. **Do not pass `*slog.Logger` as a parameter.**
- Prefer `slog.LogAttrs(ctx, level, msg, slog.String(...), slog.Int(...))` over `slog.Info(msg, "k", v)` — it is allocation-light and forces you to pass `ctx` (so trace correlation flows through). [VERIFIED: `slog.LogAttrs` docs]
- Attach process-wide fields (`service`, `version`) once via `slog.Default().With(...)` at startup.
- Levels: `Debug` (dev detail), `Info` (normal ops), `Warn` (recovered/handled), `Error` (needs attention).
- **Never log secrets, tokens, passwords, connection strings, or PII.** Log identifiers, not payloads.
- Emit trace/span IDs into logs via the OpenTelemetry context, not by hand-threading values.

## Comments

- Comment the **non-obvious "why"** — a hidden upstream constraint, surprising library behavior, a subtle invariant, forward-looking guidance. If the code already says it, say nothing.
- Do **not** narrate decisions ("we chose sentinel errors because…"). Rationale belongs in the PR / git log; once merged the alternatives are noise.
- Doc comments on **every exported symbol**, and they **start with the symbol's name**: `// Service coordinates order persistence and events.` [VERIFIED: Go Doc Comments guide]
- Package doc comment on one file per package (`// Package order ...`).
- `TODO(owner):` / `FIXME(owner):` carry an owner so they're actionable.

## Function Design

- Small and single-purpose. If a function exceeds ~80 lines, split it. [ASSUMED]
- **`context.Context` is the first parameter** for anything doing I/O, RPC, DB, NATS, or cancellation: `func (s *Service) Create(ctx context.Context, in Order) (Order, error)`. Propagate the received context — never fabricate `context.Background()` inside a handler-scoped call, and never store a context in a struct. [VERIFIED: `context` package docs]
- Context carries cancellation, deadlines, and request-scoped values (trace ID, user ID) — **never business data**.
- Guard clauses first; validate and sanitize untrusted input at the boundary it enters.
- Max ~3–4 parameters; beyond that pass an options/params struct.
- **pgx/DB**: parameterized queries only (never `fmt.Sprintf` into SQL); `defer rows.Close()` immediately after `Query`; use a transaction (passed as a parameter, not via context) when operations must succeed or fail together.
- **Concurrency**: never start a goroutine without a defined stop; use `errgroup.Group` for goroutine groups that return errors; cancel via context, not shared bool flags; run tests with `-race`; never `time.Sleep` for synchronization.

## Module Design

- A package has **one responsibility**. The only HTTP export is typically `Register`; handlers, DTOs mapping, and helpers stay unexported.
- **Consumer-defined interfaces**: producers export concrete types + constructors; consumers declare a *local, minimal* interface of only the methods they call. Go's structural typing wires them at the composition root. This keeps packages decoupled and trivially mockable in tests. [VERIFIED: Go proverb — "accept interfaces, return structs"]
- No circular dependencies. Cross-service calls go over **gRPC** or **NATS**, not Go imports.
- Prefer stdlib over third-party for common work (HTTP via `net/http` + `ServeMux`, JSON, crypto, testing). Justify any new dependency by name, purpose, and why stdlib is insufficient.
- Banned: `io/ioutil` (use `io`/`os`), `github.com/pkg/errors` (use `fmt.Errorf`+`%w`), `golang.org/x/net/context` (use `context`), `math/rand` for anything security-sensitive (use `crypto/rand`). Never set TLS `InsecureSkipVerify: true`.
- **Config** via `envconfig` with the `APP_` prefix (`envconfig.Process("app", &cfg)`): top-level `Foo` → `APP_FOO`, nested `Server.Port` → `APP_SERVER_PORT`, multi-word `time.Duration` fields need `split_words:"true"`. No `default:"..."` tags in code — defaults live in `.env`, dev overrides in `.env.dev`, developer-local (gitignored) in `.env.local`. Validate all config at startup and fail fast. Use `time.Duration` for timeouts, never raw ints.

## Cross-stack conventions

**YAML / Helm / Kubernetes manifests**

- Resource names are **kebab-case** and DNS-1123 compliant: `order-service`, `order-service-config`. [VERIFIED: Kubernetes object naming — RFC 1123]
- One resource per file, or a small logical grouping separated by `---`; name files after the resource (`deployment.yaml`, `service.yaml`, or `order-service-deployment.yaml`).
- **Always set explicit `resources.requests` and `resources.limits`** (cpu + memory) on every container. [VERIFIED: Kubernetes — Managing Resources for Containers]
- Use the **recommended `app.kubernetes.io/*` labels** (`name`, `instance`, `version`, `component`, `part-of`, `managed-by`); reserve annotations for non-identifying metadata. Selectors must be stable — don't put `version` in a Deployment's `matchLabels`. [VERIFIED: Kubernetes — Recommended Labels]
- **No hardcoded secrets** in manifests, Helm values, or `.env` files committed to git. Reference `Secret` resources (env `valueFrom.secretKeyRef` or mounted volumes); source real values from a secret manager / sealed secrets. Non-secret config goes in `ConfigMap` and maps to `APP_*` env vars.
- Helm: template with named `_helpers.tpl` label helpers; pin chart and image versions (no `:latest`); keep environment differences in `values-<env>.yaml`, not in the templates.

**Go modules in the monorepo**

- **One module per service**: each `services/<name>/` has its own `go.mod` (`module github.com/dpcat237/kilao/services/<name>`).
- Shared code lives in a dedicated shared module (`pkg/` or a top-level `shared`/`platform` module) that services import; shared code must not import service-specific packages.
- Cross-module local dependencies within the repo use a `go.work` workspace for development, not `replace` directives in committed `go.mod` files; use `replace` only for emergency patches and document it. [VERIFIED: Go workspaces — `go.work`]
- **Pin every dependency** to a specific version (`go get pkg@vX.Y.Z`); no floating/`latest` in committed files.
- Run `go mod tidy` after any dependency change, `go mod verify` to check integrity, and `govulncheck ./...` for known vulnerabilities. [VERIFIED: `go mod tidy` / `govulncheck` docs]
- Keep module graphs minimal; call out major-version upgrades in the PR.

---
*Convention analysis: 2026-07-18*
