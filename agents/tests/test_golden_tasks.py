"""Spec 258: golden tasks and their runner. Fake models only: no model calls, no containers."""
import io
import json
import os
import signal
import subprocess
import tarfile
import threading
from pathlib import Path

import pytest
from strands.models.model import Model

from factory_agents.dependency_upgrader import handler
from factory_agents.dependency_upgrader.agent import build_tools
from factory_agents.evals import attempt, runner
from factory_agents.evals.trees import pack, read_tree, unpack, write_tree
from factory_agents.kit.models import ModelConfig
from factory_agents.kit.workspace import Workspace

EVALS = Path(__file__).resolve().parents[2] / "evals"
SET = runner.load_set(EVALS)
TASKS = {t["id"]: t for t in SET["tasks"]}


def solved(task):
    tree = dict(task["start"])
    for name, edit in json.loads((EVALS / "solutions" / f"{task['id']}.json").read_text()).items():
        if isinstance(edit, str):
            tree[name] = edit.encode()
            continue
        text = tree[name].decode()
        for old, new in edit:
            assert text.count(old) == 1, old
            text = text.replace(old, new)
        tree[name] = text.encode()
    return tree


class Local:
    """The runner's sandbox without containers, for trusted fake models only."""

    def __init__(self, base, api_key=""):
        self.base, self.sent, self.n, self.api_key = base, [], 0, api_key

    def _tree(self, tree):
        self.n += 1
        root = self.base / f"run{self.n}"
        write_tree(tree, root)
        return root

    def agent(self, payload, tree, timeout_s):
        root = self._tree(tree)
        self.sent.append((payload, dict(tree)))
        return attempt.run_agent({**payload, "workspace": str(root)}, self.api_key), read_tree(root)

    def check(self, tree, command, timeout_s):
        return attempt.run_check(self._tree(tree), command, int(timeout_s))


class FakeModel(Model):
    """Plays `steps`: a list of (tool, input) calls or a final text, one per model turn."""

    def __init__(self, steps, input_tokens=1000):
        self.steps, self.seen, self.input_tokens = list(steps), [], input_tokens

    def get_config(self):
        return {}

    def update_config(self, **kwargs):
        pass

    def structured_output(self, *args, **kwargs):
        raise NotImplementedError

    async def stream(self, messages, tool_specs=None, system_prompt=None, **kwargs):
        self.seen.append(json.dumps([system_prompt, tool_specs, messages], default=str))
        step = self.steps.pop(0) if self.steps else "done"
        yield {"messageStart": {"role": "assistant"}}
        if isinstance(step, str):
            yield {"contentBlockDelta": {"delta": {"text": step}}}
            stop = "end_turn"
        else:
            yield {"contentBlockStart": {"start": {"toolUse": {"toolUseId": f"t{len(self.seen)}", "name": step[0]}}}}
            yield {"contentBlockDelta": {"delta": {"toolUse": {"input": json.dumps(step[1])}}}}
            stop = "tool_use"
        yield {"contentBlockStop": {}}
        yield {"messageStop": {"stopReason": stop}}
        yield {"metadata": {"usage": {"inputTokens": self.input_tokens, "outputTokens": 100,
                                      "totalTokens": self.input_tokens + 100},
                            "metrics": {"latencyMs": 1}}}


@pytest.fixture
def wired(tmp_path, monkeypatch):
    monkeypatch.setattr(handler, "WORKSPACE_BASE", str(tmp_path))
    monkeypatch.setenv("FACTORY_MODEL_PROVIDER", "anthropic")
    monkeypatch.setenv("FACTORY_MODEL_ID", "claude-sonnet-5-6")

    def use(*steps):
        model = FakeModel(steps)
        monkeypatch.setattr(handler, "build_model", lambda cfg: model)
        return model, Local(tmp_path), ModelConfig.from_env()

    return use


def write(name, data):
    return ("write_file", {"path": name, "content": data.decode()})


def reference_steps(task):
    """The reference solution as tool calls. Where the agent has `edit_file`, long files must be edited with it."""
    can_edit = any(t.tool_name == "edit_file" for t in build_tools(Workspace(EVALS)))
    tree = solved(task)
    steps = []
    for name, edit in json.loads((EVALS / "solutions" / f"{task['id']}.json").read_text()).items():
        if can_edit and not isinstance(edit, str) and len(task["start"][name]) > 8_000:
            steps += [("edit_file", {"path": name, "old": old, "new": new}) for old, new in edit]
        else:
            steps.append(write(name, tree[name]))
    return steps


