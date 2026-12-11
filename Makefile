.PHONY: help test test-go test-e2e test-agents test-integration lint up down run demo-create demo-get kill unkill

COMPOSE := docker compose -f deploy/local/docker-compose.yml
WO      ?= examples/workorders/dependency-upgrade.json
ID      ?= wo-2026-000123

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-18s %s\n",$$1,$$2}'

test: test-go test-agents ## Unit tests (Go + Python)

test-go: ## Go unit tests
	go test ./...

test-e2e: ## End-to-end with an in-process Temporal server (separate module)
	cd test/e2e && go test -count=1 ./...

test-agents: ## Strands agent kit tests
	cd agents && python -m pytest -q

test-integration: ## Kill switch against a running flagd (make up first)
	go test -count=1 -tags integration ./internal/killswitch/

lint: ## gofmt + go vet
	@test -z "$$(gofmt -l . | grep -v '^test/e2e/' )" || (gofmt -l . && exit 1)
	go vet ./...

up: ## Start Temporal dev server and flagd
	$(COMPOSE) up -d

down: ## Stop the local stack
	$(COMPOSE) down

run: ## Run Factory API + worker (fakes for agent, CI, risk, merge)
	go run ./cmd/factoryd

demo-create: ## Submit the example Work Order
	curl -s -XPOST localhost:8080/v1/workorders -H 'content-type: application/json' --data @$(WO) | jq .

demo-get: ## Show Work Order + live workflow state
	curl -s localhost:8080/v1/workorders/$(ID) | jq .
