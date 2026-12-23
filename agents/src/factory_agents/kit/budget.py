"""Token budget guard (P12). Prices are placeholders: load them from the model
gateway price table, not from code, once ADR-0009's gateway is in place."""
from __future__ import annotations

from dataclasses import dataclass


class BudgetExceeded(RuntimeError):
    pass


@dataclass
class Price:
    usd_per_mtok_in: float
    usd_per_mtok_out: float
    # (prompt tokens, price): a prompt longer than that many tokens is charged at that price (spec 271).
    long_prompt: tuple[int, Price] | None = None

    def cost(self, input_tokens: int, output_tokens: int, cached_tokens: int = 0) -> float:
        """USD for this usage. The counts are a run's totals while the step applies to each request, so a
        total over the step charges all of it at the long-prompt price: never less than list. Cached tokens
        count toward the step but are not themselves charged."""
        price = self
        if self.long_prompt and input_tokens + cached_tokens > self.long_prompt[0]:
            price = self.long_prompt[1]
        return (input_tokens * price.usd_per_mtok_in + output_tokens * price.usd_per_mtok_out) / 1_000_000


def _usage_counts(usage: dict) -> tuple[int, int, int]:
    """Input, output and cached prompt tokens of a Strands usage dict. Anthropic's inputTokens excludes cached ones."""
    cached = int(usage.get("cacheReadInputTokens", 0)) + int(usage.get("cacheWriteInputTokens", 0))
    return int(usage.get("inputTokens", 0)), int(usage.get("outputTokens", 0)), cached


@dataclass
class BudgetGuard:
    max_usd: float
    price: Price
    spent_usd: float = 0.0

    def charge(self, input_tokens: int, output_tokens: int, cached_tokens: int = 0) -> float:
        cost = self.price.cost(input_tokens, output_tokens, cached_tokens)
        self.spent_usd += cost
        if self.spent_usd > self.max_usd:
            raise BudgetExceeded(f"spent ${self.spent_usd:.2f} of ${self.max_usd:.2f}")
        return cost

    def charge_usage(self, usage: dict) -> float:
        """Charge a Strands accumulated_usage dict."""
        return self.charge(*_usage_counts(usage))


def partial_cost(agent: object, guard: BudgetGuard) -> float | None:
    """What a failed Strands run spent so far, or None when its usage cannot be read.

    Reads `agent.event_loop_metrics.accumulated_usage` and never raises: a failure path must not
    hide the original error."""
    try:
        usage = agent.event_loop_metrics.accumulated_usage  # type: ignore[attr-defined]
        cost = guard.price.cost(*_usage_counts(usage))
    except Exception:
        return None
    guard.spent_usd += cost
    return cost
