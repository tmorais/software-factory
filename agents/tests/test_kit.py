import json
from pathlib import Path

import pytest

from factory_agents.dependency_upgrader.agent import build_tools, system_prompt
from factory_agents.kit.budget import BudgetExceeded, BudgetGuard, Price
from factory_agents.kit.workorder import UnsupportedWorkOrder, WorkOrder
from factory_agents.kit.workspace import PolicyViolation, Workspace

EXAMPLE = Path(__file__).resolve().parents[2] / "examples/workorders/dependency-upgrade.json"


def load():
    return WorkOrder.from_dict(json.loads(EXAMPLE.read_text()))


def test_reads_shared_example_contract():
    wo = load()
    assert wo.id == "wo-2026-000123"
    assert wo.forbidden_paths == ("infra/prod/**",)
    assert not wo.shadow


def test_rejects_unknown_schema():
    d = json.loads(EXAMPLE.read_text())
    d["schema_version"] = "v1"
    with pytest.raises(UnsupportedWorkOrder):
        WorkOrder.from_dict(d)


def test_workspace_blocks_forbidden_and_escape(tmp_path):
    ws = Workspace(tmp_path, ("infra/prod/**",))
    ws.write("go.mod", "module x")
    assert ws.read("go.mod") == "module x"
    with pytest.raises(PolicyViolation):
        ws.write("infra/prod/main.tf", "x")
    with pytest.raises(PolicyViolation):
        ws.read("../etc/passwd")


def test_verify_runs_fixed_command(tmp_path):
    ok, _ = Workspace(tmp_path, verification_command="true").verify()
    bad, _ = Workspace(tmp_path, verification_command="false").verify()
    assert ok and not bad


def test_write_tool_refuses_instead_of_raising(tmp_path):
    tools = {t.tool_name: t for t in build_tools(Workspace(tmp_path, ("secrets/*",)))}
    assert tools["write_file"](path="secrets/key", content="x").startswith("REFUSED")


def test_budget_guard():
    g = BudgetGuard(max_usd=1.0, price=Price(3.0, 15.0))
    g.charge_usage({"inputTokens": 100_000, "outputTokens": 20_000})  # 0.30 + 0.30
    with pytest.raises(BudgetExceeded):
        g.charge(200_000, 0)


def test_prompt_carries_policy():
    p = system_prompt(load())
    assert "infra/prod/**" in p and "wo-2026-000123" in p
