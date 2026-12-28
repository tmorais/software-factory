# The intake targets take free text: their command-line variables are taken literally and kept out of MAKEFLAGS.
# Keep this first, before anything that could expand one.
# The goal list must be the one make builds from its arguments.
ifneq ($(filter command environment,$(origin MAKECMDGOALS)),)
$(error MAKECMDGOALS is set on the command line or in your environment; unset it)
endif
ifneq ($(filter intake-%,$(MAKECMDGOALS)),)
$(foreach intake_guard_var,$(.VARIABLES),$(if $(filter command line,$(origin $(intake_guard_var))),$(eval override $(intake_guard_var) := $$(value $(intake_guard_var)))))
override MAKEOVERRIDES =
# A decision never takes its publish target from the environment.
ifneq ($(filter intake-decide,$(MAKECMDGOALS)),)
ifneq ($(filter environment,$(origin TARGET)),)
$(error TARGET is set in your environment; pass TARGET= on the command line, or unset it)
endif
endif
endif

.PHONY: help ci-performance security verify test-verify-image test-verify-agent-image test-agent-isolation doctor setup setup-go setup-agents setup-env ollama-pull clean-setup test test-go test-e2e test-temporal-restart test-agents test-console test-integration test-pg test-intake up-intake intake-add intake-list intake-show intake-decide lint wo-from-spec up up-app up-otel jaeger egress-check build-images logs down run demo-create demo-sandbox demo-get demo-store demo-audit audit-verify store-reset kill unkill

# The GitHub App key overlay is layered on only when the key exists (step 4): a missing secret file would fail `up` for everyone.
COMPOSE := docker compose -f deploy/local/docker-compose.yml $(if $(wildcard deploy/local/secrets/github-app.pem),-f deploy/local/docker-compose.github-app.yml) $(if $(filter ci-runner-selfhost,$(FACTORY_CI_RUNNER_TARGET)),-f deploy/local/docker-compose.selfhost.yml)
WO     ?= examples/workorders/dependency-upgrade.json
ID      ?= wo-2026-000123
VENV    := agents/.venv
ENV     := deploy/local/.env
# Agent tests use the project venv when it exists (make setup), else whatever `python` is on PATH.
PG_DSN  ?= postgres://factory:factory@localhost:5432/factory?sslmode=disable
# host:port only, for logs: the DSN itself is never echoed (spec 59, S59-4).
PG_HOSTPORT = $(firstword $(subst /, ,$(lastword $(subst @, ,$(firstword $(subst ?, ,$(PG_DSN)))))))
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
	@scripts/intake-key.sh $(ENV)

ollama-pull: ## Pull the Ollama model named in deploy/local/.env (FACTORY_MODEL_ID, default qwen3.8:27b, ~17 GB)
	@M=$$(sed -n 's/^FACTORY_MODEL_ID=//p' $(ENV) 2>/dev/null | tail -1); ollama pull $${M:-qwen3.8:27b}

clean-setup: ## Remove agents/.venv (keeps .env)
	rm -rf $(VENV)

## --- Tests ---

# The Work Order's verification_command for this repo (spec 62). Runs in the ci-runner-selfhost image with no network
# and no .git: lint + Go unit + Python unit. Never e2e, Postgres or Docker. -count=1 and no pytest cache keep it
# deterministic and free of writes outside /tmp.
verify: lint ## Lint + Go unit + Python unit (no network, no .git, no Docker; the ci-runner command)
	go test -count=1 ./...
	cd agents && $(PY) -P -m pytest -q -p no:cacheprovider

test-verify-image: ## Build ci-runner-selfhost and run `make verify` in it with no network, read-only rootfs (spec 62)
	scripts/test-verify-image.sh

test-verify-agent-image: ## Run `make verify` in the self-hosting agent image as compose runs it (spec 230)
	scripts/test-verify-agent-image.sh

test-agent-isolation: ## Model gateway, agent token and command environment in real containers, fake upstream and keys (spec 298)
	scripts/test-agent-isolation.sh

