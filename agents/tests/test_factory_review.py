"""Synthetic reviewer contract. No network, credentials or factory checkout."""

import sys
from dataclasses import replace
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from scripts import factory_proof as fp, factory_review as fr  # noqa: E402

HEAD = "a" * 40
REPO = "tmorais/software-factory"
ORDER = "wo-2026-000158"
PATH = f"/v1/workorders/{ORDER}"
TOKEN = "x" * 64


class Factory:
    def __init__(self):
        self.record = {
            "work_order": {
                "id": ORDER,
                "target": {"repo": REPO, "base_branch": "main"},
                "work_class": "feature",
                "autonomy_level": "A2",
            },
            "status": "awaiting-human",
            "run": {"status": "awaiting-human", "pr_number": 7, "head_sha": HEAD},
        }
        self.system = {
            "kill_switch": [{"work_class": "feature", "killed": False}],
            "self_hosting_kill": {"killed": False},
        }
        self.pr = {
            "base": {"repo": {"full_name": REPO}, "ref": "main"},
            "number": 7,
            "state": "open",
            "head": {"sha": HEAD},
        }
        self.calls = []
        self.posts = []
        self.response = (202, {"status": "decision-sent"})
        self.override = {}

    def forge(self, repo, number):
        assert (repo, number) == (REPO, 7)
        self.calls.append("forge")
        return self.pr

    def api(self, method, path, **kwargs):
        self.calls.append((method, path))
        if method == "GET":
            return 200, {PATH: self.record, "/v1/system": self.system}[path]
        assert method == "POST" and path == PATH + "/decision"
        assert kwargs["headers"] == {"Authorization": "Bearer " + TOKEN}
        body = kwargs["json"]
        self.posts.append(body)
        self.record["run"]["decision"] = {k: v for k, v in body.items() if k != "reason"} | self.override
        return self.response

    def submit(self, review):
        return fr.submit_decision(review, self.api, self.forge, TOKEN)


@pytest.fixture
def review(tmp_path, monkeypatch, request):
    monkeypatch.setattr(fp.sp, "REPO_ROOT", tmp_path)
    path = tmp_path / ".proofs" / "pr-7" / HEAD
    path.mkdir(parents=True)
    (path / "PROOF.md").write_text(getattr(request, "param", "verified\n"))
    return fr.Review(
        ORDER,
        REPO,
        fp.stage_proof(7, HEAD),
        True,
        dict.fromkeys(("base", "ci", "scope", "invariants", "decisions", "suites", "spec", "hygiene", "security"), True),
        dict.fromkeys(("lint", "unit", "e2e", "postgres"), True),
        frozenset({"S1-1"}),
        (fr.Trace("S1-1", "test_sum", "test.py:8", "assert total == 2", True, "pass"),),
        needs_human=False,
    )


# spec: S112-4
# spec: S158-1
def test_review_decision(review):
    factory = Factory()
    assert factory.submit(review) == ""
    assert factory.calls == [
        ("GET", PATH),
        ("GET", "/v1/system"),
        "forge",
        ("POST", PATH + "/decision"),
        ("GET", PATH),
    ]
    assert factory.posts == [
        {
            "by": "agent://reviewer/pr-reviewer@software-factory",
            "head_sha": HEAD,
            "approve": True,
            "proof_ref": fp.sha256_hex(b"verified\n"),
        }
    ]


# spec: S112-4
# spec: S158-1
@pytest.mark.parametrize(
    "source,key,value",
    [
        ("record", "status", "rejected"),
        ("record", "run", None),
        ("wo", "autonomy_level", "A1"),
        ("run", "head_sha", "b" * 40),
        ("run", "pr_number", 8),
        ("run", "decision", {}),
        ("run", "status", "running"),
        ("wo", "autonomy_level", "A3"),
        ("wo", "work_class", "migration"),
        ("target", "repo", "other/project"),
        ("pr", "number", 8),
        ("pr", "state", "closed"),
        ("head", "sha", "b" * 40),
        ("class", "killed", True),
        ("class", "error", "unknown"),
        ("self", "killed", True),
        ("self", "killed", None),
        ("system", "kill_switch", []),
    ],
)
def test_hold(review, source, key, value):
    f = Factory()
    wo = f.record["work_order"]
    sources = {
        "record": f.record,
        "run": f.record["run"],
        "wo": wo,
        "target": wo["target"],
        "pr": f.pr,
        "head": f.pr["head"],
        "class": f.system["kill_switch"][0],
        "self": f.system["self_hosting_kill"],
        "system": f.system,
    }
    sources[source][key] = value
    with pytest.raises(fr.Hold):
        f.submit(review)
    assert not f.posts


