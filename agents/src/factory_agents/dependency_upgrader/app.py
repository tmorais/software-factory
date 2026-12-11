"""AgentCore Runtime entrypoint (aws profile; needs the `aws` extra).

The local profile uses `local.py`, which serves the same contract with the stdlib (ADR-0014).
Both delegate to `handler.handle`. The Temporal RunAgent activity invokes the runtime with
{"work_order": {...}, "task": "...", "workspace": "/workspace"}.

Not wired yet: git clone/push through the agent's GitHub App and the model gateway route.
Those land with the W0 identity and gateway spikes."""
from __future__ import annotations

from bedrock_agentcore.runtime import BedrockAgentCoreApp

from factory_agents.dependency_upgrader.handler import handle

app = BedrockAgentCoreApp()


@app.entrypoint
def invoke(payload: dict) -> dict:
    return handle(payload)


if __name__ == "__main__":
    app.run()
