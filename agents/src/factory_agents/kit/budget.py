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
