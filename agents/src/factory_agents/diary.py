"""Offline P13 reviewer diary. Only emit fixed vocabulary and numeric references."""

from __future__ import annotations

import json
import re
from collections.abc import Iterator
from pathlib import Path

COMMANDS = (
    "make lint",
    "make test",
    "make test-e2e",
    "make test-pg",
    "make test-console",
)
LESSONS = {
    "Targeted Go race checks": (
        (
            "Exercise the changed concurrent packages under the race detector. For event delivery, run "
            "`go test -race -count=10 -run Events ./internal/api` alongside the regular suite."
        ),
        (
            "Disconnect an SSE reader during concurrent event delivery. Check the handler exits, "
            "other readers still receive updates and the race detector stays quiet."
        ),
    ),
    "Database skips revisited": (
        (
            "A green unit run can omit database cases. Check skips and run make test-pg "
            "against disposable Postgres before claiming database coverage."
        ),
        (
            "Run without a DSN, then with Postgres. Check each skipped database case runs "
            "and reject a second skip."
        ),
    ),
    "Separate JSON counts": (
        (
            "Collect Go counts with a separate `go test -count=1 -json ./...` run. "
            "Keep GOFLAGS unchanged so nested go list calls retain their output format."
        ),
        (
            "Run the architecture test with JSON scoped to go test and check nested "
            "go list still emits the expected package names."
        ),
    ),
    "Dedicated database port": (
        (
            "Use `scripts/reviewer-pg.sh port <PR>` and check availability before starting "
            "review Postgres. Point make test-pg at the selected instance."
        ),
        (
            "Occupy the selected port and assert startup fails clearly without stopping "
            "the existing listener. Retry on a free port."
        ),
    ),
}


def lines(path: Path) -> list[str]:
    if path.is_symlink() or not path.is_file():
        return []
    try:
        return path.read_text(encoding="utf-8").splitlines()
    except UnicodeDecodeError:
        return []


def identify(report: list[str]) -> int | None:
    ids = set(
        re.findall(
            r"(?i)\b(?:issue|closes|for) \[?#([1-9][0-9]{0,8})\b",
            "\n".join(report[:4]),
        )
    )
    return int(ids.pop()) if len(ids) == 1 else None


def observations(report: list[str]) -> Iterator[tuple[str, str, str | None, str]]:
    """Read explicit exit columns, never infer a suite exit from a log tail."""
    width = 0
    for number, line in enumerate(report, 1):
        source = f"PROOF.md#L{number}"
        cells = (
            [s.strip() for s in line[1:-1].split("|")]
            if line.startswith("|") and line.endswith("|")
            else []
        )
        if not cells:
            width = 0
        elif cells[0] in ("Command", "Local command", "Reviewer command") and cells[
            1:2
        ] == ["Exit"]:
            width = len(cells)
        elif width >= 3 and len(cells) == width and cells[2]:
            command = re.sub(r" \([^()]+\)$", "", cells[0]).strip("`")
            if re.fullmatch(
                r"go test -race -count=[1-9][0-9]*(?: -run Events)?(?: \./internal/(?:api|queueview|lander|playbook|agenthttp))+",
                command,
            ):
                command = "Targeted Go race checks"
            if command in (*COMMANDS, "Targeted Go race checks") and re.fullmatch(
                r"0|[1-9][0-9]{0,2}", cells[1]
            ):
                yield command, "passed" if cells[1] == "0" else "failed", None, source
                if command == "make test-pg" and re.search(
                    r"port 55[0-9]{3}\b", cells[0]
                ):
                    yield "Dedicated database port", "observed", None, source

        if re.search(
            r"first make test-pg attempt failed only because host port [0-9]{1,5} was occupied",
            line,
        ):
            yield "make test-pg", "failed", "port occupied", source
            if re.search(r"re-run on port 55[0-9]{3} and passed", line):
                yield "Dedicated database port", "observed", None, source
        if (
            "global GOFLAGS=-json conflicted with the architecture test" in line
            or "set JSON globally, breaking the architecture test" in line
        ):
            yield (
                "instrumented unit run",
                "failed",
                "global JSON affected go list",
                source,
            )
        if re.search(
            r"Go counts .*?(?:additional|separate|uncached) JSON run|Go JSON rerun|Go counts .*?JSON rerun|separate go test -count=1 -json",
            line,
        ):
            yield "Separate JSON counts", "observed", None, source
        if re.search(
            r"database skips passed against isolated Postgres|covered [0-9]+ database skips|Database skips in the unit suite ran against isolated Postgres",
            line,
        ):
            yield "Database skips revisited", "observed", None, source


