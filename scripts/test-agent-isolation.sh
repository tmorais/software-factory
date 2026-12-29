#!/usr/bin/env bash
# Spec 298 container test: the shipped compose services and Caddyfile, a fake model upstream that answers as
# api.anthropic.com, a fake Ollama, and synthetic keys and tokens. Its own project and image tags, no published port,
# and every network internal, so nothing here can reach a real model.
#   make test-agent-isolation        (needs Docker and openssl)
set -euo pipefail
cd "$(dirname "$0")/.."

PROJECT=${PROJECT:-factory-isolation-test}
tmp=$(mktemp -d /private/tmp/factory-isolation.XXXXXX 2>/dev/null || mktemp -d)
chmod 755 "$tmp" # mounted read-only into containers that run as other users
KEY=sk-synthetic-model-key
TOKEN=synthetic-agent-token
DIGEST=$(printf '%s' "$TOKEN" | openssl dgst -sha256 -r | cut -d' ' -f1)

openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=api.anthropic.com \
  -addext subjectAltName=DNS:api.anthropic.com -keyout "$tmp/key.pem" -out "$tmp/ca.pem" >/dev/null 2>&1
chmod 644 "$tmp/key.pem" "$tmp/ca.pem" # a throwaway key for the fake upstream

cat >"$tmp/fake.py" <<'PY'
import json, ssl, sys, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

class H(BaseHTTPRequestHandler):
    def _seen(self):
        self.body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        print("SEEN " + json.dumps({"method": self.command, "path": self.path,
                                    "headers": {k.lower(): v for k, v in self.headers.items()}}), flush=True)

    def _ok(self):
        self.send_response(200); self.send_header("Content-Length", "2"); self.end_headers(); self.wfile.write(b"{}")

    def do_GET(self):
        self._seen()
        self._ok()

    def do_POST(self):
        self._seen()
        if sys.argv[1] == "ollama":
            return self._ok()
        self.send_response(200); self.send_header("Content-Type", "text/event-stream"); self.end_headers()
        def event(kind, **data):
            self.wfile.write(f"event: {kind}\ndata: {json.dumps({'type': kind, **data})}\n\n".encode()); self.wfile.flush()
        usage = {"input_tokens": 1, "output_tokens": 1}
        event("message_start", message={"id": "msg_1", "type": "message", "role": "assistant", "model": "fake",
                                        "content": [], "stop_reason": None, "stop_sequence": None, "usage": usage})
        if b"PROBE-RUN" in self.body and b"tool_result" not in self.body:  # one `verify` call, then text
            event("content_block_start", index=0, content_block={"type": "tool_use", "id": "t1", "name": "verify", "input": {}})
            event("content_block_stop", index=0)
            event("message_delta", delta={"stop_reason": "tool_use", "stop_sequence": None}, usage=usage)
            return event("message_stop")
        event("content_block_start", index=0, content_block={"type": "text", "text": ""})
        event("content_block_delta", index=0, delta={"type": "text_delta", "text": "first"})
        time.sleep(3)
        event("content_block_delta", index=0, delta={"type": "text_delta", "text": "second"})
        event("content_block_stop", index=0)
        event("message_delta", delta={"stop_reason": "end_turn", "stop_sequence": None}, usage=usage)
        event("message_stop")

    def log_message(self, *a):
        pass

srv = ThreadingHTTPServer(("0.0.0.0", 11434 if sys.argv[1] == "ollama" else 443), H)
if sys.argv[1] != "ollama":
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); ctx.load_cert_chain("/fake/ca.pem", "/fake/key.pem")
    srv.socket = ctx.wrap_socket(srv.socket, server_side=True)
srv.serve_forever()
PY

