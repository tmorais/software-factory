"""Tool calls from one model turn run one after another (spec 256). Model-free: the model is scripted."""
import json
import threading
from pathlib import Path

import pytest
from strands.models import Model

from factory_agents.dependency_upgrader.agent import build_agent, local_worker
from factory_agents.kit.workorder import WorkOrder
from factory_agents.kit.workspace import Workspace


class OneTurn(Model):
    """Asks for every call in its first turn, then stops."""

    def __init__(self, calls):
        self.calls = calls

    def update_config(self, **config):
        pass

    def get_config(self):
        return {}

    async def structured_output(self, *args, **kwargs):
        raise NotImplementedError
        yield

    async def stream(self, *args, **kwargs):
        calls, self.calls = self.calls, []
        yield {"messageStart": {"role": "assistant"}}
        for i, (name, args_) in enumerate(calls):
            yield {"contentBlockStart": {"start": {"toolUse": {"toolUseId": f"t{i}", "name": name}}}}
            yield {"contentBlockDelta": {"delta": {"toolUse": {"input": json.dumps(args_)}}}}
            yield {"contentBlockStop": {}}
        if not calls:
            yield {"contentBlockDelta": {"delta": {"text": "done"}}}
            yield {"contentBlockStop": {}}
        yield {"messageStop": {"stopReason": "tool_use" if calls else "end_turn"}}


def order():
    return WorkOrder.from_dict({
        "schema_version": "v0", "id": "wo-1", "work_class": "bugfix", "autonomy_level": "A2",
        "target": {"repo": "acme/app", "base_branch": "main"}, "plan": {"verification_command": "true"},
        "policy": {"forbidden_paths": [], "budget": {"max_usd": 1}}})


def hold_first_until_second(monkeypatch, method):
    """Keeps the first call of a Path method open until a second one starts, so calls that run at the
    same time always overlap. Calls in turn just wait out the timeout once. Returns the overlap flag."""
    original, lock, second = getattr(Path, method), threading.Lock(), threading.Event()
    seen, overlapped = [], []

    def held(self, *args, **kwargs):
        if self.name != "f.txt":
            return original(self, *args, **kwargs)
        with lock:
            seen.append(None)
            first = len(seen) == 1
        result = original(self, *args, **kwargs)
        if first:
            if second.wait(timeout=2):
                overlapped.append(True)
        else:
            second.set()
        return result

    monkeypatch.setattr(Path, method, held)
    return overlapped


def test_two_edits_in_one_turn_are_both_kept(tmp_path, monkeypatch):  # spec: S256-12
    (tmp_path / "f.txt").write_text("alpha\nbeta\n")
    overlapped = hold_first_until_second(monkeypatch, "read_bytes")  # between an edit's read and its write
    model = OneTurn([("edit_file", {"path": "f.txt", "old": "alpha", "new": "ALPHA"}),
                     ("edit_file", {"path": "f.txt", "old": "beta", "new": "BETA"})])
    build_agent(order(), Workspace(tmp_path), model=model)("go")
    assert (tmp_path / "f.txt").read_text() == "ALPHA\nBETA\n"
    assert not overlapped


def test_hybrid_writer_writes_do_not_overlap(tmp_path, monkeypatch):  # spec: S256-12
    overlapped = hold_first_until_second(monkeypatch, "write_text")
    model = OneTurn([("write_file", {"path": "f.txt", "content": "one"}),
                     ("write_file", {"path": "f.txt", "content": "two"})])
    local_worker(order(), Workspace(tmp_path), model)("go")
    assert (tmp_path / "f.txt").read_text() == "two"
    assert not overlapped
