"""One agent attempt or one check, inside a throwaway container (spec 258).

`python -m factory_agents.evals.attempt agent|check` reads a tar on stdin: `request.json` plus `tree/...`.
`agent` answers with a tar of `result.json` and the resulting `tree/...` on stdout. The model key arrives in
`request.json` and is not part of the container's configuration.
Both modes end themselves at `timeout_s`, whether or not the runner is still there.
`check` answers with exit code 0 (passed) or 3 (failed) and the output tail on stdout.
"""
from __future__ import annotations

import ctypes
import json
import math
import os
import subprocess
import sys
import threading
from pathlib import Path

from strands.hooks import BeforeModelCallEvent

from factory_agents.dependency_upgrader import handler
from factory_agents.evals.trees import pack, read_tree, unpack, write_tree
from factory_agents.kit.budget import BudgetGuard
from factory_agents.kit.workspace import Workspace

CHECK_FAILED = 3
_PR_SET_DUMPABLE = 4


def _counts(usage: dict) -> dict:
    return {k: int(v) for k, v in usage.items() if isinstance(v, int)}


def spend(agents: list) -> dict:
    """What the model has reported so far. `usage` is None when it cannot be read."""
    if not agents:
        return {"usage": {}, "requests": []}
    try:
        metrics = agents[0].event_loop_metrics
        # One cycle is one model request: list prices can step on the size of each prompt.
        return {"usage": _counts(metrics.accumulated_usage),
                "requests": [_counts(c.usage) for i in metrics.agent_invocations for c in i.cycles]}
    except Exception:
        return {"usage": None, "requests": []}


def run_agent(payload: dict, api_key: str = "", agents: list | None = None) -> dict:
    """Run the factory's handler on payload. Returns status, raw token usage and, on error, only the type name."""
    agents = [] if agents is None else agents
    limit = payload["work_order"]["policy"]["budget"]["max_usd"]
    build_model, build_agent = handler.build_model, handler.build_agent
    prices = []

    def model(cfg):
        prices.append(cfg.price())
        # Set only while the client is built, which copies it.
        if api_key:
            os.environ["ANTHROPIC_API_KEY"] = api_key
        try:
            return build_model(cfg)
        finally:
            os.environ.pop("ANTHROPIC_API_KEY", None)

    def stop_over_budget(event: BeforeModelCallEvent) -> None:
        # The factory's guard only looks when the run ends: stop asking the model once the spend is over.
        usage = event.agent.event_loop_metrics.accumulated_usage
        if BudgetGuard(max_usd=math.inf, price=prices[0]).charge_usage(usage) > limit:
            event.cancel = "budget exceeded"

    def agent(*args, **kwargs):
        built = build_agent(*args, **kwargs)
        built.add_hook(stop_over_budget)
        agents.append(built)
        return built

    handler.build_model, handler.build_agent = model, agent
    result = {"status": "error", "error": None}
    try:
        result["status"] = handler.handle(payload)["status"].split(":")[0]
    except Exception as e:  # the message may carry model or repository text: keep the type only
        result["error"] = type(e.__cause__ or e).__name__
    finally:
        handler.build_model, handler.build_agent = build_model, build_agent
    return {**result, **spend(agents)}


def _counts(usage: dict) -> dict:
    return {k: int(v) for k, v in usage.items() if isinstance(v, int)}


def arm_deadline(seconds: float, on_expire) -> threading.Timer:
    timer = threading.Timer(seconds, on_expire)
    timer.daemon = True
    timer.start()
    return timer


def run_check(root: Path, command: str, timeout_s: int) -> tuple[bool, str]:
    """The factory's CI code path (ci.handler uses the same Workspace.verify)."""
    try:
        passed, tail, _ = Workspace(root, verification_command=command).verify_detailed(timeout_s=timeout_s)
    except subprocess.TimeoutExpired:
        return False, f"timed out after {timeout_s}s"
    except OSError as e:
        return False, type(e).__name__
    return passed, tail


def main(mode: str) -> int:
    # Not dumpable: processes the agent starts cannot read this one's memory, environment or descriptors.
    if ctypes.CDLL(None).prctl(_PR_SET_DUMPABLE, 0, 0, 0, 0) != 0:
        raise RuntimeError("prctl(PR_SET_DUMPABLE) failed")
    out = os.dup(1)  # not inherited by children
    os.dup2(2, 1)  # anything the agent or Strands prints goes to stderr, never into the reply
    files = unpack(sys.stdin.buffer.read())
    request = json.loads(files.pop("request.json"))
    root = Path(handler.WORKSPACE_BASE) / "task"
    write_tree({name.removeprefix("tree/"): data for name, data in files.items()}, root)
    agents: list = []
    replying = threading.Lock()

    def send(reply: bytes) -> None:
        with os.fdopen(out, "wb") as stream:
            stream.write(reply)

    def expire() -> None:
        if not replying.acquire(blocking=False):
            return  # the normal reply is on its way
        if mode == "check":
            send(b"timed out")
            os._exit(CHECK_FAILED)
        result = {"status": "timeout", "error": None, **spend(agents)}
        send(pack({"result.json": json.dumps(result).encode()}))
        os._exit(0)  # ends the model loop and everything the agent started

    timeout_s = request.pop("timeout_s")
    # A check has its own time limit inside `verify`; this one covers code that outlives it.
    arm_deadline(timeout_s + (30 if mode == "check" else 0), expire)
    if mode == "check":
        passed, tail = run_check(root, request["command"], timeout_s)
        reply, code = tail.encode("utf-8", "replace"), 0 if passed else CHECK_FAILED
    else:
        key = request.pop("api_key", "")
        result = run_agent({**request, "workspace": str(root)}, key, agents)
        tree = {f"tree/{name}": data for name, data in read_tree(root).items()}
        reply, code = pack({"result.json": json.dumps(result).encode(), **tree}), 0
    replying.acquire()
    send(reply)
    return code


if __name__ == "__main__":
    sys.exit(main(sys.argv[1]))