{
  echo "services:"
  for s in egress-agent egress-frontier; do printf '  %s:\n    image: %s/egress\n' "$s" "$PROJECT"; done
  cat <<YAML
  agent-upgrader:
    image: $PROJECT/agent
  frontier:
    image: $PROJECT/agent
  model-gateway:
    image: $PROJECT/model-gateway
    environment:
      SSL_CERT_FILE: /fake/ca.pem   # trust the throwaway certificate
    volumes: ["$tmp:/fake:ro"]
  fake-anthropic:
    profiles: ["app"]
    image: $PROJECT/agent
    entrypoint: ["python", "/fake/fake.py", "anthropic"]
    healthcheck: {disable: true}
    volumes: ["$tmp:/fake:ro"]
    networks: {gateway-egress: {aliases: [api.anthropic.com]}}
  fake-ollama:
    profiles: ["app"]
    image: $PROJECT/agent
    entrypoint: ["python", "/fake/fake.py", "ollama"]
    healthcheck: {disable: true}
    volumes: ["$tmp:/fake:ro"]
    networks: [default]
networks:
  default:
    internal: true
YAML
} >"$tmp/override.yml"

# Only this file is interpolated: deploy/local/.env is never read.
envfile() { # provider digest (the gateway gets the token itself, unless the digest is empty)
  printf '%s\n' "FACTORY_MODEL_PROVIDER=$1" "FACTORY_MODEL_ID=claude-sonnet-5-6" "ANTHROPIC_API_KEY=$KEY" \
    "OLLAMA_HOST=http://fake-ollama:11434" "FACTORY_AGENT_TOKEN_SHA256=$2" "FACTORY_AGENT_TOKEN=${2:+$TOKEN}" >"$tmp/env"
}
dc() { env -i PATH="$PATH" HOME="$HOME" docker compose -p "$PROJECT" --env-file "$tmp/env" \
  -f deploy/local/docker-compose.yml -f "$tmp/override.yml" --profile app "$@"; }
cleanup() { dc down -v --remove-orphans >/dev/null 2>&1 || true; rm -rf "$tmp"; }
trap cleanup EXIT
fail() { echo "FAIL: $*"; dc logs --tail=30 model-gateway egress-agent egress-frontier agent-upgrader || true; exit 1; }
pass() { echo "  PASS  $*"; }
agent() { dc exec -T -e TOKEN="$TOKEN" -e KEY="$KEY" agent-upgrader python -; }
up() { dc up -d --wait "$@" >"$tmp/up.log" 2>&1 || { cat "$tmp/up.log"; fail "up $*"; }; }

envfile anthropic "$DIGEST"
dc build -q egress-agent model-gateway agent-upgrader
up fake-anthropic agent-upgrader

# spec: S298-1
agent <<'PY' || fail "S298-1 streaming through the gateway"
import asyncio, os, time
from factory_agents.kit.http_runtime import CALLER_TOKEN
from factory_agents.kit.models import ModelConfig, build_model
CALLER_TOKEN.set(os.environ["TOKEN"])  # as the runtime does for an authorized invocation

async def main():
    seen = []
    async for ev in build_model(ModelConfig.from_env()).stream([{"role": "user", "content": [{"text": "hi"}]}]):
        text = ev.get("contentBlockDelta", {}).get("delta", {}).get("text")
        if text:
            seen.append((text, time.monotonic()))
    assert [t for t, _ in seen] == ["first", "second"], seen
    assert seen[1][1] - seen[0][1] >= 2, "the reply was buffered"

asyncio.run(main())
PY
dc logs egress-frontier >"$tmp/proxy.log" # a file: `| grep -q` under pipefail can fail on a match
grep -q "CONNECT api.anthropic.com:443" "$tmp/proxy.log" || fail "S298-1: not through the egress proxy"
pass "S298-1: the Strands SDK streams through gateway and proxy, incrementally"

# spec: S298-4
agent <<'PY' || fail "S298-4 request with its own credentials"
import os, urllib.request
req = urllib.request.Request("http://model-gateway:8088/v1/messages?beta=true", data=b'{"x":1}', headers={
    "x-api-key": os.environ["TOKEN"], "Authorization": "Bearer " + os.environ["TOKEN"], "Cookie": "a=b",
    "Proxy-Authorization": "Basic eA=="})
urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=20).read()
PY
dc logs --no-log-prefix fake-anthropic >"$tmp/seen"
python3 -I - "$tmp/seen" "$KEY" <<'PY' || fail "S298-4: the upstream saw something else"
import json, sys
seen = [json.loads(l[5:]) for l in open(sys.argv[1]) if l.startswith("SEEN ")]
assert len(seen) == 2, seen
for r in seen:
    assert (r["method"], r["path"]) == ("POST", "/v1/messages"), r
    assert r["headers"]["x-api-key"] == sys.argv[2], "key"
    assert not {"authorization", "cookie", "proxy-authorization"} & set(r["headers"]), r["headers"].keys()
PY
pass "S298-4: the upstream saw the gateway's key only, on /v1/messages"

# spec: S298-2
# spec: S298-3
# spec: S298-6
# spec: S298-10
agent <<'PY' || fail "S298-2/3/6/10"
import json, os, socket, urllib.error, urllib.request
direct = urllib.request.build_opener(urllib.request.ProxyHandler({}))
def status(url, method="GET", data=None, headers={}):
    try:
        return direct.open(urllib.request.Request(url, data=data, method=method, headers=headers), timeout=8).status
    except urllib.error.HTTPError as e:
        return e.code

key = os.environ["KEY"]
assert os.environ["ANTHROPIC_API_KEY"] == "gateway-placeholder"
# This exec's own KEY aside, nothing the container was started with holds the key.
assert key.encode() not in open("/proc/1/environ", "rb").read()
for method, path in (("GET", "/v1/messages"), ("PUT", "/v1/messages"), ("POST", "/v1/messages/count_tokens"),
                     ("POST", "/v1/messages/batches"), ("POST", "/V1/MESSAGES"), ("GET", "/v1/models"), ("POST", "/")):
    got = status("http://model-gateway:8088" + path, method, b"{}" if method != "GET" else None,
                 {"x-api-key": os.environ["TOKEN"]})
    assert got == 403, (method, path, got)
messages = "http://model-gateway:8088/v1/messages"
for headers in ({}, {"x-api-key": "gateway-placeholder"}, {"x-api-key": "wrong"}, {"x-api-key": "{env.FACTORY_AGENT_TOKEN}"},
                {"Authorization": "Bearer gateway-placeholder"}, {"Authorization": os.environ["TOKEN"]},
                {"Authorization": "Bearer {env.FACTORY_AGENT_TOKEN}"}):
    assert status(messages, "POST", b"{}", headers) == 403, headers
try:
    got = status(messages, "POST", b"x" * (11 * 1024 * 1024), {"x-api-key": os.environ["TOKEN"]})
except (BrokenPipeError, ConnectionResetError, urllib.error.URLError):  # refused while still sending
    got = 413
assert got == 413, got
# Either header form is served; a wrong value beside a right one, or a repeated header, is not.
import http.client
def raw(pairs):
    c = http.client.HTTPConnection("model-gateway", 8088, timeout=20)
    c.putrequest("POST", "/v1/messages")
    for name, value in [*pairs, ("Content-Length", "2")]:
        c.putheader(name, value)
    c.endheaders(b"{}")
    return c.getresponse().status
good, bearer = ("x-api-key", os.environ["TOKEN"]), ("Authorization", "Bearer " + os.environ["TOKEN"])
for pairs in ([good], [bearer], [good, bearer]):
    assert raw(pairs) == 200, [n for n, _ in pairs]
wrong, wrong_bearer = ("x-api-key", "wrong"), ("Authorization", "Bearer wrong")
for pairs in ([good, wrong_bearer], [wrong, bearer], [good, good], [bearer, bearer], [good, wrong], [wrong, good],
              [bearer, wrong_bearer], [wrong_bearer, bearer]):
    assert raw(pairs) == 403, pairs
