"""Tests scripts/ci_proof_fastpath.py (spec: docs/specs/310-proof-fast-path.md). Temporary git repos, fake API."""

from __future__ import annotations

import importlib.util
import json
import os
import re
import subprocess
import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts" / "ci_proof_fastpath.py"
WORKFLOW = (ROOT / ".github" / "workflows" / "ci.yml").read_text()
_spec = importlib.util.spec_from_file_location("ci_proof_fastpath", SCRIPT)
fast = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(fast)

PR = 77
RUN = 4242
SUITE = 99
OPENED, LATER = "2026-01-01T00:00:00Z", "2026-01-01T00:05:00Z"
REQUIRED = ("go", "agents", "compose-demo", "images", "egress", "security")
GIT_ENV = {
    "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
    "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid",
    "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
}


class Repo:
    """main with one commit, a `pr` branch, and the merge commit that a pull_request job checks out."""

    def __init__(self, path: Path):
        self.path = path
        path.mkdir()
        self.git("init", "-q", "-b", "main")
        self.commit({"code.py": "print(1)\n", "docs/proofs/pr-1/PROOF.md": "old proof\n"})
        self.git("checkout", "-q", "-b", "pr")

    def git(self, *args: str) -> str:
        return subprocess.run(["git", *args], cwd=self.path, check=True, capture_output=True, text=True,
                              env={**os.environ, **GIT_ENV}).stdout.strip()

    def write(self, name: str, text: str) -> None:
        file = self.path / name
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_text(text)

    def commit(self, files: dict[str, str] | None = None) -> str:
        for name, text in (files or {}).items():
            self.write(name, text)
        self.git("add", "-A")
        self.git("commit", "-q", "--allow-empty", "-m", "c")
        return self.git("rev-parse", "HEAD")

    def proof(self, name: str = "PROOF.md", text: str = "proof\n") -> str:
        return self.commit({f"docs/proofs/pr-{PR}/{name}": text})

    def checkout_merge(self) -> str:
        """Returns the PR head; leaves HEAD on a merge of main (first parent) and that head."""
        head = self.git("rev-parse", "pr")
        self.git("checkout", "-q", "--detach", "main")
        self.git("merge", "-q", "--no-ff", "-m", "m", head)
        return head


@pytest.fixture
def repo(tmp_path: Path) -> Repo:
    r = Repo(tmp_path / "repo")
    r.commit({"feature.py": "x = 1\n"})
    return r


def check(name: str, parent: str, **over: object) -> dict:
    return {"name": name, "status": "completed", "conclusion": "success", "head_sha": parent,
            "app": {"id": 15368}, "check_suite": {"id": SUITE}, **over}


def workflow_run(parent: str, **over: object) -> dict:
    return {"id": RUN, "path": ".github/workflows/ci.yml", "event": "pull_request", "head_sha": parent,
            "check_suite_id": SUITE, "pull_requests": [{"number": PR}], "created_at": LATER, **over}


def api(checks: list, runs: list, events: list = ()):
    def fetch(path: str):
        page = int(re.search(r"[?&]page=(\d+)", path).group(1))
        if f"/issues/{PR}/events?" in path:
            return list(events)[(page - 1) * 100:page * 100]
        items, field = (checks, "check_runs") if "/check-runs" in path else (runs, "workflow_runs")
        return {"total_count": len(items), field: items[(page - 1) * 100:page * 100]}
    return fetch


def green(parent: str):
    return api([check(n, parent) for n in REQUIRED], [workflow_run(parent)])


def event(head: str, base_ref: str = "main", number: int = PR) -> dict:
    return {"pull_request": {"number": number, "head": {"sha": head}, "base": {"ref": base_ref}, "created_at": OPENED}}