def extract(root: Path) -> list[dict]:
    diaries = []
    for folder in sorted(root.glob("pr-*")):
        if (
            not re.fullmatch(r"pr-[1-9][0-9]{0,8}", folder.name)
            or folder.is_symlink()
            or not folder.is_dir()
        ):
            continue
        report = lines(folder / "PROOF.md")
        attempts = list(observations(report))
        for n, line in enumerate(lines(folder / "pg.log"), 1):
            match = re.fullmatch(
                r"--- (PASS|FAIL|SKIP): TestPostgresStoreContract \([0-9]+(?:\.[0-9]+)?s\)",
                line,
            )
            if match:
                outcome = {"PASS": "passed", "FAIL": "failed", "SKIP": "skipped"}[
                    match[1]
                ]
                attempts.append(
                    ("TestPostgresStoreContract", outcome, None, f"pg.log#L{n}")
                )
        for n, line in enumerate(lines(folder / "e2e.log"), 1):
            if re.fullmatch(
                r"ok\s+github.com/tmorais/software-factory/test/e2e\s+[0-9]+(?:\.[0-9]+)?s",
                line,
            ):
                attempts.append(("Temporal package", "passed", None, f"e2e.log#L{n}"))
        for cmd in COMMANDS:
            if not any(a[0] == cmd and a[2] is None for a in attempts):
                attempts.append((cmd, "unknown", None, None))
        diaries.append(
            {
                "issue": identify(report),
                "pr": int(folder.name[3:]),
                "attempts": [
                    {"action": a, "outcome": o, "reason": r, "source": s}
                    for a, o, r, s in attempts
                ],
            }
        )
    return diaries


def synthesize(diaries: list[dict]) -> str:
    issues = {d["issue"] for d in diaries if d["issue"]}
    unknown = sum(a["outcome"] == "unknown" for d in diaries for a in d["attempts"])
    unlinked = sum(d["issue"] is None for d in diaries)
    result = [
        "# Verification lessons",
        "",
        (
            f"{len(diaries)} PR folders, {len(issues)} distinct issues, {unlinked} unlinked folders. "
            f"{unknown} of {len(COMMANDS) * len(diaries)} command slots lack a recognized exit."
        ),
        "",
        "Advisory only. See [scope and limitations](README.md) and [task diaries](tasks.json).",
    ]
    for signal, (lesson, regression) in LESSONS.items():
        evidence = {}
        for diary in diaries:
            for attempt in diary["attempts"]:
                if (
                    diary["issue"]
                    and attempt["action"] == signal
                    and attempt["outcome"] in ("passed", "observed")
                ):
                    base = f"../proofs/pr-{diary['pr']}/"
                    issue = diary["issue"]
                    link = f"[#{issue}]({base}{attempt['source']})"
                    if signal == "Database skips revisited":
                        contract = next(
                            (
                                a
                                for a in diary["attempts"]
                                if a["action"] == "TestPostgresStoreContract"
                                and a["outcome"] == "passed"
                            ),
                            None,
                        )
                        if not contract:
                            continue
                        link += f" ([store test]({base}{contract['source']}))"
                    evidence.setdefault(issue, link)
        if len(evidence) < 3:
            continue
        links = [evidence[i] for i in sorted(evidence)]
        result.extend(
            [
                "",
                f"## {signal} ({len(links)} issues)",
                "",
                lesson,
                "",
                f"Regression idea — {regression}",
                "",
                "Evidence from " + ", ".join(links) + ".",
            ]
        )
    return "\n".join(result) + "\n"


def rebuild(docs: Path) -> None:
    target = docs / "diary"
    snapshot = target / "tasks.json"
    if (
        target.is_symlink()
        or (docs / "proofs").is_symlink()
        or any(
            path.is_symlink() or (path.exists() and path.stat().st_nlink != 1)
            for path in (snapshot, target / "lessons.md")
        )
    ):
        raise ValueError("expected regular diary files and directories")
    snapshot.write_text(
        json.dumps(extract(docs / "proofs"), indent=2) + "\n", encoding="utf-8"
    )
    summary = synthesize(json.loads(snapshot.read_text(encoding="utf-8")))
    (target / "lessons.md").write_text(summary, encoding="utf-8")


if __name__ == "__main__":
    rebuild(Path(__file__).resolve().parents[3] / "docs")