s = socket.create_connection(("egress-agent", 3128), timeout=10)
s.sendall(b"CONNECT api.anthropic.com:443 HTTP/1.1\r\nHost: api.anthropic.com:443\r\n\r\n")
line = s.makefile("rb").readline()
assert b" 403 " in line, line

url = "http://127.0.0.1:8080/invocations"
for headers in ({}, {"Authorization": "Bearer wrong"}, {"Authorization": os.environ["TOKEN"]}):
    assert status(url, "POST", b"{}", headers) == 401, headers
# Authenticated: the empty payload gets as far as validation.
assert status(url, "POST", b"{}", {"Authorization": "Bearer " + os.environ["TOKEN"]}) == 400
PY
pass "S298-2: no model key in the agent; S298-3: other paths and methods 403; S298-6: no model host on its proxy"
pass "S298-10: missing, wrong and malformed tokens 401; the right one is accepted"

# spec: S298-8
# spec: S298-9
agent <<'PY' || fail "S298-8/9 verification command"
from pathlib import Path
from factory_agents.kit.workspace import Workspace
Path("/tmp/probe.py").write_text('''
import os
from pathlib import Path
bad = [k for k in os.environ if k.startswith(("ANTHROPIC", "FACTORY", "OLLAMA", "OTEL")) or "proxy" in k.lower()]
assert not bad, bad
service = [p for p in Path("/proc").iterdir() if p.name.isdigit()
           and (p / "cmdline").read_bytes().split(b"\\0")[0].endswith(b"python")
           and b"factory_agents.dependency_upgrader.local" in (p / "cmdline").read_bytes()]
assert service, "no service process"
for p in service:
    try:
        (p / "environ").read_bytes()
    except PermissionError:
        continue
    raise SystemExit("service environment is readable")
print("PROBE_OK")
''')
ok, out, _ = Workspace(Path("/tmp"), [], "python /tmp/probe.py").verify_detailed()
assert ok and "PROBE_OK" in out, out
PY
pass "S298-8: a verification command sees no service variable; S298-9: cannot read the service's environment"

# spec: S298-16
# spec: S324-5
# spec: S298-17
# A real invocation: the service holds the token while its own verification command probes for it.
# The sender makes itself non-dumpable first, so it is not a place to read the token from.
dc exec -T agent-upgrader python - <<PY || fail "S298-16/17"
import ctypes, json, os, pathlib, urllib.request
assert ctypes.CDLL(None).prctl(4, 0, 0, 0, 0) == 0
ws = pathlib.Path("/workspace/probe"); ws.mkdir(exist_ok=True)
(ws / "probe.py").write_text('''
import os, pathlib, re, urllib.error, urllib.request
token = "$TOKEN"[:5] + "$TOKEN"[5:]
direct = urllib.request.build_opener(urllib.request.ProxyHandler({}))
def status(headers):
    req = urllib.request.Request("http://model-gateway:8088/v1/messages", data=b"{}", headers=headers)
    try:
        return direct.open(req, timeout=8).status
    except urllib.error.HTTPError as e:
        return e.code
for headers in ({}, {"x-api-key": "gateway-placeholder"}, {"x-api-key": "$DIGEST"},
                {"Authorization": "Bearer gateway-placeholder"}, {"Authorization": "Bearer $DIGEST"}):
    assert status(headers) == 403, headers
def read(p, what):
    try:
        if what != "mem":
            return (p / what).read_bytes()
        out = []
        with open(p / "mem", "rb", 0) as mem:
            for m in re.finditer(r"^([0-9a-f]+)-([0-9a-f]+) rw", (p / "maps").read_text(), re.M):
                start, end = (int(g, 16) for g in m.groups())
                try:
                    mem.seek(start)
                    out.append(mem.read(end - start))
                except (OSError, ValueError, OverflowError):
                    pass
        return b"".join(out)
    except OSError:
        return None
service = 0
for p in pathlib.Path("/proc").iterdir():
    if not p.name.isdigit() or int(p.name) == os.getpid():
        continue
    argv = (read(p, "cmdline") or b"").split(bytes(1))
    is_service = argv[0].endswith(b"python") and b"factory_agents.dependency_upgrader.local" in argv
    service += is_service
    for what in ("environ", "cmdline", "mem"):
        data = read(p, what)
        assert data is None or token.encode() not in data, (p.name, what)
        assert not (is_service and what != "cmdline" and data is not None), ("service readable", what)
assert service, "no service process"
pathlib.Path("ran").write_text("ok")
''')
# The image's own health check, running while the probe runs, is one of the processes it reads.
order = {"schema_version": "v0", "id": "wo-probe", "work_class": "bugfix", "autonomy_level": "A2",
         "target": {"repo": "eval/probe", "base_branch": "main"},
         "plan": {"units": ["probe"], "verification_command": "python probe.py"},
         "policy": {"budget": {"max_usd": 1}, "forbidden_paths": []}}
