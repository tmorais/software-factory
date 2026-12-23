"""One agent attempt or one check, inside a throwaway container (spec 258).

`python -m factory_agents.evals.attempt agent|check` reads a tar on stdin: `request.json` plus `tree/...`.
`agent` answers with a tar of `result.json` and the resulting `tree/...` on stdout.
`check` answers with exit code 0 (passed) or 3 (failed) and the output tail on stdout.
"""
from __future__ import annotations

import ctypes
import json
import os
import subprocess
import sys
from pathlib import Path

from factory_agents.dependency_upgrader import handler
from factory_agents.evals.trees import pack, read_tree, unpack, write_tree
from factory_agents.kit.workspace import Workspace

CHECK_FAILED = 3
_PR_SET_DUMPABLE = 4


def _counts(usage: dict) -> dict:
    return {k: int(v) for k, v in usage.items() if isinstance(v, int)}


def run_agent(payload: dict) -> dict:
    """Run the factory's handler on payload. Returns status, raw token usage and, on error, only the type name."""
    agents = []
    build_model, build_agent = handler.build_model, handler.build_agent

    def model(cfg):
        built = build_model(cfg)
        # The client holds the key now. Agent-written code run by `verify` inherits this environment.
        os.environ.pop("ANTHROPIC_API_KEY", None)
        return built

    def agent(*args, **kwargs):
        agents.append(build_agent(*args, **kwargs))
        return agents[-1]

    handler.build_model, handler.build_agent = model, agent
    result = {"status": "error", "error": None, "usage": {}, "requests": []}
    try:
        result["status"] = handler.handle(payload)["status"].split(":")[0]
    except Exception as e:  # the message may carry model or repository text: keep the type only
        result["error"] = type(e.__cause__ or e).__name__
    finally:
        handler.build_model, handler.build_agent = build_model, build_agent
    if agents:
        try:
            metrics = agents[0].event_loop_metrics
            result["usage"] = _counts(metrics.accumulated_usage)
            # One cycle is one model request: list prices can step on the size of each prompt.
            result["requests"] = [_counts(c.usage) for i in metrics.agent_invocations for c in i.cycles]
        except Exception:
            result["usage"] = None  # unknown spend
    return result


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
    if mode == "check":
        passed, tail = run_check(root, request["command"], request["timeout_s"])
        reply, code = tail.encode("utf-8", "replace"), 0 if passed else CHECK_FAILED
    else:
        result = run_agent({**request, "workspace": str(root)})
        tree = {f"tree/{name}": data for name, data in read_tree(root).items()}
        reply, code = pack({"result.json": json.dumps(result).encode(), **tree}), 0
    with os.fdopen(out, "wb") as stream:
        stream.write(reply)
    return code


if __name__ == "__main__":
    sys.exit(main(sys.argv[1]))
