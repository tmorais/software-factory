"""Effective model evidence served by the agent's /ping (ADR-0025, spec 159). No model calls."""
import json
import threading
import urllib.request

import pytest

from factory_agents.kit.http_runtime import make_server
from factory_agents.kit.models import ModelConfig


def _ping(cfg):
    srv = make_server(lambda p: {}, host="127.0.0.1", port=0, evidence=cfg, token_digest=None)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{srv.server_address[1]}/ping") as r:
            return json.loads(r.read())
    finally:
        srv.shutdown()
        srv.server_close()


# spec: S109-4
# spec: S159-1
def test_ping_reports_effective_model_from_env():
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "ollama", "OLLAMA_HOST": "http://host.docker.internal:11434"})
    body = _ping(cfg)
    assert body["status"] == "Healthy"
    assert body["model"] == {"provider": "ollama", "model_id": "qwen3.8:27b", "ollama_host": "http://host.docker.internal:11434"}


# spec: S159-1
def test_ping_never_exposes_secrets():
    env = {
        "FACTORY_MODEL_PROVIDER": "ollama",
        "FACTORY_MODEL_ID": "qwen3.8:27b",
        "OLLAMA_HOST": "http://user:s3cret-pass@localhost:11434",
        "ANTHROPIC_API_KEY": "sk-ant-synthetic-key",
    }
    raw = json.dumps(_ping(ModelConfig.from_env(env)))
    assert "s3cret-pass" not in raw and "user:" not in raw and "sk-ant-synthetic-key" not in raw
    assert "localhost:11434" in raw


# spec: S159-1
@pytest.mark.parametrize("path", ["/secret-path-token", "/api/v1/abc123", "/a?k=v", "/#frag"])
def test_ping_never_exposes_url_paths(path):
    env = {"FACTORY_MODEL_PROVIDER": "ollama", "OLLAMA_HOST": "http://localhost:11434" + path}
    body = _ping(ModelConfig.from_env(env))
    raw = json.dumps(body)
    assert "secret" not in raw and "abc123" not in raw and "frag" not in raw and "k=v" not in raw
    assert body["model"]["ollama_host"] == ""  # unsupported: published empty so the factory fails closed


# spec: S159-1
def test_ping_keeps_origin_for_bare_slash():
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "ollama", "OLLAMA_HOST": "http://localhost:11434/"})
    assert _ping(cfg)["model"]["ollama_host"] == "http://localhost:11434"


# spec: S159-1
def test_ping_without_evidence_has_no_model_section():
    assert "model" not in _ping(None)


# spec: S159-1
@pytest.mark.parametrize("provider", ["anthropic", "bedrock"])
def test_evidence_reports_hosted_provider_so_gate_can_reject(provider):
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": provider, "FACTORY_MODEL_ID": "hosted-model"})
    assert _ping(cfg)["model"]["provider"] == provider