req = urllib.request.Request("http://127.0.0.1:8080/invocations",
    data=json.dumps({"work_order": order, "task": "PROBE-RUN", "workspace": str(ws)}).encode(),
    headers={"Authorization": "Bearer $TOKEN"})
reply = json.load(urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=120))
assert reply["status"] == "completed", reply
assert (ws / "ran").read_text() == "ok", "the probe did not pass"
PY
dc logs model-gateway agent-upgrader >"$tmp/served.log"
if grep -q "$TOKEN" "$tmp/served.log"; then fail "S298-17: the token was logged"; fi
pass "S298-16: the service is served; S298-17: its own verification command gets 403 and finds the token nowhere"
dc logs --no-log-prefix fake-anthropic >"$tmp/seen"
python3 -I - "$tmp/seen" "$KEY" "$TOKEN" <<'PY' || fail "S298-16: the upstream saw something else"
import json, sys
seen = [json.loads(l[5:]) for l in open(sys.argv[1]) if l.startswith("SEEN ")]
assert len(seen) >= 7, len(seen)  # the calls above and the service's own two
for r in seen:
    assert r["headers"]["x-api-key"] == sys.argv[2] and "authorization" not in r["headers"], r["headers"].keys()
    assert sys.argv[3] not in json.dumps(r), "the stack token left the gateway"
PY
pass "S298-16: the upstream saw the real key only, never the stack token"

# spec: S298-5
dc stop fake-anthropic >/dev/null
agent <<'PY' || fail "S298-5: the failed call"
import os, urllib.error, urllib.request
req = urllib.request.Request("http://model-gateway:8088/v1/messages", data=b"BODY-MARKER",
                             headers={"x-api-key": os.environ["TOKEN"], "x-marker": "HEADER-MARKER"})
try:
    urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=60)
    raise SystemExit("expected an upstream error")
except urllib.error.HTTPError as e:
    assert e.code in (502, 503, 504), e.code
PY
dc logs model-gateway >"$tmp/gateway.log"
if grep -Eq "BODY-MARKER|HEADER-MARKER|gateway-placeholder|$KEY|$TOKEN" "$tmp/gateway.log"; then fail "S298-5: logged"; fi
pass "S298-5: a failed upstream call logs no header or body"

# spec: S298-11
envfile anthropic not-a-digest
up agent-upgrader
agent <<'PY' || fail "S298-11 malformed digest"
import os, urllib.error, urllib.request
direct = urllib.request.build_opener(urllib.request.ProxyHandler({}))
try:
    direct.open(urllib.request.Request("http://127.0.0.1:8080/invocations", data=b"{}",
                headers={"Authorization": "Bearer " + os.environ["TOKEN"]}), timeout=8)
    raise SystemExit("accepted")
except urllib.error.HTTPError as e:
    assert e.code == 401, e.code
assert direct.open("http://127.0.0.1:8080/ping", timeout=8).status == 200
PY
pass "S298-11: a malformed digest refuses every invocation; /ping answers"