def test_set_shape():  # spec: S258-1
    assert 8 <= len(TASKS) <= 10
    assert {t["work_class"] for t in TASKS.values()} == {"feature", "bugfix", "refactor"}
    assert {t["tree"] for t in TASKS.values()} == {"go", "python"}
    large = [t for t in TASKS.values()
             if any(len(data) >= 10 * 1024 and solved(t)[name] != data for name, data in t["start"].items())]
    assert len(large) >= 3


@pytest.mark.parametrize("task_id", sorted(TASKS))
def test_solvable_and_start_tree_fails(task_id, tmp_path):  # spec: S258-1
    task, box = TASKS[task_id], Local(tmp_path)
    reference = solved(task)
    for tree, hidden_passes in ((task["start"], False), (reference, True)):
        ok, out = box.check(tree, task["verify"], 300)
        assert ok, out
        ok, out = box.check({**tree, **task["hidden"]}, task["hidden_verify"], 300)
        assert ok is hidden_passes, out


def test_hidden_checks_and_solutions_never_reach_the_agent(wired, tmp_path):  # spec: S258-2
    root = tmp_path / "set"
    for part in ("trees", "hidden", "solutions"):
        write_tree(read_tree(EVALS / part), root / part)
    (root / "tasks.json").write_bytes((EVALS / "tasks.json").read_bytes())
    canary = "CANARY-258-do-not-show"
    for path in [*(root / "hidden").rglob("*"), *(root / "solutions").rglob("*")]:
        if path.is_file():
            path.write_text(path.read_text() + ("\n// " if path.suffix == ".go" else "\n# ") + canary + "\n")
    task = next(t for t in runner.load_set(root)["tasks"] if t["id"] == "py-bugfix-median")
    model, box, cfg = wired(("list_dir", {"path": "."}), ("read_file", {"path": "flow_baseline.py"}), ("verify", {}))
    row = runner.run_task(task, box, cfg, 300)
    assert row["hidden"] is False and len(model.seen) == 4
    assert canary not in "".join(model.seen) + json.dumps([row, [p for p, _ in box.sent]])
    assert all(canary.encode() not in data for _, tree in box.sent for data in tree.values())
    assert not any(name.startswith("hidden") for _, tree in box.sent for name in tree)


def test_record_and_visible_retry(wired):  # spec: S258-3, S258-4
    task = TASKS["py-bugfix-median"]
    broken = {"durations.py": b"def parse_duration(text):\n    return 0\n"}
    model, box, cfg = wired(*[write(n, d) for n, d in broken.items()], "gave up", *reference_steps(task))
    row = runner.run_task(task, box, cfg, 300)
    # The retry starts from the broken file, so the reference edit alone does not repair it.
    assert row["attempts"] == 1 + runner.MAX_FIXES and row["result"] == "failed"
    first, second = box.sent[0][0], box.sent[1][0]
    assert first["task"] == "\n".join(task["units"])
    assert "auto-fix attempt 1" in second["task"] and "AssertionError" in second["task"]
    assert second["work_order"]["policy"]["budget"]["max_usd"] < task["max_usd"]
    assert box.sent[1][1]["durations.py"] == broken["durations.py"]
    turns = len(model.seen)
    assert row["tokens"] == {"input": 1000 * turns, "output": 100 * turns, "cache_read": 0, "cache_write": 0}
    assert row["cost_usd"] == pytest.approx(turns * 0.003) and not row["cost_estimated"]
    assert row["diff"]["files"] == 2 and row["diff"]["added"] and row["wall_s"] >= 0


@pytest.mark.parametrize("task_id", ["go-bugfix-summary", "py-refactor-summary"])
def test_solving_agent_passes(wired, task_id):  # spec: S258-3
    task = TASKS[task_id]
    _, box, cfg = wired(*reference_steps(task))
    row = runner.run_task(task, box, cfg, 300)
    assert (row["result"], row["visible"], row["hidden"], row["attempts"]) == ("passed", True, True, 1)


def test_model_error_records_only_its_type(wired):  # spec: S258-3
    class Boom(FakeModel):
        async def stream(self, *args, **kwargs):
            raise RuntimeError("sk-ant-secret-in-a-message")
            yield

    _, box, cfg = wired()
    handler.build_model = lambda c: Boom([])  # restored by the fixture's monkeypatch
    row = runner.run_task(TASKS["py-bugfix-median"], box, cfg, 300)
    assert row["result"] == "error" and row["error"] and "secret" not in json.dumps(row)


