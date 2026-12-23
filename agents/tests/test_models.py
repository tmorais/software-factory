"""Model provider selection (ADR-0014). No model calls: constructors only."""
import pytest

from factory_agents.kit.budget import BudgetGuard, partial_cost
from factory_agents.kit.models import (
    _MODEL_PRICES,
    _PRICES,
    DEFAULT_MODEL_ID,
    ModelConfig,
    ModelConfigError,
    build_model,
)


def test_unset_provider_is_an_error_not_a_silent_bedrock_fallback():
    with pytest.raises(ModelConfigError, match="FACTORY_MODEL_PROVIDER is not set"):
        ModelConfig.from_env({})


def test_unknown_provider_rejected():
    with pytest.raises(ModelConfigError, match="unknown"):
        ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "openai"})


@pytest.mark.parametrize("provider", ["anthropic", "ollama"])
def test_local_providers_have_defaults(provider):
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": provider.upper()})
    assert cfg.provider == provider
    assert cfg.model_id == DEFAULT_MODEL_ID[provider]


def test_bedrock_requires_explicit_model_id():
    with pytest.raises(ModelConfigError, match="FACTORY_MODEL_ID is required"):
        ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "bedrock"})


def test_overrides():
    cfg = ModelConfig.from_env({
        "FACTORY_MODEL_PROVIDER": "ollama",
        "FACTORY_MODEL_ID": "llama3.3",
        "FACTORY_MODEL_MAX_TOKENS": "2048",
        "OLLAMA_HOST": "http://ollama:11434",
    })
    assert (cfg.model_id, cfg.max_tokens, cfg.ollama_host) == ("llama3.3", 2048, "http://ollama:11434")


def test_bad_max_tokens():
    with pytest.raises(ModelConfigError, match="integer"):
        ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "ollama", "FACTORY_MODEL_MAX_TOKENS": "lots"})


@pytest.mark.parametrize(
    ("provider", "model_id", "want"),
    [
        ("ollama", "", (2.0, 10.0)),
        ("ollama", "any-other-model", (2.0, 10.0)),
        ("anthropic", "claude-opus-5-5", (4.0, 20.0)),
        ("anthropic", "claude-sonnet-5-5", (2.0, 10.0)),
        ("anthropic", "claude-haiku-5-5", (0.10, 0.50)),
        ("anthropic", "claude-unknown", (4.0, 20.0)),
        ("bedrock", "some-profile", (3.0, 15.0)),
    ],
)
def test_price_table(provider, model_id, want):  # spec: S222-1, S222-3
    p = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": provider, "FACTORY_MODEL_ID": model_id}).price()
    assert (p.usd_per_mtok_in, p.usd_per_mtok_out) == want


@pytest.mark.parametrize(
    ("model_id", "want"),
    [("claude-opus-5-6", (4.0, 20.0)), ("claude-sonnet-5-6", (2.0, 10.0))],
)
def test_5_6_models_have_list_prices(model_id, want):  # spec: S271-1
    # Membership matters: Opus 5.6 costs the same as the unknown-model fallback.
    assert model_id in _MODEL_PRICES
    p = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "anthropic", "FACTORY_MODEL_ID": model_id}).price()
    assert (p.usd_per_mtok_in, p.usd_per_mtok_out) == want


def test_unknown_anthropic_fallback_is_not_below_any_listed_price():  # spec: S271-2
    fallback = _PRICES["anthropic"]
    listed = list(_MODEL_PRICES.values())
    listed += [p.long_prompt[1] for p in listed if p.long_prompt]
    assert fallback.usd_per_mtok_in >= max(p.usd_per_mtok_in for p in listed)
    assert fallback.usd_per_mtok_out >= max(p.usd_per_mtok_out for p in listed)


def _anthropic_guard(model_id):
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "anthropic", "FACTORY_MODEL_ID": model_id})
    return BudgetGuard(max_usd=100.0, price=cfg.price())


def _partial(guard, usage):
    from types import SimpleNamespace

    return partial_cost(SimpleNamespace(event_loop_metrics=SimpleNamespace(accumulated_usage=usage)), guard)


# A finished run and a failed one (partial_cost) must price the same usage the same way.
_charges = pytest.mark.parametrize("charge", [BudgetGuard.charge_usage, _partial], ids=["completed", "failed"])


