"""Effective model evidence served by the agent's /ping (ADR-0025, spec 159). No model calls."""
import hashlib
import json
import threading
import urllib.request

import pytest

from factory_agents.kit.http_runtime import CALLER_TOKEN, make_server
from factory_agents.kit.models import ModelConfig, build_model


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


# spec: S159-1
@pytest.mark.parametrize("base_url, published", [
    ("http://model-gateway:8088", "http://model-gateway:8088"),
    ("http://model-gateway:8088/", "http://model-gateway:8088"),
    ("http://user:s3cret-pass@model-gateway:8088", "http://model-gateway:8088"),
    ("", "https://api.anthropic.com"),  # unset: the public API, which the factory refuses
    ("http://model-gateway:8088/s3cret-path", ""),
    ("http://model-gateway:8088?k=s3cret", ""),
    ("http://model-gateway:8088#s3cret", ""),
    ("http://model-gateway:s3cret", ""),
])
def test_ping_reports_the_anthropic_endpoint_without_secrets(base_url, published):
    env = {"FACTORY_MODEL_PROVIDER": "anthropic", "ANTHROPIC_BASE_URL": base_url,
           "ANTHROPIC_API_KEY": "sk-ant-synthetic-key"}
    body = _ping(ModelConfig.from_env(env))
    assert body["model"] == {"provider": "anthropic", "model_id": "claude-sonnet-5-6", "base_url": published}
    raw = json.dumps(body)
    assert "s3cret" not in raw and "sk-ant" not in raw and "api_key" not in raw.lower()


# spec: S159-1
@pytest.mark.parametrize("base_url", ["http://model-gateway:8088", ""])
def test_anthropic_client_uses_the_reported_endpoint(base_url, monkeypatch):
    pytest.importorskip("anthropic")
    monkeypatch.setenv("ANTHROPIC_API_KEY", "sk-ant-synthetic-key")
    monkeypatch.setenv("ANTHROPIC_BASE_URL", "http://elsewhere.invalid")  # the client must not read this itself
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "anthropic", "ANTHROPIC_BASE_URL": base_url})
    client = build_model(cfg).client
    assert str(client.base_url).rstrip("/") == cfg.evidence()["base_url"]


# spec: S298-16
@pytest.mark.parametrize("base_url, token, key", [
    ("http://model-gateway:8088", "synthetic-stack-token", "synthetic-stack-token"),
    ("http://model-gateway:8088", "", "sk-ant-synthetic-key"),  # no invocation (evals) or no token check
    ("", "synthetic-stack-token", "sk-ant-synthetic-key"),  # hybrid frontier: its own key, straight to the provider
    ("http://elsewhere.invalid", "synthetic-stack-token", "sk-ant-synthetic-key"),
])
def test_only_the_gateway_client_uses_the_callers_token(base_url, token, key, monkeypatch):
    pytest.importorskip("anthropic")
    monkeypatch.setenv("ANTHROPIC_API_KEY", "sk-ant-synthetic-key")
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "anthropic", "ANTHROPIC_BASE_URL": base_url})
    reset = CALLER_TOKEN.set(token)
    try:
        assert build_model(cfg).client.api_key == key
    finally:
        CALLER_TOKEN.reset(reset)
    assert token == "" or token not in repr(cfg)


# spec: S298-16
def test_the_callers_token_lasts_only_for_its_invocation():
    seen = []
    token = "synthetic-stack-token"
    srv = make_server(lambda payload: seen.append(CALLER_TOKEN.get()) or {}, host="127.0.0.1", port=0,
                      token_digest=hashlib.sha256(token.encode()).hexdigest())
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    url = f"http://127.0.0.1:{srv.server_address[1]}/invocations"
    try:
        for _ in range(2):
            req = urllib.request.Request(url, data=b"{}", headers={"Authorization": f"Bearer {token}"})
            urllib.request.urlopen(req, timeout=5).read()
    finally:
        srv.shutdown()
        srv.server_close()
    assert seen == [token, token] and CALLER_TOKEN.get() == ""
