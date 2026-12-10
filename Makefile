# Everyday commands. Go and Node run from containers when they are not installed.
.PHONY: help test test-go test-insights test-web lint fmt build

GO_IMAGE   ?= golang:1.25
NODE_IMAGE ?= node:22-alpine
GO   = $(if $(shell command -v go),go,docker run --rm -v $(CURDIR):/src -w /src $(GO_IMAGE) go)
NPM  = $(if $(shell command -v npm),npm,docker run --rm -v $(CURDIR)/web:/app -w /app $(NODE_IMAGE) npm)

help:
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-16s %s\n", $$1, $$2}'

test: test-go test-insights test-web ## run every test suite

test-go: ## Go: vet and race tests (fsagent uid tests need root)
	$(GO) vet ./cmd/... ./internal/...
	$(GO) test -race ./cmd/... ./internal/...

test-insights: ## Python: lint, format check and tests in the image's test stage
	docker build -q --target test services/insights > /dev/null && echo "insights: ok"

test-web: ## web: unit tests, typecheck, lint
	$(NPM) test && $(NPM) run typecheck && $(NPM) run lint

fmt: ## format Go code
	$(GO) fmt ./cmd/... ./internal/...

build: ## build every container image
	docker compose -f deploy/docker-compose.yml --env-file deploy/mobile.env.example build
