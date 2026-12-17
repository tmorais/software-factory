# Spec 62: `make verify` and the ci-runner toolchain image

| Field | Value |
|---|---|
| Issue | #62 (sub-issue of #49, cutover exit row 3) |
| Pillar / ADR | P13 / ADR-0014, ADR-0020 (spec 49: `docs/specs/49-self-hosting.md`) |
| Status | Implemented |

## Problem
Self-hosting (spec 49) needs this repo to have a verification command the container CI can run: no network (the `ci`
network is `internal`, ADR-0020), no `.git` (`internal/cicontainer` checks out an exact SHA without git metadata), and
a toolchain in the image. Today there is no `verify` target and the `ci-runner` image has Python but no Go. The Work
Order fixes `plan.verification_command` to `make verify` (spec 49, section 2); the agent cannot change it
(invariant 7).

## Scope
- **In:** the `make verify` target; a `ci-runner-selfhost` image target with pinned Go and Python toolchains and
  pre-fetched Go modules and Python dependencies; digest-pinned base images; a no-network test of both; a note in
  `platform/01-local-profile.md`.
- **Out:** `.github/workflows/` wiring of the new test (guardrail path, see Open questions); switching the default
  `factoryd -ci=container` configuration to the new image (the `FACTORY_CI_RUNNER_TARGET` variable does it, the
  self-hosting env file is #49 row 2); e2e, Postgres and Docker-dependent tests in `verify`.

## Contract
- `make verify`: runs `lint`, `go test -count=1 ./...` and the agents pytest suite, in that order, and exits non-zero on
  the first failure. It does not run `test-e2e`, `test-pg`, `test-integration`, or anything that needs Docker.
- Image target `ci-runner-selfhost` in `deploy/docker/agent.Dockerfile`: `ci-runner` plus Go (`golang:1.26.12-trixie`,
  same Debian release as `python:3.13.18-slim`), the Go module cache pre-fetched from `go.mod`/`go.sum`
  (`GOMODCACHE=/opt/gomodcache`, `GOPROXY=off`, `GOTOOLCHAIN=local`) and the agents dependencies plus pytest. Both base
  images are pinned by digest. User `10001:10001`.
- Compose: `FACTORY_CI_RUNNER_TARGET` (default `ci-runner`) and `FACTORY_CI_RUNNER_IMAGE` (default
  `software-factory/ci-runner:local`) select the image for the `ci-runner` service. Defaults are unchanged: the
  default service keeps `/tmp` noexec (ADR-0020). `deploy/local/docker-compose.selfhost.yml`, layered on by the
  Makefile only when the target is `ci-runner-selfhost`, adds an exec tmpfs `/gotmp` (the image sets
  `GOTMPDIR=/gotmp`, since `go test` runs its test binaries from there).
- `make test-verify-image` (`scripts/test-verify-image.sh`): builds the target and runs the scenarios below in
  containers.

## Scenarios
### S62-1: `make verify` passes on a clean tree and fails on any failure
- **Given** the repo tree
- **When** `make verify` runs
- **Then** it runs lint, Go unit and Python unit tests and exits 0; a gofmt violation, a failing Go test or a failing
  Python test each make it exit non-zero
- **Test level:** unit (Makefile dry run, `agents/tests/test_make_verify.py`) and image (`scripts/test-verify-image.sh`)

### S62-2: It works with no network, inside the ci-runner container
- **Given** the `ci-runner-selfhost` image and a container with `--network none`
- **When** `make verify` runs there
- **Then** it passes with no module download (`GOPROXY=off`)
- **Test level:** image (`scripts/test-verify-image.sh`)

### S62-3: It works with no `.git` directory
- **Given** the tree extracted into `/ci/<dir>` without `.git`
- **When** `make verify` runs
- **Then** it passes
- **Test level:** image (`scripts/test-verify-image.sh`; the extracted tree has no `.git`)

### S62-4: It never runs e2e, Postgres or Docker-dependent tests
- **Given** the `verify` recipe
- **When** its commands are expanded
- **Then** it does not reference `test-e2e`, `test-pg`, `test-integration`, `docker`, `-tags integration` or `test/e2e`
- **Test level:** unit (`agents/tests/test_make_verify.py`)

### S62-5: It runs deterministically twice
- **Given** the image and a tree
- **When** `make verify` runs twice in fresh containers
- **Then** both runs exit 0 and report the same set of passed Go packages and the same Python test count
- **Test level:** image (`scripts/test-verify-image.sh`)

### S62-6: The image is pinned, non-root and read-only
- **Given** `deploy/docker/agent.Dockerfile`, and the built image run as the compose service does
- **When** it is inspected and run with `--read-only --cap-drop ALL`
- **Then** every `FROM` is pinned by `@sha256:`; Go and Python versions match the pins; the user is not root; a write
  to `/` fails while `make verify` still passes; the default `ci-runner` target still holds no model SDK
- **Test level:** unit (`agents/tests/test_make_verify.py`, Dockerfile pins) and image (`scripts/test-verify-image.sh`)

### S62-7: An agent cannot change the verification command
- **Given** a Work Order whose `verification_command` is `make verify`
- **When** the CI runner executes it for a checked-out tree
- **Then** the command that runs is the payload's, never one found in the tree (a tree that ships its own
  `verification_command` file or `verify` target does not change it); the Work Order fixes it and the scorer's
  `verification-changed` and forbidden-path rules deny edits to it (S49-11)
- **Test level:** unit (`agents/tests/test_make_verify.py`; the policy side is S49-11)

## Non-functional
- **Network:** none at verify time. Modules and Python packages are fetched at image build; changing `go.mod`,
  `go.sum` or `agents/pyproject.toml` needs an image rebuild, otherwise `make verify` fails offline (fail closed).
- **Time:** the CI runner timeout is 1200 s (`FACTORY_CI_TIMEOUT_S`); a cold Go build cache (`/tmp`, tmpfs) must fit.
- **Security:** no secrets in the image; the root filesystem is read-only; writable paths are `/tmp` (noexec), `/ci` and, for the self-host target only, `/gotmp` (exec).

## Open questions
1. The `images` job in `.github/workflows/ci.yml` should run `make test-verify-image`. That is a guardrail path
   (`.github/**`) and needs the owner; the make target is ready for it.
