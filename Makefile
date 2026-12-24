# tidekeeper Makefile.
# Every target runs inside the development container (build/Dockerfile.dev).
# From the host, targets re-execute themselves in that container; inside it
# (TK_DEV=1) they run directly. Logic lives in hack/*.sh. No TTY is allocated
# (only dev-shell gets one): with a TTY Docker merges stderr into stdout, which
# would mix logs into piped JSON output.

SHELL        := /bin/bash
DEV_IMAGE    ?= tidekeeper-dev:local
PROVIDER     ?= oci
FUZZTIME     ?= 10s

# Targets that talk to the local registry join its network namespace
# (DEV_NETWORK), so "localhost:5000" means the same inside the development
# container, on the host and in CI.
REGISTRY_NET := container:tidekeeper-registry

ifeq ($(TK_DEV),1)
DEV =
else
DEV = docker run --rm $(if $(DEV_NETWORK),--network $(DEV_NETWORK)) \
	-v "$(CURDIR)":/src -w /src \
	-v tidekeeper-gomod:/go/pkg/mod -v tidekeeper-gocache:/root/.cache/go-build \
	-v tidekeeper-trivy:/root/.cache/trivy \
	-v /var/run/docker.sock:/var/run/docker.sock \
	-e TK_DEV=1 -e PROVIDER=$(PROVIDER) -e FUZZTIME=$(FUZZTIME) -e TK_HOST_SRC="$(CURDIR)" \
	$(DEV_IMAGE)
endif

.DEFAULT_GOAL := help

.PHONY: help
help: ## List targets
	@grep -hE '^[a-zA-Z0-9_-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-18s %s\n", $$1, $$2}'

## --- Development container ---------------------------------------------
.PHONY: dev-image dev-shell
dev-image: ## Build the development image
	docker build -f build/Dockerfile.dev -t $(DEV_IMAGE) .
dev-shell: dev-image ## Open a shell in the development container
	docker run --rm -it -v "$(CURDIR)":/src -w /src \
		-v tidekeeper-gomod:/go/pkg/mod -v tidekeeper-gocache:/root/.cache/go-build \
		-v /var/run/docker.sock:/var/run/docker.sock -e TK_DEV=1 $(DEV_IMAGE) bash

## --- Build ------------------------------------------------------------------
.PHONY: build build-all sizes
build: ## Build one provider binary for the current platform (PROVIDER=oci)
	$(DEV) hack/build.sh "$(PROVIDER)"
build-all: ## Build every binary for every release platform
	$(DEV) hack/build.sh --all
sizes: ## Build all binaries and print their sizes
	$(DEV) hack/sizes.sh

## --- Quality ----------------------------------------------------------------
.PHONY: lint vuln deps cover
lint: ## golangci-lint, hadolint, yamllint, actionlint, markdownlint, helm lint
	$(DEV) hack/lint.sh
vuln: ## govulncheck per module and Trivy filesystem scan
	$(DEV) hack/vuln.sh
deps: ## Dependency report per binary and dependency policy checks
	$(DEV) hack/deps.sh
cover: ## Coverage with thresholds (ADR 0019)
	$(DEV) hack/cover.sh

## --- Tests ------------------------------------------------------------------
.PHONY: chart-schema chart-docs test-unit test-race test-fuzz test-contract test-integration test-zot test-harbor test-usage test-e2e test-chart test-security test-wizard test-all
test-unit: ## Unit tests for every module
	$(DEV) hack/test.sh unit
test-race: ## Unit tests with the race detector
	$(DEV) hack/test.sh race
test-fuzz: ## Run every fuzz target for FUZZTIME
	$(DEV) hack/test.sh fuzz
test-contract: ## Provider contract tests against recorded/spec-shaped HTTP fixtures
	$(DEV) hack/test.sh contract
test-integration: DEV_NETWORK = $(REGISTRY_NET)
test-integration: ## Tests against the local OCI registry (needs registry-up)
	$(DEV) hack/test.sh integration
test-zot: DEV_NETWORK = container:tidekeeper-zot
test-zot: ## The integration tests against Zot, which has the referrers API (needs zot-up)
	$(DEV) env TK_REGISTRY=localhost:5000 hack/test.sh integration
test-harbor: DEV_NETWORK = container:nginx
test-harbor: ## Harbor adapter tests against the local Harbor (needs harbor-up)
	$(DEV) env TK_HARBOR_ADMIN_PASSWORD="$$(cat tmp/harbor/admin.password 2>/dev/null)" hack/test.sh harbor
test-usage: DEV_NETWORK = kind
test-usage: ## Cluster tests against kind: cluster preflight and the usage collector (needs kind-up; registry-up optional)
	$(DEV) hack/test.sh usage
