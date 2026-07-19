# Code Health

**Last updated:** 2026-07-18

## Testing Patterns

**Framework:** Go stdlib `testing` + `github.com/stretchr/testify/require`
**Config:** none (Go tooling); per-module `go.mod`
**Run:** `make test` (`go test -race ./...` across all service modules)

**File location:** Co-located with source (`service.go` → `service_test.go`)
**Naming:** `Test<Func>_<Scenario>_<ExpectedResult>` (e.g. `TestCreateOrder_DuplicateID_ReturnsConflict`)

**Test structure:**
```go
func TestХ_Scenario_Result(t *testing.T) {
    tests := []struct {
        name string
        // inputs + wants
    }{ /* table-driven cases */ }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            // arrange (inject fakes for consumed interfaces)
            // act
            // assert with require.*
        })
    }
}
```

**Mocking:**
- Tool: consumer-defined interfaces + hand-written fakes (no mock-gen framework)
- Pattern: each feature declares the minimal interface it needs; tests pass a fake. gRPC tested via `bufconn`; net/http via `httptest`.

**Coverage:**
- Threshold: not enforced (learning project) — aim for meaningful behaviour coverage, not a number
- Command: `go test -cover ./...`

## Technical Debt and Concerns

**inventory-svc NATS startup ordering (task 7):**
- Issue: fails-fast (process exits → pod CrashLoop-backoff) if NATS is unreachable at boot; recovers once NATS is up.
- Files: `services/inventory-svc/cmd/server/`, `internal/platform/jetstream/`
- Impact: harmless extra restarts on cold cluster boot; noisy events.
- Fix approach: retry JetStream setup with backoff (or a readiness-gated init) instead of exiting.

**Go security toolchain pin (task 7):**
- Issue: `make security` pins `GOVULN_TOOLCHAIN=go1.26.5` because the locally-installed Go 1.26.2 stdlib has open advisories (fixed upstream).
- Files: `Makefile` (`security` target)
- Impact: security gate depends on downloading a pinned toolchain; drifts if not bumped.
- Fix approach: upgrade the local Go patch and raise/remove the pin as advisories clear.

## Test Coverage Gaps

None — new project. Track per-service gaps here as services land (e.g. "NATS trace
propagation path untested", "in-place resize path unverified").

## Dependencies at Risk

None yet. Watch-list to record here as the stack lands:
- **ingress-nginx** — EOL (March 2026); the project deliberately uses **Traefik** instead, so this is avoided by design, not a live risk.
- **Bitnami public catalog** — versioned tags moved to `bitnamilegacy`/paid (Aug 2025); prefer **CloudNativePG** for Postgres and pin Redis via a maintained chart.
- **Karpenter `kwok` provider** — a dev/test harness (`make apply`), not a production install; expect rough edges.
