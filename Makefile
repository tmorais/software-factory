.PHONY: help doctor setup setup-go setup-agents setup-env ollama-pull clean-setup test test-go test-e2e test-agents test-integration lint up up-app build-images logs down run demo-create demo-sandbox demo-get kill unkill

COMPOSE := docker compose -f deploy/local/docker-compose.yml
WO      ?= examples/workorders/dependency-upgrade.json
ID      ?= wo-2026-000123
VENV    := agents/.venv
ENV     := deploy/local/.env
# Agent tests use the project venv when it exists (make setup), else whatever `python` is on PATH.
PY      := $(if $(wildcard $(VENV)/bin/python),$(abspath $(VENV))/bin/python,python)

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-18s %s\n",$$1,$$2}'

## --- Local machine setup (local profile, ADR-0014) ---

doctor: ## Check local dependencies (read-only)
	@scripts/doctor.sh

setup: setup-go setup-agents setup-env ## One-time local setup: Go modules, agent venv, .env, images
	$(COMPOSE) pull -q
	@echo; scripts/doctor.sh

setup-go: ## Download Go modules (root + e2e)
	@command -v go >/dev/null || (echo "go missing: brew install go" && exit 1)
	go mod download
	cd test/e2e && go mod download

setup-agents: ## Create agents/.venv with Python >= 3.12 and install agents[local,dev]
	@PY=$$(scripts/find-python.sh) || (echo "no Python >= 3.12: brew install python@3.13" && exit 1); \
	  test -x $(VENV)/bin/python || $$PY -m venv $(VENV); \
	  $(VENV)/bin/python -m pip install -q --upgrade pip; \
	  $(VENV)/bin/python -m pip install -q -e './agents[local,dev]'

setup-env: ## Create deploy/local/.env from .env.example (never overwrites)
	@test -f $(ENV) && echo "$(ENV) exists, leaving it" || (cp deploy/local/.env.example $(ENV) && echo "created $(ENV): review FACTORY_MODEL_PROVIDER")

ollama-pull: ## Pull the Ollama model named in deploy/local/.env (FACTORY_MODEL_ID, default gemma4:latest)
	@M=$$(sed -n 's/^FACTORY_MODEL_ID=//p' $(ENV) 2>/dev/null | tail -1); ollama pull $${M:-gemma4:latest}

clean-setup: ## Remove agents/.venv (keeps .env)
	rm -rf $(VENV)

## --- Tests ---

test: test-go test-agents ## Unit tests (Go + Python)

test-go: ## Go unit tests
	go test ./...

test-e2e: ## End-to-end with an in-process Temporal server (separate module)
	cd test/e2e && go test -count=1 ./...

test-agents: ## Strands agent kit tests
	cd agents && $(PY) -m pytest -q

test-integration: ## Kill switch against a running flagd (make up first)
	go test -count=1 -tags integration ./internal/killswitch/

lint: ## gofmt + go vet
	@test -z "$$(gofmt -l . | grep -v '^test/e2e/' )" || (gofmt -l . && exit 1)
	go vet ./...

up: ## Start Temporal dev server and flagd
	$(COMPOSE) up -d

up-app: ## Build and start everything in containers (temporal, flagd, factoryd :8080, agent :8090); stop `make run` first
	$(COMPOSE) --profile app up -d --build --wait

build-images: ## Build the factoryd and agent images
	$(COMPOSE) --profile app build

logs: ## Tail logs of the containerized stack
	$(COMPOSE) --profile app logs -f --tail=50

down: ## Stop the local stack (all profiles)
	$(COMPOSE) --profile app down

run: ## Run Factory API + worker (fakes for agent, CI, risk, merge)
	go run ./cmd/factoryd

demo-create: ## Submit the example Work Order
	curl -s -XPOST localhost:8080/v1/workorders -H 'content-type: application/json' --data @$(WO) | jq .

demo-sandbox: ## Real agent run against the sandbox repo (FACTORY_AGENT=http + GITHUB_TOKEN in .env; see 01-local-profile.md)
	curl -s -XPOST localhost:8080/v1/workorders -H 'content-type: application/json' --data @examples/workorders/sandbox-dependency-upgrade.json | jq .

demo-get: ## Show Work Order + live workflow state
	curl -s localhost:8080/v1/workorders/$(ID) | jq .