def decide(tmp_path: Path, repo: Repo, head: str, fetch, *, name: str = "pull_request", payload: object = None):
    """Runs main() as the job does. Returns (GITHUB_OUTPUT, log)."""
    event_file, output = tmp_path / "event.json", tmp_path / "output"
    event_file.write_text(json.dumps(event(head) if payload is None else payload))
    output.write_text("")
    env = {"GITHUB_EVENT_NAME": name, "GITHUB_EVENT_PATH": str(event_file), "GITHUB_OUTPUT": str(output),
           "GITHUB_REPOSITORY": "o/r"}
    assert fast.main(env, fetch, repo.path) == 0
    return output.read_text()


def outcome(tmp_path: Path, repo: Repo, checks=None, runs=None, events=(), **kw) -> str:
    """Decides for the current pr head, with the parent taken as the commit before the last one."""
    parent = repo.git("rev-parse", "pr~1")
    head = repo.checkout_merge()
    fetch = api([check(n, parent) for n in REQUIRED] if checks is None else checks(parent),
                [workflow_run(parent)] if runs is None else runs(parent), events)
    return decide(tmp_path, repo, head, fetch, **kw)


FULL, SKIP = "skip=false\n", "skip=true\n"


# spec: S310-1
def test_proof_commits_over_a_green_parent_skip(tmp_path: Path, repo: Repo, capsys) -> None:
    parent = repo.git("rev-parse", "pr")
    repo.proof()
    repo.proof("lint.log")
    repo.proof("e2e.json")
    repo.proof("unit-py.xml")
    repo.proof(text="second round\n")
    head = repo.checkout_merge()
    assert decide(tmp_path, repo, head, green(parent)) == SKIP
    log = capsys.readouterr().out
    assert parent in log and str(RUN) in log


# spec: S310-1
def test_identical_log_of_another_pr_is_not_a_copy(tmp_path: Path, repo: Repo) -> None:
    repo.git("checkout", "-q", "main")
    repo.commit({"docs/proofs/pr-1/lint.log": "same output\n"})
    repo.git("checkout", "-q", "pr")
    repo.git("merge", "-q", "--no-ff", "-m", "update", "main")
    repo.proof("lint.log", "same output\n")
    assert outcome(tmp_path, repo) == SKIP


def rename_into_proofs(repo: Repo) -> None:
    (repo.path / f"docs/proofs/pr-{PR}").mkdir(parents=True)
    repo.git("mv", "feature.py", f"docs/proofs/pr-{PR}/x.log")
    repo.commit()


def copy_of_modified_file(repo: Repo) -> None:
    text = "".join(f"line {i}\n" for i in range(20))
    repo.proof("a.log", text)
    repo.commit({f"docs/proofs/pr-{PR}/a.log": text + "more\n", f"docs/proofs/pr-{PR}/b.log": text})


def delete_proof(repo: Repo) -> None:
    repo.proof()
    (repo.path / f"docs/proofs/pr-{PR}/PROOF.md").unlink()
    repo.commit()


def symlink(repo: Repo) -> None:
    (repo.path / f"docs/proofs/pr-{PR}").mkdir(parents=True)
    (repo.path / f"docs/proofs/pr-{PR}/x.log").symlink_to("../../../feature.py")
    repo.commit()


def submodule(repo: Repo) -> None:
    sha = repo.git("rev-parse", "HEAD")
    repo.git("update-index", "--add", "--cacheinfo", f"160000,{sha},docs/proofs/pr-{PR}/x.log")
    repo.git("commit", "-q", "-m", "c")


def executable(repo: Repo) -> None:
    repo.write(f"docs/proofs/pr-{PR}/x.log", "x\n")
    (repo.path / f"docs/proofs/pr-{PR}/x.log").chmod(0o755)
    repo.commit()


def mode_change(repo: Repo) -> None:
    repo.proof("x.log")
    (repo.path / f"docs/proofs/pr-{PR}/x.log").chmod(0o755)
    repo.commit()


