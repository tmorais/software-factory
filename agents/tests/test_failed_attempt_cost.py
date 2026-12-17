"""Spec 66 (P12, invariant 4): a failed agent run reports what it spent. Fake agents only: no model calls."""
import json
import threading
import urllib.error
import urllib.request
from pathlib import Path
from types import SimpleNamespace

import pytest

from factory_agents.dependency_upgrader import handler
from factory_agents.kit.budget import BudgetGuard, Price, partial_cost
from factory_agents.kit.http_runtime import ChargedFailure, make_server

EXAMPLE = Path(__file__).resolve().parents[2] / "examples/workorders/dependency-upgrade.json"


class FailingAgent:
    def __init__(self, usage):
        self.event_loop_metrics = SimpleNamespace(accumulated_usage=usage)

    def __call__(self, task):
        raise RuntimeError("model call died")


@pytest.fixture
def wired(tmp_path, monkeypatch):
    monkeypatch.setenv("FACTORY_MODEL_PROVIDER", "ollama")
    monkeypatch.setattr(handler, "WORKSPACE_BASE", str(tmp_path))
    monkeypatch.setattr(handler, "build_model", lambda cfg: object())

    def _use(agent):
        monkeypatch.setattr(handler, "build_agent", lambda wo, ws, model: agent)
        return {"work_order": json.loads(EXAMPLE.read_text()), "task": "bump", "workspace": str(tmp_path)}

    return _use


def test_failed_run_carries_its_spend(wired, monkeypatch):  # spec: S66-8
    monkeypatch.setattr(handler.ModelConfig, "price", lambda self: Price(2.0, 10.0))
    payload = wired(FailingAgent({"inputTokens": 1_000_000, "outputTokens": 100_000}))
    with pytest.raises(ChargedFailure) as ei:
        handler.handle(payload)
    assert ei.value.cost_usd == pytest.approx(3.0)  # $2 in + 0.1 * $10 out
    assert isinstance(ei.value.__cause__, RuntimeError)


def test_failed_run_with_unreadable_usage_reports_no_cost(wired):  # spec: S66-7
    payload = wired(lambda task: (_ for _ in ()).throw(RuntimeError("model call died")))
    with pytest.raises(RuntimeError, match="model call died") as ei:
        handler.handle(payload)
    assert not isinstance(ei.value, ChargedFailure)


def test_partial_cost_never_raises():  # spec: S66-7
    guard = BudgetGuard(max_usd=5, price=Price(1.0, 1.0))
    assert partial_cost(object(), guard) is None
    assert guard.spent_usd == 0


def test_http_500_includes_cost_usd():  # spec: S66-8
    def boom(_):
        raise ChargedFailure("died", 1.23456)

    srv = make_server(boom, host="127.0.0.1", port=0)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    try:
        req = urllib.request.Request(f"http://127.0.0.1:{srv.server_address[1]}/invocations", data=b"{}", method="POST")
        with pytest.raises(urllib.error.HTTPError) as ei:
            urllib.request.urlopen(req, timeout=5)
        assert ei.value.code == 500
        assert json.loads(ei.value.read())["cost_usd"] == 1.2346
    finally:
        srv.shutdown()
        srv.server_close()
