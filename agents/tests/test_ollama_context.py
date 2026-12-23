"""Ollama context size (ADR-0014, spec 243). A stub HTTP server stands in for Ollama: no model calls."""
import asyncio
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import pytest

from factory_agents.kit.models import ModelConfig, ModelConfigError, build_model


def _chat_request(env, monkeypatch):
    """Stream one turn against the stub and return the (path, body) it received."""
    seen = []

    class Stub(BaseHTTPRequestHandler):
        def do_POST(self):
            seen.append((self.path, json.loads(self.rfile.read(int(self.headers["Content-Length"])))))
            self.send_response(200)
            self.send_header("Content-Type", "application/x-ndjson")
            self.end_headers()
            self.wfile.write(json.dumps({
                "model": "m", "message": {"role": "assistant", "content": "ok"}, "done": True,
                "done_reason": "stop", "prompt_eval_count": 1, "eval_count": 1, "total_duration": 1,
            }).encode() + b"\n")

        def log_message(self, *args):
            pass

    for name in ("NO_PROXY", "no_proxy"):
        monkeypatch.setenv(name, "127.0.0.1")
    srv = ThreadingHTTPServer(("127.0.0.1", 0), Stub)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    try:
        host = f"http://127.0.0.1:{srv.server_address[1]}"
        model = build_model(ModelConfig.from_env({**env, "FACTORY_MODEL_PROVIDER": "ollama", "OLLAMA_HOST": host}))

        async def run():
            async for _ in model.stream([{"role": "user", "content": [{"text": "hi"}]}]):
                pass

        asyncio.run(run())
    finally:
        srv.shutdown()
        srv.server_close()
    assert len(seen) == 1
    return seen[0]


# spec: S243-1
# spec: S243-2
@pytest.mark.parametrize(
    ("env", "num_ctx", "num_predict"),
    [
        ({}, 16384, 8192),
        ({"FACTORY_MODEL_CONTEXT_TOKENS": "32768"}, 32768, 8192),
        ({"FACTORY_MODEL_CONTEXT_TOKENS": "2049", "FACTORY_MODEL_MAX_TOKENS": "2048"}, 2049, 2048),
    ],
)
def test_chat_request_carries_context_and_output_limits(env, num_ctx, num_predict, monkeypatch):
    pytest.importorskip("ollama")
    path, body = _chat_request(env, monkeypatch)
    assert path == "/api/chat"
    assert body["options"] == {"num_ctx": num_ctx, "num_predict": num_predict}


# spec: S243-3
@pytest.mark.parametrize(
    ("env", "message"),
    [
        ({"FACTORY_MODEL_CONTEXT_TOKENS": "lots"}, "must be an integer"),
        ({"FACTORY_MODEL_CONTEXT_TOKENS": "16384.5"}, "must be an integer"),
        ({"FACTORY_MODEL_CONTEXT_TOKENS": ""}, "must be an integer"),
        ({"FACTORY_MODEL_CONTEXT_TOKENS": "8192"}, "must be larger than"),
        ({"FACTORY_MODEL_CONTEXT_TOKENS": "4096"}, "must be larger than"),
        ({"FACTORY_MODEL_CONTEXT_TOKENS": "-1"}, "must be larger than"),
        ({"FACTORY_MODEL_MAX_TOKENS": "16384"}, "must be larger than"),
    ],
)
def test_bad_context_size_is_rejected_for_ollama(env, message):
    with pytest.raises(ModelConfigError, match=f"FACTORY_MODEL_CONTEXT_TOKENS.*{message}"):
        ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "ollama", **env})


# spec: S243-4
@pytest.mark.parametrize("provider", ["anthropic", "bedrock"])
@pytest.mark.parametrize(
    "env",
    [{"FACTORY_MODEL_CONTEXT_TOKENS": "lots"}, {"FACTORY_MODEL_CONTEXT_TOKENS": "1"},
     {"FACTORY_MODEL_MAX_TOKENS": "32000"}],
)
def test_hosted_providers_ignore_the_context_size(provider, env):
    base = {"FACTORY_MODEL_PROVIDER": provider, "FACTORY_MODEL_ID": "hosted-model"}
    without = {k: v for k, v in env.items() if k != "FACTORY_MODEL_CONTEXT_TOKENS"}
    assert ModelConfig.from_env({**base, **env}) == ModelConfig.from_env({**base, **without})
