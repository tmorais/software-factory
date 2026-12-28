"""Limits inside one implementer run (specs 159 and 298, ADR-0031). Scripted model: no model calls."""
import json
import subprocess
import sys
import threading
import urllib.error
import urllib.request

import pytest

from factory_agents.dependency_upgrader import handler
from factory_agents.kit import limits
from factory_agents.kit.http_runtime import make_server
from factory_agents.kit.models import ModelConfig, build_model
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

    def _run(steps, *, via_http=False, repo="TMorais/software-factory", command=PASS, max_usd=10.0, input_tokens=1000, **payload):
        model = FakeModel(steps, input_tokens)
        monkeypatch.setattr(handler, "build_model", lambda cfg, **kwargs: model)
        order = {"schema_version": SUPPORTED_SCHEMA, "id": "wo-limits", "work_class": "bugfix", "autonomy_level": "A2",
                 "target": {"repo": repo, "base_branch": "main"},
                 "plan": {"units": ["fix"], "verification_command": command},
                 "policy": {"budget": {"max_usd": max_usd}, "forbidden_paths": []}}
        request = {"work_order": order, "task": "fix", "workspace": str(tmp_path), **payload}
        if via_http:
            server = make_server(handler.handle, host="127.0.0.1", port=0, token_digest=None)
            thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.01})
            thread.start()
            try:
                url = f"http://127.0.0.1:{server.server_port}/invocations"
                with pytest.raises(urllib.error.HTTPError) as error:
                    urllib.request.urlopen(url, data=json.dumps(request).encode(), timeout=5)
                assert error.value.code == 500
                reply = json.loads(error.value.read())
            finally:
                server.shutdown()
                thread.join()
                server.server_close()
        else:
            reply = handler.handle(request)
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


# spec: S324-6
@pytest.mark.parametrize("prior", [0, 3])
@pytest.mark.parametrize("failure", ["disconnect", "no_metadata", "partial_metadata", "no_stop", "invalid_count"])
def test_interrupted_self_stream_reports_only_metered_turns(run, monkeypatch, prior, failure):
    stream = FakeModel.stream

    async def interrupt(self, *args, **kwargs):
        async for event in stream(self, *args, **kwargs):
            if len(self.seen) == prior + 1 and failure == "no_stop" and "messageStop" in event:
                continue
            if len(self.seen) == prior + 1 and "metadata" in event:
                if failure == "no_stop":
                    yield event
                if failure == "invalid_count":
                    yield {"metadata": {"usage": {"inputTokens": True, "outputTokens": 20}}}
                if failure == "disconnect":
                    raise ConnectionError("stream closed")
                if failure == "partial_metadata":
                    yield {"metadata": {"usage": {"inputTokens": 1000}}}
                return
            yield event

    monkeypatch.setattr(FakeModel, "stream", interrupt)
    reply, calls = run([LIST] * (prior + 1) + ["done"], via_http=True)
    assert calls == prior + 1
    assert "cost_usd" not in reply
    assert reply["cost_lower_bound_usd"] == pytest.approx(prior * ModelConfig.from_env().price().cost(1000, 100))


# spec: S324-6
@pytest.mark.parametrize("after_call", [False, True])
def test_failures_outside_stream_keep_known_cost(run, monkeypatch, after_call):
    build = handler.build_agent

    def fail(*args, **kwargs):
        agent = build(*args, **kwargs)

        def invoke(task):
            if after_call:
                agent(task)
            raise RuntimeError("outside model stream")

        invoke.add_hook = agent.add_hook
        invoke.event_loop_metrics = agent.event_loop_metrics
        return invoke

    monkeypatch.setattr(handler, "build_agent", fail)
    reply, calls = run(["done"], via_http=True)
    assert calls == int(after_call)
    assert reply["cost_usd"] == round(calls * ModelConfig.from_env().price().cost(1000, 100), 4)
    assert "cost_lower_bound_usd" not in reply


# spec: S324-6
def test_self_client_does_not_reissue_a_request_on_transport_error(monkeypatch):
    monkeypatch.setenv("ANTHROPIC_API_KEY", "synthetic")
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "anthropic"})
    assert build_model(cfg, self_hosted=True).client.max_retries == 0
    assert build_model(cfg).client.max_retries > 0
