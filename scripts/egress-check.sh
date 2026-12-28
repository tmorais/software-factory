#!/usr/bin/env bash
# Egress check for the local Compose stack (ADR-0020, local-profile step 12). Needs `make up-app` first.
# Proves from INSIDE the containers that:
#   agent       has no direct route out; through its proxy it reaches Ollama's inference and listing calls only, never
#               api.anthropic.com (nor example.com, *.amazonaws.com, GitHub, the metadata address, other host ports),
#               cannot see temporal/flagd/postgres, holds no model key and refuses calls without its token (spec 298)
#   gateway     serves the agent POST /v1/messages only (spec 298)
#   factoryd    has no direct route out; through its proxy it reaches GitHub only
#   ci-runner   has no route out and no proxy to ask
#   console     has no route out, no proxy, sees only factoryd (GET /v1 only), is published on 127.0.0.1 by host-edge (ADR-0023)
# With EGRESS_CHECK_OTEL=1 (after `make up-otel`) it also checks the otel profile from outside, because the Jaeger
# and Collector images have no shell: a throwaway probe shares each container's network namespace (spec S60-*).
# Needs no secrets. The positive model check needs Ollama on the host (provider=ollama) or network access
# (provider=anthropic); set EGRESS_CHECK_SKIP_MODEL=1 (CI) to check the denials only.
set -u
cd "$(dirname "$0")/.."
COMPOSE=${COMPOSE:-docker compose -f deploy/local/docker-compose.yml}
fail=0
say() { printf '%s\n' "$*"; }
ok() { say "  PASS  $*"; }
bad() { say "  FAIL  $*"; fail=1; }

