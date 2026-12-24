"""Default Claude model and refusal handling (spec 315). No network or model calls."""
import pytest
from strands import Agent
from strands.models import Model

from factory_agents.dependency_upgrader import handler
from factory_agents.kit.models import ModelConfig


class RefusingModel(Model):
    def __init__(self, tokens):
        self.tokens = tokens

    def update_config(self, **kwargs):
        pass

    def get_config(self):
        return {}

    def structured_output(self, *args, **kwargs):
        raise NotImplementedError

    async def stream(self, *args, **kwargs):
        yield {"messageStart": {"role": "assistant"}}
        yield {"contentBlockDelta": {"delta": {"text": "APPROVE"}}}
        yield {"contentBlockStop": {}}
        yield {"messageStop": {"stopReason": "refusal"}}
        usage = {"inputTokens": self.tokens, "outputTokens": 0, "totalTokens": self.tokens}
        yield {"metadata": {"usage": usage, "metrics": {"latencyMs": 1}}}


@pytest.mark.parametrize("env", [{}, {"FACTORY_MODEL_ID": ""}])
def test_anthropic_default_is_sonnet_5_6(env):  # spec: S315-1
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "anthropic", **env})
    assert cfg.model_id == "claude-sonnet-5-6"
    assert (cfg.price().usd_per_mtok_in, cfg.price().usd_per_mtok_out) == (2.0, 10.0)


def test_explicit_model_wins():  # spec: S315-2
    env = {"FACTORY_MODEL_PROVIDER": "anthropic", "FACTORY_MODEL_ID": "claude-opus-5-5"}
    assert ModelConfig.from_env(env).model_id == "claude-opus-5-5"


@pytest.mark.parametrize("role", ["plan", "review"])
@pytest.mark.parametrize("limit, status", [(5.0, "refused"), (0.01, "budget-exceeded")])
def test_refused_frontier_role(monkeypatch, role, limit, status):  # spec: S315-3, S315-4
    monkeypatch.setenv("FACTORY_FRONTIER_ONLY", "1")
    monkeypatch.setenv("FACTORY_MODEL_PROVIDER", "anthropic")
    monkeypatch.setenv("FACTORY_MODEL_ID", "claude-opus-5-6")  # what Compose gives the frontier service
    monkeypatch.setenv("ANTHROPIC_API_KEY", "test")
    monkeypatch.setattr(handler, "build_model", lambda cfg: RefusingModel(100_000))
    out = handler.handle({"role": role, "work_order_id": "w", "task": "t", "remaining_usd": limit})
    assert out["status"].split(":")[0] == status
    assert out["cost_usd"] == pytest.approx(0.4)
    assert out["summary"].strip() == "APPROVE"


@pytest.mark.parametrize("limit, status", [(5.0, "refused"), (0.01, "budget-exceeded")])
def test_refused_single_provider_run(limit, status):  # spec: S315-3, S315-4
    agent = Agent(model=RefusingModel(100_000), callback_handler=None)
    out = handler._run({"task": "t"}, agent, ModelConfig("anthropic", "claude-opus-5-6"), "w", limit)
    assert out["status"].split(":")[0] == status
    assert out["cost_usd"] == pytest.approx(0.4)
