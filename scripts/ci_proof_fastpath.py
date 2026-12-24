"""Decide whether a heavy CI job may skip on a proof-only commit (spec 310, ADR-0024).

CI runs the base commit's copy with `python3 -I`, so this file stays self-contained: standard library only.
It writes `skip=true` or `skip=false` to GITHUB_OUTPUT and always exits 0. Any doubt means a full run.
Commit text, file names and API answers are never printed.
"""

from __future__ import annotations

import json
import os
import re
# Runs git with argument lists only, never a shell.
import subprocess  # nosec B404
import urllib.request
from datetime import datetime

SCRIPT = b"scripts/ci_proof_fastpath.py"
WORKFLOW = ".github/workflows/ci.yml"
REQUIRED = ("go", "agents", "compose-demo", "images", "egress", "security")
ACTIONS_APP = 15368
MAX_PROOF_COMMITS = 20
PER_PAGE, MAX_PAGES = 100, 10
SHA = re.compile(r"[0-9a-f]{40}")


class Full(Exception):
    """Run in full. The message is a fixed reason, safe to log."""


def git(cwd, *args: str) -> bytes:
    return subprocess.run(["git", *args], cwd=cwd, check=True, capture_output=True, timeout=30).stdout  # nosec B603 B607


def commit_and_parents(cwd, rev: str) -> list[str]:
    return git(cwd, "rev-list", "--parents", "-n", "1", rev, "--").decode().split()


def proof_only(cwd, parent: str, commit: str, number: int) -> bool:
    """Adds or edits regular proof files of this pull request, and nothing else."""
    fields = git(cwd, "diff-tree", "-r", "-z", "--raw", "--no-abbrev", "-M", "-C", parent, commit, "--").split(b"\0")[:-1]
    # A rename or copy record has two paths: it breaks the pairing or its status is refused.
    if not fields or len(fields) % 2:
        return False
    proof = re.compile(rb"docs/proofs/pr-%d/(?:[^/]+/)*(?:PROOF\.md|[^/]+\.(?:log|xml|json))" % number)
    for meta, path in zip(fields[::2], fields[1::2]):
        old, new, _, _, status = meta.split()
        if (old, new, status) not in ((b":000000", b"100644", b"A"), (b":100644", b"100644", b"M")):
            return False
        if not proof.fullmatch(path):
            return False
    return True


def green_parent(cwd, event: dict) -> tuple[str, int]:
    """(parent SHA, pull request number) when the commits allow reusing the parent's checks."""
    pull = event["pull_request"]
    number, head = pull["number"], pull["head"]["sha"]
    if type(number) is not int or not SHA.fullmatch(head):
        raise Full("unexpected event")
    if pull["base"]["ref"] != "main":
        raise Full("base branch is not main")
    checkout = commit_and_parents(cwd, "HEAD")
    if len(checkout) != 3 or checkout[2] != head:
        raise Full("checkout is not the merge of this head")
    base = checkout[1]

    parent, walked = head, 0
    while True:
        line = commit_and_parents(cwd, parent)
        if len(line) != 2 or not proof_only(cwd, line[1], parent, number):
            break
        parent, walked = line[1], walked + 1
        if walked > MAX_PROOF_COMMITS:
            raise Full("too many proof commits")
    if not walked:
        raise Full("head is not a proof-only commit")
    # --is-ancestor exits 1 when it is not, which raises like any other failed git command.
    if parent == base or git(cwd, "merge-base", base, parent).decode().strip() != base:
        raise Full("base is not contained in the parent")
    tree = git(cwd, "ls-tree", "-r", "-z", "--full-tree", head).split(b"\0")
    if any(entry.startswith((b"120000 ", b"160000 ")) for entry in tree):
        raise Full("the head has a symlink or submodule entry")
    changed = git(cwd, "diff", "--no-renames", "--name-only", "-z", base, head, "--").split(b"\0")
    if any(p == SCRIPT or p.startswith(b".github/") for p in changed):
        raise Full("the pull request changes CI itself")
    return parent, number


