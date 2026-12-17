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


@dataclass
class BudgetGuard:
    max_usd: float
    price: Price
    spent_usd: float = 0.0

    def charge(self, input_tokens: int, output_tokens: int) -> float:
        cost = (input_tokens * self.price.usd_per_mtok_in + output_tokens * self.price.usd_per_mtok_out) / 1_000_000
        self.spent_usd += cost
        if self.spent_usd > self.max_usd:
            raise BudgetExceeded(f"spent ${self.spent_usd:.2f} of ${self.max_usd:.2f}")
        return cost

    def charge_usage(self, usage: dict) -> float:
        """Charge a Strands accumulated_usage dict (inputTokens / outputTokens)."""
        return self.charge(int(usage.get("inputTokens", 0)), int(usage.get("outputTokens", 0)))


def partial_cost(agent: object, guard: BudgetGuard) -> float | None:
    """What a failed Strands run spent so far, or None when its usage cannot be read.

    Reads `agent.event_loop_metrics.accumulated_usage` and never raises: a failure path must not
    hide the original error."""
    try:
        usage = agent.event_loop_metrics.accumulated_usage  # type: ignore[attr-defined]
        cost = (int(usage.get("inputTokens", 0)) * guard.price.usd_per_mtok_in
                + int(usage.get("outputTokens", 0)) * guard.price.usd_per_mtok_out) / 1_000_000
    except Exception:
        return None
    guard.spent_usd += cost
    return cost
