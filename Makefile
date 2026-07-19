# kilao — local Kubernetes learning stack
#
# Monorepo: each service is its own Go module under services/<name>/.
# Go targets iterate over discovered modules (services/*/go.mod) and no-op
# gracefully until the first service lands (Phase-1 MVP, task 4+).
#
# Cross-platform: developed on macOS, must also run on Ubuntu 26.04. Keep
# OS-specific package installs behind scripts/ (brew vs apt); the targets
# below are OS-agnostic.

SHELL := /bin/bash
.DEFAULT_GOAL := help

# Space-separated list of Go module directories — services, serverless
# functions AND the shared pkg library — so lint/test/security/tidy cover every
# module (R8).
GO_MODULES := $(shell find services functions pkg -name go.mod -maxdepth 2 -exec dirname {} \; 2>/dev/null)

# Modules that produce runnable binaries (services + functions). Excludes the
# library-only pkg module, which has no main package (`go build -o bin/ ./...`
# would fail with "no main packages to build").
BUILD_MODULES := $(shell find services functions -name go.mod -maxdepth 2 -exec dirname {} \; 2>/dev/null)

KIND_CLUSTER ?= kilao
KIND_CONFIG  ?= clusters/kind/kind-config.yaml

## ---- Go (per-module) ----------------------------------------------------

.PHONY: lint
lint: ## Run golangci-lint v2 across all service modules
	@if [ -z "$(GO_MODULES)" ]; then echo "no Go modules yet — skipping"; exit 0; fi
	@for m in $(GO_MODULES); do echo ">> lint $$m"; (cd $$m && golangci-lint run ./...) || exit 1; done

.PHONY: test
test: ## Run go test -race across all service modules
	@if [ -z "$(GO_MODULES)" ]; then echo "no Go modules yet — skipping"; exit 0; fi
	@for m in $(GO_MODULES); do echo ">> test $$m"; (cd $$m && go test -race ./...) || exit 1; done

# GOVULN_TOOLCHAIN pins the Go toolchain govulncheck analyzes against, so the
# security gate reflects our code — not whichever stdlib patch a dev happens to
# have. Bump this to the latest 1.26.x as stdlib advisories are fixed upstream.
GOVULN_TOOLCHAIN ?= go1.26.5

.PHONY: security
security: ## Run govulncheck across all service modules (tngai-security-gate)
	@if [ -z "$(GO_MODULES)" ]; then echo "no Go modules yet — skipping"; exit 0; fi
	@for m in $(GO_MODULES); do echo ">> govulncheck $$m (GOTOOLCHAIN=$(GOVULN_TOOLCHAIN))"; (cd $$m && GOTOOLCHAIN=$(GOVULN_TOOLCHAIN) govulncheck ./...) || exit 1; done

.PHONY: mutation
mutation: ## Run mutation testing across all service modules (tngai-mutation-gate; opt-in)
	@if [ -z "$(GO_MODULES)" ]; then echo "no Go modules yet — skipping"; exit 0; fi
	@for m in $(GO_MODULES); do echo ">> gremlins $$m"; (cd $$m && gremlins unleash ./...) || exit 1; done

.PHONY: build
build: ## Build all service binaries into bin/
	@if [ -z "$(BUILD_MODULES)" ]; then echo "no Go modules yet — skipping"; exit 0; fi
	@for m in $(BUILD_MODULES); do echo ">> build $$m"; (cd $$m && go build -o ../../bin/ ./...) || exit 1; done

.PHONY: tidy
tidy: ## go mod tidy across all service modules
	@for m in $(GO_MODULES); do echo ">> tidy $$m"; (cd $$m && go mod tidy); done

