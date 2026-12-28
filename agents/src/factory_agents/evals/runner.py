"""Run the golden tasks against the configured model and record the results (spec 258).

    FACTORY_MODEL_PROVIDER=ollama python -m factory_agents.evals.runner [--task ID ...]
    FACTORY_MODEL_PROVIDER=anthropic FACTORY_MODEL_ID=claude-sonnet-5-6 ANTHROPIC_API_KEY=... \\
        python -m factory_agents.evals.runner --paid --max-total-usd 5

Every agent attempt and every check runs in its own container. See docs/blueprint/platform/01-local-profile.md.
"""
from __future__ import annotations

import argparse
import difflib
import hashlib
import json
import math
import os
import signal
import subprocess
import sys
import time
import uuid
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import urlsplit

from factory_agents.evals.attempt import CHECK_FAILED
from factory_agents.evals.trees import pack, read_tree, unpack
from factory_agents.kit.budget import BudgetGuard
from factory_agents.kit.models import ModelConfig
from factory_agents.kit.workorder import SUPPORTED_SCHEMA

REPO = Path(__file__).resolve().parents[4]
IMAGE = "software-factory/agent-eval:local"  # not a tag the factory stack uses
MAX_FIXES = 3  # playbook.DefaultConfig().MaxAutoFixAttempts
HIDDEN_TIMEOUT_S = 900
GRACE_S = 30  # how long past its own deadline a container may take to answer
NETWORK, PROXY = "factory-eval", "http://factory-eval-egress:3128"  # deploy/local/docker-compose.evals.yml
_MODEL_ENV = ("FACTORY_MODEL_PROVIDER", "FACTORY_MODEL_ID", "FACTORY_MODEL_MAX_TOKENS",
              "FACTORY_MODEL_CONTEXT_TOKENS", "OLLAMA_HOST")
_PROXY_ENV = ("HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy")
_TOKENS = {"input": "inputTokens", "output": "outputTokens", "cache_read": "cacheReadInputTokens",
           "cache_write": "cacheWriteInputTokens"}


class SandboxError(RuntimeError):
    """The container did not give an answer."""


class Docker:
    """Runs attempts and checks as `factory_agents.evals.attempt` in one-shot containers. No bind mounts."""

    def __init__(self, image: str, network: str, proxy: str, provider: str):
        self.image, self.network, self.proxy, self.provider = image, network, proxy, provider

    def check_network(self) -> None:
        """The network must be internal, with only the proxy attached."""
        proxy = urlsplit(self.proxy).hostname
        proc = subprocess.run(["docker", "network", "inspect", "-f",
                               "{{.Internal}}{{range .Containers}} {{.Name}}{{end}}", self.network],
                              capture_output=True, text=True)
        if proc.returncode != 0 or proc.stdout.split() != ["true", proxy]:
            raise SystemExit(f"refusing to run: network {self.network!r} must be internal with only {proxy!r} on it "
                             "(see the golden tasks how-to)")

    def command(self, mode: str, name: str) -> list[str]:
        cmd = ["docker", "run", "--rm", "-i", "--name", name, "--no-healthcheck", "--read-only", "--tmpfs", "/tmp",
               "--tmpfs", "/gotmp:exec,nosuid,nodev,size=1g", "--tmpfs", "/workspace:uid=10001,gid=10001,size=256m",
               "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--pids-limit", "512",
               "--memory", "4g", "-e", "HOME=/tmp"]
        if mode == "agent":
            cmd += ["--network", self.network]
            for var in _PROXY_ENV:
                cmd += ["-e", f"{var}={self.proxy}"]
            for var in _MODEL_ENV:
                cmd += ["-e", var]
        else:
            cmd += ["--network", "none"]
        return cmd + ["--entrypoint", "python", self.image, "-m", "factory_agents.evals.attempt", mode]

    def _run(self, mode: str, request: dict, tree: dict[str, bytes], timeout_s: float) -> subprocess.CompletedProcess:
        stdin = pack({"request.json": json.dumps(request).encode(), **{f"tree/{k}": v for k, v in tree.items()}})
        name = f"factory-eval-{uuid.uuid4().hex[:12]}"
        done = False
        try:
            proc = subprocess.run(self.command(mode, name), input=stdin, capture_output=True, timeout=timeout_s)
            done = True
            return proc
        finally:
            if not done:  # killing the docker client does not stop the container
                subprocess.run(["docker", "rm", "-f", name], capture_output=True, check=False)

    def agent(self, payload: dict, tree: dict[str, bytes], timeout_s: float) -> tuple[dict, dict[str, bytes]]:
        self.check_network()
        request = {**payload, "timeout_s": timeout_s}
        if self.provider == "anthropic":  # on stdin only: never in the container's configuration
            request["api_key"] = os.environ["ANTHROPIC_API_KEY"]
        proc = self._run("agent", request, tree, timeout_s + GRACE_S)
        if proc.returncode != 0:
            raise SandboxError(f"agent container exited {proc.returncode}")
        files = unpack(proc.stdout)
        result = json.loads(files.pop("result.json"))
        return result, {name.removeprefix("tree/"): data for name, data in files.items()}

    def check(self, tree: dict[str, bytes], command: str, timeout_s: float) -> tuple[bool, str]:
        inner = max(1, int(timeout_s))
        proc = self._run("check", {"command": command, "timeout_s": inner}, tree, inner + 2 * GRACE_S)
        if proc.returncode not in (0, CHECK_FAILED):
            raise SandboxError(f"check container exited {proc.returncode}")
        return proc.returncode == 0, proc.stdout.decode("utf-8", "replace")

    def image_id(self) -> str:
        """Fails before anything is spent when the image or the network is not as it should be."""
        self.check_network()
        proc = subprocess.run(["docker", "image", "inspect", "-f", "{{.Id}}", self.image], capture_output=True,
                              text=True)
        if proc.returncode != 0:
            raise SystemExit(f"docker image {self.image!r} not found: see the golden tasks how-to")
        return proc.stdout.strip()


