#!/usr/bin/env python3
"""CI time of the `ci` workflow against a P99 objective (spec: docs/specs/313-ci-performance.md).

  ci_performance.py [--repo owner/name] [--act] [--out FILE] [--cache-dir DIR]

Stdlib only. Reads GitHub through `gh api` and writes one offline HTML file. Only --act writes to GitHub: on a
breach it opens or updates one issue and has a read-only headless agent comment a proposed fix there.
Exit status: 0 objective met or insufficient data, 1 breach, 2 could not measure.
"""
from __future__ import annotations

import argparse
import fcntl
import html
import importlib.util
import io
import json
import os
import re
import subprocess  # nosec B404
import sys
import tarfile
import tempfile
import unicodedata
from datetime import datetime, timedelta, timezone
from pathlib import Path
from typing import Any, Callable

# Runs older than this are ignored. A change that fixes CI time moves it.
BASELINE = "2026-12-24T00:02:37Z"
OBJECTIVE_SECONDS = 360
SAMPLE = 10  # also the minimum: fewer is "insufficient data", and the P99 of 10 runs is the slowest one
TREND_DAYS = 14
TITLE = "CI performance: P99 of pull request runs is over the objective"
MARKER = "<!-- ci-performance-objective -->"
PROPOSAL_MARKER = "<!-- ci-performance-proposal -->"
AGENT_ATTEMPTS = 3
AGENT_SECONDS = 900
AGENT_BUDGET_USD = "3"
# --restricted ignores user, project and local settings, drops code and web tools and keeps file reads inside the
# working directory; --safe-mode drops CLAUDE.md, hooks, plugins, skills and MCP; --tools is the whole tool set.
AGENT_ARGS = ["claude", "-p", "--restricted", "--safe-mode", "--tools", "Read,Grep,Glob", "--strict-mcp-config",
              "--disable-slash-commands", "--permission-mode", "dontAsk", "--permission-prompts", "none",
              "--no-session-persistence", "--no-chrome", "--model", "sonnet", "--max-budget-usd", AGENT_BUDGET_USD,
              "--output-format", "json"]
TRUSTED = {"OWNER", "MEMBER", "COLLABORATOR"}
ROOT = Path(__file__).resolve().parents[1]

Runner = Callable[[list[str]], str]
Agent = Callable[[str, Path], str]
Exporter = Callable[[Path], None]


def gh_runner(args: list[str]) -> str:
    return subprocess.run(["gh", *args], check=True, capture_output=True, text=True, timeout=60).stdout  # nosec B603 B607


def _ts(s: str) -> datetime:
    return datetime.fromisoformat(s.replace("Z", "+00:00"))


