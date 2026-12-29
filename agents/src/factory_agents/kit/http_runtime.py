"""Stdlib HTTP runtime that speaks the AgentCore Runtime contract (local profile, ADR-0014).

Same surface as bedrock_agentcore's BedrockAgentCoreApp, so one Go adapter can call either:
    GET  /ping         -> 200 {"status": "Healthy", "time_of_last_update": <unix s>}
    POST /invocations  -> 200 <handler result as JSON>
                          401 without the bearer token, on a server that requires one (spec 298)
                          400 {"error": ..., "details": ...}  malformed JSON, or handler raised BadRequest
                          500 {"error": ..., "details": ..., "cost_usd"?: ...}  any other handler failure (retryable by
                              the caller); incomplete self-hosting usage carries cost_lower_bound_usd instead (P12)
Default port 8080, like AgentCore. No hard third-party dependencies: when opentelemetry-api is installed
the W3C `traceparent` header is extracted and the handler runs in an `agent.invocation` span, so agent
spans join the caller's trace (ADR-0019). Without a configured SDK the spans are no-ops.
"""
from __future__ import annotations

import hashlib
import hmac
import json
import logging
import re
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from contextlib import contextmanager
from contextvars import ContextVar
from typing import TYPE_CHECKING, Callable, Iterator, Mapping

if TYPE_CHECKING:
    from factory_agents.kit.models import ModelConfig

try:  # optional: the ci-runner image has no OpenTelemetry
    from opentelemetry import context as _otel_context
    from opentelemetry import propagate as _otel_propagate
    from opentelemetry import trace as _otel_trace
except ImportError:  # pragma: no cover
    _otel_trace = None

Handler = Callable[[dict], dict]
MAX_BODY_BYTES = 10 * 1024 * 1024
_DIGEST = re.compile(r"[0-9a-f]{64}")

log = logging.getLogger("factory_agents.http")

# The token of the invocation being served, set only after it has been checked. Memory only.
CALLER_TOKEN: ContextVar[str] = ContextVar("caller_token", default="")


@contextmanager
def invocation_span(headers: Mapping[str, str]) -> Iterator[None]:
    """Run the body as a child of the caller's trace (W3C traceparent); a no-op without OpenTelemetry."""
    if _otel_trace is None:
        yield
        return
    carrier = {k.lower(): v for k, v in headers.items()}  # header names are case-insensitive
    token = _otel_context.attach(_otel_propagate.extract(carrier))
    try:
        with _otel_trace.get_tracer("factory_agents.http").start_as_current_span("agent.invocation"):
            yield
    finally:
        _otel_context.detach(token)


class BadRequest(ValueError):
    """Raise from a handler for caller errors (-> 400). Everything else is a 500."""


class ChargedFailure(RuntimeError):
    """A failed attempt with a final cost or a metered lower bound (P12, specs 66 and 324)."""

    def __init__(self, message: str, cost_usd: float, *, complete: bool = True):
        super().__init__(message)
        self.cost_usd = cost_usd
        self.complete = complete


def _authorized(header: str, token_digest: str) -> bool:
    """True when header is "Bearer <token>" for the SHA-256 digest; a missing or malformed digest matches nothing."""
    scheme, _, token = header.partition(" ")
    if not _DIGEST.fullmatch(token_digest) or scheme != "Bearer" or not token:
        return False
    return hmac.compare_digest(hashlib.sha256(token.encode()).hexdigest(), token_digest)


def make_server(handler: Handler, host: str = "0.0.0.0", port: int = 8080, evidence: ModelConfig | None = None,
                *, token_digest: str | None) -> ThreadingHTTPServer:
    """token_digest: the SHA-256 (64 hex) of the token /invocations requires (spec 298). None serves it without
    authentication; only the ci-runner, on a network of its own with factoryd, does that."""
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
                body = {"status": "Healthy", "time_of_last_update": started}
                if evidence is not None:
                    body["model"] = evidence.evidence()  # effective model, no secrets (spec 159)
                self._send(200, body)
            else:
                self._send(404, {"error": "not found"})

        def do_POST(self) -> None:  # noqa: N802
            if self.path != "/invocations":
                self._send(404, {"error": "not found"})
                return
            length = int(self.headers.get("Content-Length") or 0)
            if token_digest is not None and not _authorized(self.headers.get("Authorization", ""), token_digest):
                if 0 < length <= MAX_BODY_BYTES:
                    self.rfile.read(length)  # discarded unparsed, so the caller can read the reply
                self.close_connection = True
                self._send(401, {"error": "unauthorized"})
                return
            if length > MAX_BODY_BYTES:
                self._send(413, {"error": "payload too large"})
                return
            try:
                payload = json.loads(self.rfile.read(length) or b"null")
            except (json.JSONDecodeError, UnicodeDecodeError) as e:
                self._send(400, {"error": "Invalid JSON", "details": str(e)})
                return
            bearer = self.headers.get("Authorization", "").removeprefix("Bearer ") if token_digest else ""
            reset = CALLER_TOKEN.set(bearer)  # authorized above; for this invocation only
            try:
                with invocation_span(self.headers):
                    result = handler(payload)
            except BadRequest as e:
                self._send(400, {"error": "Invalid payload", "details": str(e)})
                return
            except Exception as e:  # report, never crash the server
                log.exception("invocation failed")
                body = {"error": type(e).__name__, "details": str(e)}
                if isinstance(e, ChargedFailure):
                    if e.complete:
                        body["cost_usd"] = round(e.cost_usd, 4)
                    else:
                        body["cost_lower_bound_usd"] = e.cost_usd
                self._send(500, body)
                return
            finally:
                CALLER_TOKEN.reset(reset)
            self._send(200, result)

        def log_message(self, fmt: str, *args) -> None:
            log.info("%s %s", self.address_string(), fmt % args)

    return ThreadingHTTPServer((host, port), _Req)