def merge_head(repo: Repo) -> None:
    repo.git("checkout", "-q", "-b", "side")
    repo.proof("side.log")
    repo.git("checkout", "-q", "pr")
    repo.git("merge", "-q", "--no-ff", "-m", "m", "side")


# spec: S310-2
@pytest.mark.parametrize("change", [
    lambda r: r.commit({"code.py": "print(2)\n"}),
    lambda r: r.commit({"code.py": "print(2)\n", f"docs/proofs/pr-{PR}/PROOF.md": "p\n"}),
    lambda r: r.commit({"docs/proofs/pr-1/PROOF.md": "other\n"}),
    lambda r: r.commit({f"docs/proofs/pr-{PR}0/PROOF.md": "other\n"}),
    lambda r: r.proof("tool.go", "package x\n"),
    lambda r: r.proof("notes.md"),
    lambda r: r.commit(),
    rename_into_proofs, copy_of_modified_file, delete_proof, symlink, submodule, executable, mode_change, merge_head,
], ids=["code", "code-and-proof", "other-pr", "pr-prefix", "go-file", "other-md", "empty", "rename", "copy",
        "delete", "symlink", "submodule", "executable", "mode-change", "merge"])
def test_other_heads_run_in_full(tmp_path: Path, repo: Repo, change) -> None:
    change(repo)
    head = repo.checkout_merge()

    def fetch(path: str) -> dict:  # every commit looks green, so only the commit rules can say no
        sha = re.search(r"[0-9a-f]{40}", path).group(0)
        return green(sha)(path)

    assert decide(tmp_path, repo, head, fetch) == FULL


# spec: S310-3
@pytest.mark.parametrize("path", [".github/workflows/ci.yml", ".github/pull_request_template.md",
                                  "scripts/ci_proof_fastpath.py"])
def test_protected_paths_run_in_full(tmp_path: Path, repo: Repo, path: str) -> None:
    repo.commit({path: "changed\n"})
    repo.commit({"other.py": "y\n"})
    repo.proof()
    assert outcome(tmp_path, repo) == FULL


# spec: S310-4
def test_moved_base_runs_in_full(tmp_path: Path, repo: Repo) -> None:
    repo.proof()
    repo.git("checkout", "-q", "main")
    repo.commit({"newer.py": "z\n"})
    assert outcome(tmp_path, repo) == FULL


# spec: S310-4
def test_only_proof_commits_runs_in_full(tmp_path: Path) -> None:
    repo = Repo(tmp_path / "repo")
    repo.proof()
    assert outcome(tmp_path, repo) == FULL


# spec: S310-4
def test_wrong_context_runs_in_full(tmp_path: Path, repo: Repo) -> None:
    parent = repo.git("rev-parse", "pr")
    repo.proof()
    head = repo.checkout_merge()
    fetch = green(parent)
    assert decide(tmp_path, repo, head, fetch) == SKIP
    for kw in ({"name": "push"}, {"payload": event(parent)}, {"payload": event(head, base_ref="release")},
               {"payload": event(head, number=True)}, {"payload": {}}, {"payload": []}):
        assert decide(tmp_path, repo, head, fetch, **kw) == FULL, kw
    repo.git("checkout", "-q", "pr")  # HEAD is not the merge commit
    assert decide(tmp_path, repo, head, fetch) == FULL


def with_one(name: str, **over: object):
    return lambda p: [check(n, p, **(over if n == name else {})) for n in REQUIRED]


# spec: S310-5
@pytest.mark.parametrize("checks", [
    with_one("go", conclusion="failure"),
    with_one("images", conclusion="skipped"),
    with_one("egress", conclusion="cancelled"),
    with_one("security", status="in_progress", conclusion=None),
    with_one("agents", conclusion="neutral"),
    with_one("go", app={"id": 1}),
    with_one("go", head_sha="0" * 40),
    with_one("go", check_suite={"id": SUITE + 1}),
    lambda p: [check(n, p) for n in REQUIRED if n != "compose-demo"],
    lambda p: [check(n, p) for n in REQUIRED] + [check("go", p, conclusion="failure")],
    lambda p: [check(n, p) for n in REQUIRED] + [check("go", p, app={"id": 1})],
], ids=["failed", "skipped", "cancelled", "pending", "neutral", "other-app", "other-sha", "other-suite", "missing",
        "failed-duplicate", "other-app-duplicate"])