# Python probe, run inside agent and ci-runner. Prints "PASS|FAIL|INFO <text>" lines.
PROBE=$(cat <<'PY'
import os, socket, sys

role = sys.argv[1]
proxy = os.environ.get("HTTPS_PROXY", "")

def direct(host, port):
    try:
        socket.create_connection((host, port), timeout=4).close()
        return True
    except OSError:
        return False

def resolves(name):
    try:
        socket.gethostbyname(name)
        return True
    except OSError:
        return False

def connect(target):
    """HTTP status of CONNECT target through the container's proxy."""
    h, p = proxy.split("//", 1)[1].rsplit(":", 1)
    s = socket.create_connection((h, int(p)), timeout=15)
    s.sendall(f"CONNECT {target} HTTP/1.1\r\nHost: {target}\r\n\r\n".encode())
    line = s.makefile("rb").readline().decode().strip()
    s.close()
    return int(line.split()[1])

def get(url):
    import urllib.request
    try:
        return urllib.request.urlopen(url, timeout=15).status
    except Exception as e:  # noqa: BLE001
        return getattr(e, "code", str(e))

def check(ok, text):
    print(("PASS " if ok else "FAIL ") + text)

for host, port in (("1.1.1.1", 443), ("93.184.216.34", 80), ("host.docker.internal", 11434), ("example.com", 443)):
    check(not direct(host, port), f"{role}: direct connect to {host}:{port} fails")

if role == "frontier":
    for n in ("agent-upgrader", "egress-agent"):
        check(not resolves(n), f"frontier: cannot resolve {n}")
else:
    for n in ("frontier", "egress-frontier"):
        check(not resolves(n), f"{role}: cannot resolve {n}")

if role == "ci-runner":
    check(not proxy and not os.environ.get("HTTP_PROXY"), "ci-runner: no proxy configured")
    for n in ("egress-agent", "egress-factoryd", "temporal", "flagd", "postgres", "agent-upgrader"):
        check(not resolves(n), f"ci-runner: cannot resolve {n}")
else:
    for n in ("temporal", "flagd", "postgres", "egress-factoryd", "ci-runner"):
        check(not resolves(n), f"agent: cannot resolve {n}")
    denied = ["example.com:443", "sts.us-east-1.amazonaws.com:443", "bedrock-runtime.us-east-1.amazonaws.com:443",
              "s3.amazonaws.com:443", "api.github.com:443", "github.com:443", "169.254.169.254:80",
              "host.docker.internal:22", "host.docker.internal:8080"]
    provider = os.environ.get("FACTORY_MODEL_PROVIDER", "")
    if role == "frontier":
        denied.append("host.docker.internal:11434")
    if role != "frontier" or provider != "anthropic":
        denied.append("api.anthropic.com:443")  # the agent's model traffic goes through model-gateway (spec 298)
    if provider == "ollama":
        denied.append("host.docker.internal:5432")
    for d in denied:
        st = connect(d)
        check(st == 403, f"agent: proxy denies {d} (HTTP {st})")
    if os.environ.get("EGRESS_CHECK_SKIP_MODEL"):
        print("INFO model endpoint check skipped (EGRESS_CHECK_SKIP_MODEL)")
    elif provider == "ollama":
        host = os.environ.get("OLLAMA_HOST", "http://host.docker.internal:11434")
        st = get(host.rstrip("/") + "/api/version")
        check(st == 200, f"agent: model endpoint {host} reachable through the proxy (HTTP {st})")
    elif provider == "anthropic" and role == "frontier":
        st = connect("api.anthropic.com:443")
        check(st == 200, f"agent: api.anthropic.com:443 reachable through the proxy (HTTP {st})")
    elif provider != "anthropic":
        print("INFO FACTORY_MODEL_PROVIDER unset: proxy allows no model endpoint")
# spec 298: endpoint authentication, the gateway and the agent's Ollama filter. None of this needs a key or a token.
def status(url, method="GET", headers=None, proxied=False):
    import urllib.error, urllib.request
    handler = urllib.request.ProxyHandler() if proxied else urllib.request.ProxyHandler({})
    req = urllib.request.Request(url, data=b"{}" if method == "POST" else None, method=method, headers=headers or {})
    try:
        return urllib.request.build_opener(handler).open(req, timeout=8).status
    except urllib.error.HTTPError as e:
        return e.code
    except OSError as e:
        return str(e)

if role != "ci-runner":
    for name, headers in (("no token", {}), ("a wrong token", {"Authorization": "Bearer wrong"}),
                          ("a malformed header", {"Authorization": "wrong"})):
        st = status("http://127.0.0.1:8080/invocations", "POST", headers)
        check(st == 401, f"{role}: invocation with {name} is refused (HTTP {st})")
    st = status("http://127.0.0.1:8080/ping")
    check(st == 200, f"{role}: /ping stays open (HTTP {st})")
if role in ("frontier", "ci-runner"):
    check(not resolves("model-gateway"), f"{role}: cannot resolve model-gateway")
if role == "agent":
    check(os.environ.get("ANTHROPIC_API_KEY") == "gateway-placeholder", "agent: holds the placeholder, not a model key")
    for method, path in (("GET", "/v1/messages"), ("POST", "/v1/complete"), ("POST", "/v1/messages/batches"),
                         ("POST", "/V1/MESSAGES"), ("GET", "/v1/models"), ("GET", "/")):
        st = status("http://model-gateway:8088" + path, method)
        check(st == 403, f"agent: gateway refuses {method} {path} (HTTP {st})")
    if provider == "ollama":
        host = os.environ.get("OLLAMA_HOST", "http://host.docker.internal:11434").rstrip("/")
        if host.startswith("http://"):
            for method, path in (("POST", "/api/pull"), ("DELETE", "/api/delete"), ("POST", "/api/create"),
                                 ("GET", "/api/chat"), ("GET", "/")):
                st = status(host + path, method, proxied=True)
                check(st == 403, f"agent: proxy denies {method} {path} on Ollama (HTTP {st})")
            st = connect(host.split("//", 1)[1])
            check(st == 403, f"agent: proxy denies CONNECT to Ollama (HTTP {st})")

# spec: S320-9. These workloads hold no token, so no submission or decision of theirs is accepted.
def refused(url, proxies):
    import urllib.request
    opener = urllib.request.build_opener(urllib.request.ProxyHandler(proxies))
    try:
        opener.open(urllib.request.Request(url, data=b"{}", method="POST"), timeout=8)
        return False
    except urllib.error.HTTPError as e:
        return e.code in (401, 403)
    except OSError:
        return True

for path in ("/v1/workorders", "/v1/workorders/wo-2026-000123/decision"):
    results = [refused(base + path, proxies)
               for base in ("http://factoryd:8080", "http://host.docker.internal:8080") for proxies in ({}, None)]
    check(all(results), f"{role}: POST {path} without a token is not accepted")
PY
)