# spec: S298-3
# spec: S298-7
envfile ollama "$DIGEST"
up fake-ollama agent-upgrader model-gateway egress-agent
agent <<'PY' || fail "S298-3/7 ollama"
import socket, urllib.error, urllib.request
def status(url, method="GET", proxied=True):
    opener = urllib.request.build_opener() if proxied else urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        return opener.open(urllib.request.Request(url, data=b"{}" if method == "POST" else None, method=method), timeout=15).status
    except urllib.error.HTTPError as e:
        return e.code
base = "http://fake-ollama:11434"
for method, path, want in (("POST", "/api/chat", 200), ("GET", "/api/tags", 200), ("GET", "/api/version", 200),
                           ("GET", "/api/chat", 403), ("POST", "/api/tags", 403), ("POST", "/api/pull", 403),
                           ("POST", "/api/create", 403), ("DELETE", "/api/delete", 403), ("POST", "/api/chat/x", 403),
                           ("POST", "/api/chat/../pull", 403), ("GET", "/", 403)):
    got = status(base + path, method)
    assert got == want, (method, path, got)
s = socket.create_connection(("egress-agent", 3128), timeout=10)
s.sendall(b"CONNECT fake-ollama:11434 HTTP/1.1\r\nHost: fake-ollama:11434\r\n\r\n")
line = s.makefile("rb").readline()
assert b" 403 " in line, line
import os
req = urllib.request.Request("http://model-gateway:8088/v1/messages", data=b"{}", headers={"x-api-key": os.environ["TOKEN"]})
try:
    urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=15)
    raise SystemExit("gateway open with ollama")
except urllib.error.HTTPError as e:
    assert e.code == 403, e.code
PY
pass "S298-7: Ollama inference and listing only, no tunnel; S298-3: the gateway is closed with provider ollama"

# spec: S298-15
# A first start with no token digest and no model key: healthy, and invocations are refused.
dc down -v --remove-orphans >"$tmp/down.log" 2>&1 || { cat "$tmp/down.log"; fail "down before S298-15"; }
KEY='' envfile anthropic ""
up agent-upgrader frontier model-gateway
for service in agent-upgrader frontier; do
  dc exec -T -e TOKEN="$TOKEN" "$service" python - <<'PY' || fail "S298-15: $service"
import os, urllib.error, urllib.request
assert os.environ.get("FACTORY_AGENT_TOKEN_SHA256", "") == ""
direct = urllib.request.build_opener(urllib.request.ProxyHandler({}))
for headers in ({}, {"Authorization": "Bearer " + os.environ["TOKEN"]}):
    try:
        direct.open(urllib.request.Request("http://127.0.0.1:8080/invocations", data=b"{}", headers=headers), timeout=8)
        raise SystemExit("accepted")
    except urllib.error.HTTPError as e:
        assert e.code == 401, e.code
assert direct.open("http://127.0.0.1:8080/ping", timeout=8).status == 200
PY
done
dc exec -T model-gateway sh -c 'test -z "$ANTHROPIC_API_KEY$FACTORY_AGENT_TOKEN"' || fail "S298-15: the gateway has a key"
# spec: S298-16
dc exec -T -e TOKEN="$TOKEN" agent-upgrader python - <<'PY' || fail "S298-16: a gateway with no token served a call"
import os, urllib.error, urllib.request
direct = urllib.request.build_opener(urllib.request.ProxyHandler({}))
for headers in ({}, {"x-api-key": ""}, {"x-api-key": "gateway-placeholder"}, {"x-api-key": os.environ["TOKEN"]},
                {"x-api-key": "{env.FACTORY_AGENT_TOKEN}"}, {"Authorization": "Bearer "},
                {"Authorization": "Bearer " + os.environ["TOKEN"]}):
    try:
        direct.open(urllib.request.Request("http://model-gateway:8088/v1/messages", data=b"{}", headers=headers), timeout=8)
        raise SystemExit("served")
    except urllib.error.HTTPError as e:
        assert e.code == 403, (headers, e.code)
PY
pass "S298-15: healthy with no token and no model key; every invocation is refused"
echo "PASS"
