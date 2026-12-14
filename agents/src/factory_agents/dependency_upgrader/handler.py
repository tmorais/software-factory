"""Runtime-neutral invocation handler for the dependency-upgrade agent.

Both entrypoints call `handle`:
  - `local.py`  — stdlib HTTP server for the local profile (ADR-0014)
  - `app.py`    — AgentCore Runtime app for the aws profile (needs the `aws` extra)

No AWS imports here. Payload: {"work_order": {...}, "task": "...", "workspace": "/workspace"}.
"""
from __future__ import annotations

import os
from pathlib import Path

from factory_agents.dependency_upgrader.agent import build_agent
from factory_agents.kit.budget import BudgetExceeded, BudgetGuard, partial_cost
from factory_agents.kit.http_runtime import BadRequest, ChargedFailure
from factory_agents.kit.models import ModelConfig, build_model
from factory_agents.kit.workorder import WorkOrder
from factory_agents.kit.workspace import Workspace

DEFAULT_WORKSPACE = "/workspace"
# Callers may only point the agent at the shared workspace volume (P08). Override for tests.
WORKSPACE_BASE = os.environ.get("FACTORY_WORKSPACE_BASE", DEFAULT_WORKSPACE)


class PayloadError(BadRequest):
    """The request is malformed; the caller gets a 400."""


def handle(payload: dict) -> dict:
    if not isinstance(payload, dict):
        raise PayloadError("payload must be a JSON object")
    missing = [k for k in ("work_order", "task") if k not in payload]
    if missing:
        raise PayloadError(f"missing keys: {', '.join(missing)}")
    if not isinstance(payload["task"], str) or not payload["task"].strip():
        raise PayloadError("task must be a non-empty string")
    try:
        wo = WorkOrder.from_dict(payload["work_order"])
    except (KeyError, TypeError, ValueError) as e:
        raise PayloadError(f"invalid work_order: {e}") from e

    root = Path(payload.get("workspace", DEFAULT_WORKSPACE)).resolve()
    base = Path(WORKSPACE_BASE).resolve()
    if root != base and base not in root.parents:
        raise PayloadError(f"workspace must be under {WORKSPACE_BASE}")
    ws = Workspace(root, wo.forbidden_paths, wo.verification_command)
    cfg = ModelConfig.from_env()
    guard = BudgetGuard(max_usd=wo.max_usd, price=cfg.price())
    agent = build_agent(wo, ws, model=build_model(cfg))
    try:
        result = agent(payload["task"])
    except Exception as e:
        # The run failed after spending tokens: report what it spent (P12). Unreadable usage means
        # the spend is unknown, so no cost is reported and the factory charges an estimate.
        cost = partial_cost(agent, guard)
        if cost is None:
            raise
        raise ChargedFailure(f"{type(e).__name__}: {e}", cost) from e
    try:
        cost = guard.charge_usage(result.metrics.accumulated_usage)
        status = "completed"
    except BudgetExceeded as e:
        cost, status = guard.spent_usd, f"budget-exceeded: {e}"
    return {
        "work_order_id": wo.id,
        "status": status,
        "cost_usd": round(cost, 4),
        "model": f"{cfg.provider}/{cfg.model_id}",
        "summary": str(result),
    }
