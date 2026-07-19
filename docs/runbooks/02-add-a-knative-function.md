# Runbook 02 — Add a Knative serverless function

Add a serverless function under `functions/`. Choose **Knative Serving** for a REST-triggered,
scale-to-zero function (like `functions/echo`) or **Knative Eventing** (Broker/Trigger +
CloudEvents) for an event-triggered one (like `functions/order-receipt`). Functions are their own
Go modules importing only `pkg/`, built as `dev.local/<name>:dev` images and shipped by the single
`deploy/charts/functions` chart. See [`serverless.md`](../serverless.md) for the task-14 design.

Assumes a running stack with Knative installed (`make up && make platform && make deploy`).

1. **Scaffold the module.** Create `functions/<name>/` with its own module:
   ```bash
   mkdir -p functions/<name>/cmd/server
   cd functions/<name> && go mod init github.com/dpcat237/kilao/functions/<name> && cd -
   ```
2. **Implement the handler.**
   - **Serving (REST):** an HTTP handler on `net/http` instrumented with `otelhttp` + `pkg/otel`
     (mirror `functions/echo/cmd/server/main.go`).
   - **Eventing (CloudEvents):** a `cloudevents/sdk-go/v2` receiver (mirror
     `functions/order-receipt/cmd/server/main.go`); use the OTel bridge to continue the trace.
3. **Register the function for build.** Add `<name>` to the `FUNCTIONS` list in the `Makefile`.
   The image builds from the shared `deploy/Dockerfile` with
   `--build-arg MODULE_PATH=functions/<name>` and is tagged `dev.local/<name>:dev`
   (the `dev.local/*` prefix makes Knative skip tag→digest resolution for kind-loaded images).
4. **Verify the code locally:**
   ```bash
   make lint
   make test
   make build
   ```
5. **Wire the Knative object.** In `deploy/charts/functions/` add the manifest:
   - **Serving:** a `serving.knative.dev/v1` `Service` (ksvc) pointing at `dev.local/<name>:dev`.
   - **Eventing:** the ksvc **plus** a `Trigger` binding it to the `kilao-events` Broker on the
     relevant CloudEvent type (mirror `order-receipt`).
6. **Build, load, deploy:**
   ```bash
   make deploy       # builds dev.local/<name>:dev, kind-loads it, helmfile apply
   make serverless-status
   ```
7. **Exercise scale-to-zero.** For a REST function, drive it and watch it cold-start 0→1→0:
   ```bash
   make serverless-demo        # REST cold-start demo (adapt for your ksvc)
   ```
   For an event function, publish the triggering event and confirm it wakes:
   ```bash
   make serverless-event-demo  # POST /orders -> order-bridge -> Broker -> order-receipt
   ```
8. **Confirm it traces.** Verify the function's spans join the end-to-end trace in Jaeger —
   see [Runbook 03](03-traceability-in-jaeger.md).

**Done when:** `make lint && make test && make build` pass, `make serverless-status` shows the ksvc
(and Trigger, if Eventing) Ready, the function scales to zero when idle, and its spans appear in a
Jaeger trace when invoked.
