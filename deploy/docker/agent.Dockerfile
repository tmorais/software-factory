# Local-profile Python images (ADR-0014). Build context: repo root (see .dockerignore).
#   target agent     — Strands dependency-upgrade agent, stdlib HTTP runtime on :8080, same contract as
#                      AgentCore Runtime (/ping, /invocations). Installs agents[local]: no AWS extra.
#   target ci-runner — runs a Work Order's verification_command (step 5). Package only, no strands,
#                      no model SDKs, no secrets.
FROM python:3.13.18-slim AS toolchain
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 PIP_NO_CACHE_DIR=1 PIP_DISABLE_PIP_VERSION_CHECK=1
# git + make: verification commands (e.g. `make verify`) run here and in the agent's verify tool.
# Target-repo toolchains (Go, Node, ...) are not in these images yet.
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

FROM toolchain AS agent
RUN pip install './[local]'
# Same UID as factoryd so both can write the shared workspace volume.
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --retries=3 \
  CMD python -c "import urllib.request,sys; sys.exit(0 if urllib.request.urlopen('http://127.0.0.1:8080/ping',timeout=2).status==200 else 1)"
ENTRYPOINT ["python", "-m", "factory_agents.dependency_upgrader.local"]