test: test-go test-agents ## Unit tests (Go + Python)

test-console: ## Console v1 (TypeScript): tsc strict build, then node:test on the compiled JS (needs Node 22+)
	cd console && npm ci --ignore-scripts --no-audit --no-fund && npm test

test-go: ## Go unit tests (CI sets GO_TEST_FLAGS=-count=1)
	go test $(GO_TEST_FLAGS) ./...

test-temporal-restart: ## Recover a gated run across Compose recreation (isolated Docker project)
	cd test/e2e && go test -tags compose -count=1 -v -run ^TestTemporalRestart$$ .

test-e2e: ## End-to-end with an in-process Temporal server (separate module)
	cd test/e2e && go test -count=1 ./...

test-agents: ## Strands agent kit tests
	cd agents && $(PY) -P -m pytest -q

test-integration: ## Kill switch against a running flagd (make up first)
	go test -count=1 -tags integration ./internal/killswitch/

test-pg: ## Postgres store contract, audit chain and lander lock tests against PG_DSN (make up first; CI uses a service container)
	@echo "test-pg: Postgres at $(PG_HOSTPORT)"
	@FACTORY_TEST_PG_DSN='$(PG_DSN)' go test -count=1 -v ./internal/workorder/pgstore/ ./internal/audit/pgaudit/ ./internal/lander/

test-intake: ## Intake store contract and restart test against the intake database (needs Docker; starts its own)
	@scripts/intake-test.sh

security: ## Pinned security scanners, counts only; ARGS=--details for reports, --self-test (spec 255, needs network)
	@PY=$$(scripts/find-python.sh) || (echo "no Python >= 3.12: brew install python@3.13" && exit 1); \
	  $$PY scripts/security_scan.py $(ARGS)

ci-performance: ## CI time of the ci workflow against its P99 objective; read-only unless ARGS=--act (spec 313, needs gh)
	@PY=$$(scripts/find-python.sh) || (echo "no Python >= 3.12: brew install python@3.13" && exit 1); \
	  $$PY scripts/ci_performance.py $(ARGS)

lint: ## gofmt + go vet + workflow actions pinned to commit SHAs
	@test -z "$$(gofmt -l . | grep -v '^test/e2e/' )" || (gofmt -l . && exit 1)
	go vet ./...
	go vet -tags intake ./internal/intake/...
	scripts/check-action-pins.sh

up: ## Start Temporal dev server, flagd and Postgres
	$(COMPOSE) up -d

# Gives factoryd the owner token digest: the configured one, else a throwaway token's for this stack (spec 320).
OWNER_DIGEST = digest="$$(scripts/demo-token.sh digest)" && FACTORY_DECISION_OWNER_SHA256="$$digest"
# One token per stack between factoryd and the agent services: factoryd gets it, they get its digest (spec 298).
AGENT_AUTH = agent_token="$$(scripts/agent-token.sh token)" && agent_digest="$$(scripts/agent-token.sh digest)" && \
	export FACTORY_AGENT_TOKEN="$$agent_token" FACTORY_AGENT_TOKEN_SHA256="$$agent_digest" &&

up-app: ## Build and start everything in containers (temporal, flagd, postgres, factoryd :8080, agent :8090, console :8088, egress proxies); stop `make run` first
	$(AGENT_AUTH) $(OWNER_DIGEST) $(COMPOSE) --profile app up -d --build --wait

up-otel: ## up-app plus OpenTelemetry Collector and Jaeger (UI http://localhost:16686); factoryd and the agent export traces and metrics (ADR-0019)
	$(AGENT_AUTH) $(OWNER_DIGEST) FACTORY_JAEGER_QUERY=http://jaeger:16686 FACTORY_OTEL_GRPC=http://otel-collector:4317 FACTORY_OTEL_HTTP=http://otel-collector:4318 $(COMPOSE) --profile app --profile otel up -d --build --wait

jaeger: ## Open the Jaeger UI (needs make up-otel)
	@open http://localhost:16686 2>/dev/null || xdg-open http://localhost:16686 2>/dev/null || echo "http://localhost:16686"

