"""Model provider selection for factory agents (ADR-0009, ADR-0014).

Configured from the environment, never from the Work Order:

    FACTORY_MODEL_PROVIDER   anthropic | ollama | bedrock   (required, no default)
    FACTORY_MODEL_ID         model id for that provider     (default per provider below)
    FACTORY_MODEL_MAX_TOKENS max output tokens              (default 8192)
    FACTORY_MODEL_CONTEXT_TOKENS
                             ollama context size, prompt plus output; must exceed max output (default 16384)
    OLLAMA_HOST              Ollama server                  (default http://localhost:11434)
    ANTHROPIC_BASE_URL       Anthropic endpoint or gateway  (default https://api.anthropic.com)
    ANTHROPIC_API_KEY        read by the anthropic SDK      (local profile only, see ADR-0009 amendment)

Unset or unknown provider raises ModelConfigError. Strands falls back to Bedrock when it is
handed model=None, so we never pass None: AWS must be an explicit choice.

Provider SDKs are imported lazily so each profile installs only its extra
(`factory-agents[anthropic]`, `[ollama]`, `[aws]`).
"""
from __future__ import annotations

import os
from dataclasses import dataclass
from urllib.parse import urlsplit, urlunsplit
from typing import Mapping

from factory_agents.kit.budget import Price
from factory_agents.kit.http_runtime import CALLER_TOKEN

PROVIDERS = ("anthropic", "ollama", "bedrock")

# bedrock has no default: inference-profile ids vary by account and region, so FACTORY_MODEL_ID is required.
DEFAULT_MODEL_ID = {
    "anthropic": "claude-sonnet-5-6",
    # ~17 GB. Landed the live sandbox run (2026-12-11); gemma4 dropped a trailing newline and its Auto-Fix
    # changed nothing; llama3.1:8b misread tool output. Override with FACTORY_MODEL_ID.
    "ollama": "qwen3.8:27b",
}

# Placeholder price table (P12): replace with the gateway price table once it exists.
# The ollama price is NOMINAL, not money billed (P12, ADR-0025, spec 222): the Sonnet rate, so that local runs
# count against max_usd.
_PRICES = {
    # Unknown Anthropic ids are priced at the most expensive listed model: budget errs toward stopping early.
    "anthropic": Price(usd_per_mtok_in=4.0, usd_per_mtok_out=20.0),
    "bedrock": Price(usd_per_mtok_in=3.0, usd_per_mtok_out=15.0),
    "ollama": Price(usd_per_mtok_in=2.0, usd_per_mtok_out=10.0),
}


# Per-model list prices (USD per 1M tokens, first-party API). FACTORY_MODEL_ID picks one; the default is Sonnet 5.6.
_MODEL_PRICES = {
    "claude-opus-5-6": Price(usd_per_mtok_in=4.0, usd_per_mtok_out=20.0),
    "claude-opus-5-5": Price(usd_per_mtok_in=4.0, usd_per_mtok_out=20.0),
    "claude-sonnet-5-6": Price(usd_per_mtok_in=2.0, usd_per_mtok_out=10.0),
    "claude-sonnet-5-5": Price(usd_per_mtok_in=2.0, usd_per_mtok_out=10.0),
    "claude-haiku-5-5": Price(usd_per_mtok_in=0.10, usd_per_mtok_out=0.50,
                              long_prompt=(100_000, Price(usd_per_mtok_in=0.50, usd_per_mtok_out=2.50))),
}


class ModelConfigError(ValueError):
    pass


# The local model gateway serves only holders of the stack's agent token (ADR-0031).
GATEWAY_ORIGIN = "http://model-gateway:8088"


def _origin(url: str) -> str:
    """scheme://host[:port] of url; userinfo is never echoed. A URL with a path, query or fragment, or
    one that cannot be parsed, is unsupported and reported as empty so the factory fails closed."""
    try:
        parts = urlsplit(url)
        port = parts.port
    except ValueError:
        return ""
    if parts.path not in ("", "/") or parts.query or parts.fragment:
        return ""
    host = parts.hostname or ""
    netloc = f"[{host}]" if ":" in host else host
    if port:
        netloc += f":{port}"
    return urlunsplit((parts.scheme, netloc, "", "", ""))