.PHONY: migrate-create
migrate-create: ## Scaffold the next migration pair (usage: make migrate-create name=add_foo svc=order-svc)
	@if [ -z "$(name)" ] || [ -z "$(svc)" ]; then \
		echo "usage: make migrate-create name=<migration_name> svc=<service>"; exit 1; \
	fi
	@dir="services/$(svc)/migrations"; \
	if [ ! -d "$$dir" ]; then echo "no migrations dir: $$dir"; exit 1; fi; \
	last=$$(ls "$$dir" 2>/dev/null | grep -Eo '^[0-9]{6}' | sort -n | tail -1); \
	next=$$(printf '%06d' $$(( 10#$${last:-0} + 1 ))); \
	up="$$dir/$${next}_$(name).up.sql"; down="$$dir/$${next}_$(name).down.sql"; \
	touch "$$up" "$$down"; \
	echo "created $$up"; echo "created $$down"

## ---- Cluster / platform -------------------------------------------------

HELMFILE ?= deploy/helmfile.yaml

.PHONY: bootstrap
bootstrap: ## Install the local toolchain (kind/kubectl/helm/helmfile) — OS-specific, via scripts/
	bash scripts/bootstrap.sh

.PHONY: up
up: ## Create the local kind cluster (idempotent)
	@if kind get clusters 2>/dev/null | grep -qx "$(KIND_CLUSTER)"; then \
		echo "kind cluster '$(KIND_CLUSTER)' already exists — skipping create"; \
	else \
		kind create cluster --name $(KIND_CLUSTER) --config $(KIND_CONFIG); \
	fi
	@echo "next: run 'make platform' to install metrics-server (and later releases) via Helmfile"

.PHONY: lb
lb: ## Run cloud-provider-kind so Traefik's LoadBalancer gets an external IP (foreground; sudo on macOS)
	bash scripts/cloud-provider-kind.sh

.PHONY: resize-demo
resize-demo: ## Demonstrate in-place pod resize (api-gateway CPU request, no restart)
	bash scripts/resize-demo.sh

.PHONY: karpenter-kwok
karpenter-kwok: ## Build+apply the real Karpenter controller vs KWOK simulated nodes (task 12)
	bash scripts/karpenter-kwok.sh apply

.PHONY: karpenter-kwok-delete
karpenter-kwok-delete: ## Tear down the Karpenter kwok provider + KWOK controller
	bash scripts/karpenter-kwok.sh delete

.PHONY: node-provision
node-provision: ## Demo: taint real nodes + pending pods -> Karpenter provisions KWOK nodes
	bash scripts/node-demo.sh provision

.PHONY: node-consolidate
node-consolidate: ## Demo: delete workload + untaint -> Karpenter consolidates/terminates KWOK nodes
	bash scripts/node-demo.sh consolidate

.PHONY: descheduler-run
descheduler-run: ## Trigger a one-shot Descheduler run (HighNodeUtilization re-pack)
	kubectl -n kube-system create job --from=cronjob/descheduler descheduler-run-$$$$ \
		&& echo "watch: kubectl -n kube-system logs -l app.kubernetes.io/name=descheduler -f"

.PHONY: optimization-loop
optimization-loop: ## Demo: rightsize -> in-place resize -> Descheduler re-pack -> OpenCost cost drop (task 13)
	bash scripts/optimization-loop.sh loop

.PHONY: keda-scale-demo
keda-scale-demo: ## Demo: KEDA scale-to-zero on inventory-svc (publish order.created via the app flow)
	bash scripts/optimization-loop.sh scale-to-zero

.PHONY: serverless-demo
serverless-demo: ## Demo (task 14): call the echo Knative Service, watch it cold-start 0->1->0 (R2)
	bash scripts/serverless-demo.sh rest

.PHONY: serverless-event-demo
serverless-event-demo: ## Demo (task 14): POST /orders -> order-bridge -> Broker -> order-receipt (R4)
	bash scripts/serverless-demo.sh event

.PHONY: serverless-cost
serverless-cost: ## Demo (task 14): contrast the scale-to-zero echo ksvc vs the always-on twin (R6)
	bash scripts/serverless-demo.sh cost

.PHONY: serverless-status
serverless-status: ## Show the task-14 serverless objects (ksvc, broker, trigger, pods)
	bash scripts/serverless-demo.sh status

.PHONY: argocd-demo
argocd-demo: ## Demo (task 15, R2/R3): confirm demo-app Synced/Healthy, drift it, watch ArgoCD self-heal
	bash scripts/tier1-demo.sh argocd

.PHONY: eso-demo
eso-demo: ## Demo (task 15, R4/R5): show the ESO target Secret, patch the source, watch it re-sync
	bash scripts/tier1-demo.sh eso

.PHONY: resilience-demo
resilience-demo: ## Demo (task 15, R6/R7): enable the order-svc fault, trip the gateway breaker, point at Jaeger
	bash scripts/tier1-demo.sh resilience

.PHONY: saga-demo
saga-demo: ## Demo (tier2): POST /orders -> poll GET -> CONFIRMED (happy path) + payment-fault compensation -> CANCELLED
	bash scripts/tier2-demo.sh saga

.PHONY: outbox-demo
outbox-demo: ## Demo (tier2): enable APP_OUTBOX_FAULT on order-svc, POST /orders, restart with fault off -> backlog republishes
	bash scripts/tier2-demo.sh outbox

.PHONY: ratelimit-demo
ratelimit-demo: ## Demo (tier2): flood the api-gateway to exceed the token bucket and observe 429 Too Many Requests
	bash scripts/tier2-demo.sh ratelimit

.PHONY: platform
platform: ## Reconcile platform Helm releases (Helmfile) — metrics-server + observability
	# --skip-diff-on-install: first-time releases (e.g. kube-prometheus-stack) install their
	# CRDs during sync; helm-diff can't render the CR instances before those CRDs exist.
	helmfile -f $(HELMFILE) apply --skip-diff-on-install

# Application service images (task 6). Built from the shared deploy/Dockerfile
# with the repo root as build context (services use relative-path module
# replaces), kind-loaded (no registry), and pinned to a fixed :dev tag.
SERVICES     ?= api-gateway order-svc payment-svc inventory-svc notification-svc
# Serverless functions (task 14). Tagged dev.local/* so Knative skips tag->digest
# resolution for kind-loaded images (registries-skipping-tag-resolving).
FUNCTIONS    ?= echo order-bridge order-receipt
FUNC_PREFIX  ?= dev.local
IMAGE_TAG    ?= dev
DOCKERFILE   ?= deploy/Dockerfile

.PHONY: images
images: ## Build the service (kilao/<svc>) and function (dev.local/<fn>) images
	@for s in $(SERVICES); do \
		echo ">> build image kilao/$$s:$(IMAGE_TAG)"; \
		docker build -f $(DOCKERFILE) --build-arg SERVICE=$$s -t kilao/$$s:$(IMAGE_TAG) . || exit 1; \
	done
	@for f in $(FUNCTIONS); do \
		echo ">> build image $(FUNC_PREFIX)/$$f:$(IMAGE_TAG)"; \
		docker build -f $(DOCKERFILE) --build-arg MODULE_PATH=functions/$$f -t $(FUNC_PREFIX)/$$f:$(IMAGE_TAG) . || exit 1; \
	done

.PHONY: kind-load
kind-load: ## Load the service and function images into the kind cluster
	@for s in $(SERVICES); do \
		echo ">> kind load kilao/$$s:$(IMAGE_TAG)"; \
		kind load docker-image kilao/$$s:$(IMAGE_TAG) --name $(KIND_CLUSTER) || exit 1; \
	done
	@for f in $(FUNCTIONS); do \
		echo ">> kind load $(FUNC_PREFIX)/$$f:$(IMAGE_TAG)"; \
		kind load docker-image $(FUNC_PREFIX)/$$f:$(IMAGE_TAG) --name $(KIND_CLUSTER) || exit 1; \
	done

.PHONY: deploy
deploy: images kind-load ## Build service images, kind-load, and apply workloads (Helmfile)
	helmfile -f $(HELMFILE) apply --skip-diff-on-install

.PHONY: down
down: ## Delete the local kind cluster
	kind delete cluster --name $(KIND_CLUSTER)

## ---- Meta ---------------------------------------------------------------

.PHONY: help
help: ## Show this help
	@grep -hE '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'
