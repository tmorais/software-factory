"""OpenTelemetry opt-in and trace propagation (ADR-0019). No collector, no network, no model calls."""
import json
import os
import threading
import urllib.request

import pytest
from opentelemetry import trace
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import SimpleSpanProcessor
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter

from factory_agents.kit import telemetry
from factory_agents.kit.http_runtime import make_server

TRACE_ID = "4bf92f3577b34da6a3ce929d0e4736a0"
PARENT_ID = "00f067aa0ba902b7"


@pytest.fixture
def exporter(monkeypatch):
    exp = InMemorySpanExporter()
    prov = TracerProvider()
    prov.add_span_processor(SimpleSpanProcessor(exp))
    # The global provider can be set once per process; route get_tracer to a private one instead.
    monkeypatch.setattr(trace, "get_tracer", lambda name, *a, **k: prov.get_tracer(name))
    return exp


def _post(handler, headers=None):
    srv = make_server(handler, host="127.0.0.1", port=0, token_digest=None)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    try:
        req = urllib.request.Request(
            f"http://127.0.0.1:{srv.server_address[1]}/invocations", data=b"{}", method="POST",
            headers={"Content-Type": "application/json", **(headers or {})})
        with urllib.request.urlopen(req, timeout=5) as r:
            return json.loads(r.read())
    finally:
        srv.shutdown()
        srv.server_close()


def test_traceparent_is_extracted_and_span_joins_the_caller_trace(exporter):
    _post(lambda p: {"ok": True}, {"traceparent": f"00-{TRACE_ID}-{PARENT_ID}-01"})
    (span,) = exporter.get_finished_spans()
    assert span.name == "agent.invocation"
    assert format(span.context.trace_id, "032x") == TRACE_ID
    assert format(span.parent.span_id, "016x") == PARENT_ID


def test_without_traceparent_the_span_starts_a_new_trace(exporter):
    _post(lambda p: {"ok": True})
    (span,) = exporter.get_finished_spans()
    assert span.parent is None


def test_setup_is_a_noop_without_endpoint(monkeypatch):
    for k in ("OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_SEMCONV_STABILITY_OPT_IN"):
        monkeypatch.delenv(k, raising=False)
    assert telemetry.setup() is False
    assert "OTEL_SEMCONV_STABILITY_OPT_IN" not in os.environ


def test_setup_enables_strands_and_redacts_content_by_default(monkeypatch):
    import strands.telemetry as st

    seen = []

    class Fake:
        def setup_otlp_exporter(self, **kw):
            seen.append(os.environ.get("OTEL_SEMCONV_STABILITY_OPT_IN"))
            return self

    monkeypatch.setattr(st, "StrandsTelemetry", Fake)
    monkeypatch.setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
    monkeypatch.delenv("OTEL_SEMCONV_STABILITY_OPT_IN", raising=False)
    monkeypatch.delenv("OTEL_SERVICE_NAME", raising=False)
    try:
        assert telemetry.setup() is True
        assert seen == ["gen_ai_unredacted_attributes="]  # set before Strands reads it
    finally:  # setup() writes os.environ directly, outside monkeypatch's bookkeeping
        os.environ.pop("OTEL_SEMCONV_STABILITY_OPT_IN", None)
        os.environ.pop("OTEL_SERVICE_NAME", None)


def test_strands_tracer_redacts_with_the_default_switch(monkeypatch):
    from strands.telemetry.tracer import Tracer

    monkeypatch.setenv("OTEL_SEMCONV_STABILITY_OPT_IN", "gen_ai_unredacted_attributes=")
    assert Tracer()._redact("gen_ai.input.messages", "secret file contents") != "secret file contents"