egress-check: ## Prove from inside the containers that egress is allow-listed (make up-app first; EGRESS_CHECK_SKIP_MODEL=1 without Ollama; ADR-0020)
	@COMPOSE='$(COMPOSE)' scripts/egress-check.sh

build-images: ## Build the factoryd, agent and console images
	$(COMPOSE) --profile app build

logs: ## Tail logs of the containerized stack
	$(COMPOSE) --profile app --profile otel logs -f --tail=50

down: ## Stop the local stack (all profiles)
	$(COMPOSE) --profile app --profile otel --profile intake down
	@scripts/demo-token.sh remove
	@scripts/agent-token.sh remove

run: ## Run Factory API + worker (hybrid agent by default, FACTORY_AGENT=fake for demos, fakes for CI, risk, merge; FACTORY_LANDER=github squash-merges for real and needs FACTORY_CI=container and FACTORY_RISK=rules; FACTORY_RISK=rules with FACTORY_AGENT=http scores the real diff; FACTORY_STORE=postgres / FACTORY_AUDIT=postgres to use the Compose Postgres)
	$(AGENT_AUTH) $(OWNER_DIGEST) go run ./cmd/factoryd

## --- Feedback intake (spec 278, ADR-0028) ---

up-intake: ## Start the app profile with the feedback inbox on (needs GitHub credentials in deploy/local/.env and the owner token digest)
	$(AGENT_AUTH) FACTORY_INTAKE=dynamodb $(COMPOSE) --profile app --profile intake up -d --build --wait

# Values reach scripts/intake.py through the environment, unexpanded (see the guard at the top of this file): user
# text never becomes part of a shell command.
intake-add intake-list intake-show intake-decide: export INTAKE_FILE = $(value FILE)
intake-add intake-list intake-show intake-decide: export INTAKE_TARGET = $(value TARGET)
intake-add intake-list intake-show intake-decide: export INTAKE_GROUP = $(value GROUP)
intake-add intake-list intake-show intake-decide: export INTAKE_REF = $(value REF)
intake-add intake-list intake-show intake-decide: export INTAKE_URL = $(value URL)
intake-add intake-list intake-show intake-decide: export INTAKE_PRIVATE = $(value PRIVATE)
intake-add intake-list intake-show intake-decide: export INTAKE_STATE = $(value STATE)
intake-add intake-list intake-show intake-decide: export INTAKE_LIMIT = $(value LIMIT)
intake-add intake-list intake-show intake-decide: export INTAKE_CURSOR = $(value CURSOR)
intake-add intake-list intake-show intake-decide: export INTAKE_ID = $(if $(filter override,$(origin ID)),$(value ID))
intake-add intake-list intake-show intake-decide: export INTAKE_ACTION = $(value ACTION)
intake-add intake-list intake-show intake-decide: export INTAKE_REV = $(value REV)
intake-add intake-list intake-show intake-decide: export INTAKE_CLASS = $(value CLASS)
intake-add intake-list intake-show intake-decide: export INTAKE_UNTIL = $(value UNTIL)
intake-add intake-list intake-show intake-decide: export INTAKE_OF = $(value OF)
intake-add intake-list intake-show intake-decide: export INTAKE_API = $(value API)
intake-add intake-list intake-show intake-decide: export INTAKE_KEYCHAIN = $(value KEYCHAIN)

# With KEYCHAIN=item the token goes from the Keychain straight into the CLI's stdin.
intake_cli = if [ -n "$$INTAKE_KEYCHAIN" ]; then /usr/bin/security find-generic-password -s "$$INTAKE_KEYCHAIN" -w | python3 scripts/intake.py $(1); \
	else python3 scripts/intake.py $(1); fi

intake-add: ## Record feedback: FILE=f (title on line 1) [GROUP= REF= URL= TARGET= PRIVATE=1 KEYCHAIN=item]
	@$(call intake_cli,add)

