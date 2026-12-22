"""Implementer agent for every work class (the package keeps its first name until #208).
Builds a Strands Agent whose tools are bound to one Work Order's sandboxed workspace."""
from __future__ import annotations

from strands import Agent, tool
from strands.hooks import BeforeModelCallEvent

from factory_agents.kit.models import ModelConfig, build_model
from factory_agents.kit.workorder import UnsupportedWorkOrder, WorkOrder
from factory_agents.kit.workspace import PolicyViolation, Workspace

_DO_THE_TASK = "do what the task says with the smallest correct diff"
# One goal per work_class in contracts/workorder/v0. No default: an unknown class is refused.
GOALS = {
    "dependency-upgrade": "upgrade the dependency named in the task to the target version with the smallest correct diff.",
    "bugfix": _DO_THE_TASK + ". Add or keep a test that reproduces the bug.",
    "feature": _DO_THE_TASK + ". Add tests for the new behaviour.",
    "refactor": _DO_THE_TASK + ". Do not change behaviour.",
    "cve-patch": _DO_THE_TASK + ".",
    "migration": _DO_THE_TASK + ".",
    "flaky-test": _DO_THE_TASK + ".",
}

SYSTEM_PROMPT = """You are the factory {work_class} agent.
Work Order {id} for {repo} (base {base}). Autonomy {level}.
Goal: {goal}
Rules:
- Never edit tests to make them pass by weakening assertions. The landing policy rejects that.
- Never touch these paths: {forbidden}.
- {verification}
- Finish with a short summary: what changed, why it is safe, what you could not verify."""


def build_tools(ws: Workspace, *, local_only: bool = False):
    @tool
    def list_dir(path: str = ".") -> list[str]:
        """List files in a workspace directory."""
        return ws.list(path)

    @tool
    def read_file(path: str) -> str:
        """Read a file from the workspace."""
        return ws.read(path)

    @tool
    def write_file(path: str, content: str) -> str:
        """Overwrite a file in the workspace. Forbidden paths are rejected."""
        try:
            ws.write(path, content)
            return f"wrote {path}"
        except PolicyViolation as e:
            return f"REFUSED: {e}"

    @tool
    def verify() -> str:
        """Run the Work Order's verification command and return pass/fail plus the log tail."""
        ok, tail = ws.verify()
        return ("PASS\n" if ok else "FAIL\n") + tail

    return [list_dir, read_file, write_file] if local_only else [list_dir, read_file, write_file, verify]


def system_prompt(wo: WorkOrder, *, local_only: bool = False) -> str:
    if wo.work_class not in GOALS:
        raise UnsupportedWorkOrder(f"work_class {wo.work_class!r} not supported")
    return SYSTEM_PROMPT.format(
        work_class=wo.work_class, goal=GOALS[wo.work_class],
        verification=("You have two model turns. Read required files first, then write. Factoryd verifies separately."
                      if local_only else
                      "Run `verify` after your change. Stop when it passes, or after 3 failed attempts, and explain why."),
        id=wo.id, repo=wo.repo, base=wo.base_branch, level=wo.autonomy_level,
        forbidden=", ".join(wo.forbidden_paths) or "none",
    )


def build_agent(wo: WorkOrder, ws: Workspace, model=None) -> Agent:
    # Never hand Strands model=None: it silently falls back to Bedrock (ADR-0014).
    if model is None:
        model = build_model(ModelConfig.from_env())
    return Agent(
        model=model,
        system_prompt=system_prompt(wo),
        tools=build_tools(ws),
        name="dependency-upgrader",
        trace_attributes={"factory.work_order_id": wo.id, "factory.work_class": wo.work_class},
    )


def local_worker(wo: WorkOrder, ws: Workspace, model) -> Agent:
    prompt = system_prompt(wo, local_only=True)
    worker = Agent(model=model, system_prompt=prompt, tools=build_tools(ws, local_only=True),
                   name="local-implementation", callback_handler=None)
    turns = 0

    def limit(event: BeforeModelCallEvent) -> None:
        nonlocal turns
        turns += 1
        if turns > 2:
            event.cancel = "Local turn limit reached. Check the staged patch."

    worker.add_hook(limit)
    return worker