def test_parent_check_not_green_runs_in_full(tmp_path: Path, repo: Repo, checks) -> None:
    repo.proof()
    assert outcome(tmp_path, repo, checks=checks) == FULL


# spec: S310-5
@pytest.mark.parametrize("over", [
    {"event": "push"}, {"event": "workflow_dispatch"}, {"path": ".github/workflows/other.yml"},
    {"head_sha": "0" * 40}, {"pull_requests": []}, {"pull_requests": [{"number": PR + 1}]},
    {"pull_requests": [{"number": PR}, {"number": PR + 1}]},
])
def test_evidence_from_another_run_runs_in_full(tmp_path: Path, repo: Repo, over: dict) -> None:
    repo.proof()
    assert outcome(tmp_path, repo, runs=lambda p: [workflow_run(p, **over)]) == FULL


# spec: S310-5
def test_same_result_duplicates_and_unlisted_checks_are_fine(tmp_path: Path, repo: Repo) -> None:
    repo.proof()
    checks = lambda p: [check(n, p) for n in (*REQUIRED, "go")] + [check("agent-image", p, conclusion="skipped")]
    assert outcome(tmp_path, repo, checks=checks) == SKIP


# spec: S310-5
def test_checks_spread_over_two_runs_run_in_full(tmp_path: Path, repo: Repo) -> None:
    def checks(parent):
        return [check(n, parent, check_suite={"id": 1}) if n != "go" else check(n, parent, check_suite={"id": 2})
                for n in fast.REQUIRED]

    parent = repo.git("rev-parse", "pr")
    repo.proof()
    head = repo.checkout_merge()
    runs = [workflow_run(parent, id=10, check_suite_id=1), workflow_run(parent, id=11, check_suite_id=2)]
    assert decide(tmp_path, repo, head, api(checks(parent), runs)) == FULL


# spec: S310-6
def test_second_page_is_read(tmp_path: Path, repo: Repo) -> None:
    repo.proof()
    checks = lambda p: [check("x", p)] * 100 + [check(n, p) for n in REQUIRED] + [check("go", p, conclusion="failure")]
    assert outcome(tmp_path, repo, checks=checks) == FULL


def raising(error: BaseException):
    def fetch(path: str) -> dict:
        raise error
    return fetch


SECRET = "::error::do-not-print"


# spec: S310-6
@pytest.mark.parametrize("fetch", [
    raising(OSError(SECRET)), raising(TimeoutError(SECRET)), raising(ValueError(SECRET)), raising(RuntimeError(SECRET)),
    lambda path: {"message": SECRET}, lambda path: [SECRET], lambda path: None,
    lambda path: {"total_count": 5, "check_runs": [], "workflow_runs": []},
    lambda path: {"total_count": 5000, "check_runs": [{}] * 100, "workflow_runs": [{}] * 100},
    lambda path: {"total_count": 1, "check_runs": [SECRET], "workflow_runs": [SECRET]},
], ids=["os", "timeout", "value", "runtime", "message", "list", "none", "short", "endless", "wrong-type"])
def test_failed_lookup_runs_in_full(tmp_path: Path, repo: Repo, capsys, fetch) -> None:
    repo.proof()
    head = repo.checkout_merge()
    assert decide(tmp_path, repo, head, fetch) == FULL
    log = capsys.readouterr().out
    assert "running in full" in log and "do-not-print" not in log


