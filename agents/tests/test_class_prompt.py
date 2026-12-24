"""Implementer prompt per work class (spec 231). Model-free."""
import json
from pathlib import Path

import pytest

from factory_agents.dependency_upgrader import handler
from factory_agents.dependency_upgrader.agent import GOALS, system_prompt
from factory_agents.kit.workorder import UnsupportedWorkOrder, WorkOrder

ROOT = Path(__file__).resolve().parents[2]
SCHEMA = json.loads((ROOT / "contracts/workorder/v0/workorder.schema.json").read_text())
CLASSES = SCHEMA["properties"]["work_class"]["enum"]
TASK = "do what the task says with the smallest correct diff"
EXPECTED_GOALS = {
    "dependency-upgrade": "upgrade the dependency named in the task to the target version with the smallest correct diff.",
    "bugfix": TASK + ". Add or keep a test that reproduces the bug.",
    "feature": TASK + ". Add tests for the new behaviour.",
    "refactor": TASK + ". Do not change behaviour.",
    "cve-patch": TASK + ".",
    "migration": TASK + ".",
    "flaky-test": TASK + ".",
}
ONLINE = "Run `verify` after your change. Stop when it passes, or after 3 failed attempts, and explain why."
EDITING = ("- Use `search` first, read only the lines you need, and change existing files with `edit_file`; "
           "`write_file` is for new files.")
LOCAL = "You have two model turns. Read required files first, then write. Factoryd verifies separately."


def order(work_class):
    return {"schema_version": "v0", "id": "wo-1", "work_class": work_class, "autonomy_level": "A2",
            "target": {"repo": "acme/app", "base_branch": "main"},
            "plan": {"verification_command": "true"},
            "policy": {"forbidden_paths": ["infra/prod/**", "secrets/*"], "budget": {"max_usd": 1}}}


@pytest.mark.parametrize("local_only", [False, True])
def test_dependency_upgrade_prompt_is_unchanged(local_only):  # spec: S231-1
    assert system_prompt(WorkOrder.from_dict(order("dependency-upgrade")), local_only=local_only) == (
        "You are the factory dependency-upgrade agent.\n"
        "Work Order wo-1 for acme/app (base main). Autonomy A2.\n"
        "Goal: upgrade the dependency named in the task to the target version with the smallest correct diff.\n"
        "Rules:\n"
        "- Never edit tests to make them pass by weakening assertions. The landing policy rejects that.\n"
        "- Never touch these paths: infra/prod/**, secrets/*.\n"
        + ("" if local_only else EDITING + "\n") +
        f"- {LOCAL if local_only else ONLINE}\n"
        "- Finish with a short summary: what changed, why it is safe, what you could not verify.")


def test_every_contract_class_has_a_goal():  # spec: S231-2
    assert set(GOALS) == set(CLASSES) == set(EXPECTED_GOALS)


@pytest.mark.parametrize("local_only", [False, True])
@pytest.mark.parametrize("work_class", CLASSES)
def test_role_and_goal_follow_the_class(work_class, local_only):  # spec: S231-2
    lines = system_prompt(WorkOrder.from_dict(order(work_class)), local_only=local_only).splitlines()
    assert lines[0] == f"You are the factory {work_class} agent."
    assert lines[2] == f"Goal: {EXPECTED_GOALS[work_class]}"
    if work_class != "dependency-upgrade":
        text = "\n".join(lines).lower()
        assert "dependenc" not in text and "upgrad" not in text


@pytest.mark.parametrize("local_only", [False, True])
@pytest.mark.parametrize("work_class", CLASSES)
def test_rules_hold_for_every_class(work_class, local_only):  # spec: S231-3
    lines = system_prompt(WorkOrder.from_dict(order(work_class)), local_only=local_only).splitlines()
    assert lines[3:] == [
        "Rules:",
        "- Never edit tests to make them pass by weakening assertions. The landing policy rejects that.",
        "- Never touch these paths: infra/prod/**, secrets/*.",
        *([] if local_only else [EDITING]),
        f"- {LOCAL if local_only else ONLINE}",
        "- Finish with a short summary: what changed, why it is safe, what you could not verify.",
    ]


@pytest.mark.parametrize("role", [None, "implement"])
def test_unknown_class_is_refused(tmp_path, monkeypatch, role):  # spec: S231-4
    with pytest.raises(UnsupportedWorkOrder, match="'chore'"):
        system_prompt(WorkOrder.from_dict(order("chore")))

    def no_model(cfg):
        raise AssertionError("model built for an unknown class")

    monkeypatch.setattr(handler, "build_model", no_model)
    monkeypatch.setattr(handler, "WORKSPACE_BASE", str(tmp_path))
    monkeypatch.delenv("FACTORY_FRONTIER_ONLY", raising=False)
    monkeypatch.setenv("FACTORY_MODEL_PROVIDER", "ollama")
    monkeypatch.setenv("FACTORY_MODEL_ID", "test")
    payload = {"work_order": order("chore"), "task": "tidy", "workspace": str(tmp_path)}
    if role:
        payload |= {"role": role, "remaining_usd": 1}
    with pytest.raises(handler.PayloadError, match="'chore'"):
        handler.handle(payload)