intake-list: ## List candidates [STATE= LIMIT= CURSOR=]
	@$(call intake_cli,list)

intake-show: ## Show a candidate and its evidence: ID=cand-…
	@$(call intake_cli,show)

intake-decide: ## Decide: ID= REV= ACTION=approve|decline|needs-info|snooze|duplicate [FILE= CLASS= TARGET= UNTIL= OF=]; approve needs TARGET=
	@$(call intake_cli,decide)

demo-create: ## Submit the example Work Order [KEYCHAIN=<item> with a configured owner digest]
	scripts/demo-token.sh header | curl -s --noproxy '*' -XPOST http://127.0.0.1:8080/v1/workorders -H @- -H 'content-type: application/json' --data @$(WO) | jq .

demo-console-start: ## Console demo (spec 93): private Postgres + Temporal + flagd + simulated worker on loopback 15432/17233/18013/18080, no credentials; Ctrl-C removes them. Never touches `make up`
	@scripts/console-demo.sh start

demo-console: ## Console demo: submit N (default 2, max 4) fresh simulated orders once, then exit
	@scripts/console-demo.sh submit $(or $(N),2)

demo-console-decide: ## Console demo: answer one demo order that is awaiting-human (ID=wo-YYYY-98NNNN VERDICT=approve|reject)
	@scripts/console-demo.sh decide '$(ID)' '$(VERDICT)'

demo-sandbox: ## Real agent run against the sandbox repo (FACTORY_AGENT=http + GitHub App or GITHUB_TOKEN in .env; see 01-local-profile.md)
	scripts/demo-token.sh header | curl -s --noproxy '*' -XPOST http://127.0.0.1:8080/v1/workorders -H @- -H 'content-type: application/json' --data @examples/workorders/sandbox-dependency-upgrade.json | jq .

demo-get: ## Show Work Order + live workflow state
	curl -s localhost:8080/v1/workorders/$(ID) | jq .

demo-store: ## Show Work Order records in the Compose Postgres (FACTORY_STORE=postgres)
	$(COMPOSE) exec -T postgres psql -U factory -d factory -c "SELECT id, status, run_id, updated_at, work_order->>'work_class' AS class FROM work_orders ORDER BY updated_at"

demo-audit: ## Show the audit chain for Work Order $(ID) in the Compose Postgres (FACTORY_AUDIT=postgres)
	$(COMPOSE) exec -T postgres psql -U factory -d factory -c "SELECT seq, type, sha, left(prev_hash, 12) AS prev_hash, left(hash, 12) AS hash, hash = encode(sha256(convert_to(prev_hash || event, 'UTF8')), 'hex') AS hash_ok, event::jsonb->'attrs'->>'reasons' AS risk_reasons, event::jsonb->'attrs'->>'outcome' AS gate_outcome, event::jsonb->'attrs'->>'policy_ids' AS policy_ids, event::jsonb->'attrs'->>'policy_version' AS policy_version FROM audit_events WHERE work_order_id = '$(ID)' ORDER BY seq"

wo-from-spec: ## Compile an Approved spec + its issue into a Work Order (ISSUE=n SPEC=docs/specs/n-slug.md WO_ID=wo-YYYY-NNNNNN [OUT=f ISSUE_FILE=f CONFIG=f])
	@go run ./cmd/wocompile -issue '$(ISSUE)' -spec '$(SPEC)' -id '$(WO_ID)' $(if $(OUT),-out '$(OUT)') $(if $(ISSUE_FILE),-issue-file '$(ISSUE_FILE)') $(if $(CONFIG),-config '$(CONFIG)')

audit-verify: ## Walk the whole audit chain in PG_DSN; non-zero exit on the first broken link
	go run ./cmd/auditverify -pg-dsn '$(PG_DSN)'

store-reset: ## Delete all Work Order records from the Compose Postgres (they survive make down; demo IDs then 409). Audit is append-only: never reset
	$(COMPOSE) exec -T postgres psql -U factory -d factory -c "TRUNCATE work_orders"
