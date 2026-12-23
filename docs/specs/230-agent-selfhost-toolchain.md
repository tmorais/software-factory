# Spec 230: the self-hosting agent can run `make verify`

| Field | Value |
|---|---|
| Issue | #230 |
| Pillar / ADR | P03 / ADR-0014, ADR-0020, ADR-0025 |
| Status | Implemented |

## Problem
The agent's `verify` tool runs the Work Order's `verification_command` in its own container. For self-hosting that is
`make verify` (spec 62), but only the CI runner has Go and pytest, so verify fails on every self-hosting order whatever
the agent wrote. The agent then works blind and may damage good code trying to fix an unfixable failure.

## Scope
- **In:** an `agent-selfhost` image target; its selection by the self-hosting compose overlay; an image test and the CI job that runs it (#235).
- **Out:** any change to the default agent image, to `frontier`, to networks, the proxy or the environment allowlist;
  new dependencies; making the CI job a required check (rulesets belong to the owner).

## Contract
- Image target `agent-selfhost` in `deploy/docker/agent.Dockerfile`: `FROM ci-runner-selfhost` (same digest-pinned Go,
  prefetched modules, `agents[local]` and pytest, `GOPROXY=off` and other Go settings, port, healthcheck, user
  `10001:10001`) with the agent's entrypoint. No stage is copied.
- `deploy/local/docker-compose.selfhost.yml` (layered on only when `FACTORY_CI_RUNNER_TARGET=ci-runner-selfhost`)
  builds `agent-upgrader` from that target, tags it `software-factory/agent-upgrader-selfhost:local` and adds the same
  exec tmpfs `/gotmp` the CI runner has. Nothing else about the service changes.
- `make test-verify-agent-image` (`scripts/test-verify-agent-image.sh`): builds `agent` and `agent-selfhost` and runs
  the image scenarios. `IMAGE` and `BASE_IMAGE` override the tags it builds.
- CI job `agent-image` in `.github/workflows/ci.yml` runs that make target on every PR and push to `main`, with no
  secrets and `contents: read`. It reports but does not block until the owner adds it to the required checks.

## Scenarios

### S230-1: verify passes in the self-hosting agent
- **Given** the `agent-selfhost` image run as compose runs `agent-upgrader` (user 10001, read-only root, cap_drop ALL,
  no-new-privileges, `/tmp` and exec `/gotmp` tmpfs, `/workspace` volume, the service's environment names with
  synthetic values) with `--network none` and a tree with no `.git`
- **When** the agent's verify (`Workspace.verify_detailed`) runs `make verify`
- **Then** it passes with `GOPROXY=off`
- **Test level:** image (`scripts/test-verify-agent-image.sh`)

### S230-2: broken work fails
- **Given** the same container and a tree with a failing Go test, or a failing Python test
- **When** verify runs
- **Then** it fails and the output names that test's failure
- **Test level:** image

### S230-3: still the agent
- **Given** both agent images
- **When** they are inspected and `agent-selfhost` is started with its own entrypoint and no network
- **Then** entrypoint, healthcheck, exposed port and user are equal, every Python and system package of `agent` is
  present, and `/ping` answers
- **Test level:** image

### S230-4: the default agent is unchanged
- **Given** the `agent` target
- **When** it is built
- **Then** it has no Go and no pytest, and the base compose file still selects it under its own tag
- **Test level:** image; unit (`agents/tests/test_agent_selfhost.py`, `deploy/local/self_profile_test.go`)

### S230-5: only the self-hosting profile selects it
- **Given** the compose files rendered without and with the self-hosting overlay
- **When** `agent-upgrader` is compared
- **Then** only the build target, the image tag and the added `/gotmp` tmpfs differ; networks, proxy, environment,
  `/tmp`, read-only root, capabilities and security options are the same
- **Test level:** unit (`deploy/local/self_profile_test.go`)

### S230-6: CI runs the image scenarios
- **Given** a pull request or a push to `main`
- **When** the `agent-image` job runs
- **Then** it runs S230-1 to S230-4 on a GitHub runner and fails if any of them fails
- **Test level:** CI (`.github/workflows/ci.yml`)

### S230-7: an unreadable image fails the test
- **Given** an agent image whose inspection fails, or whose Python or system package list fails or is empty
- **When** the image test compares the two images
- **Then** it exits non-zero and names the image it could not read
- **Test level:** unit (`agents/tests/test_agent_selfhost.py`, with a stand-in `docker`)

## Non-functional
- **Network:** nothing is downloaded at run time. Changing `go.mod`, `go.sum` or `agents/pyproject.toml` needs an image
  rebuild, or verify fails offline (fail closed).
- **Security:** `/gotmp` is the only added writable and executable path, sized 1g as on the CI runner.
- **Versions:** `agents/pyproject.toml` gives lower bounds, so package versions follow the build time of each layer;
  the two images match when both install layers are built together, not necessarily when one comes from older cache.
- **Size:** the self-hosting agent image is about as large as `ci-runner-selfhost` (about 1.3 GB).

## Open questions
None.
