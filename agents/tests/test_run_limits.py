"""Limits inside one implementer run (specs 159 and 298, ADR-0031). Scripted model: no model calls."""
import subprocess
import sys

import pytest

from factory_agents.dependency_upgrader import handler
from factory_agents.kit import limits
from factory_agents.kit.workorder import SUPPORTED_SCHEMA
from factory_agents.kit.workspace import Workspace
from test_golden_tasks import FakeModel

PASS, FAIL = f"{sys.executable} -c 'pass'", f"{sys.executable} -c 'raise SystemExit(1)'"
LIST = ("list_dir", {"path": "."})
VERIFY = ("verify", {})
CHANGE = ("write_file", {"path": "a.txt", "content": "x"})


@pytest.fixture
def run(tmp_path, monkeypatch):
    monkeypatch.setattr(handler, "WORKSPACE_BASE", str(tmp_path))
    monkeypatch.setenv("FACTORY_MODEL_PROVIDER", "anthropic")
    monkeypatch.setenv("FACTORY_MODEL_ID", "claude-sonnet-5-6")

    def _run(steps, *, repo="TMorais/software-factory", command=PASS, max_usd=10.0, input_tokens=1000, **payload):
        model = FakeModel(steps, input_tokens)
        monkeypatch.setattr(handler, "build_model", lambda cfg: model)
        order = {"schema_version": SUPPORTED_SCHEMA, "id": "wo-limits", "work_class": "bugfix", "autonomy_level": "A2",
                 "target": {"repo": repo, "base_branch": "main"},
                 "plan": {"units": ["fix"], "verification_command": command},
                 "policy": {"budget": {"max_usd": max_usd}, "forbidden_paths": []}}
        reply = handler.handle({"work_order": order, "task": "fix", "workspace": str(tmp_path), **payload})
        return reply, len(model.seen)

    return _run


# spec: S324-2
# spec: S159-2
def test_no_model_call_after_the_cap_is_reached(run):
    reply, calls = run([LIST] * 10, max_usd=0.5, input_tokens=100_000)  # one call costs about $0.20
    assert calls == 3 and reply["status"].startswith("budget-exceeded")
    assert reply["cost_usd"] >= 0.5  # the whole spend, the call that passed the cap included


# spec: S324-2
# spec: S159-2
def test_what_earlier_attempts_spent_lowers_the_cap(run):
    reply, calls = run([LIST] * 10, max_usd=10, input_tokens=100_000, remaining_usd=0.1)
    assert calls == 1 and reply["status"].startswith("budget-exceeded")
    reply, calls = run([LIST], remaining_usd=0)
    assert calls == 0 and reply["status"].startswith("budget-exceeded") and reply["cost_usd"] == 0


# spec: S324-2
# spec: S159-2
@pytest.mark.parametrize("remaining", [-1, float("nan"), "1", None, True])
def test_bad_remaining_budget_is_refused(run, remaining):
    with pytest.raises(handler.PayloadError):
        run([LIST], remaining_usd=remaining)


# spec: S324-2
# spec: S159-3
def test_turn_limit(run):
    reply, calls = run([LIST] * (limits.MAX_MODEL_TURNS + 5))
    assert calls == limits.MAX_MODEL_TURNS
    assert reply["status"] == f"limit-reached: reached {limits.MAX_MODEL_TURNS} model turns"
    assert reply["cost_usd"] > 0


# spec: S324-2
# spec: S159-3
def test_failed_verify_limit(run):
    reply, calls = run([VERIFY] * 10, command=FAIL)
    assert calls == limits.MAX_FAILED_VERIFIES and reply["status"] == "limit-reached: verify failed 3 times"
    assert reply["cost_usd"] > 0


# spec: S324-2
# spec: S159-3
def test_deadline(run, monkeypatch):
    monkeypatch.setattr(limits, "DEADLINE_S", -1)
    reply, calls = run([LIST] * 3)
    assert calls == 0 and reply["status"].startswith("limit-reached: reached the run deadline")


# spec: S324-2
# spec: S159-3
def test_verify_cannot_outlast_the_deadline(tmp_path):
    ws = Workspace(tmp_path, verification_command=f"{sys.executable} -c 'import time; time.sleep(30)'")
    ws.deadline = limits.time.monotonic() + 0.2
    with pytest.raises(subprocess.TimeoutExpired):
        ws.verify()
    assert ws.failed_verifies == 1 and not ws.verified
    ws.deadline = limits.time.monotonic() - 1
    assert ws.verify() == (False, "not run: the run deadline has passed")


# spec: S324-2
# spec: S159-4
@pytest.mark.parametrize("steps, status", [
    ([CHANGE, VERIFY], "completed"),  # stopped, but what is in the tree passed
    ([VERIFY, CHANGE], "limit-reached"),  # changed after it passed
])
def test_stopped_run_completes_only_with_a_passing_tree(run, monkeypatch, steps, status):
    monkeypatch.setattr(limits, "MAX_MODEL_TURNS", len(steps))
    reply, calls = run([*steps, LIST])
    assert calls == len(steps) and reply["status"].split(":")[0] == status


# spec: S324-4
@pytest.mark.parametrize("provider", ["ollama", "anthropic"])
def test_ordinary_run_keeps_its_post_run_budget_check(run, monkeypatch, provider):
    if provider == "ollama":
        monkeypatch.setenv("FACTORY_MODEL_PROVIDER", provider)
        monkeypatch.setenv("FACTORY_MODEL_ID", "qwen3.8:27b")
    monkeypatch.setattr(limits, "MAX_MODEL_TURNS", 1)
    reply, calls = run([LIST, "done"], repo="acme/service", remaining_usd=0)
    assert calls == 2 and reply["status"] == "completed"