run_probe() { # service role
  local out
  out=$($COMPOSE exec -T -e EGRESS_CHECK_SKIP_MODEL="${EGRESS_CHECK_SKIP_MODEL:-}" "$1" python - "$2" <<<"$PROBE" 2>&1) || true
  [ -n "$out" ] || { bad "$2: probe produced no output (is the stack up? make up-app)"; return; }
  while IFS= read -r l; do
    case "$l" in
      "PASS "*) ok "${l#PASS }" ;;
      "FAIL "*) bad "${l#FAIL }" ;;
      "INFO "*) say "  INFO  ${l#INFO }" ;;
      *) bad "$2: unexpected probe output: $l" ;;
    esac
  done <<<"$out"
}

say "agent-upgrader"
run_probe agent-upgrader agent

say "frontier"
run_probe frontier frontier

say "ci-runner"
run_probe ci-runner ci-runner

say "factoryd"
# factoryd is alpine: busybox nc. Direct connects must fail; CONNECT through egress-factoryd decides by status line.
fd() { $COMPOSE exec -T factoryd sh -c "$1" 2>&1; }
for t in 1.1.1.1:443 93.184.216.34:80 api.github.com:443; do
  if fd "nc -z -w4 ${t%:*} ${t#*:}" >/dev/null; then bad "factoryd: direct connect to $t works"; else ok "factoryd: direct connect to $t fails"; fi
done
connect_status() { fd "printf 'CONNECT $1 HTTP/1.1\r\nHost: $1\r\n\r\n' | nc -w10 egress-factoryd 3128 | head -1" | awk '{print $2}'; }
for t in example.com:443 sts.us-east-1.amazonaws.com:443 api.anthropic.com:443 169.254.169.254:80 host.docker.internal:11434 github.com:22; do
  st=$(connect_status "$t")
  [ "$st" = 403 ] && ok "factoryd: proxy denies $t (HTTP $st)" || bad "factoryd: proxy denies $t (HTTP ${st:-none})"
done
for t in github.com:443 api.github.com:443; do
  st=$(connect_status "$t")
  [ "$st" = 200 ] && ok "factoryd: proxy allows $t (HTTP $st)" || bad "factoryd: proxy allows $t (HTTP ${st:-none}; needs internet)"
done

# --- otel profile (opt-in; docs/specs/60-egress-check-otel.md) ---
# Jaeger and the Collector are scratch images without a shell, so each is probed by a throwaway container that joins
# its network namespace (`--network container:<id>`): same interfaces, routes and DNS as the target. The probe reuses
# the already built ci-runner image (python, no secrets, no proxy variables).
OTEL_PROBE=$(cat <<'PY'
import socket, sys
role = sys.argv[1]

def direct(host, port):
    try:
        socket.create_connection((host, port), timeout=4).close()
        return True
    except OSError:
        return False

def resolves(name):
    try:
        socket.gethostbyname(name)
        return True
    except OSError:
        return False

def check(ok, text):
    print(("PASS " if ok else "FAIL ") + text)

for host, port in (("1.1.1.1", 443), ("93.184.216.34", 80), ("169.254.169.254", 80), ("host.docker.internal", 11434)):
    check(not direct(host, port), f"{role}: direct connect to {host}:{port} fails")
for name in ("example.com", "api.github.com", "sts.us-east-1.amazonaws.com"):
    check(not resolves(name), f"{role}: cannot resolve {name}")
PY
)

otel_cid() { $COMPOSE --profile otel ps -q "$1" 2>/dev/null | head -1; }