def load_set(root: Path) -> dict:
    spec = json.loads((root / "tasks.json").read_text())
    for task in spec["tasks"]:
        tree = spec["trees"][task["tree"]]
        task.update(start=read_tree(root / "trees" / task["tree"]), verify=tree["verify"],
                    hidden_verify=tree["hidden_verify"], hidden=read_tree(root / "hidden" / task["id"]))
    digest = hashlib.sha256((root / "tasks.json").read_bytes())
    for part in ("trees", "hidden"):
        digest.update(pack(read_tree(root / part)))
    return {"tasks": spec["tasks"], "sha256": digest.hexdigest()}


def work_order(task: dict, max_usd: float) -> dict:
    return {
        "schema_version": SUPPORTED_SCHEMA, "id": f"wo-eval-{task['id']}", "work_class": task["work_class"],
        "autonomy_level": "A2", "target": {"repo": "eval/task", "base_branch": "main"},
        "plan": {"units": task["units"], "verification_command": task["verify"]},
        "policy": {"budget": {"max_usd": max_usd}, "forbidden_paths": []},
    }


def diff_size(before: dict[str, bytes], after: dict[str, bytes]) -> dict:
    size = {"files": 0, "added": 0, "removed": 0}
    for name in before.keys() | after.keys():
        old, new = (side.get(name, b"").decode("utf-8", "replace").splitlines() for side in (before, after))
        if before.get(name) == after.get(name):
            continue
        size["files"] += 1
        for tag, i1, i2, j1, j2 in difflib.SequenceMatcher(None, old, new, autojunk=False).get_opcodes():
            if tag != "equal":
                size["removed"] += i2 - i1
                size["added"] += j2 - j1
    return size