# spec: S112-4
# spec: S158-1
def test_incomplete(review):
    f = Factory()
    for changes in (
        dict(independent=False),
        dict(repo="example/widget"),
        dict(gates={}),
        dict(suites={"lint": True}),
        dict(suites=review.suites | {"postgres": False}),
        dict(scenarios=frozenset()),
    ):
        with pytest.raises(fr.Hold):
            f.submit(replace(review, **changes))
    (review.proof.path / "PROOF.md").chmod(0o600)
    (review.proof.path / "PROOF.md").write_text("changed")
    with pytest.raises(fp.ProofError):
        f.submit(review)
    assert not f.posts


# spec: S112-4
# spec: S158-1
@pytest.mark.parametrize(
    "status,override",
    [
        (403, {}),
        (202, {"by": "owner"}),
        (202, {"approve": False}),
        (202, {"proof_ref": "0" * 64}),
        (202, {"head_sha": "b" * 40}),
        (204, {}),
    ],
)
def test_no_retry(review, status, override):
    f = Factory()
    f.response = status, f.response[1]
    f.override = override
    with pytest.raises(fr.Hold):
        f.submit(review)
    assert len(f.posts) == 1


# spec: S112-5
# spec: S158-2
# spec: S49-8
# spec: S114-8
@pytest.mark.parametrize("change", [None, {"result": "skip"}, {"meaningful": False}, {"assertion": ""}])
def test_missing_coverage(review, change):
    f = Factory()
    trace = () if change is None else (replace(review.trace[0], **change),)
    reason = f.submit(replace(review, trace=trace, gates=review.gates | {"spec": False}))
    assert "S1-1" in reason
    assert len(f.posts) == 1 and f.posts[0]["approve"] is False
    assert f.posts[0]["reason"] == reason and f.posts[0]["head_sha"] == HEAD
    killed = Factory()
    killed.system["self_hosting_kill"]["killed"] = True
    with pytest.raises(fr.Hold):
        killed.submit(replace(review, trace=trace))
    assert not killed.posts


# spec: S112-6
# spec: S158-3
def test_escalation(review):
    f = Factory()
    pending = replace(review, needs_human=True)
    for head, repeated in ((None, False), ("b" * 40, True), (HEAD, False)):
        with pytest.raises(fr.Hold):
            f.submit(replace(pending, cleared_head=head, gates_repeated=repeated))
    cleared = replace(pending, cleared_head=HEAD, gates_repeated=True)
    f.record["status"] = "rejected"
    with pytest.raises(fr.Hold):
        f.submit(cleared)
    assert not f.posts
    assert Factory().submit(cleared) == ""


# spec: S49-8
# spec: S114-8
@pytest.mark.parametrize("review", ["| S1-1 | pass |\n| S1-2 | missing coverage |\n"], indirect=True)
def test_missing_scenario_denies_otherwise_green_review(review):
    scenarios = review.scenarios | {"S1-2"}
    for result in ("missing", "fail"):
        factory = Factory()
        trace = review.trace
        if result == "fail":
            trace += (replace(trace[0], scenario="S1-2", result=result),)
        reason = factory.submit(replace(review, scenarios=scenarios, trace=trace))
        assert reason == "missing coverage S1-2"
        assert len(factory.posts) == 1
        assert factory.posts[0]["approve"] is False
        assert factory.posts[0]["reason"] == reason
        assert factory.posts[0]["head_sha"] == HEAD
        assert "S1-2 | missing coverage" in (review.proof.path / "PROOF.md").read_text()


# spec: S253-1
# spec: S253-3
# spec: S253-6
@pytest.mark.parametrize("security", [None, False, "pass"])
def test_no_decision_without_security_pass(review, security):
    f = Factory()
    gates = {k: v for k, v in review.gates.items() if k != "security"}
    if security is not None:
        gates["security"] = security
    for changes in (dict(), dict(trace=())):  # an approval, and a would-be coverage denial
        with pytest.raises(fr.Hold):
            f.submit(replace(review, gates=gates | {"spec": not changes}, **changes))
    assert not f.posts


# spec: S253-4
def test_security_pass_allows_approval(review):
    assert review.gates["security"] is True
    f = Factory()
    assert f.submit(review) == ""
    assert f.posts[0]["approve"] is True