def listing(fetch, path: str, field: str) -> list[dict]:
    """Every item of a {"total_count": n, "<field>": [...]} listing, or a full run."""
    items: list[dict] = []
    for page in range(1, MAX_PAGES + 1):
        answer = fetch(f"{path}per_page={PER_PAGE}&page={page}")
        batch, total = answer[field], answer["total_count"]
        items += batch
        if len(batch) < PER_PAGE:
            if len(items) < total:
                break
            return items
    raise Full("incomplete listing")


def check_base_unchanged(fetch, repo: str, number: int) -> None:
    """A full run when the pull request's events name any change to its base."""
    # This listing has no total count, so only an empty page shows that it is complete.
    for page in range(1, MAX_PAGES + 1):
        batch = fetch(f"/repos/{repo}/issues/{number}/events?per_page={PER_PAGE}&page={page}")
        if type(batch) is not list:
            raise Full("unexpected event listing")
        if not batch:
            return
        for item in batch:
            name = item["event"]
            if type(name) is not str:
                raise Full("unexpected event listing")
            if "base" in name:
                raise Full("the base of the pull request has a change event")
    raise Full("event listing too long")


def instant(value) -> datetime:
    try:
        moment = datetime.fromisoformat(value)
    except (TypeError, ValueError):
        raise Full("a time is missing or unreadable") from None
    if moment.tzinfo is None:
        raise Full("a time is missing or unreadable")
    return moment


def evidence(fetch, repo: str, parent: str, number: int, opened: str) -> int:
    """The id of a ci.yml pull_request run that shows every required check green on parent."""
    opened_at = instant(opened)
    check_base_unchanged(fetch, repo, number)
    checks = listing(fetch, f"/repos/{repo}/commits/{parent}/check-runs?filter=all&", "check_runs")
    runs = listing(fetch, f"/repos/{repo}/actions/runs?head_sha={parent}&", "workflow_runs")
    suites = {
        r["check_suite_id"]: r["id"] for r in runs
        if r["path"] == WORKFLOW and r["event"] == "pull_request" and r["head_sha"] == parent
        and [p["number"] for p in r["pull_requests"]] == [number] and type(r["id"]) is int
    }
    used = set()
    for name in REQUIRED:
        named = [c for c in checks if c["name"] == name]
        if not named:
            raise Full("a required check is missing on the parent")
        for c in named:
            if (c["status"], c["conclusion"], c["head_sha"], c["app"]["id"]) != ("completed", "success", parent,
                                                                                  ACTIONS_APP):
                raise Full("a required check is not green on the parent")
            if c["check_suite"]["id"] not in suites:
                raise Full("a parent check is not from a run of this pull request")
            used.add(suites[c["check_suite"]["id"]])
    if len(used) != 1:
        raise Full("the parent checks come from more than one run")
    run = used.pop()
    if instant(next(r.get("created_at") for r in runs if r["id"] == run)) < opened_at:
        raise Full("the parent run is older than the pull request")
    return run


def github(env):
    def fetch(path: str):
        request = urllib.request.Request(
            env.get("GITHUB_API_URL", "https://api.github.com") + path,
            headers={"Authorization": f"Bearer {env['GH_TOKEN']}", "Accept": "application/vnd.github+json"},
        )
        with urllib.request.urlopen(request, timeout=10) as response:  # nosec B310
            return json.load(response)
    return fetch


def main(env=os.environ, fetch=None, cwd=".") -> int:
    skip = False
    try:
        if env.get("GITHUB_EVENT_NAME") != "pull_request":
            raise Full("not a pull request")
        with open(env["GITHUB_EVENT_PATH"], encoding="utf-8") as f:
            event = json.load(f)
        repo = env["GITHUB_REPOSITORY"]
        parent, number = green_parent(cwd, event)
        run = evidence(fetch or github(env), repo, parent, number, event["pull_request"].get("created_at"))
        print(f"proof fast path: skipping; parent {parent} passed in run {run}")
        skip = True
    except Full as e:
        print(f"proof fast path: running in full: {e}")
    except Exception:  # the error text may carry untrusted data
        print("proof fast path: running in full: the decision failed")
    try:
        with open(env["GITHUB_OUTPUT"], "a", encoding="utf-8") as f:
            f.write("skip=true\n" if skip else "skip=false\n")
    except (KeyError, OSError):
        print("proof fast path: no output written, running in full")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