def pct(values: list[int], p: int) -> int | None:
    """Nearest-rank percentile, p in 1..100."""
    if not values:
        return None
    return sorted(values)[-(-p * len(values) // 100) - 1]


# ---------------------------------------------------------------- fetch

def _get(gh: Runner, path: str) -> Any:
    return json.loads(gh(["api", path]))


def _pages(gh: Runner, path: str, key: str | None = None):
    """Yield the items of a paginated list endpoint. `path` already has a query string."""
    page = 1
    while True:
        body = _get(gh, f"{path}&per_page=100&page={page}")
        items = body[key] if key else body
        yield from items
        if len(items) < 100:
            return
        page += 1


def attempt_jobs(gh: Runner, repo: str, run_id: int, cache: Path) -> list[dict[str, Any]]:
    """Jobs of attempt 1 only: later attempts carry over jobs they did not run."""
    entry = cache / f"{int(run_id)}-1.json"
    try:
        return json.loads(entry.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        pass
    body = _get(gh, f"repos/{repo}/actions/runs/{int(run_id)}/attempts/1/jobs?per_page=100")
    if body["total_count"] != len(body["jobs"]):
        raise ValueError(f"run {run_id}: got {len(body['jobs'])} of {body['total_count']} jobs")
    jobs = [{k: j[k] for k in ("name", "status", "conclusion", "started_at", "completed_at")} for j in body["jobs"]]
    if jobs and all(j["status"] == "completed" for j in jobs):
        cache.mkdir(parents=True, exist_ok=True)
        tmp = entry.with_suffix(".tmp")
        tmp.write_text(json.dumps(jobs), encoding="utf-8")
        os.replace(tmp, entry)
    return jobs


def measure(run: dict[str, Any], jobs: list[dict[str, Any]]) -> dict[str, Any] | None:
    """The timings of a qualifying attempt, or None."""
    if any(j["conclusion"] not in ("success", "skipped") for j in jobs):
        return None
    ran = [j for j in jobs if j["conclusion"] == "success"]
    if not ran:
        return None
    last = max(sorted(ran, key=lambda j: j["name"]), key=lambda j: _ts(j["completed_at"]))
    created = _ts(run["created_at"])
    return {
        "created_at": run["created_at"],
        "seconds": int((_ts(last["completed_at"]) - created).total_seconds()),
        "last": last["name"],
        "jobs": {j["name"]: int((_ts(j["completed_at"]) - _ts(j["started_at"])).total_seconds()) for j in ran},
    }


def collect(gh: Runner, repo: str, query: str, cache: Path, now: datetime) -> list[dict[str, Any]]:
    """Qualifying runs, newest first: at least SAMPLE of them and TREND_DAYS days, never before BASELINE."""
    baseline = _ts(BASELINE)
    trend_start = (now - timedelta(days=TREND_DAYS - 1)).replace(hour=0, minute=0, second=0, microsecond=0)
    out: list[dict[str, Any]] = []
    seen: set[int] = set()
    for run in _pages(gh, f"repos/{repo}/actions/workflows/ci.yml/runs?{query}", "workflow_runs"):
        created = _ts(run["created_at"])
        if created < baseline or (len(out) >= SAMPLE and created < trend_start):
            break
        if run["id"] in seen:  # a new run shifts the pages
            continue
        seen.add(run["id"])
        # status and conclusion describe the latest attempt, so they only rule out a run that has one attempt.
        if run["run_attempt"] == 1 and (run["status"], run["conclusion"]) != ("completed", "success"):
            continue
        row = measure(run, attempt_jobs(gh, repo, run["id"], cache))
        if row:
            out.append(row)
    return out


# ---------------------------------------------------------------- metrics

def stats(values: list[int]) -> dict[str, Any]:
    return {"n": len(values), "p50": pct(values, 50), "p95": pct(values, 95), "p99": pct(values, 99)}


def summarize(rows: list[dict[str, Any]]) -> dict[str, Any]:
    sample = rows[:SAMPLE]
    days: dict[str, list[int]] = {}
    jobs: dict[str, list[int]] = {}
    last: dict[str, int] = {}
    for r in rows:
        days.setdefault(_ts(r["created_at"]).strftime("%Y-%m-%d"), []).append(r["seconds"])
    for r in sample:
        last[r["last"]] = last.get(r["last"], 0) + 1
        for name, seconds in r["jobs"].items():
            jobs.setdefault(name, []).append(seconds)
    cutoff = sorted(days)[-TREND_DAYS:]
    return {
        **stats([r["seconds"] for r in sample]),
        "days": [(d, stats(days[d])) for d in cutoff],
        "jobs": sorted(((n, stats(v)) for n, v in jobs.items()), key=lambda x: (-x[1]["p50"], x[0])),
        "last": sorted(last.items(), key=lambda x: (-x[1], x[0])),
    }


def verdict(pr: dict[str, Any]) -> str:
    if pr["n"] < SAMPLE:
        return "insufficient data"
    return "breach" if pr["p99"] > OBJECTIVE_SECONDS else "met"


# ---------------------------------------------------------------- dashboard

_STYLE = """
:root{color-scheme:light dark;--a:#2a78d6;--b:#eb6834;--fg:#171717;--bg:#fff;--mute:#666;--line:#8884}
@media (prefers-color-scheme:dark){:root{--a:#3987e5;--b:#d95926;--fg:#eee;--bg:#171717;--mute:#999}}
body{margin:0 auto;padding:16px;max-width:1100px;font:13px system-ui,sans-serif;color:var(--fg);background:var(--bg)}
h1{font-size:18px}h2{font-size:14px;margin:24px 0 8px}p{color:var(--mute)}
.tiles{display:flex;gap:28px;flex-wrap:wrap}.tiles b{display:block;font-size:26px}
.pair{display:flex;gap:24px;flex-wrap:wrap;align-items:flex-start}.pair>*{flex:1 1 420px;min-width:0}
svg{width:100%;height:auto}text{fill:var(--mute);font-size:11px}.grid{stroke:var(--line)}
.th{stroke:var(--fg);stroke-dasharray:5 4}polyline{fill:none;stroke-width:2}
polyline.a{stroke:var(--a)}polyline.b{stroke:var(--b)}circle.a,rect.a{fill:var(--a)}circle.b,rect.b{fill:var(--b)}
.key i{display:inline-block;width:10px;height:10px;margin:0 4px 0 12px}i.a{background:var(--a)}i.b{background:var(--b)}
table{border-collapse:collapse;width:100%}td,th{padding:3px 8px;text-align:right;border-bottom:1px solid var(--line)}
td:first-child,th:first-child{text-align:left;overflow-wrap:anywhere}
"""


def _e(v: Any) -> str:
    return html.escape("–" if v is None else str(v), quote=True)


def _table(head: list[str], rows: list[list[Any]]) -> str:
    body = "".join("<tr>" + "".join(f"<td>{_e(c)}</td>" for c in r) + "</tr>" for r in rows)
    return "<table><tr>" + "".join(f"<th>{_e(h)}</th>" for h in head) + f"</tr>{body}</table>"


def _trend_svg(days: list[tuple[str, dict[str, Any]]]) -> str:
    if not days:
        return "<p>No runs.</p>"
    top = max(OBJECTIVE_SECONDS, *(s["p99"] for _, s in days)) * 1.1
    step = 640 / max(len(days) - 1, 1)

    def x(i: int) -> float:
        return round(50 + i * step, 1)

    def y(v: float) -> float:
        return round(220 - v / top * 200, 1)

    out = ['<svg viewBox="0 0 720 250" role="img" aria-label="Daily P50 and P99 in seconds, with the objective">']
    for i in range(5):
        v = round(top * i / 4)
        out.append(f'<line class="grid" x1="50" x2="690" y1="{y(v)}" y2="{y(v)}"/><text x="4" y="{y(v) + 4}">{v} s</text>')
    limit = y(OBJECTIVE_SECONDS)
    out.append(f'<line class="th" x1="50" x2="690" y1="{limit}" y2="{limit}"/>'
               f'<text x="52" y="{limit - 4}">objective {OBJECTIVE_SECONDS} s</text>')
    for key, cls in (("p50", "a"), ("p99", "b")):
        points = " ".join(f"{x(i)},{y(s[key])}" for i, (_, s) in enumerate(days))
        out.append(f'<polyline class="{cls}" points="{points}"/>')
        out += [f'<circle class="{cls}" cx="{x(i)}" cy="{y(s[key])}" r="3"><title>{_e(d)} {key.upper()} {_e(s[key])} s</title></circle>'
                for i, (d, s) in enumerate(days)]
    every = max(len(days) // 7, 1)
    out += [f'<text x="{x(i)}" y="240" text-anchor="middle">{_e(d[5:])}</text>'
            for i, (d, _) in enumerate(days) if i % every == 0]
    return "".join(out) + "</svg>"


def _bars_svg(rows: list[tuple[str, list[tuple[str, int]]]], label: str, unit: str) -> str:
    """Horizontal bars: one group per name, one bar per (series class, value)."""
    if not rows:
        return "<p>No runs.</p>"
    top = max(v for _, bars in rows for _, v in bars) or 1
    out, y = [], 4
    for name, bars in rows:
        short = name if len(name) <= 24 else name[:23] + "…"
        out.append(f'<text x="0" y="{y + 9}">{_e(short)}</text>')
        for cls, v in bars:
            width = round(v / top * 460, 1)
            out.append(f'<rect class="{cls}" x="170" y="{y}" width="{width}" height="10" rx="2"><title>{_e(name)}: {v} {_e(unit)}</title></rect>'
                       f'<text x="{176 + width}" y="{y + 9}">{v}</text>')
            y += 12
        y += 8
    return f'<svg viewBox="0 0 680 {y}" role="img" aria-label="{_e(label)}">' + "".join(out) + "</svg>"


def _pair(chart: str, table: str) -> str:
    return f'<div class="pair"><div>{chart}</div><div>{table}</div></div>'


def _key(a: str, b: str) -> str:
    return f'<div class="key"><i class="a"></i>{a}<i class="b"></i>{b}</div>'


def render_html(repo: str, pr: dict[str, Any], main: dict[str, Any], now: datetime) -> str:
    status = {"breach": "⚠ Breach", "met": "✓ Met", "insufficient data": "Insufficient data"}[verdict(pr)]

    def secs(v: Any) -> str:
        return "–" if v is None else f"{v} s"

    tiles = [("Objective", status), ("P99", secs(pr["p99"])), ("P95", secs(pr["p95"])), ("P50", secs(pr["p50"])),
             ("Qualifying runs", pr["n"])]
    daily = lambda s: _table(["Day (UTC)", "Runs", "P50 s", "P95 s", "P99 s"],
                             [[d, v["n"], v["p50"], v["p95"], v["p99"]] for d, v in s["days"]])
    out = [
        '<!doctype html><html lang="en"><meta charset="utf-8">',
        '<meta name="viewport" content="width=device-width,initial-scale=1">',
        f"<title>CI performance: {_e(repo)}</title><style>{_STYLE}</style>",
        f"<h1>CI performance: {_e(repo)}</h1>",
        f"<p>Objective: P99 of the last {SAMPLE} qualifying pull request runs is at most {OBJECTIVE_SECONDS} s. "
        f"Runs since {BASELINE}. Generated {now.strftime('%Y-%m-%dT%H:%M:%SZ')}. "
        "Time is run creation to the last job, first attempt only.</p>",
        '<div class="tiles">' + "".join(f"<div>{_e(k)}<b>{_e(v)}</b></div>" for k, v in tiles) + "</div>",
        "<h2>Pull request runs per day, seconds</h2>", _key("P50", "P99"), _pair(_trend_svg(pr["days"]), daily(pr)),
        "<h2>Job duration, seconds</h2>", _key("P50", "P99"),
        _pair(_bars_svg([(n, [("a", s["p50"]), ("b", s["p99"])]) for n, s in pr["jobs"]], "Job durations", "s"),
              _table(["Job", "Runs", "P50 s", "P95 s", "P99 s"],
                     [[n, s["n"], s["p50"], s["p95"], s["p99"]] for n, s in pr["jobs"]])),
        "<h2>Which job finished last</h2>",
        _pair(_bars_svg([(n, [("a", c)]) for n, c in pr["last"]], "Runs in which each job finished last", "runs"),
              _table(["Job", "Runs"], [[n, c] for n, c in pr["last"]])),
        "<h2>Pushes to main (not part of the objective), seconds</h2>",
        f"<p>Last {main['n']} qualifying runs: P50 {secs(main['p50'])}, P95 {secs(main['p95'])}, P99 {secs(main['p99'])}.</p>",
        _key("P50", "P99"), _pair(_trend_svg(main["days"]), daily(main)),
        "</html>\n",
    ]
    return "".join(out)


# ---------------------------------------------------------------- breach action

def _code(name: str) -> str:
    """A job name comes from a pull request's workflow file: keep it inside one short code span."""
    # No angle brackets either: a marker is matched as raw text, code span or not.
    return "`" + (re.sub(r"[`<>\x00-\x1f\x7f]+", " ", name).strip()[:80] or "?") + "`"


def breach_text(pr: dict[str, Any], now: datetime) -> str:
    name, count = pr["last"][0]
    return (f"{MARKER}\nP11 · ADR-0021 · measured {now.strftime('%Y-%m-%dT%H:%M:%SZ')} by `scripts/ci_performance.py`.\n\n"
            f"P99 of the last {pr['n']} qualifying pull request `ci` runs is **{pr['p99']} s**; the objective is "
            f"at most {OBJECTIVE_SECONDS} s (P95 {pr['p95']} s, P50 {pr['p50']} s).\n\n"
            f"Job that finished last most often: {_code(name)} ({count} of {pr['n']} runs).\n")


def _ours(item: dict[str, Any], marker: str) -> bool:
    """Ours, not a look-alike an outsider posted on the public repository."""
    return marker in (item.get("body") or "") and item.get("author_association") in TRUSTED


def alert(gh: Runner, repo: str, pr: dict[str, Any], now: datetime) -> int:
    """Open the one alert issue, or comment on it at most once per UTC date. Returns its number."""
    issues = [i for i in _pages(gh, f"repos/{repo}/issues?state=open") if "pull_request" not in i and _ours(i, MARKER)]
    body = breach_text(pr, now)
    if not issues:
        made = json.loads(gh(["api", "-X", "POST", f"repos/{repo}/issues", "-f", f"title={TITLE}", "-f", f"body={body}"]))
        print(f"opened issue #{int(made['number'])}")
        return int(made["number"])
    issue = min(issues, key=lambda i: i["number"])
    number = int(issue["number"])
    today = now.date()
    path = f"repos/{repo}/issues/{number}/comments?since={today.isoformat()}T00:00:00Z"
    if _ts(issue["created_at"]).date() == today or any(
            _ours(c, MARKER) and _ts(c["created_at"]).date() == today for c in _pages(gh, path)):
        print(f"issue #{number} was already updated today")
    else:
        gh(["api", "-X", "POST", f"repos/{repo}/issues/{number}/comments", "-f", f"body={body}"])
        print(f"commented on issue #{number}")
    return number


# ---------------------------------------------------------------- investigator

def export_main(dest: Path) -> None:
    """A copy of origin/main, so the agent never sees a developer's checkout."""
    git = ["git", "-C", str(ROOT)]
    subprocess.run([*git, "fetch", "--quiet", "origin", "main"], check=True, capture_output=True, timeout=120)  # nosec B603
    tar = subprocess.run([*git, "archive", "--format=tar", "origin/main"], check=True, capture_output=True,  # nosec B603
                         timeout=120).stdout
    with tarfile.open(fileobj=io.BytesIO(tar)) as archive:
        archive.extractall(dest, filter="data")


def claude_runner(prompt: str, cwd: Path) -> str:
    # No GitHub token or other ambient variable reaches the agent.
    env = {k: v for k, v in os.environ.items()
           if k in ("HOME", "PATH", "USER", "LANG", "TMPDIR", "CLAUDE_CONFIG_DIR", "CLAUDE_CODE_OAUTH_TOKEN")
           or k.startswith("ANTHROPIC_")}
    out = subprocess.run(AGENT_ARGS, input=prompt, cwd=cwd, env=env, check=True, capture_output=True, text=True,  # nosec B603
                         timeout=AGENT_SECONDS).stdout
    reply = json.loads(out)
    if reply.get("is_error") or reply.get("subtype") != "success":
        raise ValueError(f"agent did not finish: {reply.get('subtype')}")
    return reply["result"]


def workflow_jobs(workflow: Path) -> set[str]:
    """Job ids and names declared in the workflow (block style, as this repository writes it)."""
    names: set[str] = set()
    inside = False
    for line in workflow.read_text(encoding="utf-8").splitlines():
        if re.match(r"\S", line):
            inside = line.startswith("jobs:")
        elif inside and (m := re.match(r"  ([\w-]+):\s*(?:#.*)?$|    name:\s*[\"']?(.+?)[\"']?\s*$", line)):
            names.add(m[1] or m[2])
    return names


def agent_prompt(pr: dict[str, Any], known: set[str]) -> str:
    """Numbers and job names that main's workflow declares. Nothing else from a run reaches the agent."""
    jobs = "\n".join(f"- {n}: P50 {s['p50']} s, P99 {s['p99']} s, {s['n']} runs" for n, s in pr["jobs"] if n in known)
    last = "\n".join(f"- {n}: {c} runs" for n, c in pr["last"] if n in known)
    return (f"CI time of pull requests is over its objective. P99 of the last {pr['n']} qualifying runs of "
            f".github/workflows/ci.yml is {pr['p99']} s (P95 {pr['p95']} s, P50 {pr['p50']} s); the objective is at "
            f"most {OBJECTIVE_SECONDS} s. Time runs from run creation to the last job, so queue time counts.\n\n"
            f"Job durations:\n{jobs}\n\nJob that finished last:\n{last}\n\n"
            "You are in a read-only copy of the main branch. Read the workflow and what its slowest jobs run, then "
            "reply with a short Markdown proposal: the likely cause, with file and line evidence, the smallest fix, "
            "the expected saving and how to verify it. Do not propose weakening or removing tests or security "
            "checks. You cannot run or change anything; say what you could not confirm.\n")


def _sanitizer():
    spec = importlib.util.spec_from_file_location("sanitize_proof", ROOT / "scripts" / "sanitize_proof.py")
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


# The comment goes out under the owner's account, so nothing in it may read as the owner deciding something.
_AUTHORITY = re.compile(r"(?i)(?:approv|decision|lgtm)\w*|needs[\W_]*human")


def publishable(text: str, export: Path) -> str:
    """Agent output as a block quote for a public comment: no secrets, local paths, mentions, HTML or markers, and
    no wording of a decision or approval."""
    # Fold look-alike forms and drop invisible characters first, so they cannot split a secret or a word.
    text = "".join(c for c in unicodedata.normalize("NFKC", text) if unicodedata.category(c) != "Cf")
    for path in (str(export.resolve()), str(export)):
        text = text.replace(path + "/", "").replace(path, ".")
    sp = _sanitizer()
    host = sp.host_rule(sp.hostnames([]))
    text = sp.redact(text, [*sp.RULES, *([host] if host else [])])[0]
    text = re.sub(r"&(?=#?\w+;)", "&amp;", text).replace("<", "&lt;")  # tags and entities show as written
    text = _AUTHORITY.sub("[removed]", text)
    # Not after a word character, so `uses: actions/checkout@v4` stays copyable.
    text = re.sub(r"(?<![A-Za-z0-9])@(?=[\w-])", "@\u200b", text).strip()
    return "\n".join(f"> {line}" for line in text.splitlines())[:60000]


def investigate(gh: Runner, repo: str, number: int, pr: dict[str, Any], state: Path, agent: Agent,
                export: Exporter) -> None:
    """One agent run per issue until a proposal is posted, at most AGENT_ATTEMPTS tries."""
    comments = f"repos/{repo}/issues/{number}/comments"
    if any(_ours(c, PROPOSAL_MARKER) for c in _pages(gh, comments + "?")):
        return
    counter = state / f"agent-{number}.attempts"
    tried = int(counter.read_text()) if counter.exists() else 0
    if tried >= AGENT_ATTEMPTS:
        print(f"issue #{number}: no proposal after {tried} agent runs, not trying again")
        return
    with tempfile.TemporaryDirectory(prefix="ci-investigator-") as tmp:
        root = Path(tmp)
        export(root)
        prompt = agent_prompt(pr, workflow_jobs(root / ".github" / "workflows" / "ci.yml"))
        counter.write_text(str(tried + 1))  # counted before the run, so a killed run counts too
        proposal = publishable(agent(prompt, root), root)
    if not proposal:
        raise ValueError("the agent returned nothing")
    body = (f"{PROPOSAL_MARKER}\n**Agent text: proposed fix.** The quoted text below was written by an unattended "
            f"read-only agent, not by the owner or a reviewer (ADR-0030). It is unverified: check it before acting.\n\n"
            f"{proposal}\n")
    gh(["api", "-X", "POST", comments, "-f", f"body={body}"])
    print(f"posted a proposal on issue #{number}")


def act(gh: Runner, repo: str, pr: dict[str, Any], now: datetime, state: Path, agent: Agent, export: Exporter) -> None:
    state.mkdir(parents=True, exist_ok=True)
    with open(state / "act.lock", "w") as lock:  # a manual run must not race the hourly one
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            print("another run is acting on this breach")
            return
        try:
            number = alert(gh, repo, pr, now)
        except _ERRORS as e:
            print(f"ci_performance: breach, but the issue was not updated: {e}", file=sys.stderr)
            return
        try:
            investigate(gh, repo, number, pr, state, agent, export)
        except _ERRORS as e:
            print(f"ci_performance: breach, but no proposal was posted: {e}", file=sys.stderr)


# ---------------------------------------------------------------- main

# What a failed or unexpected GitHub read, subprocess or agent reply, or an unwritable file, can raise.
_ERRORS = (subprocess.SubprocessError, tarfile.TarError, OSError, ValueError, KeyError, TypeError, AttributeError)


def main(argv: list[str] | None = None, gh: Runner = gh_runner, now: datetime | None = None,
         agent: Agent = claude_runner, export: Exporter = export_main) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--repo", default="tmorais/software-factory")
    ap.add_argument("--act", action="store_true", help="on breach, update the alert issue and run the investigator")
    ap.add_argument("--out", type=Path, default=ROOT / ".ci-performance" / "dashboard.html")
    ap.add_argument("--cache-dir", type=Path, default=ROOT / ".ci-performance" / "cache")
    args = ap.parse_args(argv)
    now = now or datetime.now(timezone.utc)
    try:
        pr, pushes = (summarize(collect(gh, args.repo, q, args.cache_dir, now))
                      for q in ("event=pull_request", "event=push&branch=main"))
        result = verdict(pr)
        args.out.parent.mkdir(parents=True, exist_ok=True)
        args.out.write_text(render_html(args.repo, pr, pushes, now), encoding="utf-8")
    except _ERRORS as e:
        print(f"ci_performance: could not measure: {e}", file=sys.stderr)
        return 2
    print(f"{result}: pull request runs n={pr['n']} P50={pr['p50']} P95={pr['p95']} P99={pr['p99']} "
          f"(objective {OBJECTIVE_SECONDS} s); main n={pushes['n']} P99={pushes['p99']}\n{args.out}")
    if result != "breach":
        return 0
    if args.act:
        act(gh, args.repo, pr, now, args.cache_dir, agent, export)
    return 1


if __name__ == "__main__":
    sys.exit(main())