# spec: S310-6
def test_script_as_the_job_runs_it_never_fails(tmp_path: Path) -> None:
    """No environment at all: the isolated interpreter still exits 0 and writes no skip."""
    result = subprocess.run([sys.executable, "-I", str(SCRIPT)], cwd=tmp_path, env={}, capture_output=True, text=True)
    assert result.returncode == 0 and "running in full" in result.stdout and not result.stderr


# spec: S310-8
def test_parent_is_never_a_skipped_commit(tmp_path: Path, repo: Repo) -> None:
    parent = repo.git("rev-parse", "pr")
    first = repo.proof()
    repo.proof("lint.log")
    head = repo.checkout_merge()
    asked: list[str] = []

    def fetch(path: str) -> dict:
        asked.append(path)
        return green(parent)(path)

    assert decide(tmp_path, repo, head, fetch) == SKIP
    looked_up = [p for p in asked if "/issues/" not in p]
    assert looked_up and all(parent in p and first not in p for p in looked_up)


# spec: S310-10
@pytest.mark.parametrize("name", [
    "base_ref_changed", "automatic_base_change_succeeded", "automatic_base_change_failed", "base_ref_deleted",
    "base_ref_force_pushed", "some_new_base_event",
])
def test_any_base_change_runs_in_full(tmp_path: Path, repo: Repo, name: str) -> None:
    repo.proof()
    assert outcome(tmp_path, repo, events=[{"event": "labeled"}, {"event": name}]) == FULL


# spec: S310-10
def test_other_events_do_not_force_a_full_run(tmp_path: Path, repo: Repo) -> None:
    repo.proof()
    events = [{"event": e} for e in ("ready_for_review", "head_ref_force_pushed", "reopened", "commented")] * 40
    assert outcome(tmp_path, repo, events=events) == SKIP


def events_from(answer):
    """A green parent whose events listing is answered by `answer(page)`."""
    def fetch_for(parent: str):
        def fetch(path: str):
            if "/issues/" in path:
                return answer(int(re.search(r"[?&]page=(\d+)", path).group(1)))
            return green(parent)(path)
        return fetch
    return fetch_for


def refused(page: int):
    raise OSError(SECRET)


# spec: S310-10
@pytest.mark.parametrize("answer", [
    lambda page: [[{"event": "labeled"}], [{"event": "base_ref_changed"}], []][page - 1],  # after a short page
    lambda page: [{"event": "labeled"}],  # never ends
    lambda page: {"message": SECRET},
    lambda page: {},
    lambda page: None,
    lambda page: [SECRET] if page == 1 else [],
    lambda page: [{}] if page == 1 else [],
    lambda page: [{"event": 5}] if page == 1 else [],
    lambda page: [{"event": ["x"]}] if page == 1 else [],
    refused,
], ids=["short-page", "endless", "message", "empty-object", "none", "not-object", "no-name", "odd-name", "list-name", "error"])
def test_incomplete_or_failed_events_listing_runs_in_full(tmp_path: Path, repo: Repo, capsys, answer) -> None:
    parent = repo.git("rev-parse", "pr")
    repo.proof()
    head = repo.checkout_merge()
    assert decide(tmp_path, repo, head, events_from(answer)(parent)) == FULL
    assert "do-not-print" not in capsys.readouterr().out


# spec: S310-11
@pytest.mark.parametrize("created, expected", [
    (OPENED, SKIP), ("2026-01-01T01:00:00+01:00", SKIP), ("2025-12-31T23:59:59Z", FULL),
    ("2026-01-01T00:30:00+01:00", FULL), (None, FULL), (5, FULL), ("", FULL), ("yesterday", FULL),
    ("2026-01-02T00:00:00", FULL),
])
def test_parent_run_must_not_predate_the_pull_request(tmp_path: Path, repo: Repo, created, expected: str) -> None:
    repo.proof()
    assert outcome(tmp_path, repo, runs=lambda p: [workflow_run(p, created_at=created)]) == expected


