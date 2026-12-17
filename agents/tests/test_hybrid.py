"""Hybrid routing boundaries. No network or model calls."""
import json
from pathlib import Path
from types import SimpleNamespace

import pytest

from factory_agents.dependency_upgrader import handler
from factory_agents.dependency_upgrader.agent import local_worker
from factory_agents.kit.models import ModelConfig, build_model
from factory_agents.kit.workorder import WorkOrder
from factory_agents.kit.workspace import Workspace

EXAMPLE = Path(__file__).resolve().parents[2] / "examples/workorders/dependency-upgrade.json"


def test_frontier(monkeypatch):  # spec: S87-3
    monkeypatch.setenv("FACTORY_FRONTIER_ONLY", "1")
    monkeypatch.setenv("FACTORY_MODEL_PROVIDER", "anthropic")
    monkeypatch.setenv("ANTHROPIC_API_KEY", "test")
    monkeypatch.setattr(handler, "build_model", lambda cfg: object())
    calls = []

    def fake(**kwargs):
        calls.append(kwargs)
        usage = {"inputTokens": 1_000_000, "outputTokens": 0}
        return lambda task: SimpleNamespace(metrics=SimpleNamespace(accumulated_usage=usage))

    monkeypatch.setattr(handler, "Agent", fake)
    payload = dict(work_order_id="test", task="upgrade", remaining_usd=0.01)
    for role in ("plan", "review"):
        result = handler.handle(dict(payload, role=role))
        assert result["role"] == role
        assert result["status"].startswith("budget-exceeded")
        assert result["cost_usd"] > 0.01
    assert len(calls) == 2
    assert calls[0]["system_prompt"] != calls[1]["system_prompt"]
    assert all(c["tools"] == [] for c in calls)
    with pytest.raises(handler.PayloadError):
        handler.handle(dict(payload, role="implement"))
    monkeypatch.delenv("ANTHROPIC_API_KEY")
    with pytest.raises(handler.PayloadError):
        handler.handle(dict(payload, role="plan"))


def test_writer(tmp_path, monkeypatch):  # spec: S87-3
    order = json.loads(EXAMPLE.read_text())
    agent = local_worker(WorkOrder.from_dict(order), Workspace(tmp_path), build_model(ModelConfig("ollama", "test")))
    assert set(agent.tool_registry.get_all_tools_config()) == {"list_dir", "read_file", "write_file"}
    monkeypatch.setattr(handler, "WORKSPACE_BASE", str(tmp_path))
    monkeypatch.delenv("FACTORY_FRONTIER_ONLY", raising=False)
    payload = dict(role="implement", task="bump", workspace=str(tmp_path), work_order=order, remaining_usd=1)
    for provider, model in (("anthropic", "test"), ("ollama", "test:cloud")):
        monkeypatch.setenv("FACTORY_MODEL_PROVIDER", provider)
        monkeypatch.setenv("FACTORY_MODEL_ID", model)
        with pytest.raises(handler.PayloadError, match="local Ollama"):
            handler.handle(payload)
    with pytest.raises(handler.PayloadError):
        handler.handle(dict(payload, role="review"))