@dataclass(frozen=True)
class ModelConfig:
    provider: str
    model_id: str
    max_tokens: int = 8192
    ollama_host: str = "http://localhost:11434"
    context_tokens: int = 16384  # ollama only (spec 243)
    anthropic_base_url: str = "https://api.anthropic.com"  # passed to the client, so evidence matches it

    def evidence(self) -> dict[str, str]:
        """What /ping tells the factory about the model this process will really call (spec 159).
        Publishes the endpoint's origin only, never a key or whether one exists."""
        if self.provider == "anthropic":
            key, url = "base_url", self.anthropic_base_url
        else:
            key, url = "ollama_host", self.ollama_host
        return {"provider": self.provider, "model_id": self.model_id, key: _origin(url)}

    @classmethod
    def from_env(cls, env: Mapping[str, str] | None = None) -> "ModelConfig":
        env = os.environ if env is None else env
        provider = env.get("FACTORY_MODEL_PROVIDER", "").strip().lower()
        if not provider:
            raise ModelConfigError(
                f"FACTORY_MODEL_PROVIDER is not set; choose one of {', '.join(PROVIDERS)}"
            )
        if provider not in PROVIDERS:
            raise ModelConfigError(f"unknown FACTORY_MODEL_PROVIDER {provider!r}; choose one of {', '.join(PROVIDERS)}")
        try:
            max_tokens = int(env.get("FACTORY_MODEL_MAX_TOKENS", "8192"))
        except ValueError as e:
            raise ModelConfigError(f"FACTORY_MODEL_MAX_TOKENS must be an integer: {e}") from e
        model_id = env.get("FACTORY_MODEL_ID") or DEFAULT_MODEL_ID.get(provider, "")
        if not model_id:
            raise ModelConfigError(f"FACTORY_MODEL_ID is required for provider {provider!r}")
        context_tokens = 16384
        if provider == "ollama":  # hosted providers manage their own context and ignore the setting
            try:
                context_tokens = int(env.get("FACTORY_MODEL_CONTEXT_TOKENS", "16384"))
            except ValueError as e:
                raise ModelConfigError(f"FACTORY_MODEL_CONTEXT_TOKENS must be an integer: {e}") from e
            if context_tokens <= max_tokens:
                raise ModelConfigError(
                    f"FACTORY_MODEL_CONTEXT_TOKENS ({context_tokens}) must be larger than "
                    f"FACTORY_MODEL_MAX_TOKENS ({max_tokens})"
                )
        return cls(
            provider=provider,
            model_id=model_id,
            max_tokens=max_tokens,
            ollama_host=env.get("OLLAMA_HOST") or "http://localhost:11434",
            context_tokens=context_tokens,
            anthropic_base_url=env.get("ANTHROPIC_BASE_URL") or "https://api.anthropic.com",
        )

    def price(self) -> Price:
        if self.provider == "anthropic" and self.model_id in _MODEL_PRICES:
            return _MODEL_PRICES[self.model_id]
        return _PRICES[self.provider]


def build_model(cfg: ModelConfig, *, self_hosted: bool = False):
    """Return a Strands model for cfg. Imports the provider SDK only when selected."""
    if cfg.provider == "anthropic":
        from strands.models.anthropic import AnthropicModel

        client_args = {"base_url": cfg.anthropic_base_url}
        if self_hosted:
            # A transport retry would start another request without reconciling the first.
            client_args["max_retries"] = 0
        token = CALLER_TOKEN.get()
        # Never to any other endpoint: a client that talks to the provider keeps its own key.
        if token and _origin(cfg.anthropic_base_url) == GATEWAY_ORIGIN:
            client_args["api_key"] = token
        return AnthropicModel(client_args=client_args,
                              model_id=cfg.model_id, max_tokens=cfg.max_tokens)
    if cfg.provider == "ollama":
        from strands.models.ollama import OllamaModel

        # Without num_ctx the server picks its own context size (often 4096) and cuts the answer off.
        return OllamaModel(cfg.ollama_host, model_id=cfg.model_id, max_tokens=cfg.max_tokens,
                           options={"num_ctx": cfg.context_tokens})
    if cfg.provider == "bedrock":
        from strands.models.bedrock import BedrockModel

        return BedrockModel(model_id=cfg.model_id, max_tokens=cfg.max_tokens)
    raise ModelConfigError(f"unknown provider {cfg.provider!r}")
