"""Stdlib HTTP runtime that speaks the AgentCore Runtime contract (local profile, ADR-0014).

Same surface as bedrock_agentcore's BedrockAgentCoreApp, so one Go adapter can call either:
    GET  /ping         -> 200 {"status": "Healthy", "time_of_last_update": <unix s>}
    POST /invocations  -> 200 <handler result as JSON>
                          400 {"error": ..., "details": ...}  malformed JSON, or handler raised BadRequest
                          500 {"error": ..., "details": ...}  any other handler failure (retryable by the caller)
Default port 8080, like AgentCore. No third-party dependencies.
"""
from __future__ import annotations

import json
import logging
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Callable

Handler = Callable[[dict], dict]
MAX_BODY_BYTES = 10 * 1024 * 1024

log = logging.getLogger("factory_agents.http")


class BadRequest(ValueError):
    """Raise from a handler for caller errors (-> 400). Everything else is a 500."""


def make_server(handler: Handler, host: str = "0.0.0.0", port: int = 8080) -> ThreadingHTTPServer:
    started = int(time.time())

    class _Req(BaseHTTPRequestHandler):
        server_version = "factory-agent/0.1"

        def _send(self, code: int, body: dict) -> None:
            data = json.dumps(body, default=str).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_GET(self) -> None:  # noqa: N802 (http.server API)
            if self.path == "/ping":
                self._send(200, {"status": "Healthy", "time_of_last_update": started})
            else:
                self._send(404, {"error": "not found"})

        def do_POST(self) -> None:  # noqa: N802
            if self.path != "/invocations":
                self._send(404, {"error": "not found"})
                return
            length = int(self.headers.get("Content-Length") or 0)
            if length > MAX_BODY_BYTES:
                self._send(413, {"error": "payload too large"})
                return
            try:
                payload = json.loads(self.rfile.read(length) or b"null")
            except (json.JSONDecodeError, UnicodeDecodeError) as e:
                self._send(400, {"error": "Invalid JSON", "details": str(e)})
                return
            try:
                result = handler(payload)
            except BadRequest as e:
                self._send(400, {"error": "Invalid payload", "details": str(e)})
                return
            except Exception as e:  # report, never crash the server
                log.exception("invocation failed")
                self._send(500, {"error": type(e).__name__, "details": str(e)})
                return
            self._send(200, result)

        def log_message(self, fmt: str, *args) -> None:
            log.info("%s %s", self.address_string(), fmt % args)

    return ThreadingHTTPServer((host, port), _Req)