def run_task(task: dict, sandbox, cfg: ModelConfig, timeout_s: float) -> dict:
    """The factory's loop for one Work Order: attempt, visible check, up to MAX_FIXES retries, then hidden checks."""
    start = time.monotonic()
    deadline = start + timeout_s
    original = "\n".join(task["units"])  # agenthttp.TaskFor
    prompt, tree = original, task["start"]
    tokens = dict.fromkeys(_TOKENS, 0)
    row = {"task": task["id"], "work_class": task["work_class"], "language": task["tree"], "result": "failed",
           "visible": None, "hidden": None, "attempts": 0, "tokens": tokens, "cost_usd": 0.0, "list_usd": 0.0,
           "cost_estimated": False, "error": None}

    def left() -> float:
        if deadline <= time.monotonic():
            raise subprocess.TimeoutExpired("task", timeout_s)
        return deadline - time.monotonic()

    spending = False  # an attempt is running whose cost we do not know yet
    try:
        while True:
            remaining = task["max_usd"] - row["cost_usd"]
            payload = {"work_order": work_order(task, remaining), "task": prompt}
            seconds = left()
            row["attempts"] += 1
            spending = True
            result, after = sandbox.agent(payload, tree, seconds)
            timed_out = result["status"] == "timeout"  # ended by its own deadline: it sends usage but no tree
            tree = tree if timed_out else after
            usage, spending = result["usage"], False
            if usage is None:  # unknown spend: charge the whole task budget, which also ends the retries
                row["cost_usd"], row["cost_estimated"] = max(row["cost_usd"], task["max_usd"]), True
            else:
                for key, name in _TOKENS.items():
                    tokens[key] += usage.get(name, 0)
                guard = BudgetGuard(max_usd=math.inf, price=cfg.price())
                # cost_usd is what the factory charges (run totals, never below list); list_usd prices each request.
                row["cost_usd"] += guard.charge_usage(usage)
                row["list_usd"] += sum(guard.charge_usage(request) for request in result["requests"])
            if timed_out:  # the request in flight is not counted: charge at least the whole task budget
                row["result"] = "timeout"
                row["cost_usd"], row["cost_estimated"] = max(row["cost_usd"], task["max_usd"]), True
                break
            if result["status"] == "error":
                row["result"], row["error"] = "error", result["error"]
                break
            row["visible"], output = sandbox.check(tree, task["verify"], left())
            if result["status"] in ("budget-exceeded", "limit-reached"):  # factoryd pushes neither
                row["result"] = "budget" if result["status"] == "budget-exceeded" else "limit"
                break
            if row["visible"] or row["attempts"] > MAX_FIXES:
                break
            if row["cost_usd"] >= task["max_usd"]:  # retries left, money not: not the same as failing the checks
                row["result"] = "budget"
                break
            # agenthttp.Runner.AutoFix wording
            prompt = (f"The checks failed on your change (auto-fix attempt {row['attempts']}). Failing checks: verify.\n"
                      f"Fix the cause without weakening tests. Original task: {original}\n\n"
                      f"Check output (tail):\n{output[-4000:]}")
        if row["result"] not in ("error", "timeout"):
            row["hidden"], _ = sandbox.check({**tree, **task["hidden"]}, task["hidden_verify"], HIDDEN_TIMEOUT_S)
            if row["result"] == "failed" and row["visible"] and row["hidden"]:
                row["result"] = "passed"
    except subprocess.TimeoutExpired:
        row["result"] = "timeout"
    except Exception as e:
        row["result"], row["error"] = "error", type(e).__name__
    if spending:
        row["cost_usd"], row["cost_estimated"] = max(row["cost_usd"], task["max_usd"]), True
    if row["cost_estimated"]:  # part of the spend is unknown and has no requests to price
        row["list_usd"] = max(row["list_usd"], row["cost_usd"])
    row["cost_usd"], row["list_usd"] = round(row["cost_usd"], 4), round(row["list_usd"], 4)
    row["wall_s"] = round(time.monotonic() - start, 1)
    row["diff"] = diff_size(task["start"], tree)
    return row


def to_markdown(report: dict) -> str:
    kind = "" if report["paid"] else " Nominal prices: nothing billed."
    lines = [f"# Golden tasks: {report['provider']} {report['model']}", "",
             f"{report['passed']} of {len(report['tasks'])} passed. List price ${report['list_usd']:.4f}, "
             f"factory charge ${report['cost_usd']:.4f}.{kind} "
             f"Task set {report['set_sha256'][:12]}, image {report['image'][:19]}.", "",
             "| Task | Result | Visible | Hidden | Attempts | In | Out | Cached | List USD | Charged USD | Seconds | Files | +/- |",
             "|" + "---|" * 13]
    mark = {True: "pass", False: "fail", None: "-"}
    for r in report["tasks"]:
        if r["result"] == "skipped":
            lines.append(f"| {r['task']} | skipped |" + " - |" * 11)
            continue
        t, d = r["tokens"], r["diff"]
        lines.append(f"| {r['task']} | {r['result']} | {mark[r['visible']]} | {mark[r['hidden']]} | {r['attempts']} "
                     f"| {t['input']} | {t['output']} | {t['cache_read'] + t['cache_write']} "
                     f"| {r['list_usd']:.4f} | {r['cost_usd']:.4f}{' (est.)' if r['cost_estimated'] else ''} | {r['wall_s']} "
                     f"| {d['files']} | +{d['added']}/-{d['removed']} |")
    return "\n".join(lines) + "\n"


