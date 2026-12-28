"""Local-profile entrypoint (ADR-0014): `python -m factory_agents.dependency_upgrader.local`.

Serves the AgentCore Runtime contract (/ping, /invocations) with the stdlib, no AWS packages.
Fails closed at startup if the model provider is not configured.
"""
from __future__ import annotations

import logging
import os

from factory_agents.dependency_upgrader.handler import handle
from factory_agents.kit.http_runtime import make_server
from factory_agents.kit import telemetry
from factory_agents.kit.models import ModelConfig
from factory_agents.kit.process import not_dumpable


def main() -> None:
    not_dumpable()
    logging.basicConfig(level=os.environ.get("LOG_LEVEL", "INFO"), format="%(asctime)s %(levelname)s %(name)s %(message)s")
    cfg = ModelConfig.from_env()  # raises before binding the port: no provider, no server
    telemetry.setup()  # opt-in via OTEL_EXPORTER_OTLP_ENDPOINT; no-op otherwise (ADR-0019)
    port = int(os.environ.get("PORT", "8080"))
    # Unset refuses every invocation: this service never runs unauthenticated (spec 298).
    digest = os.environ.get("FACTORY_AGENT_TOKEN_SHA256", "")
    srv = make_server(handle, port=port, evidence=cfg, token_digest=digest)
    logging.getLogger(__name__).info("dependency-upgrader listening on :%d (model %s/%s)", port, cfg.provider, cfg.model_id)
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        srv.server_close()


if __name__ == "__main__":
    main()
