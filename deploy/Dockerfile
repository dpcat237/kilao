# syntax=docker/dockerfile:1
#
# Shared multi-stage build for every kilao Go module (services and serverless
# functions). Build context is the repo root (modules rely on relative `replace`
# directives to ../../pkg and ../../proto/gen). Select the module by path:
#
#   docker build -f deploy/Dockerfile --build-arg SERVICE=api-gateway -t kilao/api-gateway:dev .
#   docker build -f deploy/Dockerfile --build-arg MODULE_PATH=functions/echo -t dev.local/echo:dev .
#
# MODULE_PATH defaults to services/${SERVICE} so the SERVICE arg keeps working;
# functions pass MODULE_PATH=functions/<name> directly.

ARG GO_VERSION=1.26.2

FROM golang:${GO_VERSION} AS build
ARG SERVICE
ARG MODULE_PATH=services/${SERVICE}
WORKDIR /src

# Copy the whole monorepo so relative-path module replaces resolve. The build
# is per-module (go build ./cmd/server), so only the selected module compiles.
COPY pkg/ ./pkg/
COPY proto/ ./proto/
COPY services/ ./services/
COPY functions/ ./functions/

WORKDIR /src/${MODULE_PATH}
# GOWORK=off so the build uses each module's go.mod + replace directives, not
# the (gitignored, dev-only) workspace file.
ENV GOWORK=off CGO_ENABLED=0
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /server
USER nonroot:nonroot
ENTRYPOINT ["/server"]
