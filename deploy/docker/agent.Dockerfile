# Local-profile Python images (ADR-0014). Build context: repo root (see .dockerignore).
#   target agent     — Strands dependency-upgrade agent, stdlib HTTP runtime on :8080, same contract as
#                      AgentCore Runtime (/ping, /invocations). Installs agents[local]: no AWS extra.
#   target ci-runner — runs a Work Order's verification_command (step 5). Package only, no strands,
#                      no model SDKs, no secrets.
#   target ci-runner-selfhost — ci-runner plus the toolchain `make verify` needs for this repo (spec 62):
#                      Go, the Go module cache and the agents test dependencies, all fetched at build time so
#                      verify runs with no network. Base images are pinned by digest.
#   target agent-selfhost — the agent on top of ci-runner-selfhost, so its verify tool can run `make verify` too
#                      (spec 230). Selected only by the self-hosting compose overlay.
FROM python:3.13.18-slim@sha256:168d3a5d10f2152f8e8d77b6843ac82c22a846cfefeef7afdf9aa630404e82a7 AS toolchain
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 PIP_NO_CACHE_DIR=1 PIP_DISABLE_PIP_VERSION_CHECK=1
# git + make: verification commands (e.g. `make verify`) run here and in the agent's verify tool.
# Target-repo toolchains are not in the base targets; the *-selfhost targets add this repo's.
RUN apt-get update && apt-get install -y --no-install-recommends git make ca-certificates \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd -g 10001 factory && useradd -m -u 10001 -g factory factory \
 && mkdir /workspace /ci && chown factory:factory /workspace /ci
WORKDIR /app
COPY agents/pyproject.toml ./
COPY agents/src ./src

FROM toolchain AS ci-runner
RUN pip install --no-deps .
# Same UID as factoryd so both can use the shared CI volume.
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --retries=3 \
  CMD python -c "import urllib.request,sys; sys.exit(0 if urllib.request.urlopen('http://127.0.0.1:8080/ping',timeout=2).status==200 else 1)"
ENTRYPOINT ["python", "-m", "factory_agents.ci.local"]

# Go toolchain source, same Debian release as the python base so the copied tree runs unchanged.
FROM golang:1.26.12-trixie@sha256:d4ca7b1da911392371dfaa6475e733b7a6426da36ab8d28ccc7b0899c8191cf9 AS gotoolchain

FROM ci-runner AS ci-runner-selfhost
USER root
COPY --from=gotoolchain /usr/local/go /usr/local/go
# Hermetic Go: no proxy, no toolchain download, no checksum DB. The module cache is filled below and is read-only at
# run time. The root filesystem is read-only and /tmp is noexec (ADR-0020), so the build cache stays on /tmp and
# GOTMPDIR (where `go test` links and runs test binaries) is /gotmp, an exec tmpfs only the *-selfhost services mount
# (deploy/local/docker-compose.selfhost.yml).
ENV PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOFLAGS=-mod=readonly \
    GOMODCACHE=/opt/gomodcache GOCACHE=/tmp/go-build GOTMPDIR=/gotmp TMPDIR=/gotmp
WORKDIR /build
COPY go.mod go.sum ./
RUN GOPROXY=https://proxy.golang.org,direct GOSUMDB=sum.golang.org go mod download \
 && chmod -R a+rX /opt/gomodcache
# Agents unit tests import opentelemetry; install the [local] set and pytest now, as there is no network at test time.
WORKDIR /app
RUN pip install './[local]' 'pytest>=8'
USER 10001:10001

FROM toolchain AS agent
RUN pip install './[local]'
# Same UID as factoryd so both can write the shared workspace volume.
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --retries=3 \
  CMD python -c "import urllib.request,sys; sys.exit(0 if urllib.request.urlopen('http://127.0.0.1:8080/ping',timeout=2).status==200 else 1)"
ENTRYPOINT ["python", "-m", "factory_agents.dependency_upgrader.local"]

# Self-hosting agent (spec 230): the same toolchain, modules and test dependencies as CI, with the agent's entrypoint.
# Port, healthcheck and user come from ci-runner; ./[local] is already installed by ci-runner-selfhost.
FROM ci-runner-selfhost AS agent-selfhost
ENTRYPOINT ["python", "-m", "factory_agents.dependency_upgrader.local"]
