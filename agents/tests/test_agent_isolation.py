"""Agent service isolation (spec 298): endpoint authentication and the command environment. No model calls."""
import hashlib
import json
import sys
import threading
import urllib.error
import urllib.request

import pytest

from factory_agents.dependency_upgrader import local
from factory_agents.kit.http_runtime import make_server
from factory_agents.kit.workspace import Workspace

TOKEN = "synthetic-agent-token"
DIGEST = hashlib.sha256(TOKEN.encode()).hexdigest()


def invoke(digest, authorization=None, path="/invocations"):
    calls = []
    srv = make_server(lambda p: calls.append(p) or {"ok": True}, host="127.0.0.1", port=0, token_digest=digest)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    try:
        headers = {} if authorization is None else {"Authorization": authorization}
        data = json.dumps({"verification_command": "true"}).encode() if path == "/invocations" else None
        req = urllib.request.Request(f"http://127.0.0.1:{srv.server_address[1]}{path}", data=data, headers=headers)
        try:
            with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=5) as r:
                return r.status, len(calls)
        except urllib.error.HTTPError as e:
            return e.code, len(calls)
    finally:
        srv.shutdown()
        srv.server_close()


# spec: S298-10
def test_the_right_token_runs_the_invocation():
    assert invoke(DIGEST, f"Bearer {TOKEN}") == (200, 1)


# spec: S298-10
@pytest.mark.parametrize("authorization", [
    None, "", "Bearer ", "Bearer wrong", f"Basic {TOKEN}", f"bearer{TOKEN}", TOKEN, f"Bearer {DIGEST}",
])
def test_a_missing_or_wrong_token_is_refused_without_running(authorization):
    assert invoke(DIGEST, authorization) == (401, 0)


# spec: S298-11
@pytest.mark.parametrize("digest", ["", "abc", DIGEST.upper(), DIGEST + "0", DIGEST[:-1] + "g"])
def test_a_missing_or_malformed_digest_refuses_everything(digest):
    assert invoke(digest, f"Bearer {TOKEN}") == (401, 0)
    assert invoke(digest, path="/ping") == (200, 0)


# spec: S298-11
@pytest.mark.parametrize("env,want", [({}, ""), ({"FACTORY_AGENT_TOKEN_SHA256": DIGEST}, DIGEST)])
def test_the_agent_service_always_requires_a_digest(monkeypatch, env, want):
    seen = {}

    class Stop(Exception):
        pass

    def fake(handler, **kw):
        seen.update(kw)
        raise Stop

    monkeypatch.delenv("FACTORY_AGENT_TOKEN_SHA256", raising=False)
    monkeypatch.setenv("FACTORY_MODEL_PROVIDER", "ollama")
    for k, v in env.items():
        monkeypatch.setenv(k, v)
    monkeypatch.setattr(local, "make_server", fake)
    monkeypatch.setattr(local, "not_dumpable", lambda: None)
    monkeypatch.setattr(local.telemetry, "setup", lambda: None)
    with pytest.raises(Stop):
        local.main()
    assert seen["token_digest"] == want


# spec: S298-8
def test_a_verification_command_inherits_only_the_allowlist(monkeypatch, tmp_path):
    for name in ("ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "FACTORY_AGENT_TOKEN_SHA256", "FACTORY_MODEL_PROVIDER",
                 "OLLAMA_HOST", "HTTPS_PROXY", "http_proxy", "GITHUB_TOKEN", "SYNTHETIC_UNKNOWN"):
        monkeypatch.setenv(name, "service-value")
    monkeypatch.setenv("GOFLAGS", "-mod=readonly")
    script = tmp_path / "env.py"
    script.write_text("import json, os\nprint(json.dumps(dict(os.environ)))\n")
    ws = Workspace(tmp_path, [], f"{sys.executable} {script}")
    ok, out, _ = ws.verify_detailed()
    assert ok, out
    seen = json.loads(out)
    assert seen["GOFLAGS"] == "-mod=readonly" and seen["PATH"]
    assert "service-value" not in seen.values()
