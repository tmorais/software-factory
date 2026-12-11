"""AgentCore Runtime entrypoint. The Temporal RunAgent activity invokes this
runtime with {"work_order": {...}, "task": "...", "workspace": "/workspace"}.

Not wired yet: git clone/push through the agent's GitHub App and the model
gateway route. Those land with the W0 identity and gateway spikes."""
from __future__ import annotations

from pathlib import Path

from bedrock_agentcore.runtime import BedrockAgentCoreApp

from factory_agents.dependency_upgrader.agent import build_agent
from factory_agents.kit.budget import BudgetExceeded, BudgetGuard, Price
from factory_agents.kit.workorder import WorkOrder
from factory_agents.kit.workspace import Workspace

app = BedrockAgentCoreApp()

# Placeholder price; replace with the gateway price table (P12).
PRICE = Price(usd_per_mtok_in=3.0, usd_per_mtok_out=15.0)


@app.entrypoint
def invoke(payload: dict) -> dict:
    wo = WorkOrder.from_dict(payload["work_order"])
    ws = Workspace(Path(payload.get("workspace", "/workspace")), wo.forbidden_paths, wo.verification_command)
    guard = BudgetGuard(max_usd=wo.max_usd, price=PRICE)
    agent = build_agent(wo, ws)
    result = agent(payload["task"])
    try:
        cost = guard.charge_usage(result.metrics.accumulated_usage)
        status = "completed"
    except BudgetExceeded as e:
        cost, status = guard.spent_usd, f"budget-exceeded: {e}"
    return {"work_order_id": wo.id, "status": status, "cost_usd": round(cost, 4), "summary": str(result)}


if __name__ == "__main__":
    app.run()