# spec: S310-11
@pytest.mark.parametrize("opened", [None, 5, "soon", "2025-01-01T00:00:00", ...],
                         ids=["null", "number", "text", "no-zone", "absent"])
def test_odd_pull_request_time_runs_in_full(tmp_path: Path, repo: Repo, opened) -> None:
    parent = repo.git("rev-parse", "pr")
    repo.proof()
    head = repo.checkout_merge()
    payload = event(head)
    if opened is ...:
        del payload["pull_request"]["created_at"]
    else:
        payload["pull_request"]["created_at"] = opened
    assert decide(tmp_path, repo, head, green(parent), payload=payload) == FULL


# spec: S310-12
@pytest.mark.parametrize("mode", ["120000", "160000"])
def test_link_or_submodule_anywhere_in_the_head_runs_in_full(tmp_path: Path, repo: Repo, mode: str) -> None:
    target = repo.git("rev-parse", "HEAD")
    if mode == "160000":
        repo.git("update-index", "--add", "--cacheinfo", f"{mode},{target},vendored")
        repo.git("commit", "-q", "-m", "c")
    else:
        (repo.path / "include.mk").symlink_to(f"docs/proofs/pr-{PR}/x.log")
        repo.commit()
    parent = repo.git("rev-parse", "pr")
    # The commit on top is an ordinary proof commit: only the entry already in the tree can force the full run.
    repo.write(f"docs/proofs/pr-{PR}/PROOF.md", "proof\n")
    repo.git("add", f"docs/proofs/pr-{PR}/PROOF.md")
    repo.git("commit", "-q", "-m", "c")
    head = repo.git("rev-parse", "pr")
    repo.git("checkout", "-q", "-f", "--detach", "main")
    repo.git("merge", "-q", "--no-ff", "-m", "m", head)
    assert decide(tmp_path, repo, head, green(parent)) == FULL


# spec: S310-4
def test_checkout_of_another_head_runs_in_full(tmp_path: Path, repo: Repo) -> None:
    parent = repo.git("rev-parse", "pr")
    first = repo.proof()
    repo.proof("lint.log")
    repo.checkout_merge()  # the second parent is the lint.log commit, not the event's head
    assert decide(tmp_path, repo, first, green(parent)) == FULL


# spec: S310-6
@pytest.mark.parametrize("field", ["check_runs", "workflow_runs"])
def test_listing_short_of_its_total_count_runs_in_full(tmp_path: Path, repo: Repo, field: str) -> None:
    parent = repo.git("rev-parse", "pr")
    repo.proof()
    head = repo.checkout_merge()

    def fetch(path: str):
        answer = green(parent)(path)
        if field in answer:
            answer["total_count"] += 1
        return answer

    assert decide(tmp_path, repo, head, fetch) == FULL


# spec: S310-13
@pytest.mark.parametrize("commits, expected", [(20, SKIP), (21, FULL)])
def test_walk_over_proof_commits_is_limited(tmp_path: Path, repo: Repo, commits: int, expected: str) -> None:
    parent = repo.git("rev-parse", "pr")
    for n in range(commits):
        repo.proof(f"{n}.log")
    head = repo.checkout_merge()
    assert decide(tmp_path, repo, head, green(parent)) == expected


# spec: S310-11
def test_times_without_a_zone_run_in_full(tmp_path: Path, repo: Repo) -> None:
    parent = repo.git("rev-parse", "pr")
    repo.proof()
    head = repo.checkout_merge()
    payload = event(head)
    payload["pull_request"]["created_at"] = "2026-01-01T00:00:00"
    fetch = api([check(n, parent) for n in REQUIRED], [workflow_run(parent, created_at="2026-01-01T00:05:00")])
    assert decide(tmp_path, repo, head, fetch, payload=payload) == FULL


