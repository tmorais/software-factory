"""Limits enforced inside one implementer run, checked before each model call (ADR-0031, specs 159 and 298).

The factory compares budgets and timeouts only around a run; these stop the loop from within it."""
from __future__ import annotations

import math
import time
from functools import wraps

from strands.hooks import BeforeModelCallEvent
from strands.models import Model

from factory_agents.kit.budget import BudgetGuard, Price
from factory_agents.kit.workspace import Workspace

MAX_MODEL_TURNS = 50  # derived in spec 159; the budget is the main stop
MAX_FAILED_VERIFIES = 3  # what the system prompt asks for
# factoryd gives up on an invocation after 40 minutes. A model call already in flight needs the rest.
DEADLINE_S = 25 * 60


class RunLimits:
    """One per invocation. Add it as a hook; `reason` says why it stopped the run, if it did.
    At most the call already in flight can pass the cap."""

    def __init__(self, ws: Workspace, price: Price, max_usd: float):
        self.ws, self.max_usd = ws, max_usd
        self.turns, self.reason, self.over_budget = 0, "", False
        self.incomplete = False
        self.meter = BudgetGuard(max_usd=math.inf, price=price)
        ws.deadline = time.monotonic() + DEADLINE_S  # also bounds `verify`

    def track_usage(self, model: Model) -> None:
        """Observe this invocation's raw stream before Strands fills missing usage with zeros."""
        stream = model.stream

        @wraps(stream)
        async def tracked(*args, **kwargs):
            if self.incomplete:
                raise RuntimeError("model usage requires reconciliation")
            self.incomplete = True
            stopped = False
            async for chunk in stream(*args, **kwargs):
                if "messageStop" in chunk:
                    stopped = True
                if "metadata" in chunk:
                    if not stopped or not self.incomplete:
                        self.incomplete = True
                        raise RuntimeError("unexpected model usage")
                    usage = chunk["metadata"].get("usage", {})
                    if any(type(usage.get(k)) is not int or usage[k] < 0 for k in ("inputTokens", "outputTokens")):
                        raise RuntimeError("incomplete model usage")
                    self.meter.charge_usage(usage)
                    self.incomplete = False
                yield chunk
            if self.incomplete:
                raise RuntimeError("missing model usage")

        model.stream = tracked

    def stop_before_model_call(self, event: BeforeModelCallEvent) -> None:
        spent = self.meter.spent_usd
        if spent >= self.max_usd:
            self.over_budget, self.reason = True, f"spent ${spent:.2f} of ${self.max_usd:.2f}"
        elif self.turns >= MAX_MODEL_TURNS:
            self.reason = f"reached {MAX_MODEL_TURNS} model turns"
        elif self.ws.failed_verifies >= MAX_FAILED_VERIFIES:
            self.reason = f"verify failed {MAX_FAILED_VERIFIES} times"
        elif time.monotonic() >= self.ws.deadline:
            self.reason = f"reached the run deadline of {DEADLINE_S} seconds"
        else:
            self.turns += 1
            return
        event.cancel = "run stopped: " + self.reason
