"""AgentCore Runtime entrypoint (aws profile; needs the `aws` extra). A plain
HTTP entrypoint with the same payload contract is planned for the local
profile (ADR-0014). The Temporal RunAgent activity invokes this
runtime with {"work_order": {...}, "task": "...", "workspace": "/workspace"}.

Not wired yet: git clone/push through the agent's GitHub App and the model
gateway route. Those land with the W0 identity and gateway spikes."""
from __future__ import annotations

from pathlib import Path

from bedrock_agentcore.runtime import BedrockAgentCoreApp

from factory_agents.dependency_upgrader.agent import build_agent
from factory_agents.kit.budget import BudgetExceeded, BudgetGuard
from factory_agents.kit.models import ModelConfig, build_model
from factory_agents.kit.workorder import WorkOrder
from factory_agents.kit.workspace import Workspace

app = BedrockAgentCoreApp()


@app.entrypoint
def invoke(payload: dict) -> dict:
    wo = WorkOrder.from_dict(payload["work_order"])
    ws = Workspace(Path(payload.get("workspace", "/workspace")), wo.forbidden_paths, wo.verification_command)
    cfg = ModelConfig.from_env()
    guard = BudgetGuard(max_usd=wo.max_usd, price=cfg.price())
    agent = build_agent(wo, ws, model=build_model(cfg))
    result = agent(payload["task"])
    try:
        cost = guard.charge_usage(result.metrics.accumulated_usage)
        status = "completed"
    except BudgetExceeded as e:
        cost, status = guard.spent_usd, f"budget-exceeded: {e}"
    return {"work_order_id": wo.id, "status": status, "cost_usd": round(cost, 4), "summary": str(result)}


if __name__ == "__main__":
    app.run()