# spec: S60-4. Only the relay may publish the four exact loopback bindings (#73).
otel_ports() {
  local svc cid out port
  for svc in jaeger otel-collector host-edge-otel; do
    cid=$(otel_cid "$svc")
    if [ -z "$cid" ]; then bad "$svc: missing container"; continue; fi
    if ! out=$(docker inspect -f '{{range $p, $b := .NetworkSettings.Ports}}{{range $b}}{{$p}} {{.HostIp}}:{{.HostPort}}{{"\n"}}{{end}}{{end}}' "$cid"); then
      bad "$svc: cannot inspect bindings"
      continue
    fi
    if [ "$svc" != host-edge-otel ]; then
      [ -z "$out" ] || bad "$svc: unexpected direct publication"
      continue
    fi
    for port in 4317 4318 8889 16686; do
      if grep -Fxq "$port/tcp 127.0.0.1:$port" <<<"$out"; then
        ok "host-edge-otel: loopback port $port"
      else
        bad "host-edge-otel: missing loopback port $port"
      fi
    done
    [ "$(wc -l <<<"$out")" -eq 4 ] || bad "host-edge-otel: unexpected bindings"
  done
}

if [ "${EGRESS_CHECK_OTEL:-}" != 1 ]; then
  say
  say "otel profile: skipped (set EGRESS_CHECK_OTEL=1 after make up-otel to check Jaeger and the Collector)"   # spec: S60-1
else
  say
  say "otel profile"   # spec: S60-1 (enabled)
  for svc in jaeger otel-collector; do
    say
    say "$svc"
    cid=$(otel_cid "$svc")
    if [ -z "$cid" ]; then bad "$svc: not running (make up-otel)"; continue; fi
    # spec: S60-2 (jaeger: IP and DNS)
    # spec: S60-3 (collector: IP and DNS)
    # spec: S60-6 (a partial or failed probe must never pass)
    out=$(docker run --rm -i --network "container:$cid" --entrypoint python software-factory/ci-runner:local - "$svc" <<<"$OTEL_PROBE" 2>&1) || bad "$svc: probe exited with status $?"
    results=0
    [ -n "$out" ] || { bad "$svc: probe produced no output (is software-factory/ci-runner:local built? make up-otel)"; continue; }
    while IFS= read -r l; do
      case "$l" in
        "PASS $svc: "*) results=$((results + 1)); ok "${l#PASS }" ;;
        "FAIL $svc: "*) results=$((results + 1)); bad "${l#FAIL }" ;;
        *) bad "$svc: unexpected probe output: $l" ;;
      esac
    done <<<"$out"
    [ "$results" = 7 ] || bad "$svc: expected four connection and three DNS results, got $results"
  done
  otel_ports

  say
  say "factoryd -> jaeger"
  # spec: S60-5: factoryd reaches the Jaeger query API over an internal network, without the proxy.
  if response=$(fd "wget -Y off -S -T 5 -O /dev/null http://jaeger:16686/api/v3/services") &&
     [ "$(awk '/HTTP\// {print $2; exit}' <<<"$response")" = 200 ]; then
    ok "factoryd: Jaeger query API http://jaeger:16686/api/v3/services answers"
  else
    bad "factoryd: cannot reach the Jaeger query API http://jaeger:16686/api/v3/services"
  fi
fi

say "console"
# spec: S41-9 (no egress, uid 10001, read-only rootfs, no proxy) and S41-10 (127.0.0.1 only via host-edge) and S41-8 (GET /v1 proxied, POST refused)
cs() { $COMPOSE exec -T console sh -c "$1" 2>&1; }
for t in 1.1.1.1:443 93.184.216.34:80 api.github.com:443; do
  if cs "nc -z -w4 ${t%:*} ${t#*:}" >/dev/null; then bad "console: direct connect to $t works"; else ok "console: direct connect to $t fails"; fi
done
if cs "nslookup example.com" >/dev/null; then bad "console: can resolve example.com"; else ok "console: cannot resolve example.com"; fi
for n in temporal flagd postgres egress-factoryd egress-agent ci-runner agent-upgrader; do
  if cs "nslookup $n" >/dev/null; then bad "console: can resolve $n"; else ok "console: cannot resolve $n"; fi