@_charges
@pytest.mark.parametrize(
    ("tokens_in", "rate_in", "rate_out"),
    [(100_000, 0.10, 0.50), (100_001, 0.50, 2.50)],
)
def test_haiku_long_prompt_step(charge, tokens_in, rate_in, rate_out):  # spec: S271-3, S271-4
    guard = _anthropic_guard("claude-haiku-5-5")
    cost = charge(guard, {"inputTokens": tokens_in, "outputTokens": 1_000_000})
    assert cost == pytest.approx(tokens_in * rate_in / 1_000_000 + rate_out)
    assert guard.spent_usd == cost


@_charges
@pytest.mark.parametrize("key", ["cacheReadInputTokens", "cacheWriteInputTokens"])
def test_haiku_step_counts_cached_prompt_tokens(charge, key):  # spec: S271-5
    usage = {"inputTokens": 60_000, "outputTokens": 1_000_000, key: 40_001}
    assert charge(_anthropic_guard("claude-haiku-5-5"), usage) == pytest.approx(60_000 * 0.50 / 1_000_000 + 2.50)
    usage[key] = 40_000
    assert charge(_anthropic_guard("claude-haiku-5-5"), usage) == pytest.approx(60_000 * 0.10 / 1_000_000 + 0.50)


@pytest.mark.parametrize(
    ("model_id", "want"),
    [("claude-opus-5-6", 24.0), ("claude-sonnet-5-6", 12.0), ("claude-opus-5-5", 24.0), ("claude-sonnet-5-5", 12.0)],
)
def test_models_without_a_step_ignore_prompt_length(model_id, want):  # spec: S271-6
    usage = {"inputTokens": 1_000_000, "outputTokens": 1_000_000}
    assert _anthropic_guard(model_id).charge_usage(usage) == pytest.approx(want)


def test_build_ollama_model():
    pytest.importorskip("ollama")
    from strands.models.ollama import OllamaModel

    m = build_model(ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "ollama", "OLLAMA_HOST": "http://ollama:11434"}))
    assert isinstance(m, OllamaModel)
    assert m.host == "http://ollama:11434"
    assert m.get_config()["model_id"] == DEFAULT_MODEL_ID["ollama"]


def test_build_anthropic_model(monkeypatch):
    pytest.importorskip("anthropic")
    from strands.models.anthropic import AnthropicModel

    monkeypatch.setenv("ANTHROPIC_API_KEY", "test-not-used")
    m = build_model(ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "anthropic"}))
    assert isinstance(m, AnthropicModel)
    assert m.get_config()["model_id"] == DEFAULT_MODEL_ID["anthropic"]


# --- Agent-level guards: the Bedrock fallback lives in strands.Agent, so test the agent we build. ---

def _wo_ws(tmp_path):
    import json
    from pathlib import Path

    from factory_agents.kit.workorder import WorkOrder
    from factory_agents.kit.workspace import Workspace

    example = Path(__file__).resolve().parents[2] / "examples/workorders/dependency-upgrade.json"
    wo = WorkOrder.from_dict(json.loads(example.read_text()))
    return wo, Workspace(tmp_path, wo.forbidden_paths, wo.verification_command)


def test_build_agent_without_provider_fails_closed(tmp_path, monkeypatch):
    from factory_agents.dependency_upgrader.agent import build_agent

    monkeypatch.delenv("FACTORY_MODEL_PROVIDER", raising=False)
    with pytest.raises(ModelConfigError):
        build_agent(*_wo_ws(tmp_path))


def test_build_agent_with_ollama_never_touches_bedrock(tmp_path, monkeypatch):
    # No importorskip: CI installs the `local` extra, so a packaging regression must fail here, not skip.
    import strands.models.bedrock as bedrock

    from factory_agents.dependency_upgrader.agent import build_agent

    def boom(*a, **k):
        raise AssertionError("BedrockModel constructed in a non-AWS profile")

    monkeypatch.setattr(bedrock.BedrockModel, "__init__", boom)
    monkeypatch.setenv("FACTORY_MODEL_PROVIDER", "ollama")
    agent = build_agent(*_wo_ws(tmp_path))
    assert type(agent.model).__name__ == "OllamaModel"


@pytest.mark.parametrize(
    ("model_id", "out"),
    [("claude-opus-5-5", 20.0), ("claude-sonnet-5-5", 10.0), ("claude-haiku-5-5", 0.50), ("claude-unknown", 20.0)],
)
def test_anthropic_models_priced_per_model(model_id, out):
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "anthropic", "FACTORY_MODEL_ID": model_id})
    assert (cfg.model_id, cfg.price().usd_per_mtok_out) == (model_id, out)


def test_ollama_default_is_qwen():
    assert DEFAULT_MODEL_ID["ollama"] == "qwen3.8:27b"
