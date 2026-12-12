"""Opt-in OpenTelemetry for the agent (ADR-0019, P10).

Off unless OTEL_EXPORTER_OTLP_ENDPOINT (or the traces variant) is set: then nothing is imported, no
exporter is created and no connection is made. When on, Strands' own GenAI instrumentation
(model, token usage, tool calls; GenAI semantic conventions) exports over OTLP/HTTP.

Content stays out of traces. Strands records prompts, model output and tool arguments/results
(which include file contents) as span events by default. We opt in to its redaction switch with an
empty allowlist, `OTEL_SEMCONV_STABILITY_OPT_IN=gen_ai_unredacted_attributes=`, so those values are
replaced by a placeholder; names, token counts, latencies and tool names remain. An operator who
sets OTEL_SEMCONV_STABILITY_OPT_IN themselves keeps full control.
"""
from __future__ import annotations

import logging
import os

log = logging.getLogger("factory_agents.telemetry")

_ENDPOINT_VARS = ("OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")
_REDACT_ALL = "gen_ai_unredacted_attributes="
DEFAULT_SERVICE_NAME = "factory-agent"


def enabled() -> bool:
    return any(os.environ.get(k) for k in _ENDPOINT_VARS)


def setup() -> bool:
    """Enable Strands telemetry when configured. Never raises: telemetry must not stop the agent."""
    if not enabled():
        return False
    os.environ.setdefault("OTEL_SERVICE_NAME", DEFAULT_SERVICE_NAME)
    os.environ.setdefault("OTEL_SEMCONV_STABILITY_OPT_IN", _REDACT_ALL)  # before Strands reads it
    try:
        from strands.telemetry import StrandsTelemetry

        StrandsTelemetry().setup_otlp_exporter()
    except Exception:
        log.exception("telemetry setup failed; continuing without traces")
        return False
    log.info("telemetry enabled (OTLP/HTTP), prompt and tool content redacted")
    return True
