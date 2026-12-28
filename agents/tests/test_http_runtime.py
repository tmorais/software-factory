"""Local HTTP runtime (ADR-0014). Fake handlers only: no model calls."""
import importlib
import json
import sys
import threading
import urllib.error
import urllib.request

import pytest

from factory_agents.kit.http_runtime import BadRequest, make_server


@pytest.fixture
def serve():
    servers = []

    def _start(handler):
        srv = make_server(handler, host="127.0.0.1", port=0, token_digest=None)
        threading.Thread(target=srv.serve_forever, daemon=True).start()
        servers.append(srv)
        return f"http://127.0.0.1:{srv.server_address[1]}"

    yield _start
    for s in servers:
        s.shutdown()
        s.server_close()


def call(url, path, body=None, raw=None):
    data = raw if raw is not None else (json.dumps(body).encode() if body is not None else None)
    req = urllib.request.Request(url + path, data=data, method="POST" if data is not None else "GET",
                                 headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=5) as r:
            return r.status, json.loads(r.read())
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read())


def test_ping_matches_agentcore_contract(serve):
    url = serve(lambda p: {})
    code, body = call(url, "/ping")
    assert code == 200 and body["status"] == "Healthy" and isinstance(body["time_of_last_update"], int)


def test_invocation_passes_payload_through(serve):
    url = serve(lambda p: {"echo": p})
    code, body = call(url, "/invocations", {"task": "x", "work_order": {}})
    assert code == 200 and body == {"echo": {"task": "x", "work_order": {}}}


def test_malformed_json_is_400(serve):
    url = serve(lambda p: {})
    code, body = call(url, "/invocations", raw=b"{not json")
    assert code == 400 and body["error"] == "Invalid JSON"


def test_bad_request_is_400(serve):
    def h(p):
        raise BadRequest("missing keys: task")
    code, body = call(serve(h), "/invocations", {})
    assert code == 400 and "missing keys" in body["details"]


def test_plain_value_error_is_500_not_400(serve):
    """Server-side ValueErrors (e.g. ModelConfigError, model client errors) must stay retryable."""
    def h(p):
        raise ValueError("model client blew up")
    code, body = call(serve(h), "/invocations", {})
    assert code == 500 and body["error"] == "ValueError"


def test_handler_failure_is_500_and_server_survives(serve):
    def h(p):
        raise RuntimeError("boom")
    url = serve(h)
    code, body = call(url, "/invocations", {})
    assert code == 500 and body == {"error": "RuntimeError", "details": "boom"}
    assert call(url, "/ping")[0] == 200


def test_unknown_path_is_404(serve):
    assert call(serve(lambda p: {}), "/nope")[0] == 404


# --- The real handler's payload validation (no model is built for invalid payloads). ---

@pytest.mark.parametrize("payload, msg", [
    ([], "JSON object"),
    ({"task": "x"}, "missing keys: work_order"),
    ({"work_order": {}, "task": "  "}, "non-empty"),
    ({"work_order": {"schema_version": "v999"}, "task": "x"}, "invalid work_order"),
])
def test_handler_rejects_bad_payloads(payload, msg):
    from factory_agents.dependency_upgrader.handler import PayloadError, handle

    with pytest.raises(PayloadError, match=msg):
        handle(payload)


def test_local_entrypoint_imports_without_aws(monkeypatch):
    """local.py must never pull in bedrock_agentcore (the aws extra)."""
    monkeypatch.setitem(sys.modules, "bedrock_agentcore", None)  # any import of it now raises
    for mod in ("factory_agents.dependency_upgrader.local", "factory_agents.dependency_upgrader.handler"):
        sys.modules.pop(mod, None)
        importlib.import_module(mod)


def test_local_entrypoint_fails_closed_without_provider(monkeypatch):
    from factory_agents.dependency_upgrader import local
    from factory_agents.kit.models import ModelConfigError

    monkeypatch.delenv("FACTORY_MODEL_PROVIDER", raising=False)
    with pytest.raises(ModelConfigError):
        local.main()


def test_handler_rejects_workspace_outside_base(monkeypatch, tmp_path):
    import json as _json
    from pathlib import Path

    from factory_agents.dependency_upgrader import handler

    monkeypatch.setattr(handler, "WORKSPACE_BASE", str(tmp_path))
    wo = _json.loads((Path(__file__).resolve().parents[2] / "examples/workorders/dependency-upgrade.json").read_text())
    with pytest.raises(handler.PayloadError, match="workspace must be under"):
        handler.handle({"work_order": wo, "task": "x", "workspace": "/etc"})