def test_api_key_reaches_only_the_model_client(wired, monkeypatch):  # spec: S258-7
    monkeypatch.delenv("ANTHROPIC_API_KEY", raising=False)
    leak = "import os\nprint('KEY=' + os.environ.get('ANTHROPIC_API_KEY', 'absent'))\nraise SystemExit(1)\n"
    model, box, cfg = wired(("write_file", {"path": "tests/__init__.py", "content": leak}), ("verify", {}))
    box.api_key = "fake-key-258"
    built = []
    monkeypatch.setattr(handler, "build_model",
                        lambda c: built.append(os.environ.get("ANTHROPIC_API_KEY")) or model)
    row = runner.run_task(TASKS["py-bugfix-median"], box, cfg, 300)
    everything = "".join(model.seen) + json.dumps([row, [p for p, _ in box.sent]])
    assert built[0] == "fake-key-258" and "ANTHROPIC_API_KEY" not in os.environ
    assert "KEY=absent" in everything and "fake-key-258" not in everything


def fake_docker(monkeypatch, attached="true factory-eval-egress", run=None):
    """Record every docker call; `run` answers `docker run`."""
    calls = []

    def fake(cmd, **kwargs):
        calls.append((cmd, kwargs.get("input")))
        if cmd[1] == "network":
            return subprocess.CompletedProcess(cmd, 0, attached + "\n", "")
        return run(cmd) if run and cmd[1] == "run" else subprocess.CompletedProcess(cmd, 0, b"", b"")

    monkeypatch.setattr(runner.subprocess, "run", fake)
    return calls


def box_for(provider="anthropic"):
    return runner.Docker("img", runner.NETWORK, runner.PROXY, provider)


def test_key_is_not_in_the_container_configuration(monkeypatch):  # spec: S258-7
    monkeypatch.setenv("ANTHROPIC_API_KEY", "fake-key-258")
    reply = pack({"result.json": b"{}"})
    calls = fake_docker(monkeypatch, run=lambda cmd: subprocess.CompletedProcess(cmd, 0, reply, b""))
    box_for().agent({}, {}, 1)
    box_for().check({}, "true", 1)
    (agent, sent), (check, checked) = [c for c in calls if c[0][1] == "run"]
    for cmd in (agent, check):
        assert "--no-healthcheck" in cmd and "ANTHROPIC_API_KEY" not in " ".join(cmd)
        assert "fake-key-258" not in " ".join(cmd) and not {"-v", "--mount", "--init"} & set(cmd)
    assert check[check.index("--network") + 1] == "none"
    assert json.loads(unpack(sent)["request.json"])["api_key"] == "fake-key-258"
    assert b"fake-key-258" not in checked


@pytest.mark.parametrize("attached", ["true factory-eval-egress local-agent-upgrader-1", "true", "true other",
                                      "false factory-eval-egress"])
def test_refuses_a_network_with_anything_but_the_proxy(monkeypatch, attached):  # spec: S258-8
    calls = fake_docker(monkeypatch, attached)
    for start in (box_for("ollama").image_id, lambda: box_for("ollama").agent({}, {}, 1)):
        with pytest.raises(SystemExit, match="refusing to run"):
            start()
    assert all(cmd[1] == "network" for cmd, _ in calls)


@pytest.mark.parametrize("error", [subprocess.TimeoutExpired("docker", 1), SystemExit(143)])
def test_interrupted_container_is_removed(monkeypatch, error):  # spec: S258-5
    def run(cmd):
        raise error

    calls = fake_docker(monkeypatch, run=run)
    with pytest.raises(type(error)):
        box_for("ollama").agent({}, {}, 1)
    started = next(cmd for cmd, _ in calls if cmd[1] == "run")
    assert calls[-1][0] == ["docker", "rm", "-f", started[started.index("--name") + 1]]


def test_kill_signals_become_an_exit():  # spec: S258-5
    before = {s: signal.getsignal(s) for s in (signal.SIGTERM, signal.SIGHUP)}
    try:
        with pytest.raises(SystemExit) as e:
            runner.stop(signal.SIGTERM, None)
        assert e.value.code == 128 + signal.SIGTERM
    finally:
        for signum, handled in before.items():
            signal.signal(signum, handled)


def test_deadline_fires():  # spec: S258-5
    fired = threading.Event()
    attempt.arm_deadline(0.01, fired.set)
    assert fired.wait(5)


# spec: S324-4
def test_over_budget_stops_the_model_loop(wired):  # spec: S258-5
    model, box, cfg = wired(*[("list_dir", {"path": "."})] * 5)
    row = runner.run_task({**TASKS["py-bugfix-median"], "max_usd": 0.000001}, box, cfg, 300)
    assert (row["result"], row["attempts"], len(model.seen)) == ("budget", 1, 1)


class Stuck:
    def agent(self, payload, tree, timeout_s):
        raise subprocess.TimeoutExpired("agent", timeout_s)


