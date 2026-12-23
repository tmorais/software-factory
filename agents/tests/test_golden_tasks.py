"""Spec 258: golden tasks and their runner. Fake models only: no model calls, no containers."""
import io
import json
import os
import subprocess
import tarfile
from pathlib import Path

import pytest
from strands.models.model import Model

from factory_agents.dependency_upgrader import handler
from factory_agents.evals import attempt, runner
from factory_agents.evals.trees import pack, read_tree, unpack, write_tree
from factory_agents.kit.models import ModelConfig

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

    def __init__(self, base):
        self.base, self.sent, self.n = base, [], 0

    def _tree(self, tree):
        self.n += 1
        root = self.base / f"run{self.n}"
        write_tree(tree, root)
        return root

    def agent(self, payload, tree, timeout_s):
        root = self._tree(tree)
        self.sent.append((payload, dict(tree)))
        return attempt.run_agent({**payload, "workspace": str(root)}), read_tree(root)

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


def writes(tree, start):
    return [("write_file", {"path": k, "content": v.decode()}) for k, v in tree.items() if start.get(k) != v]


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
    model, box, cfg = wired(*writes(broken, {}), "gave up", *writes(solved(task), task["start"]))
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
    _, box, cfg = wired(*writes(solved(task), task["start"]))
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


def test_api_key_is_gone_before_agent_code_runs(wired, monkeypatch):  # spec: S258-7
    monkeypatch.setenv("ANTHROPIC_API_KEY", "fake-key-258")
    leak = "import os\nprint('KEY=' + os.environ.get('ANTHROPIC_API_KEY', 'absent'))\nraise SystemExit(1)\n"
    model, box, cfg = wired(("write_file", {"path": "tests/__init__.py", "content": leak}), ("verify", {}))
    row = runner.run_task(TASKS["py-bugfix-median"], box, cfg, 300)
    everything = "".join(model.seen) + json.dumps([row, [p for p, _ in box.sent]])
    assert "KEY=absent" in everything and "fake-key-258" not in everything


def test_key_goes_to_the_agent_container_by_name_only(monkeypatch):  # spec: S258-7
    monkeypatch.setenv("ANTHROPIC_API_KEY", "fake-key-258")
    box = runner.Docker("img", "net", "http://p:1", "anthropic")
    agent, check = box.command("agent", "n"), box.command("check", "n")
    assert "ANTHROPIC_API_KEY" in agent and "fake-key-258" not in " ".join(agent + check)
    assert "ANTHROPIC_API_KEY" not in check and check[check.index("--network") + 1] == "none"
    assert "-v" not in agent + check and "--mount" not in agent + check and "--init" not in agent
    assert "ANTHROPIC_API_KEY" not in runner.Docker("img", "net", "p", "ollama").command("agent", "n")


def test_timed_out_container_is_removed(monkeypatch):  # spec: S258-5
    calls = []

    def run(cmd, **kwargs):
        calls.append(cmd)
        if cmd[1] == "run":
            raise subprocess.TimeoutExpired(cmd, 1)

    monkeypatch.setattr(runner.subprocess, "run", run)
    with pytest.raises(subprocess.TimeoutExpired):
        runner.Docker("img", "net", "p", "ollama").agent({}, {}, 1)
    assert calls[1] == ["docker", "rm", "-f", calls[0][calls[0].index("--name") + 1]]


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
    assert (row["attempts"], row["cost_usd"], row["cost_estimated"]) == (1, 1.0, True)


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