test-e2e: DEV_NETWORK = kind
test-e2e: ## Chart end-to-end test in kind against registry:3, Job, CronJob and Deployment modes (needs kind-up, registry-up)
	$(DEV) hack/test.sh e2e
test-chart: ## Chart: schema and README up to date, lint, unittest, kubeconform, Go/Helm parity
	$(DEV) hack/test.sh chart
chart-schema: ## Regenerate charts/tidekeeper/values.schema.json from the config schema
	$(DEV) hack/chart.sh schema
chart-docs: ## Regenerate charts/tidekeeper/README.md (helm-docs)
	$(DEV) hack/chart.sh docs
test-security: ## Secret scanning and the security invariants of test/security (secrets, deletes by digest, redirects, token realms, fail-closed usage)
	$(DEV) hack/test.sh security
test-wizard: ## init wizard: answer files per provider must produce valid configurations
	$(DEV) hack/test.sh wizard
test-all: ## Every test suite implemented so far
	$(DEV) hack/test.sh all

## --- Run --------------------------------------------------------------------
.PHONY: demo validate-config preflight run-local
demo: ## Offline plan of the samples (FORMAT=table|markdown|json DEMO_CONFIG=file DEMO_REGISTRY=name|all DEMO_ARGS=flags)
	@$(DEV) env DEMO_CONFIG=$(DEMO_CONFIG) DEMO_REGISTRY=$(DEMO_REGISTRY) hack/demo.sh $(or $(FORMAT),table) $(DEMO_ARGS)
validate-config: ## Validate every example with the built binaries
	$(DEV) hack/validate-examples.sh
preflight: DEV_NETWORK = $(REGISTRY_NET)
preflight: ## Seed the local registry and run preflight (phases 1-6) against it
	$(DEV) env FORMAT=$(FORMAT) hack/run-local.sh preflight
run-local: DEV_NETWORK = $(REGISTRY_NET)
run-local: ## Seed the local registry and plan against it (needs registry-up)
	$(DEV) env FORMAT=$(FORMAT) hack/run-local.sh plan

## --- Local infrastructure ----------------------------------------------------
.PHONY: registry-up registry-ls registry-down zot-up zot-down harbor-up harbor-down kind-up kind-down
registry-up: ## Start distribution/distribution on localhost:5000 (deletes enabled)
	$(DEV) hack/registry.sh up
registry-ls: DEV_NETWORK = $(REGISTRY_NET)
registry-ls: ## List the local registry: repository, tag, digest, kind, created (REPO=prefix)
	$(DEV) env REPO=$(REPO) hack/registry-ls.sh
zot-up: ## Start Zot on localhost:5001, a second registry with the referrers API (for test-zot)
	$(DEV) hack/zot.sh up
zot-down: ## Stop Zot
	$(DEV) hack/zot.sh down
registry-down: ## Stop the local registry
	$(DEV) hack/registry.sh down
harbor-up: ## Start a throwaway local Harbor on :8090 for the Harbor adapter (host; amd64 images)
	hack/harbor.sh up
harbor-down: ## Stop the local Harbor
	hack/harbor.sh down
kind-up: ## Create the kind cluster "tidekeeper"
	$(DEV) hack/kind.sh up
kind-down: ## Delete the kind cluster "tidekeeper"
	$(DEV) hack/kind.sh down

## --- Docs and release --------------------------------------------------------
.PHONY: docs demos illustrations release release-dry-run release-modules clean
illustrations: ## Draw the isometric diagrams, SVG and animated GIF (SCENE=name for one)
	$(DEV) env SCENE=$(SCENE) hack/illustrations.sh
demos: DEV_NETWORK = $(REGISTRY_NET)
demos: ## Record the documentation GIFs with VHS (needs registry-up; DEMO=name for one)
	$(DEV) env DEMO=$(DEMO) hack/demos.sh
docs: ## Regenerate docs/reference, the chart schema and README (CHECK=1: fail if they change)
	$(DEV) env CHECK=$(CHECK) hack/docs.sh
release: ## Release assets for the release workflow (binaries, SBOMs, chart, checksums; no signing, no images)
	$(DEV) env VERSION=$(VERSION) PUBLISH=1 hack/release.sh
release-dry-run: DEV_NETWORK = $(REGISTRY_NET)
release-dry-run: ## Every binary and platform, SBOMs, chart, checksums and images, signed with a test key and verified; images scanned (needs registry-up)
	$(DEV) env VERSION=$(VERSION) hack/release.sh
release-modules: ## Tag the nested Go modules so every binary installs with go install @version (VERSION=vX.Y.Z PUSH=1 in the release workflow; otherwise a dry run on a scratch clone)
	$(DEV) hack/release-modules.sh $(if $(PUSH),$(VERSION) --push,--dry-run)
clean: ## Remove build output
	rm -rf bin dist coverage.out