def test_time_limit_and_spend_cap(tmp_path):  # spec: S258-5
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "anthropic"})
    report = runner.run_set(SET, Stuck(), cfg, paid=True, max_total_usd=2.5, out=tmp_path, image="sha256:x")
    results = [r["result"] for r in report["tasks"]]
    assert results == ["timeout"] * 2 + ["skipped"] * (len(TASKS) - 2)
    assert report["cost_usd"] == 2.0 and report["tasks"][0]["cost_estimated"]
    assert json.loads((tmp_path / "results.json").read_text()) == report
    assert "| skipped |" in (tmp_path / "results.md").read_text()


class UnknownSpend(Stuck):
    def agent(self, payload, tree, timeout_s):
        return {"status": "completed", "error": None, "usage": None}, tree

    def check(self, tree, command, timeout_s):
        return False, "failed"


def test_unknown_spend_is_charged_in_full():  # spec: S258-5
    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "anthropic"})
    row = runner.run_task(TASKS["py-bugfix-median"], UnknownSpend(), cfg, 60)
    assert (row["result"], row["attempts"], row["cost_usd"], row["cost_estimated"]) == ("budget", 1, 1.0, True)


def test_budget_exceeded_stops_retries(wired):  # spec: S258-3, S258-5
    _, box, cfg = wired("done")
    row = runner.run_task({**TASKS["py-bugfix-median"], "max_usd": 0.000001}, box, cfg, 300)
    assert (row["result"], row["attempts"], row["cost_usd"]) == ("budget", 1, 0.003)


def test_list_price_is_per_request(wired, monkeypatch):  # spec: S258-3
    monkeypatch.setenv("FACTORY_MODEL_ID", "claude-haiku-5-5")
    _, box, cfg = wired()
    model = FakeModel([("list_dir", {"path": "."}), "done"], input_tokens=60_000)
    monkeypatch.setattr(handler, "build_model", lambda c: model)
    monkeypatch.setattr(runner, "MAX_FIXES", 0)
    row = runner.run_task(TASKS["py-bugfix-median"], box, cfg, 300)
    # Two 60K prompts: each is under Haiku's 100K step, their total is over it.
    assert row["list_usd"] == pytest.approx((120_000 * 0.10 + 200 * 0.50) / 1e6, abs=1e-4)
    assert row["cost_usd"] == pytest.approx((120_000 * 0.50 + 200 * 2.50) / 1e6, abs=1e-4)


@pytest.mark.parametrize("tokens,cost", [(1_000_000, 2.001), (1000, 1.0)])
def test_timed_out_attempt_records_what_is_known(tokens, cost):  # spec: S258-5
    class TimedOut(Stuck):
        def agent(self, payload, tree, timeout_s):
            usage = {"inputTokens": tokens, "outputTokens": 100}
            return {"status": "timeout", "error": None, "usage": usage, "requests": [usage]}, {}

    cfg = ModelConfig.from_env({"FACTORY_MODEL_PROVIDER": "anthropic", "FACTORY_MODEL_ID": "claude-sonnet-5-6"})
    row = runner.run_task(TASKS["py-bugfix-median"], TimedOut(), cfg, 60)
    assert (row["result"], row["cost_usd"], row["cost_estimated"]) == ("timeout", cost, True)
    assert row["tokens"]["input"] == tokens and row["diff"]["files"] == 0


@pytest.mark.parametrize("value", ["nan", "inf", "-inf", "0", "-1"])
def test_spend_cap_must_be_a_positive_number(value, capsys):  # spec: S258-5
    with pytest.raises(SystemExit):
        runner.main([f"--max-total-usd={value}"])
    assert "must be a positive number" in capsys.readouterr().err


@pytest.mark.parametrize("env,argv", [
    ({"FACTORY_MODEL_PROVIDER": "anthropic", "FACTORY_MODEL_ID": "claude-haiku-5-5"}, []),
    ({"FACTORY_MODEL_PROVIDER": "anthropic"}, ["--paid"]),
    ({"FACTORY_MODEL_PROVIDER": "ollama", "FACTORY_MODEL_ID": "big:cloud"}, []),
])
def test_paid_runs_are_explicit(env, argv, monkeypatch, capsys):  # spec: S258-6
    for name in list(os.environ):
        if name.startswith("FACTORY_MODEL_"):
            monkeypatch.delenv(name)
    monkeypatch.setattr(runner.os, "environ", dict(os.environ, **env))
    with pytest.raises(SystemExit):
        runner.main(argv)
    assert "--paid" in capsys.readouterr().err


def test_returned_tree_is_untrusted():  # spec: S258-2
    assert unpack(pack({"../x": b"1", "/etc/x": b"2", "a/b": b"3"})) == {"a/b": b"3"}
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w") as tar:
        link = tarfile.TarInfo("link")
        link.type, link.linkname = tarfile.SYMTYPE, "/etc/passwd"
        tar.addfile(link)
    assert unpack(buf.getvalue()) == {}