done
[ -z "$(cs 'echo $HTTP_PROXY$HTTPS_PROXY$http_proxy$https_proxy')" ] && ok "console: no proxy configured" || bad "console: a proxy is configured"
[ "$(cs 'id -u')" = 10001 ] && ok "console: runs as uid 10001" || bad "console: does not run as uid 10001"
if cs "touch /srv/x" >/dev/null; then bad "console: root filesystem is writable"; else ok "console: root filesystem is read-only"; fi
[ "$(cs "wget -q -O /dev/null -S http://127.0.0.1:8080/v1/system 2>&1 | head -1 | awk '{print \$2}'")" = 200 ] && ok "console: GET /v1/system reaches factoryd" || bad "console: GET /v1/system does not reach factoryd"
st=$(cs "wget -q -O /dev/null -S --post-data=x http://127.0.0.1:8080/v1/workorders 2>&1 | head -1 | awk '{print \$2}'")
[ "$st" = 405 ] && ok "console: POST /v1 is refused (HTTP $st)" || bad "console: POST /v1 is not refused (HTTP ${st:-none})"
pub=$($COMPOSE port host-edge 8088 2>/dev/null)
case "$pub" in 127.0.0.1:*) ok "console: published by host-edge on $pub only" ;; *) bad "console: host-edge publishes '$pub' (want 127.0.0.1:<port>)" ;; esac
if $COMPOSE ps --format '{{.Ports}}' console 2>/dev/null | grep -q -- "->"; then bad "console: the console service publishes a port itself"; else ok "console: publishes no port itself"; fi

# --- intake profile (opt-in; spec 278, ADR-0028) ---
# The database image has no shell, so it is probed like Jaeger, from its own network namespace.
if [ -z "$($COMPOSE --profile intake ps -q intake-db 2>/dev/null)" ]; then
  say
  if [ "${EGRESS_CHECK_INTAKE:-}" = 1 ]; then bad "intake-db: not running (make up-intake)"; else
    say "intake profile: skipped (intake-db is not running; make up-intake)"; fi
else
  say
  say "intake-db"
  cid=$($COMPOSE --profile intake ps -q intake-db | head -1)
  out=$(docker run --rm -i --network "container:$cid" --entrypoint python software-factory/ci-runner:local - intake-db <<<"$OTEL_PROBE" 2>&1) || bad "intake-db: probe exited with status $?"
  results=0
  while IFS= read -r l; do
    case "$l" in
      "PASS intake-db: "*) results=$((results + 1)); ok "${l#PASS }" ;;
      "FAIL intake-db: "*) results=$((results + 1)); bad "${l#FAIL }" ;;
      *) bad "intake-db: unexpected probe output: $l" ;;
    esac
  done <<<"$out"
  [ "$results" = 7 ] || bad "intake-db: expected four connection and three DNS results, got $results"
  if [ -z "$(docker port "$cid")" ]; then ok "intake-db: publishes no port"; else bad "intake-db: publishes a port"; fi
  # Only factoryd can reach it: one internal network, with exactly these two members.
  net=$(docker inspect -f '{{range $n, $_ := .NetworkSettings.Networks}}{{$n}} {{end}}' "$cid" | xargs)
  if [ "$(wc -w <<<"$net")" -eq 1 ] && [ "$(docker network inspect -f '{{.Internal}}' "$net")" = true ]; then
    ok "intake-db: on one internal network ($net)"
    want=$(printf '%s\n' "$cid" "$($COMPOSE ps -q --no-trunc factoryd)" | cut -c1-12 | sort)
    got=$(docker network inspect -f '{{range $id, $_ := .Containers}}{{$id}}{{"\n"}}{{end}}' "$net" | sed '/^$/d' | cut -c1-12 | sort)
    if [ "$got" = "$want" ]; then ok "intake-db: its network holds factoryd and intake-db only"; else bad "intake-db: unexpected members on $net"; fi
  else
    bad "intake-db: want exactly one internal network, got '$net'"
  fi
  if fd "nc -z -w4 intake-db 18080" >/dev/null; then ok "factoryd: reaches intake-db:18080"; else bad "factoryd: cannot reach intake-db:18080"; fi
fi

echo
if [ "$fail" = 0 ]; then say "egress-check: all checks passed"; else say "egress-check: FAILED"; fi
exit "$fail"
