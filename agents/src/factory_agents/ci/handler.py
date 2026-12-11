"""Run a Work Order's verification command on a checked-out commit.

Uses kit.workspace.Workspace.verify, the same code path as the agent's `verify` tool, so CI and the
agent split and execute the command identically (shlex, no shell). The command comes from the
Work Order, never from the agent (invariant 7).

Payload: {"work_order_id": "...", "head_sha": "...", "verification_command": "...", "dir": "/ci/<id>"}
200 -> {"passed": bool, "exit_code": int|null, "timed_out": bool, "output_tail": str}
       A failing command is a result, not an error. Infra problems are 400/500.
"""
from __future__ import annotations

import os
import subprocess
from pathlib import Path

from factory_agents.kit.http_runtime import BadRequest
from factory_agents.kit.workspace import Workspace

CI_BASE = os.environ.get("FACTORY_CI_BASE", "/ci")
# Under RunChecks' 45 min StartToClose, so one attempt never outlives the activity.
TIMEOUT_S = int(os.environ.get("FACTORY_CI_TIMEOUT_S", "1200"))
TAIL = 4000


def handle(payload: dict) -> dict:
    if not isinstance(payload, dict):
        raise BadRequest("payload must be a JSON object")
    cmd = payload.get("verification_command")
    d = payload.get("dir")
    if not isinstance(cmd, str) or not cmd.strip():
        raise BadRequest("verification_command must be a non-empty string")
    if not isinstance(d, str) or not d:
        raise BadRequest("dir is required")
    root = Path(d).resolve()
    base = Path(CI_BASE).resolve()
    if base not in root.parents:
        raise BadRequest(f"dir must be under {CI_BASE}")
    if not root.is_dir():
        raise BadRequest(f"dir {d} does not exist")

    ws = Workspace(root, verification_command=cmd)
    try:
        ok, tail, code = ws.verify_detailed(timeout_s=TIMEOUT_S)
    except subprocess.TimeoutExpired as e:
        out = (e.output or "") + (e.stderr or "")
        if isinstance(out, bytes):
            out = out.decode(errors="replace")
        return {"passed": False, "exit_code": None, "timed_out": True,
                "output_tail": (out[-TAIL:] + f"\n[timed out after {TIMEOUT_S}s]")[-TAIL:]}
    except FileNotFoundError as e:
        # The command's binary is not in the CI image: not something an auto-fix can repair.
        raise BadRequest(f"verification command not runnable in the CI image: {e}") from e
    return {"passed": ok, "exit_code": code, "timed_out": False, "output_tail": tail[-TAIL:]}