def run_set(task_set: dict, sandbox, cfg: ModelConfig, *, paid: bool, max_total_usd: float, out: Path,
            image: str, timeout_s: float | None = None) -> dict:
    report = {"provider": cfg.provider, "model": cfg.model_id, "max_tokens": cfg.max_tokens,
              "context_tokens": cfg.context_tokens, "paid": paid, "image": image, "set_sha256": task_set["sha256"],
              "passed": 0, "cost_usd": 0.0, "list_usd": 0.0, "tasks": []}
    out.mkdir(parents=True, exist_ok=True)
    capped = False
    for task in task_set["tasks"]:
        # Only billed money counts. Once one task does not fit, stop: no picking cheaper ones later.
        capped = capped or (paid and report["cost_usd"] + task["max_usd"] > max_total_usd)
        if capped:
            report["tasks"].append({"task": task["id"], "result": "skipped"})
        else:
            row = run_task(task, sandbox, cfg, timeout_s or task["timeout_s"])
            report["tasks"].append(row)
            report["cost_usd"] = round(report["cost_usd"] + row["cost_usd"], 4)
            report["list_usd"] = round(report["list_usd"] + row["list_usd"], 4)
            report["passed"] += row["result"] == "passed"
            print(f"{row['task']}: {row['result']} ${row['cost_usd']:.4f} {row['wall_s']}s", flush=True)
        # After every task, so an interrupted run keeps what it paid for.
        (out / "results.json").write_text(json.dumps(report, indent=2) + "\n")
        (out / "results.md").write_text(to_markdown(report))
    return report


def positive(text: str) -> float:
    value = float(text)
    if not (math.isfinite(value) and value > 0):
        raise argparse.ArgumentTypeError(f"must be a positive number, not {text}")
    return value


def stop(signum: int, _frame) -> None:
    """Turn a kill into an exit, so the running container is removed on the way out."""
    for other in (signal.SIGTERM, signal.SIGHUP):
        signal.signal(other, signal.SIG_IGN)
    raise SystemExit(128 + signum)


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--tasks-dir", type=Path, default=REPO / "evals")
    ap.add_argument("--task", action="append", help="run only this task ID (repeatable)")
    ap.add_argument("--paid", action="store_true", help="allow a model that bills")
    ap.add_argument("--max-total-usd", type=positive, default=5.0)
    ap.add_argument("--timeout-s", type=positive, help="override each task's time limit")
    ap.add_argument("--image", default=IMAGE)
    ap.add_argument("--network", default=NETWORK)
    ap.add_argument("--proxy", default=PROXY)
    ap.add_argument("--out", type=Path)
    args = ap.parse_args(argv)
    # What docker-compose.yml gives the factory's agent. OLLAMA_HOST is seen from inside the container.
    os.environ.setdefault("OLLAMA_HOST", "http://host.docker.internal:11434")
    os.environ.setdefault("FACTORY_MODEL_CONTEXT_TOKENS", "16384")
    cfg = ModelConfig.from_env()
    paid = cfg.provider != "ollama" or "cloud" in cfg.model_id.lower()
    if paid and not (args.paid and os.environ.get("FACTORY_MODEL_ID")):
        ap.error(f"{cfg.provider} may bill: pass --paid and set FACTORY_MODEL_ID")
    if cfg.provider == "anthropic" and not os.environ.get("ANTHROPIC_API_KEY"):
        ap.error("ANTHROPIC_API_KEY is not set")
    for signum in (signal.SIGTERM, signal.SIGHUP):
        if signal.getsignal(signum) != signal.SIG_IGN:  # leave nohup alone
            signal.signal(signum, stop)
    task_set = load_set(args.tasks_dir)
    if args.task:
        unknown = set(args.task) - {t["id"] for t in task_set["tasks"]}
        if unknown:
            ap.error(f"unknown task: {', '.join(sorted(unknown))}")
        task_set["tasks"] = [t for t in task_set["tasks"] if t["id"] in args.task]
    sandbox = Docker(args.image, args.network, args.proxy, cfg.provider)
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    out = args.out or REPO / ".proofs/evals" / f"{stamp}-{cfg.model_id.replace(':', '-').replace('/', '-')}"
    report = run_set(task_set, sandbox, cfg, paid=paid, max_total_usd=args.max_total_usd, out=out,
                     image=sandbox.image_id(), timeout_s=args.timeout_s)
    print(to_markdown(report))
    print(f"wrote {out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
