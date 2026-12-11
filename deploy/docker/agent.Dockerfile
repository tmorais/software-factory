# Strands dependency-upgrade agent, local profile (ADR-0014): stdlib HTTP runtime on :8080,
# same contract as AgentCore Runtime (/ping, /invocations). Installs only agents[local]: no AWS extra.
# Build context: repo root (see .dockerignore).
FROM python:3.13.18-slim
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 PIP_NO_CACHE_DIR=1 PIP_DISABLE_PIP_VERSION_CHECK=1
# git + make: Workspace.verify() runs the Work Order's verification_command (e.g. `make verify`).
# Target-repo toolchains (Go, Node, ...) are not in this image yet.
RUN apt-get update && apt-get install -y --no-install-recommends git make ca-certificates \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd -g 10001 factory && useradd -m -u 10001 -g factory factory \
 && mkdir /workspace && chown factory:factory /workspace
WORKDIR /app
COPY agents/pyproject.toml ./
COPY agents/src ./src
RUN pip install './[local]'
# Same UID as factoryd so both can write the shared workspace volume.
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --retries=3 \
  CMD python -c "import urllib.request,sys; sys.exit(0 if urllib.request.urlopen('http://127.0.0.1:8080/ping',timeout=2).status==200 else 1)"
ENTRYPOINT ["python", "-m", "factory_agents.dependency_upgrader.local"]
