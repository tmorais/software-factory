#!/usr/bin/env python3
"""Owner CLI for the feedback inbox (spec 278): add, list, show, decide.

Run through `make intake-*`. Free text comes from a file. The owner token is typed at a hidden prompt, or, when
INTAKE_KEYCHAIN names a macOS Keychain item, piped in on stdin by the make recipe that reads it. It is never taken
from arguments, the environment or a repo file, and it is only ever sent to a loopback address, without a proxy.
Stdlib only.
"""

import getpass
import hashlib
import json
import os
import sys
import unicodedata
import urllib.error
import urllib.parse
import urllib.request

DEFAULT_TARGET = "tmorais/factory-sandbox"
MAX_FILE = 100 * 1024


def clean(value):
    """Remove terminal control and formatting characters (escapes, bidi overrides) from anything printed."""
    if isinstance(value, str):
        return "".join(c for c in value if c in "\n\t" or unicodedata.category(c)[0] != "C")
    if isinstance(value, list):
        return [clean(v) for v in value]
    if isinstance(value, dict):
        return {clean(k): clean(v) for k, v in value.items()}
    return value


def arg(env, name, required=False, default=""):
    value = env.get("INTAKE_" + name, "") or default
    if required and not value:
        raise SystemExit(name + "= is required")
    return value


def read_file(env):
    with open(arg(env, "FILE", required=True), "rb") as f:
        data = f.read(MAX_FILE + 1)
    if len(data) > MAX_FILE:
        raise SystemExit("FILE is over 100 KB")
    return data.decode("utf-8").replace("\r\n", "\n")


def title_and_body(text):
    title, _, body = text.partition("\n")
    title = title.lstrip("#").strip()
    if not title or not body.strip():
        raise SystemExit("FILE needs a title on the first line and text below it")
    return title, body.strip("\n")


def signal(env):
    text = read_file(env)
    title, body = title_and_body(text)
    out = {
        "source": "manual",
        # The same file again is the same signal.
        "external_id": arg(env, "REF", default=hashlib.sha256(text.encode()).hexdigest()),
        "target_repo": arg(env, "TARGET", default=DEFAULT_TARGET),
        "title": title,
        "text": body,
    }
    for name, field in (("GROUP", "group_key"), ("URL", "url")):
        if arg(env, name):
            out[field] = arg(env, name)
    if arg(env, "PRIVATE"):
        out["private"] = True
    return out


def decision(env):
    action = arg(env, "ACTION", required=True)
    try:
        out = {"action": action, "revision": int(arg(env, "REV", required=True))}
    except ValueError:
        raise SystemExit("REV= is the revision that intake-show printed")
    if action == "approve":
        out["title"], out["body"] = title_and_body(read_file(env))
        out["work_class"] = arg(env, "CLASS", required=True)
        out["target_repo"] = arg(env, "TARGET", required=True)  # where it is published is never assumed
    elif action in ("decline", "needs-info"):
        out["reason"] = read_file(env).strip()
    elif action == "snooze":
        out["until"] = arg(env, "UNTIL", required=True)
    elif action == "duplicate":
        out["of"] = arg(env, "OF", required=True)
    else:
        raise SystemExit("ACTION= must be approve, decline, needs-info, snooze or duplicate")
    return out


def api_base(env):
    base = arg(env, "API", default="http://127.0.0.1:8080").rstrip("/")
    u = urllib.parse.urlsplit(base)
    if u.scheme != "http" or u.hostname not in ("127.0.0.1", "localhost", "::1") or "@" in u.netloc:
        raise SystemExit("API= must be a loopback http address")
    return base


def request_for(command, env):
    """Returns (method, path, body) and validates every input before the token is asked for."""
    if command == "add":
        return "POST", "/v1/signals", signal(env)
    if command == "list":
        query = {k.lower(): arg(env, k) for k in ("STATE", "LIMIT", "CURSOR") if arg(env, k)}
        return "GET", "/v1/candidates" + ("?" + urllib.parse.urlencode(query) if query else ""), None
    path = "/v1/candidates/" + urllib.parse.quote(arg(env, "ID", required=True), safe="")
    if command == "show":
        return "GET", path, None
    if command == "decide":
        return "POST", path + "/decision", decision(env)
    raise SystemExit("usage: intake.py add|list|show|decide")


def owner_token(env):
    if arg(env, "KEYCHAIN"):
        # A terminal here means nothing is piped in; reading it would echo the token.
        token = "" if sys.stdin.isatty() else sys.stdin.readline().strip()
        if not token:
            raise SystemExit("cannot read the Keychain item (run through make intake-*)")
        return token
    if not sys.stdin.isatty():
        raise SystemExit("no terminal for the hidden prompt: run it interactively or set KEYCHAIN=<item>")
    return getpass.getpass("Owner token: ").strip()


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def send(base, method, path, body, token):
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), _NoRedirect)
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base + path, data=data, method=method)
    req.add_header("Authorization", "Bearer " + token)
    if data is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with opener.open(req, timeout=30) as resp:
            return resp.status, json.loads(resp.read() or b"null")
    except urllib.error.HTTPError as e:
        try:
            return e.code, json.loads(e.read())
        except ValueError:
            return e.code, {"error": e.reason}
    except urllib.error.URLError as e:
        raise SystemExit("cannot reach the factory API: " + str(e.reason))


def main(argv, env):
    command = argv[1] if len(argv) == 2 else ""
    base = api_base(env)
    method, path, body = request_for(command, env)
    status, out = send(base, method, path, body, owner_token(env))
    print("HTTP %d" % status)
    print(json.dumps(clean(out), indent=2, ensure_ascii=False))
    return 0 if status < 300 else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv, os.environ))