def jobs() -> dict[str, str]:
    body = WORKFLOW.split("\njobs:\n", 1)[1]
    parts = re.split(r"^  ([a-z-]+):\n", body, flags=re.M)
    return dict(zip(parts[1::2], parts[2::2]))


def steps(job: str) -> list[str]:
    return re.split(r"^      - ", job.split("\n    steps:\n", 1)[1], flags=re.M)[1:]


HEAVY = ("go", "compose-demo", "images", "egress", "security")
GATE = "steps.proof.outputs.skip != 'true'"


# spec: S310-7
@pytest.mark.parametrize("name", HEAVY)
def test_every_step_after_the_decision_is_gated(name: str) -> None:
    all_steps = steps(jobs()[name])
    at = next(i for i, s in enumerate(all_steps) if "id: proof" in s)
    before, decision, after = all_steps[:at], all_steps[at], all_steps[at + 1:]
    assert len(before) == 1 and "actions/checkout@" in before[0] and "fetch-depth: 0" in before[0]
    guard, after = after[0], after[1:]
    assert "ci-no-aws-credentials.sh" in guard and "ci-block-aws.sh" in guard
    assert not re.search(r"^\s*if:", guard, re.M)  # runs on every path, a skipping job included
    for line in ("if: github.event_name == 'pull_request'", "continue-on-error: true", "timeout-minutes: 2",
                 "GH_TOKEN: ${{ github.token }}", "git show 'HEAD^1:scripts/ci_proof_fastpath.py'", "python3 -I"):
        assert line in decision
    assert after and all(GATE in s for s in after)


# spec: S310-7
def test_decision_step_is_identical_and_others_untouched() -> None:
    decisions = {next(s for s in steps(jobs()[n]) if "id: proof" in s).rstrip() for n in HEAVY}
    decisions = {d.split("\n\n")[0] for d in decisions}
    assert len(decisions) == 1
    assert set(jobs()) == {*HEAVY, "agents", "agent-image"}
    for name in ("agents", "agent-image"):
        assert "proof.outputs" not in jobs()[name] and "ci_proof_fastpath" not in jobs()[name]
    assert re.findall(r"^\s*permissions:\n((?:\s+\w[\w-]*: \w+\n)+)", WORKFLOW, re.M) == [
        "  contents: read\n", "      contents: read\n"]


# spec: S310-7
@pytest.mark.parametrize("in_base", [False, True])
def test_step_runs_the_base_copy_only(tmp_path: Path, repo: Repo, in_base: bool) -> None:
    decision = next(s for s in steps(jobs()["go"]) if "id: proof" in s)
    shell = "\n".join(line[10:] for line in decision.split("run: |\n", 1)[1].splitlines())
    if in_base:
        repo.git("checkout", "-q", "main")
        repo.commit({"scripts/ci_proof_fastpath.py": "print('from base')\n"})
        repo.git("checkout", "-q", "pr")
    repo.commit({"scripts/ci_proof_fastpath.py": "print('from the pull request')\n"})
    repo.git("checkout", "-q", "--detach", "main")
    repo.git("merge", "-q", "--no-ff", "-X", "theirs", "-m", "m", "pr")
    out = subprocess.run(["bash", "-eo", "pipefail", "-c", shell], cwd=repo.path, capture_output=True, text=True,
                         env={**os.environ, "RUNNER_TEMP": str(tmp_path)})
    assert out.returncode == 0 and "from the pull request" not in out.stdout
    assert ("from base" if in_base else "running in full") in out.stdout


# spec: S310-9
def test_reviewer_accepts_parent_evidence_only_for_ci() -> None:
    text = (ROOT / ".claude" / "agents" / "pr-reviewer.md").read_text()
    gate = text[text.index("2. **CI.**"):text.index("3. **Scope.**")]
    assert "docs/specs/310-proof-fast-path.md" in gate and "parent" in gate
    assert "local suite" in gate and "security" in gate
    assert "base" in gate and "created" in gate
