"""Container CI runner (step 5). Runs real commands; no model calls."""
import importlib
import sys

import pytest

from factory_agents.ci import handler
from factory_agents.kit.http_runtime import BadRequest


@pytest.fixture
def ci(tmp_path, monkeypatch):
    base = tmp_path / "ci"
    (base / "wo-1").mkdir(parents=True)
    monkeypatch.setattr(handler, "CI_BASE", str(base))
    return base / "wo-1"


def run(d, cmd):
    return handler.handle({"work_order_id": "wo-1", "head_sha": "abc", "verification_command": cmd, "dir": str(d)})


def test_pass(ci):
    (ci / "requirements.txt").write_text("requests==2.32.3\n")
    r = run(ci, "grep -q requests==2.32.3 requirements.txt")
    assert r == {"passed": True, "exit_code": 0, "timed_out": False, "output_tail": ""}


def test_failing_command_is_a_result_not_an_error(ci):
    r = run(ci, "sh -c 'echo boom >&2; exit 3'")
    assert r["passed"] is False and r["exit_code"] == 3 and "boom" in r["output_tail"]


def test_no_shell_semantics_same_as_agent_tool(ci):
    # shlex split, no shell: `&&` is an argument to `true`, not an operator. Matches the agent's verify tool.
    assert run(ci, "true && false")["passed"] is True


def test_output_tail_truncated(ci):
    r = run(ci, "python3 -c \"print('x'*10000)\"")
    assert r["passed"] and len(r["output_tail"]) <= 4000


def test_timeout_is_a_failed_result(ci, monkeypatch):
    monkeypatch.setattr(handler, "TIMEOUT_S", 1)
    r = run(ci, "sleep 5")
    assert r["passed"] is False and r["timed_out"] is True and r["exit_code"] is None


def test_missing_binary_is_bad_request(ci):
    with pytest.raises(BadRequest, match="not runnable"):
        run(ci, "no-such-binary-xyz --version")


@pytest.mark.parametrize("payload, msg", [
    ([], "JSON object"),
    ({"dir": "/ci/x"}, "verification_command"),
    ({"verification_command": "true"}, "dir is required"),
    ({"verification_command": "true", "dir": "/etc"}, "must be under"),
])
def test_bad_payloads(ci, payload, msg):
    with pytest.raises(BadRequest, match=msg):
        handler.handle(payload)


def test_dir_must_be_strictly_inside_base(ci):
    with pytest.raises(BadRequest, match="must be under"):
        run(ci.parent, "true")


def test_ci_entrypoint_imports_without_strands_or_model_sdks(monkeypatch):
    for blocked in ("strands", "anthropic", "ollama", "bedrock_agentcore", "boto3"):
        monkeypatch.setitem(sys.modules, blocked, None)
    for mod in [m for m in sys.modules if m == "factory_agents" or m.startswith("factory_agents.")]:
        monkeypatch.delitem(sys.modules, mod)  # no cached kit module may hide a heavy import
    importlib.import_module("factory_agents.ci.local")


def _alive(pid: int) -> bool:
    import os
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    # A zombie still answers kill(0); treat it as dead (the parent here is pytest, which reaps later).
    try:
        with open(f"/proc/{pid}/stat") as f:
            return f.read().split()[2] != "Z"
    except FileNotFoundError:
        import subprocess as sp
        st = sp.run(["ps", "-o", "stat=", "-p", str(pid)], capture_output=True, text=True).stdout.strip()
        return bool(st) and not st.startswith("Z")


def test_backgrounded_process_is_killed_after_verify(ci):
    import time
    r = run(ci, "sh -c 'sleep 30 & echo $! > bg.pid'")
    assert r["passed"]
    pid = int((ci / "bg.pid").read_text())
    time.sleep(0.2)
    assert not _alive(pid), "background child outlived verify"


def test_grandchild_is_killed_on_timeout(ci, monkeypatch):
    import time
    monkeypatch.setattr(handler, "TIMEOUT_S", 1)
    r = run(ci, "sh -c 'sh -c \"sleep 30\" & echo $! > gc.pid; wait'")
    assert r["timed_out"] is True
    pid = int((ci / "gc.pid").read_text())
    time.sleep(0.2)
    assert not _alive(pid), "grandchild outlived the timeout"
