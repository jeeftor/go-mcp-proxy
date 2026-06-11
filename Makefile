.PHONY: help check test blackbox live-smoke build release-check release-snapshot container-snapshot release clean

GOCACHE ?= $(CURDIR)/.cache/go-build
GOMODCACHE ?= $(CURDIR)/.cache/gomod
GOENV = GOSUMDB=off GOCACHE=$(GOCACHE) GOMODCACHE=$(GOMODCACHE)
GORELEASER ?= go run github.com/goreleaser/goreleaser/v2@v2.16.0

help: ## Show available targets.
	@awk 'BEGIN {FS = ":.*##"} /^[a-zA-Z0-9_-]+:.*##/ {printf "%-12s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

check: test blackbox build release-check ## Run the standard verification suite.

test: ## Run Go tests.
	$(GOENV) go test ./...

blackbox: ## Run binary-level CLI tests.
	$(GOENV) go test ./test/blackbox -count=1

live-smoke: ## Run the gated live remote MCP smoke test.
	$(GOENV) go test ./test/live -count=1

build: ## Build go-mcp-proxy.
	$(GOENV) go build -o bin/go-mcp-proxy .

release-check: ## Validate the GoReleaser configuration.
	$(GOENV) $(GORELEASER) check

release-snapshot: ## Build local snapshot release artifacts without Docker images.
	$(GOENV) $(GORELEASER) release --snapshot --clean --skip=docker

container-snapshot: ## Build local snapshot release artifacts and Docker images.
	$(GOENV) $(GORELEASER) release --snapshot --clean

release: ## Build tagged release artifacts with GoReleaser.
	$(GOENV) $(GORELEASER) release --clean

clean: ## Remove local build outputs and caches.
	rm -rf bin dist .cache
